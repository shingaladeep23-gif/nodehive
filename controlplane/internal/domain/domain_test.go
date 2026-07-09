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
