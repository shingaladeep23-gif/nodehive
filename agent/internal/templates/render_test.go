package templates

import (
	"strings"
	"testing"
)

const uuid = "0190b5a2-1111-7222-8333-0123456789ab"

func TestH8KeyRegex(t *testing.T) {
	valid := []string{
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIK7+abc comment here",
		"ssh-rsa AAAAB3NzaC1yc2E=",
		"ecdsa-sha2-nistp256 AAAA= user@host",
	}
	invalid := []string{
		"",
		"ssh-ed25519",                      // no key material
		"ssh-dss AAAA=",                    // unsupported type
		"ssh-ed25519 AAAA=\nssh-rsa BBBB=", // multi-line injection
		"ssh-ed25519 AAAA$(rm -rf /)",      // shell metacharacters in b64
		"#cloud-config\nssh-ed25519 AAAA=", // yaml injection
	}
	for _, k := range valid {
		if err := ValidateSSHKey(k); err != nil {
			t.Errorf("valid key rejected: %q", k)
		}
	}
	for _, k := range invalid {
		if err := ValidateSSHKey(k); err == nil {
			t.Errorf("invalid key accepted (H8 breach): %q", k)
		}
	}
}

func TestRenderSeedThreeVariablesOnly(t *testing.T) {
	key := "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIK7 test"
	userData, metaData, err := RenderSeed(uuid, key)
	if err != nil {
		t.Fatal(err)
	}
	ud, md := string(userData), string(metaData)
	if !strings.Contains(ud, key) {
		t.Fatal("user-data missing the customer key")
	}
	if !strings.Contains(md, "instance-id: nh-"+uuid) {
		t.Fatalf("meta-data instance-id wrong:\n%s", md)
	}
	if !strings.Contains(md, "local-hostname: nh-0190b5a2") {
		t.Fatalf("hostname must be nh-<first-8-hex> (R-09 contract):\n%s", md)
	}
	for _, leftover := range []string{"{{", "}}"} {
		if strings.Contains(ud, leftover) || strings.Contains(md, leftover) {
			t.Fatal("unrendered template variable")
		}
	}
	// Locked user-data invariants (§2.6).
	for _, want := range []string{"lock_passwd: true", "ssh_pwauth: false", "disable_root: true", "NOPASSWD"} {
		if !strings.Contains(ud, want) {
			t.Errorf("user-data missing %q", want)
		}
	}
	if strings.Contains(ud, "package_update") || strings.Contains(ud, "packages:") {
		t.Error("user-data must not update/install packages")
	}
	// SSH connect-latency trim: the drop-in must be seeded and reloaded so the
	// renter's first (and every) SSH connect skips the reverse-DNS + GSSAPI
	// round-trips.
	for _, want := range []string{"UseDNS no", "GSSAPIAuthentication no", "/etc/ssh/sshd_config.d/60-nodehive.conf"} {
		if !strings.Contains(ud, want) {
			t.Errorf("user-data missing latency trim %q", want)
		}
	}
}

func TestRenderSeedRejectsBadKey(t *testing.T) {
	if _, _, err := RenderSeed(uuid, "evil\ninjection"); err == nil {
		t.Fatal("H8 must be enforced at render")
	}
}

func TestMACFor(t *testing.T) {
	mac, err := MACFor(uuid)
	if err != nil {
		t.Fatal(err)
	}
	if mac != "52:54:00:67:89:ab" {
		t.Fatalf("deterministic MAC contract broken: %s", mac)
	}
	if _, err := MACFor("not-a-uuid"); err == nil {
		t.Fatal("non-UUID vm_name must be rejected")
	}
}

func TestRenderDomainXML(t *testing.T) {
	xml, err := RenderDomainXML(DomainParams{
		InstanceID: uuid, VCPUs: 28, RAMMB: 49152,
		DiskPath:      "/var/lib/nodehive/instances/x/disk.qcow2",
		SeedPath:      "/var/lib/nodehive/instances/x/seed.iso",
		NVRAMPath:     "/var/lib/nodehive/instances/x/nvram.fd",
		MAC:           "52:54:00:67:89:ab",
		GPUPCIAddress: "0000:01:00.0", AudioPCIAddress: "0000:01:00.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(xml)
	for _, want := range []string{
		"<name>nh-" + uuid + "</name>",
		"machine='q35'",
		"<memoryBacking><locked/>",
		"mode='host-passthrough'",
		"error_policy='enospace'",             // R-24 (libvirt enum value; 'enospc' is invalid)
		"<filterref filter='clean-traffic'/>", // R-23
		"<model type='none'/>",                // video none
		"managed='no'",                        // hostdev contract
		"multifunction='on'",
		"<rom bar='off'/>",
		"<on_reboot>restart</on_reboot>",
		"<on_crash>destroy</on_crash>",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("domain.xml missing %q", want)
		}
	}
	// Preserve prior behavior: no rom_file -> GPU keeps <rom bar='off'/>, never bar='on'.
	if strings.Contains(s, "rom bar='on'") {
		t.Errorf("GPU domain without a rom file must keep <rom bar='off'/>, not bar='on':\n%s", s)
	}
	// No GPU -> no hostdev (TE-1 non-passthrough fallback).
	xml2, err := RenderDomainXML(DomainParams{
		InstanceID: uuid, VCPUs: 2, RAMMB: 3072,
		DiskPath: "d", SeedPath: "s", NVRAMPath: "n", MAC: "52:54:00:00:00:01",
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(xml2), "hostdev") {
		t.Fatal("non-GPU domain must not contain hostdevs")
	}
}

// B3: a laptop dGPU whose ROM is not device-readable needs an extracted vBIOS
// supplied to the guest. The GPU function gets <rom bar='on' file=…>; the audio
// function keeps rom bar off (it has no vBIOS).
func TestRenderDomainXMLROMFile(t *testing.T) {
	const rom = "/var/lib/nodehive/vbios/host.rom"
	xml, err := RenderDomainXML(DomainParams{
		InstanceID: uuid, VCPUs: 4, RAMMB: 4096,
		DiskPath: "d", SeedPath: "s", NVRAMPath: "n", MAC: "52:54:00:67:89:ab",
		GPUPCIAddress: "0000:01:00.0", AudioPCIAddress: "0000:01:00.1",
		GPUROMFile: rom,
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(xml)
	if !strings.Contains(s, "<rom bar='on' file='"+rom+"'/>") {
		t.Errorf("GPU hostdev missing the supplied vBIOS rom file:\n%s", s)
	}
	// Exactly one <rom bar='off'/> remains — the audio function only.
	if got := strings.Count(s, "<rom bar='off'/>"); got != 1 {
		t.Errorf("expected exactly one <rom bar='off'/> (audio only), got %d:\n%s", got, s)
	}
}

// Data volume: when DataDiskPath is set, a second virtio disk is attached at vdb
// (the renter's LUKS-encrypted volume). When empty, the domain is byte-identical
// to the pre-feature single-disk domain — the feature must be zero-risk when off.
func TestRenderDomainXMLDataVolume(t *testing.T) {
	base := DomainParams{
		InstanceID: uuid, VCPUs: 2, RAMMB: 3072,
		DiskPath: "/inst/disk.qcow2", SeedPath: "/inst/seed.iso",
		NVRAMPath: "/inst/nvram.fd", MAC: "52:54:00:00:00:01",
	}
	off, err := RenderDomainXML(base)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(off), "vdb") || strings.Contains(string(off), "data.qcow2") {
		t.Fatalf("data volume must be absent when DataDiskPath is empty:\n%s", off)
	}

	withData := base
	withData.DataDiskPath = "/inst/data.qcow2"
	on, err := RenderDomainXML(withData)
	if err != nil {
		t.Fatal(err)
	}
	s := string(on)
	if !strings.Contains(s, "<source file='/inst/data.qcow2'/>") {
		t.Fatalf("data volume source missing:\n%s", s)
	}
	if !strings.Contains(s, "<target dev='vdb' bus='virtio'/>") {
		t.Fatalf("data volume must attach at vdb virtio:\n%s", s)
	}
	// The root disk (vda) must still be present and singular.
	if got := strings.Count(s, "bus='virtio'"); got != 2 {
		t.Fatalf("expected exactly 2 virtio disks (vda + vdb), got %d:\n%s", got, s)
	}
}

// Validation: a rom file without a GPU is a configuration error, not a silent no-op.
func TestRenderDomainXMLROMFileRequiresGPU(t *testing.T) {
	if _, err := RenderDomainXML(DomainParams{
		InstanceID: uuid, VCPUs: 2, RAMMB: 2048,
		DiskPath: "d", SeedPath: "s", NVRAMPath: "n", MAC: "52:54:00:00:00:01",
		GPUROMFile: "/some/vbios.rom",
	}); err == nil {
		t.Fatal("rom file without a gpu must be rejected")
	}
}
