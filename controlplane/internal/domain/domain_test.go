package domain

import (
	"testing"
	"time"
)

// H8 corpus per qa-lead fixtures: valid + invalid SSH keys.
func TestValidSSHKey(t *testing.T) {
	valid := []string{
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB8Io0Mb6Bw9MEXAMPLEKEYDATAfakefakefake",
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB8Io0Mb6Bw9MEXAMPLEKEYDATAfakefakefake user@laptop",
		"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABgQDfakefakefakefake+fake/fake= comment with spaces",
		"ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTZmYWtl",
	}
	for _, k := range valid {
		if !ValidSSHKey(k) {
			t.Errorf("expected valid: %q", k)
		}
	}
	invalid := []string{
		"",
		"ssh-ed25519",                          // no blob
		"ssh-dss AAAAB3NzaC1kYzM=",             // unsupported type
		"AAAAC3NzaC1lZDI1NTE5AAAAIB8Io0Mb6Bw9", // bare base64
		"ssh-ed25519 AAAA\nssh-ed25519 BBBB",   // multiline
		"-----BEGIN OPENSSH PRIVATE KEY-----",  // private-key paste
		"ssh-ed25519 AAAA!",                    // illegal blob chars
		"#cloud-config\nssh-ed25519 AAAA",
	}
	for _, k := range invalid {
		if ValidSSHKey(k) {
			t.Errorf("expected invalid: %q", k)
		}
	}
}

func TestSSHKeyFingerprint(t *testing.T) {
	fp, ok := SSHKeyFingerprint("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB8Io0Mb6Bw9 me@host")
	if !ok || len(fp) < 10 || fp[:7] != "SHA256:" {
		t.Fatalf("bad fingerprint %q ok=%v", fp, ok)
	}
	fp2, _ := SSHKeyFingerprint("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIB8Io0Mb6Bw9 other-comment")
	if fp != fp2 {
		t.Fatal("fingerprint must ignore the comment")
	}
}

// Every §4.1 row's legality (side effects are integration-tested).
func TestInstanceTransitions(t *testing.T) {
	allowed := [][2]string{
		{StateRequested, StateScheduled}, {StateRequested, StateFailed}, {StateRequested, StateDestroyed},
		{StateScheduled, StateProvisioning}, {StateScheduled, StateRequested},
		{StateProvisioning, StateRunning}, {StateProvisioning, StateRequested}, {StateProvisioning, StateFailed},
		{StateProvisioning, StateDeleting}, // delete_requested + CREATE DONE
		{StateRunning, StateDeleting}, {StateRunning, StateFailed},
		{StateRunning, StateRequested}, // Track S #4 resume re-place (host loss)
		{StateDeleting, StateDestroyed}, {StateDeleting, StateFailed},
		{StateFailed, StateDestroyed},
	}
	for _, tr := range allowed {
		if !CanTransition(tr[0], tr[1]) {
			t.Errorf("expected legal: %s -> %s", tr[0], tr[1])
		}
	}
	forbidden := [][2]string{
		{StateDestroyed, StateRequested}, {StateDestroyed, StateRunning},
		{StateRunning, StateScheduled},
		{StateDeleting, StateRunning}, {StateFailed, StateRunning},
	}
	for _, tr := range forbidden {
		if CanTransition(tr[0], tr[1]) {
			t.Errorf("expected illegal: %s -> %s", tr[0], tr[1])
		}
	}
}

func TestHostPatchTransitions(t *testing.T) {
	if !CanPatchHost(HostDraining, HostOnline) || !CanPatchHost(HostDraining, HostRetired) ||
		!CanPatchHost(HostOnline, HostDraining) || !CanPatchHost(HostOffline, HostDraining) {
		t.Fatal("expected legal admin PATCHes rejected")
	}
	if CanPatchHost(HostEnrolling, HostOnline) || CanPatchHost(HostOnline, HostRetired) ||
		CanPatchHost(HostRetired, HostOnline) || CanPatchHost(HostOffline, HostOnline) {
		t.Fatal("illegal admin PATCH allowed (ONLINE comes only via heartbeat or gate'd DRAINING PATCH)")
	}
}

// R-17: heartbeat fresh AND wg handshake < 300 — BOTH paths healthy.
func TestHostReachable(t *testing.T) {
	now := time.Now()
	fresh := now.Add(-10 * time.Second)
	stale := now.Add(-90 * time.Second)
	ok, bad := 100, 400
	if !HostReachable(&fresh, &ok, now) {
		t.Fatal("fresh+ok must be reachable")
	}
	if HostReachable(&stale, &ok, now) {
		t.Fatal("stale heartbeat must be unreachable")
	}
	if HostReachable(&fresh, &bad, now) {
		t.Fatal("dead tunnel must be unreachable even with fresh heartbeats (split-brain)")
	}
	if HostReachable(nil, &ok, now) || HostReachable(&fresh, nil, now) {
		t.Fatal("missing data must be unreachable")
	}
}

// Availability windows (HOST-3): NULL/empty = always on; explicit windows gate
// by weekday + clock (UTC); malformed fails safe to available.
func TestAvailableAt(t *testing.T) {
	// Wednesday 2026-06-03 21:30 UTC (Weekday 3).
	wed2130 := time.Date(2026, 6, 3, 21, 30, 0, 0, time.UTC)
	wed0900 := time.Date(2026, 6, 3, 9, 0, 0, 0, time.UTC)

	if !AvailableAt(nil, wed2130) || !AvailableAt([]byte("null"), wed2130) {
		t.Fatal("NULL/null availability must be always-on")
	}
	// Explicit empty = paused.
	if AvailableAt([]byte(`{"windows":[]}`), wed2130) {
		t.Fatal("empty windows must mean paused")
	}
	// Window Wed 20:00-23:59 covers 21:30 but not 09:00.
	night := []byte(`{"windows":[{"dow":3,"start":"20:00","end":"23:59"}]}`)
	if !AvailableAt(night, wed2130) {
		t.Fatal("21:30 must be inside the 20:00-23:59 window")
	}
	if AvailableAt(night, wed0900) {
		t.Fatal("09:00 must be outside the window")
	}
	// Wrong weekday (Thursday) → closed.
	thu2130 := wed2130.AddDate(0, 0, 1)
	if AvailableAt(night, thu2130) {
		t.Fatal("a Wed-only window must not open on Thursday")
	}
	// Malformed → fail safe to available.
	if !AvailableAt([]byte(`{"windows":`), wed2130) {
		t.Fatal("malformed availability must fail safe to available")
	}
}

func TestValidAvailability(t *testing.T) {
	good := [][]byte{
		nil, []byte("null"), []byte(`{"windows":[]}`),
		[]byte(`{"windows":[{"dow":0,"start":"00:00","end":"23:59"}]}`),
	}
	for _, g := range good {
		if !ValidAvailability(g) {
			t.Fatalf("should be valid: %s", g)
		}
	}
	bad := [][]byte{
		[]byte(`{"windows":[{"dow":7,"start":"01:00","end":"02:00"}]}`), // dow out of range
		[]byte(`{"windows":[{"dow":1,"start":"05:00","end":"05:00"}]}`), // end<=start
		[]byte(`{"windows":[{"dow":1,"start":"5:00","end":"6:00"}]}`),   // bad HH:MM
		[]byte(`{not json`),
	}
	for _, b := range bad {
		if ValidAvailability(b) {
			t.Fatalf("should be invalid: %s", b)
		}
	}
}
