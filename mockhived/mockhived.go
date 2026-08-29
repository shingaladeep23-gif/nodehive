// Package mockhived is the ONE protocol fixture (R-31): a fake nodehived that
// speaks contracts/wire-v1.md end-to-end (register -> DRAINING, 15 s heartbeats,
// long-poll, strictly-serial execution, results with fake-but-stable
// fingerprints) plus the merged failure-mode vocabulary as a control file:
//
//	fail-create-once | fail-create-always | ack-then-die | duplicate-result |
//	slow-create:<s>  | report-drift:<kind> | attest-fail
//
// The control file is re-read at each command dispatch so tests flip modes
// mid-run. Embeddable in-process (TE-0) or via cmd/mockhived.
package mockhived

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Config struct {
	APIURL            string
	EnrollToken       string
	ControlFile       string
	StateDir          string
	HeartbeatInterval time.Duration
	AgentVersion      string
	// ExitFn implements ack-then-die. Default os.Exit; in-process tests
	// override it to cancel the agent's context instead.
	ExitFn func(code int)
}

type identity struct {
	HostID         string `json:"host_id"`
	AgentToken     string `json:"agent_token"`
	PortBlockStart int    `json:"port_block_start"`
	PortBlockSize  int    `json:"port_block_size"`
	// Tunnel (WIN-1) is optional and absent is NORMAL — a host may enrol
	// before any gateway exists. The fixture models it so TE-0 exercises the
	// real shape rather than merely tolerating an unknown key.
	Tunnel *tunnelParams `json:"tunnel,omitempty"`
}

// tunnelParams mirrors contracts/wire-v1.md POST /agent/register -> tunnel.
type tunnelParams struct {
	WGIP                 string `json:"wg_ip,omitempty"`
	WGPrefixLen          int    `json:"wg_prefix_len,omitempty"`
	WGMTU                int    `json:"wg_mtu,omitempty"`
	GatewayPubkey        string `json:"gateway_pubkey,omitempty"`
	GatewayEndpoint      string `json:"gateway_endpoint,omitempty"`
	GatewayAllowedIPs    string `json:"gateway_allowed_ips,omitempty"`
	PersistentKeepaliveS int    `json:"persistent_keepalive_s,omitempty"`
}

type wireCommand struct {
	ID         string          `json:"id"`
	Type       string          `json:"type"`
	InstanceID string          `json:"instance_id"`
	Payload    json.RawMessage `json:"payload"`
}

type driftEntry struct {
	InstanceID string `json:"instance_id,omitempty"`
	Kind       string `json:"kind"`
}

type Agent struct {
	cfg      Config
	client   *http.Client
	id       identity
	mu       sync.Mutex
	vms      map[string]int  // vm_name -> ssh_port ("running" fake domains)
	seenOnce map[string]bool // fail-create-once: command ids already failed
	done     map[string]json.RawMessage
	drift    []driftEntry
	// lastTunnel is the most recent WIN-1 tunnel payload seen on a heartbeat
	// (nil = the control plane has said nothing yet). Exposed via LastTunnel so
	// TE-0 can assert the refresh channel actually converges.
	lastTunnel *tunnelParams
}

// LastTunnel reports the tunnel parameters most recently delivered by the
// control plane, and whether any have been. TE-0 uses it to prove that a host
// which enrolled before its gateway existed later receives them on a heartbeat
// without re-registering — the case that makes consumer self-serve work.
func (a *Agent) LastTunnel() (wgIP, gatewayPubkey, gatewayEndpoint string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastTunnel == nil {
		return "", "", "", false
	}
	return a.lastTunnel.WGIP, a.lastTunnel.GatewayPubkey, a.lastTunnel.GatewayEndpoint, true
}

// RegisteredTunnel reports the tunnel parameters returned at REGISTER (nil-safe).
func (a *Agent) RegisteredTunnel() (wgIP string, ok bool) {
	if a.id.Tunnel == nil {
		return "", false
	}
	return a.id.Tunnel.WGIP, true
}

func New(cfg Config) *Agent {
	if cfg.HeartbeatInterval == 0 {
		cfg.HeartbeatInterval = 15 * time.Second
	}
	if cfg.AgentVersion == "" {
		cfg.AgentVersion = "mockhived-dev"
	}
	if cfg.ExitFn == nil {
		cfg.ExitFn = os.Exit
	}
	return &Agent{cfg: cfg, client: &http.Client{Timeout: 40 * time.Second},
		vms: map[string]int{}, seenOnce: map[string]bool{}, done: map[string]json.RawMessage{}}
}

// Run registers (or resumes the persisted identity) and then drives the
// heartbeat + long-poll loops until ctx is cancelled.
func (a *Agent) Run(ctx context.Context) error {
	if err := a.loadState(); err != nil {
		return err
	}
	if a.id.AgentToken == "" {
		if err := a.register(ctx); err != nil {
			return err
		}
	}
	errCh := make(chan error, 2)
	go func() { errCh <- a.heartbeatLoop(ctx) }()
	go func() { errCh <- a.pollLoop(ctx) }()
	select {
	case <-ctx.Done():
		return nil
	case err := <-errCh:
		return err
	}
}

func (a *Agent) statePath(name string) string { return filepath.Join(a.cfg.StateDir, name) }

func (a *Agent) loadState() error {
	if a.cfg.StateDir == "" {
		return nil
	}
	if err := os.MkdirAll(a.cfg.StateDir, 0o755); err != nil {
		return err
	}
	if b, err := os.ReadFile(a.statePath("identity.json")); err == nil {
		_ = json.Unmarshal(b, &a.id)
	}
	if b, err := os.ReadFile(a.statePath("done.json")); err == nil {
		_ = json.Unmarshal(b, &a.done)
	}
	if b, err := os.ReadFile(a.statePath("vms.json")); err == nil {
		_ = json.Unmarshal(b, &a.vms)
	}
	return nil
}

func (a *Agent) saveState() {
	if a.cfg.StateDir == "" {
		return
	}
	ib, _ := json.Marshal(a.id)
	_ = os.WriteFile(a.statePath("identity.json"), ib, 0o600)
	db, _ := json.Marshal(a.done)
	_ = os.WriteFile(a.statePath("done.json"), db, 0o644)
	vb, _ := json.Marshal(a.vms)
	_ = os.WriteFile(a.statePath("vms.json"), vb, 0o644)
}

func (a *Agent) register(ctx context.Context) error {
	body := map[string]any{
		"enrollment_token": a.cfg.EnrollToken,
		"wg_pubkey":        "mock-wg-pubkey-" + a.cfg.AgentVersion,
		"agent_version":    a.cfg.AgentVersion,
		"gpus": []map[string]any{
			{"pci_address": "0000:01:00.0", "model": "RTX 4090 24GB", "vram_mb": 24576},
		},
	}
	var resp identity
	status, err := a.postJSON(ctx, "/agent/register", "", body, &resp)
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized {
		return fmt.Errorf("ENROLLMENT TOKEN REJECTED")
	}
	if status != http.StatusOK {
		return fmt.Errorf("register: status %d", status)
	}
	a.id = resp
	a.saveState()
	return nil
}

func (a *Agent) heartbeatLoop(ctx context.Context) error {
	t := time.NewTicker(a.cfg.HeartbeatInterval)
	defer t.Stop()
	for {
		if err := a.heartbeat(ctx); err != nil && ctx.Err() == nil {
			fmt.Fprintf(os.Stderr, "mockhived: heartbeat: %v\n", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

func (a *Agent) heartbeat(ctx context.Context) error {
	a.mu.Lock()
	running := make([]string, 0, len(a.vms))
	for name := range a.vms {
		running = append(running, "nh-"+shortID(name))
	}
	drift := a.drift
	a.drift = nil
	a.mu.Unlock()

	// Drift injection from the control file (report-drift:<kind>).
	for _, verb := range a.plan() {
		if k, ok := strings.CutPrefix(verb, "report-drift:"); ok {
			drift = append(drift, driftEntry{Kind: k})
		}
	}
	if drift == nil {
		drift = []driftEntry{}
	}
	// Measured-config attestation (Track S #5): healthy by default; the
	// attest-fail control verb reports a damaged isolation table so tests can
	// drive the quarantine path.
	attestOK := true
	for _, v := range a.plan() {
		if v == "attest-fail" {
			attestOK = false
		}
	}
	body := map[string]any{
		"agent_version":      a.cfg.AgentVersion,
		"running_vms":        running,
		"wg_handshake_age_s": 5,
		"disk_free_gb":       800.0,
		"disk_total_gb":      1000.0,
		"preflight_errors":   []string{},
		"drift":              drift,
		"images_ok":          []string{"nodehive-ubuntu2404-nv550-v1.qcow2"},
		"attestation": map[string]any{
			"agent_sha256": "mockhived-stable-sha256",
			"nft_base":     attestOK,
			"nft_tenants":  true,
		},
	}
	var resp struct {
		ExpectedInstances *[]json.RawMessage `json:"expected_instances"`
		// WIN-1 refresh channel: optional, and unlike expected_instances its
		// absence is NOT a conformance error — a control plane predating WIN-1
		// omits it, and so does one whose gateway half is not known yet.
		Tunnel *tunnelParams `json:"tunnel,omitempty"`
	}
	status, err := a.postJSON(ctx, "/agent/heartbeat", a.id.AgentToken, body, &resp)
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized {
		fmt.Fprintln(os.Stderr, "mockhived: AUTH REVOKED — halting execution")
		time.Sleep(5 * time.Minute)
		return nil
	}
	if status != http.StatusOK {
		return fmt.Errorf("heartbeat status %d", status)
	}
	if resp.ExpectedInstances == nil {
		// R-08: a heartbeat response without the key is a fatal conformance error.
		return fmt.Errorf("CONFORMANCE: heartbeat response missing expected_instances (never {})")
	}
	if err := checkTunnelConformance(resp.Tunnel); err != nil {
		return err
	}
	a.mu.Lock()
	a.lastTunnel = resp.Tunnel
	a.mu.Unlock()
	return nil
}

// checkTunnelConformance enforces the WIN-1 emit rules the control plane
// promises in contracts/wire-v1.md, so a violation fails TE-0 loudly instead of
// silently handing a real agent an unusable config.
//
// nil is always legal: absence means "not yet provisioned", never revocation.
func checkTunnelConformance(t *tunnelParams) error {
	if t == nil {
		return nil
	}
	// Each half is ALL-OR-NOTHING. A pubkey with no endpoint (or the reverse)
	// is exactly the half-populated state that would make an agent write a
	// broken tunnel config.
	if (t.GatewayPubkey == "") != (t.GatewayEndpoint == "") {
		return fmt.Errorf("CONFORMANCE: tunnel gateway half is partial (pubkey=%q endpoint=%q) — must be all-or-nothing",
			t.GatewayPubkey, t.GatewayEndpoint)
	}
	if t.WGIP != "" && t.WGPrefixLen == 0 {
		return fmt.Errorf("CONFORMANCE: tunnel wg_ip %q sent without wg_prefix_len", t.WGIP)
	}
	// The hub-and-spoke invariant (UNIFIED_DESIGN 5.1): hosts never reach each
	// other through the gateway, so AllowedIPs is the gateway /32 and nothing
	// wider. The fixture refuses a widened value the same way a real agent must.
	if t.GatewayAllowedIPs != "" && t.GatewayAllowedIPs != "10.77.0.1/32" {
		return fmt.Errorf("CONFORMANCE: tunnel gateway_allowed_ips %q — expected the gateway /32 10.77.0.1/32",
			t.GatewayAllowedIPs)
	}
	// An empty object is not a legal payload: omit the key instead.
	if t.WGIP == "" && t.GatewayPubkey == "" {
		return fmt.Errorf("CONFORMANCE: tunnel object present but empty — omit the key entirely")
	}
	return nil
}

func (a *Agent) pollLoop(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		cmds, status, err := a.fetchCommands(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			time.Sleep(time.Second)
			continue
		}
		if status == http.StatusUnauthorized {
			fmt.Fprintln(os.Stderr, "mockhived: AUTH REVOKED — halting execution")
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(5 * time.Minute):
			}
			continue
		}
		for _, c := range cmds { // strictly serial executor
			a.execute(ctx, c)
		}
	}
}

func (a *Agent) fetchCommands(ctx context.Context) ([]wireCommand, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.cfg.APIURL+"/agent/commands?wait=30", nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+a.id.AgentToken)
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent {
		return nil, resp.StatusCode, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, nil
	}
	var cmds []wireCommand
	if err := json.NewDecoder(resp.Body).Decode(&cmds); err != nil {
		return nil, resp.StatusCode, err
	}
	return cmds, resp.StatusCode, nil
}

// plan re-reads the control file (one verb per line, # comments).
func (a *Agent) plan() []string {
	if a.cfg.ControlFile == "" {
		return nil
	}
	b, err := os.ReadFile(a.cfg.ControlFile)
	if err != nil {
		return nil
	}
	var verbs []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			verbs = append(verbs, line)
		}
	}
	return verbs
}

func (a *Agent) execute(ctx context.Context, c wireCommand) {
	// Journal-equivalent dedupe: completed command -> re-report stored result.
	a.mu.Lock()
	if stored, ok := a.done[c.ID]; ok {
		a.mu.Unlock()
		a.postResultRaw(ctx, c.ID, stored)
		return
	}
	a.mu.Unlock()

	verbs := a.plan()
	has := func(v string) bool {
		for _, x := range verbs {
			if x == v || strings.HasPrefix(x, v+":") {
				return true
			}
		}
		return false
	}

	if has("ack-then-die") {
		// Command is ACKED server-side (ack-on-fetch); we vanish without a result.
		a.saveState()
		a.cfg.ExitFn(0)
		return
	}

	var result map[string]any
	switch c.Type {
	case "CREATE_VM":
		var p struct {
			VMName  string `json:"vm_name"`
			SSHPort int    `json:"ssh_port"`
			// RestoreCheckpoint mirrors wire-v1: present only on a resume
			// re-place; the real agent accepts + no-ops in v1 (renter-driven
			// restore), so the fixture just parses it for shape conformance.
			RestoreCheckpoint string `json:"restore_checkpoint"`
		}
		_ = json.Unmarshal(c.Payload, &p)
		for _, v := range verbs {
			if d, ok := strings.CutPrefix(v, "slow-create:"); ok {
				if secs, err := strconv.Atoi(d); err == nil {
					select {
					case <-ctx.Done():
						return
					case <-time.After(time.Duration(secs) * time.Second):
					}
				}
			}
		}
		fail := false
		if has("fail-create-always") {
			fail = true
		} else if has("fail-create-once") {
			a.mu.Lock()
			if !a.seenOnce[c.ID] {
				a.seenOnce[c.ID] = true
				fail = true
			}
			a.mu.Unlock()
		}
		if fail {
			result = map[string]any{"status": "error",
				"error_message": "step define+start: injected failure (mockhived)",
				"detail":        map[string]any{"step": "define+start", "stderr_tail": "qemu: injected by control file"}}
		} else {
			a.mu.Lock()
			slot := len(a.vms)
			a.vms[p.VMName] = p.SSHPort
			a.mu.Unlock()
			result = map[string]any{"status": "ok", "detail": map[string]any{
				"vm_ip":                 fmt.Sprintf("192.168.122.%d", 100+slot),
				"mac":                   "52:54:00:" + shortID(p.VMName)[:2] + ":" + shortID(p.VMName)[2:4] + ":" + shortID(p.VMName)[4:6],
				"host_key_fingerprints": []string{fakeFingerprint(p.VMName)},
			}}
		}
	case "DELETE_VM":
		var p struct {
			VMName string `json:"vm_name"`
		}
		_ = json.Unmarshal(c.Payload, &p)
		a.mu.Lock()
		delete(a.vms, p.VMName) // tolerant of absence: idempotent by construction
		a.mu.Unlock()
		result = map[string]any{"status": "ok"}
	case "REBOOT_VM":
		var p struct {
			VMName string `json:"vm_name"`
		}
		_ = json.Unmarshal(c.Payload, &p)
		a.mu.Lock()
		_, exists := a.vms[p.VMName]
		a.mu.Unlock()
		if exists {
			result = map[string]any{"status": "ok"}
		} else {
			result = map[string]any{"status": "error", "error_message": "vm-missing"}
		}
	default:
		result = map[string]any{"status": "error", "error_message": "unknown command type " + c.Type}
	}

	raw, _ := json.Marshal(result)
	// Journal-equivalent: only ok results are terminal. An errored command is
	// redelivered by the control plane and must RE-EXECUTE (retry semantics),
	// so error results are never replayed from the dedupe store.
	if result["status"] == "ok" {
		a.mu.Lock()
		a.done[c.ID] = raw
		a.mu.Unlock()
		a.saveState()
	}

	a.postResultRaw(ctx, c.ID, raw)
	if has("duplicate-result") {
		a.postResultRaw(ctx, c.ID, raw) // server must treat as no-op (first-result-wins)
	}
}

// postResultRaw retries until 2xx (resultq semantics).
func (a *Agent) postResultRaw(ctx context.Context, cmdID string, body json.RawMessage) {
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			a.cfg.APIURL+"/agent/commands/"+cmdID+"/result", bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("Authorization", "Bearer "+a.id.AgentToken)
		req.Header.Set("Content-Type", "application/json")
		resp, err := a.client.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (a *Agent) postJSON(ctx context.Context, path, bearer string, body, out any) (int, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.APIURL+path, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if out != nil && resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, err
		}
	}
	return resp.StatusCode, nil
}

// shortID derives the nh-<first-8-hex> hostname form (R-09 contract).
func shortID(uuid string) string {
	s := strings.ReplaceAll(uuid, "-", "")
	if len(s) >= 8 {
		return s[:8]
	}
	return s
}

// fakeFingerprint is stable per vm_name so dashboard/docs assertions can pin it.
func fakeFingerprint(vmName string) string {
	sum := sha256.Sum256([]byte("mockhived-hostkey-" + vmName))
	return "SHA256:" + strings.TrimRight(base64.StdEncoding.EncodeToString(sum[:]), "=")
}
