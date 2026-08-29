//go:build windows

package hvshim

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nodehive/agent/internal/virtshim"
)

const testDomainXML = `<domain type='kvm'>
  <name>nh-019</name>
  <uuid>019</uuid>
  <memory unit='MiB'>16384</memory>
  <vcpu placement='static'>8</vcpu>
  <devices>
    <disk type='file' device='disk'>
      <source file='C:\nh\instances\019\disk.vhdx'/>
      <target dev='vda' bus='virtio'/>
    </disk>
    <disk type='file' device='cdrom'>
      <source file='C:\nh\instances\019\seed.iso'/>
      <target dev='sda' bus='sata'/>
    </disk>
  </devices>
</domain>
`

type fakeRunner struct {
	calls []string
	// err, if set, is returned for any call whose rendered command contains this substring's key.
	errFor map[string]error
}

func (f *fakeRunner) run(ctx context.Context, name string, args ...string) (string, string, error) {
	cmd := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, cmd)
	for substr, err := range f.errFor {
		if strings.Contains(cmd, substr) {
			return "", "", err
		}
	}
	if name == "powershell" && strings.Contains(cmd, ").State") {
		return "Running", "", nil
	}
	return "", "", nil
}

func TestExecDefineValidateParsesXMLAndDefinesVM(t *testing.T) {
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "domain.xml")
	if err := os.WriteFile(xmlPath, []byte(testDomainXML), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeRunner{}
	e := &Exec{Run: f.run, SwitchName: "nodehive0"}
	if err := e.DefineValidate(context.Background(), xmlPath); err != nil {
		t.Fatalf("DefineValidate: %v", err)
	}
	joined := strings.Join(f.calls, "\n")
	// The VHD must NOT be recreated here — QemuImgOverlay already made it.
	if strings.Contains(joined, "-Differencing") {
		t.Errorf("DefineValidate must not repeat New-VHD -Differencing:\n%s", joined)
	}
	for _, want := range []string{
		"New-VM -Name nh-019",
		"-MemoryStartupBytes 17179869184", // 16384 MiB
		"-VHDPath C:\\nh\\instances\\019\\disk.vhdx",
		"Set-VMProcessor -VMName nh-019 -Count 8",
		"Add-VMDvdDrive -VMName nh-019",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("DefineValidate missing %q in:\n%s", want, joined)
		}
	}
}

func TestExecDomStateMapsMissingVMToSentinel(t *testing.T) {
	f := &fakeRunner{errFor: map[string]error{").State": errors.New("Hyper-V was unable to find a virtual machine with name 'nh-x'.")}}
	e := &Exec{Run: f.run}
	_, err := e.DomState(context.Background(), "nh-x")
	if !errors.Is(err, virtshim.ErrDomainMissing) {
		t.Fatalf("want ErrDomainMissing, got %v", err)
	}
}

func TestExecDomIfAddrReturnsFirstIPv4(t *testing.T) {
	var calls []string
	e := &Exec{Run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return "192.168.122.105\nfe80::1234:5678:9abc:def0\n", "", nil
	}}
	ip, err := e.DomIfAddr(context.Background(), "nh-019")
	if err != nil {
		t.Fatal(err)
	}
	if ip != "192.168.122.105" {
		t.Fatalf("want the IPv4 address, got %q", ip)
	}
	joined := strings.Join(calls, "\n")
	if !strings.Contains(joined, "Get-VMNetworkAdapter -VMName 'nh-019'") {
		t.Errorf("DomIfAddr missing the VM-scoped, quoted query: %s", joined)
	}
}

func TestExecDomIfAddrNoAddressYet(t *testing.T) {
	e := &Exec{Run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		return "", "", nil
	}}
	ip, err := e.DomIfAddr(context.Background(), "nh-019")
	if err != nil || ip != "" {
		t.Fatalf("no address yet must be (\"\", nil) so the caller keeps polling, got (%q, %v)", ip, err)
	}
}

func TestExecDomStateRunning(t *testing.T) {
	f := &fakeRunner{}
	e := &Exec{Run: f.run}
	st, err := e.DomState(context.Background(), "nh-019")
	if err != nil || st != "running" {
		t.Fatalf("DomState = (%q,%v), want (running,nil)", st, err)
	}
}

func TestExecQemuImgOverlayIgnoresSizeGB(t *testing.T) {
	f := &fakeRunner{}
	e := &Exec{Run: f.run}
	if err := e.QemuImgOverlay(context.Background(), `C:\golden.vhdx`, `C:\disk.vhdx`, 40); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(f.calls, "\n")
	if !strings.Contains(joined, "New-VHD -Path C:\\disk.vhdx -ParentPath C:\\golden.vhdx -Differencing") {
		t.Fatalf("overlay command wrong: %s", joined)
	}
}

func TestExecDHCPStepsAreNoops(t *testing.T) {
	f := &fakeRunner{}
	e := &Exec{Run: f.run}
	if err := e.NetUpdateDHCPHost(context.Background(), "add", "mac", "ip"); err != nil {
		t.Fatal(err)
	}
	if err := e.ReleaseStaleLease(context.Background(), "ip", "mac"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("no-op DHCP steps must not shell out: %v", f.calls)
	}
}
