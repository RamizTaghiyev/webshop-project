package auth

import (
	"regexp"
	"strings"
	"testing"
)

func TestPasswordHashing(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(h, "correct horse battery") {
		t.Error("right password rejected")
	}
	if CheckPassword(h, "wrong password!!") {
		t.Error("wrong password accepted")
	}
	if CheckPassword("", "anything at all") {
		t.Error("empty hash accepted")
	}
	if CheckPassword("!", "anything at all") {
		t.Error("invalid hash accepted")
	}
}

func TestValidatePassword(t *testing.T) {
	for pw, want := range map[string]error{
		"short":                 ErrPasswordTooShort,
		"long enough pw":        nil,
		strings.Repeat("a", 72): nil,
		strings.Repeat("a", 73): ErrPasswordTooLong,
		"ääääääääää":            nil, // 10 runes, 20 bytes
	} {
		if got := ValidatePassword(pw); got != want {
			t.Errorf("ValidatePassword(%q) = %v, want %v", pw, got, want)
		}
	}
}

func TestTokens(t *testing.T) {
	a, _ := NewToken()
	b, _ := NewToken()
	if a == b || len(a) != 43 {
		t.Fatalf("tokens %q %q", a, b)
	}
	if h := HashToken(a); len(h) != 64 || h == HashToken(b) {
		t.Fatalf("hash %q", h)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(NewID()) {
		t.Fatal("bad uuid")
	}
}

func TestDownloadToken(t *testing.T) {
	a, b := []byte("secret-a"), []byte("secret-b")
	tok := DownloadToken(a, "grant-1")
	if tok != DownloadToken(a, "grant-1") {
		t.Fatal("same secret and grant gave different tokens")
	}
	if tok == DownloadToken(b, "grant-1") || tok == DownloadToken(a, "grant-2") {
		t.Fatal("token does not depend on both the secret and the grant id")
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`).MatchString(tok) {
		t.Fatalf("token %q is not 32 bytes of base64url", tok)
	}
}
