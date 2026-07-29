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
// Remaining handoffs recorded here: real wg_pubkey at (re-)register once
// wgwin exists; a Windows attestation vocabulary (the nft-specific report is
// honestly omitted — legal pre-#5 wire shape); handshake age from winipcfg;
// live Hyper-V validation of hvshim/winnet once M4A-0 hardware exists.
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
	"nodehive/agent/internal/reconciler"
	"nodehive/agent/internal/run"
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

	id, token, ok, err := st.Load()
	if err != nil {
		log.Fatalf("nodehived: identity: %v", err)
	}
	if !ok {
		if errs := winpreflight.Check(ctx, cfg.StateDir); len(errs) > 0 {
			log.Printf("nodehived: preflight (riding heartbeats): %v", errs)
		}
		// wg_pubkey is empty until wgwin ships (M4A-2): honest — there is no
		// tunnel yet, and the host stays unreachable (R-17) either way.
		id, token, err = enroll.RegisterWith(ctx, cfg, st, "", agentVersion)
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
	net := winnet.NewExec(run.Exec, cfg.WGInterface)

	var authRevoked atomic.Bool
	deps := pipeline.Deps{
		Virt: virt, Net: net, Probe: winProbeStub{}, J: j, Cfg: cfg,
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
			// No WireGuard tunnel until wgwin (M4A-2): report the same
			// never-handshaked sentinel wgwatch uses, so the host is honestly
			// unreachable (R-17) rather than accidentally "fresh".
			HandshakeAge: func() int { return 1 << 20 },
			DiskUsage:    func() (float64, float64, error) { return disk.Usage(cfg.StateDir) },
			Preflight:    func(ctx context.Context) []string { return winpreflight.Check(ctx, cfg.StateDir) },
			ImagesOK:     sync.OK,
			// Attestation omitted: the Track S #5 report measures Linux nft
			// isolation; sending false would (correctly) quarantine the host.
			// M4A-2 defines the Windows measurement vocabulary with winnet.
		},
		Drift:         drift,
		Exp:           exp,
		OnAuthRevoked: func() { authRevoked.Store(true); log.Printf("nodehived: AUTH REVOKED (heartbeat 401)") },
	}

	rec := &reconciler.Reconciler{
		Virt: virt, Net: net, Probe: winProbeStub{}, J: j, Cfg: cfg,
		// F-HA-2's audit asserts the nft isolation table exists; Windows Firewall
		// rules are the eventual analogue (Open Risk #3, winnet.go's doc comment)
		// but aren't wired yet — honest no-op, not a false "healthy" claim about a
		// nft table that was never Windows's isolation mechanism to begin with.
		AuditBase: func(context.Context) error { return nil },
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
