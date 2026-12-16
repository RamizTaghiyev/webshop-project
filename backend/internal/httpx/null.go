package httpx

import (
	"database/sql"
	"time"
)

// Null* turn nullable database values into pointers, which encode as JSON null.

func NullString(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

func NullInt32(v sql.NullInt32) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

func NullTime(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	return &v.Time
}
