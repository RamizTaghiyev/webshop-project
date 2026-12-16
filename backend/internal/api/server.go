// Package api assembles the WebShop REST API from its parts:
//
//	catalog/   public storefront (products, taxonomy, preview images)
//	admin/     admin login, admin accounts, catalog management
//	checkout/  guest checkout (Xsolla Pay Station), order status, payment polling + stock-hold sweeper
//
// Shared HTTP helpers live in internal/httpx.
package api

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/admin"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/catalog"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/checkout"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/config"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

type Server struct {
	db       *sql.DB
	catalog  *catalog.Handler
	admin    *admin.Handler
	checkout *checkout.Handler
}

// NewServer wires the handlers. pay may be nil: the shop then runs without
// checkout (POST /api/checkout and the Xsolla import answer 503).
func NewServer(conn *sql.DB, cfg config.Config, store *storage.Local, pay payments.Provider) *Server {
	return &Server{
		db:       conn,
		catalog:  catalog.New(db.New(conn), store),
		admin:    admin.New(conn, cfg, store, pay),
		checkout: checkout.New(conn, pay),
	}
}

// Handler returns every route wrapped in the request logger.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	s.catalog.Register(mux)
	s.admin.Register(mux)
	s.checkout.Register(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { httpx.NotFound(w) })
	return httpx.LogRequests(mux)
}

// SweepExpiredOrders releases stock held by unpaid checkouts (see checkout.Handler).
func (s *Server) SweepExpiredOrders(ctx context.Context, now time.Time) (int, error) {
	return s.checkout.SweepExpiredOrders(ctx, now)
}

// PollOrders asks the payment provider about orders whose payment may still change.
func (s *Server) PollOrders(ctx context.Context, now time.Time) (int, error) {
	return s.checkout.PollOrders(ctx, now)
}

// RunSweeper polls the payment provider and releases stale holds every interval until ctx is cancelled.
func (s *Server) RunSweeper(ctx context.Context, every time.Duration) {
	s.checkout.RunSweeper(ctx, every)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		log.Printf("health: db ping: %v", err)
		httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "db": "down"})
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "db": "ok"})
}
