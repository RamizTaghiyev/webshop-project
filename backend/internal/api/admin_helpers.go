package api

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/go-sql-driver/mysql"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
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

// fieldError is a validation error that becomes a 400.
type fieldError struct{ msg string }

func (e fieldError) Error() string { return e.msg }

func invalid(format string, a ...any) error { return fieldError{fmt.Sprintf(format, a...)} }

// conflictError is a business-rule refusal that becomes a 409.
type conflictError struct{ msg string }

func (e conflictError) Error() string { return e.msg }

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
		return "", invalid("%s is required", field)
	}
	if len([]rune(s)) > max {
		return "", invalid("%s must be at most %d characters", field, max)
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
		return cur, invalid("%s must be at most %d characters", field, max)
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
		return "", invalid("slug must be lowercase letters, digits and single dashes (max %d)", max)
	}
	return slug, nil
}

// writeDBError maps common errors to responses: validation → 400, business rule → 409,
// missing row → 404, duplicate key → 409, row still referenced → 409, unknown reference → 400.
func writeDBError(w http.ResponseWriter, what string, err error) {
	var fe fieldError
	var ce conflictError
	var me *mysql.MySQLError
	switch {
	case errors.As(err, &fe):
		badRequest(w, fe.msg)
	case errors.As(err, &ce):
		writeError(w, http.StatusConflict, ce.msg)
	case errors.Is(err, sql.ErrNoRows):
		notFound(w)
	case errors.As(err, &me) && me.Number == 1062:
		writeError(w, http.StatusConflict, "already in use: "+duplicateKey(me.Message))
	case errors.As(err, &me) && me.Number == 1451:
		writeError(w, http.StatusConflict, "still in use; remove what references it first")
	case errors.As(err, &me) && me.Number == 1452:
		badRequest(w, "references an unknown "+foreignKeyTarget(me.Message))
	case errors.As(err, &me) && me.Number == 3819:
		badRequest(w, "value out of range ("+me.Message+")")
	default:
		serverError(w, what, err)
	}
}

// duplicateKey pulls the key name out of "Duplicate entry 'x' for key 'products.slug'".
func duplicateKey(msg string) string {
	if i := strings.LastIndex(msg, "for key '"); i >= 0 {
		k := strings.TrimSuffix(msg[i+len("for key '"):], "'")
		if j := strings.LastIndex(k, "."); j >= 0 {
			k = k[j+1:]
		}
		return k
	}
	return "unique value"
}

// foreignKeyTarget pulls the referenced table out of a 1452 message.
func foreignKeyTarget(msg string) string {
	if i := strings.Index(msg, "REFERENCES `"); i >= 0 {
		rest := msg[i+len("REFERENCES `"):]
		if j := strings.Index(rest, "`"); j >= 0 {
			return strings.TrimSuffix(rest[:j], "s") + " id"
		}
	}
	return "id"
}

// uniqueIDs drops duplicates and empty strings, keeping order.
func uniqueIDs(ids []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// me returns the signed-in admin's id (inside requireAdmin).
func me(r *http.Request) string { return sessionFrom(r.Context()).Admin.ID }

// auditTx writes the audit row inside the current transaction.
func (s *Server) auditTx(r *http.Request, q *db.Queries, action, entityType, entityID string, details map[string]any) error {
	return s.audit(r.Context(), q, me(r), action, entityType, entityID, details)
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
