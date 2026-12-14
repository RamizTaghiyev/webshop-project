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
)

type Server struct {
	db   *sql.DB
	q    *db.Queries
	auth config.Auth
}

func NewServer(conn *sql.DB, authCfg config.Auth) *Server {
	return &Server{db: conn, q: db.New(conn), auth: authCfg}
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
