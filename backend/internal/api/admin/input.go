package admin

// Request-body helpers for the admin PATCH/POST endpoints.

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
)

// opt is a JSON field that tells "absent" apart from "null" and a value, for PATCH
// bodies: Set is false when the key is missing, Null is true for an explicit null.
type opt[T any] struct {
	Set  bool
	Null bool
	V    T
}

func (o *opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if bytes.Equal(b, []byte("null")) {
		o.Null = true
		return nil
	}
	return json.Unmarshal(b, &o.V)
}

var slugRe = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// slugify turns a name into a URL slug: "Low-poly Tree Pack!" -> "low-poly-tree-pack".
// Non-ASCII characters act as separators; give an explicit slug for such names.
func slugify(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// requiredText trims s and checks 1..max characters.
func requiredText(field, s string, max int) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", httpx.Invalid("%s is required", field)
	}
	if len([]rune(s)) > max {
		return "", httpx.Invalid("%s must be at most %d characters", field, max)
	}
	return s, nil
}

// optionalText: absent keeps cur, null or "" clears, otherwise trimmed and length-checked.
func optionalText(field string, o opt[string], cur sql.NullString, max int) (sql.NullString, error) {
	if !o.Set {
		return cur, nil
	}
	s := strings.TrimSpace(o.V)
	if o.Null || s == "" {
		return sql.NullString{}, nil
	}
	if len([]rune(s)) > max {
		return cur, httpx.Invalid("%s must be at most %d characters", field, max)
	}
	return sql.NullString{String: s, Valid: true}, nil
}

// resolveSlug validates an explicit slug, or derives one from name when none is given.
func resolveSlug(o opt[string], cur, name string, max int) (string, error) {
	slug := cur
	if o.Set && !o.Null {
		slug = strings.TrimSpace(o.V)
	}
	if slug == "" {
		slug = slugify(name)
	}
	if !slugRe.MatchString(slug) || len(slug) > max {
		return "", httpx.Invalid("slug must be lowercase letters, digits and single dashes (max %d)", max)
	}
	return slug, nil
}

// setFields lists which JSON keys of a PATCH body were present, for the audit log.
func setFields(fields map[string]bool) []string {
	out := []string{}
	for k, set := range fields {
		if set {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
