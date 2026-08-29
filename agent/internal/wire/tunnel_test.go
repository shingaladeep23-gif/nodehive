package wire

import (
	"encoding/json"
	"testing"
)

// ---- BACKWARD COMPATIBILITY (WIN-1) ----
//
// The population at risk is every already-enrolled Linux host. They run a
// binary that has never heard of `tunnel`, and they must keep working
// untouched. These tests PROVE that rather than asserting it.

// legacyRegisterResponse is the register response shape EXACTLY as it existed
// before WIN-1 (contracts/wire-v1.md, pre-2026-08-26). A copy on purpose: if
// someone later "tidies" it to reuse RegisterResponse, the test stops testing
// what it claims to test.
type legacyRegisterResponse struct {
	HostID             string `json:"host_id"`
	AgentToken         string `json:"agent_token"`
	HeartbeatIntervalS int    `json:"heartbeat_interval_s"`
	PortBlockStart     int    `json:"port_block_start"`
	PortBlockSize      int    `json:"port_block_size"`
}

// A pre-WIN-1 agent decoding a WIN-1 control plane's response must succeed and
// read every field it knows. This is the whole fleet-safety claim: Go's
// encoding/json ignores unknown fields, and nothing in this repo sets
// DisallowUnknownFields.
func TestLegacyAgentIgnoresTunnelField(t *testing.T) {
	// What a WIN-1 control plane now sends.
	modern := RegisterResponse{
		HostID: "h-1", AgentToken: "nh_host_x", HeartbeatIntervalS: 15,
		PortBlockStart: 20000, PortBlockSize: 1000,
		Tunnel: &TunnelParams{
			WGIP: "10.77.0.2", WGPrefixLen: 24, WGMTU: 1380,
			GatewayPubkey: "gw-key", GatewayEndpoint: "gw.nodehive.io:51820",
			GatewayAllowedIPs: "10.77.0.1/32", PersistentKeepaliveS: 25,
		},
	}
	raw, err := json.Marshal(modern)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var legacy legacyRegisterResponse
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatalf("a pre-WIN-1 agent MUST decode a WIN-1 response: %v", err)
	}
	if legacy.HostID != "h-1" || legacy.AgentToken != "nh_host_x" ||
		legacy.HeartbeatIntervalS != 15 || legacy.PortBlockStart != 20000 || legacy.PortBlockSize != 1000 {
		t.Fatalf("pre-WIN-1 fields corrupted by the addition: %+v", legacy)
	}
}

// The reverse deployment ordering: a WIN-1 agent talking to a control plane
// that has not been upgraded yet. It must degrade to "not provisioned", not
// crash on the nil pointer and not read absence as revocation.
func TestModernAgentAgainstLegacyControlPlane(t *testing.T) {
	raw, err := json.Marshal(legacyRegisterResponse{
		HostID: "h-1", AgentToken: "nh_host_x", HeartbeatIntervalS: 15,
		PortBlockStart: 20000, PortBlockSize: 1000,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var modern RegisterResponse
	if err := json.Unmarshal(raw, &modern); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if modern.Tunnel != nil {
		t.Fatalf("absent tunnel must decode as nil, got %+v", modern.Tunnel)
	}
	// Every predicate must be nil-safe — this is what stops a nil-pointer panic
	// in the agent when the control plane is older or simply quiet.
	if modern.Tunnel.HasHost() || modern.Tunnel.HasGateway() || modern.Tunnel.Complete() {
		t.Fatal("nil TunnelParams predicates must all report false, not panic")
	}
}

// An absent tunnel must not appear in the JSON at all. A present-but-empty
// object is a different message and would invite an agent to act on nothing.
func TestTunnelOmittedEntirelyWhenNil(t *testing.T) {
	raw, err := json.Marshal(RegisterResponse{HostID: "h-1"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, present := generic["tunnel"]; present {
		t.Fatalf("nil Tunnel must omit the key entirely, got %s", raw)
	}
}

// Field names are the contract (contracts/wire-v1.md). Renaming one silently
// breaks every deployed agent, so pin them.
func TestTunnelJSONFieldNamesMatchContract(t *testing.T) {
	raw, err := json.Marshal(&TunnelParams{
		WGIP: "10.77.0.2", WGPrefixLen: 24, WGMTU: 1380,
		GatewayPubkey: "k", GatewayEndpoint: "e:51820",
		GatewayAllowedIPs: "10.77.0.1/32", PersistentKeepaliveS: 25,
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, want := range []string{
		"wg_ip", "wg_prefix_len", "wg_mtu",
		"gateway_pubkey", "gateway_endpoint", "gateway_allowed_ips", "persistent_keepalive_s",
	} {
		if _, ok := got[want]; !ok {
			t.Errorf("contract field %q missing from the wire shape", want)
		}
	}
	if len(got) != 7 {
		t.Errorf("unexpected field count %d — a field was added without updating the contract: %s", len(got), raw)
	}
}

// ---- half-availability: the case that actually happens ----

func TestTunnelHalves(t *testing.T) {
	cases := []struct {
		name                        string
		tp                          *TunnelParams
		wantHost, wantGW, wantWhole bool
	}{
		{"nil", nil, false, false, false},
		{"host only — enrolled before the gateway registered",
			&TunnelParams{WGIP: "10.77.0.2", WGPrefixLen: 24}, true, false, false},
		{"gateway only — assigned an IP not yet allocated",
			&TunnelParams{GatewayPubkey: "k", GatewayEndpoint: "e:51820"}, false, true, false},
		{"both — configurable",
			&TunnelParams{WGIP: "10.77.0.2", GatewayPubkey: "k", GatewayEndpoint: "e:51820"}, true, true, true},
		{"partial gateway is NOT a gateway",
			&TunnelParams{GatewayPubkey: "k"}, false, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.tp.HasHost(); got != c.wantHost {
				t.Errorf("HasHost=%v want %v", got, c.wantHost)
			}
			if got := c.tp.HasGateway(); got != c.wantGW {
				t.Errorf("HasGateway=%v want %v", got, c.wantGW)
			}
			if got := c.tp.Complete(); got != c.wantWhole {
				t.Errorf("Complete=%v want %v", got, c.wantWhole)
			}
		})
	}
}

// ---- the security control (wire-contract-spec.md §1.4) ----
//
// AllowedIPs is served by the control plane but must be VALIDATED by the agent.
// A compromised or misconfigured control plane must not be able to instruct
// hosts to route each other's traffic (UNIFIED_DESIGN 5.1).
func TestValidateAllowedIPsRejectsWidening(t *testing.T) {
	if err := ValidateAllowedIPs("10.77.0.1/32"); err != nil {
		t.Fatalf("the legitimate gateway /32 must pass: %v", err)
	}
	bad := []struct{ cidr, why string }{
		{"10.77.0.0/16", "the whole pool — every host would route its neighbours"},
		{"10.77.0.1/24", "a /24 still reaches 254 other hosts"},
		{"0.0.0.0/0", "default route — the entire internet through the tunnel"},
		{"192.168.1.1/32", "a /32, but outside the pool: points at someone's home LAN"},
		{"10.77.0.1", "not a CIDR at all"},
		{"", "empty"},
		{"garbage", "not parseable"},
	}
	for _, c := range bad {
		t.Run(c.cidr, func(t *testing.T) {
			if err := ValidateAllowedIPs(c.cidr); err == nil {
				t.Errorf("MUST reject %q (%s) — widening the hub invariant", c.cidr, c.why)
			}
		})
	}
}
