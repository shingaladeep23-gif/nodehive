// Package domain holds the consolidated state machines (§4), the H8 SSH-key
// guard, and the host_reachable derivation (R-17) as pure, unit-testable code.
package domain

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"strings"
	"time"
)

// Instance states (§4.1, locked).
const (
	StateRequested    = "REQUESTED"
	StateScheduled    = "SCHEDULED"
	StateProvisioning = "PROVISIONING"
	StateRunning      = "RUNNING"
	StateDeleting     = "DELETING"
	StateDestroyed    = "DESTROYED"
	StateFailed       = "FAILED"
)

// Host states (§4.2).
const (
	HostEnrolling = "ENROLLING"
	HostOnline    = "ONLINE"
	HostOffline   = "OFFLINE"
	HostDraining  = "DRAINING"
	HostRetired   = "RETIRED"
)

// Command lifecycle (§4.3).
const (
	CmdPending = "PENDING"
	CmdAcked   = "ACKED"
	CmdDone    = "DONE"
	CmdFailed  = "FAILED"

	CmdCreateVM = "CREATE_VM"
	CmdDeleteVM = "DELETE_VM"
	CmdRebootVM = "REBOOT_VM"
)

// MaxAttempts per command type (R-14).
func MaxAttempts(cmdType string) int {
	switch cmdType {
	case CmdCreateVM:
		return 3
	case CmdDeleteVM:
		return 5
	case CmdRebootVM:
		return 3
	}
	return 1
}

// instanceTransitions encodes the legal §4.1 edges (validation layer; side
// effects are executed by store transactions).
var instanceTransitions = map[string][]string{
	StateRequested:    {StateScheduled, StateFailed, StateDestroyed},
	StateScheduled:    {StateProvisioning, StateRequested, StateDestroyed, StateFailed},
	StateProvisioning: {StateRunning, StateRequested, StateFailed, StateDeleting, StateDestroyed},
	// RUNNING -> REQUESTED is the resume re-place (Track S #4): host lost with a
	// live VM, instance re-enters placement under the PlaceResume constraint.
	StateRunning:   {StateDeleting, StateFailed, StateRequested},
	StateDeleting:  {StateDestroyed, StateFailed},
	StateDestroyed: {},
	StateFailed:    {StateDestroyed},
}

// CanTransition reports whether from -> to is a legal §4.1 edge.
func CanTransition(from, to string) bool {
	for _, t := range instanceTransitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// hostTransitions encodes the admin-PATCHable §4.2 edges.
var hostPatchTransitions = map[string][]string{
	HostOnline:   {HostDraining},
	HostOffline:  {HostDraining},
	HostDraining: {HostOnline, HostRetired},
}

// CanPatchHost reports whether an admin PATCH from -> to is legal (§4.2).
func CanPatchHost(from, to string) bool {
	for _, t := range hostPatchTransitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// SSHKeyRegex is the H8 guard: the customer SSH key is the ONLY guest-influenced
// string; single line, strict shape, enforced at API AND agent (§2.6).
var SSHKeyRegex = regexp.MustCompile(`^(ssh-ed25519|ssh-rsa|ecdsa-sha2-[a-z0-9-]+) [A-Za-z0-9+/=]+( [^\r\n]*)?$`)

// ValidSSHKey applies H8: regex match, single line, no private-key paste.
func ValidSSHKey(s string) bool {
	if strings.ContainsAny(s, "\r\n") {
		return false
	}
	if strings.Contains(s, "PRIVATE KEY") {
		return false
	}
	return SSHKeyRegex.MatchString(s)
}

// SSHKeyFingerprint returns the OpenSSH-style SHA256 fingerprint of a public key.
func SSHKeyFingerprint(publicKey string) (string, bool) {
	fields := strings.Fields(publicKey)
	if len(fields) < 2 {
		return "", false
	}
	blob, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		return "", false
	}
	sum := sha256.Sum256(blob)
	return "SHA256:" + strings.TrimRight(base64.StdEncoding.EncodeToString(sum[:]), "="), true
}

// HostReachable implements R-17: heartbeat fresh AND wg handshake < 300 s.
// Control path (HTTPS) and data path (WireGuard) must BOTH be healthy.
func HostReachable(lastHeartbeat *time.Time, wgHandshakeAgeS *int, now time.Time) bool {
	if lastHeartbeat == nil || wgHandshakeAgeS == nil {
		return false
	}
	return now.Sub(*lastHeartbeat) <= 60*time.Second && *wgHandshakeAgeS < 300
}

// ValidInstanceName enforces the create-form name rule (<=63, dns-label-ish).
var instanceNameRe = regexp.MustCompile(`^[a-z0-9-]{0,63}$`)

func ValidInstanceName(s string) bool { return instanceNameRe.MatchString(s) }
