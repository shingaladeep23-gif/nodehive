// Package sweeper implements the §2.1 sweepers: idempotent single UPDATEs,
// restart-safe, injected clock (RunPass(now)) so tests compress deadlines via
// SQL skew rather than app backdoors.
package sweeper

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"nodehive/controlplane/internal/domain"
	"nodehive/controlplane/internal/mailer"
	"nodehive/controlplane/internal/store"
)

type Sweeper struct {
	St       *store.Store
	Interval time.Duration
	// ResumeAfter, when > 0, enables the Track S #4 resume step: a RUNNING
	// instance whose host heartbeat is staler than this is re-REQUESTed under the
	// PlaceResume constraint (design/execution/track-s-checkpoint-resume.md §2).
	// 0 (default, NH_RESUME_AFTER_S unset) keeps pre-feature behavior: RUNNING
	// instances on a dead host are left alone.
	ResumeAfter time.Duration
	// Mail sends the renter resume notice; nil skips notification (tests/off).
	Mail mailer.Mailer
}

func New(st *store.Store, interval time.Duration) *Sweeper {
	return &Sweeper{St: st, Interval: interval}
}

func (s *Sweeper) Run(ctx context.Context) {
	t := time.NewTicker(s.Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.RunPass(ctx, time.Now().UTC()); err != nil {
				log.Printf("sweeper: %v", err)
			}
		}
	}
}

// RunPass executes sweeper steps 2–6 of §2.1 (step 1, placement, is the
// scheduler's own ticker). Steps run independently — one failing step must not
// silence the rest (audit R-5); errors are joined for the log.
func (s *Sweeper) RunPass(ctx context.Context, now time.Time) error {
	var errs []error
	for _, step := range []struct {
		name string
		fn   func(context.Context, time.Time) error
	}{
		{"no_capacity", s.stepNoCapacity},
		{"acked_timeout", s.stepAckedTimeout},
		{"offline_flip", s.stepOfflineFlip},
		{"purges", s.stepPurges},
		{"dead_host_exits", s.stepDeadHostExits},
		{"resume_host_loss", s.stepResumeHostLoss},
	} {
		if err := step.fn(ctx, now); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", step.name, err))
		}
	}
	return errors.Join(errs...)
}

// stepNoCapacity: REQUESTED past requeue_deadline (10 min) or
// placement_attempts >= 3 -> FAILED(no_capacity). Honest failure at 10 minutes.
// State change + billing-seam event share one tx (audit D-2).
func (s *Sweeper) stepNoCapacity(ctx context.Context, now time.Time) error {
	tx, err := s.St.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	rows, err := tx.Query(ctx, `UPDATE instances
		SET state='FAILED', error_message='no_capacity', updated_at=$1
		WHERE state='REQUESTED' AND (requeue_deadline < $1::timestamptz OR placement_attempts >= 3)
		RETURNING id::text`, now)
	if err != nil {
		return err
	}
	var failed []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		failed = append(failed, id)
	}
	rows.Close()
	for _, id := range failed {
		if err := store.InsertEvent(ctx, tx, "system", "", "instance", id, "instance.failed",
			map[string]any{"error": "no_capacity"}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// stepAckedTimeout: ACKED commands with no result for 10 min -> PENDING if
// attempts<max else FAILED (same terminal logic as an error result; covers
// agent crash / lost responses mid-command).
func (s *Sweeper) stepAckedTimeout(ctx context.Context, now time.Time) error {
	rows, err := s.St.Pool.Query(ctx, `SELECT id::text FROM commands
		WHERE status='ACKED' AND acked_at < $1::timestamptz - interval '10 minutes'`, now)
	if err != nil {
		return err
	}
	var stale []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		stale = append(stale, id)
	}
	rows.Close()
	for _, id := range stale {
		if _, err := s.St.ApplyCommandResult(ctx, id, false, "ack_timeout", nil); err != nil {
			log.Printf("sweeper: ack timeout %s: %v", id, err)
		}
	}
	return nil
}

// stepOfflineFlip: hosts ONLINE silent > 60 s -> OFFLINE; requeue un-ACKED
// CREATE_VMs on each.
func (s *Sweeper) stepOfflineFlip(ctx context.Context, now time.Time) error {
	rows, err := s.St.Pool.Query(ctx, `UPDATE hosts SET status='OFFLINE', updated_at=$1
		WHERE status='ONLINE' AND last_heartbeat_at < $1::timestamptz - interval '60 seconds'
		RETURNING id::text`, now)
	if err != nil {
		return err
	}
	var offline []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		offline = append(offline, id)
	}
	rows.Close()
	for _, hostID := range offline {
		_ = store.InsertEvent(ctx, s.St.Pool, "system", "", "host", hostID, "host.offline", nil)
		if err := s.requeueUnackedCreates(ctx, hostID, now); err != nil {
			log.Printf("sweeper: requeue for offline host %s: %v", hostID, err)
		}
	}
	return nil
}

// stepPurges: expired sessions, email-verification tokens, and device codes.
func (s *Sweeper) stepPurges(ctx context.Context, now time.Time) error {
	if _, err := s.St.Pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at < $1`, now); err != nil {
		return err
	}
	if _, err := s.St.Pool.Exec(ctx, `DELETE FROM email_verifications WHERE expires_at < $1`, now); err != nil {
		return err
	}
	_, err := s.St.Pool.Exec(ctx, `DELETE FROM device_authorizations WHERE expires_at < $1`, now)
	return err
}

// stepDeadHostExits: R2 (R-16), keyed to heartbeat staleness so DRAINING hosts
// are covered too.
func (s *Sweeper) stepDeadHostExits(ctx context.Context, now time.Time) error {
	if err := s.deadHostExit(ctx, now, domain.StateProvisioning, "30 minutes", "host_lost_mid_provision"); err != nil {
		return err
	}
	return s.deadHostExit(ctx, now, domain.StateDeleting, "24 hours", "host_lost_during_delete")
}

// requeueUnackedCreates: un-ACKED (PENDING) CREATE_VM on a dead host -> command
// FAILED(host_offline); GPU + port freed; instance back to REQUESTED — unless
// the customer already asked for deletion, in which case it goes straight to
// DESTROYED (§4.1 REQUESTED+DELETE row; audit D-3). ACKED commands are NOT
// touched: once a host may have started building, never re-place (zombie rule).
func (s *Sweeper) requeueUnackedCreates(ctx context.Context, hostID string, now time.Time) error {
	tx, err := s.St.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	rows, err := tx.Query(ctx, `UPDATE commands SET status='FAILED', error_message='host_offline', finished_at=$2, updated_at=$2
		WHERE host_id=$1 AND type='CREATE_VM' AND status='PENDING'
		RETURNING instance_id::text`, hostID, now)
	if err != nil {
		return err
	}
	var insts []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		insts = append(insts, id)
	}
	rows.Close()
	for _, instID := range insts {
		var gpuID *string
		var delReq bool
		if err := tx.QueryRow(ctx, `SELECT gpu_id::text, delete_requested FROM instances WHERE id=$1 FOR UPDATE`, instID).
			Scan(&gpuID, &delReq); err != nil {
			return err
		}
		if gpuID != nil {
			if _, err := tx.Exec(ctx, `UPDATE gpus SET status='AVAILABLE' WHERE id=$1`, *gpuID); err != nil {
				return err
			}
		}
		if delReq {
			if _, err := tx.Exec(ctx, `UPDATE instances SET state='DESTROYED', destroyed_at=$2, host_id=NULL, gpu_id=NULL, ssh_port=NULL, updated_at=$2
				WHERE id=$1 AND state='SCHEDULED'`, instID, now); err != nil {
				return err
			}
			if err := store.InsertEvent(ctx, tx, "system", "", "instance", instID, "instance.destroyed", nil); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE instances SET state='REQUESTED', host_id=NULL, gpu_id=NULL, ssh_port=NULL, updated_at=$2
			WHERE id=$1 AND state='SCHEDULED'`, instID, now); err != nil {
			return err
		}
		if err := store.InsertEvent(ctx, tx, "system", "", "instance", instID, "instance.requeued",
			map[string]any{"reason": "host_offline"}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// stepResumeHostLoss is the Track S #4 host-loss → resume trigger (feature-
// flagged by ResumeAfter; see the Sweeper field doc). Keyed to heartbeat
// staleness like the R2 exits so DRAINING hosts are covered. delete_requested
// rows are left to the existing delete paths. Per instance, one tx: fail any
// in-flight command (frees the one-in-flight slot; a direct UPDATE, not
// ApplyCommandResult — no instance transition must fire), free the GPU (same
// AVAILABLE semantics as the offline-flip requeue; a dead host is unschedulable
// and R1 cleans the orphan domain if it returns), stamp the resume columns,
// reset the placement budget, and re-REQUEST. The normal scheduler pass then
// places it under the PlaceResume image constraint; no compatible host within
// the fresh 10-min window ⇒ the no_capacity sweeper fails it honestly.
func (s *Sweeper) stepResumeHostLoss(ctx context.Context, now time.Time) error {
	if s.ResumeAfter <= 0 {
		return nil
	}
	rows, err := s.St.Pool.Query(ctx, `SELECT i.id::text, i.host_id::text, a.email, COALESCE(i.name,'')
		FROM instances i
		JOIN hosts h ON h.id = i.host_id
		JOIN accounts a ON a.id = i.account_id
		WHERE i.state='RUNNING' AND i.delete_requested=false
		  AND h.last_heartbeat_at < $1::timestamptz - $2::interval`,
		now, fmt.Sprintf("%d seconds", int(s.ResumeAfter.Seconds())))
	if err != nil {
		return err
	}
	type hit struct{ id, hostID, email, name string }
	var hits []hit
	for rows.Next() {
		var r hit
		if err := rows.Scan(&r.id, &r.hostID, &r.email, &r.name); err != nil {
			rows.Close()
			return err
		}
		hits = append(hits, r)
	}
	rows.Close()
	var errs []error
	for _, r := range hits {
		if err := s.resumeOne(ctx, now, r.id, r.hostID); err != nil {
			errs = append(errs, fmt.Errorf("resume %s: %w", r.id, err))
			continue
		}
		if s.Mail != nil {
			name := r.name
			if name == "" {
				name = r.id
			}
			if err := s.Mail.SendResumeNotice(ctx, r.email, name); err != nil {
				log.Printf("sweeper: resume notice %s: %v", r.id, err)
			}
		}
	}
	return errors.Join(errs...)
}

// resumeOne executes the single resume transaction for one instance.
func (s *Sweeper) resumeOne(ctx context.Context, now time.Time, instanceID, hostID string) error {
	tx, err := s.St.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var (
		state        string
		delReq       bool
		gpuID, image *string
	)
	err = tx.QueryRow(ctx, `SELECT state, delete_requested, gpu_id::text, image_version
		FROM instances WHERE id=$1 FOR UPDATE`, instanceID).
		Scan(&state, &delReq, &gpuID, &image)
	if err != nil {
		return err
	}
	if state != domain.StateRunning || delReq || image == nil {
		return nil // raced away (deleted / already resumed); next pass re-evaluates
	}
	if _, err := tx.Exec(ctx, `UPDATE commands SET status='FAILED', error_message='host_offline_resume', finished_at=$2, updated_at=$2
		WHERE instance_id=$1 AND status IN ('PENDING','ACKED')`, instanceID, now); err != nil {
		return err
	}
	if gpuID != nil {
		if _, err := tx.Exec(ctx, `UPDATE gpus SET status='AVAILABLE' WHERE id=$1`, *gpuID); err != nil {
			return err
		}
	}
	// pinned_host_id is cleared: an R-13 pin covers the initial curated
	// placement; honoring it after host loss would pin the resume to the dead
	// host forever (caught by the resume e2e).
	checkpoint := "checkpoints/nh-" + shortID(instanceID) + "/"
	if _, err := tx.Exec(ctx, `UPDATE instances
		SET state='REQUESTED', resume_image_version=$2, resume_checkpoint=$3,
		    host_id=NULL, gpu_id=NULL, ssh_port=NULL, pinned_host_id=NULL,
		    placement_attempts=0, requeue_deadline=$4, updated_at=$5
		WHERE id=$1 AND state='RUNNING'`,
		instanceID, *image, checkpoint, now.Add(10*time.Minute), now); err != nil {
		return err
	}
	if err := store.InsertEvent(ctx, tx, "system", "", "instance", instanceID, "instance.resuming",
		map[string]any{"from_host_id": hostID, "checkpoint": checkpoint, "image_version": *image}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// shortID derives the nh-<first-8-hex> hostname form (R-09 contract), matching
// the agent's derivation — the checkpoint prefix is keyed to the guest hostname.
func shortID(uuid string) string {
	s := strings.ReplaceAll(uuid, "-", "")
	if len(s) >= 8 {
		return s[:8]
	}
	return s
}

// deadHostExit implements an R2 row: instances stuck in `state` whose host has
// been unreachable longer than `staleFor` -> FAILED(errMsg), GPU -> FAULTY,
// in-flight command FAILED.
func (s *Sweeper) deadHostExit(ctx context.Context, now time.Time, state, staleFor, errMsg string) error {
	rows, err := s.St.Pool.Query(ctx, `SELECT i.id::text, i.gpu_id::text FROM instances i
		JOIN hosts h ON h.id = i.host_id
		WHERE i.state=$1 AND h.last_heartbeat_at < $2::timestamptz - $3::interval`, state, now, staleFor)
	if err != nil {
		return err
	}
	type row struct {
		id  string
		gpu *string
	}
	var hits []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.gpu); err != nil {
			rows.Close()
			return err
		}
		hits = append(hits, r)
	}
	rows.Close()
	for _, r := range hits {
		tx, err := s.St.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE instances SET state='FAILED', error_message=$2, updated_at=$3 WHERE id=$1`, r.id, errMsg, now)
		if err == nil && r.gpu != nil {
			_, err = tx.Exec(ctx, `UPDATE gpus SET status='FAULTY' WHERE id=$1`, *r.gpu)
		}
		if err == nil {
			_, err = tx.Exec(ctx, `UPDATE commands SET status='FAILED', error_message=$2, finished_at=$3, updated_at=$3
				WHERE instance_id=$1 AND status IN ('PENDING','ACKED')`, r.id, errMsg, now)
		}
		if err == nil {
			err = store.InsertEvent(ctx, tx, "system", "", "instance", r.id, "instance.failed", map[string]any{"error": errMsg})
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}
