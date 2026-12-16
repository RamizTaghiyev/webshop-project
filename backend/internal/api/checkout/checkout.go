package checkout

// Guest checkout: POST /api/checkout holds one copy of each product, creates a
// PENDING order and returns the Xsolla Pay Station URL to send the buyer to.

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
	// HoldDuration is how long stock stays reserved for an unpaid order.
	HoldDuration = 30 * time.Minute
	// MaxItems caps the products in one order.
	MaxItems = 20
	// providerTimeout keeps the Xsolla calls inside the server's 15 s write timeout.
	providerTimeout = 12 * time.Second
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
	// MySQL timestamps hold whole seconds.
	expiresAt := time.Now().UTC().Add(HoldDuration).Truncate(time.Second)
	sreq := payments.SessionRequest{OrderID: orderID, Email: email}
	var products []db.LockProductsForCheckoutRow // same order as sreq.Items
	var total int64

	err = h.inTx(ctx, func(q *db.Queries) error {
		rows, err := q.LockProductsForCheckout(ctx, ids)
		if err != nil {
			return err
		}
		found := make(map[string]db.LockProductsForCheckoutRow, len(rows))
		for _, row := range rows {
			found[row.ID] = row
		}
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
			if !p.Sku.Valid || p.Sku.String == "" {
				// Xsolla sells by SKU; products imported from its catalog have one.
				return httpx.NewError(http.StatusConflict, "not purchasable yet: "+p.Name)
			}
			if p.StockAvailable < 1 {
				return httpx.NewError(http.StatusConflict, "out of stock: "+p.Name)
			}
			total += p.PriceMinor
			products = append(products, p)
			sreq.Items = append(sreq.Items, payments.Item{SKU: p.Sku.String, Name: p.Name, PriceMinor: p.PriceMinor})
		}
		for _, p := range products {
			n, err := q.ReserveStock(ctx, p.ID)
			if err != nil {
				return err
			}
			if n == 0 { // can't happen while the rows are locked, but never oversell
				return httpx.NewError(http.StatusConflict, "out of stock: "+p.Name)
			}
		}
		if err := q.CreateOrder(ctx, db.CreateOrderParams{
			ID: orderID, Email: email, TotalMinor: total, Currency: sreq.Currency, ExpiresAt: expiresAt,
		}); err != nil {
			return err
		}
		for _, p := range products {
			if err := q.CreateOrderItem(ctx, db.CreateOrderItemParams{
				ID: auth.NewID(), OrderID: orderID, ProductID: p.ID,
				ProductName: p.Name, UnitPriceMinor: p.PriceMinor, Currency: sreq.Currency,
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

	// The network calls happen after commit, so no rows stay locked while Xsolla answers.
	// Cleanup must finish even if the buyer disconnects, hence WithoutCancel.
	bg := context.WithoutCancel(ctx)
	fail := func(status int, msg, logMsg string) {
		log.Printf("checkout %s: %s", orderID, logMsg)
		if _, err := h.releaseOrder(bg, orderID); err != nil {
			log.Printf("checkout %s: release: %v", orderID, err)
		}
		httpx.WriteError(w, status, msg)
	}
	sctx, cancel := context.WithTimeout(ctx, providerTimeout)
	defer cancel()
	sess, err := h.pay.CreateSession(sctx, sreq)
	if err != nil {
		fail(http.StatusBadGateway, "the payment provider is unavailable; please try again", err.Error())
		return
	}
	// The buyer must pay exactly what our order says (the Xsolla catalog may have
	// changed since the last import).
	if sess.TotalMinor != total || sess.Currency != sreq.Currency {
		fail(http.StatusConflict, "prices changed at the payment provider; please try again later",
			fmt.Sprintf("price mismatch: ours %d %s, Xsolla %d %s (re-import the catalog)", total, sreq.Currency, sess.TotalMinor, sess.Currency))
		return
	}
	// Without the provider's order id the payment could never be found (no webhooks).
	if err := h.q.SetOrderPaymentOrder(bg, db.SetOrderPaymentOrderParams{
		PaymentOrderID: sql.NullString{String: sess.ProviderOrderID, Valid: true}, ID: orderID,
	}); err != nil {
		fail(http.StatusInternalServerError, "internal server error", "save payment order id: "+err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, Response{OrderID: orderID, CheckoutURL: sess.URL, ExpiresAt: expiresAt})
}
