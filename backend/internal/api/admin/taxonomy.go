package admin

// Admin CRUD for product types, categories and tags. Every change is audited.

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
)

// ---------- product types ----------

type ProductType struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	Description  *string   `json:"description"`
	IsActive     bool      `json:"is_active"`
	ProductCount int64     `json:"product_count"`
	CreatedAt    time.Time `json:"created_at"`
}

func productTypeView(t db.AdminListProductTypesRow) ProductType {
	return ProductType{
		ID: t.ID, Name: t.Name, Slug: t.Slug, Description: httpx.NullString(t.Description),
		IsActive: t.IsActive, ProductCount: t.ProductCount, CreatedAt: t.CreatedAt,
	}
}

type productTypeInput struct {
	Name        opt[string] `json:"name"`
	Slug        opt[string] `json:"slug"`
	Description opt[string] `json:"description"`
	IsActive    opt[bool]   `json:"is_active"`
}

// apply merges the input into t (the current row, or a zero row on create).
func (in productTypeInput) apply(t *db.ProductType) error {
	var err error
	if in.Name.Set || t.Name == "" {
		if t.Name, err = requiredText("name", in.Name.V, 100); err != nil {
			return err
		}
	}
	if t.Slug, err = resolveSlug(in.Slug, t.Slug, t.Name, 120); err != nil {
		return err
	}
	if t.Description, err = optionalText("description", in.Description, t.Description, 2000); err != nil {
		return err
	}
	if in.IsActive.Set && !in.IsActive.Null {
		t.IsActive = in.IsActive.V
	}
	return nil
}

func (in productTypeInput) fields() []string {
	return setFields(map[string]bool{"name": in.Name.Set, "slug": in.Slug.Set, "description": in.Description.Set, "is_active": in.IsActive.Set})
}

func (h *Handler) handleListProductTypes(w http.ResponseWriter, r *http.Request) {
	rows, err := h.q.AdminListProductTypes(r.Context())
	if err != nil {
		httpx.ServerError(w, "list product types", err)
		return
	}
	out := make([]ProductType, 0, len(rows))
	for _, t := range rows {
		out = append(out, productTypeView(t))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) handleCreateProductType(w http.ResponseWriter, r *http.Request) {
	var in productTypeInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	t := db.ProductType{ID: auth.NewID(), IsActive: true}
	err := in.apply(&t)
	if err == nil {
		err = h.inTx(r.Context(), func(q *db.Queries) error {
			if err := q.CreateProductType(r.Context(), db.CreateProductTypeParams{
				ID: t.ID, Name: t.Name, Slug: t.Slug, Description: t.Description, IsActive: t.IsActive,
			}); err != nil {
				return err
			}
			return auditTx(r, q, "product_type.create", "product_type", t.ID, map[string]any{"name": t.Name, "slug": t.Slug})
		})
	}
	if err != nil {
		httpx.WriteErr(w, "create product type", err)
		return
	}
	h.writeProductType(w, r, http.StatusCreated, t.ID)
}

func (h *Handler) handleUpdateProductType(w http.ResponseWriter, r *http.Request) {
	var in productTypeInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	err := h.inTx(r.Context(), func(q *db.Queries) error {
		t, err := q.GetProductType(r.Context(), id)
		if err != nil {
			return err
		}
		if err := in.apply(&t); err != nil {
			return err
		}
		if err := q.UpdateProductType(r.Context(), db.UpdateProductTypeParams{
			Name: t.Name, Slug: t.Slug, Description: t.Description, IsActive: t.IsActive, ID: id,
		}); err != nil {
			return err
		}
		return auditTx(r, q, "product_type.update", "product_type", id, map[string]any{"fields": in.fields()})
	})
	if err != nil {
		httpx.WriteErr(w, "update product type", err)
		return
	}
	h.writeProductType(w, r, http.StatusOK, id)
}

// DELETE fails with 409 while products still use the type (deactivate it instead).
func (h *Handler) handleDeleteProductType(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.deleteRow(w, r, "product_type", id, func(q *db.Queries) (int64, error) { return q.DeleteProductType(r.Context(), id) })
}

func (h *Handler) writeProductType(w http.ResponseWriter, r *http.Request, status int, id string) {
	t, err := h.q.AdminGetProductType(r.Context(), id)
	if err != nil {
		httpx.WriteErr(w, "load product type", err)
		return
	}
	httpx.WriteJSON(w, status, productTypeView(db.AdminListProductTypesRow(t)))
}

// ---------- categories ----------

type Category struct {
	ID          string    `json:"id"`
	ParentID    *string   `json:"parent_id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description *string   `json:"description"`
	SortOrder   int32     `json:"sort_order"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func categoryView(c db.Category) Category {
	return Category{
		ID: c.ID, ParentID: httpx.NullString(c.ParentID), Name: c.Name, Slug: c.Slug,
		Description: httpx.NullString(c.Description), SortOrder: c.SortOrder, IsActive: c.IsActive,
		CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

type categoryInput struct {
	ParentID    opt[string] `json:"parent_id"`
	Name        opt[string] `json:"name"`
	Slug        opt[string] `json:"slug"`
	Description opt[string] `json:"description"`
	SortOrder   opt[int32]  `json:"sort_order"`
	IsActive    opt[bool]   `json:"is_active"`
}

func (in categoryInput) fields() []string {
	return setFields(map[string]bool{"parent_id": in.ParentID.Set, "name": in.Name.Set, "slug": in.Slug.Set,
		"description": in.Description.Set, "sort_order": in.SortOrder.Set, "is_active": in.IsActive.Set})
}

// apply merges the input into c and checks that the parent exists and isn't c itself
// or one of its descendants (which would make a cycle).
func (in categoryInput) apply(ctx context.Context, q *db.Queries, c *db.Category) error {
	var err error
	if in.Name.Set || c.Name == "" {
		if c.Name, err = requiredText("name", in.Name.V, 100); err != nil {
			return err
		}
	}
	if c.Slug, err = resolveSlug(in.Slug, c.Slug, c.Name, 120); err != nil {
		return err
	}
	if c.Description, err = optionalText("description", in.Description, c.Description, 2000); err != nil {
		return err
	}
	if in.SortOrder.Set && !in.SortOrder.Null {
		if in.SortOrder.V < 0 {
			return httpx.Invalid("sort_order must be 0 or more")
		}
		c.SortOrder = in.SortOrder.V
	}
	if in.IsActive.Set && !in.IsActive.Null {
		c.IsActive = in.IsActive.V
	}
	if in.ParentID.Set {
		if in.ParentID.Null || in.ParentID.V == "" {
			c.ParentID = sql.NullString{}
		} else {
			c.ParentID = sql.NullString{String: in.ParentID.V, Valid: true}
			for p, depth := in.ParentID.V, 0; p != ""; depth++ {
				if p == c.ID || depth > 100 {
					return httpx.Invalid("parent_id would make a cycle")
				}
				parent, err := q.GetCategory(ctx, p)
				if errors.Is(err, sql.ErrNoRows) {
					return httpx.Invalid("parent_id: no such category")
				}
				if err != nil {
					return err
				}
				p = parent.ParentID.String
			}
		}
	}
	return nil
}

func (h *Handler) handleListCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := h.q.AdminListCategories(r.Context())
	if err != nil {
		httpx.ServerError(w, "list categories", err)
		return
	}
	out := make([]Category, 0, len(rows))
	for _, c := range rows {
		out = append(out, categoryView(c))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) handleCreateCategory(w http.ResponseWriter, r *http.Request) {
	var in categoryInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	c := db.Category{ID: auth.NewID(), IsActive: true}
	err := h.inTx(r.Context(), func(q *db.Queries) error {
		if err := in.apply(r.Context(), q, &c); err != nil {
			return err
		}
		if err := q.CreateCategory(r.Context(), db.CreateCategoryParams{
			ID: c.ID, ParentID: c.ParentID, Name: c.Name, Slug: c.Slug,
			Description: c.Description, SortOrder: c.SortOrder, IsActive: c.IsActive,
		}); err != nil {
			return err
		}
		return auditTx(r, q, "category.create", "category", c.ID, map[string]any{"name": c.Name, "slug": c.Slug})
	})
	if err != nil {
		httpx.WriteErr(w, "create category", err)
		return
	}
	h.writeCategory(w, r, http.StatusCreated, c.ID)
}

func (h *Handler) handleUpdateCategory(w http.ResponseWriter, r *http.Request) {
	var in categoryInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	err := h.inTx(r.Context(), func(q *db.Queries) error {
		c, err := q.GetCategory(r.Context(), id)
		if err != nil {
			return err
		}
		if err := in.apply(r.Context(), q, &c); err != nil {
			return err
		}
		if err := q.UpdateCategory(r.Context(), db.UpdateCategoryParams{
			ParentID: c.ParentID, Name: c.Name, Slug: c.Slug, Description: c.Description,
			SortOrder: c.SortOrder, IsActive: c.IsActive, ID: id,
		}); err != nil {
			return err
		}
		return auditTx(r, q, "category.update", "category", id, map[string]any{"fields": in.fields()})
	})
	if err != nil {
		httpx.WriteErr(w, "update category", err)
		return
	}
	h.writeCategory(w, r, http.StatusOK, id)
}

// DELETE fails with 409 while the category has subcategories; product links are removed.
func (h *Handler) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.deleteRow(w, r, "category", id, func(q *db.Queries) (int64, error) { return q.DeleteCategory(r.Context(), id) })
}

func (h *Handler) writeCategory(w http.ResponseWriter, r *http.Request, status int, id string) {
	c, err := h.q.GetCategory(r.Context(), id)
	if err != nil {
		httpx.WriteErr(w, "load category", err)
		return
	}
	httpx.WriteJSON(w, status, categoryView(c))
}

// ---------- tags ----------

type Tag struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	ProductCount int64     `json:"product_count"`
	CreatedAt    time.Time `json:"created_at"`
}

func tagView(t db.AdminListTagsRow) Tag {
	return Tag{ID: t.ID, Name: t.Name, Slug: t.Slug, ProductCount: t.ProductCount, CreatedAt: t.CreatedAt}
}

type tagInput struct {
	Name opt[string] `json:"name"`
	Slug opt[string] `json:"slug"`
}

func (in tagInput) fields() []string {
	return setFields(map[string]bool{"name": in.Name.Set, "slug": in.Slug.Set})
}

func (in tagInput) apply(t *db.Tag) error {
	var err error
	if in.Name.Set || t.Name == "" {
		if t.Name, err = requiredText("name", in.Name.V, 80); err != nil {
			return err
		}
	}
	t.Slug, err = resolveSlug(in.Slug, t.Slug, t.Name, 100)
	return err
}

func (h *Handler) handleListTags(w http.ResponseWriter, r *http.Request) {
	rows, err := h.q.AdminListTags(r.Context())
	if err != nil {
		httpx.ServerError(w, "list tags", err)
		return
	}
	out := make([]Tag, 0, len(rows))
	for _, t := range rows {
		out = append(out, tagView(t))
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) handleCreateTag(w http.ResponseWriter, r *http.Request) {
	var in tagInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	t := db.Tag{ID: auth.NewID()}
	err := in.apply(&t)
	if err == nil {
		err = h.inTx(r.Context(), func(q *db.Queries) error {
			if err := q.CreateTag(r.Context(), db.CreateTagParams{ID: t.ID, Name: t.Name, Slug: t.Slug}); err != nil {
				return err
			}
			return auditTx(r, q, "tag.create", "tag", t.ID, map[string]any{"name": t.Name, "slug": t.Slug})
		})
	}
	if err != nil {
		httpx.WriteErr(w, "create tag", err)
		return
	}
	h.writeTag(w, r, http.StatusCreated, t.ID)
}

func (h *Handler) handleUpdateTag(w http.ResponseWriter, r *http.Request) {
	var in tagInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	err := h.inTx(r.Context(), func(q *db.Queries) error {
		t, err := q.GetTag(r.Context(), id)
		if err != nil {
			return err
		}
		if err := in.apply(&t); err != nil {
			return err
		}
		if err := q.UpdateTag(r.Context(), db.UpdateTagParams{Name: t.Name, Slug: t.Slug, ID: id}); err != nil {
			return err
		}
		return auditTx(r, q, "tag.update", "tag", id, map[string]any{"fields": in.fields()})
	})
	if err != nil {
		httpx.WriteErr(w, "update tag", err)
		return
	}
	h.writeTag(w, r, http.StatusOK, id)
}

// DELETE removes the tag from every product.
func (h *Handler) handleDeleteTag(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	h.deleteRow(w, r, "tag", id, func(q *db.Queries) (int64, error) { return q.DeleteTag(r.Context(), id) })
}

func (h *Handler) writeTag(w http.ResponseWriter, r *http.Request, status int, id string) {
	t, err := h.q.AdminGetTag(r.Context(), id)
	if err != nil {
		httpx.WriteErr(w, "load tag", err)
		return
	}
	httpx.WriteJSON(w, status, tagView(db.AdminListTagsRow(t)))
}

// deleteRow runs del and the audit row in one transaction: 204, 404 if nothing was deleted.
func (h *Handler) deleteRow(w http.ResponseWriter, r *http.Request, entity, id string, del func(q *db.Queries) (int64, error)) {
	err := h.inTx(r.Context(), func(q *db.Queries) error {
		n, err := del(q)
		if err != nil {
			return err
		}
		if n == 0 {
			return sql.ErrNoRows
		}
		return auditTx(r, q, entity+".delete", entity, id, nil)
	})
	if err != nil {
		httpx.WriteErr(w, "delete "+entity, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
