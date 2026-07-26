// Package store owns Postgres access: pool, migrations, events, and the shared
// command-result terminal logic (§4.3) consumed by both the agent result
// endpoint and the sweeper's ACKED-timeout row.
package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/domain"
)

type Store struct {
	Pool *pgxpool.Pool
}

func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	// Keep the pool warm. With the API and Postgres on separate network hops (a
	// Railway deploy, say), a cold connection pays TLS + startup + auth
	// round-trips on the first query after an idle gap — the dominant
	// control-plane tail latency. pgx defaults MinConns to 0, so the pool drains
	// to empty between bursts; a small warm floor, kept topped up by the existing
	// ~1-minute health check, makes the first request after a lull as fast as one
	// mid-burst. An operator can still override via the DSN (pool_min_conns=…),
	// which ParseConfig honours, so we only set the floor when the DSN didn't.
	if cfg.MinConns == 0 {
		cfg.MinConns = 2
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		return nil, err
	}
	return &Store{Pool: pool}, nil
}

// DB is satisfied by both *pgxpool.Pool and pgx.Tx.
type DB interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Migrate applies numbered .sql files in lexical order, tracked in schema_migrations.
func (s *Store) Migrate(ctx context.Context, dir string) error {
	if _, err := s.Pool.Exec(ctx,
		`CREATE TABLE IF NOT EXISTS schema_migrations (filename text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	for _, f := range files {
		var done bool
		if err := s.Pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE filename=$1)`, f).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return err
		}
		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(body)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("migration %s: %w", f, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (filename) VALUES ($1)`, f); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// InsertEvent appends to the append-only events table (the billing seam, R-30).
func InsertEvent(ctx context.Context, q DB, actorType, actorID, entityType, entityID, eventType string, payload any) error {
	var pj []byte
	if payload != nil {
		pj, _ = json.Marshal(payload)
	}
	_, err := q.Exec(ctx, `INSERT INTO events (actor_type, actor_id, entity_type, entity_id, event_type, payload)
		VALUES ($1,$2,$3,$4,$5,$6)`, actorType, actorID, entityType, entityID, eventType, pj)
	return err
}

// InsertCommand inserts a PENDING command with the per-type max_attempts (R-14).
// The one-in-flight partial unique makes a second in-flight command for the same
// instance a constraint violation, not a bug.
func InsertCommand(ctx context.Context, q DB, hostID, instanceID, cmdType string, payload map[string]any) (string, error) {
	id := auth.NewUUIDv7()
	pj, _ := json.Marshal(payload)
	_, err := q.Exec(ctx, `INSERT INTO commands (id, host_id, instance_id, type, payload, status, max_attempts)
		VALUES ($1,$2,$3,$4,$5,'PENDING',$6)`, id, hostID, instanceID, cmdType, pj, domain.MaxAttempts(cmdType))
	return id, err
}

// createDetail is the CREATE ok detail shape from wire-v1.
type createDetail struct {
	VMIP                string   `json:"vm_ip"`
	MAC                 string   `json:"mac"`
	HostKeyFingerprints []string `json:"host_key_fingerprints"`
}

// ApplyCommandResult applies a result (ok / error) — or a sweeper ACKED-timeout,
// which carries error semantics — to a command, first-result-wins. Returns
// recorded=false when the command was already terminal (no-op per §2.1).
// It drives every instance transition of §4.1 tied to command terminality,
// including the delete_requested branches of §3.2.
func (s *Store) ApplyCommandResult(ctx context.Context, cmdID string, ok bool, errMsg string, detail []byte) (bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var (
		hostID, instanceID, cmdType, status string
		attempts, maxAttempts               int
	)
	err = tx.QueryRow(ctx, `SELECT host_id::text, instance_id::text, type, status, attempts, max_attempts
		FROM commands WHERE id=$1 FOR UPDATE`, cmdID).
		Scan(&hostID, &instanceID, &cmdType, &status, &attempts, &maxAttempts)
	if err != nil {
		return false, err
	}
	if status == domain.CmdDone || status == domain.CmdFailed {
		return false, nil // first-result-wins; duplicate is a no-op
	}

	var (
		instState  string
		delReq     bool
		gpuID      *string
		sshPort    *int
		placements int
	)
	err = tx.QueryRow(ctx, `SELECT state, delete_requested, gpu_id::text, ssh_port, placement_attempts
		FROM instances WHERE id=$1 FOR UPDATE`, instanceID).
		Scan(&instState, &delReq, &gpuID, &sshPort, &placements)
	if err != nil {
		return false, err
	}

	now := time.Now().UTC()

	if ok {
		if _, err := tx.Exec(ctx, `UPDATE commands SET status='DONE', finished_at=$2, result=$3, updated_at=$2 WHERE id=$1`,
			cmdID, now, detail); err != nil {
			return false, err
		}
		switch cmdType {
		case domain.CmdCreateVM:
			if delReq {
				if err := transitionToDeleting(ctx, tx, hostID, instanceID, sshPort); err != nil {
					return false, err
				}
			} else {
				var d createDetail
				_ = json.Unmarshal(detail, &d)
				fps, _ := json.Marshal(d.HostKeyFingerprints)
				// Guard the transition on PROVISIONING: a CREATE result may only
				// promote an instance that is still provisioning. first-result-wins
				// on the command status blocks the common duplicate, but this makes
				// the invariant hold at the instance level too, so a replayed or
				// re-PENDINGed CREATE result cannot re-fire instance.running (which
				// would double-bill) after the instance has moved on.
				tag, err := tx.Exec(ctx, `UPDATE instances SET state='RUNNING', host_key_fingerprints=$2, updated_at=$3 WHERE id=$1 AND state='PROVISIONING'`,
					instanceID, fps, now)
				if err != nil {
					return false, err
				}
				if tag.RowsAffected() > 0 {
					if err := InsertEvent(ctx, tx, "agent", hostID, "instance", instanceID, "instance.running", nil); err != nil {
						return false, err
					}
				}
			}
		case domain.CmdDeleteVM:
			if _, err := tx.Exec(ctx, `UPDATE instances SET state='DESTROYED', destroyed_at=$2, updated_at=$2 WHERE id=$1`,
				instanceID, now); err != nil {
				return false, err
			}
			if gpuID != nil {
				if _, err := tx.Exec(ctx, `UPDATE gpus SET status='AVAILABLE' WHERE id=$1`, *gpuID); err != nil {
					return false, err
				}
			}
			if err := InsertEvent(ctx, tx, "agent", hostID, "instance", instanceID, "instance.destroyed", nil); err != nil {
				return false, err
			}
		case domain.CmdRebootVM:
			// RUNNING -> RUNNING; no state change (R-02).
			if err := InsertEvent(ctx, tx, "agent", hostID, "instance", instanceID, "instance.rebooted", nil); err != nil {
				return false, err
			}
			if delReq && instState == domain.StateRunning {
				// DELETE waited for the reboot to reach terminal status (§3.2).
				if err := transitionToDeleting(ctx, tx, hostID, instanceID, sshPort); err != nil {
					return false, err
				}
			}
		}
		return true, tx.Commit(ctx)
	}

	// error path
	if attempts < maxAttempts {
		// Redeliver on the next poll (agent pipelines are idempotent).
		if _, err := tx.Exec(ctx, `UPDATE commands SET status='PENDING', acked_at=NULL, error_message=$2, updated_at=$3 WHERE id=$1`,
			cmdID, errMsg, now); err != nil {
			return false, err
		}
		return true, tx.Commit(ctx)
	}

	// Terminal failure.
	if _, err := tx.Exec(ctx, `UPDATE commands SET status='FAILED', finished_at=$2, error_message=$3, updated_at=$2 WHERE id=$1`,
		cmdID, now, errMsg); err != nil {
		return false, err
	}
	switch cmdType {
	case domain.CmdCreateVM:
		// Agent guarantees full cleanup on CREATE failure -> GPU + port freed (§4.1).
		if gpuID != nil {
			if _, err := tx.Exec(ctx, `UPDATE gpus SET status='AVAILABLE' WHERE id=$1`, *gpuID); err != nil {
				return false, err
			}
		}
		switch {
		case delReq:
			if _, err := tx.Exec(ctx, `UPDATE instances SET state='DESTROYED', destroyed_at=$2, updated_at=$2 WHERE id=$1`,
				instanceID, now); err != nil {
				return false, err
			}
			if err := InsertEvent(ctx, tx, "system", "", "instance", instanceID, "instance.destroyed", nil); err != nil {
				return false, err
			}
		case placements < 3:
			if _, err := tx.Exec(ctx, `UPDATE instances SET state='REQUESTED', host_id=NULL, gpu_id=NULL, ssh_port=NULL, updated_at=$2 WHERE id=$1`,
				instanceID, now); err != nil {
				return false, err
			}
			if err := InsertEvent(ctx, tx, "system", "", "instance", instanceID, "instance.requeued",
				map[string]any{"reason": errMsg}); err != nil {
				return false, err
			}
		default:
			if _, err := tx.Exec(ctx, `UPDATE instances SET state='FAILED', error_message=$2, updated_at=$3 WHERE id=$1`,
				instanceID, errMsg, now); err != nil {
				return false, err
			}
			if err := InsertEvent(ctx, tx, "system", "", "instance", instanceID, "instance.failed",
				map[string]any{"error": errMsg}); err != nil {
				return false, err
			}
		}
	case domain.CmdDeleteVM:
		// Never reallocate a GPU we could not clean (§3.2).
		if _, err := tx.Exec(ctx, `UPDATE instances SET state='FAILED', error_message=$2, updated_at=$3 WHERE id=$1`,
			instanceID, errMsg, now); err != nil {
			return false, err
		}
		if gpuID != nil {
			if _, err := tx.Exec(ctx, `UPDATE gpus SET status='FAULTY' WHERE id=$1`, *gpuID); err != nil {
				return false, err
			}
		}
		if err := InsertEvent(ctx, tx, "system", "", "instance", instanceID, "instance.delete_failed",
			map[string]any{"error": errMsg}); err != nil {
			return false, err
		}
	case domain.CmdRebootVM:
		// Instance stays RUNNING; founder event + customer-visible error (§3.3).
		if err := InsertEvent(ctx, tx, "system", "", "instance", instanceID, "instance.reboot_failed",
			map[string]any{"error": errMsg}); err != nil {
			return false, err
		}
		if delReq && instState == domain.StateRunning {
			if err := transitionToDeleting(ctx, tx, hostID, instanceID, sshPort); err != nil {
				return false, err
			}
		}
	}
	return true, tx.Commit(ctx)
}

// transitionToDeleting inserts DELETE_VM and moves the instance to DELETING
// (billing stop event, §3.2). Caller holds the instance row lock.
func transitionToDeleting(ctx context.Context, tx pgx.Tx, hostID, instanceID string, sshPort *int) error {
	now := time.Now().UTC()
	payload := map[string]any{"vm_name": instanceID}
	if sshPort != nil {
		payload["ssh_port"] = *sshPort
	}
	if _, err := InsertCommand(ctx, tx, hostID, instanceID, domain.CmdDeleteVM, payload); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE instances SET state='DELETING', updated_at=$2 WHERE id=$1`, instanceID, now); err != nil {
		return err
	}
	return InsertEvent(ctx, tx, "system", "", "instance", instanceID, "instance.deleting", nil)
}
