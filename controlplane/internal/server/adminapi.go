package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/domain"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/metering"
	"nodehive/controlplane/internal/money"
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
//
// STRICTLY READ-ONLY. This route is requireSupport, and the support tier must
// not be able to write. It previously honoured ?recompute=1 by calling
// metering.RunPeriod, which writes usage_lines and host_earnings — the same
// operation POST /v1/admin/billing/run gates behind requireAdmin, reachable
// here by a support account and (being a state-changing GET) by cross-site
// navigation that SameSite=Lax does not stop. To recompute, use that POST.
func (s *Server) handleAdminBilling(w http.ResponseWriter, r *http.Request) {
	ps := metering.WeekStart(time.Now().UTC())
	if q := r.URL.Query().Get("period"); q != "" {
		t, err := time.Parse("2006-01-02", q)
		if err != nil {
			httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "period must be YYYY-MM-DD")
			return
		}
		ps = metering.WeekStart(t)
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

// POST /v1/admin/gateways/:id/revoke-token — the gateway counterpart of the
// host fast revoke. Nulls gw_token_hash, so the gateway's next /gateway/peers
// poll 401s and it stops receiving the fleet's peer + DNAT map. Re-enrolling
// needs a fresh enrollment token.
func (s *Server) handleAdminRevokeGatewayToken(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	id := r.PathValue("id")
	tag, err := s.st.Pool.Exec(r.Context(),
		`UPDATE gateways SET gw_token_hash=NULL, updated_at=now() WHERE id=$1 AND gw_token_hash IS NOT NULL`, id)
	if err != nil || tag.RowsAffected() == 0 {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "gateway not found or not registered")
		return
	}
	_ = store.InsertEvent(r.Context(), s.st.Pool, "admin", p.AccountID, "gateway", id, "gateway.token_revoked", nil)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
}

// ---- approved agent builds (AUDIT-1 finding 4; fail-closed allowlist) ----
//
// This is the operational path out of the bootstrap paradox. Since the
// allowlist fails closed, a build nobody has approved is refused — including,
// on a brand-new fleet, the very first one. The way out is that the system
// TELLS you the hash to approve: a refused host still records its
// agent_sha256, so the unapproved build shows up in the list below and the
// founder approves it by hash. No chicken-and-egg, no Go, no psql.

var sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

// GET /v1/admin/approved-agents — the approval screen in one call: which
// builds are approved, and which builds the fleet is actually running that are
// NOT approved (i.e. the ones awaiting a decision, with the hash to copy).
func (s *Server) handleAdminListApprovedAgents(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.st.Pool.Query(ctx, `SELECT a.sha256, a.agent_version, a.note, a.added_at,
		(SELECT count(*) FROM hosts h WHERE h.agent_sha256 = a.sha256 AND h.status <> 'RETIRED')
		FROM approved_agents a ORDER BY a.added_at DESC`)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	approved := []map[string]any{}
	for rows.Next() {
		var sha string
		var version, note *string
		var added time.Time
		var hosts int
		if err := rows.Scan(&sha, &version, &note, &added, &hosts); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		approved = append(approved, map[string]any{
			"sha256": sha, "agent_version": version, "note": note,
			"added_at": added, "hosts_running": hosts,
		})
	}

	// Builds seen in the fleet but not approved — the queue to act on.
	prows, err := s.st.Pool.Query(ctx, `SELECT h.agent_sha256, min(h.agent_version), count(*),
		bool_or(h.attestation_reason = 'agent_build_not_approved')
		FROM hosts h
		WHERE h.agent_sha256 IS NOT NULL AND h.agent_sha256 <> '' AND h.status <> 'RETIRED'
		  AND NOT EXISTS (SELECT 1 FROM approved_agents a WHERE a.sha256 = h.agent_sha256)
		GROUP BY h.agent_sha256 ORDER BY count(*) DESC`)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer prows.Close()
	pending := []map[string]any{}
	for prows.Next() {
		var sha string
		var version *string
		var hosts int
		var blocked bool
		if err := prows.Scan(&sha, &version, &hosts, &blocked); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		pending = append(pending, map[string]any{
			"sha256": sha, "agent_version": version, "hosts_running": hosts,
			"currently_refused": blocked,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"approved": approved, "pending_approval": pending,
	})
}

// POST /v1/admin/approved-agents {sha256, agent_version, note} — approve a
// build. Deliberate and recorded: who approved it and why is stored, so
// shipping a new agent is an auditable act rather than a silent one.
func (s *Server) handleAdminApproveAgent(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	var req struct {
		SHA256       string `json:"sha256"`
		AgentVersion string `json:"agent_version"`
		Note         string `json:"note"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "sha256 required")
		return
	}
	req.SHA256 = strings.ToLower(strings.TrimSpace(req.SHA256))
	if !sha256Re.MatchString(req.SHA256) {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest,
			"sha256 must be 64 lowercase hex characters")
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `INSERT INTO approved_agents (sha256, agent_version, note, approved_by)
		VALUES ($1, NULLIF($2,''), NULLIF($3,''), $4)
		ON CONFLICT (sha256) DO UPDATE SET agent_version=COALESCE(EXCLUDED.agent_version, approved_agents.agent_version),
			note=EXCLUDED.note, approved_by=EXCLUDED.approved_by`,
		req.SHA256, req.AgentVersion, req.Note, p.AccountID); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	_ = store.InsertEvent(r.Context(), s.st.Pool, "admin", p.AccountID, "agent_build", req.SHA256,
		"agent_build.approved", map[string]any{"agent_version": req.AgentVersion, "note": req.Note})
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"sha256": req.SHA256, "status": "approved"})
}

// DELETE /v1/admin/approved-agents/{sha256} — revoke a build (a bad release, or
// a grandfathered hash the founder does not recognise). Hosts running it lose
// attestation at their next heartbeat.
func (s *Server) handleAdminRevokeAgent(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	sha := strings.ToLower(strings.TrimSpace(r.PathValue("sha256")))
	tag, err := s.st.Pool.Exec(r.Context(), `DELETE FROM approved_agents WHERE sha256=$1`, sha)
	if err != nil || tag.RowsAffected() == 0 {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "build not in the approved list")
		return
	}
	_ = store.InsertEvent(r.Context(), s.st.Pool, "admin", p.AccountID, "agent_build", sha,
		"agent_build.revoked", nil)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"sha256": sha, "status": "revoked"})
}

// ---- currency + price lists (PAY-2) ----

// GET /v1/admin/prices — every instance type's price in every currency, plus
// which currencies are missing a list. The missing set is the go-live checklist:
// an account in a currency with no price list cannot see or launch anything.
func (s *Server) handleAdminListPrices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.st.Pool.Query(ctx, `SELECT t.id, p.currency, p.price_hour::float8, p.updated_at
		FROM instance_types t
		LEFT JOIN instance_type_prices p ON p.instance_type_id = t.id
		ORDER BY t.id, p.currency`)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	byType := map[string]map[string]any{}
	order := []string{}
	for rows.Next() {
		var typeID string
		var cur *string
		var price *float64
		var updated *time.Time
		if err := rows.Scan(&typeID, &cur, &price, &updated); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if _, ok := byType[typeID]; !ok {
			byType[typeID] = map[string]any{}
			order = append(order, typeID)
		}
		if cur != nil && price != nil {
			byType[typeID][*cur] = map[string]any{"price_hour": *price, "updated_at": updated}
		}
	}
	out := []map[string]any{}
	missing := map[string][]string{}
	for _, typeID := range order {
		prices := byType[typeID]
		for _, c := range money.All() {
			if _, ok := prices[c]; !ok {
				missing[c] = append(missing[c], typeID)
			}
		}
		out = append(out, map[string]any{"instance_type": typeID, "prices": prices})
	}
	// The derivation basis, so a reviewer sees WHY the prices are what they are
	// without going to SQL — and sees when the next quarterly review is due.
	basis := map[string]any{}
	brows, err := s.st.Pool.Query(ctx, `SELECT currency, base_currency, rate::float8, rounding,
		set_at, set_by, review_due, note FROM price_basis`)
	if err == nil {
		defer brows.Close()
		for brows.Next() {
			var cur, base, rounding, setBy string
			var rate float64
			var setAt, reviewDue time.Time
			var note *string
			if err := brows.Scan(&cur, &base, &rate, &rounding, &setAt, &setBy, &reviewDue, &note); err != nil {
				break
			}
			basis[cur] = map[string]any{
				"base_currency": base, "rate": rate, "rounding": rounding,
				"set_at": setAt, "set_by": setBy, "note": note,
				"review_due": reviewDue.Format("2006-01-02"),
				// Surfaced rather than left to be noticed: "reviewed quarterly"
				// is meaningless if nothing ever says the date has passed.
				"review_overdue": time.Now().After(reviewDue),
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"currencies": money.All(), "types": out,
		// Non-empty means that currency is not sellable yet.
		"missing_prices": missing,
		"price_basis":    basis,
	})
}

// PUT /v1/admin/prices {"instance_type":"rtx4090.1x","currency":"INR","price_hour":N}
// — set one price. This is how the founder's INR numbers land: no conversion,
// no rate, an explicit number per type per currency.
func (s *Server) handleAdminSetPrice(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	var req struct {
		InstanceType string  `json:"instance_type"`
		Currency     string  `json:"currency"`
		PriceHour    float64 `json:"price_hour"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "instance_type, currency, price_hour required")
		return
	}
	req.Currency = money.Normalize(req.Currency)
	if !money.Supported(req.Currency) {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest,
			"currency must be one of "+strings.Join(money.All(), ", "))
		return
	}
	if req.PriceHour <= 0 {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "price_hour must be > 0")
		return
	}
	tag, err := s.st.Pool.Exec(r.Context(), `INSERT INTO instance_type_prices (instance_type_id, currency, price_hour, updated_at)
		SELECT id, $2, $3, now() FROM instance_types WHERE id=$1
		ON CONFLICT (instance_type_id, currency) DO UPDATE SET price_hour=EXCLUDED.price_hour, updated_at=now()`,
		req.InstanceType, req.Currency, req.PriceHour)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "unknown instance_type")
		return
	}
	_ = store.InsertEvent(r.Context(), s.st.Pool, "admin", p.AccountID, "instance_type", req.InstanceType,
		"price.set", map[string]any{"currency": req.Currency, "price_hour": req.PriceHour})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"instance_type": req.InstanceType, "currency": req.Currency, "price_hour": req.PriceHour,
	})
}

// PUT /v1/admin/accounts/{id}/currency {"currency":"INR"} — change an account's
// billing currency. Admin-only by design: currency is decided once at signup
// from the billing country and must never drift afterwards on its own.
//
// REFUSED once the account has money history. The schema pins every credit,
// payment, usage line and invoice to (account_id, billing_currency), so
// switching would either be blocked by those foreign keys or — worse, if we
// cascaded — silently reinterpret past amounts as a different currency. An
// account that has transacted keeps its currency; the honest remedy is a new
// account, not a rewrite of history.
func (s *Server) handleAdminSetAccountCurrency(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	accountID := r.PathValue("id")
	var req struct {
		Currency string `json:"currency"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "currency required")
		return
	}
	req.Currency = money.Normalize(req.Currency)
	if !money.Supported(req.Currency) {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest,
			"currency must be one of "+strings.Join(money.All(), ", "))
		return
	}
	ctx := r.Context()
	var history int
	if err := s.st.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM account_credits WHERE account_id=$1)
		+ (SELECT count(*) FROM payments WHERE account_id=$1)
		+ (SELECT count(*) FROM usage_lines WHERE account_id=$1)
		+ (SELECT count(*) FROM invoices WHERE account_id=$1)`, accountID).Scan(&history); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if history > 0 {
		httpx.WriteErr(w, http.StatusConflict, httpx.CodeInvalidTransition,
			"this account already has money history; changing its currency would reinterpret past amounts")
		return
	}
	tag, err := s.st.Pool.Exec(ctx, `UPDATE accounts SET billing_currency=$2, updated_at=now() WHERE id=$1`,
		accountID, req.Currency)
	if err != nil || tag.RowsAffected() == 0 {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "account not found")
		return
	}
	_ = store.InsertEvent(ctx, s.st.Pool, "admin", p.AccountID, "account", accountID, "account.currency_set",
		map[string]any{"currency": req.Currency})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"account_id": accountID, "billing_currency": req.Currency})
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
