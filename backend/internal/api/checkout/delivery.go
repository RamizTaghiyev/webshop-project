package checkout

// Delivery (Milestone 5): when an order becomes PAID it gets one download grant
// per item, in the same transaction. A grant's token is computed from the
// server secret (auth.DownloadToken), so only its hash is stored and the link
// can still be shown on the order page and in the delivery email.

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/mail"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

const emailBatch = 100

// issueGrants creates the download grants of a paid order. Call it inside the
// transaction that marks the order PAID.
func (h *Handler) issueGrants(ctx context.Context, q *db.Queries, items []db.OrderItem) error {
	expires := time.Now().UTC().Add(h.dl.TTL).Truncate(time.Second)
	for _, it := range items {
		id := auth.NewID()
		if err := q.CreateDownloadGrant(ctx, db.CreateDownloadGrantParams{
			ID: id, OrderItemID: it.ID, TokenHash: auth.HashToken(auth.DownloadToken(h.dl.Secret, id)),
			ExpiresAt: expires, MaxDownloads: h.dl.MaxDownloads,
		}); err != nil {
			return err
		}
	}
	return nil
}

// downloadURL is the link for one grant.
func (h *Handler) downloadURL(grantID string) string {
	return h.dl.BaseURL + "/api/downloads/" + auth.DownloadToken(h.dl.Secret, grantID)
}

// SendDeliveryEmails emails every PAID order whose delivery email hasn't gone
// out (paid within the download TTL) and returns how many it sent. A failed
// send is logged and retried on the next run.
func (h *Handler) SendDeliveryEmails(ctx context.Context, now time.Time) (int, error) {
	if h.dl.Mailer == nil {
		return 0, nil
	}
	ids, err := h.q.ListOrdersAwaitingEmail(ctx, db.ListOrdersAwaitingEmailParams{
		PaidAt: sql.NullTime{Time: now.Add(-h.dl.TTL), Valid: true}, Limit: emailBatch,
	})
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, id := range ids {
		ok, err := h.sendDeliveryEmail(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return sent, ctx.Err()
			}
			log.Printf("delivery email for order %s: %v (retried next run)", id, err)
			continue
		}
		if ok {
			sent++
		}
	}
	return sent, nil
}

// sendDeliveryEmail claims the order's email first, so two senders never both
// send it, and gives the claim back if sending fails.
func (h *Handler) sendDeliveryEmail(ctx context.Context, orderID string) (bool, error) {
	n, err := h.q.ClaimDeliveryEmail(ctx, orderID)
	if err != nil || n == 0 {
		return false, err
	}
	msg, err := h.deliveryMessage(ctx, orderID)
	if err == nil {
		err = h.dl.Mailer.Send(ctx, msg)
	}
	if err != nil {
		if uerr := h.q.UnclaimDeliveryEmail(context.WithoutCancel(ctx), orderID); uerr != nil {
			log.Printf("delivery email for order %s: unclaim: %v", orderID, uerr)
		}
		return false, err
	}
	log.Printf("order %s: delivery email sent", orderID)
	return true, nil
}

func (h *Handler) deliveryMessage(ctx context.Context, orderID string) (mail.Message, error) {
	o, err := h.q.GetOrder(ctx, orderID)
	if err != nil {
		return mail.Message{}, err
	}
	grants, err := h.q.ListOrderDownloads(ctx, orderID)
	if err != nil {
		return mail.Message{}, err
	}
	if len(grants) == 0 {
		return mail.Message{}, fmt.Errorf("order has no download grants")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Thank you for your order!\n\nOrder: %s\nTotal: %s\n\n", o.ID, payments.FormatAmount(o.TotalMinor, o.Currency))
	fmt.Fprintf(&b, "Your downloads (each link works %d times, until %s):\n",
		grants[0].MaxDownloads, grants[0].ExpiresAt.UTC().Format("2 Jan 2006 15:04 UTC"))
	for _, g := range grants {
		fmt.Fprintf(&b, "\n- %s\n  %s\n", g.ProductName, h.downloadURL(g.ID))
	}
	fmt.Fprintf(&b, "\nYou can also find these links on your order page:\n%s/checkout/success?order_id=%s\n", h.dl.BaseURL, o.ID)
	b.WriteString("\nKeep this email private: anyone with these links can download your files.\n")
	return mail.Message{To: o.Email, Subject: "Your downloads for order " + shortID(o.ID), Body: b.String()}, nil
}

func shortID(id string) string {
	if i := strings.IndexByte(id, '-'); i > 0 {
		return id[:i]
	}
	return id
}
