// Package checkout serves guest checkout through Xsolla Pay Station and the
// buyer's order status, and runs the sweeper that polls Xsolla for payments and
// releases stock held by checkouts that were never paid.
package checkout

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

type Handler struct {
	db *sql.DB
	q  *db.Queries
	// pay is nil when payments aren't configured; checkout then answers 503.
	pay payments.Provider
}

func New(conn *sql.DB, pay payments.Provider) *Handler {
	return &Handler{db: conn, q: db.New(conn), pay: pay}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/checkout", h.handleCheckout)
	mux.HandleFunc("GET /api/orders/{id}", h.handleGetOrder)
}

// inTx runs fn in a transaction, committing if it returns nil.
func (h *Handler) inTx(ctx context.Context, fn func(q *db.Queries) error) error {
	return db.InTx(ctx, h.db, fn)
}
