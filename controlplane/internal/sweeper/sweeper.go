// Package sweeper implements the §2.1 sweepers: idempotent single UPDATEs,
// restart-safe, injected clock (RunPass(now)) so tests compress deadlines via
// SQL skew rather than app backdoors.
package sweeper

import (
	"context"
	"log"
	"time"

	"nodehive/controlplane/internal/domain"
	"nodehive/controlplane/internal/store"
)

type Sweeper struct {
	St       *store.Store
	Interval time.Duration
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
// scheduler's own ticker). Every step is an idempotent UPDATE.
func (s *Sweeper) RunPass(ctx context.Context, now time.Time) error {
	// Step 2: REQUESTED past requeue_deadline (10 min) or placement_attempts >= 3
	// -> FAILED(no_capacity). Honest failure at 10 minutes.
	rows, err := s.St.Pool.Query(ctx, `UPDATE instances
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
		_ = store.InsertEvent(ctx, s.St.Pool, "system", "", "instance", id, "instance.failed",
			map[string]any{"error": "no_capacity"})
	}

	// Step 3: ACKED commands with no result for 10 min -> PENDING if attempts<max
	// else FAILED (same terminal logic as an error result; covers agent crash /
	// lost responses mid-command).
	rows, err = s.St.Pool.Query(ctx, `SELECT id::text FROM commands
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

	// Step 4: hosts ONLINE silent > 60 s -> OFFLINE; requeue un-ACKED CREATE_VMs.
	rows, err = s.St.Pool.Query(ctx, `UPDATE hosts SET status='OFFLINE', updated_at=$1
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

	// Step 5: purge expired sessions and email-verification tokens.
	if _, err := s.St.Pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at < $1`, now); err != nil {
		return err
	}
	if _, err := s.St.Pool.Exec(ctx, `DELETE FROM email_verifications WHERE expires_at < $1`, now); err != nil {
		return err
	}

	// Step 6: R2 dead-host exits (R-16), keyed to heartbeat staleness so
	// DRAINING hosts are covered too.
	if err := s.deadHostExit(ctx, now, domain.StateProvisioning, "30 minutes", "host_lost_mid_provision"); err != nil {
		return err
	}
	if err := s.deadHostExit(ctx, now, domain.StateDeleting, "24 hours", "host_lost_during_delete"); err != nil {
		return err
	}
	return nil
}

// requeueUnackedCreates: un-ACKED (PENDING) CREATE_VM on a dead host -> command
// FAILED(host_offline); GPU + port freed; instance back to REQUESTED, placeable
// elsewhere (§3.1 failure branches). ACKED commands are NOT touched here —
// zombie prevention: once a host may have started building, never re-place.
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
		if err := tx.QueryRow(ctx, `SELECT gpu_id::text FROM instances WHERE id=$1 FOR UPDATE`, instID).Scan(&gpuID); err != nil {
			return err
		}
		if gpuID != nil {
			if _, err := tx.Exec(ctx, `UPDATE gpus SET status='AVAILABLE' WHERE id=$1`, *gpuID); err != nil {
				return err
			}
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
