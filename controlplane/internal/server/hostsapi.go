// Customer self-serve host endpoints (M4A-3 / HOST-1; m4a doc §1c). Hosts
// gain an owner (hosts.account_id; NULL = founder-curated, byte-identical).
// Self-serve hosts take the exact curated lifecycle — ENROLLING → DRAINING →
// founder review → admin ONLINE flip — so the approval gate is structural:
// a host the founder has not approved can never receive placements.
package server

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/domain"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/store"
)

type createHostReq struct {
	Name string `json:"name"`
	// GPUModel is descriptive only (rides the event for the review call); the
	// authoritative inventory arrives at /agent/register from the agent.
	GPUModel string `json:"gpu_model"`
}

// POST /v1/hosts — self-serve enrollment. Server-side curation: the port
// block is allocated here (never client-chosen), the instance type comes from
// the single-class catalog (R-03), and disk_budget_gb is provisional (the
// first heartbeat auto-corrects it, R-15). 201 {host_id, enrollment_token}.
func (s *Server) handleCreateHost(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	if !p.EmailVerified {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeEmailUnverified, "verify your email address first")
		return
	}
	var req createHostReq
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	if req.Name == "" || !domain.ValidInstanceName(req.Name) {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "name must match [a-z0-9-], 1-63 chars")
		return
	}

	// Anti-flooding quota (m4a doc §1c policy): RETIRED hosts do not count.
	var active, quota int
	if err := s.st.Pool.QueryRow(r.Context(), `SELECT
		(SELECT count(*) FROM hosts WHERE account_id=$1 AND status <> 'RETIRED'),
		(SELECT host_quota FROM accounts WHERE id=$1)`, p.AccountID).Scan(&active, &quota); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if active >= quota {
		httpx.WriteErr(w, http.StatusForbidden, httpx.CodeQuotaExceeded, "host quota reached; contact hello@nodehive.io to raise it")
		return
	}

	var typeID string
	// Provisional class; register reassigns it from the reported GPU (REN-6).
	if err := s.st.Pool.QueryRow(r.Context(),
		`SELECT id FROM instance_types ORDER BY (id='rtx4090.1x') DESC, price_usd_hour DESC LIMIT 1`).Scan(&typeID); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}

	// Port-block allocation: next free 1000-block in [20000, 59000]. Blocks are
	// never reused (gateway DNAT stability); the unique constraint is the race
	// backstop, retried a few times under concurrent creates.
	id := auth.NewUUIDv7()
	tok, tokHash := auth.MintToken(auth.PrefixEnroll)
	for attempt := 0; ; attempt++ {
		var blockStart int
		if err := s.st.Pool.QueryRow(r.Context(),
			`SELECT COALESCE(MAX(port_block_start), 19000) + 1000 FROM hosts`).Scan(&blockStart); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if blockStart > 59000 {
			httpx.WriteErr(w, http.StatusServiceUnavailable, httpx.CodeNoCapacity, "no gateway port capacity for new hosts right now")
			return
		}
		_, err := s.st.Pool.Exec(r.Context(), `INSERT INTO hosts
			(id, name, status, instance_type_id, enrollment_token_hash, enrollment_token_expires_at,
			 port_block_start, disk_budget_gb, account_id)
			VALUES ($1,$2,'ENROLLING',$3,$4, now() + interval '72 hours', $5, 500, $6)`,
			id, req.Name, typeID, tokHash, blockStart, p.AccountID)
		if err == nil {
			break
		}
		if store.IsUniqueViolation(err, "hosts_port_block_start_key") && attempt < 3 {
			continue // concurrent create took the block; re-read MAX
		}
		if store.IsUniqueViolation(err, "") {
			httpx.WriteErr(w, http.StatusConflict, httpx.CodeInvalidRequest, "host name already in use")
			return
		}
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	// Host Agreement click-through (T&S): first self-serve host records
	// acceptance (creating a host is the accept action, disclosed in the app).
	_, _ = s.st.Pool.Exec(r.Context(),
		`UPDATE accounts SET host_agreement_at=COALESCE(host_agreement_at, now()) WHERE id=$1`, p.AccountID)
	_ = store.InsertEvent(r.Context(), s.st.Pool, "customer", p.AccountID, "host", id, "host.enrolling",
		map[string]any{"self_serve": true, "advertised_gpu": req.GPUModel})
	httpx.WriteJSON(w, http.StatusCreated, map[string]string{"host_id": id, "enrollment_token": tok})
}

type hostRowJSON struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Status          string     `json:"status"`
	AgentVersion    *string    `json:"agent_version"`
	LastHeartbeatAt *time.Time `json:"last_heartbeat_at"`
	HostReachable   bool       `json:"host_reachable"`
	ActiveInstances int        `json:"active_instances"`
	CreatedAt       time.Time  `json:"created_at"`
}

const hostSelect = `SELECT h.id::text, h.name, h.status, h.agent_version, h.last_heartbeat_at,
	h.wg_handshake_age_s, h.created_at,
	(SELECT count(*) FROM instances i WHERE i.host_id=h.id AND i.state NOT IN ('DESTROYED','FAILED'))
	FROM hosts h`

func scanHostRow(row pgx.Row, now time.Time) (hostRowJSON, error) {
	var h hostRowJSON
	var wg *int
	err := row.Scan(&h.ID, &h.Name, &h.Status, &h.AgentVersion, &h.LastHeartbeatAt, &wg,
		&h.CreatedAt, &h.ActiveInstances)
	if err != nil {
		return h, err
	}
	h.HostReachable = domain.HostReachable(h.LastHeartbeatAt, wg, now)
	return h, nil
}

// GET /v1/hosts — the caller's hosts (account-scoped projection of the fleet view).
func (s *Server) handleListHosts(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	rows, err := s.st.Pool.Query(r.Context(),
		hostSelect+` WHERE h.account_id=$1 ORDER BY h.created_at LIMIT 100`, p.AccountID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	now := time.Now().UTC()
	out := []hostRowJSON{}
	for rows.Next() {
		h, err := scanHostRow(rows, now)
		if err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		out = append(out, h)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// PUT /v1/hosts/{id}/availability — set the host's weekly serving schedule
// (HOST-3). Body is the availability spec ({"windows":[...]}), or null to make
// it always-available. Owner-scoped.
func (s *Server) handleSetHostAvailability(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	id := r.PathValue("id")
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid body")
		return
	}
	if len(body) == 0 {
		body = []byte("null")
	}
	if !domain.ValidAvailability(body) {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest,
			"availability must be {\"windows\":[{\"dow\":0-6,\"start\":\"HH:MM\",\"end\":\"HH:MM\"}]} with end>start")
		return
	}
	var stored []byte
	if string(body) != "null" {
		stored = body
	}
	tag, err := s.st.Pool.Exec(r.Context(), `UPDATE hosts SET availability=$3, updated_at=now()
		WHERE id=$1 AND account_id=$2`, id, p.AccountID, stored)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if tag.RowsAffected() != 1 {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "host not found")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// GET /v1/hosts/{id} — owner-scoped detail.
func (s *Server) handleGetHost(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	h, err := scanHostRow(s.st.Pool.QueryRow(r.Context(),
		hostSelect+` WHERE h.id=$1 AND h.account_id=$2`, r.PathValue("id"), p.AccountID), time.Now().UTC())
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "host not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h)
}

// DELETE /v1/hosts/{id} — owner retire. Guards: an ONLINE host must be drained
// by the founder first (placements may be in flight); any active instance
// blocks retirement. Retiring revokes both tokens (R-18 semantics).
func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	id := r.PathValue("id")
	ctx := r.Context()
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var status string
	var activeInstances int
	err = tx.QueryRow(ctx, `SELECT status,
		(SELECT count(*) FROM instances i WHERE i.host_id=h.id AND i.state NOT IN ('DESTROYED','FAILED'))
		FROM hosts h WHERE id=$1 AND account_id=$2 FOR UPDATE`, id, p.AccountID).Scan(&status, &activeInstances)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "host not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if status == domain.HostRetired {
		httpx.WriteErr(w, http.StatusConflict, httpx.CodeInvalidTransition, "host already retired")
		return
	}
	if activeInstances > 0 {
		httpx.WriteErr(w, http.StatusConflict, httpx.CodeHasActiveInst, "host has active instances; they must finish or be deleted first")
		return
	}
	if status == domain.HostOnline {
		httpx.WriteErr(w, http.StatusConflict, httpx.CodeInvalidTransition, "host is ONLINE; contact hello@nodehive.io to drain it first")
		return
	}
	if _, err := tx.Exec(ctx, `UPDATE hosts SET status='RETIRED', agent_token_hash=NULL,
		enrollment_token_hash=NULL, updated_at=now() WHERE id=$1`, id); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := store.InsertEvent(ctx, tx, "customer", p.AccountID, "host", id, "host.retired", nil); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "retired"})
}
