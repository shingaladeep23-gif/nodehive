// agent_e2e_test drives the REAL nodehived modules — wire client, enroller,
// heartbeater, journal, executor, pipelines — against the real in-process
// monolith (Sprint-2 exit criterion 2). Only the host-OS seams (virsh/nft/
// ssh) are faked; everything that crosses the wire is the production code on
// both ends. mockhived remains the protocol fixture of record (R-31); this
// suite proves the agent BINARY path: enroll→DRAINING, heartbeat upserts,
// CREATE→RUNNING with fingerprints, reboot, DELETE→DESTROYED.
package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	agentharness "nodehive/agent/harness"
)

// ---- host-OS fakes (the ONLY faked layer) -----------------------------------

type aeVirt struct {
	mu      sync.Mutex
	domains map[string]string
	resv    map[string]string
}

func (v *aeVirt) DomState(ctx context.Context, n string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	st, ok := v.domains[n]
	if !ok {
		return "", agentharness.ErrDomainMissing
	}
	return st, nil
}
func (v *aeVirt) ListDomains(ctx context.Context, runningOnly bool) ([]string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []string
	for d, st := range v.domains {
		if !runningOnly || st == "running" {
			out = append(out, d)
		}
	}
	return out, nil
}
func (v *aeVirt) DefineValidate(ctx context.Context, p string) error {
	// Like real virsh: the domain name comes from the XML <name> element.
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	s := string(raw)
	i := strings.Index(s, "<name>")
	k := strings.Index(s, "</name>")
	if i < 0 || k < i {
		return errors.New("no <name> in domain xml")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.domains[s[i+len("<name>"):k]] = "shut off"
	return nil
}
func (v *aeVirt) Autostart(ctx context.Context, n string) error { return nil }
func (v *aeVirt) Start(ctx context.Context, n string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.domains[n] = "running"
	return nil
}
func (v *aeVirt) Destroy(ctx context.Context, n string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.domains[n]; !ok {
		return fmt.Errorf("Domain not found")
	}
	v.domains[n] = "shut off"
	return nil
}
func (v *aeVirt) UndefineNVRAM(ctx context.Context, n string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, ok := v.domains[n]; !ok {
		return fmt.Errorf("Domain not found")
	}
	delete(v.domains, n)
	return nil
}
func (v *aeVirt) Reset(ctx context.Context, n string) error { return nil }
func (v *aeVirt) NetUpdateDHCPHost(ctx context.Context, op, mac, ip string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if op == "add" {
		v.resv[mac] = ip
		return nil
	}
	if _, ok := v.resv[mac]; !ok {
		return errors.New("no matching reservation")
	}
	delete(v.resv, mac)
	return nil
}
func (v *aeVirt) ReleaseStaleLease(ctx context.Context, ip, keepMAC string) error { return nil }
func (v *aeVirt) QemuImgOverlay(ctx context.Context, b, d string, s int) error {
	return os.WriteFile(d, []byte("qcow2"), 0o600)
}
func (v *aeVirt) QemuImgCreate(ctx context.Context, d string, s int) error {
	return os.WriteFile(d, []byte("qcow2-data"), 0o600)
}
func (v *aeVirt) CloudLocalds(ctx context.Context, iso, u, m string) error {
	return os.WriteFile(iso, []byte("iso"), 0o600)
}

type aeNet struct {
	mu    sync.Mutex
	rules map[int]string
}

func (n *aeNet) AddInstance(ctx context.Context, p int, ip string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.rules[p] = ip
	return nil
}
func (n *aeNet) RemoveInstance(ctx context.Context, p int) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.rules, p)
	return nil
}

type aeProbe struct{ fps []string }

func (p *aeProbe) WaitSSHReady(ctx context.Context, d, ip string, t time.Duration) error { return nil }
func (p *aeProbe) Keyscan(ctx context.Context, ip string) []string                       { return p.fps }

type stepShim struct{ j *agentharness.Journal }

func (s stepShim) Step(id, name string) error { return s.j.Step(id, name) }

// ---- the journey --------------------------------------------------------------

func TestRealAgentJourney(t *testing.T) {
	e := startEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Customer + admin + fleet seeding (same shape as the mockhived journey).
	var acc struct {
		ID string `json:"id"`
	}
	if s := e.do("POST", "/v1/auth/signup", map[string]string{"email": "agent@e2e.test", "password": "a-very-long-password"}, &acc, ""); s != 201 {
		t.Fatalf("signup: %d", s)
	}
	e.sql(`UPDATE accounts SET email_verified_at=now(), is_admin=true WHERE id=$1`, acc.ID)
	var key struct {
		ID string `json:"id"`
	}
	if s := e.do("POST", "/v1/ssh-keys", map[string]string{"name": "k", "public_key": validKey}, &key, ""); s != 201 {
		t.Fatalf("ssh key: %d", s)
	}
	var host struct {
		HostID          string `json:"host_id"`
		EnrollmentToken string `json:"enrollment_token"`
	}
	if s := e.do("POST", "/v1/admin/hosts", map[string]any{
		"name": "agent-host", "instance_type": "rtx4090.1x", "port_block_start": 21000, "disk_budget_gb": 2000,
	}, &host, ""); s != 201 {
		t.Fatalf("admin host: %d", s)
	}
	e.sql(`INSERT INTO images (filename, sha256, status) VALUES ('nodehive-ubuntu2404-nv550-v9.qcow2','cafe','CURRENT')`)

	// --- REAL agent from here down. ---
	stateDir := t.TempDir()
	cfg := agentharness.Config{
		ControlPlaneURL: e.ts.URL,
		EnrollmentToken: host.EnrollmentToken,
		WGInterface:     "wg0",
		StateDir:        stateDir,
		GPUs: []agentharness.GPUSpec{{
			PCIAddress: "0000:01:00.0", AudioPCIAddress: "0000:01:00.1",
			Model: "RTX 4090", VRAMMB: 24576,
		}},
	}

	id, token, err := agentharness.Register(ctx, cfg, "wg-pubkey-e2e", "e2e-agent")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if id.PortBlockStart != 21000 || id.PortBlockSize != 1000 {
		t.Fatalf("identity: %+v", id)
	}
	// Identity persisted (restart path).
	if _, _, ok, err := agentharness.LoadIdentity(stateDir); err != nil || !ok {
		t.Fatalf("identity not persisted: %v", err)
	}
	// Host lands DRAINING (R-12).
	var hosts []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	e.do("GET", "/v1/admin/hosts", nil, &hosts, "")
	for _, h := range hosts {
		if h.ID == host.HostID && h.Status != "DRAINING" {
			t.Fatalf("register must land DRAINING (R-12), got %s", h.Status)
		}
	}

	client := &agentharness.Client{BaseURL: e.ts.URL, Token: token}

	j, err := agentharness.OpenJournal(filepath.Join(stateDir, "journal"))
	if err != nil {
		t.Fatal(err)
	}
	virt := &aeVirt{domains: map[string]string{}, resv: map[string]string{}}
	netm := &aeNet{rules: map[int]string{}}
	prb := &aeProbe{fps: []string{"SHA256:agent-e2e-fp"}}
	nvram := filepath.Join(stateDir, "OVMF_VARS_4M.fd")
	if err := os.WriteFile(nvram, []byte("vars"), 0o600); err != nil {
		t.Fatal(err)
	}
	deps := agentharness.Deps{
		Virt: virt, Net: netm, Probe: prb, J: stepShim{j}, Cfg: cfg,
		ImageOK:        func(f string) bool { return f == "nodehive-ubuntu2404-nv550-v9.qcow2" },
		ImagePath:      func(f string) string { return nvram /* any existing file */ },
		DiskFree:       func() (float64, error) { return 1900, nil },
		NVRAMSource:    nvram,
		PortBlockStart: id.PortBlockStart,
		PortBlockSize:  id.PortBlockSize,
		SSHDeadline:    time.Second,
	}

	drift := &agentharness.Drift{}
	exp := &agentharness.Expectation{}
	beater := &agentharness.Beater{
		Client: client,
		Sources: agentharness.Sources{
			AgentVersion: "e2e-agent",
			RunningVMs:   func(ctx context.Context) ([]string, error) { return virt.ListDomains(ctx, true) },
			HandshakeAge: func() int { return 5 },
			DiskUsage:    func() (float64, float64, error) { return 1900, 2000, nil },
			ImagesOK:     func() []string { return []string{"nodehive-ubuntu2404-nv550-v9.qcow2"} },
		},
		Drift: drift, Exp: exp,
	}
	go beater.Run(ctx, 500*time.Millisecond)

	exec := &agentharness.Executor{
		Client: client, J: j, Deps: deps,
		VMIPFor:   func(string) string { return "192.168.122.100" },
		PollWaitS: 1,
	}
	go exec.Run(ctx)

	// Heartbeat must flow before the host is placement-eligible.
	time.Sleep(time.Second)
	if s := e.do("PATCH", "/v1/admin/hosts/"+host.HostID, map[string]string{"status": "ONLINE"}, nil, ""); s != 200 {
		t.Fatalf("PATCH ONLINE: %d", s)
	}

	// CREATE -> RUNNING through the real agent path.
	var inst struct {
		ID string `json:"id"`
	}
	if s := e.do("POST", "/v1/instances", map[string]string{"ssh_key_id": key.ID, "instance_type": "rtx4090.1x", "name": "real-agent-1"}, &inst, ""); s != 201 {
		t.Fatalf("create: %d", s)
	}
	e.waitInstanceState(inst.ID, "RUNNING", 30*time.Second)

	var detail struct {
		State               string   `json:"state"`
		SSHPort             *int     `json:"ssh_port"`
		HostKeyFingerprints []string `json:"host_key_fingerprints"`
		ImageVersion        string   `json:"image_version"`
	}
	e.do("GET", "/v1/instances/"+inst.ID, nil, &detail, "")
	if len(detail.HostKeyFingerprints) != 1 || detail.HostKeyFingerprints[0] != "SHA256:agent-e2e-fp" {
		t.Fatalf("fingerprints not surfaced (R-28): %+v", detail)
	}
	if detail.ImageVersion != "nodehive-ubuntu2404-nv550-v9.qcow2" {
		t.Fatalf("image_version not stamped from CURRENT (R-10): %s", detail.ImageVersion)
	}
	if detail.SSHPort == nil || *detail.SSHPort < 21000 || *detail.SSHPort >= 22000 {
		t.Fatalf("ssh_port outside the host block: %v", detail.SSHPort)
	}
	if netm.rules[*detail.SSHPort] != "192.168.122.100" {
		t.Fatalf("agent DNAT rule missing: %v", netm.rules)
	}
	// Journal carries the full CREATE payload (R-35).
	var cmdID string
	e.st.Pool.QueryRow(ctx, `SELECT id::text FROM commands WHERE instance_id=$1 AND type='CREATE_VM'`, inst.ID).Scan(&cmdID) //nolint:errcheck
	entries, ok, err := j.Lookup(cmdID)
	if err != nil || !ok {
		t.Fatalf("journal lookup %s: %v", cmdID, err)
	}
	var rec agentharness.CreatePayload
	if err := json.Unmarshal(entries[0].Payload, &rec); err != nil || rec.VMName != inst.ID {
		t.Fatalf("journal received payload incomplete (R-35): %s", entries[0].Payload)
	}

	// Hard reboot: 202, stays RUNNING.
	if s := e.do("POST", "/v1/instances/"+inst.ID+"/reboot", nil, nil, ""); s != 202 {
		t.Fatalf("reboot: %d", s)
	}
	e.waitInstanceState(inst.ID, "RUNNING", 20*time.Second)

	// DELETE -> DESTROYED; zero residue on the fake host.
	if s := e.do("DELETE", "/v1/instances/"+inst.ID, nil, nil, ""); s != 202 {
		t.Fatalf("delete: %d", s)
	}
	e.waitInstanceState(inst.ID, "DESTROYED", 30*time.Second)
	virt.mu.Lock()
	nd := len(virt.domains)
	virt.mu.Unlock()
	netm.mu.Lock()
	nr := len(netm.rules)
	netm.mu.Unlock()
	if nd != 0 || nr != 0 {
		t.Fatalf("residue after delete: domains=%d rules=%d", nd, nr)
	}
}
