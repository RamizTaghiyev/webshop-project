package api

// Admin CRUD for product types, categories and tags. Every change is audited.

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
)

// ---------- product types ----------

type AdminProductType struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	Description  *string   `json:"description"`
	IsActive     bool      `json:"is_active"`
	ProductCount int64     `json:"product_count"`
	CreatedAt    time.Time `json:"created_at"`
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

func (s *Server) handleAdminListProductTypes(w http.ResponseWriter, r *http.Request) {
	rows, err := s.q.AdminListProductTypes(r.Context())
	if err != nil {
		serverError(w, "list product types", err)
		return
	}
	out := make([]AdminProductType, 0, len(rows))
	for _, t := range rows {
		out = append(out, AdminProductType{
			ID: t.ID, Name: t.Name, Slug: t.Slug, Description: nullString(t.Description),
			IsActive: t.IsActive, ProductCount: t.ProductCount, CreatedAt: t.CreatedAt,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleCreateProductType(w http.ResponseWriter, r *http.Request) {
	var in productTypeInput
	if !decodeJSON(w, r, &in) {
		return
	}
	t := db.ProductType{ID: auth.NewID(), IsActive: true}
	err := in.apply(&t)
	if err == nil {
		err = s.inTx(r.Context(), func(q *db.Queries) error {
			if err := q.CreateProductType(r.Context(), db.CreateProductTypeParams{
				ID: t.ID, Name: t.Name, Slug: t.Slug, Description: t.Description, IsActive: t.IsActive,
			}); err != nil {
				return err
			}
			return s.auditTx(r, q, "product_type.create", "product_type", t.ID, map[string]any{"name": t.Name, "slug": t.Slug})
		})
	}
	if err != nil {
		writeDBError(w, "create product type", err)
		return
	}
	s.writeProductType(w, r, http.StatusCreated, t.ID)
}

func (s *Server) handleUpdateProductType(w http.ResponseWriter, r *http.Request) {
	var in productTypeInput
	if !decodeJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	err := s.inTx(r.Context(), func(q *db.Queries) error {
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
		return s.auditTx(r, q, "product_type.update", "product_type", id, map[string]any{"fields": in.fields()})
	})
	if err != nil {
		writeDBError(w, "update product type", err)
		return
	}
	s.writeProductType(w, r, http.StatusOK, id)
}

// DELETE fails with 409 while products still use the type (deactivate it instead).
func (s *Server) handleDeleteProductType(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.deleteRow(w, r, "product_type", id, func(q *db.Queries) (int64, error) { return q.DeleteProductType(r.Context(), id) })
}

func (s *Server) writeProductType(w http.ResponseWriter, r *http.Request, status int, id string) {
	rows, err := s.q.AdminListProductTypes(r.Context())
	if err != nil {
		serverError(w, "load product type", err)
		return
	}
	for _, t := range rows {
		if t.ID == id {
			writeJSON(w, status, AdminProductType{
				ID: t.ID, Name: t.Name, Slug: t.Slug, Description: nullString(t.Description),
				IsActive: t.IsActive, ProductCount: t.ProductCount, CreatedAt: t.CreatedAt,
			})
			return
		}
	}
	notFound(w)
}

// ---------- categories ----------

type AdminCategory struct {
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

func adminCategory(c db.Category) AdminCategory {
	return AdminCategory{
		ID: c.ID, ParentID: nullString(c.ParentID), Name: c.Name, Slug: c.Slug,
		Description: nullString(c.Description), SortOrder: c.SortOrder, IsActive: c.IsActive,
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
			return invalid("sort_order must be 0 or more")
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
					return invalid("parent_id would make a cycle")
				}
				parent, err := q.GetCategory(ctx, p)
				if errors.Is(err, sql.ErrNoRows) {
					return invalid("parent_id: no such category")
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

func (s *Server) handleAdminListCategories(w http.ResponseWriter, r *http.Request) {
	rows, err := s.q.AdminListCategories(r.Context())
	if err != nil {
		serverError(w, "list categories", err)
		return
	}
	out := make([]AdminCategory, 0, len(rows))
	for _, c := range rows {
		out = append(out, adminCategory(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleCreateCategory(w http.ResponseWriter, r *http.Request) {
	var in categoryInput
	if !decodeJSON(w, r, &in) {
		return
	}
	c := db.Category{ID: auth.NewID(), IsActive: true}
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		if err := in.apply(r.Context(), q, &c); err != nil {
			return err
		}
		if err := q.CreateCategory(r.Context(), db.CreateCategoryParams{
			ID: c.ID, ParentID: c.ParentID, Name: c.Name, Slug: c.Slug,
			Description: c.Description, SortOrder: c.SortOrder, IsActive: c.IsActive,
		}); err != nil {
			return err
		}
		return s.auditTx(r, q, "category.create", "category", c.ID, map[string]any{"name": c.Name, "slug": c.Slug})
	})
	if err != nil {
		writeDBError(w, "create category", err)
		return
	}
	s.writeCategory(w, r, http.StatusCreated, c.ID)
}

func (s *Server) handleUpdateCategory(w http.ResponseWriter, r *http.Request) {
	var in categoryInput
	if !decodeJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	err := s.inTx(r.Context(), func(q *db.Queries) error {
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
		return s.auditTx(r, q, "category.update", "category", id, map[string]any{"fields": in.fields()})
	})
	if err != nil {
		writeDBError(w, "update category", err)
		return
	}
	s.writeCategory(w, r, http.StatusOK, id)
}

// DELETE fails with 409 while the category has subcategories; product links are removed.
func (s *Server) handleDeleteCategory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.deleteRow(w, r, "category", id, func(q *db.Queries) (int64, error) { return q.DeleteCategory(r.Context(), id) })
}

func (s *Server) writeCategory(w http.ResponseWriter, r *http.Request, status int, id string) {
	c, err := s.q.GetCategory(r.Context(), id)
	if err != nil {
		writeDBError(w, "load category", err)
		return
	}
	writeJSON(w, status, adminCategory(c))
}

// ---------- tags ----------

type AdminTag struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	ProductCount int64     `json:"product_count"`
	CreatedAt    time.Time `json:"created_at"`
}

type tagInput struct {
	Name opt[string] `json:"name"`
	Slug opt[string] `json:"slug"`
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

func (s *Server) handleAdminListTags(w http.ResponseWriter, r *http.Request) {
	rows, err := s.q.AdminListTags(r.Context())
	if err != nil {
		serverError(w, "list tags", err)
		return
	}
	out := make([]AdminTag, 0, len(rows))
	for _, t := range rows {
		out = append(out, AdminTag{ID: t.ID, Name: t.Name, Slug: t.Slug, ProductCount: t.ProductCount, CreatedAt: t.CreatedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleCreateTag(w http.ResponseWriter, r *http.Request) {
	var in tagInput
	if !decodeJSON(w, r, &in) {
		return
	}
	t := db.Tag{ID: auth.NewID()}
	err := in.apply(&t)
	if err == nil {
		err = s.inTx(r.Context(), func(q *db.Queries) error {
			if err := q.CreateTag(r.Context(), db.CreateTagParams{ID: t.ID, Name: t.Name, Slug: t.Slug}); err != nil {
				return err
			}
			return s.auditTx(r, q, "tag.create", "tag", t.ID, map[string]any{"name": t.Name, "slug": t.Slug})
		})
	}
	if err != nil {
		writeDBError(w, "create tag", err)
		return
	}
	s.writeTag(w, r, http.StatusCreated, t.ID)
}

func (s *Server) handleUpdateTag(w http.ResponseWriter, r *http.Request) {
	var in tagInput
	if !decodeJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	err := s.inTx(r.Context(), func(q *db.Queries) error {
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
		return s.auditTx(r, q, "tag.update", "tag", id, map[string]any{"fields": setFields(map[string]bool{"name": in.Name.Set, "slug": in.Slug.Set})})
	})
	if err != nil {
		writeDBError(w, "update tag", err)
		return
	}
	s.writeTag(w, r, http.StatusOK, id)
}

// DELETE removes the tag from every product.
func (s *Server) handleDeleteTag(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.deleteRow(w, r, "tag", id, func(q *db.Queries) (int64, error) { return q.DeleteTag(r.Context(), id) })
}

func (s *Server) writeTag(w http.ResponseWriter, r *http.Request, status int, id string) {
	rows, err := s.q.AdminListTags(r.Context())
	if err != nil {
		serverError(w, "load tag", err)
		return
	}
	for _, t := range rows {
		if t.ID == id {
			writeJSON(w, status, AdminTag{ID: t.ID, Name: t.Name, Slug: t.Slug, ProductCount: t.ProductCount, CreatedAt: t.CreatedAt})
			return
		}
	}
	notFound(w)
}

// deleteRow runs del and the audit row in one transaction: 204, 404 if nothing was deleted.
func (s *Server) deleteRow(w http.ResponseWriter, r *http.Request, entity, id string, del func(q *db.Queries) (int64, error)) {
	err := s.inTx(r.Context(), func(q *db.Queries) error {
		n, err := del(q)
		if err != nil {
			return err
		}
		if n == 0 {
			return sql.ErrNoRows
		}
		return s.auditTx(r, q, entity+".delete", entity, id, nil)
	})
	if err != nil {
		writeDBError(w, "delete "+entity, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
