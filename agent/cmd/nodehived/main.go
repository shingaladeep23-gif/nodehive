// nodehived — the NodeHive host agent (§2.3). One Go binary, root, systemd
// Restart=always. Outbound-only HTTPS long-poll; hosts accept NO inbound,
// ever.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"nodehive/agent/internal/config"
	"nodehive/agent/internal/disk"
	"nodehive/agent/internal/enroll"
	"nodehive/agent/internal/executor"
	"nodehive/agent/internal/heartbeat"
	"nodehive/agent/internal/imagesync"
	"nodehive/agent/internal/journal"
	"nodehive/agent/internal/netshim"
	"nodehive/agent/internal/pipeline"
	"nodehive/agent/internal/preflight"
	"nodehive/agent/internal/probe"
	"nodehive/agent/internal/reconciler"
	"nodehive/agent/internal/run"
	"nodehive/agent/internal/virtshim"
	"nodehive/agent/internal/wgwatch"
	"nodehive/agent/internal/wire"
)

var agentVersion = "dev" // -ldflags "-X main.agentVersion=$(git describe)"

func main() {
	cfgPath := flag.String("config", "/etc/nodehive/agent.yaml", "agent config path")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("nodehived: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	j, err := journal.Open(filepath.Join(cfg.StateDir, "journal"))
	if err != nil {
		log.Fatalf("nodehived: %v", err)
	}

	vs := &virtshim.Shim{Run: run.Exec}
	ns := &netshim.Shim{Run: run.ExecStdin, WGInterface: cfg.WGInterface}
	nm := netshim.NewManager(ns)
	wg := wgwatch.New(run.Exec, cfg.WGInterface)
	pr := &probe.Prober{Run: run.Exec, DomIfAddr: vs.DomIfAddr}
	pf := &preflight.Checker{Run: run.Exec, AuditBase: ns.AuditBase}
	sync := &imagesync.Syncer{
		Dir:          filepath.Join(cfg.StateDir, "images"),
		Chattr:       func(p string) error { _, _, err := run.Exec(context.Background(), "chattr", "+i", p); return err },
		BackingChain: vs.BackingChain,
		ListOverlays: func() ([]string, error) {
			return filepath.Glob(filepath.Join(cfg.StateDir, "instances", "*", "disk.qcow2"))
		},
	}

	// Enroll or load identity. Register 401 -> token rejected, exit (founder
	// reissues); 409 -> manual re-enroll message.
	id, token, ok, err := enroll.Load(cfg.StateDir)
	if err != nil {
		log.Fatalf("nodehived: identity: %v", err)
	}
	if !ok {
		// Preflight + imagesync run BEFORE register (§3.4 step 5); preflight
		// failures do NOT block registration — they ride heartbeats.
		if errs := pf.Check(ctx, cfg); len(errs) > 0 {
			log.Printf("nodehived: preflight (riding heartbeats): %v", errs)
		}
		if err := sync.Sync(ctx, cfg.Images); err != nil {
			log.Printf("nodehived: imagesync (will retry): %v", err)
		}
		wgPub := wgPubkey(ctx, cfg.WGInterface)
		id, token, err = enroll.Register(ctx, cfg, wgPub, agentVersion)
		if errors.Is(err, wire.ErrUnauthorized) {
			log.Fatalf("nodehived: ENROLLMENT TOKEN REJECTED — founder must reissue (R-18 pairing)")
		}
		if errors.Is(err, wire.ErrAlreadyRegistered) {
			log.Fatalf("nodehived: already registered but local identity lost — manual re-enroll required (§3.4)")
		}
		if err != nil {
			log.Fatalf("nodehived: register: %v", err)
		}
		log.Printf("nodehived: enrolled as host %s (DRAINING until the Go-Live Gate, R-12)", id.HostID)
	}

	client := &wire.Client{BaseURL: cfg.ControlPlaneURL, Token: token}
	selfSHA := selfSHA256()

	// DEV-ONLY (Windows Development Host Mode): render non-GPU domains so the
	// real agent runs on a box with no passthrough-capable GPU. Default OFF;
	// production builds never set this. See design/execution/windows-dev-host-mode.md.
	devNoPassthrough := os.Getenv("NODEHIVE_DEV_NO_PASSTHROUGH") == "1"
	if devNoPassthrough {
		log.Printf("nodehived: *** DEV NO-PASSTHROUGH MODE — NOT FOR PRODUCTION *** (NODEHIVE_DEV_NO_PASSTHROUGH=1)")
	}

	var authRevoked atomic.Bool
	deps := pipeline.Deps{
		Virt: vs, Net: nm, Probe: pr, J: j, Cfg: cfg,
		ImageOK:          sync.IsOK,
		ImagePath:        sync.Path,
		DiskFree:         func() (float64, error) { f, _, err := disk.Usage(cfg.StateDir); return f, err },
		NVRAMSource:      "/usr/share/OVMF/OVMF_VARS_4M.fd",
		PortBlockStart:   id.PortBlockStart,
		PortBlockSize:    id.PortBlockSize,
		DevNoPassthrough: devNoPassthrough,
	}

	// Verify configured images at EVERY startup. The in-memory OK set is lost on
	// restart, so without this images_ok stays empty until the hourly tick and
	// CREATE preconditions (ImageOK) fail after an agent restart.
	if err := sync.Sync(ctx, cfg.Images); err != nil {
		log.Printf("nodehived: imagesync at startup: %v", err)
	}

	drift := &heartbeat.Drift{}
	exp := &heartbeat.Expectation{}
	beater := &heartbeat.Beater{
		Client: client,
		Sources: heartbeat.Sources{
			AgentVersion: agentVersion,
			RunningVMs:   func(ctx context.Context) ([]string, error) { return vs.ListDomains(ctx, true) },
			HandshakeAge: wg.AgeSeconds,
			DiskUsage:    func() (float64, float64, error) { return disk.Usage(cfg.StateDir) },
			Preflight:    func(ctx context.Context) []string { return pf.Check(ctx, cfg) },
			ImagesOK:     sync.OK,
			// Measured-config attestation (Track S #5): binary hash once at boot
			// (the binary cannot change under a running process), isolation
			// tables probed live per heartbeat.
			Attestation: func(ctx context.Context) *wire.Attestation {
				return &wire.Attestation{
					AgentSHA256: selfSHA,
					NFTBase:     ns.AuditBase(ctx) == nil,
					NFTTenants:  ns.AuditTenants(ctx) == nil,
				}
			},
		},
		Drift:         drift,
		Exp:           exp,
		OnAuthRevoked: func() { authRevoked.Store(true); log.Printf("nodehived: AUTH REVOKED (heartbeat 401)") },
	}

	rec := &reconciler.Reconciler{
		Virt: vs, Net: nm, Probe: pr, J: j, Cfg: cfg,
		AuditBase: ns.AuditBase, Deps: deps, Now: time.Now,
	}

	exec := &executor.Executor{
		Client: client, J: j, Deps: deps,
		VMIPFor: func(instanceID string) string {
			// Reserved IP from the expectation snapshot (REBOOT re-probe).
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
	go wg.Run60s(ctx)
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

func wgPubkey(ctx context.Context, iface string) string {
	out, _, err := run.Exec(ctx, "wg", "show", iface, "public-key")
	if err != nil {
		log.Printf("nodehived: wg public-key: %v", err)
		return ""
	}
	return strings.TrimSpace(out)
}

// selfSHA256 hashes the agent's own binary (attestation input). Empty string on
// error: the report then honestly carries no hash rather than a fake one.
func selfSHA256() string {
	exe, err := os.Executable()
	if err != nil {
		log.Printf("nodehived: self-hash: %v", err)
		return ""
	}
	f, err := os.Open(exe)
	if err != nil {
		log.Printf("nodehived: self-hash: %v", err)
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		log.Printf("nodehived: self-hash: %v", err)
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
