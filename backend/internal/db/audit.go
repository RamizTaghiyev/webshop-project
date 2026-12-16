package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
)

// Audit writes one audit_logs row through q (use the transaction's Queries so the
// row commits with the change). adminID "" means no admin (e.g. the CLI); details may be nil.
func Audit(ctx context.Context, q *Queries, adminID, action, entityType, entityID string, details map[string]any) error {
	var raw json.RawMessage
	if details != nil {
		b, err := json.Marshal(details)
		if err != nil {
			return err
		}
		raw = b
	}
	err := q.InsertAuditLog(ctx, InsertAuditLogParams{
		ID:         auth.NewID(),
		AdminID:    sql.NullString{String: adminID, Valid: adminID != ""},
		Action:     action,
		EntityType: entityType,
		EntityID:   sql.NullString{String: entityID, Valid: entityID != ""},
		Details:    raw,
	})
	if err != nil {
		return fmt.Errorf("audit %s: %w", action, err)
	}
	return nil
}
