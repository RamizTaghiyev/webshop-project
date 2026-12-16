package admin

// Admin product management: CRUD, status (draft / published / archived) and inventory.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
)

const (
	maxPriceMinor = 100_000_000_00 // 100 million in major units
	maxStock      = 1_000_000
)

func validProductStatus(s string) bool {
	return s == db.ProductDraft || s == db.ProductPublished || s == db.ProductArchived
}

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

type Ref struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type Stock struct {
	Total     int64 `json:"total"`
	Reserved  int64 `json:"reserved"`
	Sold      int64 `json:"sold"`
	Available int64 `json:"available"`
}

// ProductSummary is one item of GET /api/admin/products.
type ProductSummary struct {
	ID          string     `json:"id"`
	SKU         *string    `json:"sku"`
	Name        string     `json:"name"`
	Slug        string     `json:"slug"`
	Status      string     `json:"status"`
	PriceMinor  int64      `json:"price_minor"`
	Currency    string     `json:"currency"`
	Type        Ref        `json:"type"`
	Stock       Stock      `json:"stock"`
	PublishedAt *time.Time `json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Product is the full product as admins see it.
type Product struct {
	ProductSummary
	ShortDescription *string `json:"short_description"`
	Description      *string `json:"description"`
	CreatedBy        string  `json:"created_by"`
	Categories       []Ref   `json:"categories"`
	Tags             []Ref   `json:"tags"`
	Media            []Media `json:"media"`
	Files            []File  `json:"files"`
}

type productInput struct {
	Name             opt[string]   `json:"name"`
	Slug             opt[string]   `json:"slug"`
	SKU              opt[string]   `json:"sku"`
	ShortDescription opt[string]   `json:"short_description"`
	Description      opt[string]   `json:"description"`
	PriceMinor       opt[int64]    `json:"price_minor"`
	Currency         opt[string]   `json:"currency"`
	ProductTypeID    opt[string]   `json:"product_type_id"`
	CategoryIDs      opt[[]string] `json:"category_ids"`
	TagIDs           opt[[]string] `json:"tag_ids"`
	StockTotal       opt[int32]    `json:"stock_total"` // create only; use PUT .../inventory later
}

func (in productInput) fields() []string {
	return setFields(map[string]bool{
		"name": in.Name.Set, "slug": in.Slug.Set, "sku": in.SKU.Set, "short_description": in.ShortDescription.Set,
		"description": in.Description.Set, "price_minor": in.PriceMinor.Set, "currency": in.Currency.Set,
		"product_type_id": in.ProductTypeID.Set, "category_ids": in.CategoryIDs.Set, "tag_ids": in.TagIDs.Set,
	})
}

// apply merges the input into p (the current row, or a new one with ID set).
func (in productInput) apply(p *db.Product, creating bool) error {
	var err error
	if in.Name.Set || creating {
		if p.Name, err = requiredText("name", in.Name.V, 255); err != nil {
			return err
		}
	}
	if p.Slug, err = resolveSlug(in.Slug, p.Slug, p.Name, 280); err != nil {
		return err
	}
	if p.Sku, err = optionalText("sku", in.SKU, p.Sku, 100); err != nil {
		return err
	}
	if p.ShortDescription, err = optionalText("short_description", in.ShortDescription, p.ShortDescription, 500); err != nil {
		return err
	}
	if p.Description, err = optionalText("description", in.Description, p.Description, 20000); err != nil {
		return err
	}
	if in.PriceMinor.Set || creating {
		if !in.PriceMinor.Set || in.PriceMinor.Null {
			return httpx.Invalid("price_minor is required")
		}
		if in.PriceMinor.V < 0 || in.PriceMinor.V > maxPriceMinor {
			return httpx.Invalid("price_minor must be between 0 and %d", int64(maxPriceMinor))
		}
		p.PriceMinor = in.PriceMinor.V
	}
	if in.Currency.Set && !in.Currency.Null {
		p.Currency = strings.ToUpper(strings.TrimSpace(in.Currency.V))
	}
	if p.Currency == "" {
		p.Currency = "USD"
	}
	if !currencyRe.MatchString(p.Currency) {
		return httpx.Invalid("currency must be a 3-letter ISO code like USD")
	}
	if in.ProductTypeID.Set || creating {
		if in.ProductTypeID.V == "" {
			return httpx.Invalid("product_type_id is required")
		}
		p.ProductTypeID = in.ProductTypeID.V
	}
	if in.StockTotal.Set && !creating {
		return httpx.Invalid("stock_total can only be given on create; use PUT /api/admin/products/{id}/inventory")
	}
	if in.StockTotal.V < 0 || in.StockTotal.V > maxStock {
		return httpx.Invalid("stock_total must be between 0 and %d", maxStock)
	}
	return nil
}

// setLinks replaces the product's categories and/or tags when given.
func (in productInput) setLinks(ctx context.Context, q *db.Queries, productID string) error {
	if in.CategoryIDs.Set {
		if err := q.ClearProductCategories(ctx, productID); err != nil {
			return err
		}
		for _, id := range httpx.UniqueIDs(in.CategoryIDs.V) {
			if err := q.AddProductCategory(ctx, db.AddProductCategoryParams{ProductID: productID, CategoryID: id}); err != nil {
				return err
			}
		}
	}
	if in.TagIDs.Set {
		if err := q.ClearProductTags(ctx, productID); err != nil {
			return err
		}
		for _, id := range httpx.UniqueIDs(in.TagIDs.V) {
			if err := q.AddProductTag(ctx, db.AddProductTagParams{ProductID: productID, TagID: id}); err != nil {
				return err
			}
		}
	}
	return nil
}

// GET /api/admin/products?status=&q=&page=&limit=
func (h *Handler) handleListProducts(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	status := strings.ToUpper(v.Get("status"))
	if status != "" && !validProductStatus(status) {
		httpx.BadRequest(w, "status must be DRAFT, PUBLISHED or ARCHIVED")
		return
	}
	q := strings.TrimSpace(v.Get("q"))
	if len(q) > httpx.MaxQueryLen {
		httpx.BadRequest(w, fmt.Sprintf("q must be at most %d characters", httpx.MaxQueryLen))
		return
	}
	page, err := httpx.ParsePage(v)
	if err != nil {
		httpx.BadRequest(w, err.Error())
		return
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(q) + "%"

	ctx := r.Context()
	total, err := h.q.AdminCountProducts(ctx, db.AdminCountProductsParams{Status: status, Q: q, QLike: like})
	if err != nil {
		httpx.ServerError(w, "count products", err)
		return
	}
	rows, err := h.q.AdminListProducts(ctx, db.AdminListProductsParams{
		Status: status, Q: q, QLike: like, Limit: int32(page.Limit), Offset: int32(page.Offset()),
	})
	if err != nil {
		httpx.ServerError(w, "list products", err)
		return
	}
	items := make([]ProductSummary, 0, len(rows))
	for _, p := range rows {
		items = append(items, ProductSummary{
			ID: p.ID, SKU: httpx.NullString(p.Sku), Name: p.Name, Slug: p.Slug, Status: p.Status,
			PriceMinor: p.PriceMinor, Currency: p.Currency,
			Type:        Ref{ID: p.TypeID, Name: p.TypeName, Slug: p.TypeSlug},
			Stock:       Stock{Total: p.StockTotal, Reserved: p.StockReserved, Sold: p.StockSold, Available: p.StockAvailable},
			PublishedAt: httpx.NullTime(p.PublishedAt), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page.Page, "limit": page.Limit})
}

// GET /api/admin/products/{id}
func (h *Handler) handleGetProduct(w http.ResponseWriter, r *http.Request) {
	h.writeAdminProduct(w, r, http.StatusOK, r.PathValue("id"))
}

// POST /api/admin/products: creates a DRAFT with its inventory row.
func (h *Handler) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	var in productInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	p := db.Product{ID: auth.NewID()}
	err := in.apply(&p, true)
	if err == nil {
		err = h.inTx(r.Context(), func(q *db.Queries) error {
			ctx := r.Context()
			if err := q.CreateProduct(ctx, db.CreateProductParams{
				ID: p.ID, ProductTypeID: p.ProductTypeID, Sku: p.Sku, Name: p.Name, Slug: p.Slug,
				ShortDescription: p.ShortDescription, Description: p.Description,
				PriceMinor: p.PriceMinor, Currency: p.Currency, CreatedBy: me(r),
			}); err != nil {
				return err
			}
			if err := q.CreateInventory(ctx, db.CreateInventoryParams{ID: auth.NewID(), ProductID: p.ID, StockTotal: in.StockTotal.V}); err != nil {
				return err
			}
			if err := in.setLinks(ctx, q, p.ID); err != nil {
				return err
			}
			return auditTx(r, q, "product.create", "product", p.ID,
				map[string]any{"name": p.Name, "slug": p.Slug, "price_minor": p.PriceMinor, "stock_total": in.StockTotal.V})
		})
	}
	if err != nil {
		httpx.WriteErr(w, "create product", err)
		return
	}
	h.writeAdminProduct(w, r, http.StatusCreated, p.ID)
}

// PATCH /api/admin/products/{id}: any subset of the fields; category_ids / tag_ids replace the lists.
func (h *Handler) handleUpdateProduct(w http.ResponseWriter, r *http.Request) {
	var in productInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	err := h.inTx(r.Context(), func(q *db.Queries) error {
		ctx := r.Context()
		p, err := q.GetProductForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if err := in.apply(&p, false); err != nil {
			return err
		}
		if err := q.UpdateProduct(ctx, db.UpdateProductParams{
			ProductTypeID: p.ProductTypeID, Sku: p.Sku, Name: p.Name, Slug: p.Slug,
			ShortDescription: p.ShortDescription, Description: p.Description,
			PriceMinor: p.PriceMinor, Currency: p.Currency, ID: id,
		}); err != nil {
			return err
		}
		if err := in.setLinks(ctx, q, id); err != nil {
			return err
		}
		return auditTx(r, q, "product.update", "product", id, map[string]any{"fields": in.fields()})
	})
	if err != nil {
		httpx.WriteErr(w, "update product", err)
		return
	}
	h.writeAdminProduct(w, r, http.StatusOK, id)
}

type statusInput struct {
	Status string `json:"status"`
}

// POST /api/admin/products/{id}/status {"status": "DRAFT" | "PUBLISHED" | "ARCHIVED"}.
// Publishing needs an active product type and at least one downloadable file
// (READY, access_level PURCHASE_REQUIRED), so buyers always get something.
func (h *Handler) handleSetProductStatus(w http.ResponseWriter, r *http.Request) {
	var in statusInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	in.Status = strings.ToUpper(in.Status)
	if !validProductStatus(in.Status) {
		httpx.BadRequest(w, "status must be DRAFT, PUBLISHED or ARCHIVED")
		return
	}
	id := r.PathValue("id")
	err := h.inTx(r.Context(), func(q *db.Queries) error {
		ctx := r.Context()
		p, err := q.GetProductForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if in.Status == db.ProductPublished && p.Status != db.ProductPublished {
			t, err := q.GetProductType(ctx, p.ProductTypeID)
			if err != nil {
				return err
			}
			if !t.IsActive {
				return httpx.Conflict("the product type is inactive; activate it or pick another type")
			}
			n, err := q.CountReadyPurchaseFiles(ctx, id)
			if err != nil {
				return err
			}
			if n == 0 {
				return httpx.Conflict("upload at least one product file (access_level PURCHASE_REQUIRED) before publishing")
			}
		}
		if err := q.SetProductStatus(ctx, db.SetProductStatusParams{Status: in.Status, ID: id}); err != nil {
			return err
		}
		return auditTx(r, q, "product.status", "product", id, map[string]any{"from": p.Status, "to": in.Status})
	})
	if err != nil {
		httpx.WriteErr(w, "set product status", err)
		return
	}
	h.writeAdminProduct(w, r, http.StatusOK, id)
}

// DELETE /api/admin/products/{id}: only drafts (published or archived ones may
// have buyers; archive them instead). Removes the stored media and files too.
func (h *Handler) handleDeleteProduct(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var keys []string
	err := h.inTx(r.Context(), func(q *db.Queries) error {
		ctx := r.Context()
		p, err := q.GetProductForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if p.Status != db.ProductDraft {
			return httpx.Conflict("only DRAFT products can be deleted; archive it instead")
		}
		if keys, err = q.ListAllStorageKeysForProduct(ctx, db.ListAllStorageKeysForProductParams{ProductID: id}); err != nil {
			return err
		}
		if err := q.DeleteProduct(ctx, id); err != nil {
			return err
		}
		return auditTx(r, q, "product.delete", "product", id, map[string]any{"name": p.Name, "slug": p.Slug})
	})
	if err != nil {
		httpx.WriteErr(w, "delete product", err)
		return
	}
	for _, k := range keys {
		h.removeStored(k)
	}
	w.WriteHeader(http.StatusNoContent)
}

type inventoryInput struct {
	StockTotal *int32 `json:"stock_total"`
}

// PUT /api/admin/products/{id}/inventory {"stock_total": n}. The total can't go
// below the copies already reserved or sold.
func (h *Handler) handleSetInventory(w http.ResponseWriter, r *http.Request) {
	var in inventoryInput
	if !httpx.DecodeJSON(w, r, &in) {
		return
	}
	if in.StockTotal == nil || *in.StockTotal < 0 || *in.StockTotal > maxStock {
		httpx.BadRequest(w, fmt.Sprintf("stock_total is required, between 0 and %d", maxStock))
		return
	}
	total := *in.StockTotal
	id := r.PathValue("id")
	err := h.inTx(r.Context(), func(q *db.Queries) error {
		ctx := r.Context()
		if _, err := q.GetProductForUpdate(ctx, id); err != nil {
			return err
		}
		inv, err := q.GetInventory(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			err = q.CreateInventory(ctx, db.CreateInventoryParams{ID: auth.NewID(), ProductID: id, StockTotal: total})
			if err != nil {
				return err
			}
			return auditTx(r, q, "inventory.update", "product", id, map[string]any{"from": 0, "to": total})
		}
		if err != nil {
			return err
		}
		committed := inv.StockReserved + inv.StockSold
		if total < committed {
			return httpx.Conflict("stock_total can't be below %d (reserved %d + sold %d)", committed, inv.StockReserved, inv.StockSold)
		}
		n, err := q.SetStockTotal(ctx, db.SetStockTotalParams{StockTotal: total, ProductID: id})
		if err != nil {
			return err
		}
		if n == 0 && inv.StockTotal != total {
			return httpx.Conflict("stock changed meanwhile; try again")
		}
		return auditTx(r, q, "inventory.update", "product", id, map[string]any{"from": inv.StockTotal, "to": total})
	})
	if err != nil {
		httpx.WriteErr(w, "set inventory", err)
		return
	}
	h.writeAdminProduct(w, r, http.StatusOK, id)
}

func (h *Handler) writeAdminProduct(w http.ResponseWriter, r *http.Request, status int, id string) {
	ctx := r.Context()
	p, err := h.q.AdminGetProduct(ctx, id)
	if err != nil {
		httpx.WriteErr(w, "load product", err)
		return
	}
	cats, err := h.q.AdminListProductCategories(ctx, id)
	if err != nil {
		httpx.ServerError(w, "load product categories", err)
		return
	}
	tags, err := h.q.AdminListProductTags(ctx, id)
	if err != nil {
		httpx.ServerError(w, "load product tags", err)
		return
	}
	media, err := h.q.AdminListProductMedia(ctx, id)
	if err != nil {
		httpx.ServerError(w, "load product media", err)
		return
	}
	files, err := h.q.AdminListProductFiles(ctx, id)
	if err != nil {
		httpx.ServerError(w, "load product files", err)
		return
	}
	out := Product{
		ProductSummary: ProductSummary{
			ID: p.ID, SKU: httpx.NullString(p.Sku), Name: p.Name, Slug: p.Slug, Status: p.Status,
			PriceMinor: p.PriceMinor, Currency: p.Currency,
			Type:        Ref{ID: p.ProductTypeID, Name: p.TypeName, Slug: p.TypeSlug},
			Stock:       Stock{Total: p.StockTotal, Reserved: p.StockReserved, Sold: p.StockSold, Available: p.StockAvailable},
			PublishedAt: httpx.NullTime(p.PublishedAt), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		},
		ShortDescription: httpx.NullString(p.ShortDescription),
		Description:      httpx.NullString(p.Description),
		CreatedBy:        p.CreatedBy,
		Categories:       make([]Ref, 0, len(cats)),
		Tags:             make([]Ref, 0, len(tags)),
		Media:            make([]Media, 0, len(media)),
		Files:            make([]File, 0, len(files)),
	}
	for _, c := range cats {
		out.Categories = append(out.Categories, Ref{ID: c.ID, Name: c.Name, Slug: c.Slug})
	}
	for _, t := range tags {
		out.Tags = append(out.Tags, Ref{ID: t.ID, Name: t.Name, Slug: t.Slug})
	}
	for _, m := range media {
		out.Media = append(out.Media, mediaView(m))
	}
	for _, f := range files {
		out.Files = append(out.Files, fileView(f))
	}
	httpx.WriteJSON(w, status, out)
}
