package integration

import (
	"bytes"
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/api"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/checkout"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/api/delivery"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/config"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/mail"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/storage"
)

const (
	shopURL     = "http://shop.test"
	testMaxDown = 2
)

// newDeliveryServer is newCheckoutServer with delivery configured: download
// links under shopURL, valid for an hour and testMaxDown downloads. It returns
// the store so tests can put product files in it.
func newDeliveryServer(t *testing.T, conn *sql.DB, pay payments.Provider, mailer mail.Mailer) (*api.Server, *storage.Local) {
	t.Helper()
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Auth:     config.Auth{SessionTTL: time.Hour},
		Xsolla:   config.Xsolla{PublicBaseURL: shopURL},
		Delivery: config.Delivery{Secret: "test-secret", TTL: time.Hour, MaxDownloads: testMaxDown},
	}
	return api.NewServer(conn, cfg, store, pay, mailer), store
}

func TestDeliveryIntegration(t *testing.T) {
	conn := newTestDB(t)
	ctx := context.Background()
	fake := &payments.Fake{}
	mailer := &mail.Fake{}
	srv, store := newDeliveryServer(t, conn, fake, mailer)
	q := db.New(conn)
	a := authHarness{t: t, conn: conn, h: srv.Handler()}

	// addFile stores content as a file of the product and returns its id.
	addFile := func(productID, name, access, status string, content []byte) string {
		t.Helper()
		id := auth.NewID()
		key := "products/" + productID + "/files/" + id + ".zip"
		saved, err := store.Save(key, bytes.NewReader(content), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(`INSERT INTO product_files
			(id, product_id, original_filename, storage_key, file_extension, mime_type, file_size, checksum_sha256, access_level, upload_status)
			VALUES (?, ?, ?, ?, 'zip', 'application/zip', ?, ?, ?, ?)`,
			id, productID, name, key, saved.Size, saved.SHA256, access, status); err != nil {
			t.Fatal(err)
		}
		return id
	}
	treeContent := []byte("tree model archive, version 1")
	treeFile := addFile(seedTree, "tree.zip", db.AccessPurchaseRequired, db.FileReady, treeContent)
	adminFile := addFile(seedTree, "source.zip", db.AccessAdminOnly, db.FileReady, []byte("admin only"))
	pendingFile := addFile(seedTree, "next.zip", db.AccessPurchaseRequired, db.FilePending, []byte("not ready"))
	shipFile := addFile(seedShip, "ship.zip", db.AccessPurchaseRequired, db.FileReady, []byte("ship model"))

	buy := func(ids ...string) string {
		t.Helper()
		rec := a.do("POST", checkoutURL, checkoutBody("buyer@example.com", ids...), "")
		a.expect(rec, 201, "checkout")
		return decode[checkout.Response](t, rec).OrderID
	}
	providerID := func(orderID string) string {
		t.Helper()
		o, err := q.GetOrder(ctx, orderID)
		if err != nil || !o.PaymentOrderID.Valid {
			t.Fatalf("order %s: payment order id %+v, err %v", orderID, o.PaymentOrderID, err)
		}
		return o.PaymentOrderID.String
	}
	poll := func() {
		t.Helper()
		if failed, err := srv.PollOrders(ctx, time.Now()); err != nil || failed != 0 {
			t.Fatalf("poll: %d failed, err %v", failed, err)
		}
	}
	pay := func(orderID string) {
		t.Helper()
		fake.SetStatus(providerID(orderID), payments.StatusPaid)
		poll()
		if st := orderStatus(t, conn, orderID); st != db.OrderPaid {
			t.Fatalf("order %s = %s after payment", orderID, st)
		}
	}
	grantCount := func(orderID string) int {
		t.Helper()
		var n int
		if err := conn.QueryRow(`SELECT COUNT(*) FROM download_grants g JOIN order_items i ON i.id = g.order_item_id
			WHERE i.order_id = ?`, orderID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	getOrder := func(orderID string) (checkout.Order, *httptest.ResponseRecorder) {
		t.Helper()
		rec := a.do("GET", "/api/orders/"+orderID, "", "")
		a.expect(rec, 200, "get order")
		return decode[checkout.Order](t, rec), rec
	}
	// links returns the order's download paths (without shopURL) by product id.
	links := func(orderID string) map[string]string {
		t.Helper()
		o, _ := getOrder(orderID)
		out := map[string]string{}
		for _, it := range o.Items {
			if it.Download == nil {
				t.Fatalf("order %s item %s has no download link", orderID, it.ProductID)
			}
			out[it.ProductID] = strings.TrimPrefix(it.Download.URL, shopURL)
		}
		return out
	}
	countOf := func(path string) int {
		t.Helper()
		token := strings.TrimPrefix(path, "/api/downloads/")
		var n int
		if err := conn.QueryRow("SELECT download_count FROM download_grants WHERE token_hash = ?", auth.HashToken(token)).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	fetch := func(method, path string, hdr ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		rec := httptest.NewRecorder()
		a.h.ServeHTTP(rec, req)
		return rec
	}

	order := buy(seedTree, seedShip)

	t.Run("pending order has no links", func(t *testing.T) {
		o, _ := getOrder(order)
		for _, it := range o.Items {
			if it.Download != nil {
				t.Fatalf("pending item has a link: %+v", it)
			}
		}
		if n := grantCount(order); n != 0 {
			t.Fatalf("%d grants before payment", n)
		}
	})

	t.Run("payment issues one grant per item, once", func(t *testing.T) {
		before := time.Now()
		pay(order)
		poll()
		if n := grantCount(order); n != 2 {
			t.Fatalf("grants = %d, want 2", n)
		}
		rows, err := conn.Query(`SELECT g.token_hash, g.max_downloads, g.download_count, g.expires_at
			FROM download_grants g JOIN order_items i ON i.id = g.order_item_id WHERE i.order_id = ?`, order)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var hash string
			var maxD, count int
			var exp time.Time
			if err := rows.Scan(&hash, &maxD, &count, &exp); err != nil {
				t.Fatal(err)
			}
			if len(hash) != 64 || maxD != testMaxDown || count != 0 {
				t.Fatalf("grant: hash %q, max %d, count %d", hash, maxD, count)
			}
			if d := exp.Sub(before); d < time.Hour-time.Minute || d > time.Hour+time.Minute {
				t.Fatalf("grant expires in %s", d)
			}
		}
	})

	var dl map[string]string
	t.Run("order page shows the links", func(t *testing.T) {
		o, rec := getOrder(order)
		for _, it := range o.Items {
			if it.Download == nil || !strings.HasPrefix(it.Download.URL, shopURL+"/api/downloads/") ||
				it.Download.DownloadsLeft != testMaxDown {
				t.Fatalf("item = %+v, download %+v", it, it.Download)
			}
		}
		if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("headers = %v", rec.Header())
		}
		dl = links(order)
		if dl[seedTree] == dl[seedShip] {
			t.Fatal("both items have the same link")
		}
	})

	t.Run("link lists only the paid, ready files", func(t *testing.T) {
		rec := fetch("GET", dl[seedTree])
		a.expect(rec, 200, "grant")
		g := decode[delivery.Grant](t, rec)
		if g.ProductID != seedTree || g.DownloadsLeft != testMaxDown || len(g.Files) != 1 ||
			g.Files[0].ID != treeFile || g.Files[0].Filename != "tree.zip" || g.Files[0].Size != uint64(len(treeContent)) ||
			g.Files[0].URL != dl[seedTree]+"/files/"+treeFile {
			t.Fatalf("grant = %+v", g)
		}
		if countOf(dl[seedTree]) != 0 {
			t.Fatal("listing counted as a download")
		}
		a.expect(fetch("GET", "/api/downloads/not-a-token"), 404, "unknown token")
		a.expect(fetch("GET", "/api/downloads/"+strings.Repeat("a", 200)), 404, "long token")
	})

	t.Run("file download, counting and limits", func(t *testing.T) {
		file := dl[seedTree] + "/files/" + treeFile
		rec := fetch("GET", file)
		a.expect(rec, 200, "download")
		if !bytes.Equal(rec.Body.Bytes(), treeContent) {
			t.Fatalf("body = %q", rec.Body)
		}
		if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename=tree.zip` {
			t.Fatalf("Content-Disposition = %q", cd)
		}
		if countOf(dl[seedTree]) != 1 {
			t.Fatal("download not counted")
		}

		rec = fetch("GET", file, "Range", "bytes=5-")
		a.expect(rec, 206, "resume")
		if !bytes.Equal(rec.Body.Bytes(), treeContent[5:]) {
			t.Fatalf("range body = %q", rec.Body)
		}
		a.expect(fetch("HEAD", file), 200, "head")
		if n := countOf(dl[seedTree]); n != 1 {
			t.Fatalf("count after resume + HEAD = %d, want 1", n)
		}

		for name, id := range map[string]string{
			"admin-only file": adminFile, "pending file": pendingFile, "other product's file": shipFile, "unknown file": "nope",
		} {
			a.expect(fetch("GET", dl[seedTree]+"/files/"+id), 404, name)
		}
		if n := countOf(dl[seedTree]); n != 1 {
			t.Fatalf("refused requests counted: %d", n)
		}

		a.expect(fetch("GET", file), 200, "second download")
		a.expect(fetch("GET", file), 410, "third download")
		a.expect(fetch("GET", dl[seedTree]), 410, "listing of a used-up link")
		if n := countOf(dl[seedTree]); n != testMaxDown {
			t.Fatalf("count = %d, want %d", n, testMaxDown)
		}
		// The other item's link is separate.
		a.expect(fetch("GET", dl[seedShip]+"/files/"+shipFile), 200, "ship download")
	})

	t.Run("expired link", func(t *testing.T) {
		o := buy(seedTree)
		fake.SetStatus(providerID(o), payments.StatusPaid)
		if st, _ := getOrder(o); st.Status != db.OrderPaid { // the success page finishes the order too
			t.Fatalf("order = %+v", st)
		}
		link := links(o)[seedTree]
		a.expect(fetch("GET", link), 200, "fresh link")
		if _, err := conn.Exec(`UPDATE download_grants g JOIN order_items i ON i.id = g.order_item_id
			SET g.expires_at = ? WHERE i.order_id = ?`, time.Now().UTC().Add(-time.Minute), o); err != nil {
			t.Fatal(err)
		}
		a.expect(fetch("GET", link), 410, "expired listing")
		a.expect(fetch("GET", link+"/files/"+treeFile), 410, "expired file")
	})

	t.Run("late payment gets grants", func(t *testing.T) {
		o := buy(seedProd4)
		fake.SetStatus(providerID(o), payments.StatusCanceled)
		poll()
		if st := orderStatus(t, conn, o); st != db.OrderExpired {
			t.Fatalf("order = %s", st)
		}
		if n := grantCount(o); n != 0 {
			t.Fatalf("expired order has %d grants", n)
		}
		pay(o)
		if n := grantCount(o); n != 1 {
			t.Fatalf("late-paid order has %d grants", n)
		}
	})

	t.Run("concurrent downloads can't pass the limit", func(t *testing.T) {
		o := buy(seedTree)
		pay(o)
		link := links(o)[seedTree]
		if _, err := conn.Exec("UPDATE download_grants SET max_downloads = 1 WHERE token_hash = ?",
			auth.HashToken(strings.TrimPrefix(link, "/api/downloads/"))); err != nil {
			t.Fatal(err)
		}
		const n = 5
		codes := make(chan int, n)
		var wg sync.WaitGroup
		for range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				codes <- fetch("GET", link+"/files/"+treeFile).Code
			}()
		}
		wg.Wait()
		close(codes)
		got := map[int]int{}
		for c := range codes {
			got[c]++
		}
		if got[http.StatusOK] != 1 || got[http.StatusGone] != n-1 {
			t.Fatalf("status codes = %v, want one 200 and %d 410", got, n-1)
		}
		if c := countOf(link); c != 1 {
			t.Fatalf("count = %d, want 1", c)
		}
	})

	// Paid so far: order (tree+ship), the expired-link order, the late-paid
	// order and the concurrency order.
	var oldOrder string
	t.Run("delivery email is retried after a failure", func(t *testing.T) {
		// An order paid longer ago than the link TTL gets no email.
		oldOrder = buy(seedProd6)
		pay(oldOrder)
		if _, err := conn.Exec("UPDATE orders SET paid_at = ? WHERE id = ?", time.Now().UTC().Add(-2*time.Hour), oldOrder); err != nil {
			t.Fatal(err)
		}
		mailer.SetFail(true)
		n, err := srv.SendDeliveryEmails(ctx, time.Now())
		if err != nil || n != 0 {
			t.Fatalf("sent %d, err %v with the mail server down", n, err)
		}
		var claimed int
		conn.QueryRow("SELECT COUNT(*) FROM orders WHERE delivery_email_sent_at IS NOT NULL").Scan(&claimed)
		if claimed != 0 {
			t.Fatalf("%d orders marked as emailed after failures", claimed)
		}
		mailer.SetFail(false)
	})

	t.Run("delivery email, once per paid order", func(t *testing.T) {
		n, err := srv.SendDeliveryEmails(ctx, time.Now())
		if err != nil || n != 4 {
			t.Fatalf("sent %d, err %v; want 4", n, err)
		}
		if n, _ := srv.SendDeliveryEmails(ctx, time.Now()); n != 0 {
			t.Fatalf("second run sent %d", n)
		}
		var msg *mail.Message
		sent := mailer.Sent()
		for i := range sent {
			if strings.Contains(sent[i].Body, order) {
				msg = &sent[i]
			}
			if strings.Contains(sent[i].Body, oldOrder) {
				t.Fatal("emailed an order paid longer ago than the link TTL")
			}
		}
		if msg == nil {
			t.Fatalf("no email for order %s among %d", order, len(sent))
		}
		short, _, _ := strings.Cut(order, "-")
		if msg.To != "buyer@example.com" || !strings.Contains(msg.Subject, short) {
			t.Fatalf("email to %q, subject %q", msg.To, msg.Subject)
		}
		o, _ := getOrder(order)
		for _, it := range o.Items {
			if !strings.Contains(msg.Body, it.Name) || !strings.Contains(msg.Body, it.Download.URL) {
				t.Fatalf("email body lacks %q or its link:\n%s", it.Name, msg.Body)
			}
		}
		if !strings.Contains(msg.Body, shopURL+"/checkout/success?order_id="+order) {
			t.Fatalf("email body lacks the order page:\n%s", msg.Body)
		}
	})

	t.Run("refund turns the links off", func(t *testing.T) {
		fake.SetStatus(providerID(order), payments.StatusCanceled)
		poll()
		if st := orderStatus(t, conn, order); st != db.OrderRefunded {
			t.Fatalf("order = %s", st)
		}
		a.expect(fetch("GET", dl[seedShip]), 403, "refunded listing")
		a.expect(fetch("GET", dl[seedShip]+"/files/"+shipFile), 403, "refunded file")
		o, _ := getOrder(order)
		for _, it := range o.Items {
			if it.Download != nil {
				t.Fatalf("refunded order still shows a link: %+v", it)
			}
		}
	})

	t.Run("no mailer sends nothing", func(t *testing.T) {
		plain := newCheckoutServer(t, conn, fake)
		if n, err := plain.SendDeliveryEmails(ctx, time.Now()); n != 0 || err != nil {
			t.Fatalf("sent %d, err %v without a mailer", n, err)
		}
	})
}
