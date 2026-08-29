package winnet

import (
	"strings"
	"testing"

	"nodehive/agent/internal/wincmd"
)

func TestSetupSwitch(t *testing.T) {
	stmts := wincmd.Statements(SetupSwitch("nodehive0"))
	joined := strings.Join(stmts, "\n")
	for _, want := range []string{
		"New-VMSwitch -Name nodehive0 -SwitchType Internal",
		"-IPAddress 192.168.122.1 -PrefixLength 24",
		"-InterfaceAlias 'vEthernet (nodehive0)'", // space + parens -> quoted
		"New-NetNat -Name nodehive-nat -InternalIPInterfaceAddressPrefix 192.168.122.0/24",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("SetupSwitch missing %q in:\n%s", want, joined)
		}
	}
}

// SEC-WIN-1: SetupSwitch must never hand back the NAT without the isolation
// rules that make it safe — the whole point of bundling them is that no
// caller can get one without the other.
func TestSetupSwitchIncludesIsolation(t *testing.T) {
	joined := strings.Join(wincmd.Statements(SetupSwitch("nodehive0")), "\n")
	for _, name := range IsolationRuleNames {
		if !strings.Contains(joined, name) {
			t.Errorf("SetupSwitch missing isolation rule %q — NAT created without its isolation", name)
		}
	}
}

func TestIsolationRulesH4BlocksEverythingButDNS(t *testing.T) {
	stmts := wincmd.Statements(IsolationRules("nodehive0"))
	joined := strings.Join(stmts, "\n")
	for _, want := range []string{
		"-DisplayName NodeHive-H4-Allow-DNS-TCP",
		"-Direction Inbound -InterfaceAlias 'vEthernet (nodehive0)'",
		"-Protocol TCP -LocalPort 53 -Action Allow",
		"-DisplayName NodeHive-H4-Allow-DNS-UDP",
		"-Protocol UDP -LocalPort 53 -Action Allow",
		"-DisplayName NodeHive-H4-Block-TCP-Low",
		"-LocalPort 1-52 -Action Block",
		"-DisplayName NodeHive-H4-Block-TCP-High",
		"-LocalPort 54-65535 -Action Block",
		"-DisplayName NodeHive-H4-Block-ICMPv4",
		"-Protocol ICMPv4 -Action Block",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("IsolationRules missing %q in:\n%s", want, joined)
		}
	}
	// No rule may express a comma-joined multi-value list — wincmd would
	// quote it into a single string PowerShell can't split into an array.
	for _, s := range stmts {
		if strings.Contains(s, "'") && strings.Contains(s, ",") {
			t.Errorf("rule uses a quoted comma-list, which PowerShell won't split into an array: %s", s)
		}
	}
}

func TestIsolationRulesH5BlocksLANGatewayAndSMTP(t *testing.T) {
	joined := strings.Join(wincmd.Statements(IsolationRules("nodehive0")), "\n")
	for _, want := range []string{
		"-Direction Outbound -LocalAddress 192.168.122.0/24",
		"-DisplayName NodeHive-H5-Block-LAN-0", "-RemoteAddress 10.0.0.0/8 -Action Block",
		"-DisplayName NodeHive-H5-Block-LAN-1", "-RemoteAddress 172.16.0.0/12 -Action Block",
		"-DisplayName NodeHive-H5-Block-LAN-2", "-RemoteAddress 192.168.0.0/16 -Action Block",
		"-DisplayName NodeHive-H5-Block-LAN-3", "-RemoteAddress 169.254.0.0/16 -Action Block",
		"-DisplayName NodeHive-H5-Block-GatewayPivot", "-RemoteAddress 10.77.0.0/16 -Action Block",
		"-DisplayName NodeHive-H5-Block-SMTP", "-Protocol TCP -RemotePort 25 -Action Block",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("IsolationRules missing %q in:\n%s", want, joined)
		}
	}
}

func TestAuditQueryFiltersByGroup(t *testing.T) {
	stmt := AuditQuery().Statement()
	if !strings.Contains(stmt, "Get-NetFirewallRule -Group 'NodeHive Guest Isolation'") {
		t.Fatalf("AuditQuery must scope to the isolation group: %s", stmt)
	}
	if !strings.Contains(stmt, ".DisplayName") {
		t.Fatalf("AuditQuery must project DisplayName (VerifyIsolation's input shape): %s", stmt)
	}
}

func TestVerifyIsolationPassesWhenComplete(t *testing.T) {
	if err := VerifyIsolation(strings.Join(IsolationRuleNames, "\n")); err != nil {
		t.Fatalf("complete rule set must verify clean: %v", err)
	}
}

func TestVerifyIsolationDetectsRemovedRule(t *testing.T) {
	// Simulate a host operator (Administrator on their own machine) deleting
	// the one rule that stops LAN reach — this is the exact scenario
	// AuditBase exists to catch, not silently re-heal.
	var present []string
	for _, n := range IsolationRuleNames {
		if n != "NodeHive-H5-Block-LAN-0" {
			present = append(present, n)
		}
	}
	err := VerifyIsolation(strings.Join(present, "\n"))
	if err == nil {
		t.Fatal("removed rule must fail verification, got nil")
	}
	if !strings.Contains(err.Error(), "NodeHive-H5-Block-LAN-0") {
		t.Errorf("error must name the missing rule: %v", err)
	}
}

func TestVerifyIsolationDetectsEmptyGroup(t *testing.T) {
	// The whole group gone (e.g. `Remove-NetFirewallRule -Group ...`) — the
	// worst case, and the one closest to "AuditBase is a no-op" in practice.
	err := VerifyIsolation("")
	if err == nil {
		t.Fatal("empty rule set must fail verification, got nil")
	}
}

func TestAddInstanceIsNativeNetsh(t *testing.T) {
	cmds := AddInstance("10.77.0.2", 20000, "192.168.122.100")
	name, args := cmds[0].Argv()
	// netsh is exec'd directly, not wrapped in powershell.
	if name != "netsh" {
		t.Fatalf("portproxy must run via netsh directly, got %q", name)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"portproxy add v4tov4",
		"listenaddress=10.77.0.2", "listenport=20000",
		"connectaddress=192.168.122.100", "connectport=22",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("AddInstance missing %q in: %s", want, joined)
		}
	}
}

func TestRemoveInstance(t *testing.T) {
	name, args := RemoveInstance("10.77.0.2", 20000)[0].Argv()
	joined := name + " " + strings.Join(args, " ")
	if !strings.Contains(joined, "portproxy delete v4tov4") ||
		!strings.Contains(joined, "listenaddress=10.77.0.2") ||
		!strings.Contains(joined, "listenport=20000") {
		t.Fatalf("RemoveInstance wrong: %s", joined)
	}
	// Delete keys on listen side only — no connectaddress.
	if strings.Contains(joined, "connectaddress=") {
		t.Errorf("delete must not carry a connect side: %s", joined)
	}
}

func TestParsePortproxy(t *testing.T) {
	// Real `netsh interface portproxy show v4tov4` layout (header + separator +
	// two live rules). Ports map to their connect (guest) address.
	out := `
Listen on ipv4:             Connect to ipv4:

Address         Port        Address         Port
--------------- ----------  --------------- ----------
10.77.0.2       20000       192.168.122.100 22
10.77.0.2       20001       192.168.122.101 22
`
	m := ParsePortproxy(out)
	if len(m) != 2 {
		t.Fatalf("want 2 rules parsed (headers/separators dropped), got %d: %v", len(m), m)
	}
	if m[20000] != "192.168.122.100" || m[20001] != "192.168.122.101" {
		t.Fatalf("port->guest map wrong: %v", m)
	}
	// The port-conflict guard reads this: same port, different guest = conflict.
	if m[20000] == "192.168.122.101" {
		t.Fatal("unreachable — sanity")
	}
}
