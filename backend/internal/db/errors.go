package db

import (
	"errors"

	"github.com/go-sql-driver/mysql"
)

// MySQL error numbers the API maps to HTTP responses.
const (
	ErrDuplicateKey    = 1062 // unique key violation
	ErrRowReferenced   = 1451 // delete/update blocked by a foreign key
	ErrNoReferencedRow = 1452 // foreign key points at a missing row
	ErrCheckConstraint = 3819 // CHECK constraint violated
)

// MySQLErrorNumber returns the MySQL error number in err's chain, or 0.
func MySQLErrorNumber(err error) uint16 {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number
	}
	return 0
}

// IsDuplicateKey reports a unique-key violation.
func IsDuplicateKey(err error) bool { return MySQLErrorNumber(err) == ErrDuplicateKey }
