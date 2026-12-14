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

// NormalizeEmail checks that e is a bare address (no display name) and lower-cases it.
func NormalizeEmail(e string) (string, error) {
	e = strings.TrimSpace(e)
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e || len(e) > 255 {
		return "", errors.New("email is not a valid address")
	}
	return strings.ToLower(e), nil
}

func ValidRole(r string) bool { return r == RoleAdmin || r == RoleSuperadmin }

func ValidStatus(s string) bool { return s == StatusActive || s == StatusDisabled }
