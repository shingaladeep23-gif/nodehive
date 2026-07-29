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
// live work. WFP replaces portproxy later (Open Risk #3).
package winnet

import (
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
// the host gateway IP on its vNIC, and the NAT over the guest subnet. An
// internal switch's vNIC always gets the fixed alias "vEthernet (<switch>)".
func SetupSwitch(switchName string) []wincmd.Cmd {
	alias := "vEthernet (" + switchName + ")"
	return []wincmd.Cmd{
		wincmd.PS("New-VMSwitch", "-Name", switchName, "-SwitchType", "Internal"),
		wincmd.PS("New-NetIPAddress", "-IPAddress", HostIP, "-PrefixLength", "24", "-InterfaceAlias", alias),
		// New-NetNat is a HOST SINGLETON — Docker/WSL2 may already own an
		// overlapping prefix (Open Risk #3). winpreflight guards this; the exec
		// layer treats an existing identical NAT as success.
		wincmd.PS("New-NetNat", "-Name", natName, "-InternalIPInterfaceAddressPrefix", Subnet),
	}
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
