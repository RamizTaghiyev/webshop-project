package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/admin"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/catalog"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
)

// upload sends a multipart request with a "file" part and text fields.
func (a authHarness) upload(path, cookie, filename string, content []byte, fields map[string]string) *httptest.ResponseRecorder {
	a.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", filename)
	fw.Write(content)
	mw.Close()
	req := httptest.NewRequest("POST", path, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: admin.SessionCookie, Value: cookie})
	rec := httptest.NewRecorder()
	a.h.ServeHTTP(rec, req)
	return rec
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Seed ids (db/seed/dev.sql).
const (
	seedType3D      = "b0000000-0000-4000-8000-000000000001"
	seedCategoryEnv = "c0000000-0000-4000-8000-000000000002"
)

func TestAdminCatalogIntegration(t *testing.T) {
	t.Parallel() // each test has its own database
	conn := newTestDB(t)
	a := authHarness{t: t, conn: conn, h: newTestHandler(t, conn)}
	ctx := context.Background()

	// A plain ADMIN (not superadmin) manages the catalog.
	hash, _ := auth.HashPassword("editor-password")
	if err := db.New(conn).CreateAdmin(ctx, db.CreateAdminParams{
		ID: auth.NewID(), Username: "editor", Email: "editor@example.com", PasswordHash: hash, Role: auth.RoleAdmin,
	}); err != nil {
		t.Fatal(err)
	}
	a.expect(a.do("GET", "/api/admin/products", "", ""), 401, "signed out")
	c := a.login("editor", "editor-password")

	t.Run("product types", func(t *testing.T) {
		rec := a.do("POST", "/api/admin/product-types", `{"name":"Font Files","description":"TTF and OTF"}`, c)
		a.expect(rec, 201, "create type")
		pt := decode[admin.ProductType](t, rec)
		if pt.Slug != "font-files" || !pt.IsActive {
			t.Fatalf("type = %+v", pt)
		}
		a.expect(a.do("POST", "/api/admin/product-types", `{"name":"Fonts","slug":"font-files"}`, c), 409, "duplicate slug")
		a.expect(a.do("POST", "/api/admin/product-types", `{"slug":"x"}`, c), 400, "missing name")
		a.expect(a.do("POST", "/api/admin/product-types", `{"name":"X","slug":"Bad Slug"}`, c), 400, "bad slug")

		pt = decode[admin.ProductType](t, a.do("PATCH", "/api/admin/product-types/"+pt.ID, `{"is_active":false,"description":null}`, c))
		if pt.IsActive || pt.Description != nil || pt.Name != "Font Files" {
			t.Fatalf("patched type = %+v", pt)
		}
		a.expect(a.do("DELETE", "/api/admin/product-types/"+seedType3D, "", c), 409, "delete used type")
		a.expect(a.do("DELETE", "/api/admin/product-types/"+pt.ID, "", c), 204, "delete unused type")
		a.expect(a.do("DELETE", "/api/admin/product-types/"+pt.ID, "", c), 404, "delete again")
	})

	t.Run("categories", func(t *testing.T) {
		parent := decode[admin.Category](t, a.do("POST", "/api/admin/categories", `{"name":"Music"}`, c))
		rec := a.do("POST", "/api/admin/categories", `{"name":"Ambient","parent_id":"`+parent.ID+`","sort_order":2}`, c)
		a.expect(rec, 201, "create child")
		child := decode[admin.Category](t, rec)
		if child.ParentID == nil || *child.ParentID != parent.ID || child.SortOrder != 2 {
			t.Fatalf("child = %+v", child)
		}
		a.expect(a.do("PATCH", "/api/admin/categories/"+parent.ID, `{"parent_id":"`+child.ID+`"}`, c), 400, "cycle")
		a.expect(a.do("PATCH", "/api/admin/categories/"+parent.ID, `{"parent_id":"`+parent.ID+`"}`, c), 400, "self parent")
		a.expect(a.do("POST", "/api/admin/categories", `{"name":"Orphan","parent_id":"`+auth.NewID()+`"}`, c), 400, "unknown parent")
		a.expect(a.do("POST", "/api/admin/categories", `{"name":"Neg","sort_order":-1}`, c), 400, "negative sort")
		a.expect(a.do("DELETE", "/api/admin/categories/"+parent.ID, "", c), 409, "delete parent with child")
		a.expect(a.do("DELETE", "/api/admin/categories/"+child.ID, "", c), 204, "delete child")
		a.expect(a.do("DELETE", "/api/admin/categories/"+parent.ID, "", c), 204, "delete parent")
	})

	var tagID string
	t.Run("tags", func(t *testing.T) {
		tag := decode[admin.Tag](t, a.do("POST", "/api/admin/tags", `{"name":"Retro Wave"}`, c))
		if tag.Slug != "retro-wave" {
			t.Fatalf("tag = %+v", tag)
		}
		tag = decode[admin.Tag](t, a.do("PATCH", "/api/admin/tags/"+tag.ID, `{"name":"Retrowave","slug":"retrowave"}`, c))
		if tag.Name != "Retrowave" || tag.Slug != "retrowave" {
			t.Fatalf("renamed tag = %+v", tag)
		}
		tagID = tag.ID
		list := decode[struct{ Items []admin.Tag }](t, a.do("GET", "/api/admin/tags", "", c))
		if len(list.Items) < 2 {
			t.Fatalf("tags = %+v", list.Items)
		}
	})

	var p admin.Product
	t.Run("create product", func(t *testing.T) {
		body := `{"name":"Neon Grid Pack","price_minor":1500,"currency":"eur","product_type_id":"` + seedType3D +
			`","category_ids":["` + seedCategoryEnv + `","` + seedCategoryEnv + `"],"tag_ids":["` + tagID + `"],"stock_total":5}`
		rec := a.do("POST", "/api/admin/products", body, c)
		a.expect(rec, 201, "create product")
		p = decode[admin.Product](t, rec)
		if p.Status != "DRAFT" || p.Slug != "neon-grid-pack" || p.Currency != "EUR" || p.Stock.Total != 5 ||
			p.Stock.Available != 5 || len(p.Categories) != 1 || len(p.Tags) != 1 || p.PublishedAt != nil {
			t.Fatalf("product = %+v", p)
		}
		for name, body := range map[string]string{
			"missing price":  `{"name":"X","product_type_id":"` + seedType3D + `"}`,
			"negative price": `{"name":"X","price_minor":-1,"product_type_id":"` + seedType3D + `"}`,
			"unknown type":   `{"name":"X","price_minor":1,"product_type_id":"` + auth.NewID() + `"}`,
			"unknown tag":    `{"name":"X","price_minor":1,"product_type_id":"` + seedType3D + `","tag_ids":["` + auth.NewID() + `"]}`,
			"bad currency":   `{"name":"X","price_minor":1,"currency":"EURO","product_type_id":"` + seedType3D + `"}`,
		} {
			a.expect(a.do("POST", "/api/admin/products", body, c), 400, name)
		}
		a.expect(a.do("POST", "/api/admin/products", `{"name":"Neon Grid Pack","price_minor":1,"product_type_id":"`+seedType3D+`"}`, c), 409, "duplicate slug")
		a.expect(a.do("GET", "/api/products/neon-grid-pack", "", ""), 404, "draft is not public")
	})

	t.Run("update product", func(t *testing.T) {
		u := decode[admin.Product](t, a.do("PATCH", "/api/admin/products/"+p.ID, `{"name":"Neon Grid Pack Deluxe","sku":"NGP-1","tag_ids":[]}`, c))
		if u.Name != "Neon Grid Pack Deluxe" || u.Slug != "neon-grid-pack" || u.SKU == nil || len(u.Tags) != 0 || len(u.Categories) != 1 {
			t.Fatalf("updated = %+v", u)
		}
		a.expect(a.do("PATCH", "/api/admin/products/"+p.ID, `{"stock_total":9}`, c), 400, "stock via patch")
		a.expect(a.do("PATCH", "/api/admin/products/"+p.ID, `{"name":""}`, c), 400, "empty name")
		a.expect(a.do("PATCH", "/api/admin/products/"+auth.NewID(), `{"name":"X"}`, c), 404, "unknown product")
		a.expect(a.do("POST", "/api/admin/products/"+p.ID+"/status", `{"status":"PUBLISHED"}`, c), 409, "publish without a file")
	})

	var primaryID, secondID string
	t.Run("media", func(t *testing.T) {
		rec := a.upload("/api/admin/products/"+p.ID+"/media", c, "grid.png", pngBytes(t, 3, 2), map[string]string{"alt_text": "Grid"})
		a.expect(rec, 201, "upload image")
		m := decode[admin.Media](t, rec)
		if !m.IsPrimary || m.Width == nil || *m.Width != 3 || *m.Height != 2 || m.MimeType != "image/png" || m.URL == nil {
			t.Fatalf("media = %+v", m)
		}
		primaryID = m.ID

		m2 := decode[admin.Media](t, a.upload("/api/admin/products/"+p.ID+"/media", c, "b.png", pngBytes(t, 4, 4), nil))
		if m2.IsPrimary {
			t.Fatal("second image became primary")
		}
		secondID = m2.ID
		a.expect(a.upload("/api/admin/products/"+p.ID+"/media", c, "x.png", []byte("not an image at all"), nil), 415, "text as image")
		big := append(pngBytes(t, 1, 1), make([]byte, 300<<10)...)
		a.expect(a.upload("/api/admin/products/"+p.ID+"/media", c, "big.png", big, nil), 413, "image too large")
		a.expect(a.upload("/api/admin/products/"+auth.NewID()+"/media", c, "a.png", pngBytes(t, 1, 1), nil), 404, "unknown product")

		got := a.do("GET", *m.URL, "", "")
		a.expect(got, 200, "public media")
		if got.Header().Get("Content-Type") != "image/png" || !bytes.Equal(got.Body.Bytes(), pngBytes(t, 3, 2)) {
			t.Fatalf("served media: %v", got.Header())
		}
		a.expect(a.do("GET", "/api/media/%2e%2e/%2e%2e/etc/passwd", "", ""), 404, "path traversal")

		m2 = decode[admin.Media](t, a.do("PATCH", "/api/admin/media/"+secondID, `{"is_primary":true,"alt_text":"Second"}`, c))
		if !m2.IsPrimary {
			t.Fatal("not primary after patch")
		}
		full := decode[admin.Product](t, a.do("GET", "/api/admin/products/"+p.ID, "", c))
		primaries := 0
		for _, m := range full.Media {
			if m.IsPrimary {
				primaries++
			}
		}
		if primaries != 1 || full.Media[0].ID != secondID {
			t.Fatalf("media after switch: %+v", full.Media)
		}
		a.expect(a.do("DELETE", "/api/admin/media/"+secondID, "", c), 204, "delete primary")
		full = decode[admin.Product](t, a.do("GET", "/api/admin/products/"+p.ID, "", c))
		if len(full.Media) != 1 || !full.Media[0].IsPrimary || full.Media[0].ID != primaryID {
			t.Fatalf("after delete: %+v", full.Media)
		}
	})

	var fileID string
	zip := append([]byte("PK\x03\x04"), bytes.Repeat([]byte("data"), 1000)...)
	t.Run("files", func(t *testing.T) {
		rec := a.upload("/api/admin/products/"+p.ID+"/files", c, "../Neon Pack.ZIP", zip, nil)
		a.expect(rec, 201, "upload file")
		f := decode[admin.File](t, rec)
		sum := sha256.Sum256(zip)
		if f.FileExtension != "zip" || f.MimeType != "application/zip" || f.AccessLevel != "PURCHASE_REQUIRED" ||
			f.ChecksumSHA256 == nil || *f.ChecksumSHA256 != hex.EncodeToString(sum[:]) ||
			f.OriginalFilename != "Neon Pack.ZIP" || f.FileSize != uint64(len(zip)) || f.UploadStatus != "READY" {
			t.Fatalf("file = %+v", f)
		}
		fileID = f.ID
		a.expect(a.upload("/api/admin/products/"+p.ID+"/files", c, "a.zip", zip, map[string]string{"access_level": "EVERYONE"}), 400, "bad access level")
		a.expect(a.upload("/api/admin/products/"+p.ID+"/files", c, "empty.zip", nil, nil), 400, "empty file")
		a.expect(a.upload("/api/admin/products/"+p.ID+"/files", c, "big.zip", make([]byte, 2<<20), nil), 413, "file too large")

		dl := a.do("GET", "/api/admin/files/"+fileID+"/download", "", c)
		a.expect(dl, 200, "download")
		if !bytes.Equal(dl.Body.Bytes(), zip) || !strings.Contains(dl.Header().Get("Content-Disposition"), "attachment") {
			t.Fatalf("download headers %v", dl.Header())
		}
		a.expect(a.do("GET", "/api/admin/files/"+fileID+"/download", "", ""), 401, "download signed out")
		a.expect(a.do("GET", "/api/media/"+strings.TrimPrefix(f.StorageKey, "files/"), "", ""), 404, "product file not public")
	})

	t.Run("publish", func(t *testing.T) {
		u := decode[admin.Product](t, a.do("POST", "/api/admin/products/"+p.ID+"/status", `{"status":"published"}`, c))
		if u.Status != "PUBLISHED" || u.PublishedAt == nil {
			t.Fatalf("published = %+v", u)
		}
		pub := get[catalog.ProductDetail](t, a.h, "/api/products/neon-grid-pack", 200)
		if pub.StockAvailable != 5 || len(pub.Media) != 1 || pub.Media[0].URL == nil {
			t.Fatalf("public product = %+v", pub)
		}
		list := get[catalog.ProductList](t, a.h, "/api/products?q=neon", 200)
		if list.Total != 1 || list.Items[0].PrimaryImage == nil || list.Items[0].PrimaryImage.URL == nil {
			t.Fatalf("public list = %+v", list)
		}
		a.expect(a.do("DELETE", "/api/admin/files/"+fileID, "", c), 409, "delete last file of published product")
		a.expect(a.do("PATCH", "/api/admin/files/"+fileID, `{"access_level":"PUBLIC"}`, c), 409, "hide last file of published product")
		a.expect(a.do("DELETE", "/api/admin/products/"+p.ID, "", c), 409, "delete published product")
	})

	t.Run("inventory", func(t *testing.T) {
		u := decode[admin.Product](t, a.do("PUT", "/api/admin/products/"+p.ID+"/inventory", `{"stock_total":3}`, c))
		if u.Stock.Total != 3 || u.Stock.Available != 3 {
			t.Fatalf("stock = %+v", u.Stock)
		}
		a.expect(a.do("PUT", "/api/admin/products/"+p.ID+"/inventory", `{"stock_total":3}`, c), 200, "same total again")
		if _, err := conn.Exec("UPDATE product_inventory SET stock_reserved = 1, stock_sold = 2 WHERE product_id = ?", p.ID); err != nil {
			t.Fatal(err)
		}
		a.expect(a.do("PUT", "/api/admin/products/"+p.ID+"/inventory", `{"stock_total":2}`, c), 409, "below reserved+sold")
		a.expect(a.do("PUT", "/api/admin/products/"+p.ID+"/inventory", `{"stock_total":-1}`, c), 400, "negative")
		a.expect(a.do("PUT", "/api/admin/products/"+p.ID+"/inventory", `{}`, c), 400, "missing")
		u = decode[admin.Product](t, a.do("PUT", "/api/admin/products/"+p.ID+"/inventory", `{"stock_total":10}`, c))
		if u.Stock.Available != 7 {
			t.Fatalf("stock = %+v", u.Stock)
		}
	})

	t.Run("archive and delete", func(t *testing.T) {
		u := decode[admin.Product](t, a.do("POST", "/api/admin/products/"+p.ID+"/status", `{"status":"ARCHIVED"}`, c))
		a.expect(a.do("GET", "/api/products/neon-grid-pack", "", ""), 404, "archived is not public")
		firstPublished := *u.PublishedAt

		u = decode[admin.Product](t, a.do("POST", "/api/admin/products/"+p.ID+"/status", `{"status":"PUBLISHED"}`, c))
		if !u.PublishedAt.Equal(firstPublished) {
			t.Fatalf("published_at moved on re-publish: %v -> %v", firstPublished, u.PublishedAt)
		}
		list := decode[struct {
			Items []admin.ProductSummary
			Total int64
		}](t, a.do("GET", "/api/admin/products?status=published&q=deluxe", "", c))
		if list.Total != 1 || list.Items[0].ID != p.ID {
			t.Fatalf("admin list = %+v", list)
		}
		a.expect(a.do("GET", "/api/admin/products?status=SOLD", "", c), 400, "bad status filter")

		a.do("POST", "/api/admin/products/"+p.ID+"/status", `{"status":"DRAFT"}`, c)
		full := decode[admin.Product](t, a.do("GET", "/api/admin/products/"+p.ID, "", c))
		a.expect(a.do("DELETE", "/api/admin/products/"+p.ID, "", c), 204, "delete draft")
		a.expect(a.do("GET", "/api/admin/products/"+p.ID, "", c), 404, "deleted")
		a.expect(a.do("GET", *full.Media[0].URL, "", ""), 404, "media file removed from storage")
	})

	t.Run("audit log", func(t *testing.T) {
		rows, err := conn.Query("SELECT action, COUNT(*) FROM audit_logs WHERE action <> 'admin.login' GROUP BY action")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		got := map[string]int{}
		for rows.Next() {
			var action string
			var n int
			if err := rows.Scan(&action, &n); err != nil {
				t.Fatal(err)
			}
			got[action] = n
		}
		want := map[string]int{
			"product_type.create": 1, "product_type.update": 1, "product_type.delete": 1,
			"category.create": 2, "category.delete": 2,
			"tag.create": 1, "tag.update": 1,
			"product.create": 1, "product.update": 1, "product.status": 4, "product.delete": 1,
			"inventory.update": 3,
			"media.create":     2, "media.update": 1, "media.delete": 1,
			"file.create": 1,
		}
		for action, n := range want {
			if got[action] != n {
				t.Errorf("audit %s: %d rows, want %d", action, got[action], n)
			}
		}
		if len(got) != len(want) {
			t.Errorf("audit actions = %v", got)
		}
	})
}
