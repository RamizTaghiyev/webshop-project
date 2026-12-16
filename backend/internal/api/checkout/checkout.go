package checkout

// Guest checkout: POST /api/checkout holds one copy of each product, creates a
// PENDING order and returns the Stripe Checkout URL to send the buyer to.

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/auth"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

const (
	// HoldDuration is how long stock stays reserved; the Stripe session expires at the same time.
	// Stripe accepts 30 minutes to 24 hours.
	HoldDuration = 30 * time.Minute
	// MaxItems caps the products in one order.
	MaxItems = 20
	// stripeTimeout keeps the Stripe call inside the server's 15 s write timeout.
	stripeTimeout = 10 * time.Second
)

type checkoutRequest struct {
	Email      string   `json:"email"`
	ProductIDs []string `json:"product_ids"`
}

type Response struct {
	OrderID     string    `json:"order_id"`
	CheckoutURL string    `json:"checkout_url"`
	ExpiresAt   time.Time `json:"expires_at"`
}

func (h *Handler) handleCheckout(w http.ResponseWriter, r *http.Request) {
	if h.pay == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, "payments are not configured")
		return
	}
	var req checkoutRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	email, err := auth.ParseEmail(req.Email)
	if err != nil {
		httpx.BadRequest(w, err.Error())
		return
	}
	if len(req.ProductIDs) > MaxItems {
		httpx.BadRequest(w, fmt.Sprintf("at most %d products per order", MaxItems))
		return
	}
	ids := httpx.UniqueIDs(req.ProductIDs)
	if len(ids) == 0 {
		httpx.BadRequest(w, "product_ids must list at least one product")
		return
	}

	ctx := r.Context()
	orderID := auth.NewID()
	// MySQL timestamps hold whole seconds; Stripe gets the same instant.
	expiresAt := time.Now().UTC().Add(HoldDuration).Truncate(time.Second)
	sreq := payments.SessionRequest{OrderID: orderID, Email: email, ExpiresAt: expiresAt}

	err = h.inTx(ctx, func(q *db.Queries) error {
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
			if !ok || p.Status != db.ProductPublished {
				return httpx.NewError(http.StatusNotFound, "product not available: "+id)
			}
			if sreq.Currency == "" {
				sreq.Currency = p.Currency
			} else if p.Currency != sreq.Currency {
				return httpx.NewError(http.StatusBadRequest, "all products in one order must use the same currency")
			}
			if p.StockAvailable < 1 {
				return httpx.NewError(http.StatusConflict, "out of stock: "+p.Name)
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
				return httpx.NewError(http.StatusConflict, "out of stock: "+it.Name)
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
	if err != nil {
		httpx.WriteErr(w, "checkout", err)
		return
	}

	// The network call happens after commit, so no rows stay locked while Stripe answers.
	// Cleanup must finish even if the buyer disconnects, hence WithoutCancel.
	bg := context.WithoutCancel(ctx)
	sctx, cancel := context.WithTimeout(ctx, stripeTimeout)
	defer cancel()
	sess, err := h.pay.CreateSession(sctx, sreq)
	if err != nil {
		log.Printf("checkout %s: %v", orderID, err)
		if _, rerr := h.releaseOrder(bg, orderID); rerr != nil {
			log.Printf("checkout %s: release after provider error: %v", orderID, rerr)
		}
		httpx.WriteError(w, http.StatusBadGateway, "the payment provider is unavailable; please try again")
		return
	}
	// If saving the session id fails the order still works: webhooks carry the order id.
	if err := h.q.SetOrderStripeSession(bg, db.SetOrderStripeSessionParams{
		StripeSessionID: sql.NullString{String: sess.ID, Valid: true}, ID: orderID,
	}); err != nil {
		log.Printf("checkout %s: save session id %s: %v", orderID, sess.ID, err)
	}
	httpx.WriteJSON(w, http.StatusCreated, Response{OrderID: orderID, CheckoutURL: sess.URL, ExpiresAt: expiresAt})
}
