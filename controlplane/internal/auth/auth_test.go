package auth

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPasswordHashVerify(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=1$") {
		t.Fatalf("unexpected encoding: %s", h)
	}
	if !VerifyPassword(h, "correct horse battery") {
		t.Fatal("verify must pass for the right password")
	}
	if VerifyPassword(h, "wrong password!") {
		t.Fatal("verify must fail for the wrong password")
	}
	if _, err := HashPassword("short"); err != ErrWeakPassword {
		t.Fatal("passwords under 10 chars must be weak_password (no composition rules)")
	}
	// Exactly 10 chars is acceptable.
	if _, err := HashPassword("aaaaaaaaaa"); err != nil {
		t.Fatal("10-char password must be accepted")
	}
}

func TestMintToken(t *testing.T) {
	plain, hash := MintToken(PrefixAPIKey)
	if !strings.HasPrefix(plain, "nh_live_") {
		t.Fatalf("prefix: %s", plain)
	}
	if len(plain) < len(PrefixAPIKey)+40 {
		t.Fatalf("token too short: %d", len(plain))
	}
	if HashToken(plain) != hash {
		t.Fatal("hash mismatch")
	}
	p2, h2 := MintToken(PrefixAPIKey)
	if p2 == plain || h2 == hash {
		t.Fatal("tokens must be unique")
	}
}

func TestNewUUIDv7(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		u := NewUUIDv7()
		if len(u) != 36 || u[14] != '7' {
			t.Fatalf("not a v7 uuid: %s", u)
		}
		if seen[u] {
			t.Fatalf("duplicate uuid: %s", u)
		}
		seen[u] = true
	}
}

// AUDIT-1 finding 5: POST /v1/auth/login skipped argon2 entirely for an unknown
// email (|| short-circuit), so an unregistered address answered in ~1 ms and a
// registered one in ~50-100 ms — a user-enumeration oracle. DummyVerify exists
// to burn the same work on the not-found path.
//
// Asserts the equalizer costs the same order of magnitude as a real verify, not
// a fixed wall-clock (CI timing is noisy).
func TestDummyVerifyCostsLikeARealVerify(t *testing.T) {
	h, err := HashPassword("a-very-long-password")
	if err != nil {
		t.Fatal(err)
	}
	// Warm the lazily-computed dummy hash so we time the verify, not the setup.
	DummyVerify("warmup-password")

	start := time.Now()
	VerifyPassword(h, "wrong-password-guess")
	real := time.Since(start)

	start = time.Now()
	DummyVerify("wrong-password-guess")
	dummy := time.Since(start)

	if dummy < real/4 {
		t.Fatalf("DummyVerify is too cheap to mask enumeration: dummy=%v real=%v", dummy, real)
	}
}

// The argon2 concurrency bound (finding 6) must not deadlock or corrupt results
// when more goroutines than argonMaxConcurrent hash at once.
func TestArgonSemaphoreIsSafeUnderConcurrency(t *testing.T) {
	h, err := HashPassword("a-very-long-password")
	if err != nil {
		t.Fatal(err)
	}
	const n = argonMaxConcurrent * 3
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			if !VerifyPassword(h, "a-very-long-password") {
				errs <- errors.New("correct password rejected under concurrency")
				return
			}
			if VerifyPassword(h, "the-wrong-password") {
				errs <- errors.New("wrong password accepted under concurrency")
				return
			}
			errs <- nil
		}()
	}
	for i := 0; i < n; i++ {
		select {
		case err := <-errs:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(60 * time.Second):
			t.Fatal("argon semaphore deadlocked")
		}
	}
}
