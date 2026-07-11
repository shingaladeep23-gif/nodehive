// Package scheduler implements §2.1: ONE goroutine, placements serialized,
// triggered inline after create (Nudge) and every interval over the REQUESTED
// partial index, oldest-first.
package scheduler

import (
	"context"
	"log"
	"time"

	"nodehive/controlplane/internal/domain"
	"nodehive/controlplane/internal/store"
)

type nudgeReq struct {
	instanceID string
	pinHostID  string // R-13 admin pin; empty = spread-first
}

type Scheduler struct {
	St       *store.Store
	Interval time.Duration
	// DataDiskGB, when > 0, tells the agent to attach a separate encrypted data
	// volume (vdb) of this size to every new VM (the renter LUKS-encrypts it with
	// their own passphrase over SSH). 0 = feature off (default), set from
	// NH_DATA_DISK_GB. Product/pricing may later source this per launch class.
	DataDiskGB int
	nudge      chan nudgeReq
}

func New(st *store.Store, interval time.Duration) *Scheduler {
	return &Scheduler{St: st, Interval: interval, nudge: make(chan nudgeReq, 64)}
}

// DataVolumeGB exposes the fleet data-volume default to the HTTP layer
// (availability math + dashboard copy) — the server.Nudger seam.
func (s *Scheduler) DataVolumeGB() int { return s.DataDiskGB }

// Nudge triggers an inline placement attempt for one instance (create path).
// pinHostID is honored only when the API layer verified is_admin (R-13); a pin
// is not persisted — on process restart a pinned-but-unplaced instance falls
// back to spread-first.
func (s *Scheduler) Nudge(instanceID, pinHostID string) {
	select {
	case s.nudge <- nudgeReq{instanceID, pinHostID}:
	default: // queue full; the ticker pass will pick it up
	}
}

func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-s.nudge:
			if _, err := s.placeOne(ctx, n.instanceID, placeOpts{pinHostID: n.pinHostID}); err != nil {
				log.Printf("scheduler: place %s: %v", n.instanceID, err)
			}
		case <-t.C:
			if err := s.PlacePending(ctx); err != nil {
				log.Printf("scheduler: pass: %v", err)
			}
		}
	}
}

// PlacePending places all REQUESTED instances oldest-first (spread-first rank).
func (s *Scheduler) PlacePending(ctx context.Context) error {
	rows, err := s.St.Pool.Query(ctx,
		`SELECT id::text FROM instances WHERE state='REQUESTED' ORDER BY created_at ASC LIMIT 100`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if _, err := s.placeOne(ctx, id, placeOpts{}); err != nil {
			log.Printf("scheduler: place %s: %v", id, err)
		}
	}
	return nil
}

type candidate struct {
	hostID       string
	blockStart   int
	blockSize    int
	cursor       int
	availability []byte // host serving schedule (HOST-3); nil = always available
}

// placeOpts carries the optional constraints of a placement attempt.
type placeOpts struct {
	pinHostID string // R-13 admin pin; empty = spread-first
	// requireImageVersion pins placement to hosts whose images_ok contains this
	// exact image (the resume-compatibility key: same instance_type ⇒ same GPU
	// model, same image ⇒ same driver/CUDA). Empty = normal create: use CURRENT
	// and do NOT constrain on images_ok (byte-identical to the pre-feature path).
	requireImageVersion string
}

// CompatClass is the resume-compatibility key of an instance: two instances with
// the same class can resume each other's checkpoints. GPU model is fixed by the
// instance type; driver/CUDA are baked into the image. Used by the resume path
// (Track S #4) and its tests.
func CompatClass(instanceTypeID, imageVersion string) string {
	return instanceTypeID + "@" + imageVersion
}

// PlaceResume places a REQUESTED instance onto a host that is still holding the
// given image (the resume-compatibility constraint). Entry point for the resume
// orchestration (Track S #4); the caller re-REQUESTs the instance first.
func (s *Scheduler) PlaceResume(ctx context.Context, instanceID, imageVersion string) (bool, error) {
	return s.placeOne(ctx, instanceID, placeOpts{requireImageVersion: imageVersion})
}

// placeOne runs the §2.1 eligibility filter + allocation transaction for one
// REQUESTED instance. Constraint violations roll back and try the next host.
func (s *Scheduler) placeOne(ctx context.Context, instanceID string, opts placeOpts) (bool, error) {
	pinHostID := opts.pinHostID
	var (
		typeID, sshKey          string
		vcpus, ramMB, diskGB    int
		state                   string
		delReq, trusted         bool
		pinned                  *string
		resumeImage, resumeCkpt *string
		stampedDataDisk         *int
	)
	err := s.St.Pool.QueryRow(ctx, `SELECT i.state, i.instance_type_id, i.ssh_public_key, i.delete_requested,
		i.trusted, i.pinned_host_id::text, i.resume_image_version, i.resume_checkpoint, i.data_disk_gb,
		t.vcpus, t.ram_mb, t.disk_gb
		FROM instances i JOIN instance_types t ON t.id=i.instance_type_id WHERE i.id=$1`, instanceID).
		Scan(&state, &typeID, &sshKey, &delReq, &trusted, &pinned, &resumeImage, &resumeCkpt, &stampedDataDisk,
			&vcpus, &ramMB, &diskGB)
	if err != nil {
		return false, err
	}
	// Data-volume size: a re-placed instance (requeue/resume) keeps its stamped
	// size even if the fleet default has since changed; first placement takes
	// the fleet default. 0 = no data volume (pre-Δ2 behavior).
	dataDiskGB := s.DataDiskGB
	if stampedDataDisk != nil {
		dataDiskGB = *stampedDataDisk
	}
	// A resume-pending row (Track S #4) carries its own placement constraint: the
	// origin image. An explicit PlaceResume call overrides; normal rows have NULL
	// columns and take the unchanged path.
	if opts.requireImageVersion == "" && resumeImage != nil {
		opts.requireImageVersion = *resumeImage
	}
	if state != domain.StateRequested {
		return false, nil
	}
	if delReq {
		// REQUESTED + delete -> DESTROYED (§4.1); never place a doomed instance
		// (audit D-3: covers the host-offline requeue race).
		if _, err := s.St.Pool.Exec(ctx, `UPDATE instances SET state='DESTROYED', destroyed_at=now(), updated_at=now()
			WHERE id=$1 AND state='REQUESTED'`, instanceID); err != nil {
			return false, err
		}
		_ = store.InsertEvent(ctx, s.St.Pool, "system", "", "instance", instanceID, "instance.destroyed", nil)
		return false, nil
	}
	// R-13 pin: the persisted column survives restarts; an explicit nudge pin
	// (same create request) takes precedence but is always equal in practice.
	if pinHostID == "" && pinned != nil {
		pinHostID = *pinned
	}

	// image_version stamped from images.CURRENT (R-10); no CURRENT image = not
	// placeable. A resume pins the ORIGIN image instead of CURRENT so the
	// checkpoint lands on a driver/CUDA-compatible host (and is not blocked when
	// CURRENT has since advanced).
	imageVersion := opts.requireImageVersion
	if imageVersion == "" {
		if err := s.St.Pool.QueryRow(ctx, `SELECT filename FROM images WHERE status='CURRENT'`).Scan(&imageVersion); err != nil {
			return false, nil
		}
	}

	// Eligibility: ONLINE + heartbeat <60 s + type match + >=1 AVAILABLE GPU +
	// R-15 disk clause (reserve-as-if-full + disk_free_gb > 75). Admin pin (R-13)
	// bypasses spread-first and the ONLINE requirement (DRAINING allowed); all
	// other checks still apply. Rank: active count ASC, created_at ASC.
	rows, err := s.St.Pool.Query(ctx, `
		SELECT h.id::text, h.port_block_start, h.port_block_size,
		       COALESCE(h.port_cursor, h.port_block_start - 1), h.availability
		FROM hosts h
		WHERE h.instance_type_id = $1
		  AND h.last_heartbeat_at > now() - interval '60 seconds'
		  AND ( ($2 <> '' AND h.id = $2::uuid AND h.status IN ('ONLINE','DRAINING'))
		     OR ($2 = ''  AND h.status = 'ONLINE') )
		  AND EXISTS (SELECT 1 FROM gpus g WHERE g.host_id = h.id AND g.status = 'AVAILABLE')
		  AND COALESCE(h.disk_free_gb, 0) > 75
		  -- Resume-compatibility ($4): when set, the host must already hold the
		  -- origin image. Empty (normal create) is a no-op — path unchanged.
		  AND ( $4 = '' OR h.images_ok @> to_jsonb($4::text) )
		  -- Quarantine (Track S #5, Q3): a quarantined host never receives
		  -- placements, trusted or not. NULL (the fleet-wide default) is a no-op.
		  AND h.quarantined_at IS NULL
		  -- Trusted tier ($5, Track S #6 / Q4): only attested hosts in good
		  -- standing. false (normal create, the default) is a no-op.
		  AND ( $5 = false OR (h.attested_ok IS TRUE AND h.reputation >= 80) )
		  -- R-15 disk clause: OS disks + stamped data volumes (Δ2) of active
		  -- instances, plus this instance's own OS + data disk.
		  AND COALESCE((SELECT SUM(t2.disk_gb + COALESCE(i2.data_disk_gb, 0)) FROM instances i2
		                JOIN instance_types t2 ON t2.id = i2.instance_type_id
		                WHERE i2.host_id = h.id AND i2.state NOT IN ('DESTROYED','FAILED')), 0) + $3 <= h.disk_budget_gb
		ORDER BY (SELECT count(*) FROM instances i3 WHERE i3.host_id = h.id
		          AND i3.state NOT IN ('DESTROYED','FAILED')) ASC,
		         h.created_at ASC`,
		typeID, pinHostID, diskGB+dataDiskGB, opts.requireImageVersion, trusted)
	if err != nil {
		return false, err
	}
	var cands []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.hostID, &c.blockStart, &c.blockSize, &c.cursor, &c.availability); err != nil {
			rows.Close()
			return false, err
		}
		cands = append(cands, c)
	}
	rows.Close()

	restoreCkpt := ""
	if resumeCkpt != nil {
		restoreCkpt = *resumeCkpt
	}
	now := time.Now().UTC()
	for _, c := range cands {
		// HOST-3 availability: skip a host outside its serving window (an admin
		// pin bypasses it — the founder is placing deliberately). Running
		// instances are unaffected; if the host powers off at window close the
		// resume path handles it.
		if pinHostID == "" && !domain.AvailableAt(c.availability, now) {
			continue
		}
		placed, err := s.allocate(ctx, instanceID, c, imageVersion, sshKey, restoreCkpt, vcpus, ramMB, diskGB, dataDiskGB)
		if err != nil {
			log.Printf("scheduler: allocate on %s: %v (trying next host)", c.hostID, err)
			continue
		}
		if placed {
			return true, nil
		}
	}
	return false, nil // stays REQUESTED; retried next pass; 10-min sweeper bounds it
}

// allocate is the single allocation transaction of §2.1 scheduler step 6.
// restoreCheckpoint, when non-empty, rides the CREATE payload (resume re-place);
// empty keeps the payload byte-identical to a normal create. dataDiskGB is
// stamped on the row (budget accounting + resume-size stability, Δ2).
func (s *Scheduler) allocate(ctx context.Context, instanceID string, c candidate, imageVersion, sshKey, restoreCheckpoint string, vcpus, ramMB, diskGB, dataDiskGB int) (bool, error) {
	tx, err := s.St.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// Lowest pci_address among AVAILABLE GPUs on the chosen host.
	var gpuID, pciAddr string
	err = tx.QueryRow(ctx, `SELECT id::text, pci_address FROM gpus
		WHERE host_id=$1 AND status='AVAILABLE' ORDER BY pci_address ASC LIMIT 1 FOR UPDATE SKIP LOCKED`,
		c.hostID).Scan(&gpuID, &pciAddr)
	if err != nil {
		return false, nil // raced away; next host
	}

	// Port by per-host cursor (R-11), skipping active-instance ports.
	prow, err := tx.Query(ctx, `SELECT ssh_port FROM instances
		WHERE host_id=$1 AND ssh_port IS NOT NULL AND state NOT IN ('DESTROYED','FAILED')`, c.hostID)
	if err != nil {
		return false, err
	}
	var active []int
	for prow.Next() {
		var p int
		if err := prow.Scan(&p); err != nil {
			prow.Close()
			return false, err
		}
		active = append(active, p)
	}
	prow.Close()
	port, ok := NextPort(c.cursor, c.blockStart, c.blockSize, active)
	if !ok {
		return false, nil // block exhausted
	}

	if _, err := tx.Exec(ctx, `UPDATE gpus SET status='ALLOCATED' WHERE id=$1 AND status='AVAILABLE'`, gpuID); err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `UPDATE instances
		SET state='SCHEDULED', host_id=$2, gpu_id=$3, ssh_port=$4, image_version=$5,
		    data_disk_gb=$6, placement_attempts=placement_attempts+1, updated_at=now()
		WHERE id=$1 AND state='REQUESTED'`,
		instanceID, c.hostID, gpuID, port, imageVersion, dataDiskGB)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() != 1 {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE hosts SET port_cursor=$2, updated_at=now() WHERE id=$1`, c.hostID, port); err != nil {
		return false, err
	}
	payload := map[string]any{
		"vm_name":         instanceID,
		"image_version":   imageVersion,
		"ssh_public_key":  sshKey,
		"gpu_pci_address": pciAddr,
		"ssh_port":        port,
		"vcpus":           vcpus,
		"ram_mb":          ramMB,
		"disk_gb":         diskGB,
		"data_disk_gb":    dataDiskGB,
	}
	if restoreCheckpoint != "" {
		payload["restore_checkpoint"] = restoreCheckpoint
	}
	if _, err := store.InsertCommand(ctx, tx, c.hostID, instanceID, domain.CmdCreateVM, payload); err != nil {
		return false, err
	}
	if err := store.InsertEvent(ctx, tx, "system", "", "instance", instanceID, "instance.scheduled",
		map[string]any{"host_id": c.hostID, "ssh_port": port, "image_version": imageVersion}); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
