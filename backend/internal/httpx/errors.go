package httpx

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-sql-driver/mysql"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
)

// Error is a refusal with its HTTP status. Handlers return it from inside
// transactions and validation code; WriteErr turns it into the response.
type Error struct {
	Status int
	Msg    string
}

func (e Error) Error() string { return e.Msg }

// NewError returns an Error with the given status and message.
func NewError(status int, msg string) error { return Error{Status: status, Msg: msg} }

// Invalid is a validation error (400).
func Invalid(format string, a ...any) error {
	return NewError(http.StatusBadRequest, fmt.Sprintf(format, a...))
}

// Conflict is a business-rule refusal (409).
func Conflict(format string, a ...any) error {
	return NewError(http.StatusConflict, fmt.Sprintf(format, a...))
}

// WriteErr maps an error to a response: an Error keeps its status, a missing row
// is 404, a duplicate key or a still-referenced row is 409, an unknown reference
// or a CHECK violation is 400; anything else is logged as a 500.
func WriteErr(w http.ResponseWriter, what string, err error) {
	var he Error
	var me *mysql.MySQLError
	switch {
	case errors.As(err, &he):
		WriteError(w, he.Status, he.Msg)
	case errors.Is(err, sql.ErrNoRows):
		NotFound(w)
	case errors.As(err, &me) && me.Number == db.ErrDuplicateKey:
		WriteError(w, http.StatusConflict, "already in use: "+duplicateKey(me.Message))
	case errors.As(err, &me) && me.Number == db.ErrRowReferenced:
		WriteError(w, http.StatusConflict, "still in use; remove what references it first")
	case errors.As(err, &me) && me.Number == db.ErrNoReferencedRow:
		BadRequest(w, "references an unknown "+foreignKeyTarget(me.Message))
	case errors.As(err, &me) && me.Number == db.ErrCheckConstraint:
		BadRequest(w, "value out of range ("+me.Message+")")
	default:
		ServerError(w, what, err)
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
