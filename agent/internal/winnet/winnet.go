// Package winnet builds the Windows host networking commands (M4A-2) — the
// analogue of the Linux netshim. Two halves, mapped 1:1 onto the proven Linux
// datapath so a Windows host is wire-indistinguishable to the gateway:
//
//   - outbound: an internal vSwitch + New-NetNat over 192.168.122.0/24 (the
//     libvirt `default` network / nft `postrouting masquerade` analogue) so
//     guests reach the internet for cloud-init.
//   - inbound: per-instance `netsh portproxy v4tov4`, WG-IP:ssh_port → guest:22
//     (the nft `prerouting dnat` analogue). Because portproxy is a split-
//     connection proxy, each TCP leg negotiates its own MSS against its own path
//     MTU — so the Windows path structurally sidesteps the tunnel-MSS
//     fragmentation trap that the Linux DNAT path has to close with an explicit
//     clamp in netshim.BuildRuleset.
//
// Pure + OS-agnostic (no build tag): the command content is unit-tested on any
// OS. The //go:build windows exec layer + a Manager (portproxy has no atomic
// full-table rebuild, so it diffs desired-vs-live like netshim's Manager, and
// enforces the ErrPortConflict guard via ParsePortproxy) is the remaining M4A-2
// live work.
//
// A third piece lives here too (SEC-WIN-1): IsolationRules, the Windows
// analogue of agent/installer/base.nft's H4/H5 guest-isolation rules, plus
// AuditQuery/VerifyIsolation, the continuous-verification pair AuditBase
// (exec_windows.go) runs every reconcile. See the "guest isolation" doc block
// below for the mechanism.
package winnet

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"nodehive/agent/internal/wincmd"
)

const (
	// Subnet mirrors libvirt's default network bit-for-bit — the guest IP
	// contract is 192.168.122.(100+slot) (see config.VMIPForGPU). The host holds
	// .1 as the guests' gateway.
	Subnet  = "192.168.122.0/24"
	HostIP  = "192.168.122.1"
	natName = "nodehive-nat"
	// SwitchName is the one internal vSwitch a Windows host builds (SetupSwitch)
	// and every guest attaches to (hvshim.VMSpec.SwitchName).
	SwitchName = "nodehive0"
)

// SetupSwitch returns the one-time base-network sequence: an internal vSwitch,
// the host gateway IP on its vNIC, the NAT over the guest subnet, AND the
// guest-isolation firewall rules (IsolationRules) that make that NAT safe to
// have created (SEC-WIN-1). These are bundled deliberately, not just applied
// back-to-back by convention: New-NetNat alone hands a guest a working route
// out through the host's own network stack, isolation-less, so there must be
// no code path — today or after a future refactor — that creates the NAT
// without also creating the rules that constrain it. An internal switch's
// vNIC always gets the fixed alias "vEthernet (<switch>)".
func SetupSwitch(switchName string) []wincmd.Cmd {
	alias := "vEthernet (" + switchName + ")"
	cmds := []wincmd.Cmd{
		wincmd.PS("New-VMSwitch", "-Name", switchName, "-SwitchType", "Internal"),
		wincmd.PS("New-NetIPAddress", "-IPAddress", HostIP, "-PrefixLength", "24", "-InterfaceAlias", alias),
		// New-NetNat is a HOST SINGLETON — Docker/WSL2 may already own an
		// overlapping prefix (Open Risk #3). winpreflight guards this; the exec
		// layer treats an existing identical NAT as success.
		wincmd.PS("New-NetNat", "-Name", natName, "-InternalIPInterfaceAddressPrefix", Subnet),
	}
	return append(cmds, IsolationRules(switchName)...)
}

// ---- guest isolation (SEC-WIN-1) ----
//
// Windows analogue of agent/installer/base.nft's H4 (no guest→host services)
// and H5 (no guest-initiated reach into the host's LAN, no pivot into
// NodeHive's own gateway mesh, no port-25 spam relay). Mechanism:
// New-NetFirewallRule (Windows Firewall, backed by WFP) scoped narrowly, not
// Add-VMNetworkAdapterExtendedAcl — ExtendedAcl attaches per-VM-adapter, so
// it would need re-applying to every new guest individually and a forgotten
// step in the CREATE pipeline would silently leave one guest unisolated;
// a host-level firewall rule set, like base.nft's own table, covers every
// guest on the switch with nothing per-VM to remember. Firewall rules in the
// persistent policy store also survive a reboot and a Windows Update by
// default — the same store System uses for its own default rules — unlike a
// raw WFP session filter, which needs explicit persistent registration to
// survive at all.
//
// Two different scoping strategies, deliberately:
//   - H4 (traffic terminating AT the host) is scoped by -InterfaceAlias to
//     the vSwitch's host vNIC — unambiguous, since that traffic originates
//     from or is destined to the host's own socket on that one interface.
//   - H5 (traffic the host is NAT'ing/routing elsewhere, not terminating at
//     the host) is scoped by -LocalAddress to the guest subnet instead of by
//     interface: after New-NetNat translation a guest's packet may egress on
//     a different physical interface than it arrived on, so an interface-
//     scoped rule is the wrong tool there; Windows Firewall's ALE layer
//     inspects the pre-NAT 5-tuple for ICS/NAT-shared connections, which is
//     the documented mechanism this rests on.
//
// Each range/port gets its OWN rule rather than one rule with a
// comma-joined multi-value parameter: wincmd.Quote wraps any
// comma-containing argument in a single-quoted literal, which PowerShell
// then binds as ONE string token, not the array New-NetFirewallRule expects
// from an unquoted comma list — splitting into one-value-per-rule sidesteps
// that mismatch entirely rather than depending on it.
//
// Does NOT implement an H6 (guest↔guest) equivalent — every guest currently
// shares the one `nodehive0` switch with no VM-to-VM restriction. That is a
// known, named, residual gap (see findings-gateway-agent.md), not something
// this pass silently left uncovered.
const (
	// GuestIsolationGroup tags every rule below, so AuditBase can enumerate
	// exactly NodeHive's footprint (Get-NetFirewallRule -Group) regardless
	// of whatever else lives in the host's firewall policy.
	GuestIsolationGroup = "NodeHive Guest Isolation"
	// nonDNSLow/nonDNSHigh bracket port 53 out of the H4 block rules — see
	// the comma-quoting note above for why this is two ranges, not one
	// "all ports except 53" expression.
	nonDNSLow  = "1-52"
	nonDNSHigh = "54-65535"
	// wgMeshRange is the WireGuard overlay NodeHive's gateways/hosts share
	// (gateway/internal/gwapply.go — 10.77.0.0/16). Already covered by the
	// 10.0.0.0/8 LAN block below; kept as its own named, separately
	// auditable rule anyway, mirroring base.nft's H5 gateway-pivot line
	// being distinct from its LAN-scan line even though the ranges overlap
	// there too.
	wgMeshRange = "10.77.0.0/16"
)

// lanRanges is the RFC1918 + link-local set H5 denies — identical to
// base.nft's H5 rule (agent/installer/base.nft:15-16), one CIDR per rule.
var lanRanges = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16"}

// IsolationRuleNames are every DisplayName IsolationRules creates — the
// single source of truth both IsolationRules and AuditBase (via
// VerifyIsolation) read from, so the two can never silently drift apart.
var IsolationRuleNames = func() []string {
	names := []string{
		"NodeHive-H4-Allow-DNS-TCP", "NodeHive-H4-Allow-DNS-UDP",
		"NodeHive-H4-Block-TCP-Low", "NodeHive-H4-Block-TCP-High",
		"NodeHive-H4-Block-UDP-Low", "NodeHive-H4-Block-UDP-High",
		"NodeHive-H4-Block-ICMPv4",
	}
	for i := range lanRanges {
		names = append(names, fmt.Sprintf("NodeHive-H5-Block-LAN-%d", i))
	}
	return append(names, "NodeHive-H5-Block-GatewayPivot", "NodeHive-H5-Block-SMTP")
}()

// IsolationRules returns the guest-isolation firewall rule set for one
// vSwitch — see the package-level doc above for the mechanism and scoping
// rationale. Order matches IsolationRuleNames.
func IsolationRules(switchName string) []wincmd.Cmd {
	alias := "vEthernet (" + switchName + ")"
	fwRule := func(name, direction string, rest ...string) wincmd.Cmd {
		args := []string{"-DisplayName", name, "-Group", GuestIsolationGroup, "-Direction", direction}
		args = append(args, rest...)
		return wincmd.PS("New-NetFirewallRule", args...)
	}
	inbound := func(name string, rest ...string) wincmd.Cmd {
		return fwRule(name, "Inbound", append([]string{"-InterfaceAlias", alias}, rest...)...)
	}
	outbound := func(name string, rest ...string) wincmd.Cmd {
		return fwRule(name, "Outbound", append([]string{"-LocalAddress", Subnet}, rest...)...)
	}

	cmds := []wincmd.Cmd{
		// H4: the one host service a guest may reach is DNS; everything
		// else terminating at the host is denied.
		inbound("NodeHive-H4-Allow-DNS-TCP", "-Protocol", "TCP", "-LocalPort", "53", "-Action", "Allow"),
		inbound("NodeHive-H4-Allow-DNS-UDP", "-Protocol", "UDP", "-LocalPort", "53", "-Action", "Allow"),
		inbound("NodeHive-H4-Block-TCP-Low", "-Protocol", "TCP", "-LocalPort", nonDNSLow, "-Action", "Block"),
		inbound("NodeHive-H4-Block-TCP-High", "-Protocol", "TCP", "-LocalPort", nonDNSHigh, "-Action", "Block"),
		inbound("NodeHive-H4-Block-UDP-Low", "-Protocol", "UDP", "-LocalPort", nonDNSLow, "-Action", "Block"),
		inbound("NodeHive-H4-Block-UDP-High", "-Protocol", "UDP", "-LocalPort", nonDNSHigh, "-Action", "Block"),
		inbound("NodeHive-H4-Block-ICMPv4", "-Protocol", "ICMPv4", "-Action", "Block"),
	}
	for i, cidr := range lanRanges {
		cmds = append(cmds, outbound(fmt.Sprintf("NodeHive-H5-Block-LAN-%d", i), "-RemoteAddress", cidr, "-Action", "Block"))
	}
	cmds = append(cmds,
		outbound("NodeHive-H5-Block-GatewayPivot", "-RemoteAddress", wgMeshRange, "-Action", "Block"),
		outbound("NodeHive-H5-Block-SMTP", "-Protocol", "TCP", "-RemotePort", "25", "-Action", "Block"),
	)
	return cmds
}

// AuditQuery lists the DisplayName of every rule currently in
// GuestIsolationGroup — VerifyIsolation's input. A Raw statement (property
// access on a pipeline, not a bare cmdlet invocation) mirrors
// exec_windows.go's wgIP() query shape.
func AuditQuery() wincmd.Cmd {
	return wincmd.Raw("(Get-NetFirewallRule -Group " + wincmd.Quote(GuestIsolationGroup) + ").DisplayName")
}

// VerifyIsolation checks AuditQuery's output against IsolationRuleNames and
// reports exactly what's missing. Pure — the exec layer only has to run
// AuditQuery and hand the output here (netshim.Shim.AuditBase's contract,
// mirrored: detect and report, never self-heal — a reconcile that silently
// re-created a rule a host operator removed would hide the exact signal
// AuditBase exists to surface, since that operator has Administrator on
// their own machine and can remove it again).
func VerifyIsolation(out string) error {
	present := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			present[t] = true
		}
	}
	var missing []string
	for _, name := range IsolationRuleNames {
		if !present[name] {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("winnet: guest isolation rule(s) missing or removed: %s", strings.Join(missing, ", "))
	}
	return nil
}

// AddInstance returns the inbound DNAT for one instance: the customer's SSH,
// already delivered to the host's WireGuard IP on ssh_port by the gateway, is
// proxied to guestIP:22. guestIP is the caller's config.VMIPForGPU result — the
// same string netshim.Rule.VMIP carries — so Linux and Windows address guests
// identically.
func AddInstance(wgIP string, sshPort int, guestIP string) []wincmd.Cmd {
	return []wincmd.Cmd{wincmd.Exe("netsh", "interface", "portproxy", "add", "v4tov4",
		"listenaddress="+wgIP, "listenport="+strconv.Itoa(sshPort),
		"connectaddress="+guestIP, "connectport=22")}
}

// RemoveInstance deletes that DNAT (tolerant on teardown, like the Linux delete body).
func RemoveInstance(wgIP string, sshPort int) []wincmd.Cmd {
	return []wincmd.Cmd{wincmd.Exe("netsh", "interface", "portproxy", "delete", "v4tov4",
		"listenaddress="+wgIP, "listenport="+strconv.Itoa(sshPort))}
}

// ParsePortproxy parses `netsh interface portproxy show v4tov4` into a
// listenport → connectaddress map — the input to the port-conflict guard (the
// winnet analogue of netshim.parseDNAT + CheckPortConflict). Pure/testable;
// header and separator rows are rejected by requiring two valid IPv4 columns.
func ParsePortproxy(out string) map[int]string {
	m := map[int]string{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		// data rows: <listenAddr> <listenPort> <connectAddr> <connectPort>
		if len(f) != 4 {
			continue
		}
		if net.ParseIP(f[0]) == nil || net.ParseIP(f[2]) == nil {
			continue // header/"---" separator/blank
		}
		port, err := strconv.Atoi(f[1])
		if err != nil {
			continue
		}
		m[port] = f[2]
	}
	return m
}
