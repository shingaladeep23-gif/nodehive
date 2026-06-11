package auth

import (
	"strings"
	"testing"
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
