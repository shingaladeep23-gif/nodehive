//go:build windows

package wgwin

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

type fakeExeRunner struct {
	calls []string
	err   error
	out   string
}

func (f *fakeExeRunner) run(ctx context.Context, name string, args ...string) (string, string, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return f.out, "", f.err
}

func TestExeServiceInstallRejectsNameMismatch(t *testing.T) {
	s := &ExeService{ExePath: installPath}
	err := s.Install(context.Background(), "WireGuardTunnel$wg0", `C:\state\other.conf`)
	if err == nil {
		t.Fatal("a conf basename that won't produce the claimed service name must be rejected before shelling out")
	}
}

func TestExeServiceInstallReturnsErrNotInstalledWhenBinaryMissing(t *testing.T) {
	s := &ExeService{ExePath: `C:\definitely\not\here\wireguard.exe`}
	err := s.Install(context.Background(), "WireGuardTunnel$wg0", `C:\state\wg0.conf`)
	if !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("want ErrNotInstalled, got %v", err)
	}
}

func TestExeServiceUninstallStripsServicePrefix(t *testing.T) {
	f := &fakeExeRunner{}
	// ExePath left as the real default (installPath) so the os.Stat guard
	// would normally fire on a machine without WireGuard — override it to
	// something guaranteed present so we reach the Run call and can assert
	// on the args, not the presence check (that's the test above).
	//
	// WGWIN-6: Uninstall now verifies via a follow-up `sc.exe query` before
	// reporting success (fakeExeRunner returns "" for every call, which
	// verifyGone reads as "gone" — see TestExeServiceUninstall* below for
	// the retry-and-verify behavior itself), so two calls are now expected,
	// not one.
	s := &ExeService{Run: f.run, ExePath: os.Args[0]}
	if err := s.Uninstall(context.Background(), "WireGuardTunnel$wg0"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 2 || !strings.Contains(f.calls[0], "/uninstalltunnelservice wg0") {
		t.Fatalf("want /uninstalltunnelservice with the bare tunnel name (no WireGuardTunnel$ prefix) then a verification query, got: %v", f.calls)
	}
	if !strings.Contains(f.calls[1], "sc.exe query WireGuardTunnel$wg0") {
		t.Fatalf("want the second call to verify removal via sc.exe query, got: %v", f.calls)
	}
}

func TestExeServiceInstallPassesConfPathVerbatim(t *testing.T) {
	f := &fakeExeRunner{}
	s := &ExeService{Run: f.run, ExePath: os.Args[0]}
	if err := s.Install(context.Background(), "WireGuardTunnel$wg0", `C:\state\wg0.conf`); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || !strings.Contains(f.calls[0], `/installtunnelservice C:\state\wg0.conf`) {
		t.Fatalf("want /installtunnelservice with the conf path, got: %v", f.calls)
	}
}

// WGWIN-5: wg.exe (queried by LatestHandshake) sits beside wireguard.exe on
// a real install — wgExePath derives it from ExePath's directory rather
// than a second hardcoded constant, so an ExePath override (as every test
// here uses to dodge the os.Stat guard) must carry through.
func TestWgExePathDerivedFromExePathDirectory(t *testing.T) {
	s := &ExeService{ExePath: `C:\Program Files\WireGuard\wireguard.exe`}
	if got, want := s.wgExePath(), `C:\Program Files\WireGuard\wg.exe`; got != want {
		t.Fatalf("wgExePath() = %q, want %q", got, want)
	}
}

// LatestHandshake deliberately has no separate not-installed pre-check (see
// its doc) — a missing wg.exe surfaces as a plain exec error from Run, the
// same code path as any other Run failure. Covered by
// TestLatestHandshakeSurfacesRunErrorForMissingInterface below, which
// exercises exactly that "Run returns an error" shape.

// Real captured behaviour (ops/live/wgwin-live-2026-08-26.md rung 3): a
// missing tunnel interface makes wg.exe exit 1 with a real, specific error.
// LatestHandshake must surface that as a plain error, not swallow it or
// report a fabricated zero-handshake time — an error and "never handshaked"
// are different facts and Tick's caller (tunnel_windows.go) relies on
// telling them apart (an error leaves the monitor's existing state alone;
// a real zero-time observation resets it).
func TestLatestHandshakeSurfacesRunErrorForMissingInterface(t *testing.T) {
	wantErr := errors.New(`wg.exe: Unable to access interface: No such file or directory`)
	f := &fakeExeRunner{err: wantErr}
	s := &ExeService{Run: f.run, ExePath: os.Args[0]}
	_, err := s.LatestHandshake(context.Background(), "nhtest0")
	if err == nil || !errors.Is(err, wantErr) {
		t.Fatalf("want the run error surfaced, got %v", err)
	}
	if len(f.calls) != 1 || !strings.Contains(f.calls[0], "wg.exe show nhtest0 latest-handshakes") {
		t.Fatalf("want a 'wg.exe show <iface> latest-handshakes' call, got: %v", f.calls)
	}
}

// This exercises LatestHandshake's success path against a built fixture in
// wg(8)'s documented `show ... latest-handshakes` format — fast and
// deterministic, no elevation needed for routine `go test`. At the time
// this was written (WGWIN-5) that format had never been observed live; a
// later elevation window (WGWIN-4, ops/live/wgwin-live-2026-08-27-wgwin4.md)
// installed two real loopback tunnels and confirmed a genuine handshake
// line matches this exact shape, parsed correctly with no code changes.
// The fixture stays for speed; the format it encodes is now live-confirmed.
func TestLatestHandshakeParsesDocumentedSuccessFormat_NotLiveObserved(t *testing.T) {
	f := &fakeExeRunner{out: "gwpubkeybase64==\t1735689600"}
	s := &ExeService{Run: f.run, ExePath: os.Args[0]}
	got, err := s.LatestHandshake(context.Background(), "wg0")
	if err != nil {
		t.Fatalf("LatestHandshake: %v", err)
	}
	want := time.Unix(1735689600, 0)
	if !got.Equal(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestParseLatestHandshakesNeverIsZeroTime(t *testing.T) {
	for _, out := range []string{"", "gwpubkeybase64==\t0", "  \n  "} {
		if got := parseLatestHandshakes(out); !got.IsZero() {
			t.Errorf("parseLatestHandshakes(%q) = %v, want zero time", out, got)
		}
	}
}

func TestParseLatestHandshakesSkipsMalformedLinesAndTakesNewest(t *testing.T) {
	out := "not-a-valid-line\n" +
		"peerA==\t100\n" +
		"peerB==\tnot-a-number\n" +
		"peerC==\t300\n"
	got := parseLatestHandshakes(out)
	want := time.Unix(300, 0)
	if !got.Equal(want) {
		t.Fatalf("got %v, want %v (the newest valid handshake across peers)", got, want)
	}
}

// ---- WGWIN-6: Uninstall's retry-and-verify loop ----
//
// fakeUninstallRunner distinguishes "/uninstalltunnelservice" calls from
// "sc.exe query" calls and can answer the query differently across
// attempts, so these tests exercise the actual convergence/failure
// behavior rather than a single canned response. Output text mirrors what
// was actually captured live (ops/live/wgwin-live-2026-08-2{6,7}*.md):
// `sc.exe query` echoes "SERVICE_NAME:" back (exit 0) when a service
// exists, and fails with an "1060 ... does not exist" message in its
// stdout (not stderr — matches run.Exec's shape) when it doesn't.
type fakeUninstallRunner struct {
	calls []string

	uninstallErr error // returned by every /uninstalltunnelservice call

	goneAfterQueries int  // sc.exe query reports "present" for query calls 1..goneAfterQueries, "gone" after
	neverGone        bool // sc.exe query always reports "present"
	ambiguousFailure bool // sc.exe query fails without a recognizable "not found" message

	queryCount int
}

func (f *fakeUninstallRunner) run(ctx context.Context, name string, args ...string) (string, string, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if name != "sc.exe" {
		return "", "", f.uninstallErr
	}
	f.queryCount++
	if f.ambiguousFailure {
		return "", "", errors.New("sc.exe: access is denied")
	}
	if f.neverGone || f.queryCount <= f.goneAfterQueries {
		return "SERVICE_NAME: WireGuardTunnel$x \nSTATE: 4 RUNNING", "", nil
	}
	return "[SC] EnumQueryServicesStatus:OpenService FAILED 1060:\n\nThe specified service does not exist as an installed service.",
		"", errors.New("exit status 1")
}

func TestExeServiceUninstallSucceedsImmediatelyWhenVerifiedGone(t *testing.T) {
	f := &fakeUninstallRunner{goneAfterQueries: 0} // gone from the very first query
	s := &ExeService{Run: f.run, ExePath: os.Args[0], VerifyDelay: time.Millisecond}
	if err := s.Uninstall(context.Background(), "WireGuardTunnel$wg0"); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if len(f.calls) != 2 {
		t.Fatalf("want exactly one uninstall call + one verify query when already gone, got %d calls: %v", len(f.calls), f.calls)
	}
}

func TestExeServiceUninstallRetriesUntilVerifiedGone(t *testing.T) {
	// LIVE-OBSERVED SHAPE (ops/live/wgwin-live-2026-08-27-wgwin4.md): the
	// first verify query after uninstall reported the service still
	// present; the second attempt's uninstall call itself errored
	// ("service does not exist" — already gone by then) and the follow-up
	// query confirmed it. This fixture reproduces that exact shape: two
	// queries report "present", the third reports "gone".
	f := &fakeUninstallRunner{goneAfterQueries: 2}
	s := &ExeService{Run: f.run, ExePath: os.Args[0], VerifyRetries: 5, VerifyDelay: time.Millisecond}
	if err := s.Uninstall(context.Background(), "WireGuardTunnel$wg0"); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if f.queryCount != 3 {
		t.Fatalf("want 3 verify queries (2 'present' + 1 'gone'), got %d", f.queryCount)
	}
	if len(f.calls) != 6 { // 3 attempts x (uninstall + query)
		t.Fatalf("want 3 uninstall+query pairs, got %d calls: %v", len(f.calls), f.calls)
	}
}

// The core WGWIN-6 requirement: if the service genuinely never goes away,
// Uninstall must return a REAL error, not the silent success the live run
// caught (`err == nil` while the service stayed RUNNING). This is the one
// behavior this whole card exists to guarantee — do not let a future edit
// weaken it back to trusting the bare command result.
func TestExeServiceUninstallReturnsRealErrorWhenNeverVerifiedGone(t *testing.T) {
	f := &fakeUninstallRunner{neverGone: true}
	s := &ExeService{Run: f.run, ExePath: os.Args[0], VerifyRetries: 3, VerifyDelay: time.Millisecond}
	err := s.Uninstall(context.Background(), "WireGuardTunnel$wg0")
	if err == nil {
		t.Fatal("a service that never verifies as gone must return a real error, not silent success")
	}
	if !strings.Contains(err.Error(), "WireGuardTunnel$wg0") || !strings.Contains(err.Error(), "3 attempts") {
		t.Fatalf("error should name the service and the attempt count, got: %v", err)
	}
	if f.queryCount != 3 {
		t.Fatalf("want exactly VerifyRetries (3) verify attempts, got %d", f.queryCount)
	}
}

// An ambiguous sc.exe failure (not a recognizable "doesn't exist" message)
// must never be read as "gone" — that would be reporting success on a
// genuinely unknown state, the same shape of lie WGWIN-6 exists to close.
func TestExeServiceUninstallDoesNotTreatAmbiguousVerifyFailureAsSuccess(t *testing.T) {
	f := &fakeUninstallRunner{ambiguousFailure: true}
	s := &ExeService{Run: f.run, ExePath: os.Args[0], VerifyRetries: 2, VerifyDelay: time.Millisecond}
	err := s.Uninstall(context.Background(), "WireGuardTunnel$wg0")
	if err == nil {
		t.Fatal("an unverifiable sc.exe query result must not be reported as a successful uninstall")
	}
}

func TestVerifyGoneDistinguishesPresentGoneAndUnknown(t *testing.T) {
	present := &fakeUninstallRunner{neverGone: true}
	s := &ExeService{Run: present.run}
	if gone, verified := s.verifyGone(context.Background(), "WireGuardTunnel$wg0"); gone || !verified {
		t.Fatalf("present case: got gone=%v verified=%v, want gone=false verified=true", gone, verified)
	}

	goneRunner := &fakeUninstallRunner{goneAfterQueries: 0}
	s = &ExeService{Run: goneRunner.run}
	if gone, verified := s.verifyGone(context.Background(), "WireGuardTunnel$wg0"); !gone || !verified {
		t.Fatalf("gone case: got gone=%v verified=%v, want gone=true verified=true", gone, verified)
	}

	ambiguous := &fakeUninstallRunner{ambiguousFailure: true}
	s = &ExeService{Run: ambiguous.run}
	if gone, verified := s.verifyGone(context.Background(), "WireGuardTunnel$wg0"); gone || verified {
		t.Fatalf("ambiguous case: got gone=%v verified=%v, want gone=false verified=false (unknown, not a confirmed answer either way)", gone, verified)
	}
}
