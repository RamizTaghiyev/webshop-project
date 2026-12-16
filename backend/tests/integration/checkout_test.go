package integration

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/api"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/checkout"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/config"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

// Seed products (db/seed/dev.sql), all USD.
const (
	seedTree    = "e0000000-0000-4000-8000-000000000001" // 1200, 25 total, 3 sold
	seedShip    = "e0000000-0000-4000-8000-000000000002" // 3900, 10 total, 2 reserved, 5 sold
	seedKnight  = "e0000000-0000-4000-8000-000000000003" // sold out (5 of 5)
	seedProd7   = "e0000000-0000-4000-8000-000000000007" // 15 total
	seedDraft   = "e0000000-0000-4000-8000-000000000009" // DRAFT
	seedProd4   = "e0000000-0000-4000-8000-000000000004" // 50 total
	seedProd6   = "e0000000-0000-4000-8000-000000000006"
	seedProd8   = "e0000000-0000-4000-8000-000000000008"
	checkoutURL = "/api/checkout"
	webhookURL  = "/api/stripe/webhook"
)

func newCheckoutServer(t *testing.T, conn *sql.DB, pay payments.Provider) *api.Server {
	t.Helper()
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return api.NewServer(conn, config.Config{Auth: config.Auth{SessionTTL: time.Hour}}, store, pay)
}

type stock struct{ reserved, sold int }

func stockOf(t *testing.T, conn *sql.DB, productID string) stock {
	t.Helper()
	var s stock
	if err := conn.QueryRow("SELECT stock_reserved, stock_sold FROM product_inventory WHERE product_id = ?", productID).
		Scan(&s.reserved, &s.sold); err != nil {
		t.Fatal(err)
	}
	return s
}

func orderStatus(t *testing.T, conn *sql.DB, orderID string) string {
	t.Helper()
	var st string
	if err := conn.QueryRow("SELECT status FROM orders WHERE id = ?", orderID).Scan(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func checkoutBody(email string, ids ...string) string {
	b, _ := json.Marshal(map[string]any{"email": email, "product_ids": ids})
	return string(b)
}

func TestCheckoutIntegration(t *testing.T) {
	conn := newTestDB(t)
	ctx := context.Background()
	fake := &payments.Fake{}
	srv := newCheckoutServer(t, conn, fake)
	q := db.New(conn)
	a := authHarness{t: t, conn: conn, h: srv.Handler()}

	buy := func(ids ...string) checkout.Response {
		t.Helper()
		rec := a.do("POST", checkoutURL, checkoutBody("buyer@example.com", ids...), "")
		a.expect(rec, 201, "checkout")
		return decode[checkout.Response](t, rec)
	}
	hook := func(ev payments.Event, sig string) {
		t.Helper()
		b, _ := json.Marshal(ev)
		a.expect(a.do("POST", webhookURL, string(b), "", "Stripe-Signature", sig), 200, "webhook")
	}
	session := func(orderID string) string { return "cs_fake_" + orderID }

	t.Run("not configured", func(t *testing.T) {
		h := authHarness{t: t, conn: conn, h: newTestHandler(t, conn)}
		h.expect(h.do("POST", checkoutURL, checkoutBody("buyer@example.com", seedTree), ""), 503, "checkout")
		h.expect(h.do("POST", webhookURL, `{}`, ""), 503, "webhook")
	})

	t.Run("validation", func(t *testing.T) {
		many := make([]string, checkout.MaxItems+1)
		for i := range many {
			many[i] = fmt.Sprintf("id-%d", i)
		}
		for name, body := range map[string]string{
			"no email":       checkoutBody("", seedTree),
			"bad email":      checkoutBody("not-an-email", seedTree),
			"display name":   checkoutBody("Bob <bob@example.com>", seedTree),
			"no products":    checkoutBody("buyer@example.com"),
			"blank products": checkoutBody("buyer@example.com", " ", ""),
			"too many":       checkoutBody("buyer@example.com", many...),
			"unknown field":  `{"email":"buyer@example.com","product_ids":["x"],"qty":2}`,
		} {
			a.expect(a.do("POST", checkoutURL, body, ""), 400, name)
		}
		a.expect(a.do("POST", checkoutURL, checkoutBody("buyer@example.com", "nope"), ""), 404, "unknown product")
		a.expect(a.do("POST", checkoutURL, checkoutBody("buyer@example.com", seedTree, seedDraft), ""), 404, "draft product")
		rec := a.do("POST", checkoutURL, checkoutBody("buyer@example.com", seedTree, seedKnight), "")
		a.expect(rec, 409, "sold out")
		if !strings.Contains(rec.Body.String(), "Low-poly Knight") {
			t.Fatalf("sold-out message: %s", rec.Body)
		}
		if _, err := conn.Exec("UPDATE products SET currency = 'EUR' WHERE id = ?", seedProd8); err != nil {
			t.Fatal(err)
		}
		a.expect(a.do("POST", checkoutURL, checkoutBody("buyer@example.com", seedTree, seedProd8), ""), 400, "mixed currency")
		// None of the refused checkouts held stock or left an order.
		if s := stockOf(t, conn, seedTree); s != (stock{0, 3}) {
			t.Fatalf("tree stock after refusals = %+v", s)
		}
		var n int
		conn.QueryRow("SELECT COUNT(*) FROM orders").Scan(&n)
		if n != 0 || len(fake.Sessions) != 0 {
			t.Fatalf("orders = %d, sessions = %d after refusals", n, len(fake.Sessions))
		}
	})

	var paid checkout.Response
	t.Run("checkout reserves stock", func(t *testing.T) {
		before := time.Now()
		paid = buy(seedShip, seedTree, seedTree) // duplicate id → one copy
		if paid.CheckoutURL != "https://checkout.example/"+paid.OrderID {
			t.Fatalf("response = %+v", paid)
		}
		if d := paid.ExpiresAt.Sub(before); d < checkout.HoldDuration-time.Minute || d > checkout.HoldDuration+time.Minute {
			t.Fatalf("expires in %s", d)
		}
		req := fake.Sessions[len(fake.Sessions)-1]
		if req.OrderID != paid.OrderID || req.Email != "buyer@example.com" || req.Currency != "USD" ||
			len(req.Items) != 2 || req.Items[0].ProductID != seedShip || req.Items[1].PriceMinor != 1200 ||
			!req.ExpiresAt.Equal(paid.ExpiresAt) {
			t.Fatalf("session request = %+v", req)
		}
		if s := stockOf(t, conn, seedTree); s != (stock{1, 3}) {
			t.Fatalf("tree stock = %+v", s)
		}
		if s := stockOf(t, conn, seedShip); s != (stock{3, 5}) {
			t.Fatalf("ship stock = %+v", s)
		}
		o, err := q.GetOrder(ctx, paid.OrderID)
		if err != nil {
			t.Fatal(err)
		}
		if o.Status != "PENDING" || o.TotalMinor != 5100 || o.Currency != "USD" ||
			o.StripeSessionID.String != session(paid.OrderID) || o.PaidAt.Valid {
			t.Fatalf("order = %+v", o)
		}
		items, _ := q.ListOrderItems(ctx, paid.OrderID)
		if len(items) != 2 || items[0].ProductName == "" || items[0].UnitPriceMinor <= 0 {
			t.Fatalf("items = %+v", items)
		}
	})

	t.Run("webhook signature and ignored events", func(t *testing.T) {
		b, _ := json.Marshal(payments.Event{Kind: payments.EventPaid, OrderID: paid.OrderID})
		a.expect(a.do("POST", webhookURL, string(b), "", "Stripe-Signature", "forged"), 400, "bad signature")
		hook(payments.Event{Kind: payments.EventIgnored}, payments.FakeSignature)
		hook(payments.Event{Kind: payments.EventPaid, OrderID: "unknown-order"}, payments.FakeSignature)
		hook(payments.Event{Kind: payments.EventPaid, OrderID: paid.OrderID, SessionID: "cs_other"}, payments.FakeSignature)
		hook(payments.Event{Kind: payments.EventPending, OrderID: paid.OrderID}, payments.FakeSignature)
		if st := orderStatus(t, conn, paid.OrderID); st != "PENDING" {
			t.Fatalf("status = %s after ignored events", st)
		}
	})

	t.Run("paid webhook sells the stock, once", func(t *testing.T) {
		ev := payments.Event{Kind: payments.EventPaid, OrderID: paid.OrderID, SessionID: session(paid.OrderID)}
		hook(ev, payments.FakeSignature)
		hook(ev, payments.FakeSignature) // Stripe may deliver twice
		hook(payments.Event{Kind: payments.EventExpired, OrderID: paid.OrderID}, payments.FakeSignature)
		o, _ := q.GetOrder(ctx, paid.OrderID)
		if o.Status != "PAID" || !o.PaidAt.Valid {
			t.Fatalf("order = %+v", o)
		}
		if s := stockOf(t, conn, seedTree); s != (stock{0, 4}) {
			t.Fatalf("tree stock = %+v", s)
		}
		if s := stockOf(t, conn, seedShip); s != (stock{2, 6}) {
			t.Fatalf("ship stock = %+v", s)
		}
	})

	t.Run("expired webhook releases the stock", func(t *testing.T) {
		c := buy(seedProd4)
		if s := stockOf(t, conn, seedProd4); s != (stock{1, 0}) {
			t.Fatalf("stock = %+v", s)
		}
		hook(payments.Event{Kind: payments.EventExpired, OrderID: c.OrderID, SessionID: session(c.OrderID)}, payments.FakeSignature)
		// A late "paid" for an expired order changes nothing (it's logged for a refund).
		hook(payments.Event{Kind: payments.EventPaid, OrderID: c.OrderID, SessionID: session(c.OrderID)}, payments.FakeSignature)
		if st := orderStatus(t, conn, c.OrderID); st != "EXPIRED" {
			t.Fatalf("status = %s", st)
		}
		if s := stockOf(t, conn, seedProd4); s != (stock{0, 0}) {
			t.Fatalf("stock = %+v", s)
		}
	})

	t.Run("provider failure releases the stock", func(t *testing.T) {
		fake.Fail = true
		defer func() { fake.Fail = false }()
		a.expect(a.do("POST", checkoutURL, checkoutBody("buyer@example.com", seedProd6), ""), 502, "checkout")
		if s := stockOf(t, conn, seedProd6); s != (stock{0, 12}) {
			t.Fatalf("stock = %+v", s)
		}
		var st string
		conn.QueryRow("SELECT status FROM orders WHERE id = (SELECT order_id FROM order_items WHERE product_id = ?)", seedProd6).Scan(&st)
		if st != "EXPIRED" {
			t.Fatalf("failed order status = %q", st)
		}
	})

	t.Run("last copy: concurrent checkouts, one winner", func(t *testing.T) {
		if _, err := conn.Exec("UPDATE product_inventory SET stock_total = stock_reserved + stock_sold + 1 WHERE product_id = ?", seedProd7); err != nil {
			t.Fatal(err)
		}
		const buyers = 10
		codes := make(chan int, buyers)
		var wg sync.WaitGroup
		for i := range buyers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				rec := a.do("POST", checkoutURL, checkoutBody(fmt.Sprintf("b%d@example.com", i), seedProd7), "")
				codes <- rec.Code
			}()
		}
		wg.Wait()
		close(codes)
		count := map[int]int{}
		for c := range codes {
			count[c]++
		}
		if count[http.StatusCreated] != 1 || count[http.StatusConflict] != buyers-1 {
			t.Fatalf("status codes = %v, want one 201 and %d 409", count, buyers-1)
		}
		if s := stockOf(t, conn, seedProd7); s != (stock{1, 0}) {
			t.Fatalf("stock = %+v", s)
		}
	})

	t.Run("sweeper releases stale orders only", func(t *testing.T) {
		stale, grace, fresh := buy(seedProd4), buy(seedProd4), buy(seedProd4)
		now := time.Now()
		for id, at := range map[string]time.Time{
			stale.OrderID: now.Add(-checkout.SweepGrace - time.Minute), // hold ended 6 min ago
			grace.OrderID: now.Add(-time.Minute),                       // ended, but within the grace period
		} {
			if _, err := conn.Exec("UPDATE orders SET expires_at = ? WHERE id = ?", at.UTC(), id); err != nil {
				t.Fatal(err)
			}
		}
		n, err := srv.SweepExpiredOrders(ctx, now)
		if err != nil || n != 1 {
			t.Fatalf("swept %d, err %v; want 1", n, err)
		}
		for id, want := range map[string]string{stale.OrderID: "EXPIRED", grace.OrderID: "PENDING", fresh.OrderID: "PENDING"} {
			if st := orderStatus(t, conn, id); st != want {
				t.Fatalf("order %s = %s, want %s", id, st, want)
			}
		}
		if s := stockOf(t, conn, seedProd4); s != (stock{2, 0}) {
			t.Fatalf("stock = %+v", s)
		}
		if n, _ := srv.SweepExpiredOrders(ctx, now); n != 0 {
			t.Fatalf("second sweep released %d", n)
		}
	})
}
