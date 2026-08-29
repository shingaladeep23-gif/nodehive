// Package wire is the agent side of contracts/wire-v1.md (FROZEN). Field
// names mirror the §2.1 tables verbatim (R-08/R-22); any change here pays the
// same-PR tax: mockhived + TE-0 + D5 docs.
package wire

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// ErrUnauthorized is surfaced on any 401: enrolling -> token rejected exit;
// steady-state -> AUTH REVOKED halt + 5-min retry (§2.3).
var ErrUnauthorized = fmt.Errorf("unauthorized")

// ErrAlreadyRegistered maps 409 already_registered (lost identity -> manual re-enroll).
var ErrAlreadyRegistered = fmt.Errorf("already_registered")

type RegisterRequest struct {
	EnrollmentToken string    `json:"enrollment_token"`
	WGPubkey        string    `json:"wg_pubkey"`
	AgentVersion    string    `json:"agent_version"`
	GPUs            []GPUInfo `json:"gpus"`
}

type GPUInfo struct {
	PCIAddress string `json:"pci_address"`
	Model      string `json:"model"`
	VRAMMB     int    `json:"vram_mb"`
}

type RegisterResponse struct {
	HostID             string `json:"host_id"`
	AgentToken         string `json:"agent_token"`
	HeartbeatIntervalS int    `json:"heartbeat_interval_s"`
	PortBlockStart     int    `json:"port_block_start"`
	PortBlockSize      int    `json:"port_block_size"`
	// Tunnel is OPTIONAL (WIN-1). Absent is a normal, expected state — a host
	// may enrol before any gateway exists, or before its assigned gateway has
	// registered its own key. Agents MUST read absence as "not yet
	// provisioned", never as revocation.
	Tunnel *TunnelParams `json:"tunnel,omitempty"`
}

// TunnelParams is everything a host needs to bring up its WireGuard tunnel,
// served by the control plane instead of being templated into wg0.conf by an
// installer out-of-band. The same object rides the heartbeat response, which is
// the refresh channel: register fires exactly once per host (a second register
// is 409 already_registered), so anything that changes afterwards — a gateway
// re-key, a DNS change, a host enrolling before its gateway existed — can only
// arrive on a heartbeat.
//
// The two halves are INDEPENDENTLY optional and each is all-or-nothing: wg_ip
// can be known while the gateway half is not. A half-populated gateway (a
// pubkey with no endpoint) is unusable and is never emitted.
type TunnelParams struct {
	// Host half. WGIP is bare ("10.77.0.2"); the agent composes the CIDR from
	// WGPrefixLen, because bare is what hosts.wg_ip stores and what the
	// gateway's peer list uses. One representation, no parse round trip.
	WGIP        string `json:"wg_ip,omitempty"`
	WGPrefixLen int    `json:"wg_prefix_len,omitempty"`
	WGMTU       int    `json:"wg_mtu,omitempty"`

	// Gateway half.
	GatewayPubkey   string `json:"gateway_pubkey,omitempty"`
	GatewayEndpoint string `json:"gateway_endpoint,omitempty"`
	// GatewayAllowedIPs is a SECURITY control, not a convenience: the gateway
	// /32 is what stops hosts reaching each other through the hub
	// (UNIFIED_DESIGN 5.1). Serving it centrally gives one authority, but the
	// agent MUST validate it before use (ValidateAllowedIPs) and refuse to
	// configure rather than widen — a compromised control plane must not be
	// able to instruct hosts to route each other's traffic.
	GatewayAllowedIPs    string `json:"gateway_allowed_ips,omitempty"`
	PersistentKeepaliveS int    `json:"persistent_keepalive_s,omitempty"`
}

// HasHost reports whether the host half is populated.
func (t *TunnelParams) HasHost() bool { return t != nil && t.WGIP != "" }

// HasGateway reports whether the gateway half is populated. Both halves are
// required before a tunnel can actually be configured.
func (t *TunnelParams) HasGateway() bool {
	return t != nil && t.GatewayPubkey != "" && t.GatewayEndpoint != ""
}

// Complete reports whether these params are sufficient to bring a tunnel up.
func (t *TunnelParams) Complete() bool { return t.HasHost() && t.HasGateway() }

// WGPool is the orchestrator's WireGuard address space (0016_orchestrator.sql).
// Nothing the control plane serves may point a host outside it.
const WGPool = "10.77.0.0/16"

// ValidateAllowedIPs enforces the hub-and-spoke invariant AGENT-SIDE before a
// served value is ever written into a tunnel config: AllowedIPs must be a
// single /32 inside 10.77.0.0/16 (UNIFIED_DESIGN 5.1 — hosts never reach each
// other through the hub).
//
// This is deliberately not "trust the control plane". A wider prefix would make
// every host route its neighbours' traffic, so a compromised or simply
// misconfigured control plane must be refused here rather than obeyed. The
// caller's contract is to abandon the reconfigure, not to fall back to a
// widened value.
func ValidateAllowedIPs(cidr string) error {
	ip, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return fmt.Errorf("gateway_allowed_ips %q: not a CIDR: %w", cidr, err)
	}
	if ip.To4() == nil {
		return fmt.Errorf("gateway_allowed_ips %q: must be IPv4", cidr)
	}
	if ones, bits := ipnet.Mask.Size(); ones != 32 || bits != 32 {
		return fmt.Errorf("gateway_allowed_ips %q: must be a single /32, got /%d", cidr, ones)
	}
	_, pool, err := net.ParseCIDR(WGPool)
	if err != nil { // unreachable: WGPool is a compile-time constant
		return err
	}
	if !pool.Contains(ip) {
		return fmt.Errorf("gateway_allowed_ips %q: outside the %s pool", cidr, WGPool)
	}
	return nil
}

type DriftEntry struct {
	InstanceID string `json:"instance_id,omitempty"`
	Kind       string `json:"kind"` // vm-shut-off|vm-missing|vm-unreachable|orphan-cleaned|port-conflict|mass-orphan-blocked
}

// Attestation is the measured-config report (Track S #5): what the agent can
// honestly measure about its own integrity, sent over the already-authenticated
// channel. It is deliberately NOT signed — on consumer hardware without a root
// of trust, a host-held signing key adds nothing beyond the bearer token (the
// same fundamental result as the §3 key-delivery correction; recorded in
// design/execution/track-s-checkpoint-resume.md §0.3). Value: drift detection
// + KYC-backed deterrence, never a cryptographic tamper-proof.
type Attestation struct {
	AgentSHA256 string `json:"agent_sha256"` // sha256 of the running agent binary
	NFTBase     bool   `json:"nft_base"`     // inet nodehive_base present + intact
	NFTTenants  bool   `json:"nft_tenants"`  // inet nodehive (DNAT/tenant table) present
}

type HeartbeatRequest struct {
	AgentVersion    string       `json:"agent_version"`
	RunningVMs      []string     `json:"running_vms"`
	WGHandshakeAgeS int          `json:"wg_handshake_age_s"`
	DiskFreeGB      float64      `json:"disk_free_gb"`
	DiskTotalGB     float64      `json:"disk_total_gb"`
	PreflightErrors []string     `json:"preflight_errors"`
	Drift           []DriftEntry `json:"drift"`
	ImagesOK        []string     `json:"images_ok"`
	// Attestation is optional (omitted by pre-#5 agents; the control plane then
	// leaves the host's attestation state untouched).
	Attestation *Attestation `json:"attestation,omitempty"`
}

type ExpectedInstance struct {
	InstanceID    string `json:"instance_id"`
	State         string `json:"state"`
	SSHPort       int    `json:"ssh_port"`
	GPUPCIAddress string `json:"gpu_pci_address"`
}

type heartbeatResponse struct {
	// Pointer so a response missing the key entirely is a protocol error,
	// never read as "empty fleet" (host-agent plan §2 invariant).
	ExpectedInstances *[]ExpectedInstance `json:"expected_instances"`
	// Tunnel is the refresh channel (WIN-1). Optional and absent by default:
	// a control plane that predates WIN-1 simply omits it, which is why it is
	// NOT a protocol error the way a missing expected_instances is.
	Tunnel *TunnelParams `json:"tunnel,omitempty"`
}

type Command struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"` // CREATE_VM | DELETE_VM | REBOOT_VM
	InstanceID string          `json:"instance_id"`
	Payload    json.RawMessage `json:"payload"`
}

type CreatePayload struct {
	VMName        string `json:"vm_name"`
	ImageVersion  string `json:"image_version"`
	SSHPublicKey  string `json:"ssh_public_key"`
	GPUPCIAddress string `json:"gpu_pci_address"`
	SSHPort       int    `json:"ssh_port"`
	VCPUs         int    `json:"vcpus"`
	RAMMB         int    `json:"ram_mb"`
	DiskGB        int    `json:"disk_gb"`
	// DataDiskGB, when > 0, attaches a separate data volume (vdb) the renter
	// LUKS-encrypts with their own passphrase over SSH. 0 = no data volume
	// (backward-compatible: the domain renders exactly as before). The host only
	// ever stores ciphertext on this volume.
	DataDiskGB int `json:"data_disk_gb,omitempty"`
	// RestoreCheckpoint, when non-empty, is the object-key prefix of the
	// renter-encrypted checkpoints this instance is being resumed from (Track S
	// #4). v1 agent behavior: accept + no-op — in the zero-knowledge default
	// tier restore is renter-driven in-guest (nodehive-checkpoint restore, after
	// the renter unlocks the data volume); agent-side materialization is
	// reserved for the opt-in escrow tier. Absent on normal creates.
	RestoreCheckpoint string `json:"restore_checkpoint,omitempty"`
}

type DeletePayload struct {
	VMName  string `json:"vm_name"`
	SSHPort int    `json:"ssh_port"`
}

type RebootPayload struct {
	VMName string `json:"vm_name"`
}

type CreateDetail struct {
	VMIP                string   `json:"vm_ip"`
	MAC                 string   `json:"mac"`
	HostKeyFingerprints []string `json:"host_key_fingerprints"`
}

type Result struct {
	Status       string `json:"status"` // ok | error
	ErrorMessage string `json:"error_message,omitempty"`
	Detail       any    `json:"detail,omitempty"`
}

// Client speaks the four agent endpoints. Token IS the host identity — no
// host_id parameters anywhere.
type Client struct {
	BaseURL string
	Token   string // nh_enroll_ during Register, nh_host_ after
	HTTP    *http.Client
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 60 * time.Second}
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) (int, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.http().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close() //nolint:errcheck
	if resp.StatusCode == http.StatusUnauthorized {
		return resp.StatusCode, ErrUnauthorized
	}
	if resp.StatusCode == http.StatusNoContent {
		return resp.StatusCode, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode >= 400 {
		return resp.StatusCode, fmt.Errorf("%s %s: status %d: %s", method, path, resp.StatusCode, truncate(raw, 512))
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, fmt.Errorf("%s %s: bad response body: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}

func (c *Client) Register(ctx context.Context, req RegisterRequest) (RegisterResponse, error) {
	var out RegisterResponse
	code, err := c.do(ctx, http.MethodPost, "/agent/register", req, &out)
	if code == http.StatusConflict {
		return out, ErrAlreadyRegistered
	}
	return out, err
}

// Heartbeat returns the MANDATORY full expectation list. A 200 without the
// `expected_instances` key is a protocol error (R-08), never an empty fleet.
// Heartbeat returns the mandatory full expectation list plus the OPTIONAL
// tunnel parameters (WIN-1). A nil *TunnelParams means "the control plane said
// nothing this beat" — either it predates WIN-1, or the gateway half is not
// known yet. It NEVER means "your tunnel was revoked": callers must leave a
// running tunnel alone on nil, or a control-plane hiccup becomes a fleet-wide
// outage.
func (c *Client) Heartbeat(ctx context.Context, req HeartbeatRequest) ([]ExpectedInstance, *TunnelParams, error) {
	var out heartbeatResponse
	if _, err := c.do(ctx, http.MethodPost, "/agent/heartbeat", req, &out); err != nil {
		return nil, nil, err
	}
	if out.ExpectedInstances == nil {
		return nil, nil, fmt.Errorf("heartbeat response missing expected_instances (protocol error, R-08)")
	}
	return *out.ExpectedInstances, out.Tunnel, nil
}

// Poll long-polls /agent/commands; nil slice on 204. Delivery is ACK-on-fetch
// server-side.
func (c *Client) Poll(ctx context.Context, waitS int) ([]Command, error) {
	var out []Command
	code, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/agent/commands?wait=%d", waitS), nil, &out)
	if err != nil {
		return nil, err
	}
	if code == http.StatusNoContent {
		return nil, nil
	}
	return out, nil
}

// PostResult: server replies {recorded:true} always; first-result-wins.
func (c *Client) PostResult(ctx context.Context, commandID string, r Result) error {
	_, err := c.do(ctx, http.MethodPost, "/agent/commands/"+commandID+"/result", r, nil)
	return err
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "..."
	}
	return string(b)
}
