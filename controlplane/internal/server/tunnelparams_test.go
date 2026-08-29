package server

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func sp(s string) *string { return &s }
func ip(i int) *int       { return &i }

// The emit rules from wire-contract-spec.md §2.2. Pure, so the whole matrix is
// testable with no database — which matters because qa/e2e skips without one.
func TestBuildTunnelParams(t *testing.T) {
	cases := []struct {
		name                     string
		wgIP, gwPubkey, gwHost   *string
		gwPort                   *int
		wantNil                  bool
		wantIP, wantKey, wantEnd string
	}{
		{
			name:    "no gateway and no ip — a host enrolling into an empty fleet",
			wantNil: true,
		},
		{
			// The regression guard for the LEFT JOIN. assignGatewayAndWGIP
			// deliberately leaves gateway_id NULL when no gateway exists, so
			// this is a NORMAL enrolment, not an error.
			name:   "wg_ip only — gateway not provisioned yet",
			wgIP:   sp("10.77.0.2"),
			wantIP: "10.77.0.2",
		},
		{
			name:     "assigned to a gateway that has not registered its key yet",
			wgIP:     sp("10.77.0.2"),
			gwHost:   sp("gw.nodehive.io"),
			gwPubkey: nil,
			wantIP:   "10.77.0.2",
			// gateway half must be ENTIRELY absent, not partially filled
		},
		{
			name:     "gateway registered but public_host not set",
			wgIP:     sp("10.77.0.2"),
			gwPubkey: sp("gw-key"),
			gwHost:   nil,
			wantIP:   "10.77.0.2",
		},
		{
			name:     "fully provisioned",
			wgIP:     sp("10.77.0.9"),
			gwPubkey: sp("gw-key"),
			gwHost:   sp("gw.nodehive.io"),
			gwPort:   ip(51820),
			wantIP:   "10.77.0.9",
			wantKey:  "gw-key",
			wantEnd:  "gw.nodehive.io:51820",
		},
		{
			name:     "non-default listen port is honoured, not hardcoded",
			wgIP:     sp("10.77.0.9"),
			gwPubkey: sp("gw-key"),
			gwHost:   sp("gw2.nodehive.io"),
			gwPort:   ip(51821),
			wantIP:   "10.77.0.9",
			wantKey:  "gw-key",
			wantEnd:  "gw2.nodehive.io:51821",
		},
		{
			name:     "empty strings are treated as absent, not as values",
			wgIP:     sp(""),
			gwPubkey: sp(""),
			gwHost:   sp(""),
			wantNil:  true,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := buildTunnelParams(c.wgIP, c.gwPubkey, c.gwHost, c.gwPort)
			if c.wantNil {
				if got != nil {
					t.Fatalf("want nil (omit the key entirely), got %+v", got)
				}
				return
			}
			if got == nil {
				t.Fatal("want params, got nil")
			}
			if got.WGIP != c.wantIP {
				t.Errorf("WGIP=%q want %q", got.WGIP, c.wantIP)
			}
			if got.GatewayPubkey != c.wantKey {
				t.Errorf("GatewayPubkey=%q want %q", got.GatewayPubkey, c.wantKey)
			}
			if got.GatewayEndpoint != c.wantEnd {
				t.Errorf("GatewayEndpoint=%q want %q", got.GatewayEndpoint, c.wantEnd)
			}
			// All-or-nothing: never ship half a gateway.
			if (got.GatewayPubkey == "") != (got.GatewayEndpoint == "") {
				t.Errorf("partial gateway half emitted: %+v", got)
			}
			// The host half always travels with its prefix, or the agent
			// cannot build an Address line.
			if got.WGIP != "" && (got.WGPrefixLen == 0 || got.WGMTU == 0) {
				t.Errorf("wg_ip without prefix/mtu: %+v", got)
			}
			// AllowedIPs rides with the gateway half and is never widened.
			if got.GatewayPubkey != "" && got.GatewayAllowedIPs != tunnelAllowedIPs {
				t.Errorf("GatewayAllowedIPs=%q want %q", got.GatewayAllowedIPs, tunnelAllowedIPs)
			}
		})
	}
}

// The served JSON must carry exactly the contract's field names, and must omit
// absent halves rather than sending empty strings.
func TestTunnelParamsJSONMatchesContract(t *testing.T) {
	raw, err := json.Marshal(buildTunnelParams(sp("10.77.0.2"), nil, nil, nil))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, want := range []string{"wg_ip", "wg_prefix_len", "wg_mtu"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing contract field %q in %s", want, raw)
		}
	}
	for _, absent := range []string{"gateway_pubkey", "gateway_endpoint", "gateway_allowed_ips", "persistent_keepalive_s"} {
		if _, present := got[absent]; present {
			t.Errorf("absent gateway half must be omitted, but %q is present: %s", absent, raw)
		}
	}
}

// The constants we SERVE must equal the ones the installer WRITES. Without this
// the two drift apart silently and a Windows host ends up on a different MTU or
// keepalive than a Linux one, for no reason anybody would ever notice.
func TestServedTunnelConstantsMatchTemplate(t *testing.T) {
	b, err := os.ReadFile("../../../agent/installer/wg0.conf.tmpl")
	if err != nil {
		t.Skipf("installer template not readable: %v", err)
	}
	tmpl := string(b)

	find := func(re string) string {
		m := regexp.MustCompile(re).FindStringSubmatch(tmpl)
		if len(m) < 2 {
			t.Fatalf("template does not match %q — did wg0.conf.tmpl change shape?", re)
		}
		return strings.TrimSpace(m[1])
	}

	if got := find(`(?m)^MTU\s*=\s*(\d+)`); got != strconv.Itoa(tunnelMTU) {
		t.Errorf("MTU: template=%s served=%d — they must agree", got, tunnelMTU)
	}
	if got := find(`(?m)^AllowedIPs\s*=\s*(\S+)`); got != tunnelAllowedIPs {
		t.Errorf("AllowedIPs: template=%s served=%s — they must agree", got, tunnelAllowedIPs)
	}
	if got := find(`(?m)^PersistentKeepalive\s*=\s*(\d+)`); got != strconv.Itoa(tunnelKeepaliveS) {
		t.Errorf("PersistentKeepalive: template=%s served=%d — they must agree", got, tunnelKeepaliveS)
	}
	// Address = __HOST_WG_IP__/24 — the prefix length we serve.
	if got := find(`(?m)^Address\s*=\s*\S+?/(\d+)`); got != strconv.Itoa(tunnelPrefixLen) {
		t.Errorf("Address prefix: template=/%s served=/%d — they must agree", got, tunnelPrefixLen)
	}
	// The default listen port lives in the Endpoint line.
	if got := find(`(?m)^Endpoint\s*=\s*\S+:(\d+)`); got != strconv.Itoa(defaultWGListenPort) {
		t.Errorf("Endpoint port: template=%s served=%d — they must agree", got, defaultWGListenPort)
	}
}
