package db

// Hand-written helpers next to the sqlc output (sqlc only rewrites its own *.sql.go files).

import (
	"context"
	"database/sql"
)

// InTx runs fn in a transaction on conn, committing if it returns nil.
func InTx(ctx context.Context, conn *sql.DB, fn func(q *Queries) error) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(New(tx)); err != nil {
		return err
	}
	return tx.Commit()
}
