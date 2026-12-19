package integration

// Integration tests against a real MySQL. They need TEST_DB_DSN: a DSN for a user
// that may create databases, without a database name, for example the compose DB:
//
//	TEST_DB_DSN='root:<DB_ROOT_PASSWORD>@tcp(127.0.0.1:3307)/' go test ./...
//
// Each run creates a throwaway database, applies the migrations and the dev seed,
// and drops it at the end, so your dev data is never touched. Without TEST_DB_DSN
// these tests are skipped.

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/api"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/catalog"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/checkout"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/config"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

func TestMain(m *testing.M) {
	// bcrypt's work factor makes every password hash and login take a few seconds
	// under -race; the tests don't need it.
	auth.BcryptCost = bcrypt.MinCost
	os.Exit(m.Run())
}

func newTestServer(t *testing.T) http.Handler {
	t.Helper()
	return newTestHandler(t, newTestDB(t))
}

// newTestHandler serves conn with uploads going to a temporary directory.
func newTestHandler(t *testing.T, conn *sql.DB) http.Handler {
	t.Helper()
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Auth:    config.Auth{SessionTTL: time.Hour},
		Storage: config.Storage{MaxFileBytes: 1 << 20, MaxImageBytes: 256 << 10},
	}
	return api.NewServer(conn, cfg, store, nil, nil).Handler()
}

// dbSeq keeps the names of databases created at the same moment apart (the tests run in parallel).
var dbSeq atomic.Int64

// newTestDB creates a throwaway database with the migrations and the dev seed applied.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DB_DSN")
	if dsn == "" {
		t.Skip("TEST_DB_DSN not set; skipping MySQL integration test")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatalf("parse TEST_DB_DSN: %v", err)
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	// UTC session, as in config.DB.DSN.
	cfg.Params = map[string]string{"time_zone": "'+00:00'"}
	cfg.InterpolateParams = true // as in config.DB.DSN
	cfg.MultiStatements = true   // migration and seed files hold many statements

	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })

	name := fmt.Sprintf("webshop_test_%d_%d", time.Now().UnixNano(), dbSeq.Add(1))
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP DATABASE " + name); err != nil {
			t.Logf("drop test database %s: %v", name, err)
		}
	})

	cfg.DBName = name
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })

	migrations, err := filepath.Glob("../../db/migrations/*.up.sql")
	if err != nil || len(migrations) == 0 {
		t.Fatalf("no migrations found (err=%v)", err)
	}
	sort.Strings(migrations)
	for _, f := range append(migrations, "../../db/seed/dev.sql") {
		body, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(string(body)); err != nil {
			t.Fatalf("apply %s: %v", filepath.Base(f), err)
		}
	}
	return conn
}

// orderHarness buys through POST /api/checkout and pays through the fake provider.
type orderHarness struct {
	authHarness
	srv  *api.Server
	fake *payments.Fake
}

func newOrderHarness(t *testing.T, conn *sql.DB, srv *api.Server, fake *payments.Fake) orderHarness {
	return orderHarness{authHarness: authHarness{t: t, conn: conn, h: srv.Handler()}, srv: srv, fake: fake}
}

func (o orderHarness) buy(ids ...string) checkout.Response {
	o.t.Helper()
	rec := o.do("POST", checkoutURL, checkoutBody("buyer@example.com", ids...), "")
	o.expect(rec, 201, "checkout")
	return decode[checkout.Response](o.t, rec)
}

// providerID is the Xsolla (fake) order id saved for one of our orders.
func (o orderHarness) providerID(orderID string) string {
	o.t.Helper()
	ord, err := db.New(o.conn).GetOrder(context.Background(), orderID)
	if err != nil || !ord.PaymentOrderID.Valid {
		o.t.Fatalf("order %s: payment order id %+v, err %v", orderID, ord.PaymentOrderID, err)
	}
	return ord.PaymentOrderID.String
}

// poll runs the sweeper's poll as if it were now.
func (o orderHarness) poll() { o.t.Helper(); o.pollAt(time.Now()) }

// pollLater polls as if pastBackoff had passed, so EXPIRED and PAID orders
// (polled again only after a back-off) are polled too.
func (o orderHarness) pollLater() { o.t.Helper(); o.pollAt(time.Now().Add(pastBackoff)) }

// pastBackoff is longer than the longest poll back-off (30 min).
const pastBackoff = 31 * time.Minute

// pollAt runs the sweeper's poll as if it were at.
func (o orderHarness) pollAt(at time.Time) {
	o.t.Helper()
	if failed, err := o.srv.PollOrders(context.Background(), at); err != nil || failed != 0 {
		o.t.Fatalf("poll: %d failed, err %v", failed, err)
	}
}

// pay marks the order paid at the provider and polls until we see it (also for
// an EXPIRED order: a late payment).
func (o orderHarness) pay(orderID string) {
	o.t.Helper()
	o.fake.SetStatus(o.providerID(orderID), payments.StatusPaid)
	o.pollLater()
	if st := orderStatus(o.t, o.conn, orderID); st != db.OrderPaid {
		o.t.Fatalf("order %s = %s after payment", orderID, st)
	}
}

func get[T any](t *testing.T, h http.Handler, path string, wantStatus int) T {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != wantStatus {
		t.Fatalf("GET %s: status %d, want %d; body: %s", path, rec.Code, wantStatus, rec.Body)
	}
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("GET %s: decode: %v; body: %s", path, err, rec.Body)
	}
	return v
}

func slugs(items []catalog.ProductSummary) []string {
	out := make([]string, len(items))
	for i, p := range items {
		out[i] = p.Slug
	}
	return out
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		if seen[s]--; seen[s] < 0 {
			return false
		}
	}
	return true
}

// The expectations below follow db/seed/dev.sql: 8 published products and 1 draft.
func TestCatalogIntegration(t *testing.T) {
	t.Parallel() // each test has its own database
	h := newTestServer(t)

	t.Run("health", func(t *testing.T) {
		got := get[map[string]string](t, h, "/api/health", http.StatusOK)
		if got["status"] != "ok" || got["db"] != "ok" {
			t.Fatalf("health = %v", got)
		}
	})

	t.Run("list defaults: published only, newest first", func(t *testing.T) {
		got := get[catalog.ProductList](t, h, "/api/products", http.StatusOK)
		if got.Total != 8 || len(got.Items) != 8 || got.Page != 1 || got.Limit != 20 {
			t.Fatalf("total=%d items=%d page=%d limit=%d", got.Total, len(got.Items), got.Page, got.Limit)
		}
		if got.Items[0].Slug != "forest-starter-bundle" || got.Items[7].Slug != "low-poly-tree-pack" {
			t.Fatalf("order = %v", slugs(got.Items))
		}
		for _, p := range got.Items {
			if p.Slug == "dragon-wip" {
				t.Fatal("draft product listed")
			}
		}
	})

	t.Run("filters and search", func(t *testing.T) {
		tests := []struct {
			query string
			want  []string
		}{
			{"type=audio", []string{"ambient-forest-loop", "synthwave-battle-theme"}},
			{"category=game-assets", []string{"low-poly-tree-pack", "sci-fi-cargo-ship", "low-poly-knight"}},
			{"category=retired", nil}, // inactive category
			{"tag=nature", []string{"low-poly-tree-pack", "ambient-forest-loop", "mossy-stone-textures", "forest-starter-bundle"}},
			{"type=3d-model&tag=low-poly", []string{"low-poly-tree-pack", "low-poly-knight"}},
			{"q=tree", []string{"low-poly-tree-pack", "forest-starter-bundle"}},
			{"q=Low+Poly", []string{"low-poly-tree-pack", "low-poly-knight", "blender-low-poly-guide"}},
			{"q=synth", []string{"synthwave-battle-theme"}}, // prefix match
			{"q=forest&type=audio", []string{"ambient-forest-loop"}},
			{"q=dragon", nil}, // draft
			{"q=the", nil},    // only a stopword
			{"type=nope", nil},
		}
		for _, tt := range tests {
			got := get[catalog.ProductList](t, h, "/api/products?"+tt.query, http.StatusOK)
			if !sameSet(slugs(got.Items), tt.want) || got.Total != int64(len(tt.want)) {
				t.Errorf("%s: got %v (total %d), want %v", tt.query, slugs(got.Items), got.Total, tt.want)
			}
		}
	})

	t.Run("sort", func(t *testing.T) {
		asc := get[catalog.ProductList](t, h, "/api/products?sort=price_asc", http.StatusOK)
		desc := get[catalog.ProductList](t, h, "/api/products?sort=price_desc", http.StatusOK)
		for i := 1; i < len(asc.Items); i++ {
			if asc.Items[i-1].PriceMinor > asc.Items[i].PriceMinor {
				t.Fatalf("price_asc not sorted: %v", slugs(asc.Items))
			}
			if desc.Items[i-1].PriceMinor < desc.Items[i].PriceMinor {
				t.Fatalf("price_desc not sorted: %v", slugs(desc.Items))
			}
		}
	})

	t.Run("pagination", func(t *testing.T) {
		seen := map[string]bool{}
		for page := 1; page <= 3; page++ {
			got := get[catalog.ProductList](t, h, fmt.Sprintf("/api/products?limit=3&page=%d", page), http.StatusOK)
			want := []int{3, 3, 2}[page-1]
			if got.Total != 8 || len(got.Items) != want {
				t.Fatalf("page %d: total=%d items=%d, want 8/%d", page, got.Total, len(got.Items), want)
			}
			for _, p := range got.Items {
				if seen[p.Slug] {
					t.Fatalf("page %d repeats %s", page, p.Slug)
				}
				seen[p.Slug] = true
			}
		}
		past := get[catalog.ProductList](t, h, "/api/products?limit=3&page=4", http.StatusOK)
		if past.Total != 8 || len(past.Items) != 0 {
			t.Fatalf("past last page: total=%d items=%d", past.Total, len(past.Items))
		}
	})

	t.Run("stock and primary image", func(t *testing.T) {
		got := get[catalog.ProductList](t, h, "/api/products", http.StatusOK)
		bySlug := map[string]catalog.ProductSummary{}
		for _, p := range got.Items {
			bySlug[p.Slug] = p
		}
		// stock_available = total - reserved - sold
		for slug, want := range map[string]int64{"sci-fi-cargo-ship": 3, "low-poly-knight": 0, "low-poly-tree-pack": 22} {
			if bySlug[slug].StockAvailable != want {
				t.Errorf("%s stock_available = %d, want %d", slug, bySlug[slug].StockAvailable, want)
			}
		}
		if img := bySlug["low-poly-tree-pack"].PrimaryImage; img == nil || img.StorageKey != "seed/media/low-poly-tree-pack.png" {
			t.Errorf("tree pack primary image = %+v", img)
		}
		if bySlug["low-poly-knight"].PrimaryImage != nil {
			t.Error("knight should have no primary image")
		}
	})

	t.Run("bad params", func(t *testing.T) {
		got := get[errorResponse](t, h, "/api/products?sort=random", http.StatusBadRequest)
		if got.Error == "" {
			t.Fatal("empty error message")
		}
	})

	t.Run("product detail", func(t *testing.T) {
		p := get[catalog.ProductDetail](t, h, "/api/products/low-poly-tree-pack", http.StatusOK)
		if p.Name != "Low-poly Tree Pack" || p.PriceMinor != 1200 || p.Currency != "USD" || p.Type.Slug != "3d-model" || p.StockAvailable != 22 {
			t.Fatalf("detail = %+v", p)
		}
		if len(p.Media) != 2 || !p.Media[0].IsPrimary {
			t.Errorf("media = %+v (want 2, primary first)", p.Media)
		}
		if len(p.Categories) != 2 || len(p.Tags) != 2 {
			t.Errorf("categories=%v tags=%v", p.Categories, p.Tags)
		}

		guide := get[catalog.ProductDetail](t, h, "/api/products/blender-low-poly-guide", http.StatusOK)
		if len(guide.Categories) != 1 || guide.Categories[0].Slug != "learning" {
			t.Errorf("guide categories = %v (inactive category must be hidden)", guide.Categories)
		}
		if guide.Media == nil || len(guide.Media) != 0 {
			t.Errorf("guide media = %v, want []", guide.Media)
		}
	})

	t.Run("detail 404 for drafts and unknown slugs", func(t *testing.T) {
		get[errorResponse](t, h, "/api/products/dragon-wip", http.StatusNotFound)
		get[errorResponse](t, h, "/api/products/does-not-exist", http.StatusNotFound)
	})

	t.Run("product types and categories", func(t *testing.T) {
		types := get[struct{ Items []catalog.ProductType }](t, h, "/api/product-types", http.StatusOK)
		if len(types.Items) != 5 {
			t.Errorf("product types = %d, want 5", len(types.Items))
		}
		cats := get[struct{ Items []catalog.Category }](t, h, "/api/categories", http.StatusOK)
		if len(cats.Items) != 5 {
			t.Errorf("categories = %d, want 5 (inactive excluded)", len(cats.Items))
		}
		for _, c := range cats.Items {
			if c.Slug == "environments" && (c.ParentID == nil || *c.ParentID != "c0000000-0000-4000-8000-000000000001") {
				t.Errorf("environments parent = %v", c.ParentID)
			}
		}
	})
}

// errorResponse is the body of every non-2xx API response.
type errorResponse struct {
	Error string `json:"error"`
}
