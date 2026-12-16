package checkout

// POST /api/stripe/webhook: Stripe tells us how a checkout session ended.
// Any non-2xx answer makes Stripe retry (for up to 3 days), so only database
// errors return 500; events we can't or needn't act on are logged and answered 200.

import (
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

const maxWebhookBody = 64 << 10 // Stripe events are a few KB

func (h *Handler) handleStripeWebhook(w http.ResponseWriter, r *http.Request) {
	if h.pay == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "payments are not configured")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	ev, err := h.pay.ParseWebhook(body, r.Header.Get("Stripe-Signature"))
	if err != nil {
		log.Printf("webhook: rejected: %v", err)
		httpx.BadRequest(w, "invalid webhook")
		return
	}
	if ev.Kind == payments.EventIgnored {
		ack(w)
		return
	}
	if ev.OrderID == "" {
		log.Printf("webhook %s (%s): session %s has no order id; ignored", ev.ID, ev.Type, ev.SessionID)
		ack(w)
		return
	}

	ctx := r.Context()
	// The event must be about the session we created for this order.
	o, err := h.q.GetOrder(ctx, ev.OrderID)
	if errors.Is(err, sql.ErrNoRows) {
		log.Printf("webhook %s (%s): unknown order %s; ignored", ev.ID, ev.Type, ev.OrderID)
		ack(w)
		return
	}
	if err != nil {
		httpx.ServerError(w, "webhook: get order", err)
		return
	}
	if o.StripeSessionID.Valid && ev.SessionID != "" && o.StripeSessionID.String != ev.SessionID {
		log.Printf("webhook %s (%s): session %s doesn't match order %s (session %s); ignored",
			ev.ID, ev.Type, ev.SessionID, o.ID, o.StripeSessionID.String)
		ack(w)
		return
	}

	switch ev.Kind {
	case payments.EventPaid:
		before, err := h.finishOrder(ctx, ev.OrderID)
		if err != nil {
			httpx.ServerError(w, "webhook: finish order", err)
			return
		}
		switch before {
		case db.OrderPending:
			log.Printf("webhook %s: order %s paid", ev.ID, ev.OrderID)
		case db.OrderExpired:
			// Shouldn't happen (Stripe won't take payment after the session expires,
			// and the sweeper waits a grace period), but money arrived for stock we released.
			log.Printf("WARNING webhook %s: order %s was paid after it EXPIRED; refund it in the Stripe dashboard", ev.ID, ev.OrderID)
		}
	case payments.EventExpired:
		before, err := h.releaseOrder(ctx, ev.OrderID)
		if err != nil {
			httpx.ServerError(w, "webhook: release order", err)
			return
		}
		if before == db.OrderPending {
			log.Printf("webhook %s: order %s expired, stock released", ev.ID, ev.OrderID)
		}
	case payments.EventPending:
		log.Printf("webhook %s: order %s checkout finished, payment not confirmed yet", ev.ID, ev.OrderID)
	}
	ack(w)
}

// ack answers 200 so Stripe stops retrying the event.
func ack(w http.ResponseWriter) {
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"received": true})
}
