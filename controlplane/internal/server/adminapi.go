package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/domain"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/metering"
	"nodehive/controlplane/internal/store"
)

type adminCreateHostReq struct {
	Name           string `json:"name"`
	InstanceType   string `json:"instance_type"`
	PortBlockStart int    `json:"port_block_start"`
	DiskBudgetGB   int    `json:"disk_budget_gb"`
}

// POST /v1/admin/hosts — 201 {host_id, enrollment_token}; token shown once,
// nh_enroll_, 72 h TTL, single-use.
func (s *Server) handleAdminCreateHost(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	var req adminCreateHostReq
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	if req.Name == "" || req.InstanceType == "" || req.DiskBudgetGB <= 0 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "name, instance_type, port_block_start, disk_budget_gb required")
		return
	}
	if req.PortBlockStart%1000 != 0 || req.PortBlockStart < 20000 || req.PortBlockStart > 59000 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "port_block_start must be a multiple of 1000 in [20000, 59000]")
		return
	}
	id := auth.NewUUIDv7()
	tok, tokHash := auth.MintToken(auth.PrefixEnroll)
	_, err := s.st.Pool.Exec(r.Context(), `INSERT INTO hosts
		(id, name, status, instance_type_id, enrollment_token_hash, enrollment_token_expires_at, port_block_start, disk_budget_gb)
		VALUES ($1,$2,'ENROLLING',$3,$4, now() + interval '72 hours', $5,$6)`,
		id, req.Name, req.InstanceType, tokHash, req.PortBlockStart, req.DiskBudgetGB)
	if err != nil {
		if store.IsUniqueViolation(err, "") {
			httpx.WriteErr(w, http.StatusConflict, httpx.CodeInvalidRequest, "host name or port block already in use")
			return
		}
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "could not create host (check instance_type and port block)")
		return
	}
	_ = store.InsertEvent(r.Context(), s.st.Pool, "admin", p.AccountID, "host", id, "host.enrolling",
		map[string]any{"port_block_start": req.PortBlockStart})
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"host_id": id, "enrollment_token": tok})
}

// GET /v1/admin/hosts — fleet view incl. latest heartbeat health (G4 fields).
func (s *Server) handleAdminListHosts(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Pool.Query(r.Context(), `SELECT h.id::text, h.name, h.status, h.instance_type_id,
		h.port_block_start, h.disk_budget_gb, h.agent_version, h.agent_sha256,
		h.last_heartbeat_at, h.wg_handshake_age_s, h.disk_free_gb, h.disk_total_gb,
		h.preflight_errors, h.drift, h.images_ok, h.wg_pubkey,
		h.attested_ok, h.quarantined_at, h.payout_hold, h.reputation,
		(SELECT a.email::text FROM accounts a WHERE a.id = h.account_id),
		(SELECT count(*) FROM instances i WHERE i.host_id=h.id AND i.state NOT IN ('DESTROYED','FAILED')),
		COALESCE((SELECT json_agg(json_build_object('model', g.model, 'pci_address', g.pci_address, 'status', g.status) ORDER BY g.pci_address)
		          FROM gpus g WHERE g.host_id=h.id), '[]'::json)
		FROM hosts h ORDER BY h.created_at LIMIT 100`)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	now := time.Now().UTC()
	out := []map[string]any{}
	for rows.Next() {
		var (
			id, name, status, typeID            string
			blockStart, budget, activeInstances int
			agentVersion, agentSHA, wgPubkey    *string
			hb, quarantined                     *time.Time
			wgAge                               *int
			diskFree, diskTotal                 *float64
			preflight, drift, imagesOK, gpus    []byte
			attestedOK                          *bool
			payoutHold                          bool
			reputation                          int
			ownerEmail                          *string
		)
		if err := rows.Scan(&id, &name, &status, &typeID, &blockStart, &budget, &agentVersion, &agentSHA,
			&hb, &wgAge, &diskFree, &diskTotal, &preflight, &drift, &imagesOK, &wgPubkey,
			&attestedOK, &quarantined, &payoutHold, &reputation, &ownerEmail, &activeInstances, &gpus); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		out = append(out, map[string]any{
			"id": id, "name": name, "status": status, "instance_type": typeID,
			"port_block_start": blockStart, "disk_budget_gb": budget,
			"agent_version": agentVersion, "agent_sha256": agentSHA, "wg_pubkey": wgPubkey,
			"last_heartbeat_at": hb, "wg_handshake_age_s": wgAge,
			"disk_free_gb": diskFree, "disk_total_gb": diskTotal,
			"preflight_errors": json.RawMessage(orEmpty(preflight)),
			"drift":            json.RawMessage(orEmpty(drift)),
			"images_ok":        json.RawMessage(orEmpty(imagesOK)),
			"gpus":             json.RawMessage(orEmpty(gpus)),
			"active_instances": activeInstances,
			"host_reachable":   domain.HostReachable(hb, wgAge, now),
			"attested_ok":      attestedOK,
			"quarantined_at":   quarantined,
			"payout_hold":      payoutHold,
			"reputation":       reputation,
			// Self-serve review queue (M4A-3): non-null owner + DRAINING =
			// awaiting the founder's approval flip.
			"owner_email": ownerEmail,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// GET /v1/admin/billing?period=YYYY-MM-DD — shadow-billing lines for the ISO
// week containing (or starting at) the given date; default: the current week.
// ?recompute=1 re-derives the week from the ledger first (founder workflow:
// recompute, then diff against the manual statement).
func (s *Server) handleAdminBilling(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	ps := metering.WeekStart(now)
	if q := r.URL.Query().Get("period"); q != "" {
		t, err := time.Parse("2006-01-02", q)
		if err != nil {
			httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "period must be YYYY-MM-DD")
			return
		}
		ps = metering.WeekStart(t)
	}
	if r.URL.Query().Get("recompute") == "1" {
		if err := (&metering.Meter{St: s.st}).RunPeriod(r.Context(), ps, now); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
	}
	rows, err := s.st.Pool.Query(r.Context(), `SELECT u.account_id::text, a.email::text, u.instance_id::text,
		u.billable_seconds, u.credited_seconds, u.price_usd_hour::float8, u.amount_usd::float8, u.computed_at
		FROM usage_lines u JOIN accounts a ON a.id=u.account_id
		WHERE u.period_start=$1 ORDER BY a.email, u.instance_id`, ps)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	lines := []map[string]any{}
	var total float64
	for rows.Next() {
		var (
			acct, email, inst  string
			billable, credited int64
			price, amount      float64
			computed           time.Time
		)
		if err := rows.Scan(&acct, &email, &inst, &billable, &credited, &price, &amount, &computed); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		total += amount
		lines = append(lines, map[string]any{
			"account_id": acct, "email": email, "instance_id": inst,
			"billable_seconds": billable, "credited_seconds": credited,
			"price_usd_hour": price, "amount_usd": amount, "computed_at": computed,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"period_start": ps, "period_end": ps.AddDate(0, 0, 7),
		"lines": lines, "total_usd": total,
	})
}

// POST /v1/admin/gateways — provision a gateway VPS (orchestrator). Returns a
// one-time enrollment token the gateway uses at /gateway/register.
func (s *Server) handleAdminCreateGateway(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string `json:"name"`
		Region     string `json:"region"`
		PublicHost string `json:"public_host"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil || req.Name == "" {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "name required")
		return
	}
	id := auth.NewUUIDv7()
	tok, tokHash := auth.MintToken(auth.PrefixEnroll)
	if _, err := s.st.Pool.Exec(r.Context(), `INSERT INTO gateways
		(id, name, region, public_host, enrollment_token_hash, enrollment_token_expires_at)
		VALUES ($1,$2,$3,$4,$5, now() + interval '72 hours')`,
		id, req.Name, req.Region, req.PublicHost, tokHash); err != nil {
		if store.IsUniqueViolation(err, "") {
			httpx.WriteErr(w, http.StatusConflict, httpx.CodeInvalidRequest, "gateway name in use")
			return
		}
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"gateway_id": id, "enrollment_token": tok})
}

// GET /v1/admin/gateways — the gateway fleet + host counts (support+).
func (s *Server) handleAdminListGateways(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Pool.Query(r.Context(), `SELECT g.id::text, g.name, g.region, g.public_host,
		g.last_seen_at, (SELECT count(*) FROM hosts h WHERE h.gateway_id=g.id),
		(SELECT count(*) FROM connection_sessions cs WHERE cs.gateway_id=g.id AND cs.ended_at IS NULL)
		FROM gateways g ORDER BY g.created_at`)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name string
		var region, publicHost *string
		var lastSeen *time.Time
		var hosts, activeConns int
		if err := rows.Scan(&id, &name, &region, &publicHost, &lastSeen, &hosts, &activeConns); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		out = append(out, map[string]any{
			"id": id, "name": name, "region": region, "public_host": publicHost,
			"last_seen_at": lastSeen, "hosts": hosts, "active_connections": activeConns,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// GET /v1/admin/roles — accounts with a support/admin role (Δ10).
func (s *Server) handleAdminListRoles(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Pool.Query(r.Context(),
		`SELECT id::text, email::text, role FROM accounts WHERE role <> 'user' ORDER BY role, email`)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, email, role string
		if err := rows.Scan(&id, &email, &role); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		out = append(out, map[string]any{"account_id": id, "email": email, "role": role})
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// PUT /v1/admin/roles — set an account's role by email (admin only). Keeps the
// is_admin bit in sync so every legacy check keeps working. An admin cannot
// demote themselves (avoids locking the platform out of admin).
func (s *Server) handleAdminSetRole(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "email + role required")
		return
	}
	switch req.Role {
	case "user", "support", "admin":
	default:
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "role must be user|support|admin")
		return
	}
	var targetID string
	if err := s.st.Pool.QueryRow(r.Context(), `SELECT id::text FROM accounts WHERE email=$1`, req.Email).Scan(&targetID); err != nil {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "account not found")
		return
	}
	if targetID == p.AccountID && req.Role != "admin" {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeForbidden, "you cannot remove your own admin role")
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `UPDATE accounts SET role=$2, is_admin=($2='admin'), updated_at=now() WHERE id=$1`,
		targetID, req.Role); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	_ = store.InsertEvent(r.Context(), s.st.Pool, "admin", p.AccountID, "account", targetID, "account.role_set",
		map[string]any{"role": req.Role})
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"email": req.Email, "role": req.Role})
}

func orEmpty(b []byte) []byte {
	if len(b) == 0 {
		return []byte(`[]`)
	}
	return b
}

// PATCH /v1/admin/hosts/:id {status} — §4.2 guards: 409 invalid_transition /
// 409 has_active_instances; RETIRE revokes the token, quarantines GPUs, and the
// event instructs gateway peer + DNAT removal (R-21).
func (s *Server) handleAdminPatchHost(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	id := r.PathValue("id")
	var req struct {
		Status string `json:"status"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	ctx := r.Context()
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var cur string
	err = tx.QueryRow(ctx, `SELECT status FROM hosts WHERE id=$1 FOR UPDATE`, id).Scan(&cur)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "host not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if !domain.CanPatchHost(cur, req.Status) {
		httpx.WriteErr(w, http.StatusConflict, httpx.CodeInvalidTransition, "cannot transition "+cur+" -> "+req.Status)
		return
	}
	if req.Status == domain.HostRetired {
		var active int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM instances WHERE host_id=$1 AND state NOT IN ('DESTROYED','FAILED')`, id).Scan(&active); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if active > 0 {
			httpx.WriteErr(w, http.StatusConflict, httpx.CodeHasActiveInst, "host still has active instances")
			return
		}
		if _, err := tx.Exec(ctx, `UPDATE hosts SET status='RETIRED', agent_token_hash=NULL, updated_at=now() WHERE id=$1`, id); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if _, err := tx.Exec(ctx, `UPDATE gpus SET status='FAULTY' WHERE host_id=$1`, id); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		_ = store.InsertEvent(ctx, tx, "admin", p.AccountID, "host", id, "host.retired",
			map[string]any{"note": "REMOVE the gateway [Peer] stanza and ranged DNAT rule for this host now (R-21); port block stays reserved (R-30)"})
	} else {
		if _, err := tx.Exec(ctx, `UPDATE hosts SET status=$2, updated_at=now() WHERE id=$1`, id, req.Status); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		_ = store.InsertEvent(ctx, tx, "admin", p.AccountID, "host", id, "host."+strings.ToLower(req.Status), nil)
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"id": id, "status": req.Status})
}

// POST /v1/admin/hosts/:id/revoke-token — R-18 fast revoke: nulls
// agent_token_hash immediately, regardless of active instances. Agent 401s and
// halts; re-enroll requires a new enrollment token.
func (s *Server) handleAdminRevokeToken(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	id := r.PathValue("id")
	tag, err := s.st.Pool.Exec(r.Context(),
		`UPDATE hosts SET agent_token_hash=NULL, updated_at=now() WHERE id=$1 AND status <> 'RETIRED'`, id)
	if err != nil || tag.RowsAffected() == 0 {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "host not found or retired")
		return
	}
	_ = store.InsertEvent(r.Context(), s.st.Pool, "admin", p.AccountID, "host", id, "host.token_revoked", nil)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}
