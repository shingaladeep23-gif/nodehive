//go:build windows

// Windows entry (M4A-1/M4A-2): nodehived.exe as a LocalSystem Windows Service
// (or a console process for dev). Reuses the Go core verbatim — wire, enroll
// (DPAPI store), heartbeat, journal, executor, reconciler. The VM/network
// backends are real (hvshim.Exec/winnet.Exec, fixture-tested but unproven on
// real Hyper-V — no M4A-0 hardware yet); the SSH probe and the WireGuard
// tunnel remain stubbed until wgwin ships, so the winpreflight
// virt_backend_missing entry still keeps a Windows node un-gateable: it
// enrolls, heartbeats, and reports GPU + readiness wire-identically to a
// Linux host, but CREATE can't reach ssh-ready without a tunnel.
//
// SEC-WIN-1 (guest isolation, landed ahead of wgwin on purpose — the founder
// greenlit the tunnel work, and the isolation this file wires below has to
// exist before that work makes a Windows host reachable by a renter):
// winnet.Exec.AuditBase now verifies winnet.IsolationRules' firewall rules
// are present, every reconcile and every heartbeat — see winnet.go's "guest
// isolation" doc block for the mechanism and what it does not yet cover
// (no VM-to-VM / H6 equivalent).
//
// Remaining handoffs recorded here: real wg_pubkey at (re-)register once
// wgwin exists; a Windows attestation vocabulary (the nft-specific report is
// honestly omitted — legal pre-#5 wire shape); handshake age from winipcfg;
// live Hyper-V validation of hvshim/winnet once M4A-0 hardware exists; live
// validation of the SEC-WIN-1 firewall rules against real routed/NAT'd guest
// traffic (fixture-tested only — see findings-gateway-agent.md).
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"

	"nodehive/agent/internal/config"
	"nodehive/agent/internal/disk"
	"nodehive/agent/internal/enroll"
	"nodehive/agent/internal/executor"
	"nodehive/agent/internal/gpudetect"
	"nodehive/agent/internal/heartbeat"
	"nodehive/agent/internal/hvshim"
	"nodehive/agent/internal/imagesync"
	"nodehive/agent/internal/journal"
	"nodehive/agent/internal/pipeline"
	"nodehive/agent/internal/probe"
	"nodehive/agent/internal/reconciler"
	"nodehive/agent/internal/run"
	"nodehive/agent/internal/wgwin"
	"nodehive/agent/internal/winnet"
	"nodehive/agent/internal/winpreflight"
	"nodehive/agent/internal/winstore"
	"nodehive/agent/internal/wire"
)

const svcName = "nodehived"

func platformMain() {
	// Installer verbs (the M4A-4 desktop app will drive these; a CLI suffices
	// now, the analogue of agent/installer on Linux).
	if len(os.Args) >= 3 && os.Args[1] == "service" {
		if err := serviceVerb(os.Args[2]); err != nil {
			log.Fatalf("nodehived: service %s: %v", os.Args[2], err)
		}
		return
	}

	isSvc, err := svc.IsWindowsService()
	if err != nil {
		log.Fatalf("nodehived: %v", err)
	}
	if isSvc {
		setupFileLogging()
		if err := svc.Run(svcName, &agentService{}); err != nil {
			if el, e := eventlog.Open(svcName); e == nil {
				_ = el.Error(1, fmt.Sprintf("service run: %v", err))
				el.Close()
			}
			os.Exit(1)
		}
		return
	}

	// Console mode (dev / smoke runs).
	cfgPath := flag.String("config", config.DefaultConfigPath(), "agent config path")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runWindows(ctx, *cfgPath)
}

// agentService adapts runWindows to the SCM lifecycle: Stop/Shutdown cancel
// the root context (the systemd-stop analogue).
type agentService struct{}

func (a *agentService) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runWindows(ctx, config.DefaultConfigPath())
	}()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				<-done
				return false, 0
			}
		case <-done: // runWindows exited on its own (fatal): let SCM restart us
			cancel()
			return false, 1
		}
	}
}

// runWindows mirrors the Linux orchestration with Windows backends/stubs.
func runWindows(ctx context.Context, cfgPath string) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("nodehived: %v", err)
	}
	j, err := journal.Open(filepath.Join(cfg.StateDir, "journal"))
	if err != nil {
		log.Fatalf("nodehived: %v", err)
	}
	st := winstore.Store{Dir: cfg.StateDir}

	// GPU inventory from live detection when the config carries none (the
	// self-serve posture; a founder-written gpus: block still wins).
	if len(cfg.GPUs) == 0 {
		if h, err := gpudetect.Collect(ctx); err == nil {
			for _, a := range h.Adapters {
				if a.Integrated {
					continue // iGPU is the host-display fallback, never inventory
				}
				cfg.GPUs = append(cfg.GPUs, config.GPUSpec{
					PCIAddress: a.PCILocationPath, Model: a.Model, VRAMMB: a.DedicatedVRAMMB,
				})
			}
		}
	}

	// WGWIN-1: the keypair must exist and be STABLE before register (a
	// second call regenerating it would orphan the gateway's peer entry —
	// wgwin-brief.md §0c), so this happens unconditionally, before the
	// enrolled/not-enrolled branch below, on both a fresh enroll and a
	// restart of an already-enrolled host.
	tun := wgwin.NewTunnel(cfg.WGInterface, cfg.StateDir)
	// WGWIN-2: shell to the host's own installed WireGuard for Windows
	// rather than embedding tunnel.dll — the founder's ruling (B). Service
	// is set unconditionally; ExeService itself reports ErrNotInstalled
	// (surfaced by winpreflight's own wgwin_not_installed check, not
	// duplicated here) if the host hasn't installed it yet, rather than
	// this file trying to gate on that itself.
	tun.Service = &wgwin.ExeService{Run: run.Exec}
	if err := tun.EnsureKeypair(); err != nil {
		log.Fatalf("nodehived: wgwin keypair: %v", err)
	}

	id, token, ok, err := st.Load()
	if err != nil {
		log.Fatalf("nodehived: identity: %v", err)
	}
	if !ok {
		// No netExec yet this early (base network isn't up until below) — the
		// isolation audit legitimately has nothing to check before enrollment,
		// same as Linux's own pre-enrollment preflight call.
		if errs := winpreflight.Check(ctx, cfg.StateDir, nil); len(errs) > 0 {
			log.Printf("nodehived: preflight (riding heartbeats): %v", errs)
		}
		// WGWIN-1: a real, stable pubkey — closes the gap that used to send
		// "" here, which is why the gateway could never program a peer for
		// a Windows host (wgwin-brief.md Seam 1). The tunnel itself is not
		// necessarily live yet (see OnTunnel below); the pubkey is real
		// regardless, generated locally and never regenerated.
		id, token, err = enroll.RegisterWith(ctx, cfg, st, tun.PublicKey(), agentVersion)
		if err == wire.ErrUnauthorized {
			log.Fatalf("nodehived: ENROLLMENT TOKEN REJECTED — founder must reissue (R-18 pairing)")
		}
		if err == wire.ErrAlreadyRegistered {
			log.Fatalf("nodehived: already registered but local identity lost — manual re-enroll required (§3.4)")
		}
		if err != nil {
			log.Fatalf("nodehived: register: %v", err)
		}
		log.Printf("nodehived: enrolled as host %s (DRAINING until the Go-Live Gate, R-12)", id.HostID)
	}

	client := &wire.Client{BaseURL: cfg.ControlPlaneURL, Token: token}
	sync := &imagesync.Syncer{
		Dir: filepath.Join(cfg.StateDir, "images"),
		// Injection funcs are Linux-shaped (chattr / qcow2 overlays); M4A-2's
		// VHDX path replaces them. No images ship to Windows hosts before that.
	}
	if err := sync.Sync(ctx, cfg.Images); err != nil {
		log.Printf("nodehived: imagesync at startup: %v", err)
	}

	// The internal vSwitch + NAT every guest attaches to (winnet.SetupSwitch).
	// One-time base network, tolerant of "already exists" on a restart — the
	// same idempotent-bootstrap posture as the Linux agent's libvirt `default`
	// network, which virsh net-start also treats as already-satisfied.
	for _, c := range winnet.SetupSwitch(winnet.SwitchName) {
		name, args := c.Argv()
		if _, _, err := run.Exec(ctx, name, args...); err != nil {
			log.Printf("nodehived: base network setup (tolerated if already present): %v", err)
		}
	}
	virt := &hvshim.Exec{Run: run.Exec, SwitchName: winnet.SwitchName}
	netExec := winnet.NewExec(run.Exec, cfg.WGInterface)
	// WGWIN-1 §3.1: probe.Prober is almost entirely portable already — only
	// DomIfAddr is platform-bound, and virt.DomIfAddr (hvshim, above) is its
	// Hyper-V analogue of `virsh domifaddr`. Do not drop this cross-check
	// (R-23): an unreserved address is a spoof signal here exactly as on
	// Linux, not a retry case.
	sshProbe := &probe.Prober{Run: run.Exec, DomIfAddr: virt.DomIfAddr}

	var authRevoked atomic.Bool
	deps := pipeline.Deps{
		Virt: virt, Net: netExec, Probe: sshProbe, J: j, Cfg: cfg,
		ImageOK:        sync.IsOK,
		ImagePath:      sync.Path,
		DiskFree:       func() (float64, error) { f, _, err := disk.Usage(cfg.StateDir); return f, err },
		PortBlockStart: id.PortBlockStart,
		PortBlockSize:  id.PortBlockSize,
	}

	drift := &heartbeat.Drift{}
	exp := &heartbeat.Expectation{}
	beater := &heartbeat.Beater{
		Client: client,
		Sources: heartbeat.Sources{
			AgentVersion: agentVersion,
			RunningVMs:   func(ctx context.Context) ([]string, error) { return virt.ListDomains(ctx, true) },
			// WGWIN-1 Seam 2: tun.AgeSeconds() replaces the hardcoded
			// 1<<20 sentinel — HandshakeMonitor reports that exact sentinel
			// on its own until a live tunnel is actually up (no
			// HandshakeSource is wired in this pass, see wgwin's package
			// doc), so an un-tunnelled host stays honestly unreachable
			// under R-17 either way; this is real plumbing, not a no-op.
			HandshakeAge: tun.AgeSeconds,
			DiskUsage:    func() (float64, float64, error) { return disk.Usage(cfg.StateDir) },
			Preflight:    func(ctx context.Context) []string { return winpreflight.Check(ctx, cfg.StateDir, netExec.AuditBase) },
			ImagesOK:     sync.OK,
			// Attestation omitted: the Track S #5 report measures Linux nft
			// isolation; sending false would (correctly) quarantine the host.
			// M4A-2 defines the Windows measurement vocabulary with winnet.
		},
		// WGWIN-1: the refresh channel (wgwin-brief.md §0b/heartbeat.go's
		// own OnTunnel contract). Fires only on a non-nil payload — absence
		// is silence, never revocation (heartbeat.go:100-106) — so a
		// control plane hiccup or a not-yet-provisioned gateway can never
		// tear down a tunnel that's already up. Validates the gateway's
		// AllowedIPs before ever rendering it (wire.ValidateAllowedIPs):
		// a compromised or misconfigured control plane must be refused
		// here, not obeyed, per the hub-and-spoke invariant.
		OnTunnel: func(tp *wire.TunnelParams) {
			if !tp.Complete() {
				return // one half only — nothing to configure yet
			}
			if err := wire.ValidateAllowedIPs(tp.GatewayAllowedIPs); err != nil {
				log.Printf("nodehived: REFUSING tunnel params: %v", err)
				return
			}
			if _, err := tun.Configure(ctx, wgwin.Params{
				Address: tp.WGIP, PrefixLen: tp.WGPrefixLen, MTU: tp.WGMTU,
				GatewayPubkey: tp.GatewayPubkey, GatewayEndpoint: tp.GatewayEndpoint,
				AllowedIPs: tp.GatewayAllowedIPs, PersistentKeepaliveS: tp.PersistentKeepaliveS,
			}); err != nil {
				log.Printf("nodehived: tunnel configure: %v", err)
			}
		},
		Drift:         drift,
		Exp:           exp,
		OnAuthRevoked: func() { authRevoked.Store(true); log.Printf("nodehived: AUTH REVOKED (heartbeat 401)") },
	}

	rec := &reconciler.Reconciler{
		Virt: virt, Net: netExec, Probe: sshProbe, J: j, Cfg: cfg,
		// SEC-WIN-1: verifies the guest-isolation firewall rules (winnet.go's
		// IsolationRules) are still present, every reconcile — the Windows
		// analogue of netshim.Shim.AuditBase asserting inet nodehive_base.
		// Was a hardcoded no-op; a host operator has Administrator on their
		// own machine and could remove a rule at any time, so detection has
		// to be live, not applied-once-and-trusted.
		AuditBase: netExec.AuditBase,
		Deps:      deps, Now: time.Now,
	}

	exec := &executor.Executor{
		Client: client, J: j, Deps: deps,
		VMIPFor: func(instanceID string) string {
			list, _ := exp.Get()
			for _, e := range list {
				if e.InstanceID == instanceID {
					if ip, ok := cfg.VMIPForGPU(e.GPUPCIAddress); ok {
						return ip
					}
				}
			}
			return "192.168.122.100"
		},
		AuthRevoked: authRevoked.Load,
	}

	interval := time.Duration(id.HeartbeatIntervalS) * time.Second
	if interval <= 0 {
		interval = 15 * time.Second
	}

	go beater.Run(ctx, interval)
	go rec.Run(ctx, 5*time.Minute, exp.Get, func(d []wire.DriftEntry) { drift.Add(d...) })
	// WGWIN-1: same 60s cadence as wgwatch. A no-op tick with nothing to
	// report until OnTunnel above calls Configure and (in a future pass) a
	// Service/HandshakeSource are injected — wired now so the loop exists
	// and heartbeat.AgeSeconds has a live value the moment they are.
	go tun.Run60s(ctx)
	go func() { // hourly: imagesync retries + journal GC (90-day, R-35)
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := sync.Sync(ctx, cfg.Images); err != nil {
					log.Printf("imagesync: %v", err)
				}
				if err := j.GC(90 * 24 * time.Hour); err != nil {
					log.Printf("journal gc: %v", err)
				}
			}
		}
	}()

	exec.Run(ctx) // serial executor owns the foreground
}

// serviceVerb implements `nodehived.exe service install|remove|start|stop`
// with SCM auto-restart recovery (the systemd Restart=always analogue).
func serviceVerb(verb string) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM (run elevated): %w", err)
	}
	defer m.Disconnect()

	switch verb {
	case "install":
		s, err := ensureInstalled(m)
		if err != nil {
			return err
		}
		s.Close()
		fmt.Println("service installed (auto-start; start with: nodehived.exe service start)")
		return nil
	case "provision":
		// Idempotent install + start in ONE elevated call — the desktop app's
		// single-UAC enrollment path (M4A-4). Safe to re-run.
		s, err := ensureInstalled(m)
		if err != nil {
			return err
		}
		defer s.Close()
		if err := s.Start(); err != nil && !strings.Contains(strings.ToLower(err.Error()), "already running") {
			return fmt.Errorf("start: %w", err)
		}
		fmt.Println("service provisioned and started")
		return nil
	case "remove":
		s, err := m.OpenService(svcName)
		if err != nil {
			return err
		}
		defer s.Close()
		if err := s.Delete(); err != nil {
			return err
		}
		_ = eventlog.Remove(svcName)
		fmt.Println("service removed")
		return nil
	case "start":
		s, err := m.OpenService(svcName)
		if err != nil {
			return err
		}
		defer s.Close()
		return s.Start()
	case "stop":
		s, err := m.OpenService(svcName)
		if err != nil {
			return err
		}
		defer s.Close()
		_, err = s.Control(svc.Stop)
		return err
	default:
		return fmt.Errorf("unknown verb %q (install|provision|remove|start|stop)", verb)
	}
}

// ensureInstalled opens the existing service or creates it with SCM auto-restart
// recovery + the eventlog source. Idempotent: safe whether or not the service
// already exists, so `provision` can be re-run without error.
func ensureInstalled(m *mgr.Mgr) (*mgr.Service, error) {
	if s, err := m.OpenService(svcName); err == nil {
		return s, nil // already installed — reuse it
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	s, err := m.CreateService(svcName, exe, mgr.Config{
		StartType:   mgr.StartAutomatic,
		DisplayName: "NodeHive Host Agent",
		Description: "NodeHive GPU host agent (outbound-only; no inbound listeners).",
	})
	if err != nil {
		return nil, err
	}
	if err := s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 60 * time.Second},
	}, 86400); err != nil {
		s.Close()
		return nil, fmt.Errorf("recovery actions: %w", err)
	}
	if err := eventlog.InstallAsEventCreate(svcName, eventlog.Error|eventlog.Warning|eventlog.Info); err != nil {
		log.Printf("nodehived: eventlog source: %v (continuing)", err)
	}
	return s, nil
}

// setupFileLogging routes the standard logger to a size-capped file under the
// state dir (the journald analogue; winlog). Best-effort: logging must never
// stop the agent.
func setupFileLogging() {
	dir := filepath.Join(config.DefaultStateDir(), "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	path := filepath.Join(dir, "nodehived.log")
	if fi, err := os.Stat(path); err == nil && fi.Size() > 10<<20 {
		_ = os.Remove(path + ".1")
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(f)
}
