// Package api assembles the WebShop REST API from its parts:
//
//	catalog/   public storefront (products, taxonomy, preview images)
//	admin/     admin login, admin accounts, catalog management
//	checkout/  guest checkout (Xsolla Pay Station), order status, payment polling + stock-hold sweeper,
//	           download grants and the delivery email
//	delivery/  download links: what a link gives access to, and the paid files
//
// Shared HTTP helpers live in internal/httpx.
package api

import (
	"context"
	"crypto/rand"
	"database/sql"
	"log"
	"net/http"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/admin"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/catalog"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/checkout"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/delivery"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/config"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/mail"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

type Server struct {
	db       *sql.DB
	catalog  *catalog.Handler
	admin    *admin.Handler
	checkout *checkout.Handler
	delivery *delivery.Handler
}

// NewServer wires the handlers. pay may be nil: the shop then runs without
// checkout (POST /api/checkout and the Xsolla import answer 503). mailer may be
// nil: paid orders then get their links on the order page only, no email.
func NewServer(conn *sql.DB, cfg config.Config, store *storage.Local, pay payments.Provider, mailer mail.Mailer) *Server {
	secret := []byte(cfg.Delivery.Secret)
	if len(secret) == 0 {
		secret = make([]byte, 32)
		_, _ = rand.Read(secret)
		log.Println("WARNING: DOWNLOAD_SECRET is not set; using a random one, so download links shown on order pages and in retried emails stop working after a restart")
	}
	return &Server{
		db:      conn,
		catalog: catalog.New(db.New(conn), store),
		admin:   admin.New(conn, cfg, store, pay),
		checkout: checkout.New(conn, pay, checkout.Delivery{
			Secret: secret, TTL: cfg.Delivery.TTL, MaxDownloads: cfg.Delivery.MaxDownloads,
			BaseURL: cfg.PublicBaseURL, Mailer: mailer,
		}),
		delivery: delivery.New(db.New(conn), store, cfg.PublicBaseURL),
	}
}

// Handler returns every route wrapped in the request logger.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	s.catalog.Register(mux)
	s.admin.Register(mux)
	s.checkout.Register(mux)
	s.delivery.Register(mux)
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

// SendDeliveryEmails emails buyers of newly paid orders their download links.
func (s *Server) SendDeliveryEmails(ctx context.Context, now time.Time) (int, error) {
	return s.checkout.SendDeliveryEmails(ctx, now)
}

// DeleteExpiredSessions deletes admin sessions that expired over a day ago.
func (s *Server) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	return s.admin.DeleteExpiredSessions(ctx, now)
}

// RunSweeper polls the payment provider, releases stale holds, sends delivery
// emails and deletes expired admin sessions every interval until ctx is cancelled.
func (s *Server) RunSweeper(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := s.PollOrders(ctx, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("sweeper: poll: %v", err)
			}
			n, err := s.SweepExpiredOrders(ctx, time.Now())
			if err != nil && ctx.Err() == nil {
				log.Printf("sweeper: %v", err)
			}
			if n > 0 {
				log.Printf("sweeper: released %d expired order(s)", n)
			}
			if _, err := s.SendDeliveryEmails(ctx, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("sweeper: delivery emails: %v", err)
			}
			if _, err := s.DeleteExpiredSessions(ctx, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("sweeper: expired sessions: %v", err)
			}
		}
	}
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
