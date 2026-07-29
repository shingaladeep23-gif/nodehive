package hvshim

import (
	"strings"
	"testing"

	"nodehive/agent/internal/wincmd"
)

func TestCreateVMSequence(t *testing.T) {
	cmds := CreateVM(VMSpec{
		Name: "nh-019", VCPUs: 8, RAMBytes: 17179869184,
		VHDPath: `C:\nh\instances\nh-019\disk.vhdx`, ParentVHDPath: `C:\nh\images\golden.vhdx`,
		SeedISOPath: `C:\nh\instances\nh-019\seed.iso`, SwitchName: "nodehive0",
	})
	stmts := wincmd.Statements(cmds)
	// The differencing child MUST be created off the golden parent BEFORE the VM,
	// and the golden parent is only ever a -ParentPath (never written).
	if !strings.HasPrefix(stmts[0], "New-VHD ") || !strings.Contains(stmts[0], "-Differencing") {
		t.Fatalf("step 0 must be the differencing overlay: %s", stmts[0])
	}
	// No space/metachar in this path, so wincmd renders it bare (correctly).
	if !strings.Contains(stmts[0], `-ParentPath C:\nh\images\golden.vhdx`) {
		t.Fatalf("golden must be the differencing parent: %s", stmts[0])
	}
	joined := strings.Join(stmts, "\n")
	for _, want := range []string{
		"New-VM -Name nh-019 -Generation 2",
		"-MemoryStartupBytes 17179869184",
		"Set-VMProcessor -VMName nh-019 -Count 8",
		"-DynamicMemoryEnabled $false",                          // fixed RAM, no ballooning
		"Add-VMDvdDrive -VMName nh-019",                         // cloud-init seed
		"-SecureBootTemplate MicrosoftUEFICertificateAuthority", // Linux boots
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("CreateVM missing %q in:\n%s", want, joined)
		}
	}
}

func TestAssignGPUDismountsBeforeAdd(t *testing.T) {
	lp := "PCIROOT(0)#PCI(0100)#PCI(0000)"
	stmts := wincmd.Statements(AssignGPU("nh-019", lp, 33792))
	joined := strings.Join(stmts, "\n")
	di := strings.Index(joined, "Dismount-VMHostAssignableDevice")
	ai := strings.Index(joined, "Add-VMAssignableDevice")
	if di < 0 || ai < 0 || di > ai {
		t.Fatalf("host dismount must precede VM attach:\n%s", joined)
	}
	// DDA hard requirements: TurnOff stop action + a sized high-MMIO window.
	if !strings.Contains(joined, "-AutomaticStopAction TurnOff") {
		t.Errorf("DDA requires -AutomaticStopAction TurnOff:\n%s", joined)
	}
	if !strings.Contains(joined, "-HighMemoryMappedIoSpace 33792Mb") {
		t.Errorf("high MMIO window not sized:\n%s", joined)
	}
	// The LocationPath's parens/# must be single-quoted everywhere it appears.
	if strings.Contains(joined, "-LocationPath PCIROOT") {
		t.Errorf("LocationPath left unquoted (parens/# would break parsing):\n%s", joined)
	}
}

func TestUnassignReturnsGPUToHost(t *testing.T) {
	stmts := wincmd.Statements(UnassignGPU("nh-019", "PCIROOT(0)#PCI(0100)"))
	joined := strings.Join(stmts, "\n")
	ri := strings.Index(joined, "Remove-VMAssignableDevice")
	mi := strings.Index(joined, "Mount-VMHostAssignableDevice")
	if ri < 0 || mi < 0 || ri > mi {
		t.Fatalf("detach-from-VM must precede return-to-host:\n%s", joined)
	}
}

func TestLifecycleSingles(t *testing.T) {
	if StopVM("nh-x").Statement() != "Stop-VM -Name nh-x -TurnOff -Force" {
		t.Errorf("StopVM must power-pull: %s", StopVM("nh-x").Statement())
	}
	if RebootVM("nh-x").Statement() != "Restart-VM -Name nh-x -Force" {
		t.Errorf("RebootVM wrong: %s", RebootVM("nh-x").Statement())
	}
	if QueryState("nh-x").Statement() != "(Get-VM -Name 'nh-x').State" {
		t.Errorf("QueryState wrong: %s", QueryState("nh-x").Statement())
	}
}

func TestMapState(t *testing.T) {
	cases := map[string]struct {
		want string
		ok   bool
	}{
		"Running":   {"running", true},
		"Off":       {"shut off", true},
		"Saved":     {"shut off", true},
		"Paused":    {"shut off", true},
		" Running ": {"running", true}, // trimmed
		"Starting":  {"", false},       // transitional -> caller re-polls
		"Stopping":  {"", false},
		"weird":     {"", false},
	}
	for in, exp := range cases {
		got, ok := MapState(in)
		if got != exp.want || ok != exp.ok {
			t.Errorf("MapState(%q) = (%q,%v), want (%q,%v)", in, got, ok, exp.want, exp.ok)
		}
	}
	// The contract that matters: the running literal is byte-identical to virsh's,
	// so reconciler.go's `== "running"` check works unchanged on Windows.
	if s, _ := MapState("Running"); s != "running" {
		t.Fatalf("reconciler contract broken: %q", s)
	}
}

func TestSeedISOScript(t *testing.T) {
	got := SeedISOScript(`C:\nh\instances\nh-019\seed.iso`, `C:\nh\instances\nh-019\user-data`, `C:\nh\instances\nh-019\meta-data`)
	for _, want := range []string{
		"$fsi.VolumeName = 'cidata'", // cloud-init's NoCloud datasource requires this exact label
		"Copy-Item 'C:\\nh\\instances\\nh-019\\user-data' (Join-Path $stage 'user-data')",
		"Copy-Item 'C:\\nh\\instances\\nh-019\\meta-data' (Join-Path $stage 'meta-data')",
		"[NHIso]::Create('C:\\nh\\instances\\nh-019\\seed.iso'",
		"Remove-Item $stage -Recurse -Force", // staging dir must not leak per-CREATE temp files
	} {
		if !strings.Contains(got, want) {
			t.Errorf("SeedISOScript missing %q in:\n%s", want, got)
		}
	}
}
