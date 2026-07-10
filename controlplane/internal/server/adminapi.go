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
