package api

// POST /api/stripe/webhook: Stripe tells us how a checkout session ended.
// Any non-2xx answer makes Stripe retry (for up to 3 days), so only database
// errors return 500; events we can't or needn't act on are logged and answered 200.

import (
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

const maxWebhookBody = 64 << 10 // Stripe events are a few KB

func (s *Server) handleStripeWebhook(w http.ResponseWriter, r *http.Request) {
	if s.pay == nil {
		writeError(w, http.StatusServiceUnavailable, "payments are not configured")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return
	}
	ev, err := s.pay.ParseWebhook(body, r.Header.Get("Stripe-Signature"))
	if err != nil {
		log.Printf("webhook: rejected: %v", err)
		badRequest(w, "invalid webhook")
		return
	}
	if ev.Kind == payments.EventIgnored {
		writeJSON(w, http.StatusOK, map[string]bool{"received": true})
		return
	}
	if ev.OrderID == "" {
		log.Printf("webhook %s (%s): session %s has no order id; ignored", ev.ID, ev.Type, ev.SessionID)
		writeJSON(w, http.StatusOK, map[string]bool{"received": true})
		return
	}

	ctx := r.Context()
	// The event must be about the session we created for this order.
	o, err := s.q.GetOrder(ctx, ev.OrderID)
	if errors.Is(err, sql.ErrNoRows) {
		log.Printf("webhook %s (%s): unknown order %s; ignored", ev.ID, ev.Type, ev.OrderID)
		writeJSON(w, http.StatusOK, map[string]bool{"received": true})
		return
	}
	if err != nil {
		serverError(w, "webhook: get order", err)
		return
	}
	if o.StripeSessionID.Valid && ev.SessionID != "" && o.StripeSessionID.String != ev.SessionID {
		log.Printf("webhook %s (%s): session %s doesn't match order %s (session %s); ignored",
			ev.ID, ev.Type, ev.SessionID, o.ID, o.StripeSessionID.String)
		writeJSON(w, http.StatusOK, map[string]bool{"received": true})
		return
	}

	switch ev.Kind {
	case payments.EventPaid:
		before, err := s.finishOrder(ctx, ev.OrderID)
		if err != nil {
			serverError(w, "webhook: finish order", err)
			return
		}
		switch before {
		case "PENDING":
			log.Printf("webhook %s: order %s paid", ev.ID, ev.OrderID)
		case "EXPIRED":
			// Shouldn't happen (Stripe won't take payment after the session expires,
			// and the sweeper waits a grace period), but money arrived for stock we released.
			log.Printf("WARNING webhook %s: order %s was paid after it EXPIRED; refund it in the Stripe dashboard", ev.ID, ev.OrderID)
		}
	case payments.EventExpired:
		before, err := s.releaseOrder(ctx, ev.OrderID)
		if err != nil {
			serverError(w, "webhook: release order", err)
			return
		}
		if before == "PENDING" {
			log.Printf("webhook %s: order %s expired, stock released", ev.ID, ev.OrderID)
		}
	case payments.EventPending:
		log.Printf("webhook %s: order %s checkout finished, payment not confirmed yet", ev.ID, ev.OrderID)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"received": true})
}
