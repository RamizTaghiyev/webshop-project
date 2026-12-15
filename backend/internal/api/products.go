package api

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
)

// Image is a product picture. StorageKey is the file's key in storage; it becomes a URL
// once media serving exists.
type Image struct {
	URL        *string `json:"url"` // null until the image is a real upload
	StorageKey string  `json:"storage_key"`
	AltText    *string `json:"alt_text"`
}

// ProductSummary is one item of GET /api/products.
type ProductSummary struct {
	ID               string     `json:"id"`
	Name             string     `json:"name"`
	Slug             string     `json:"slug"`
	ShortDescription *string    `json:"short_description"`
	PriceMinor       int64      `json:"price_minor"`
	Currency         string     `json:"currency"`
	Type             Taxon      `json:"type"`
	StockAvailable   int64      `json:"stock_available"`
	PrimaryImage     *Image     `json:"primary_image"`
	PublishedAt      *time.Time `json:"published_at"`
}

// Taxon is a name + slug pair (product type, category or tag).
type Taxon struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

type ProductList struct {
	Items []ProductSummary `json:"items"`
	Total int64            `json:"total"`
	Page  int              `json:"page"`
	Limit int              `json:"limit"`
}

type MediaItem struct {
	ID         string  `json:"id"`
	URL        *string `json:"url"`
	StorageKey string  `json:"storage_key"`
	MimeType   string  `json:"mime_type"`
	Width      *int32  `json:"width"`
	Height     *int32  `json:"height"`
	AltText    *string `json:"alt_text"`
	IsPrimary  bool    `json:"is_primary"`
}

// ProductDetail is the body of GET /api/products/{slug}.
type ProductDetail struct {
	ID               string      `json:"id"`
	SKU              *string     `json:"sku"`
	Name             string      `json:"name"`
	Slug             string      `json:"slug"`
	ShortDescription *string     `json:"short_description"`
	Description      *string     `json:"description"`
	PriceMinor       int64       `json:"price_minor"`
	Currency         string      `json:"currency"`
	Type             Taxon       `json:"type"`
	StockAvailable   int64       `json:"stock_available"`
	PublishedAt      *time.Time  `json:"published_at"`
	Media            []MediaItem `json:"media"`
	Categories       []Taxon     `json:"categories"`
	Tags             []Taxon     `json:"tags"`
}

func (s *Server) handleListProducts(w http.ResponseWriter, r *http.Request) {
	p, err := parseListParams(r.URL.Query())
	if err != nil {
		badRequest(w, err.Error())
		return
	}
	out := ProductList{Items: []ProductSummary{}, Page: p.Page, Limit: p.Limit}

	search := booleanSearch(p.Q)
	if p.Q != "" && search == "" {
		// Only stopwords, short words or punctuation: nothing can match.
		writeJSON(w, http.StatusOK, out)
		return
	}

	ctx := r.Context()
	out.Total, err = s.q.CountPublishedProducts(ctx, db.CountPublishedProductsParams{
		TypeSlug: p.Type, CategorySlug: p.Category, TagSlug: p.Tag,
		Search: search, SearchExpr: search,
	})
	if err != nil {
		serverError(w, "count products", err)
		return
	}
	if out.Total == 0 || int64(p.offset()) >= out.Total {
		writeJSON(w, http.StatusOK, out)
		return
	}

	rows, err := s.q.ListPublishedProducts(ctx, db.ListPublishedProductsParams{
		TypeSlug: p.Type, CategorySlug: p.Category, TagSlug: p.Tag,
		Search: search, SearchExpr: search, Sort: p.Sort,
		Limit: int32(p.Limit), Offset: int32(p.offset()),
	})
	if err != nil {
		serverError(w, "list products", err)
		return
	}
	for _, row := range rows {
		item := ProductSummary{
			ID:               row.ID,
			Name:             row.Name,
			Slug:             row.Slug,
			ShortDescription: nullString(row.ShortDescription),
			PriceMinor:       row.PriceMinor,
			Currency:         row.Currency,
			Type:             Taxon{Name: row.TypeName, Slug: row.TypeSlug},
			StockAvailable:   row.StockAvailable,
			PublishedAt:      nullTime(row.PublishedAt),
		}
		if row.PrimaryImageKey.Valid {
			item.PrimaryImage = &Image{URL: mediaURL(row.PrimaryImageKey.String), StorageKey: row.PrimaryImageKey.String, AltText: nullString(row.PrimaryImageAlt)}
		}
		out.Items = append(out.Items, item)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetProduct(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	row, err := s.q.GetPublishedProductBySlug(ctx, r.PathValue("slug"))
	if errors.Is(err, sql.ErrNoRows) {
		notFound(w)
		return
	}
	if err != nil {
		serverError(w, "get product", err)
		return
	}

	media, err := s.q.ListProductMedia(ctx, row.ID)
	if err != nil {
		serverError(w, "list product media", err)
		return
	}
	cats, err := s.q.ListProductCategories(ctx, row.ID)
	if err != nil {
		serverError(w, "list product categories", err)
		return
	}
	tags, err := s.q.ListProductTags(ctx, row.ID)
	if err != nil {
		serverError(w, "list product tags", err)
		return
	}

	out := ProductDetail{
		ID:               row.ID,
		SKU:              nullString(row.Sku),
		Name:             row.Name,
		Slug:             row.Slug,
		ShortDescription: nullString(row.ShortDescription),
		Description:      nullString(row.Description),
		PriceMinor:       row.PriceMinor,
		Currency:         row.Currency,
		Type:             Taxon{Name: row.TypeName, Slug: row.TypeSlug},
		StockAvailable:   row.StockAvailable,
		PublishedAt:      nullTime(row.PublishedAt),
		Media:            make([]MediaItem, 0, len(media)),
		Categories:       make([]Taxon, 0, len(cats)),
		Tags:             make([]Taxon, 0, len(tags)),
	}
	for _, m := range media {
		out.Media = append(out.Media, MediaItem{
			ID: m.ID, URL: mediaURL(m.StorageKey), StorageKey: m.StorageKey, MimeType: m.MimeType,
			Width: nullInt32(m.Width), Height: nullInt32(m.Height),
			AltText: nullString(m.AltText), IsPrimary: m.IsPrimary,
		})
	}
	for _, c := range cats {
		out.Categories = append(out.Categories, Taxon{Name: c.Name, Slug: c.Slug})
	}
	for _, t := range tags {
		out.Tags = append(out.Tags, Taxon{Name: t.Name, Slug: t.Slug})
	}
	writeJSON(w, http.StatusOK, out)
}

func nullString(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	return &v.String
}

func nullInt32(v sql.NullInt32) *int32 {
	if !v.Valid {
		return nil
	}
	return &v.Int32
}

func nullTime(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	return &v.Time
}
