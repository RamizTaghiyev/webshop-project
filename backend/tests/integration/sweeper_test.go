package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

// TestSweeperIntegration covers when the sweeper polls Xsolla (back-off, no
// starvation), the throttle on GET /api/orders/{id}, and deleting expired
// admin sessions.
func TestSweeperIntegration(t *testing.T) {
	t.Parallel() // each test has its own database
	conn := newTestDB(t)
	ctx := context.Background()
	fake := &payments.Fake{}
	srv := newCheckoutServer(t, conn, fake)
	oh := newOrderHarness(t, conn, srv, fake)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	expectStatus := func(orderID, want string) {
		t.Helper()
		if st := orderStatus(t, conn, orderID); st != want {
			t.Fatalf("order %s = %s, want %s", orderID, st, want)
		}
	}

	var paid string
	t.Run("a full batch doesn't starve a new order", func(t *testing.T) {
		// More PENDING orders than one poll takes (200), all with an earlier hold
		// end than the new order. Polling by hold end never reached the new one.
		const filler = 250
		var sb strings.Builder
		args := []any{}
		expires := time.Now().UTC().Add(10 * time.Minute)
		for i := range filler {
			if i > 0 {
				sb.WriteString(",")
			}
			sb.WriteString("(?, 'filler@example.com', 'PENDING', 100, 'USD', ?, ?)")
			pid := fmt.Sprintf("filler-%d", i)
			args = append(args, auth.NewID(), pid, expires)
			fake.SetStatus(pid, payments.StatusNew)
		}
		exec("INSERT INTO orders (id, email, status, total_minor, currency, payment_order_id, expires_at) VALUES "+sb.String(), args...)

		paid = oh.buy(seedTree).OrderID
		fake.SetStatus(oh.providerID(paid), payments.StatusPaid)
		oh.poll() // the 200 never-checked orders with the earliest hold end
		oh.poll() // the rest, the new order among them
		expectStatus(paid, db.OrderPaid)

		// Out of the polling window, so they don't fill the batches below.
		exec("UPDATE orders SET status = 'EXPIRED', expires_at = ? WHERE email = 'filler@example.com'",
			time.Now().UTC().Add(-48*time.Hour))
	})

	t.Run("PAID orders are polled again only after the back-off", func(t *testing.T) {
		fake.SetStatus(oh.providerID(paid), payments.StatusCanceled) // a refund
		now := time.Now()
		oh.pollAt(now)
		oh.pollAt(now.Add(4 * time.Minute))
		expectStatus(paid, db.OrderPaid)
		oh.pollAt(now.Add(6 * time.Minute))
		expectStatus(paid, db.OrderRefunded)
	})

	t.Run("an hour after the hold the back-off is longer", func(t *testing.T) {
		o := oh.buy(seedProd4).OrderID
		fake.SetStatus(oh.providerID(o), payments.StatusCanceled)
		oh.poll()
		expectStatus(o, db.OrderExpired)
		now := time.Now().UTC()
		exec("UPDATE orders SET expires_at = ?, provider_checked_at = ? WHERE id = ?",
			now.Add(-2*time.Hour), now.Add(-10*time.Minute), o)
		fake.SetStatus(oh.providerID(o), payments.StatusPaid) // a late payment
		oh.poll()
		expectStatus(o, db.OrderExpired) // checked 10 min ago: not due yet
		exec("UPDATE orders SET provider_checked_at = ? WHERE id = ?", now.Add(-31*time.Minute), o)
		oh.poll()
		expectStatus(o, db.OrderPaid)
	})

	t.Run("the order page asks Xsolla at most every few seconds", func(t *testing.T) {
		o := oh.buy(seedTree).OrderID
		get := func() string {
			t.Helper()
			rec := oh.do("GET", "/api/orders/"+o, "", "")
			oh.expect(rec, 200, "get order")
			return decode[struct{ Status string }](t, rec).Status
		}
		if st := get(); st != db.OrderPending { // checks Xsolla: still new
			t.Fatalf("status = %s", st)
		}
		fake.SetStatus(oh.providerID(o), payments.StatusPaid)
		if st := get(); st != db.OrderPending { // checked a moment ago: not asked again
			t.Fatalf("status right after a check = %s", st)
		}
		exec("UPDATE orders SET provider_checked_at = ? WHERE id = ?", time.Now().UTC().Add(-6*time.Second), o)
		if st := get(); st != db.OrderPaid {
			t.Fatalf("status after the throttle = %s", st)
		}
	})

	t.Run("expired admin sessions are deleted after a day", func(t *testing.T) {
		q := db.New(conn)
		adminID := auth.NewID()
		hash, _ := auth.HashPassword("sweeper-password")
		if err := q.CreateAdmin(ctx, db.CreateAdminParams{
			ID: adminID, Username: "sweeper", Email: "sweeper@example.com", PasswordHash: hash, Role: auth.RoleAdmin,
		}); err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		sessions := map[string]time.Time{
			"old":    now.Add(-48 * time.Hour), // deleted
			"recent": now.Add(-time.Hour),      // expired, kept for a day
			"live":   now.Add(time.Hour),
		}
		for name, exp := range sessions {
			if err := q.CreateAdminSession(ctx, db.CreateAdminSessionParams{
				ID: name, AdminID: adminID, TokenHash: auth.HashToken(name), ExpiresAt: exp,
			}); err != nil {
				t.Fatal(err)
			}
		}
		if n, err := srv.DeleteExpiredSessions(ctx, now); err != nil || n != 1 {
			t.Fatalf("deleted %d, err %v; want 1", n, err)
		}
		var left int
		if err := conn.QueryRow("SELECT COUNT(*) FROM admin_sessions WHERE admin_id = ? AND id IN ('recent', 'live')", adminID).
			Scan(&left); err != nil || left != 2 {
			t.Fatalf("sessions left = %d, err %v", left, err)
		}
	})
}
