package heartbeat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"nodehive/agent/internal/wire"
)

// beatOnce drives exactly one heartbeat against a stub control plane returning
// the supplied raw JSON body, and reports what OnTunnel saw.
func beatOnce(t *testing.T, body string) (fired bool, got *wire.TunnelParams) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	b := &Beater{
		Client: &wire.Client{BaseURL: srv.URL, Token: "nh_host_x"},
		Drift:  &Drift{},
		Exp:    &Expectation{},
		OnTunnel: func(tp *wire.TunnelParams) {
			fired, got = true, tp
		},
	}
	b.beat(context.Background())
	return fired, got
}

// The refresh channel: a gateway re-key, a DNS change, or a host that enrolled
// before its gateway existed can ONLY be delivered by heartbeat, because
// register fires exactly once per host (a second register is 409
// already_registered).
func TestHeartbeatDeliversTunnelParams(t *testing.T) {
	fired, got := beatOnce(t, `{"expected_instances":[],"tunnel":{
		"wg_ip":"10.77.0.2","wg_prefix_len":24,"wg_mtu":1380,
		"gateway_pubkey":"gw-key","gateway_endpoint":"gw.nodehive.io:51820",
		"gateway_allowed_ips":"10.77.0.1/32","persistent_keepalive_s":25}}`)
	if !fired {
		t.Fatal("OnTunnel must fire when the control plane sends params")
	}
	if got.WGIP != "10.77.0.2" || got.GatewayPubkey != "gw-key" || got.GatewayEndpoint != "gw.nodehive.io:51820" {
		t.Fatalf("params not delivered intact: %+v", got)
	}
	if !got.Complete() {
		t.Fatal("both halves present should be Complete()")
	}
}

// 🔴 The outage-prevention test.
//
// A response with no tunnel key means "the control plane said nothing this
// beat" — an older control plane, or a gateway half not yet known. It must NOT
// be read as revocation, so OnTunnel must not fire at all and a running tunnel
// is left strictly alone. If this ever fires, a control-plane hiccup becomes a
// fleet-wide outage.
func TestAbsentTunnelIsSilenceNotRevocation(t *testing.T) {
	fired, _ := beatOnce(t, `{"expected_instances":[]}`)
	if fired {
		t.Fatal("OnTunnel MUST NOT fire on an absent tunnel — absence is silence, never revocation")
	}
}

// An explicit JSON null is the same as absent.
func TestNullTunnelIsAlsoSilence(t *testing.T) {
	fired, _ := beatOnce(t, `{"expected_instances":[],"tunnel":null}`)
	if fired {
		t.Fatal("OnTunnel MUST NOT fire on a null tunnel")
	}
}

// A host that enrolled into an empty fleet gets only the host half at first.
// It must still be delivered so the agent can log honest progress, but it is
// not yet configurable.
func TestPartialTunnelStillDelivered(t *testing.T) {
	fired, got := beatOnce(t, `{"expected_instances":[],"tunnel":{"wg_ip":"10.77.0.2","wg_prefix_len":24}}`)
	if !fired {
		t.Fatal("a host-half-only payload should still be delivered")
	}
	if !got.HasHost() || got.HasGateway() || got.Complete() {
		t.Fatalf("host half only: HasHost=%v HasGateway=%v Complete=%v", got.HasHost(), got.HasGateway(), got.Complete())
	}
}

// An agent that does not manage its own tunnel (every Linux host today: nil
// OnTunnel) must beat normally and never panic when params arrive.
func TestNilOnTunnelIsSafe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"expected_instances":[],"tunnel":{"wg_ip":"10.77.0.2"}}`))
	}))
	defer srv.Close()
	b := &Beater{
		Client: &wire.Client{BaseURL: srv.URL, Token: "nh_host_x"},
		Drift:  &Drift{}, Exp: &Expectation{},
		// OnTunnel deliberately nil — the installer owns wg0.conf.
	}
	b.beat(context.Background()) // must not panic
}

// R-08 must survive the addition: expected_instances stays the mandatory full
// list, and a response missing it is still a protocol error even when a
// perfectly good tunnel object is present.
func TestTunnelDoesNotWeakenR08(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tunnel":{"wg_ip":"10.77.0.2"}}`))
	}))
	defer srv.Close()
	c := &wire.Client{BaseURL: srv.URL, Token: "nh_host_x"}
	if _, _, err := c.Heartbeat(context.Background(), wire.HeartbeatRequest{}); err == nil {
		t.Fatal("a response missing expected_instances must stay a protocol error (R-08), tunnel present or not")
	}
}

// The request shape must not have changed — a WIN-1 agent still sends exactly
// what contracts/wire-v1.md says it sends.
func TestHeartbeatRequestShapeUnchanged(t *testing.T) {
	var seen map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&seen)
		_, _ = w.Write([]byte(`{"expected_instances":[]}`))
	}))
	defer srv.Close()
	b := &Beater{
		Client: &wire.Client{BaseURL: srv.URL, Token: "nh_host_x"},
		Drift:  &Drift{}, Exp: &Expectation{},
		Sources: Sources{AgentVersion: "v1", HandshakeAge: func() int { return 7 }},
	}
	b.beat(context.Background())
	for _, want := range []string{"agent_version", "running_vms", "wg_handshake_age_s", "preflight_errors", "drift"} {
		if _, ok := seen[want]; !ok {
			t.Errorf("heartbeat request lost contract field %q: %v", want, seen)
		}
	}
	if _, leaked := seen["tunnel"]; leaked {
		t.Error("the agent must not send tunnel params back up — it is a response-only field")
	}
}
