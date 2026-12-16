// Package admin serves the admin API under /api/admin: login and sessions,
// superadmin management of admin accounts, and catalog management (products,
// taxonomy, inventory, uploads). Every change is written to audit_logs.
package admin

import (
	"context"
	"database/sql"
	"log"
	"net/http"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/config"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

type Handler struct {
	db    *sql.DB
	q     *db.Queries
	auth  config.Auth
	limit config.Storage
	store *storage.Local
	// pay is nil when payments aren't configured; the Xsolla import then answers 503.
	pay payments.Provider
}

func New(conn *sql.DB, cfg config.Config, store *storage.Local, pay payments.Provider) *Handler {
	return &Handler{db: conn, q: db.New(conn), auth: cfg.Auth, limit: cfg.Storage, store: store, pay: pay}
}

func (h *Handler) Register(mux *http.ServeMux) {
	// Auth (auth.go). Any signed-in admin:
	mux.HandleFunc("POST /api/admin/login", h.handleLogin)
	mux.HandleFunc("POST /api/admin/logout", h.handleLogout)
	mux.Handle("GET /api/admin/me", h.requireAdmin(h.handleMe))
	mux.Handle("POST /api/admin/me/password", h.requireAdmin(h.handleChangeOwnPassword))

	// Superadmin only (admins.go):
	mux.Handle("GET /api/admin/admins", h.requireSuperadmin(h.handleListAdmins))
	mux.Handle("POST /api/admin/admins", h.requireSuperadmin(h.handleCreateAdmin))
	mux.Handle("PATCH /api/admin/admins/{id}", h.requireSuperadmin(h.handleUpdateAdmin))

	// Catalog management, any admin (taxonomy.go, products.go, uploads.go):
	a := h.requireAdmin
	mux.Handle("GET /api/admin/product-types", a(h.handleListProductTypes))
	mux.Handle("POST /api/admin/product-types", a(h.handleCreateProductType))
	mux.Handle("PATCH /api/admin/product-types/{id}", a(h.handleUpdateProductType))
	mux.Handle("DELETE /api/admin/product-types/{id}", a(h.handleDeleteProductType))

	mux.Handle("GET /api/admin/categories", a(h.handleListCategories))
	mux.Handle("POST /api/admin/categories", a(h.handleCreateCategory))
	mux.Handle("PATCH /api/admin/categories/{id}", a(h.handleUpdateCategory))
	mux.Handle("DELETE /api/admin/categories/{id}", a(h.handleDeleteCategory))

	mux.Handle("GET /api/admin/tags", a(h.handleListTags))
	mux.Handle("POST /api/admin/tags", a(h.handleCreateTag))
	mux.Handle("PATCH /api/admin/tags/{id}", a(h.handleUpdateTag))
	mux.Handle("DELETE /api/admin/tags/{id}", a(h.handleDeleteTag))

	mux.Handle("GET /api/admin/products", a(h.handleListProducts))
	mux.Handle("POST /api/admin/products", a(h.handleCreateProduct))
	mux.Handle("GET /api/admin/products/{id}", a(h.handleGetProduct))
	mux.Handle("PATCH /api/admin/products/{id}", a(h.handleUpdateProduct))
	mux.Handle("DELETE /api/admin/products/{id}", a(h.handleDeleteProduct))
	mux.Handle("POST /api/admin/products/{id}/status", a(h.handleSetProductStatus))
	mux.Handle("PUT /api/admin/products/{id}/inventory", a(h.handleSetInventory))

	mux.Handle("POST /api/admin/products/{id}/media", a(h.handleUploadMedia))
	mux.Handle("PATCH /api/admin/media/{id}", a(h.handleUpdateMedia))
	mux.Handle("DELETE /api/admin/media/{id}", a(h.handleDeleteMedia))

	mux.Handle("POST /api/admin/products/{id}/files", a(h.handleUploadFile))
	mux.Handle("PATCH /api/admin/files/{id}", a(h.handleUpdateFile))
	mux.Handle("DELETE /api/admin/files/{id}", a(h.handleDeleteFile))
	mux.Handle("GET /api/admin/files/{id}/download", a(h.handleDownloadFile))

	// Products from the Xsolla catalog (xsolla.go):
	mux.Handle("POST /api/admin/xsolla/import", a(h.handleXsollaImport))
}

// inTx runs fn in a transaction, committing if it returns nil.
func (h *Handler) inTx(ctx context.Context, fn func(q *db.Queries) error) error {
	return db.InTx(ctx, h.db, fn)
}

// me returns the signed-in admin's id (only inside requireAdmin).
func me(r *http.Request) string { return sessionFrom(r.Context()).Admin.ID }

// auditTx writes the signed-in admin's audit row inside the current transaction.
func auditTx(r *http.Request, q *db.Queries, action, entityType, entityID string, details map[string]any) error {
	return db.Audit(r.Context(), q, me(r), action, entityType, entityID, details)
}

// removeStored deletes a stored file after its row is gone; failures are only logged.
func (h *Handler) removeStored(key string) {
	if err := h.store.Remove(key); err != nil {
		log.Printf("storage: remove %s: %v", key, err)
	}
}
