// Package catalog serves the public storefront: published products, product
// types, categories and preview images.
package catalog

import (
	"net/http"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

type Handler struct {
	q     *db.Queries
	store *storage.Local
}

func New(q *db.Queries, store *storage.Local) *Handler {
	return &Handler{q: q, store: store}
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/products", h.handleListProducts)
	mux.HandleFunc("GET /api/products/{slug}", h.handleGetProduct)
	mux.HandleFunc("GET /api/product-types", h.handleListProductTypes)
	mux.HandleFunc("GET /api/categories", h.handleListCategories)
	// Public preview images uploaded through the admin API.
	mux.HandleFunc("GET /api/media/{path...}", h.handleServeMedia)
}
