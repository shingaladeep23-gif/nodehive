package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/domain"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/store"
)

type createInstanceReq struct {
	SSHKeyID     string `json:"ssh_key_id"`
	InstanceType string `json:"instance_type"` // always accepted, optional while one class exists (R-03)
	Name         string `json:"name"`
	HostID       string `json:"host_id"` // admin-only pin (R-13)
	// Trusted (Track S #6): place only on attested hosts in good standing.
	// Honest framing everywhere: raises the bar on live-memory introspection,
	// does not eliminate it (§2.1 ceiling). Premium pricing is founder-gated (B1).
	Trusted bool `json:"trusted"`
}

// POST /v1/instances (§3.1 step 1).
func (s *Server) handleCreateInstance(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if !p.EmailVerified {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeEmailUnverified, "verify your email address first")
		return
	}
	var req createInstanceReq
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	if !domain.ValidInstanceName(req.Name) {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "name must match [a-z0-9-], max 63 chars")
		return
	}

	// Quota gate (open signup, quota 1 default; founder raises after contact).
	var active, quota int
	err := s.st.Pool.QueryRow(r.Context(), `SELECT
		(SELECT count(*) FROM instances WHERE account_id=$1 AND state NOT IN ('DESTROYED','FAILED')),
		(SELECT instance_quota FROM accounts WHERE id=$1)`, p.AccountID).Scan(&active, &quota)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if active >= quota {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeQuotaExceeded, "instance quota reached; contact hello@nodehive.io to raise it")
		return
	}

	// Spend cap (Phase 4): refuse a new instance once this month's metered spend
	// has reached the account's cap. NULL cap = uncapped. Month-to-date is the
	// sum of usage_lines since the month start (the metered truth; already
	// excludes credited downtime).
	var capUSD, mtd *float64
	if err := s.st.Pool.QueryRow(r.Context(), `SELECT
		(SELECT spend_cap_usd::float8 FROM accounts WHERE id=$1),
		(SELECT SUM(amount_usd)::float8 FROM usage_lines WHERE account_id=$1 AND period_start >= date_trunc('month', now()))`,
		p.AccountID).Scan(&capUSD, &mtd); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if capUSD != nil {
		spent := 0.0
		if mtd != nil {
			spent = *mtd
		}
		if spent >= *capUSD {
			httpx.WriteErr(w, http.StatusForbidden, httpx.CodeSpendCapReached,
				"monthly spend cap reached; raise it in billing settings to launch more instances")
			return
		}
	}

	// Spend cap (Phase 4): refuse a new instance once this month's metered spend
	// reaches the account's cap. NULL cap = uncapped. Month-to-date spend is the
	// sum of usage_lines in the current calendar month (materialized hourly).
	var cap *float64
	var mtdSpend float64
	if err := s.st.Pool.QueryRow(r.Context(), `SELECT a.spend_cap_usd,
		COALESCE((SELECT SUM(u.amount_usd) FROM usage_lines u
		          WHERE u.account_id=$1 AND u.period_start >= date_trunc('month', now())),0)::float8
		FROM accounts a WHERE a.id=$1`, p.AccountID).Scan(&cap, &mtdSpend); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if cap != nil && mtdSpend >= *cap {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeSpendCapReached, "monthly spend cap reached; raise it in billing settings or contact hello@nodehive.io")
		return
	}

	// SSH key (snapshot the text onto the row — key delete never breaks instances).
	var pubKey string
	err = s.st.Pool.QueryRow(r.Context(),
		`SELECT public_key FROM ssh_keys WHERE id=$1 AND account_id=$2`, req.SSHKeyID, p.AccountID).Scan(&pubKey)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeSSHKeyNotFound, "ssh key not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid ssh_key_id")
		return
	}

	typeID := req.InstanceType
	if typeID == "" {
		// Optional (R-03): default to the canonical launch class, else any.
		if err := s.st.Pool.QueryRow(r.Context(),
			`SELECT id FROM instance_types ORDER BY (id='rtx4090.1x') DESC, price_usd_hour DESC LIMIT 1`).Scan(&typeID); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
	} else {
		var exists bool
		_ = s.st.Pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM instance_types WHERE id=$1)`, typeID).Scan(&exists)
		if !exists {
			httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "unknown instance_type")
			return
		}
	}

	pin := ""
	if p.IsAdmin && req.HostID != "" {
		pin = req.HostID // R-13: honored only for is_admin; persisted (audit A-1)
	}

	id := auth.NewUUIDv7()
	tx, err := s.st.Pool.Begin(r.Context())
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(r.Context()) //nolint:errcheck
	var pinArg *string
	if pin != "" {
		pinArg = &pin
	}
	_, err = tx.Exec(r.Context(), `INSERT INTO instances
		(id, account_id, name, state, instance_type_id, ssh_public_key, requeue_deadline, pinned_host_id, trusted)
		VALUES ($1,$2,$3,'REQUESTED',$4,$5, now() + interval '10 minutes', $6, $7)`,
		id, p.AccountID, req.Name, typeID, pubKey, pinArg, req.Trusted)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	// Billing-seam events ride the same tx (audit D-2): a created instance
	// without its event is a credit-SQL corruption, not a log gap.
	if err := store.InsertEvent(r.Context(), tx, "customer", p.AccountID, "instance", id, "instance.requested",
		map[string]any{"instance_type": typeID}); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	s.sched.Nudge(id, pin)

	s.writeInstanceDetail(w, r, p, id, http.StatusCreated)
}

// GET /v1/instances — G3 summary rows.
func (s *Server) handleListInstances(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	rows, err := s.st.Pool.Query(r.Context(), `SELECT i.id::text, i.name, i.state, i.instance_type_id,
		i.ssh_port, i.created_at, h.last_heartbeat_at, h.wg_handshake_age_s
		FROM instances i LEFT JOIN hosts h ON h.id = i.host_id
		WHERE i.account_id=$1 ORDER BY i.created_at DESC LIMIT 100`, p.AccountID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	now := time.Now().UTC()
	out := []map[string]any{}
	for rows.Next() {
		var id, state, typeID string
		var name *string
		var port *int
		var created time.Time
		var hb *time.Time
		var wg *int
		if err := rows.Scan(&id, &name, &state, &typeID, &port, &created, &hb, &wg); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		out = append(out, map[string]any{
			"id": id, "name": name, "state": state, "instance_type": typeID,
			"ssh_port": port, "host_reachable": domain.HostReachable(hb, wg, now), "created_at": created,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// GET /v1/instances/:id — owner-scoped detail incl. fingerprints (R-28).
func (s *Server) handleGetInstance(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	s.writeInstanceDetail(w, r, p, r.PathValue("id"), http.StatusOK)
}

func (s *Server) writeInstanceDetail(w http.ResponseWriter, r *http.Request, p principal, id string, status int) {
	var (
		name, errMsg, imageVersion *string
		state, typeID              string
		port                       *int
		fps                        []byte
		created, updated           time.Time
		hb                         *time.Time
		wg                         *int
		trusted                    bool
		dataDisk                   *int
	)
	err := s.st.Pool.QueryRow(r.Context(), `SELECT i.name, i.state, i.error_message, i.instance_type_id,
		i.ssh_port, i.image_version, i.host_key_fingerprints, i.created_at, i.updated_at, i.trusted, i.data_disk_gb,
		h.last_heartbeat_at, h.wg_handshake_age_s
		FROM instances i LEFT JOIN hosts h ON h.id = i.host_id
		WHERE i.id=$1 AND i.account_id=$2`, id, p.AccountID).
		Scan(&name, &state, &errMsg, &typeID, &port, &imageVersion, &fps, &created, &updated, &trusted, &dataDisk, &hb, &wg)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "instance not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	var sshCommand *string
	if state == domain.StateRunning && port != nil {
		c := fmt.Sprintf("ssh ubuntu@%s -p %d", s.cfg.GatewayHost, *port)
		sshCommand = &c
	}
	var fingerprints []string
	if len(fps) > 0 {
		_ = json.Unmarshal(fps, &fingerprints)
	}
	httpx.WriteJSON(w, status, map[string]any{
		"id": id, "name": name, "state": state, "error_message": errMsg,
		"instance_type": typeID, "ssh_port": port, "ssh_command": sshCommand,
		"image_version": imageVersion, "host_reachable": domain.HostReachable(hb, wg, time.Now().UTC()),
		"host_key_fingerprints": fingerprints, "trusted": trusted, "data_disk_gb": dataDisk,
		"created_at": created, "updated_at": updated,
	})
}

// DELETE /v1/instances/:id — 202; semantics per §3.2 by current state.
func (s *Server) handleDeleteInstance(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	id := r.PathValue("id")
	ctx := r.Context()
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var (
		state   string
		hostID  *string
		sshPort *int
	)
	err = tx.QueryRow(ctx, `SELECT state, host_id::text, ssh_port FROM instances
		WHERE id=$1 AND account_id=$2 FOR UPDATE`, id, p.AccountID).Scan(&state, &hostID, &sshPort)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "instance not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	now := time.Now().UTC()
	switch state {
	case domain.StateDestroyed:
		httpx.WriteErr(w, http.StatusConflict, httpx.CodeAlreadyDestroyed, "instance already destroyed")
		return
	case domain.StateRequested:
		// Nothing allocated.
		if _, err := tx.Exec(ctx, `UPDATE instances SET state='DESTROYED', destroyed_at=$2, updated_at=$2 WHERE id=$1`, id, now); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if err := store.InsertEvent(ctx, tx, "customer", p.AccountID, "instance", id, "instance.destroyed", nil); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
	case domain.StateFailed:
		// Resources were freed at failure time (CREATE path) or quarantined FAULTY (DELETE path).
		if _, err := tx.Exec(ctx, `UPDATE instances SET state='DESTROYED', destroyed_at=$2, updated_at=$2 WHERE id=$1`, id, now); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if err := store.InsertEvent(ctx, tx, "customer", p.AccountID, "instance", id, "instance.destroyed", nil); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
	case domain.StateScheduled, domain.StateProvisioning:
		// No DELETE_VM while CREATE_VM is in flight (one-in-flight unique);
		// applied when CREATE reaches terminal status.
		if _, err := tx.Exec(ctx, `UPDATE instances SET delete_requested=true, updated_at=$2 WHERE id=$1`, id, now); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		_ = store.InsertEvent(ctx, tx, "customer", p.AccountID, "instance", id, "instance.delete_requested", nil)
	case domain.StateRunning:
		var inFlight bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM commands WHERE instance_id=$1 AND status IN ('PENDING','ACKED'))`, id).Scan(&inFlight); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if inFlight {
			// DELETE waits for the in-flight reboot to reach terminal status (R-02).
			if _, err := tx.Exec(ctx, `UPDATE instances SET delete_requested=true, updated_at=$2 WHERE id=$1`, id, now); err != nil {
				httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
				return
			}
			_ = store.InsertEvent(ctx, tx, "customer", p.AccountID, "instance", id, "instance.delete_requested", nil)
		} else {
			payload := map[string]any{"vm_name": id}
			if sshPort != nil {
				payload["ssh_port"] = *sshPort
			}
			if hostID == nil {
				httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "running instance without host")
				return
			}
			if _, err := store.InsertCommand(ctx, tx, *hostID, id, domain.CmdDeleteVM, payload); err != nil {
				httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
				return
			}
			if _, err := tx.Exec(ctx, `UPDATE instances SET state='DELETING', updated_at=$2 WHERE id=$1`, id, now); err != nil {
				httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
				return
			}
			// Billing-stop seam rides the same tx (audit D-2).
			if err := store.InsertEvent(ctx, tx, "customer", p.AccountID, "instance", id, "instance.deleting", nil); err != nil {
				httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
				return
			}
		}
	case domain.StateDeleting:
		// Idempotent: already on its way out.
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

// POST /v1/instances/:id/reboot — R-02. Legal only in RUNNING; 409
// command_in_flight while any command is PENDING/ACKED; RUNNING -> RUNNING.
func (s *Server) handleRebootInstance(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	id := r.PathValue("id")
	ctx := r.Context()
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var state string
	var hostID *string
	err = tx.QueryRow(ctx, `SELECT state, host_id::text FROM instances
		WHERE id=$1 AND account_id=$2 FOR UPDATE`, id, p.AccountID).Scan(&state, &hostID)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "instance not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if state != domain.StateRunning || hostID == nil {
		httpx.WriteErr(w, http.StatusConflict, httpx.CodeNotRunning, "reboot is only available while the instance is RUNNING")
		return
	}
	if _, err := store.InsertCommand(ctx, tx, *hostID, id, domain.CmdRebootVM, map[string]any{"vm_name": id}); err != nil {
		if store.IsUniqueViolation(err, "commands_one_in_flight") {
			httpx.WriteErr(w, http.StatusConflict, httpx.CodeCommandInFlight, "another operation is in progress for this instance")
			return
		}
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	_ = store.InsertEvent(ctx, tx, "customer", p.AccountID, "instance", id, "instance.reboot_requested", nil)
	if err := tx.Commit(ctx); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "accepted"})
}

// GET /v1/instance-types — the single canonical availability endpoint (R-03).
// available_count = AVAILABLE GPU slots on hosts passing the scheduler
// eligibility filter (Backend plan Q3 formula, flagged for CTO confirmation).
func (s *Server) handleInstanceTypes(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	// PAY-2: quote in the caller's own billing currency. A type with no price
	// in that currency is NOT listed — the customer cannot be shown, or
	// charged, a price that does not exist for them. Until INR prices land,
	// an INR account correctly sees an empty catalogue.
	var currency string
	if err := s.st.Pool.QueryRow(r.Context(),
		`SELECT billing_currency FROM accounts WHERE id=$1`, p.AccountID).Scan(&currency); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	// Mirrors the scheduler filter: data volumes count against the budget (Δ2)
	// and quarantined hosts are not available capacity (Track S #5).
	rows, err := s.st.Pool.Query(r.Context(), `SELECT t.id, t.gpu_model, t.vcpus, t.ram_mb, t.disk_gb, pr.price_hour::float8,
		COALESCE((SELECT count(*) FROM gpus g JOIN hosts h ON h.id = g.host_id
		  WHERE g.status='AVAILABLE' AND h.status='ONLINE' AND h.instance_type_id = t.id
		    AND h.last_heartbeat_at > now() - interval '60 seconds'
		    AND COALESCE(h.disk_free_gb,0) > 75
		    AND h.quarantined_at IS NULL
		    AND COALESCE((SELECT SUM(t2.disk_gb + COALESCE(i2.data_disk_gb,0)) FROM instances i2 JOIN instance_types t2 ON t2.id=i2.instance_type_id
		                  WHERE i2.host_id=h.id AND i2.state NOT IN ('DESTROYED','FAILED')),0) + t.disk_gb + $1 <= h.disk_budget_gb
		), 0) AS available_count
		FROM instance_types t
		JOIN instance_type_prices pr ON pr.instance_type_id = t.id AND pr.currency = $2
		ORDER BY t.id`, s.sched.DataVolumeGB(), currency)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, gpu string
		var vcpus, ram, disk, avail int
		var price float64
		if err := rows.Scan(&id, &gpu, &vcpus, &ram, &disk, &price, &avail); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		out = append(out, map[string]any{
			"id": id, "gpu_model": gpu, "vcpus": vcpus, "ram_mb": ram, "disk_gb": disk,
			// price_usd_hour is kept for compatibility with existing clients but
			// now carries the caller's currency; price_hour + currency are the
			// unambiguous pair to read.
			"price_usd_hour": price, "price_hour": price, "currency": currency,
			"available_count": avail,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
