// Package virtshim wraps the D3 shell-outs (virsh / qemu-img / cloud-localds).
// Thin by design: stderr tails surface in pipeline error reports. Never
// parses DHCP leases (R-22) — IPs are static reservations.
package virtshim

import (
	"context"
	"fmt"
	"strings"

	"nodehive/agent/internal/run"
)

type Shim struct {
	Run run.Runner
}

// DomState returns "running", "shut off", ... or ErrDomainMissing.
var ErrDomainMissing = fmt.Errorf("domain missing")

func (s *Shim) DomState(ctx context.Context, name string) (string, error) {
	out, _, err := s.Run(ctx, "virsh", "domstate", name)
	if err != nil {
		if strings.Contains(err.Error(), "failed to get domain") || strings.Contains(err.Error(), "Domain not found") {
			return "", ErrDomainMissing
		}
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (s *Shim) DefineValidate(ctx context.Context, xmlPath string) error {
	_, _, err := s.Run(ctx, "virsh", "define", "--validate", xmlPath)
	return err
}

func (s *Shim) Autostart(ctx context.Context, name string) error {
	_, _, err := s.Run(ctx, "virsh", "autostart", name) // R-34
	return err
}

func (s *Shim) Start(ctx context.Context, name string) error {
	_, _, err := s.Run(ctx, "virsh", "start", name)
	return err
}

func (s *Shim) Destroy(ctx context.Context, name string) error {
	_, _, err := s.Run(ctx, "virsh", "destroy", name)
	return err
}

func (s *Shim) UndefineNVRAM(ctx context.Context, name string) error {
	_, _, err := s.Run(ctx, "virsh", "undefine", name, "--nvram")
	return err
}

func (s *Shim) Reset(ctx context.Context, name string) error {
	_, _, err := s.Run(ctx, "virsh", "reset", name)
	return err
}

// DomIfAddr returns the domain's reported IP (agent source: DHCP lease table
// of the static reservation) for the R-23 cross-check.
func (s *Shim) DomIfAddr(ctx context.Context, name string) (string, error) {
	out, _, err := s.Run(ctx, "virsh", "domifaddr", name, "--source", "lease")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 4 && strings.Contains(fields[3], "/") {
			return strings.Split(fields[3], "/")[0], nil
		}
	}
	return "", nil // no address yet — caller treats as not-ready, not mismatch
}

// NetUpdateDHCPHost adds/deletes the static reservation (--live --config).
// virsh net-update command names are add-last (append) and delete — there is NO
// "delete-last". Delete matches by MAC when ip is empty (the DELETE pipeline may
// not know the IP).
func (s *Shim) NetUpdateDHCPHost(ctx context.Context, op, mac, ip string) error {
	var command, xml string
	switch op {
	case "add":
		command = "add-last"
		xml = fmt.Sprintf(`<host mac='%s' ip='%s'/>`, mac, ip)
	case "delete":
		command = "delete"
		if ip == "" {
			xml = fmt.Sprintf(`<host mac='%s'/>`, mac)
		} else {
			xml = fmt.Sprintf(`<host mac='%s' ip='%s'/>`, mac, ip)
		}
	default:
		return fmt.Errorf("bad net-update op %q", op)
	}
	_, _, err := s.Run(ctx, "virsh", "net-update", "default", command, "ip-dhcp-host", xml, "--live", "--config")
	return err
}

// ReleaseStaleLease frees any active DHCP lease on `ip` held by a MAC other
// than keepMAC. When a GPU slot is reused (delete + recreate within the libvirt
// DHCP lease window), the prior instance's lease lingers on the reserved IP and
// dnsmasq hands the new VM a dynamic IP instead — which then trips the R-23
// domifaddr check. Best-effort: errors are non-fatal (no stale lease = no-op).
func (s *Shim) ReleaseStaleLease(ctx context.Context, ip, keepMAC string) error {
	out, _, err := s.Run(ctx, "virsh", "net-dhcp-leases", "default")
	if err != nil {
		return nil
	}
	for _, mac := range staleLeaseMACs(out, ip, keepMAC) {
		_, _, _ = s.Run(ctx, "dhcp_release", "virbr0", ip, mac) // dnsmasq-utils
	}
	return nil
}

// staleLeaseMACs parses `virsh net-dhcp-leases` output and returns the MACs
// currently leasing `ip` that are NOT keepMAC. Pure (testable).
func staleLeaseMACs(leases, ip, keepMAC string) []string {
	var out []string
	for _, line := range strings.Split(leases, "\n") {
		var mac, leaseIP string
		for _, tok := range strings.Fields(line) {
			if len(tok) == 17 && strings.Count(tok, ":") == 5 {
				mac = tok
			}
			if tok == ip || strings.HasPrefix(tok, ip+"/") {
				leaseIP = ip
			}
		}
		if leaseIP == ip && mac != "" && !strings.EqualFold(mac, keepMAC) {
			out = append(out, mac)
		}
	}
	return out
}

func (s *Shim) QemuImgOverlay(ctx context.Context, backing, dst string, sizeGB int) error {
	_, _, err := s.Run(ctx, "qemu-img", "create", "-f", "qcow2", "-b", backing, "-F", "qcow2",
		dst, fmt.Sprintf("%dG", sizeGB))
	return err
}

// QemuImgCreate makes a blank standalone qcow2 (no backing file) — the renter's
// data volume. Its contents are opaque to the host: the guest LUKS-encrypts it
// with a renter-supplied passphrase, so the host only ever stores ciphertext.
func (s *Shim) QemuImgCreate(ctx context.Context, dst string, sizeGB int) error {
	_, _, err := s.Run(ctx, "qemu-img", "create", "-f", "qcow2", dst, fmt.Sprintf("%dG", sizeGB))
	return err
}

func (s *Shim) BackingChain(ctx context.Context, path string) ([]string, error) {
	out, _, err := s.Run(ctx, "qemu-img", "info", "--backing-chain", path)
	if err != nil {
		return nil, err
	}
	var chain []string
	for _, line := range strings.Split(out, "\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "image: "); ok {
			chain = append(chain, name)
		}
	}
	return chain, nil
}

func (s *Shim) CloudLocalds(ctx context.Context, seedISO, userData, metaData string) error {
	_, _, err := s.Run(ctx, "cloud-localds", seedISO, userData, metaData)
	return err
}

// ListDomains returns nh-* domains; runningOnly filters to libvirt state
// `running` (the heartbeat running_vms[] source).
func (s *Shim) ListDomains(ctx context.Context, runningOnly bool) ([]string, error) {
	args := []string{"list", "--name"}
	if runningOnly {
		args = append(args, "--state-running")
	} else {
		args = append(args, "--all")
	}
	out, _, err := s.Run(ctx, "virsh", args...)
	if err != nil {
		return nil, err
	}
	var doms []string
	for _, line := range strings.Split(out, "\n") {
		name := strings.TrimSpace(line)
		if strings.HasPrefix(name, "nh-") {
			doms = append(doms, name)
		}
	}
	return doms, nil
}
