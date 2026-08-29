// Orchestrator engine — gateway control plane (design/execution/
// orchestrator-engine.md). The control plane is the orchestrator: it assigns
// each host to a gateway shard + a WireGuard IP, serves the gateway its desired
// network state (peers + DNAT) generation-gated for scale, and records every
// renter connection session. Pull-based + outbound-only, mirroring /agent/*.
package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"nodehive/controlplane/internal/auth"
	"nodehive/controlplane/internal/httpx"
	"nodehive/controlplane/internal/store"
)

// ---- orchestrator allocation (called at /agent/register, inside its tx) ----

// Tunnel constants served to agents (WIN-1). These MUST stay identical to
// agent/installer/wg0.conf.tmpl, which remains the source of truth for a
// founder reading the installer — TestServedTunnelConstantsMatchTemplate in
// gatewayapi_test.go asserts it, so the two cannot silently drift.
const (
	tunnelPrefixLen     = 24
	tunnelMTU           = 1380
	tunnelAllowedIPs    = "10.77.0.1/32"
	tunnelKeepaliveS    = 25
	defaultWGListenPort = 51820
)

// tunnelParams is the control plane's own copy of the WIN-1 wire shape. It
// deliberately duplicates agent/internal/wire.TunnelParams rather than
// importing it: the control plane does not depend on the agent module anywhere
// (verified — this was the only such import and it was removed), and every
// other /agent/* request and response type in this package is declared locally
// for the same reason. contracts/wire-v1.md is what keeps the two in step, and
// TestTunnelParamsJSONMatchesContract pins the field names.
//
// All fields omitempty: the host half and the gateway half are independently
// optional, and an absent key is how "not yet provisioned" is expressed.
type tunnelParams struct {
	WGIP        string `json:"wg_ip,omitempty"`
	WGPrefixLen int    `json:"wg_prefix_len,omitempty"`
	WGMTU       int    `json:"wg_mtu,omitempty"`

	GatewayPubkey        string `json:"gateway_pubkey,omitempty"`
	GatewayEndpoint      string `json:"gateway_endpoint,omitempty"`
	GatewayAllowedIPs    string `json:"gateway_allowed_ips,omitempty"`
	PersistentKeepaliveS int    `json:"persistent_keepalive_s,omitempty"`
}

func (t *tunnelParams) HasHost() bool { return t != nil && t.WGIP != "" }
func (t *tunnelParams) HasGateway() bool {
	return t != nil && t.GatewayPubkey != "" && t.GatewayEndpoint != ""
}

// assignGatewayAndWGIP gives a newly-registering host a gateway shard + a stable
// WG IP, once. Idempotent: a re-register keeps existing values. Picks the
// gateway with the fewest hosts (spread); leaves gateway_id NULL when no gateway
// exists yet (the host still enrols; serving waits on gateway provisioning).
//
// DELIVERY (WIN-1): the assigned values are read back and returned by
// TunnelParamsForHostTx, which the register handler calls in the same tx right
// after this — so the orchestrator no longer assigns a gateway + WG IP and then
// never tells the agent. This function keeps its error-only signature
// deliberately: agentapi.go is owned by another agent mid-edit (FIX-4), and a
// signature change there would break their build for a purely mechanical
// reason. The delivery seam is additive instead.
func (s *Server) assignGatewayAndWGIP(ctx context.Context, tx pgx.Tx, hostID string) error {
	var hasGW bool
	var hasIP bool
	if err := tx.QueryRow(ctx, `SELECT gateway_id IS NOT NULL, wg_ip IS NOT NULL FROM hosts WHERE id=$1`, hostID).
		Scan(&hasGW, &hasIP); err != nil {
		return err
	}
	if !hasGW {
		var gwID *string
		_ = tx.QueryRow(ctx, `SELECT id::text FROM gateways
			ORDER BY (SELECT count(*) FROM hosts h WHERE h.gateway_id=gateways.id) ASC, created_at ASC LIMIT 1`).Scan(&gwID)
		if gwID != nil {
			if _, err := tx.Exec(ctx, `UPDATE hosts SET gateway_id=$2 WHERE id=$1`, hostID, *gwID); err != nil {
				return err
			}
		}
	}
	if !hasIP {
		// Serialize WG-IP allocation across concurrent registers (two hosts
		// enrolling at once would otherwise both compute the same next IP and
		// one would hit the UNIQUE constraint, failing its registration). The
		// advisory lock is released at tx end.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(771177)`); err != nil {
			return err
		}
		// Next free 10.77.x.y (skip .0/.1). The UNIQUE index is the final backstop.
		var maxIP *string
		_ = tx.QueryRow(ctx, `SELECT wg_ip FROM hosts WHERE wg_ip IS NOT NULL
			ORDER BY (split_part(wg_ip,'.',3)::int * 256 + split_part(wg_ip,'.',4)::int) DESC LIMIT 1`).Scan(&maxIP)
		next := nextWGIP(maxIP)
		if next == "" {
			return fmt.Errorf("wg ip pool exhausted")
		}
		if _, err := tx.Exec(ctx, `UPDATE hosts SET wg_ip=$2 WHERE id=$1`, hostID, next); err != nil {
			return err
		}
	}
	return nil
}

// TunnelParamsForHostTx reads back a host's tunnel parameters. Shared by register
// (in-tx, right after assignment) and heartbeat (the refresh channel), so both
// paths serve one identically-assembled object.
//
// The LEFT JOIN is load-bearing: hosts.gateway_id is nullable and
// assignGatewayAndWGIP deliberately leaves it NULL when no gateway exists yet.
// An INNER JOIN would return zero rows and turn an entirely normal enrolment
// into a 500.
func (s *Server) TunnelParamsForHostTx(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, hostID string) (*tunnelParams, error) {
	var wgIP, gwPubkey, gwHost *string
	var gwPort *int
	err := q.QueryRow(ctx, `SELECT h.wg_ip, g.wg_pubkey, g.public_host, g.wg_listen_port
		FROM hosts h LEFT JOIN gateways g ON g.id = h.gateway_id
		WHERE h.id = $1`, hostID).Scan(&wgIP, &gwPubkey, &gwHost, &gwPort)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return buildTunnelParams(wgIP, gwPubkey, gwHost, gwPort), nil
}

// buildTunnelParams assembles the wire object from raw nullable columns. Pure,
// so the emit rules are unit-testable without a database.
//
// The two halves are INDEPENDENT and each is ALL-OR-NOTHING. A gateway pubkey
// with no endpoint is unusable and inviting an agent to write a broken config,
// so the gateway half is emitted only when every part of it is present.
func buildTunnelParams(wgIP, gwPubkey, gwHost *string, gwPort *int) *tunnelParams {
	tp := &tunnelParams{}
	if wgIP != nil && *wgIP != "" {
		tp.WGIP = *wgIP
		tp.WGPrefixLen = tunnelPrefixLen
		tp.WGMTU = tunnelMTU
	}
	if gwPubkey != nil && *gwPubkey != "" && gwHost != nil && *gwHost != "" {
		port := defaultWGListenPort
		if gwPort != nil && *gwPort > 0 {
			port = *gwPort
		}
		tp.GatewayPubkey = *gwPubkey
		tp.GatewayEndpoint = net.JoinHostPort(*gwHost, strconv.Itoa(port))
		tp.GatewayAllowedIPs = tunnelAllowedIPs
		tp.PersistentKeepaliveS = tunnelKeepaliveS
	}
	// Nothing known: omit the object entirely rather than shipping an empty
	// one, so `tunnel` is absent from the JSON instead of present-but-useless.
	if !tp.HasHost() && !tp.HasGateway() {
		return nil
	}
	return tp
}

// TunnelParamsForHost is the heartbeat-path entry point (pool, not tx).
func (s *Server) TunnelParamsForHost(ctx context.Context, hostID string) (*tunnelParams, error) {
	return s.TunnelParamsForHostTx(ctx, s.st.Pool, hostID)
}

// nextWGIP returns the next 10.77.a.b after prev (base 10.77.0.2). Pool is
// 10.77.0.0/16 minus .0/.1 of each subnet-0 boundary — plenty (~65k).
func nextWGIP(prev *string) string {
	n := 2 // 10.77.0.2 first
	if prev != nil {
		var a, b, c, d int
		if _, err := fmt.Sscanf(*prev, "%d.%d.%d.%d", &a, &b, &c, &d); err == nil {
			n = c*256 + d + 1
		}
	}
	if n > 0xffff {
		return ""
	}
	return fmt.Sprintf("10.77.%d.%d", n/256, n%256)
}

// ---- gateway enrollment + auth ----

// POST /gateway/register — one-time enroll token -> nh_gw_ steady token.
func (s *Server) handleGatewayRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		EnrollmentToken string `json:"enrollment_token"`
		WGPubkey        string `json:"wg_pubkey"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid body")
		return
	}
	ctx := r.Context()
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	var gwID string
	var expires *time.Time
	var existing *string
	err = tx.QueryRow(ctx, `SELECT id::text, enrollment_token_expires_at, gw_token_hash
		FROM gateways WHERE enrollment_token_hash=$1 FOR UPDATE`, auth.HashToken(req.EnrollmentToken)).
		Scan(&gwID, &expires, &existing)
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeBadEnrollToken, "gateway enrollment token rejected")
		return
	}
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if expires == nil || time.Now().After(*expires) {
		httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeBadEnrollToken, "gateway enrollment token expired")
		return
	}
	if existing != nil {
		httpx.WriteErr(w, http.StatusConflict, httpx.CodeAlreadyRegistered, "gateway already registered")
		return
	}
	tok, tokHash := auth.MintToken(auth.PrefixGateway)
	if _, err := tx.Exec(ctx, `UPDATE gateways SET gw_token_hash=$2, wg_pubkey=$3,
		enrollment_token_hash=NULL, enrollment_token_expires_at=NULL, last_seen_at=now(), updated_at=now()
		WHERE id=$1`, gwID, tokHash, req.WGPubkey); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"gateway_id": gwID, "gw_token": tok, "poll_interval_s": 5})
}

// requireGateway resolves an nh_gw_ bearer to a gateway id.
func (s *Server) requireGateway(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ah := r.Header.Get("Authorization")
		if len(ah) < 8 || ah[:7] != "Bearer " {
			httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "gateway token required")
			return
		}
		var gwID string
		err := s.st.Pool.QueryRow(r.Context(), `SELECT id::text FROM gateways WHERE gw_token_hash=$1`,
			auth.HashToken(ah[7:])).Scan(&gwID)
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteErr(w, http.StatusUnauthorized, httpx.CodeUnauthorized, "gateway token rejected")
			return
		}
		if err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		next(w, r, gwID)
	}
}

// ---- desired state (peers + DNAT), generation-gated ----

// GET /gateway/peers — the gateway's full desired network state. The gateway
// reconciles WireGuard peers + nft DNAT to match, but only when `generation`
// changes (cheap steady state at fleet scale). Also serves as the heartbeat
// (updates last_seen_at).
func (s *Server) handleGatewayPeers(w http.ResponseWriter, r *http.Request, gwID string) {
	ctx := r.Context()
	_, _ = s.st.Pool.Exec(ctx, `UPDATE gateways SET last_seen_at=now() WHERE id=$1`, gwID)

	// Serving hosts on this gateway with a usable WG identity.
	rows, err := s.st.Pool.Query(ctx, `SELECT h.id::text, h.wg_pubkey, h.wg_ip
		FROM hosts h WHERE h.gateway_id=$1 AND h.status IN ('ONLINE','DRAINING')
		  AND h.wg_pubkey IS NOT NULL AND h.wg_ip IS NOT NULL
		ORDER BY h.wg_ip`, gwID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	type peer struct {
		WGPubkey string `json:"wg_pubkey"`
		WGIP     string `json:"wg_ip"`
	}
	peers := []peer{}
	var genParts []string
	hostIPByID := map[string]string{}
	for rows.Next() {
		var id, pub, ip string
		if err := rows.Scan(&id, &pub, &ip); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		peers = append(peers, peer{pub, ip})
		hostIPByID[id] = ip
		genParts = append(genParts, "p:"+pub+"@"+ip)
	}

	// DNAT rules: each active instance's public SSH port -> its host's WG IP.
	drows, err := s.st.Pool.Query(ctx, `SELECT i.host_id::text, i.ssh_port
		FROM instances i JOIN hosts h ON h.id=i.host_id
		WHERE h.gateway_id=$1 AND i.ssh_port IS NOT NULL
		  AND i.state NOT IN ('DESTROYED','FAILED')
		ORDER BY i.ssh_port`, gwID)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer drows.Close()
	type dnat struct {
		PublicPort int    `json:"public_port"`
		WGIP       string `json:"wg_ip"`
		DestPort   int    `json:"dest_port"`
	}
	dnats := []dnat{}
	for drows.Next() {
		var hid string
		var port int
		if err := drows.Scan(&hid, &port); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		ip, ok := hostIPByID[hid]
		if !ok {
			continue // host not currently a peer (offline) — no DNAT
		}
		dnats = append(dnats, dnat{PublicPort: port, WGIP: ip, DestPort: port})
		genParts = append(genParts, fmt.Sprintf("d:%d->%s", port, ip))
	}

	gen := generation(genParts)
	// If-None-Match style: the gateway sends its last generation; unchanged -> 304-ish.
	if r.URL.Query().Get("generation") == gen {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"generation": gen, "unchanged": true})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"generation": gen, "unchanged": false, "peers": peers, "dnat": dnats,
	})
}

func generation(parts []string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte("\n"))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// ---- connection session reports ----

// POST /gateway/connections — batched connect/disconnect events from conntrack,
// keyed by public port. open -> new session (closing any stale open on that
// port first); close -> stamp ended_at + bytes. The gateway is the source of
// truth for renter connectivity.
func (s *Server) handleGatewayConnections(w http.ResponseWriter, r *http.Request, gwID string) {
	var req struct {
		Events []struct {
			Event      string `json:"event"` // open | close
			PublicPort int    `json:"public_port"`
			SrcIP      string `json:"src_ip"`
			At         string `json:"at"` // RFC3339
			BytesIn    int64  `json:"bytes_in"`
			BytesOut   int64  `json:"bytes_out"`
		} `json:"events"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteErr(w, http.StatusUnprocessableEntity, httpx.CodeInvalidRequest, "invalid body")
		return
	}
	ctx := r.Context()
	applied := 0
	for _, e := range req.Events {
		at, err := time.Parse(time.RFC3339, e.At)
		if err != nil {
			at = time.Now().UTC()
		}
		switch e.Event {
		case "open":
			// Resolve the instance owning this public port on a host of this gateway.
			var instID, acctID string
			err := s.st.Pool.QueryRow(ctx, `SELECT i.id::text, i.account_id::text
				FROM instances i JOIN hosts h ON h.id=i.host_id
				WHERE h.gateway_id=$1 AND i.ssh_port=$2 AND i.state NOT IN ('DESTROYED','FAILED')
				ORDER BY i.created_at DESC LIMIT 1`, gwID, e.PublicPort).Scan(&instID, &acctID)
			if err != nil {
				continue // unknown/closed port — ignore (stale conntrack)
			}
			// Close any stale open on this (gateway, port) first (idempotent).
			_, _ = s.st.Pool.Exec(ctx, `UPDATE connection_sessions SET ended_at=$3
				WHERE gateway_id=$1 AND public_port=$2 AND ended_at IS NULL`, gwID, e.PublicPort, at)
			if _, err := s.st.Pool.Exec(ctx, `INSERT INTO connection_sessions
				(id, instance_id, account_id, gateway_id, public_port, src_ip_hash, started_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7)`,
				auth.NewUUIDv7(), instID, acctID, gwID, e.PublicPort, hashIP(e.SrcIP), at); err != nil {
				continue
			}
			_ = store.InsertEvent(ctx, s.st.Pool, "gateway", gwID, "instance", instID, "connection.opened",
				map[string]any{"public_port": e.PublicPort})
			applied++
		case "close":
			tag, _ := s.st.Pool.Exec(ctx, `UPDATE connection_sessions
				SET ended_at=$3, bytes_in=$4, bytes_out=$5
				WHERE gateway_id=$1 AND public_port=$2 AND ended_at IS NULL`,
				gwID, e.PublicPort, at, e.BytesIn, e.BytesOut)
			if tag.RowsAffected() > 0 {
				applied++
			}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"recorded": applied})
}

func hashIP(ip string) string {
	sum := sha256.Sum256([]byte("nh-src-ip:" + ip))
	return hex.EncodeToString(sum[:])[:32]
}

// ---- renter-facing session view ----

// GET /v1/instances/{id}/sessions — the renter's own connection history for an
// instance (joined/left/duration_seconds). Account-scoped.
func (s *Server) handleInstanceSessions(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	id := r.PathValue("id")
	var owned bool
	if err := s.st.Pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM instances WHERE id=$1 AND account_id=$2)`,
		id, p.AccountID).Scan(&owned); err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	if !owned {
		httpx.WriteErr(w, http.StatusNotFound, httpx.CodeNotFound, "instance not found")
		return
	}
	rows, err := s.st.Pool.Query(r.Context(), `SELECT started_at, ended_at,
		EXTRACT(EPOCH FROM (COALESCE(ended_at, now()) - started_at))::bigint, bytes_in, bytes_out, src_ip_hash
		FROM connection_sessions WHERE instance_id=$1 ORDER BY started_at DESC LIMIT 200`, id)
	if err != nil {
		httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	var totalSecs int64
	for rows.Next() {
		var started time.Time
		var ended *time.Time
		var secs, bin, bout int64
		var srcHash string
		if err := rows.Scan(&started, &ended, &secs, &bin, &bout, &srcHash); err != nil {
			httpx.WriteErr(w, http.StatusInternalServerError, httpx.CodeInternal, "internal error")
			return
		}
		totalSecs += secs
		out = append(out, map[string]any{
			"started_at": started, "ended_at": ended, "duration_seconds": secs,
			"bytes_in": bin, "bytes_out": bout, "active": ended == nil, "source": srcHash[:12],
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"instance_id": id, "total_connected_seconds": totalSecs, "sessions": out,
	})
}
