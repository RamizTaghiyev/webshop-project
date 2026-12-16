package auth

import (
	"errors"
	"net/mail"
	"regexp"
	"strings"
)

const (
	RoleAdmin      = "ADMIN"
	RoleSuperadmin = "SUPERADMIN"

	StatusActive   = "ACTIVE"
	StatusDisabled = "DISABLED"
)

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,50}$`)

// ValidateUsername allows 3-50 letters, digits, '_', '.' and '-'.
func ValidateUsername(u string) error {
	if !usernameRe.MatchString(u) {
		return errors.New("username must be 3-50 characters: letters, digits, _ . -")
	}
	return nil
}

// ParseEmail checks that e is a bare address like "buyer@example.com" (no display
// name, a dot in the domain) and returns it trimmed, case kept.
func ParseEmail(e string) (string, error) {
	e = strings.TrimSpace(e)
	if e == "" {
		return "", errors.New("email is required")
	}
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e || len(e) > 255 || !strings.Contains(e[strings.LastIndex(e, "@"):], ".") {
		return "", errors.New("email is not a valid address")
	}
	return e, nil
}

// NormalizeEmail is ParseEmail plus lower-casing, for admin accounts (logins match case-insensitively).
func NormalizeEmail(e string) (string, error) {
	e, err := ParseEmail(e)
	return strings.ToLower(e), err
}

func ValidRole(r string) bool { return r == RoleAdmin || r == RoleSuperadmin }

func ValidStatus(s string) bool { return s == StatusActive || s == StatusDisabled }
