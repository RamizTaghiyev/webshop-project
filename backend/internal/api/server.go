// Package api holds the HTTP handlers of the WebShop REST API.
package api

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/config"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

type Server struct {
	db    *sql.DB
	q     *db.Queries
	auth  config.Auth
	limit config.Storage
	store *storage.Local
	// pay is nil when payments aren't configured; checkout then answers 503.
	pay payments.Provider
}

func NewServer(conn *sql.DB, cfg config.Config, store *storage.Local, pay payments.Provider) *Server {
	return &Server{db: conn, q: db.New(conn), auth: cfg.Auth, limit: cfg.Storage, store: store, pay: pay}
}

// Handler returns the routes wrapped in the request logger.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/products", s.handleListProducts)
	mux.HandleFunc("GET /api/products/{slug}", s.handleGetProduct)
	mux.HandleFunc("GET /api/product-types", s.handleListProductTypes)
	mux.HandleFunc("GET /api/categories", s.handleListCategories)

	// Admin auth (see auth.go). Any signed-in admin:
	mux.HandleFunc("POST /api/admin/login", s.handleLogin)
	mux.HandleFunc("POST /api/admin/logout", s.handleLogout)
	mux.Handle("GET /api/admin/me", s.requireAdmin(s.handleMe))
	mux.Handle("POST /api/admin/me/password", s.requireAdmin(s.handleChangeOwnPassword))
	// Superadmin only (see admins.go):
	mux.Handle("GET /api/admin/admins", s.requireSuperadmin(s.handleListAdmins))
	mux.Handle("POST /api/admin/admins", s.requireSuperadmin(s.handleCreateAdmin))
	mux.Handle("PATCH /api/admin/admins/{id}", s.requireSuperadmin(s.handleUpdateAdmin))

	// Catalog management, any admin (see admin_*.go):
	a := s.requireAdmin
	mux.Handle("GET /api/admin/product-types", a(s.handleAdminListProductTypes))
	mux.Handle("POST /api/admin/product-types", a(s.handleCreateProductType))
	mux.Handle("PATCH /api/admin/product-types/{id}", a(s.handleUpdateProductType))
	mux.Handle("DELETE /api/admin/product-types/{id}", a(s.handleDeleteProductType))
	mux.Handle("GET /api/admin/categories", a(s.handleAdminListCategories))
	mux.Handle("POST /api/admin/categories", a(s.handleCreateCategory))
	mux.Handle("PATCH /api/admin/categories/{id}", a(s.handleUpdateCategory))
	mux.Handle("DELETE /api/admin/categories/{id}", a(s.handleDeleteCategory))
	mux.Handle("GET /api/admin/tags", a(s.handleAdminListTags))
	mux.Handle("POST /api/admin/tags", a(s.handleCreateTag))
	mux.Handle("PATCH /api/admin/tags/{id}", a(s.handleUpdateTag))
	mux.Handle("DELETE /api/admin/tags/{id}", a(s.handleDeleteTag))

	mux.Handle("GET /api/admin/products", a(s.handleAdminListProducts))
	mux.Handle("POST /api/admin/products", a(s.handleCreateProduct))
	mux.Handle("GET /api/admin/products/{id}", a(s.handleAdminGetProduct))
	mux.Handle("PATCH /api/admin/products/{id}", a(s.handleUpdateProduct))
	mux.Handle("DELETE /api/admin/products/{id}", a(s.handleDeleteProduct))
	mux.Handle("POST /api/admin/products/{id}/status", a(s.handleSetProductStatus))
	mux.Handle("PUT /api/admin/products/{id}/inventory", a(s.handleSetInventory))

	mux.Handle("POST /api/admin/products/{id}/media", a(s.handleUploadMedia))
	mux.Handle("PATCH /api/admin/media/{id}", a(s.handleUpdateMedia))
	mux.Handle("DELETE /api/admin/media/{id}", a(s.handleDeleteMedia))
	mux.Handle("POST /api/admin/products/{id}/files", a(s.handleUploadFile))
	mux.Handle("PATCH /api/admin/files/{id}", a(s.handleUpdateFile))
	mux.Handle("DELETE /api/admin/files/{id}", a(s.handleDeleteFile))
	mux.Handle("GET /api/admin/files/{id}/download", a(s.handleDownloadFile))

	// Public preview images uploaded above.
	mux.HandleFunc("GET /api/media/{path...}", s.handleServeMedia)

	// Guest checkout and Stripe's webhook.
	mux.HandleFunc("POST /api/checkout", s.handleCheckout)
	mux.HandleFunc("POST /api/stripe/webhook", s.handleStripeWebhook)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { notFound(w) })
	return logRequests(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		log.Printf("health: db ping: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "degraded", "db": "down"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "db": "ok"})
}

// logRequests logs the method, path, status and duration of every request.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s %d %s", r.Method, r.URL.RequestURI(), rec.status, time.Since(start))
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the real writer (upload deadlines).
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
