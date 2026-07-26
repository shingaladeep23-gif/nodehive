package wincmd

import "testing"

func TestPSQuoting(t *testing.T) {
	// A path with a space is single-quoted; the parameter name and a bare number
	// are left alone.
	got := PS("New-VM", "-Name", "nh-x", "-MemoryStartupBytes", "4096",
		"-VHDPath", `C:\Program Files\nh\disk.vhdx`).Statement()
	want := `New-VM -Name nh-x -MemoryStartupBytes 4096 -VHDPath 'C:\Program Files\nh\disk.vhdx'`
	if got != want {
		t.Fatalf("quoting wrong:\n got=%s\nwant=%s", got, want)
	}
}

func TestPSLocationPathQuoted(t *testing.T) {
	// A DDA LocationPath is full of '(' ')' '#' — it MUST be quoted or PowerShell
	// reads the parens as grouping and '#' as a comment.
	lp := "PCIROOT(0)#PCI(0100)#PCI(0000)"
	got := PS("Add-VMAssignableDevice", "-LocationPath", lp, "-VMName", "nh-x").Statement()
	want := "Add-VMAssignableDevice -LocationPath 'PCIROOT(0)#PCI(0100)#PCI(0000)' -VMName nh-x"
	if got != want {
		t.Fatalf("location path not safely quoted:\n%s", got)
	}
}

func TestBooleanAndSwitchesNotQuoted(t *testing.T) {
	// $false is a PowerShell expression, not a literal string — quoting it would
	// silently pass the string "$false" (truthy!) to the cmdlet.
	got := PS("Set-VMMemory", "-VMName", "nh-x", "-DynamicMemoryEnabled", "$false").Statement()
	want := "Set-VMMemory -VMName nh-x -DynamicMemoryEnabled $false"
	if got != want {
		t.Fatalf("$false must stay bare:\n%s", got)
	}
}

func TestEmbeddedSingleQuoteDoubled(t *testing.T) {
	if q := Quote("a'b"); q != "'a''b'" {
		t.Fatalf("single quote not doubled: %s", q)
	}
}

func TestArgvNativeRunsDirect(t *testing.T) {
	// A native tool is exec'd directly — NOT wrapped in powershell -Command —
	// with its argv passed through verbatim.
	name, args := Exe("netsh", "interface", "portproxy", "add", "v4tov4", "listenport=20000").Argv()
	if name != "netsh" {
		t.Fatalf("native tool must run directly, got %q", name)
	}
	if len(args) != 5 || args[0] != "interface" || args[4] != "listenport=20000" {
		t.Fatalf("native argv mangled: %v", args)
	}
}

func TestArgvPSWrapsInPowerShell(t *testing.T) {
	name, args := PS("Start-VM", "-Name", "nh-x").Argv()
	if name != "powershell" {
		t.Fatalf("cmdlet must run inside powershell, got %q", name)
	}
	if len(args) != 4 || args[0] != "-NoProfile" || args[2] != "-Command" {
		t.Fatalf("powershell wrapper wrong: %v", args)
	}
	if args[3] != "Start-VM -Name nh-x" {
		t.Fatalf("wrapped statement wrong: %q", args[3])
	}
}

func TestRawVerbatim(t *testing.T) {
	c := Raw("(Get-VM -Name " + Quote("nh-x") + ").State")
	if c.Statement() != "(Get-VM -Name 'nh-x').State" {
		t.Fatalf("raw statement altered: %s", c.Statement())
	}
	name, args := c.Argv()
	if name != "powershell" || args[3] != "(Get-VM -Name 'nh-x').State" {
		t.Fatalf("raw must run inside powershell verbatim: %v", args)
	}
}
