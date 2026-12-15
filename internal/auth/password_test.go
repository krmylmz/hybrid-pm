package auth

import (
	"errors"
	"strings"
	"testing"
)

var cheap = Params{Memory: 1024, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}

func TestHashAndVerify(t *testing.T) {
	h, err := HashPassword("correct horse battery", cheap)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=1024,t=1,p=1$") {
		t.Fatalf("unexpected encoding %q", h)
	}
	h2, _ := HashPassword("correct horse battery", cheap)
	if h == h2 {
		t.Fatal("same salt used twice")
	}
	rehash, err := VerifyPassword("correct horse battery", h, cheap)
	if err != nil || rehash {
		t.Fatalf("verify: rehash=%v err=%v", rehash, err)
	}
	if _, err := VerifyPassword("wrong horse battery", h, cheap); !errors.Is(err, ErrPasswordWrong) {
		t.Fatalf("wrong password: %v", err)
	}
	stronger := cheap
	stronger.Time = 2
	if rehash, err := VerifyPassword("correct horse battery", h, stronger); err != nil || !rehash {
		t.Fatalf("params changed: rehash=%v err=%v", rehash, err)
	}
}

func TestVerifyRejectsBadHashes(t *testing.T) {
	for _, h := range []string{
		"",
		"plain",
		"$argon2i$v=19$m=1024,t=1,p=1$c2FsdA$a2V5",
		"$argon2id$v=18$m=1024,t=1,p=1$c2FsdA$a2V5",
		"$argon2id$v=19$m=99999999,t=1,p=1$c2FsdA$a2V5", // absurd memory
		"$argon2id$v=19$m=1024,t=1,p=1$!!$a2V5",
	} {
		if _, err := VerifyPassword("x", h, cheap); !errors.Is(err, ErrInvalidHash) {
			t.Errorf("%q: got %v, want ErrInvalidHash", h, err)
		}
	}
}

func TestPasswordPolicy(t *testing.T) {
	if CheckPasswordPolicy("short") == nil {
		t.Error("short password accepted")
	}
	if CheckPasswordPolicy(strings.Repeat("a", MaxPasswordLen+1)) == nil {
		t.Error("overlong password accepted")
	}
	if err := CheckPasswordPolicy("ten chars!"); err != nil {
		t.Errorf("10-char password refused: %v", err)
	}
}

func TestParseToken(t *testing.T) {
	good := "11111111-1111-1111-1111-111111111111.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if _, s, ok := parseToken(good); !ok || len(s) != 32 {
		t.Fatalf("good token refused")
	}
	for _, tok := range []string{
		"", "abc", "11111111-1111-1111-1111-111111111111",
		"not-a-uuid.AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"11111111-1111-1111-1111-111111111111.short",
		"11111111-1111-1111-1111-111111111111.AAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	} {
		if _, _, ok := parseToken(tok); ok {
			t.Errorf("%q accepted", tok)
		}
	}
}

func TestNewUUID(t *testing.T) {
	id, err := newUUID()
	if err != nil || !IsUUID(id) || id[14] != '4' {
		t.Fatalf("bad uuid %q (%v)", id, err)
	}
}
