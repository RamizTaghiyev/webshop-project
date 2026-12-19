package integration

import (
	"context"
	"testing"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/admin"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

func TestXsollaImportIntegration(t *testing.T) {
	t.Parallel() // each test has its own database
	conn := newTestDB(t)
	ctx := context.Background()
	fake := &payments.Fake{Items: []payments.CatalogItem{
		{SKU: "lootbox_0", Name: "Xsolla Loot Box", Description: "A box full of treasures", PriceMinor: 999, Currency: "USD"},
		{SKU: "MDL-TREE-01", Name: "Tree Pack from Xsolla", PriceMinor: 1500, Currency: "USD"}, // a SKU we already sell
	}}
	srv := newCheckoutServer(t, conn, fake)
	a := authHarness{t: t, conn: conn, h: srv.Handler()}

	hash, _ := auth.HashPassword("editor-password")
	if err := db.New(conn).CreateAdmin(ctx, db.CreateAdminParams{
		ID: auth.NewID(), Username: "editor", Email: "editor@example.com", PasswordHash: hash, Role: auth.RoleAdmin,
	}); err != nil {
		t.Fatal(err)
	}
	a.expect(a.do("POST", "/api/admin/xsolla/import", "", ""), 401, "signed out")
	c := a.login("editor", "editor-password")

	var lootID string
	t.Run("first import creates and updates", func(t *testing.T) {
		rec := a.do("POST", "/api/admin/xsolla/import", "", c)
		a.expect(rec, 200, "import")
		res := decode[admin.ImportResult](t, rec)
		if res.Created != 1 || res.Updated != 1 || len(res.Items) != 2 || res.Items[0].Action != "created" {
			t.Fatalf("result = %+v", res)
		}
		lootID = res.Items[0].ProductID
		p := decode[admin.Product](t, a.do("GET", "/api/admin/products/"+lootID, "", c))
		if p.Status != "DRAFT" || p.SKU == nil || *p.SKU != "lootbox_0" || p.PriceMinor != 999 ||
			p.Slug != "xsolla-loot-box" || p.Type.Slug != "xsolla-items" || p.Stock.Total != 0 {
			t.Fatalf("imported product = %+v", p)
		}
		tree := decode[admin.Product](t, a.do("GET", "/api/admin/products/"+seedTree, "", c))
		if tree.Name != "Tree Pack from Xsolla" || tree.PriceMinor != 1500 || tree.Status != "PUBLISHED" || tree.Stock.Total != 25 {
			t.Fatalf("refreshed product = %+v", tree)
		}
	})

	t.Run("second import only updates", func(t *testing.T) {
		fake.Items[0].PriceMinor = 1299
		res := decode[admin.ImportResult](t, a.do("POST", "/api/admin/xsolla/import", "", c))
		if res.Created != 0 || res.Updated != 2 {
			t.Fatalf("result = %+v", res)
		}
		p := decode[admin.Product](t, a.do("GET", "/api/admin/products/"+lootID, "", c))
		if p.PriceMinor != 1299 {
			t.Fatalf("price after re-import = %d", p.PriceMinor)
		}
	})

	t.Run("provider down", func(t *testing.T) {
		fake.Fail = true
		defer func() { fake.Fail = false }()
		a.expect(a.do("POST", "/api/admin/xsolla/import", "", c), 502, "import while Xsolla is down")
	})
}
