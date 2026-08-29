package server

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/catalog"
	"nodehive/controlplane/internal/domain"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/store"
)

type registerReq struct {
	EnrollmentToken string `json:"enrollment_token"`
	WGPubkey        string `json:"wg_pubkey"`
	AgentVersion    string `json:"agent_version"`
	GPUs            []struct {
		PCIAddress string `json:"pci_address"`
		Model      string `json:"model"`
		VRAMMB     int    `json:"vram_mb"`
	} `json:"gpus"`
}

// POST /agent/register — host lands DRAINING (R-12); enrollment token burned;
// event prints the expected wg_pubkey for founder comparison (R-21).
// No vm_shape, no image_version in the response (R-09).
func (s *Server) handleAgentRegister(w http.ResponseWriter, r *http.Request) {
	var req registerReq
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	ctx := r.Context()
	h := auth.HashToken(req.EnrollmentToken)

	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var hostID string
	var expires *time.Time
	var blockStart, blockSize int
	var existingAgentToken *string
	err = tx.QueryRow(ctx, `SELECT id::text, enrollment_token_expires_at, port_block_start, port_block_size, agent_token_hash
		FROM hosts WHERE enrollment_token_hash=$1 FOR UPDATE`, h).
		Scan(&hostID, &expires, &blockStart, &blockSize, &existingAgentToken)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeBadEnrollToken, "enrollment token rejected")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if expires == nil || time.Now().After(*expires) {
		httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeBadEnrollToken, "enrollment token expired")
		return
	}
	if existingAgentToken != nil {
		httpx.WriteErr(w, http.StatusConflict, httpx.CodeAlreadyRegistered, "host already registered; manual re-enroll required")
		return
	}

	agentToken, agentHash := auth.MintToken(auth.PrefixHost)
	if _, err := tx.Exec(ctx, `UPDATE hosts SET status='DRAINING', wg_pubkey=$2, agent_version=$3,
		agent_token_hash=$4, enrollment_token_hash=NULL, enrollment_token_expires_at=NULL, updated_at=now()
		WHERE id=$1`, hostID, req.WGPubkey, req.AgentVersion, agentHash); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	for _, g := range req.GPUs {
		if _, err := tx.Exec(ctx, `INSERT INTO gpus (id, host_id, pci_address, model, vram_mb, status)
			VALUES ($1,$2,$3,$4,$5,'AVAILABLE') ON CONFLICT (host_id, pci_address) DO NOTHING`,
			auth.NewUUIDv7(), hostID, g.PCIAddress, g.Model, g.VRAMMB); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
	}
	// Orchestrator (design/execution/orchestrator-engine.md): assign this host to
	// a gateway shard + a stable WireGuard IP so the gateway can auto-peer it.
	// Best-effort: a fleet with no gateway yet still enrols (serving waits on the
	// gateway anyway). wg_ip from the 10.77.0.0/16 pool, unique.
	if err := s.assignGatewayAndWGIP(ctx, tx, hostID); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}

	// Dynamic catalog (REN-6): stamp a SELF-SERVE host's class from the GPU it
	// actually reports (authoritative over the provisional class, like
	// disk_budget auto-correct, R-15). Curated/admin hosts (account_id NULL)
	// keep the founder's deliberately-chosen class. Only applies when the mapped
	// class exists AND is self-serve-eligible; otherwise the provisional stands.
	if len(req.GPUs) > 0 {
		class := catalog.ClassForGPU(req.GPUs[0].Model, req.GPUs[0].VRAMMB)
		if _, err := tx.Exec(ctx, `UPDATE hosts SET instance_type_id=$2, updated_at=now()
			WHERE id=$1 AND account_id IS NOT NULL
			  AND EXISTS (SELECT 1 FROM instance_types t WHERE t.id=$2 AND t.is_selfserve)`,
			hostID, class); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
	}
	// R-21: the enrollment event prints the EXPECTED wg_pubkey so the founder
	// compares it against the installer's printed key before adding the gateway peer.
	if err := store.InsertEvent(ctx, tx, "agent", hostID, "host", hostID, "host.registered", map[string]any{
		"wg_pubkey": req.WGPubkey, "agent_version": req.AgentVersion,
		"note": "compare wg_pubkey with installer output; add gateway peer + DNAT; run Host Go-Live Gate before PATCH ONLINE",
	}); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"host_id": hostID, "agent_token": agentToken,
		"heartbeat_interval_s": 15, "port_block_start": blockStart, "port_block_size": blockSize,
	})
}

// maxAutoDiskBudgetGB caps the self-reported disk figure a host may install as
// its own placement budget (R-15 auto-correct). 64 TB is far above any real
// consumer GPU host and far below the values an inflated claim would use.
const maxAutoDiskBudgetGB = 65536

type heartbeatReq struct {
	AgentVersion    string          `json:"agent_version"`
	RunningVMs      []string        `json:"running_vms"`
	WGHandshakeAgeS int             `json:"wg_handshake_age_s"`
	DiskFreeGB      float64         `json:"disk_free_gb"`
	DiskTotalGB     float64         `json:"disk_total_gb"`
	PreflightErrors []string        `json:"preflight_errors"`
	Drift           json.RawMessage `json:"drift"`
	ImagesOK        []string        `json:"images_ok"`
	Attestation     *attestationReq `json:"attestation"` // optional (pre-#5 agents omit)
}

type attestationReq struct {
	AgentSHA256 string `json:"agent_sha256"`
	NFTBase     bool   `json:"nft_base"`
	NFTTenants  bool   `json:"nft_tenants"`
}

type expectedInstance struct {
	InstanceID    string `json:"instance_id"`
	State         string `json:"state"`
	SSHPort       *int   `json:"ssh_port"`
	GPUPCIAddress string `json:"gpu_pci_address"`
}

// POST /agent/heartbeat — merged contract (R-08). The response is the MANDATORY
// full expected_instances list: never {}, never a delta. This is the reconcile
// expectation channel; every power-loss recovery path consumes it.
func (s *Server) handleAgentHeartbeat(w http.ResponseWriter, r *http.Request, hostID string) {
	var req heartbeatReq
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	ctx := r.Context()

	if req.PreflightErrors == nil {
		req.PreflightErrors = []string{}
	}
	if req.ImagesOK == nil {
		req.ImagesOK = []string{}
	}
	if len(req.Drift) == 0 {
		req.Drift = json.RawMessage(`[]`)
	}
	pe, _ := json.Marshal(req.PreflightErrors)
	io, _ := json.Marshal(req.ImagesOK)

	var firstHeartbeat bool
	var status string
	err := s.st.Pool.QueryRow(ctx, `SELECT last_heartbeat_at IS NULL, status FROM hosts WHERE id=$1`, hostID).
		Scan(&firstHeartbeat, &status)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}

	if _, err := s.st.Pool.Exec(ctx, `UPDATE hosts SET
		agent_version=$2, wg_handshake_age_s=$3, disk_free_gb=$4, disk_total_gb=$5,
		preflight_errors=$6, drift=$7, images_ok=$8, last_heartbeat_at=now(), updated_at=now()
		WHERE id=$1`,
		hostID, req.AgentVersion, req.WGHandshakeAgeS, req.DiskFreeGB, req.DiskTotalGB, pe, req.Drift, io); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}

	// Track S #5: verify the measured config and store the verdict. Absent
	// attestation (pre-#5 agents) leaves the columns untouched — never a reset.
	// The alerter turns a TAMPERED verdict into the Q3 teeth (quarantine + hold).
	//
	// FAIL CLOSED (AUDIT-1 finding 4, founder ruling option B): the SHA
	// allowlist is now a real gate the host cannot self-satisfy, and an
	// allowlist lookup that ERRORS counts as not-approved. Previously an empty
	// approved_agents table waved every build through, and a failed lookup left
	// the verdict at its optimistic default.
	var attestOK bool
	var attestReason string
	if req.Attestation != nil {
		var approved bool
		if err := s.st.Pool.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM approved_agents WHERE sha256=$1)`,
			req.Attestation.AgentSHA256).Scan(&approved); err != nil {
			approved = false // an unavailable check is a failed check
		}
		attestOK, attestReason = domain.AttestationVerdict(
			req.Attestation.NFTBase, req.Attestation.NFTTenants, req.Attestation.AgentSHA256, approved)

		aj, _ := json.Marshal(req.Attestation)
		// agent_sha256 (R-37, reserved since 0002) is fed by the same report —
		// and it is how an operator learns which SHA to approve.
		_, _ = s.st.Pool.Exec(ctx, `UPDATE hosts SET attestation=$2, attested_ok=$3, attested_at=now(),
			agent_sha256=$4, attestation_reason=$5, updated_at=now() WHERE id=$1`,
			hostID, aj, attestOK, req.Attestation.AgentSHA256, attestReason)

		if !attestOK {
			// Say WHY, unambiguously, in the log as well as the response.
			log.Printf("attestation refused host=%s reason=%s: %s", hostID, attestReason,
				domain.AttestationMessage(attestReason, req.Attestation.AgentSHA256))
		}
	}

	// R-15: trust the machine over the phone call — auto-correct the founder's
	// curation figure from the first heartbeat's measured disk_total_gb.
	//
	// Clamped: the figure is self-reported by the host, and the scheduler's
	// capacity filter divides placements by it, so an inflated claim pulls a
	// disproportionate share of the fleet onto one machine and then fails those
	// instances on real disk exhaustion. Above the ceiling the claim is recorded
	// for founder review instead of applied.
	if firstHeartbeat && req.DiskTotalGB > 0 {
		if req.DiskTotalGB <= maxAutoDiskBudgetGB {
			_, _ = s.st.Pool.Exec(ctx, `UPDATE hosts SET disk_budget_gb=$2 WHERE id=$1`, hostID, int(req.DiskTotalGB))
		} else {
			_ = store.InsertEvent(ctx, s.st.Pool, "agent", hostID, "host", hostID, "host.disk_claim_rejected",
				map[string]any{"claimed_gb": req.DiskTotalGB, "ceiling_gb": maxAutoDiskBudgetGB})
		}
	}

	// OFFLINE -> ONLINE on heartbeat return (§4.2); DRAINING stays DRAINING.
	if status == domain.HostOffline {
		if _, err := s.st.Pool.Exec(ctx, `UPDATE hosts SET status='ONLINE', updated_at=now() WHERE id=$1 AND status='OFFLINE'`, hostID); err == nil {
			_ = store.InsertEvent(ctx, s.st.Pool, "agent", hostID, "host", hostID, "host.online", nil)
		}
	}

	rows, err := s.st.Pool.Query(ctx, `SELECT i.id::text, i.state, i.ssh_port, COALESCE(g.pci_address, '')
		FROM instances i LEFT JOIN gpus g ON g.id = i.gpu_id
		WHERE i.host_id=$1 AND i.state NOT IN ('DESTROYED','FAILED') ORDER BY i.created_at`, hostID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	expected := []expectedInstance{} // non-nil: the key is ALWAYS present
	for rows.Next() {
		var e expectedInstance
		if err := rows.Scan(&e.InstanceID, &e.State, &e.SSHPort, &e.GPUPCIAddress); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		expected = append(expected, e)
	}
	resp := map[string]any{"expected_instances": expected}
	// Tell the agent why it was refused so the operator sees it at the host,
	// not only in the control plane's logs. Additive: agents that ignore the
	// key are unaffected, and it is absent entirely when nothing was reported.
	if req.Attestation != nil {
		resp["attestation"] = map[string]any{
			"ok":      attestOK,
			"reason":  attestReason,
			"message": domain.AttestationMessage(attestReason, req.Attestation.AgentSHA256),
		}
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// GET /agent/commands?wait=30 — long-poll; 204 = nothing; delivery marks ACKED
// + attempts+1 in the same tx (ACK-on-fetch); CREATE ACK drives
// SCHEDULED -> PROVISIONING.
func (s *Server) handleAgentCommands(w http.ResponseWriter, r *http.Request, hostID string) {
	wait := 30
	if ws := r.URL.Query().Get("wait"); ws != "" {
		if n, err := strconv.Atoi(ws); err == nil && n >= 0 && n <= 30 {
			wait = n
		}
	}
	deadline := time.Now().Add(time.Duration(wait) * time.Second)
	for {
		cmds, err := s.deliverPending(r.Context(), hostID)
		if err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		if len(cmds) > 0 {
			httpx.WriteJSON(w, http.StatusOK, cmds)
			return
		}
		if time.Now().After(deadline) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		select {
		case <-r.Context().Done():
			w.WriteHeader(http.StatusNoContent)
			return
		case <-time.After(300 * time.Millisecond):
		}
	}
}

type wireCommand struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	InstanceID string          `json:"instance_id"`
	Payload    json.RawMessage `json:"payload"`
}

func (s *Server) deliverPending(ctx context.Context, hostID string) ([]wireCommand, error) {
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	rows, err := tx.Query(ctx, `SELECT id::text, type, instance_id::text, payload FROM commands
		WHERE host_id=$1 AND status='PENDING' ORDER BY created_at ASC FOR UPDATE SKIP LOCKED`, hostID)
	if err != nil {
		return nil, err
	}
	var cmds []wireCommand
	for rows.Next() {
		var c wireCommand
		if err := rows.Scan(&c.ID, &c.Type, &c.InstanceID, &c.Payload); err != nil {
			rows.Close()
			return nil, err
		}
		cmds = append(cmds, c)
	}
	rows.Close()
	if len(cmds) == 0 {
		return nil, tx.Commit(ctx)
	}
	for _, c := range cmds {
		if _, err := tx.Exec(ctx, `UPDATE commands SET status='ACKED', attempts=attempts+1, acked_at=now(), updated_at=now() WHERE id=$1`, c.ID); err != nil {
			return nil, err
		}
		if c.Type == domain.CmdCreateVM {
			tag, err := tx.Exec(ctx, `UPDATE instances SET state='PROVISIONING', updated_at=now()
				WHERE id=$1 AND state='SCHEDULED'`, c.InstanceID)
			if err != nil {
				return nil, err
			}
			if tag.RowsAffected() == 1 {
				if err := store.InsertEvent(ctx, tx, "agent", hostID, "instance", c.InstanceID, "instance.provisioning", nil); err != nil {
					return nil, err
				}
			}
		}
	}
	return cmds, tx.Commit(ctx)
}

type resultReq struct {
	Status       string          `json:"status"` // "ok" | "error"
	ErrorMessage string          `json:"error_message"`
	Detail       json.RawMessage `json:"detail"`
}

// POST /agent/commands/:id/result — 200 {recorded:true} ALWAYS;
// first-result-wins; repeats are no-ops.
func (s *Server) handleAgentResult(w http.ResponseWriter, r *http.Request, hostID string) {
	cmdID := r.PathValue("id")
	var req resultReq
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid JSON body")
		return
	}
	// Token scoped to its host on every query: the command must belong to the caller.
	var owner string
	err := s.st.Pool.QueryRow(r.Context(), `SELECT host_id::text FROM commands WHERE id=$1`, cmdID).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "command not found")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if owner != hostID {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "command not found")
		return
	}
	ok := req.Status == "ok"
	if _, err := s.st.ApplyCommandResult(r.Context(), cmdID, ok, req.ErrorMessage, req.Detail); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"recorded": true})
}
