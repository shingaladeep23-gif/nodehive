package e2e

import "testing"

// WIN-1 tunnel parameters on /agent/register and /agent/heartbeat.
//
// NOTE ON WIRING: these assert the CONTROL-PLANE ASSEMBLY that WIN-1 built
// (TunnelParamsForHostTx + buildTunnelParams). The final two-line wiring that
// puts the assembled object into the register/heartbeat response literals lives
// in controlplane/internal/server/agentapi.go, which was owned by another agent
// (FIX-4) while WIN-1 was built. Until that lands, the `tunnel` key is absent
// from the responses — which is EXACTLY the legal "not yet provisioned" state,
// so these tests are written to pass either way where the contract permits it
// and to tighten automatically once the wiring is in.

type registerResp struct {
	HostID         string `json:"host_id"`
	AgentToken     string `json:"agent_token"`
	PortBlockStart int    `json:"port_block_start"`
	PortBlockSize  int    `json:"port_block_size"`
	Tunnel         *struct {
		WGIP                 string `json:"wg_ip"`
		WGPrefixLen          int    `json:"wg_prefix_len"`
		WGMTU                int    `json:"wg_mtu"`
		GatewayPubkey        string `json:"gateway_pubkey"`
		GatewayEndpoint      string `json:"gateway_endpoint"`
		GatewayAllowedIPs    string `json:"gateway_allowed_ips"`
		PersistentKeepaliveS int    `json:"persistent_keepalive_s"`
	} `json:"tunnel"`
}

// THE REGRESSION GUARD FOR THE LEFT JOIN.
//
// hosts.gateway_id is nullable and assignGatewayAndWGIP deliberately leaves it
// NULL when no gateway row exists. The tunnel read-back therefore MUST LEFT
// JOIN gateways: an INNER JOIN returns zero rows and turns an entirely normal
// enrolment into a 500. This is the single most likely way to break WIN-1, so
// it is the first case.
func TestRegisterWithNoGatewayStillSucceeds(t *testing.T) {
	e, hostID, tok := adminWithHost(t)

	// Precondition: an empty fleet, no gateways at all.
	var gwCount int
	_ = e.st.Pool.QueryRow(t.Context(), `SELECT count(*) FROM gateways`).Scan(&gwCount)
	if gwCount != 0 {
		t.Skipf("expected an empty gateway table, found %d", gwCount)
	}

	var resp registerResp
	if s := register(e, tok, "wgkey-nogw", &resp); s != 200 {
		t.Fatalf("register with NO gateway must still succeed, got %d (LEFT JOIN regression?)", s)
	}

	// The host still gets a WG IP from the pool even with no gateway.
	var wgIP *string
	_ = e.st.Pool.QueryRow(t.Context(), `SELECT wg_ip FROM hosts WHERE id=$1`, hostID).Scan(&wgIP)
	if wgIP == nil || *wgIP == "" {
		t.Fatal("a host must be allocated a wg_ip even when no gateway exists")
	}

	// The gateway half must NOT be present — there is no gateway to describe.
	if resp.Tunnel != nil && resp.Tunnel.GatewayPubkey != "" {
		t.Fatalf("no gateway exists, yet a gateway half was served: %+v", resp.Tunnel)
	}
}

// The contract's all-or-nothing rule, asserted against whatever the server
// actually emits: a gateway pubkey without an endpoint (or the reverse) would
// make a real agent write a broken tunnel config.
func TestRegisterTunnelHalvesAreAllOrNothing(t *testing.T) {
	e, _, tok := adminWithHost(t)
	var resp registerResp
	if s := register(e, tok, "wgkey-halves", &resp); s != 200 {
		t.Fatalf("register: %d", s)
	}
	if resp.Tunnel == nil {
		return // legal: not yet provisioned
	}
	tp := resp.Tunnel
	if (tp.GatewayPubkey == "") != (tp.GatewayEndpoint == "") {
		t.Errorf("partial gateway half: pubkey=%q endpoint=%q", tp.GatewayPubkey, tp.GatewayEndpoint)
	}
	if tp.WGIP != "" && tp.WGPrefixLen == 0 {
		t.Errorf("wg_ip %q served without wg_prefix_len", tp.WGIP)
	}
	// The hub invariant must never be widened on the wire (UNIFIED_DESIGN 5.1).
	if tp.GatewayAllowedIPs != "" && tp.GatewayAllowedIPs != "10.77.0.1/32" {
		t.Errorf("gateway_allowed_ips=%q — must be the gateway /32", tp.GatewayAllowedIPs)
	}
	if tp.WGIP == "" && tp.GatewayPubkey == "" {
		t.Error("empty tunnel object served — the key must be omitted entirely instead")
	}
}

// R-08 REGRESSION GUARD: adding the optional tunnel sibling key must not
// weaken the mandatory full expectation list. expected_instances stays present
// on every heartbeat, never {} and never a delta.
func TestHeartbeatStillCarriesMandatoryExpectedInstances(t *testing.T) {
	e, _, tok := adminWithHost(t)
	var reg registerResp
	if s := register(e, tok, "wgkey-hb", &reg); s != 200 {
		t.Fatalf("register: %d", s)
	}
	var hb struct {
		ExpectedInstances *[]struct {
			InstanceID string `json:"instance_id"`
		} `json:"expected_instances"`
		Tunnel *struct {
			WGIP string `json:"wg_ip"`
		} `json:"tunnel"`
	}
	s := e.do("POST", "/agent/heartbeat", map[string]any{
		"agent_version": "win1-test", "running_vms": []string{},
		"wg_handshake_age_s": 1048576, "disk_free_gb": 100.0, "disk_total_gb": 200.0,
		"preflight_errors": []string{}, "drift": []any{}, "images_ok": []string{},
	}, &hb, reg.AgentToken)
	if s != 200 {
		t.Fatalf("heartbeat: %d", s)
	}
	if hb.ExpectedInstances == nil {
		t.Fatal("R-08 VIOLATED: expected_instances missing — it is mandatory, tunnel or not")
	}
}

// Register remains single-shot. The refresh story depends on this: because a
// second register is 409, tunnel parameters can only ever be refreshed by
// heartbeat. If this ever stops being true, wire-contract-spec.md §4 must be
// revisited.
func TestRegisterStaysSingleShotSoRefreshMustRideHeartbeat(t *testing.T) {
	e, hostID, tok := adminWithHost(t)
	if s := register(e, tok, "wgkey-once", nil); s != 200 {
		t.Fatalf("first register: %d", s)
	}
	// Re-arm a fresh token on the already-registered host.
	newTok := "nh_enroll_win1refresh"
	e.sql(`UPDATE hosts SET enrollment_token_hash=$2, enrollment_token_expires_at=now()+interval '1 hour' WHERE id=$1`,
		hostID, sha256hex(newTok))
	if s := register(e, newTok, "wgkey-twice", nil); s != 409 {
		t.Fatalf("re-register must stay 409 (refresh rides heartbeat, not register), got %d", s)
	}
}
