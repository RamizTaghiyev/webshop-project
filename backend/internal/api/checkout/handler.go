// Package checkout serves guest checkout through Xsolla Pay Station and the
// buyer's order status, and does the sweeper's order work (api.Server.RunSweeper):
// it polls Xsolla for payments, releases stock held by checkouts that were never
// paid, and emails buyers their download links.
package checkout

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/mail"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

// Delivery configures what a paid order gets: download grants and the email.
type Delivery struct {
	// Secret computes download tokens (auth.DownloadToken). Required.
	Secret []byte
	// TTL is how long a download link works after payment (default 7 days).
	TTL time.Duration
	// MaxDownloads is how often one link can be used (default 5).
	MaxDownloads int32
	// BaseURL is the storefront's address for links (PUBLIC_BASE_URL); empty
	// makes the links relative ("/api/downloads/...").
	BaseURL string
	// Mailer sends the delivery email; nil sends none.
	Mailer mail.Mailer
}

const (
	defaultDownloadTTL  = 7 * 24 * time.Hour
	defaultMaxDownloads = 5
)

type Handler struct {
	db *sql.DB
	q  *db.Queries
	// pay is nil when payments aren't configured; checkout then answers 503.
	pay payments.Provider
	dl  Delivery
}

func New(conn *sql.DB, pay payments.Provider, dl Delivery) *Handler {
	if dl.TTL <= 0 {
		dl.TTL = defaultDownloadTTL
	}
	if dl.MaxDownloads <= 0 {
		dl.MaxDownloads = defaultMaxDownloads
	}
	dl.BaseURL = strings.TrimRight(dl.BaseURL, "/")
	return &Handler{db: conn, q: db.New(conn), pay: pay, dl: dl}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/checkout", h.handleCheckout)
	mux.HandleFunc("GET /api/orders/{id}", h.handleGetOrder)
}

// inTx runs fn in a transaction, committing if it returns nil.
func (h *Handler) inTx(ctx context.Context, fn func(q *db.Queries) error) error {
	return db.InTx(ctx, h.db, fn)
}
