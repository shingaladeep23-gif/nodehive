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
