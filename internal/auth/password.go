// Package auth holds password hashing (Argon2id), session tokens and the
// session/user store (FR-101, FR-104, FR-106).
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Params are Argon2id cost parameters. Hashes store their own parameters,
// so raising the defaults later does not break existing passwords.
type Params struct {
	Memory  uint32 // KiB
	Time    uint32
	Threads uint8
	KeyLen  uint32
	SaltLen uint32
}

// DefaultParams follow the RFC 9106 second recommended option (64 MiB, t=3, p=4).
var DefaultParams = Params{Memory: 64 * 1024, Time: 3, Threads: 4, KeyLen: 32, SaltLen: 16}

// Password length limits. The upper bound caps hashing cost per request.
const (
	MinPasswordLen = 10
	MaxPasswordLen = 256
)

var (
	ErrWeakPassword  = fmt.Errorf("auth: password must be %d to %d characters", MinPasswordLen, MaxPasswordLen)
	ErrInvalidHash   = errors.New("auth: invalid password hash")
	ErrPasswordWrong = errors.New("auth: password does not match")
)

// CheckPasswordPolicy validates a new password. Length only (NIST SP 800-63B):
// no composition rules.
func CheckPasswordPolicy(pw string) error {
	n := utf8.RuneCountInString(pw)
	if n < MinPasswordLen || len(pw) > MaxPasswordLen {
		return ErrWeakPassword
	}
	return nil
}

// HashPassword returns an Argon2id hash in PHC string format:
// $argon2id$v=19$m=65536,t=3,p=4$<salt>$<key>
func HashPassword(pw string, p Params) (string, error) {
	salt := make([]byte, p.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(pw), salt, p.Time, p.Memory, p.Threads, p.KeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, p.Memory, p.Time, p.Threads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword checks pw against a PHC-encoded Argon2id hash in constant time.
// needsRehash is true when the hash was made with parameters other than want.
func VerifyPassword(pw, encoded string, want Params) (needsRehash bool, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, ErrInvalidHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, ErrInvalidHash
	}
	var p Params
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &p.Memory, &p.Time, &p.Threads); err != nil {
		return false, ErrInvalidHash
	}
	// Refuse absurd costs from a tampered row rather than allocate them.
	if p.Memory == 0 || p.Memory > 1<<21 || p.Time == 0 || p.Time > 20 || p.Threads == 0 {
		return false, ErrInvalidHash
	}
	b64 := base64.RawStdEncoding
	salt, err := b64.DecodeString(parts[4])
	if err != nil {
		return false, ErrInvalidHash
	}
	key, err := b64.DecodeString(parts[5])
	if err != nil || len(key) == 0 || len(key) > 128 {
		return false, ErrInvalidHash
	}
	got := argon2.IDKey([]byte(pw), salt, p.Time, p.Memory, p.Threads, uint32(len(key)))
	if subtle.ConstantTimeCompare(got, key) != 1 {
		return false, ErrPasswordWrong
	}
	p.KeyLen, p.SaltLen = uint32(len(key)), uint32(len(salt))
	return p != want, nil
}
