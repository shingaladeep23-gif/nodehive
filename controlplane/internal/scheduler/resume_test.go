package scheduler

import (
	"context"
	"os"
	"testing"
	"time"

	"nodehive/controlplane/internal/store"
)

// Compatibility-aware placement (Track S #3). PlaceResume must land a checkpointed
// instance only on a host that still holds the origin image (same instance_type ⇒
// same GPU model, same image ⇒ same driver/CUDA), and must stamp the origin image
// rather than CURRENT. The normal-create path must be unaffected. Requires
// DATABASE_URL (scratch DB; resets schema).

func rsetup(t *testing.T) (*store.Store, *Scheduler) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping scheduler resume tests")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := st.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	if err := st.Migrate(ctx, "../../../migrations"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { st.Pool.Close() })
	return st, New(st, time.Second)
}

func rex(t *testing.T, st *store.Store, sql string, args ...any) {
	t.Helper()
	if _, err := st.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

func rstr(t *testing.T, st *store.Store, sql string, args ...any) string {
	t.Helper()
	var s *string
	if err := st.Pool.QueryRow(context.Background(), sql, args...).Scan(&s); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	if s == nil {
		return "<null>"
	}
	return *s
}

const (
	racct = "00000000-0000-7000-8000-00000000a101"
	rhost = "00000000-0000-7000-8000-00000000b101"
	rgpu  = "00000000-0000-7000-8000-00000000c101"
	rinst = "00000000-0000-7000-8000-00000000d101"
)

// seedFleet creates one account, one ONLINE host with a fresh heartbeat + the
// given images_ok, one AVAILABLE GPU, a CURRENT image, and one REQUESTED instance
// whose origin image is originImg.
func seedFleet(t *testing.T, st *store.Store, imagesOK, originImg string) {
	t.Helper()
	rex(t, st, `INSERT INTO accounts (id, email, password_hash) VALUES ($1,'resume@test','x')`, racct)
	rex(t, st, `INSERT INTO images (filename, sha256, status) VALUES ('current-img','deadbeef','CURRENT')`)
	rex(t, st, `INSERT INTO hosts (id, name, status, instance_type_id, port_block_start, disk_budget_gb,
		last_heartbeat_at, disk_free_gb, images_ok)
		VALUES ($1,'resume-host','ONLINE','rtx4090.1x',20000,2000, now(), 500, $2::jsonb)`, rhost, imagesOK)
	rex(t, st, `INSERT INTO gpus (id, host_id, pci_address, model, vram_mb, status)
		VALUES ($1,$2,'0000:01:00.0','RTX 4090 24GB',24576,'AVAILABLE')`, rgpu, rhost)
	rex(t, st, `INSERT INTO instances (id, account_id, state, instance_type_id, image_version, ssh_public_key)
		VALUES ($1,$2,'REQUESTED','rtx4090.1x',$3,'ssh-ed25519 AAAA test')`, rinst, racct, originImg)
}

// A resume lands on a host that still holds the origin image and stamps that
// image (not CURRENT).
func TestPlaceResumeMatchesCompatibleHost(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `["origin-img","current-img"]`, "origin-img")

	placed, err := s.PlaceResume(ctx, rinst, "origin-img")
	if err != nil {
		t.Fatalf("PlaceResume: %v", err)
	}
	if !placed {
		t.Fatal("resume should have placed onto the compatible host")
	}
	if got := rstr(t, st, `SELECT state FROM instances WHERE id=$1`, rinst); got != "SCHEDULED" {
		t.Fatalf("instance state: got %s want SCHEDULED", got)
	}
	if got := rstr(t, st, `SELECT image_version FROM instances WHERE id=$1`, rinst); got != "origin-img" {
		t.Fatalf("resume must stamp the ORIGIN image, got %s", got)
	}
	if got := rstr(t, st, `SELECT status FROM gpus WHERE id=$1`, rgpu); got != "ALLOCATED" {
		t.Fatalf("gpu status: got %s want ALLOCATED", got)
	}
}

// A resume must NOT land on a host that no longer holds the origin image.
func TestPlaceResumeRejectsIncompatibleHost(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `["current-img"]`, "origin-img") // host has only CURRENT, not the origin

	placed, err := s.PlaceResume(ctx, rinst, "origin-img")
	if err != nil {
		t.Fatalf("PlaceResume: %v", err)
	}
	if placed {
		t.Fatal("resume must not place onto a host missing the origin image")
	}
	if got := rstr(t, st, `SELECT state FROM instances WHERE id=$1`, rinst); got != "REQUESTED" {
		t.Fatalf("instance should stay REQUESTED, got %s", got)
	}
	if got := rstr(t, st, `SELECT status FROM gpus WHERE id=$1`, rgpu); got != "AVAILABLE" {
		t.Fatalf("gpu must stay AVAILABLE, got %s", got)
	}
}

// The normal-create path is unaffected: it uses CURRENT and does not filter on
// images_ok (a host with empty images_ok still places).
func TestNormalPlacementUnaffectedByCompatFilter(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `[]`, "ignored") // empty images_ok

	placed, err := s.placeOne(ctx, rinst, placeOpts{})
	if err != nil {
		t.Fatalf("placeOne: %v", err)
	}
	if !placed {
		t.Fatal("normal placement must still place with empty images_ok")
	}
	if got := rstr(t, st, `SELECT image_version FROM instances WHERE id=$1`, rinst); got != "current-img" {
		t.Fatalf("normal placement must stamp CURRENT, got %s", got)
	}
}

// Column-driven resume (Track S #4): a REQUESTED row whose resume columns are
// stamped by the sweeper is placed by the NORMAL scheduler pass under the origin-
// image constraint, and its CREATE payload carries restore_checkpoint.
func TestResumeColumnsDrivePlacementAndPayload(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `["origin-img","current-img"]`, "origin-img")
	rex(t, st, `UPDATE instances SET resume_image_version='origin-img', resume_checkpoint='checkpoints/nh-00000000/' WHERE id=$1`, rinst)

	placed, err := s.placeOne(ctx, rinst, placeOpts{}) // plain ticker-pass call
	if err != nil {
		t.Fatalf("placeOne: %v", err)
	}
	if !placed {
		t.Fatal("resume-pending row should place on the compatible host")
	}
	if got := rstr(t, st, `SELECT image_version FROM instances WHERE id=$1`, rinst); got != "origin-img" {
		t.Fatalf("resume must stamp the ORIGIN image, got %s", got)
	}
	if got := rstr(t, st, `SELECT payload->>'restore_checkpoint' FROM commands WHERE instance_id=$1`, rinst); got != "checkpoints/nh-00000000/" {
		t.Fatalf("CREATE payload restore_checkpoint: %s", got)
	}
}

// Column-driven resume respects the compat filter via the ticker pass too.
func TestResumeColumnsRejectIncompatibleHost(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `["current-img"]`, "origin-img")
	rex(t, st, `UPDATE instances SET resume_image_version='origin-img', resume_checkpoint='checkpoints/nh-00000000/' WHERE id=$1`, rinst)

	placed, err := s.placeOne(ctx, rinst, placeOpts{})
	if err != nil {
		t.Fatalf("placeOne: %v", err)
	}
	if placed {
		t.Fatal("resume-pending row must not place onto a host missing the origin image")
	}
}

// Byte-identical guard: a normal create's payload has NO restore_checkpoint key.
func TestNormalCreatePayloadHasNoRestoreKey(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `[]`, "ignored")

	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || !placed {
		t.Fatalf("placeOne: placed=%v err=%v", placed, err)
	}
	if got := rstr(t, st, `SELECT (payload ? 'restore_checkpoint')::text FROM commands WHERE instance_id=$1`, rinst); got != "false" {
		t.Fatalf("normal CREATE payload must not contain restore_checkpoint, got key-present=%s", got)
	}
}

// Quarantine (Track S #5, Q3): a quarantined host receives NO placements, even
// for normal creates; clearing it restores placement.
func TestQuarantinedHostGetsNoPlacement(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `[]`, "ignored")
	rex(t, st, `UPDATE hosts SET quarantined_at=now() WHERE id=$1`, rhost)

	placed, err := s.placeOne(ctx, rinst, placeOpts{})
	if err != nil {
		t.Fatalf("placeOne: %v", err)
	}
	if placed {
		t.Fatal("quarantined host must not receive placements")
	}
	rex(t, st, `UPDATE hosts SET quarantined_at=NULL WHERE id=$1`, rhost) // founder-cleared
	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || !placed {
		t.Fatalf("cleared host must place again: placed=%v err=%v", placed, err)
	}
}

// Trusted tier (Track S #6, Q4): a trusted instance places only on an attested
// host in good standing; a normal instance is unaffected by attestation state.
func TestTrustedTierConstraint(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `[]`, "ignored")
	rex(t, st, `UPDATE instances SET trusted=true WHERE id=$1`, rinst)

	// Host not attested (NULL) -> no placement for a trusted instance.
	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || placed {
		t.Fatalf("trusted must not place on unattested host: placed=%v err=%v", placed, err)
	}
	// Attested but reputation below the bar -> still no.
	rex(t, st, `UPDATE hosts SET attested_ok=true, reputation=79 WHERE id=$1`, rhost)
	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || placed {
		t.Fatalf("trusted must not place below the reputation bar: placed=%v err=%v", placed, err)
	}
	// Good standing -> places.
	rex(t, st, `UPDATE hosts SET reputation=100 WHERE id=$1`, rhost)
	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || !placed {
		t.Fatalf("trusted must place on attested host in good standing: placed=%v err=%v", placed, err)
	}
}

// Normal creates ignore attestation state entirely (byte-identical guard).
func TestNormalCreateIgnoresAttestation(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `[]`, "ignored")
	rex(t, st, `UPDATE hosts SET attested_ok=false, reputation=0 WHERE id=$1`, rhost)

	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || !placed {
		t.Fatalf("normal create must ignore attestation: placed=%v err=%v", placed, err)
	}
}

// Δ2 (encryption default-ON): the data volume is stamped on the row, rides the
// CREATE payload, and counts against the R-15 disk budget.
func TestDataDiskStampedAndBudgeted(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `[]`, "ignored")
	s.DataDiskGB = 100

	// Budget too small for OS disk + data volume -> no placement.
	// (rtx4090.1x OS disk from migrations; budget = OS+50 leaves <100 for data.)
	var osDisk int
	if err := st.Pool.QueryRow(ctx, `SELECT disk_gb FROM instance_types WHERE id='rtx4090.1x'`).Scan(&osDisk); err != nil {
		t.Fatal(err)
	}
	rex(t, st, `UPDATE hosts SET disk_budget_gb=$2 WHERE id=$1`, rhost, osDisk+50)
	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || placed {
		t.Fatalf("data volume must count against the disk budget: placed=%v err=%v", placed, err)
	}

	// Budget fits both -> placed, size stamped, payload carries it.
	rex(t, st, `UPDATE hosts SET disk_budget_gb=$2 WHERE id=$1`, rhost, osDisk+100)
	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || !placed {
		t.Fatalf("placeOne: placed=%v err=%v", placed, err)
	}
	if got := rstr(t, st, `SELECT data_disk_gb::text FROM instances WHERE id=$1`, rinst); got != "100" {
		t.Fatalf("data_disk_gb must be stamped, got %s", got)
	}
	if got := rstr(t, st, `SELECT payload->>'data_disk_gb' FROM commands WHERE instance_id=$1`, rinst); got != "100" {
		t.Fatalf("payload data_disk_gb: %s", got)
	}
}

// A re-placed instance keeps its stamped data-volume size even if the fleet
// default changed (resume restores into an equal-sized volume).
func TestDataDiskStableAcrossReplace(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `[]`, "ignored")
	rex(t, st, `UPDATE instances SET data_disk_gb=100 WHERE id=$1`, rinst)
	s.DataDiskGB = 250 // fleet default moved on

	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || !placed {
		t.Fatalf("placeOne: placed=%v err=%v", placed, err)
	}
	if got := rstr(t, st, `SELECT payload->>'data_disk_gb' FROM commands WHERE instance_id=$1`, rinst); got != "100" {
		t.Fatalf("re-place must keep the stamped size, got %s", got)
	}
}

// Availability windows (HOST-3): a host outside its serving window receives no
// placement; a null/always-on window places normally.
func TestAvailabilityWindowGatesPlacement(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `[]`, "ignored")

	// A window that never matches "now" (a fixed far-past single minute is hard;
	// instead pause the host with an explicit empty window).
	rex(t, st, `UPDATE hosts SET availability='{"windows":[]}'::jsonb WHERE id=$1`, rhost)
	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || placed {
		t.Fatalf("paused host must get no placement: placed=%v err=%v", placed, err)
	}

	// Clear to always-on → places.
	rex(t, st, `UPDATE hosts SET availability=NULL WHERE id=$1`, rhost)
	if placed, err := s.placeOne(ctx, rinst, placeOpts{}); err != nil || !placed {
		t.Fatalf("always-on host must place: placed=%v err=%v", placed, err)
	}
}

// An admin pin bypasses the availability window (deliberate founder placement).
func TestAvailabilityPinBypass(t *testing.T) {
	st, s := rsetup(t)
	ctx := context.Background()
	seedFleet(t, st, `[]`, "ignored")
	rex(t, st, `UPDATE hosts SET status='DRAINING', availability='{"windows":[]}'::jsonb WHERE id=$1`, rhost)

	if placed, err := s.placeOne(ctx, rinst, placeOpts{pinHostID: rhost}); err != nil || !placed {
		t.Fatalf("admin pin must bypass the availability window: placed=%v err=%v", placed, err)
	}
}

func TestCompatClass(t *testing.T) {
	if got := CompatClass("rtx4090.1x", "img-v2"); got != "rtx4090.1x@img-v2" {
		t.Fatalf("CompatClass: %s", got)
	}
}
