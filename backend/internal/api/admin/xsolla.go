package admin

// POST /api/admin/xsolla/import: copy the Xsolla catalog into our products.
//
// Xsolla sells by SKU from its own catalog, and the demo project can't be
// changed, so products come *from* Xsolla: new SKUs become DRAFT products (stock
// 0, image downloaded as the primary preview), and SKUs we already have get
// Xsolla's current name, texts and price. Stock, publishing, categories, tags
// and files stay ours. Running it again is safe.

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

const (
	importTypeSlug = "xsolla-items"
	importTimeout  = 2 * time.Minute
	imageWorkers   = 6
)

// imageClient fetches catalog images; the timeout stops a hanging image host
// from holding up the import.
var imageClient = &http.Client{Timeout: 20 * time.Second}

// ImportResult is the answer of POST /api/admin/xsolla/import.
type ImportResult struct {
	Created int            `json:"created"`
	Updated int            `json:"updated"`
	Items   []ImportedItem `json:"items"`
}

type ImportedItem struct {
	SKU       string `json:"sku"`
	ProductID string `json:"product_id"`
	Action    string `json:"action"` // created or updated
}

func (h *Handler) handleXsollaImport(w http.ResponseWriter, r *http.Request) {
	if h.pay == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "payments are not configured")
		return
	}
	// Dozens of items and their images take longer than the server's 15 s write timeout.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(importTimeout + 30*time.Second))
	ctx, cancel := context.WithTimeout(r.Context(), importTimeout)
	defer cancel()

	items, err := h.pay.Catalog(ctx)
	if err != nil {
		log.Printf("xsolla import: %v", err)
		httpx.WriteError(w, http.StatusBadGateway, "could not read the Xsolla catalog; please try again")
		return
	}
	res := ImportResult{Items: []ImportedItem{}}
	images := map[string]string{} // new product id → image URL
	err = h.inTx(ctx, func(q *db.Queries) error {
		typeID, err := importProductType(ctx, q)
		if err != nil {
			return err
		}
		for _, it := range items {
			id, created, err := importItem(ctx, q, typeID, me(r), it)
			if err != nil {
				return fmt.Errorf("import %s: %w", it.SKU, err)
			}
			action := "updated"
			if created {
				action = "created"
				res.Created++
				images[id] = it.ImageURL
			} else {
				res.Updated++
			}
			res.Items = append(res.Items, ImportedItem{SKU: it.SKU, ProductID: id, Action: action})
		}
		return auditTx(r, q, "xsolla.import", "product", "",
			map[string]any{"created": res.Created, "updated": res.Updated})
	})
	if err != nil {
		httpx.WriteErr(w, "xsolla import", err)
		return
	}
	// Images last, outside the transaction, a few at a time: a failed download
	// only leaves a product without a preview.
	var wg sync.WaitGroup
	sem := make(chan struct{}, imageWorkers)
	for id, url := range images {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			if err := h.importImage(ctx, id, url); err != nil {
				log.Printf("xsolla import: image for product %s: %v", id, err)
			}
		}()
	}
	wg.Wait()
	httpx.WriteJSON(w, http.StatusOK, res)
}

// importProductType returns the product type for imported items, creating it once.
func importProductType(ctx context.Context, q *db.Queries) (string, error) {
	t, err := q.GetProductTypeBySlug(ctx, importTypeSlug)
	if err == nil {
		return t.ID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	id := auth.NewID()
	err = q.CreateProductType(ctx, db.CreateProductTypeParams{
		ID: id, Name: "Xsolla items", Slug: importTypeSlug, IsActive: true,
		Description: sql.NullString{String: "Items imported from the Xsolla catalog", Valid: true},
	})
	return id, err
}

// importItem creates or refreshes the product for one Xsolla item.
func importItem(ctx context.Context, q *db.Queries, typeID, adminID string, it payments.CatalogItem) (id string, created bool, err error) {
	name := truncate(it.Name, 255)
	if name == "" {
		name = it.SKU
	}
	short := sql.NullString{String: truncate(it.Description, 500), Valid: it.Description != ""}
	long := sql.NullString{String: truncate(it.Description, 20000), Valid: it.Description != ""}

	id, err = q.GetProductIDBySKU(ctx, sql.NullString{String: it.SKU, Valid: true})
	if err == nil {
		return id, false, q.UpdateProductFromXsolla(ctx, db.UpdateProductFromXsollaParams{
			Name: name, ShortDescription: short, Description: long,
			PriceMinor: it.PriceMinor, Currency: it.Currency, ID: id,
		})
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", false, err
	}
	id = auth.NewID()
	p := db.CreateProductParams{
		ID: id, ProductTypeID: typeID, Sku: sql.NullString{String: it.SKU, Valid: true},
		Name: name, Slug: truncate(slugify(name), 280), ShortDescription: short, Description: long,
		PriceMinor: it.PriceMinor, Currency: it.Currency, CreatedBy: adminID,
	}
	if p.Slug == "" {
		p.Slug = truncate(slugify(it.SKU), 280)
	}
	err = q.CreateProduct(ctx, p)
	if db.IsDuplicateKey(err) { // another product has this slug: add the SKU
		p.Slug = truncate(slugify(name+" "+it.SKU), 280)
		err = q.CreateProduct(ctx, p)
	}
	if err != nil {
		return "", false, err
	}
	if err := q.CreateInventory(ctx, db.CreateInventoryParams{ID: auth.NewID(), ProductID: id}); err != nil {
		return "", false, err
	}
	return id, true, nil
}

// importImage downloads an item image (HTTPS only, size-capped, checked by
// content) and stores it as the product's primary preview.
func (h *Handler) importImage(ctx context.Context, productID, url string) error {
	if !strings.HasPrefix(url, "https://") {
		return nil // no image, or not one we fetch
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := imageClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	br := bufio.NewReaderSize(res.Body, 4096)
	head, _ := br.Peek(512)
	mimeType := http.DetectContentType(head)
	ext, ok := imageTypes[mimeType]
	if !ok {
		return fmt.Errorf("not a PNG, JPEG, GIF or WebP image (%s)", mimeType)
	}
	mediaID := auth.NewID()
	key := "media/" + productID + "/" + mediaID + ext
	saved, err := h.store.Save(key, br, h.limit.MaxImageBytes)
	if err != nil {
		return err
	}
	m := db.CreateMediaParams{
		ID: mediaID, ProductID: productID, OriginalFilename: cleanFilename(url), StorageKey: key,
		MimeType: mimeType, FileSize: uint64(saved.Size), IsPrimary: true,
	}
	m.Width, m.Height = h.imageSize(key)
	if err := h.q.CreateMedia(ctx, m); err != nil {
		h.removeStored(key)
		return err
	}
	return nil
}

// truncate cuts s to at most n characters.
func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
