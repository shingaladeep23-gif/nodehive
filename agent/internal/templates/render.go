// Package templates renders the domain XML and the NoCloud seed files (§2.6,
// T27). Cloud-init carries EXACTLY three template variables — instance_id,
// short_id, ssh_public_key; the H8 regex is enforced agent-side here (the API
// enforces it too).
package templates

import (
	"bytes"
	_ "embed"
	"fmt"
	"regexp"
	"strings"
	"text/template"
)

//go:embed domain.xml.tmpl
var domainTmplSrc string

//go:embed user-data.tmpl
var userDataTmplSrc string

//go:embed meta-data.tmpl
var metaDataTmplSrc string

var (
	domainTmpl   = template.Must(template.New("domain").Parse(domainTmplSrc))
	userDataTmpl = template.Must(template.New("user-data").Parse(userDataTmplSrc))
	metaDataTmpl = template.Must(template.New("meta-data").Parse(metaDataTmplSrc))

	// H8: the SSH key is the ONLY guest-influenced string. Single line.
	h8KeyRe = regexp.MustCompile(`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-[a-z0-9-]+) [A-Za-z0-9+/=]+( [^\r\n]*)?$`)

	pciRe = regexp.MustCompile(`^([0-9a-fA-F]{4}):([0-9a-fA-F]{2}):([0-9a-fA-F]{2})\.([0-9a-fA-F])$`)
)

// ValidateSSHKey enforces H8 (§2.6): exactly one line matching the key regex.
func ValidateSSHKey(s string) error {
	if !h8KeyRe.MatchString(s) {
		return fmt.Errorf("ssh public key rejected by H8 regex")
	}
	return nil
}

// HostnameFor derives nh-<first-8-hex-of-vm_name>; the derivation IS the
// contract (R-09).
func HostnameFor(instanceID string) string {
	hex := strings.ReplaceAll(instanceID, "-", "")
	if len(hex) > 8 {
		hex = hex[:8]
	}
	return hex
}

type DomainParams struct {
	InstanceID string // instance UUID = libvirt UUID
	VCPUs      int
	RAMMB      int
	DiskPath   string
	SeedPath   string
	NVRAMPath  string
	MAC        string
	// DataDiskPath, when set, attaches a second disk at vdb. It is the renter's
	// data volume, which the guest LUKS-encrypts with a passphrase the renter
	// supplies over SSH (the host stores only ciphertext). Empty = no data disk
	// (byte-identical to the pre-feature domain).
	DataDiskPath string
	// Empty GPUPCIAddress renders a non-GPU domain (TE-1 fallback / test rig).
	GPUPCIAddress   string
	AudioPCIAddress string
	// GPUROMFile, when set, exposes an extracted vBIOS to the guest via
	// <rom bar='on' file='…'/> on the GPU function (the audio function keeps
	// rom bar off). Empty preserves the prior <rom bar='off'/> behavior.
	// Mandatory for GPUs whose ROM is not device-readable (laptop dGPUs; B3).
	GPUROMFile string
}

type domainCtx struct {
	DomainParams
	DomainName                                      string
	GPUDomain, GPUBus, GPUSlot, GPUFunction         string
	AudioDomain, AudioBus, AudioSlot, AudioFunction string
}

func splitPCI(addr string) (dom, bus, slot, fn string, err error) {
	m := pciRe.FindStringSubmatch(addr)
	if m == nil {
		return "", "", "", "", fmt.Errorf("bad pci address %q", addr)
	}
	return m[1], m[2], m[3], m[4], nil
}

// RenderDomainXML renders the §2.6 canonical domain: q35/OVMF (secure boot
// off), memoryBacking locked, host-passthrough, acpi+apic only, both GPU
// functions managed='no' on one multifunction guest slot, GPU rom bar off (or a
// supplied vBIOS via GPUROMFile) + audio rom bar off, video
// none, nwfilter clean-traffic (R-23), error_policy='enospace' (R-24), seed
// SATA cdrom readonly, boot hd only, serial pty, destroy/restart/destroy.
func RenderDomainXML(p DomainParams) ([]byte, error) {
	c := domainCtx{DomainParams: p, DomainName: "nh-" + p.InstanceID}
	if p.GPUROMFile != "" && p.GPUPCIAddress == "" {
		return nil, fmt.Errorf("gpu rom file %q configured without a gpu", p.GPUROMFile)
	}
	if p.GPUPCIAddress != "" {
		var err error
		if c.GPUDomain, c.GPUBus, c.GPUSlot, c.GPUFunction, err = splitPCI(p.GPUPCIAddress); err != nil {
			return nil, err
		}
		if p.AudioPCIAddress == "" {
			return nil, fmt.Errorf("gpu %s configured without its audio function", p.GPUPCIAddress)
		}
		if c.AudioDomain, c.AudioBus, c.AudioSlot, c.AudioFunction, err = splitPCI(p.AudioPCIAddress); err != nil {
			return nil, err
		}
	}
	var buf bytes.Buffer
	if err := domainTmpl.Execute(&buf, c); err != nil {
		return nil, fmt.Errorf("render domain.xml: %w", err)
	}
	return buf.Bytes(), nil
}

// RenderSeed renders user-data + meta-data from exactly the three contract
// variables. The key is H8-validated here — last line of defense.
func RenderSeed(instanceID, sshPublicKey string) (userData, metaData []byte, err error) {
	if err := ValidateSSHKey(sshPublicKey); err != nil {
		return nil, nil, err
	}
	ctx := struct {
		InstanceID, ShortID, SSHPublicKey string
	}{instanceID, HostnameFor(instanceID), sshPublicKey}
	var u, m bytes.Buffer
	if err := userDataTmpl.Execute(&u, ctx); err != nil {
		return nil, nil, fmt.Errorf("render user-data: %w", err)
	}
	if err := metaDataTmpl.Execute(&m, ctx); err != nil {
		return nil, nil, fmt.Errorf("render meta-data: %w", err)
	}
	return u.Bytes(), m.Bytes(), nil
}

// MACFor derives the deterministic guest MAC: 52:54:00: + last 3 UUID bytes
// (§2.3 naming contract).
func MACFor(instanceID string) (string, error) {
	hex := strings.ToLower(strings.ReplaceAll(instanceID, "-", ""))
	if len(hex) != 32 {
		return "", fmt.Errorf("vm_name %q is not a UUID", instanceID)
	}
	tail := hex[26:]
	return fmt.Sprintf("52:54:00:%s:%s:%s", tail[0:2], tail[2:4], tail[4:6]), nil
}
