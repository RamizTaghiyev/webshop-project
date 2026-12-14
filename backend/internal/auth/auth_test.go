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
