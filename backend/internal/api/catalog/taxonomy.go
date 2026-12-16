package catalog

import (
	"net/http"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
)

type ProductType struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description"`
}

// Category is flat; the client builds the tree from parent_id.
type Category struct {
	ID          string  `json:"id"`
	ParentID    *string `json:"parent_id"`
	Name        string  `json:"name"`
	Slug        string  `json:"slug"`
	Description *string `json:"description"`
	SortOrder   int32   `json:"sort_order"`
}

func (h *Handler) handleListProductTypes(w http.ResponseWriter, r *http.Request) {
	rows, err := h.q.ListActiveProductTypes(r.Context())
	if err != nil {
		httpx.ServerError(w, "list product types", err)
		return
	}
	out := make([]ProductType, 0, len(rows))
	for _, t := range rows {
		out = append(out, ProductType{ID: t.ID, Name: t.Name, Slug: t.Slug, Description: httpx.NullString(t.Description)})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) handleListCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := h.q.ListActiveCategories(r.Context())
	if err != nil {
		httpx.ServerError(w, "list categories", err)
		return
	}
	out := make([]Category, 0, len(rows))
	for _, c := range rows {
		out = append(out, Category{
			ID: c.ID, ParentID: httpx.NullString(c.ParentID), Name: c.Name, Slug: c.Slug,
			Description: httpx.NullString(c.Description), SortOrder: c.SortOrder,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}
