package api

// Guest checkout: POST /api/checkout holds one copy of each product, creates a
// PENDING order and returns the Stripe Checkout URL to send the buyer to.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

const (
	// checkoutHold is how long stock stays reserved; the Stripe session expires at the same time.
	// Stripe accepts 30 minutes to 24 hours.
	checkoutHold     = 30 * time.Minute
	maxCheckoutItems = 20
	// stripeTimeout keeps the Stripe call inside the server's 15 s write timeout.
	stripeTimeout = 10 * time.Second
)

type checkoutRequest struct {
	Email      string   `json:"email"`
	ProductIDs []string `json:"product_ids"`
}

type CheckoutResponse struct {
	OrderID     string    `json:"order_id"`
	CheckoutURL string    `json:"checkout_url"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// statusError carries the HTTP status for a refusal found inside a transaction.
type statusError struct {
	status int
	msg    string
}

func (e statusError) Error() string { return e.msg }

func (s *Server) handleCheckout(w http.ResponseWriter, r *http.Request) {
	if s.pay == nil {
		writeError(w, http.StatusServiceUnavailable, "payments are not configured")
		return
	}
	var req checkoutRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	email, err := validEmail(req.Email)
	if err != nil {
		badRequest(w, err.Error())
		return
	}
	if len(req.ProductIDs) > maxCheckoutItems {
		badRequest(w, fmt.Sprintf("at most %d products per order", maxCheckoutItems))
		return
	}
	ids := uniqueIDs(req.ProductIDs)
	if len(ids) == 0 {
		badRequest(w, "product_ids must list at least one product")
		return
	}

	ctx := r.Context()
	orderID := auth.NewID()
	// MySQL timestamps hold whole seconds; Stripe gets the same instant.
	expiresAt := time.Now().UTC().Add(checkoutHold).Truncate(time.Second)
	sreq := payments.SessionRequest{OrderID: orderID, Email: email, ExpiresAt: expiresAt}

	err = s.inTx(ctx, func(q *db.Queries) error {
		rows, err := q.LockProductsForCheckout(ctx, ids)
		if err != nil {
			return err
		}
		found := make(map[string]db.LockProductsForCheckoutRow, len(rows))
		for _, row := range rows {
			found[row.ID] = row
		}
		var total int64
		for _, id := range ids { // the buyer's order, so messages name the first problem
			p, ok := found[id]
			if !ok || p.Status != "PUBLISHED" {
				return statusError{http.StatusNotFound, "product not available: " + id}
			}
			if sreq.Currency == "" {
				sreq.Currency = p.Currency
			} else if p.Currency != sreq.Currency {
				return statusError{http.StatusBadRequest, "all products in one order must use the same currency"}
			}
			if p.StockAvailable < 1 {
				return statusError{http.StatusConflict, "out of stock: " + p.Name}
			}
			total += p.PriceMinor
			sreq.Items = append(sreq.Items, payments.Item{ProductID: p.ID, Name: p.Name, PriceMinor: p.PriceMinor})
		}
		for _, it := range sreq.Items {
			n, err := q.ReserveStock(ctx, it.ProductID)
			if err != nil {
				return err
			}
			if n == 0 { // can't happen while the rows are locked, but never oversell
				return statusError{http.StatusConflict, "out of stock: " + it.Name}
			}
		}
		if err := q.CreateOrder(ctx, db.CreateOrderParams{
			ID: orderID, Email: email, TotalMinor: total, Currency: sreq.Currency, ExpiresAt: expiresAt,
		}); err != nil {
			return err
		}
		for _, it := range sreq.Items {
			if err := q.CreateOrderItem(ctx, db.CreateOrderItemParams{
				ID: auth.NewID(), OrderID: orderID, ProductID: it.ProductID,
				ProductName: it.Name, UnitPriceMinor: it.PriceMinor, Currency: sreq.Currency,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	var se statusError
	switch {
	case errors.As(err, &se):
		writeError(w, se.status, se.msg)
		return
	case err != nil:
		serverError(w, "checkout", err)
		return
	}

	// The network call happens after commit, so no rows stay locked while Stripe answers.
	// Cleanup must finish even if the buyer disconnects, hence WithoutCancel.
	bg := context.WithoutCancel(ctx)
	sctx, cancel := context.WithTimeout(ctx, stripeTimeout)
	defer cancel()
	sess, err := s.pay.CreateSession(sctx, sreq)
	if err != nil {
		log.Printf("checkout %s: %v", orderID, err)
		if _, rerr := s.releaseOrder(bg, orderID); rerr != nil {
			log.Printf("checkout %s: release after provider error: %v", orderID, rerr)
		}
		writeError(w, http.StatusBadGateway, "the payment provider is unavailable; please try again")
		return
	}
	// If saving the session id fails the order still works: webhooks carry the order id.
	if err := s.q.SetOrderStripeSession(bg, db.SetOrderStripeSessionParams{
		StripeSessionID: sql.NullString{String: sess.ID, Valid: true}, ID: orderID,
	}); err != nil {
		log.Printf("checkout %s: save session id %s: %v", orderID, sess.ID, err)
	}
	writeJSON(w, http.StatusCreated, CheckoutResponse{OrderID: orderID, CheckoutURL: sess.URL, ExpiresAt: expiresAt})
}

// validEmail accepts a bare address like "buyer@example.com" (no display name).
func validEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("email is required")
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 255 || !strings.Contains(s[strings.LastIndex(s, "@"):], ".") {
		return "", errors.New("email is not a valid address")
	}
	return s, nil
}
