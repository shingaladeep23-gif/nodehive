//go:build windows

package winnet

import (
	"context"
	"errors"
	"strings"
	"testing"

	"nodehive/agent/internal/netshim"
)

type fakePS struct {
	calls     []string
	portproxy string // canned `netsh ... show v4tov4` output
	wgIP      string
}

func (f *fakePS) run(ctx context.Context, name string, args ...string) (string, string, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, cmd)
	switch {
	case strings.Contains(cmd, "show v4tov4"):
		return f.portproxy, "", nil
	case strings.Contains(cmd, "Get-NetIPAddress"):
		if f.wgIP == "" {
			return "10.8.0.1", "", nil
		}
		return f.wgIP, "", nil
	}
	return "", "", nil
}

func TestExecAddInstancePortConflict(t *testing.T) {
	f := &fakePS{portproxy: "10.8.0.1        20000       192.168.122.105      22\n"}
	e := NewExec(f.run, "wg0")
	err := e.AddInstance(context.Background(), 20000, "192.168.122.100")
	if !errors.Is(err, netshim.ErrPortConflict) {
		t.Fatalf("want ErrPortConflict, got %v", err)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "portproxy add") {
			t.Fatalf("conflict must never add a rule: %v", f.calls)
		}
	}
}

func TestExecAddInstanceSameIPIdempotent(t *testing.T) {
	f := &fakePS{portproxy: "10.8.0.1        20000       192.168.122.100      22\n"}
	e := NewExec(f.run, "wg0")
	if err := e.AddInstance(context.Background(), 20000, "192.168.122.100"); err != nil {
		t.Fatalf("same-IP re-add must pass: %v", err)
	}
}

func TestExecAddInstanceUsesResolvedWGIP(t *testing.T) {
	f := &fakePS{wgIP: "10.8.0.7"}
	e := NewExec(f.run, "wg0")
	if err := e.AddInstance(context.Background(), 20001, "192.168.122.101"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(f.calls, "\n")
	if !strings.Contains(joined, "listenaddress=10.8.0.7") {
		t.Fatalf("AddInstance must bind the resolved WG IP:\n%s", joined)
	}
}

func TestExecSetAllDiffsInsteadOfFlushing(t *testing.T) {
	f := &fakePS{portproxy: "10.8.0.1        20000       192.168.122.100      22\n" +
		"10.8.0.1        20002       192.168.122.102      22\n"}
	e := NewExec(f.run, "wg0")
	err := e.SetAll(context.Background(), []netshim.Rule{
		{SSHPort: 20000, VMIP: "192.168.122.100"}, // unchanged -> no touch
		{SSHPort: 20001, VMIP: "192.168.122.101"}, // new -> add
		// 20002 absent from desired -> remove
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(f.calls, "\n")
	if strings.Contains(joined, "delete v4tov4") && !strings.Contains(joined, "listenport=20002") {
		t.Fatalf("wrong port removed:\n%s", joined)
	}
	if !strings.Contains(joined, "add v4tov4") || !strings.Contains(joined, "listenport=20001") {
		t.Fatalf("new rule not added:\n%s", joined)
	}
}
