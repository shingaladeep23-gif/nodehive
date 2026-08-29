package config

import "testing"

const legacyAgentYAML = `
control_plane_url: https://api.nodehive.io
enrollment_token: nh_enroll_x
wg_interface: wg0
state_dir: /var/lib/nodehive
log_level: info
images:
  - filename: g-v1.qcow2
    sha256: abc
    url: https://images.nodehive.io/g-v1.qcow2
gpus:
  - pci_address: "0000:01:00.0"
    audio_pci_address: "0000:01:00.1"
    model: RTX 4090
    vram_mb: 24576
`

// THE fleet-safety test for WIN-1.
//
// Every host enrolled before WIN-1 has an agent.yaml with no tunnel_managed
// key. config.Load uses KnownFields(true), so adding a struct field must not
// change how those files load, and the missing key must yield the SAFE value.
//
// false means: the agent reads its tunnel and never writes it. On Linux the
// installer wrote and hand-verified wg0.conf during founder pairing (R-21);
// an agent that rewrote it from server-supplied values could take a working
// production host offline, and would have done it to itself.
func TestLegacyConfigLoadsWithTunnelManagedFalse(t *testing.T) {
	c, err := Load(write(t, legacyAgentYAML))
	if err != nil {
		t.Fatalf("a pre-WIN-1 agent.yaml MUST still load: %v", err)
	}
	if c.TunnelManaged {
		t.Fatal("missing tunnel_managed must default to FALSE — the zero value is the safe value")
	}
	// The rest of the file must be unaffected by the addition.
	if c.WGInterface != "wg0" || c.ControlPlaneURL != "https://api.nodehive.io" {
		t.Fatalf("legacy fields corrupted: %+v", c)
	}
}

// A host that genuinely owns its tunnel (wgwin) opts in explicitly.
func TestTunnelManagedOptIn(t *testing.T) {
	c, err := Load(write(t, legacyAgentYAML+"tunnel_managed: true\n"))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !c.TunnelManaged {
		t.Fatal("tunnel_managed: true must be honoured")
	}
}

// Documents the deployment-ordering hazard rather than leaving it to be
// discovered in production: because Load uses KnownFields(true), writing
// tunnel_managed into an agent.yaml on a host whose BINARY predates WIN-1
// hard-fails that agent at startup. The key must never be written to a host
// until its binary is new enough.
//
// The assertion here is the mechanism itself — an unknown key is fatal — which
// is exactly why the ordering matters.
func TestUnknownKeyStillHardFails(t *testing.T) {
	if _, err := Load(write(t, legacyAgentYAML+"some_future_key: true\n")); err == nil {
		t.Fatal("unknown keys must hard-fail (KnownFields); this is what makes config additions order-sensitive")
	}
}
