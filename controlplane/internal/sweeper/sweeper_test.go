package sweeper

import (
	"context"
	"os"
	"testing"
	"time"

	"nodehive/controlplane/internal/mailer"
	"nodehive/controlplane/internal/store"
)

// Injected-clock sweeper tests (the sweeper had no tests; stepOfflineFlip,
// requeueUnackedCreates and the R2 deadHostExit paths drive every host-death
// honest-failure transition). Requires DATABASE_URL (scratch DB; resets schema).
// RunPass takes `now`, so thresholds are crossed by choosing now — no SQL skew.

var base = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

func setup(t *testing.T) (*store.Store, *Sweeper) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set; skipping sweeper tests")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := st.Pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	dir := "../../../migrations"
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("migrations dir not found at %s", dir)
	}
	if err := st.Migrate(ctx, dir); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { st.Pool.Close() })
	return st, New(st, time.Second)
}

func ex(t *testing.T, st *store.Store, sql string, args ...any) {
	t.Helper()
	if _, err := st.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

func str(t *testing.T, st *store.Store, sql string, args ...any) string {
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
	acct = "00000000-0000-7000-8000-0000000000a1"
	host = "00000000-0000-7000-8000-0000000000b1"
	gpu  = "00000000-0000-7000-8000-0000000000c1"
	inst = "00000000-0000-7000-8000-0000000000d1"
	cmd  = "00000000-0000-7000-8000-0000000000e1"
)

func seedAccount(t *testing.T, st *store.Store) {
	ex(t, st, `INSERT INTO accounts (id, email, password_hash) VALUES ($1,'sweep@test','x')`, acct)
}
func seedHost(t *testing.T, st *store.Store, status string, lastHB time.Time, portStart int) {
	ex(t, st, `INSERT INTO hosts (id, name, status, instance_type_id, port_block_start, disk_budget_gb, last_heartbeat_at)
		VALUES ($1,'sweep-host',$2,'rtx4090.1x',$3,1000,$4)`, host, status, portStart, lastHB)
}
func seedGPU(t *testing.T, st *store.Store, status string) {
	ex(t, st, `INSERT INTO gpus (id, host_id, pci_address, model, vram_mb, status)
		VALUES ($1,$2,'0000:01:00.0','RTX 4090 24GB',24576,$3)`, gpu, host, status)
}

// stepOfflineFlip + requeueUnackedCreates (GAP 4c): host silent >60s -> OFFLINE;
// its un-ACKED CREATE_VM -> FAILED(host_offline); instance -> REQUESTED, GPU freed, port freed.
func TestSweeperOfflineFlipRequeue(t *testing.T) {
	st, s := setup(t)
	ctx := context.Background()
	seedAccount(t, st)
	seedHost(t, st, "ONLINE", base, 20000)
	seedGPU(t, st, "ALLOCATED")
	ex(t, st, `INSERT INTO instances (id, account_id, state, instance_type_id, image_version, ssh_public_key, host_id, gpu_id, ssh_port)
		VALUES ($1,$2,'SCHEDULED','rtx4090.1x','img','k',$3,$4,20000)`, inst, acct, host, gpu)
	ex(t, st, `INSERT INTO commands (id, host_id, instance_id, type, payload, status, max_attempts)
		VALUES ($1,$2,$3,'CREATE_VM','{}','PENDING',3)`, cmd, host, inst)

	if err := s.RunPass(ctx, base.Add(61*time.Second)); err != nil {
		t.Fatalf("RunPass: %v", err)
	}

	if got := str(t, st, `SELECT status FROM hosts WHERE id=$1`, host); got != "OFFLINE" {
		t.Fatalf("host should flip OFFLINE at 61s, got %s", got)
	}
	if got := str(t, st, `SELECT status FROM commands WHERE id=$1`, cmd); got != "FAILED" {
		t.Fatalf("un-ACKED CREATE should FAIL, got %s", got)
	}
	if got := str(t, st, `SELECT error_message FROM commands WHERE id=$1`, cmd); got != "host_offline" {
		t.Fatalf("command error should be host_offline, got %s", got)
	}
	if got := str(t, st, `SELECT state FROM instances WHERE id=$1`, inst); got != "REQUESTED" {
		t.Fatalf("instance should requeue to REQUESTED, got %s", got)
	}
	if got := str(t, st, `SELECT ssh_port::text FROM instances WHERE id=$1`, inst); got != "<null>" {
		t.Fatalf("port should be freed, got %s", got)
	}
	if got := str(t, st, `SELECT status FROM gpus WHERE id=$1`, gpu); got != "AVAILABLE" {
		t.Fatalf("GPU should be freed to AVAILABLE, got %s", got)
	}
}

// Negative: at 59s the host must NOT flip.
func TestSweeperNoFlipBefore60s(t *testing.T) {
	st, s := setup(t)
	seedAccount(t, st)
	seedHost(t, st, "ONLINE", base, 20000)
	if err := s.RunPass(context.Background(), base.Add(59*time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := str(t, st, `SELECT status FROM hosts WHERE id=$1`, host); got != "ONLINE" {
		t.Fatalf("host must stay ONLINE at 59s, got %s", got)
	}
}

// R2 deadHostExit (GAP 4d): PROVISIONING + host unreachable >30min -> FAILED
// (host_lost_mid_provision), GPU -> FAULTY (never reallocate).
func TestSweeperDeadHostProvisioning30min(t *testing.T) {
	st, s := setup(t)
	ctx := context.Background()
	seedAccount(t, st)
	seedHost(t, st, "ONLINE", base, 20000)
	seedGPU(t, st, "ALLOCATED")
	ex(t, st, `INSERT INTO instances (id, account_id, state, instance_type_id, image_version, ssh_public_key, host_id, gpu_id, ssh_port)
		VALUES ($1,$2,'PROVISIONING','rtx4090.1x','img','k',$3,$4,20000)`, inst, acct, host, gpu)

	if err := s.RunPass(ctx, base.Add(31*time.Minute)); err != nil {
		t.Fatalf("RunPass: %v", err)
	}
	if got := str(t, st, `SELECT state FROM instances WHERE id=$1`, inst); got != "FAILED" {
		t.Fatalf("PROVISIONING on dead host >30min should FAIL, got %s", got)
	}
	if got := str(t, st, `SELECT error_message FROM instances WHERE id=$1`, inst); got != "host_lost_mid_provision" {
		t.Fatalf("error should be host_lost_mid_provision, got %s", got)
	}
	if got := str(t, st, `SELECT status FROM gpus WHERE id=$1`, gpu); got != "FAULTY" {
		t.Fatalf("GPU must be quarantined FAULTY, got %s", got)
	}
}

// Negative: PROVISIONING on a host stale only 29min must NOT exit.
func TestSweeperProvisioningHeldBefore30min(t *testing.T) {
	st, s := setup(t)
	seedAccount(t, st)
	seedHost(t, st, "OFFLINE", base, 20000)
	seedGPU(t, st, "ALLOCATED")
	ex(t, st, `INSERT INTO instances (id, account_id, state, instance_type_id, image_version, ssh_public_key, host_id, gpu_id, ssh_port)
		VALUES ($1,$2,'PROVISIONING','rtx4090.1x','img','k',$3,$4,20000)`, inst, acct, host, gpu)
	if err := s.RunPass(context.Background(), base.Add(29*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := str(t, st, `SELECT state FROM instances WHERE id=$1`, inst); got != "PROVISIONING" {
		t.Fatalf("must hold PROVISIONING at 29min, got %s", got)
	}
}

// Track S #4 resume (stepResumeHostLoss): RUNNING instance on a host silent
// longer than ResumeAfter -> re-REQUESTED with the resume columns stamped, GPU
// freed, in-flight command failed, event + renter notice emitted.
func TestSweeperResumeHostLoss(t *testing.T) {
	st, s := setup(t)
	ctx := context.Background()
	s.ResumeAfter = 5 * time.Minute
	capt := &mailer.Capture{}
	s.Mail = capt
	seedAccount(t, st)
	seedHost(t, st, "ONLINE", base, 20000)
	seedGPU(t, st, "ALLOCATED")
	ex(t, st, `INSERT INTO instances (id, account_id, name, state, instance_type_id, image_version, ssh_public_key, host_id, gpu_id, ssh_port, placement_attempts, pinned_host_id)
		VALUES ($1,$2,'my-vm','RUNNING','rtx4090.1x','img-v1','k',$3,$4,20000,2,$3)`, inst, acct, host, gpu)
	// In-flight REBOOT held by the dead host: must be failed so the one-in-flight
	// slot frees for the resume CREATE.
	ex(t, st, `INSERT INTO commands (id, host_id, instance_id, type, payload, status, max_attempts, acked_at)
		VALUES ($1,$2,$3,'REBOOT_VM','{}','ACKED',3,$4)`, cmd, host, inst, base)

	if err := s.RunPass(ctx, base.Add(6*time.Minute)); err != nil {
		t.Fatalf("RunPass: %v", err)
	}

	if got := str(t, st, `SELECT state FROM instances WHERE id=$1`, inst); got != "REQUESTED" {
		t.Fatalf("RUNNING on dead host should re-REQUEST, got %s", got)
	}
	if got := str(t, st, `SELECT resume_image_version FROM instances WHERE id=$1`, inst); got != "img-v1" {
		t.Fatalf("resume_image_version should pin the origin image, got %s", got)
	}
	if got := str(t, st, `SELECT resume_checkpoint FROM instances WHERE id=$1`, inst); got != "checkpoints/nh-00000000/" {
		t.Fatalf("resume_checkpoint prefix wrong: %s", got)
	}
	if got := str(t, st, `SELECT host_id::text FROM instances WHERE id=$1`, inst); got != "<null>" {
		t.Fatalf("host should be cleared, got %s", got)
	}
	if got := str(t, st, `SELECT pinned_host_id::text FROM instances WHERE id=$1`, inst); got != "<null>" {
		t.Fatalf("R-13 pin must not survive a resume (would pin to the dead host), got %s", got)
	}
	if got := str(t, st, `SELECT placement_attempts::text FROM instances WHERE id=$1`, inst); got != "0" {
		t.Fatalf("placement budget must reset for the resume, got %s", got)
	}
	if got := str(t, st, `SELECT status FROM gpus WHERE id=$1`, gpu); got != "AVAILABLE" {
		t.Fatalf("GPU should be freed, got %s", got)
	}
	if got := str(t, st, `SELECT status FROM commands WHERE id=$1`, cmd); got != "FAILED" {
		t.Fatalf("in-flight command must fail, got %s", got)
	}
	if got := str(t, st, `SELECT error_message FROM commands WHERE id=$1`, cmd); got != "host_offline_resume" {
		t.Fatalf("command error: %s", got)
	}
	var events int
	_ = st.Pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE entity_id=$1 AND event_type='instance.resuming'`, inst).Scan(&events)
	if events != 1 {
		t.Fatalf("expected 1 instance.resuming event, got %d", events)
	}
	if capt.ResumeNoticeCount() != 1 {
		t.Fatalf("expected 1 renter resume notice, got %d", capt.ResumeNoticeCount())
	}
	// Idempotent: a second pass finds no RUNNING row; nothing double-fires.
	if err := s.RunPass(ctx, base.Add(7*time.Minute)); err != nil {
		t.Fatalf("second RunPass: %v", err)
	}
	_ = st.Pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE entity_id=$1 AND event_type='instance.resuming'`, inst).Scan(&events)
	if events != 1 {
		t.Fatalf("resume must not double-fire, got %d events", events)
	}
}

// Flag off (default): a RUNNING instance on a dead host is left alone — the
// pre-feature behavior, byte-identical.
func TestSweeperResumeOffByDefault(t *testing.T) {
	st, s := setup(t)
	seedAccount(t, st)
	seedHost(t, st, "ONLINE", base, 20000)
	seedGPU(t, st, "ALLOCATED")
	ex(t, st, `INSERT INTO instances (id, account_id, state, instance_type_id, image_version, ssh_public_key, host_id, gpu_id, ssh_port)
		VALUES ($1,$2,'RUNNING','rtx4090.1x','img-v1','k',$3,$4,20000)`, inst, acct, host, gpu)
	if err := s.RunPass(context.Background(), base.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := str(t, st, `SELECT state FROM instances WHERE id=$1`, inst); got != "RUNNING" {
		t.Fatalf("resume off: instance must stay RUNNING, got %s", got)
	}
}

// Below the threshold, or marked for deletion: no resume.
func TestSweeperResumeHoldsAndSkipsDeleteRequested(t *testing.T) {
	st, s := setup(t)
	ctx := context.Background()
	s.ResumeAfter = 5 * time.Minute
	seedAccount(t, st)
	seedHost(t, st, "ONLINE", base, 20000)
	seedGPU(t, st, "ALLOCATED")
	ex(t, st, `INSERT INTO instances (id, account_id, state, instance_type_id, image_version, ssh_public_key, host_id, gpu_id, ssh_port)
		VALUES ($1,$2,'RUNNING','rtx4090.1x','img-v1','k',$3,$4,20000)`, inst, acct, host, gpu)

	if err := s.RunPass(ctx, base.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := str(t, st, `SELECT state FROM instances WHERE id=$1`, inst); got != "RUNNING" {
		t.Fatalf("must hold below ResumeAfter, got %s", got)
	}

	ex(t, st, `UPDATE instances SET delete_requested=true WHERE id=$1`, inst)
	if err := s.RunPass(ctx, base.Add(6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := str(t, st, `SELECT state FROM instances WHERE id=$1`, inst); got != "RUNNING" {
		t.Fatalf("delete_requested rows are the delete path's, not resume's, got %s", got)
	}
}

// no_capacity honest failure (corroborates the e2e at the unit level): REQUESTED
// past requeue_deadline -> FAILED(no_capacity).
func TestSweeperNoCapacityAt10min(t *testing.T) {
	st, s := setup(t)
	ctx := context.Background()
	seedAccount(t, st)
	ex(t, st, `INSERT INTO instances (id, account_id, state, instance_type_id, ssh_public_key, requeue_deadline)
		VALUES ($1,$2,'REQUESTED','rtx4090.1x','k',$3)`, inst, acct, base)
	if err := s.RunPass(ctx, base.Add(time.Second)); err != nil {
		t.Fatalf("RunPass: %v", err)
	}
	if got := str(t, st, `SELECT state FROM instances WHERE id=$1`, inst); got != "FAILED" {
		t.Fatalf("REQUESTED past deadline should FAIL, got %s", got)
	}
	if got := str(t, st, `SELECT error_message FROM instances WHERE id=$1`, inst); got != "no_capacity" {
		t.Fatalf("error should be no_capacity, got %s", got)
	}
}
