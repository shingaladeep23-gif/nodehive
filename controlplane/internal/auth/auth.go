// Package auth implements the §2.1 auth table primitives: argon2id passwords
// (64 MB, t=3), prefixed bearer tokens hashed SHA-256 at rest, and UUIDv7 IDs.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	argonMemoryKiB = 64 * 1024
	argonTime      = 3
	argonThreads   = 1
	argonKeyLen    = 32
	MinPasswordLen = 10
)

// Token prefixes (§2.1; nh_device_ M4A-3; nh_gw_ orchestrator gateway).
const (
	PrefixAPIKey  = "nh_live_"
	PrefixEnroll  = "nh_enroll_"
	PrefixHost    = "nh_host_"
	PrefixDevice  = "nh_device_"
	PrefixGateway = "nh_gw_"
)

var ErrWeakPassword = errors.New("weak_password")

// HashPassword returns an encoded argon2id hash, or ErrWeakPassword below the floor.
func HashPassword(pw string) (string, error) {
	if len(pw) < MinPasswordLen {
		return "", ErrWeakPassword
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemoryKiB, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword reports whether pw matches the encoded hash.
func VerifyPassword(encoded, pw string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

const base62 = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"

// MintToken returns (plaintext, sha256hex). Plaintext is prefix + 32 bytes of
// entropy base62-encoded; it is returned exactly once and never stored.
func MintToken(prefix string) (plain, hashHex string) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic(err) // CSPRNG failure is unrecoverable
	}
	b := make([]byte, 43)
	for i := range b {
		b[i] = base62[int(raw[i%32])%62]
	}
	// Mix in more entropy for positions past 32 by re-reading.
	extra := make([]byte, len(b))
	if _, err := rand.Read(extra); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = base62[(int(raw[i%32])+int(extra[i]))%62]
	}
	plain = prefix + string(b)
	return plain, HashToken(plain)
}

// userCodeAlphabet excludes confusables (0/O, 1/I/L) — the code is typed by a
// human off another screen (M4A-3 device authorization).
const userCodeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

// NewUserCode returns an 8-char pairing code formatted XXXX-XXXX.
func NewUserCode() string {
	raw := make([]byte, 8)
	if _, err := rand.Read(raw); err != nil {
		panic(err) // CSPRNG failure is unrecoverable
	}
	b := make([]byte, 9)
	for i, r := range raw {
		pos := i
		if i >= 4 {
			pos = i + 1
		}
		b[pos] = userCodeAlphabet[int(r)%len(userCodeAlphabet)]
	}
	b[4] = '-'
	return string(b)
}

// HashToken is the at-rest form of any bearer token (SHA-256 hex).
func HashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// NewUUIDv7 returns an RFC 9562 UUIDv7 string (48-bit ms timestamp + random).
func NewUUIDv7() string {
	var b [16]byte
	ms := uint64(time.Now().UnixMilli())
	binary.BigEndian.PutUint64(b[:8], ms<<16)
	if _, err := rand.Read(b[6:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x70 // version 7
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
