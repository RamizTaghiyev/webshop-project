package checkout

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/httpx"
)

// Order is the buyer's view of an order (GET /api/orders/{id}). The id is a
// random UUID only the buyer knows; the email is never shown.
type Order struct {
	ID         string      `json:"id"`
	Status     string      `json:"status"` // PENDING, PAID, EXPIRED or REFUNDED
	TotalMinor int64       `json:"total_minor"`
	Currency   string      `json:"currency"`
	ExpiresAt  time.Time   `json:"expires_at"`
	PaidAt     *time.Time  `json:"paid_at"`
	Items      []OrderItem `json:"items"`
}

type OrderItem struct {
	ProductID      string `json:"product_id"`
	Name           string `json:"name"`
	UnitPriceMinor int64  `json:"unit_price_minor"`
	// Download is the item's download link; null unless the order is PAID.
	Download *Download `json:"download"`
}

// Download is a link to GET /api/downloads/{token}, which lists the files.
type Download struct {
	URL           string    `json:"url"`
	ExpiresAt     time.Time `json:"expires_at"`
	DownloadsLeft int32     `json:"downloads_left"`
}

// getPollEvery is how often GET /api/orders/{id} may ask Xsolla about one order:
// the success page reloads it every few seconds, and anyone can call it.
const getPollEvery = 5 * time.Second

// GET /api/orders/{id}: the success page calls this after Pay Station sends the
// buyer back. A PAID order lists a download link for each item. A PENDING order
// is checked with Xsolla first (unless it was checked in the last getPollEvery),
// so a payment shows up at once instead of at the next sweeper run.
func (h *Handler) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	o, err := h.q.GetOrder(ctx, id)
	if err != nil {
		httpx.WriteErr(w, "get order", err)
		return
	}
	if o.Status == db.OrderPending && !(o.ProviderCheckedAt.Valid && time.Since(o.ProviderCheckedAt.Time) < getPollEvery) {
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), providerTimeout)
		err := h.pollOrder(pctx, o)
		cancel()
		if err != nil {
			log.Printf("get order %s: poll: %v", id, err) // show the last known state
		} else if o, err = h.q.GetOrder(ctx, id); err != nil {
			httpx.WriteErr(w, "get order", err)
			return
		}
	}
	items, err := h.q.ListOrderItems(ctx, id)
	if err != nil {
		httpx.ServerError(w, "list order items", err)
		return
	}
	out := Order{
		ID: o.ID, Status: o.Status, TotalMinor: o.TotalMinor, Currency: o.Currency,
		ExpiresAt: o.ExpiresAt, PaidAt: httpx.NullTime(o.PaidAt), Items: make([]OrderItem, 0, len(items)),
	}
	links := map[string]*Download{} // by order item id
	if o.Status == db.OrderPaid {
		grants, err := h.q.ListOrderDownloads(ctx, id)
		if err != nil {
			httpx.ServerError(w, "list order downloads", err)
			return
		}
		for _, g := range grants {
			links[g.OrderItemID] = &Download{
				URL: h.downloadURL(g.ID), ExpiresAt: g.ExpiresAt,
				DownloadsLeft: max(g.MaxDownloads-g.DownloadCount, 0),
			}
		}
	}
	for _, it := range items {
		out.Items = append(out.Items, OrderItem{
			ProductID: it.ProductID, Name: it.ProductName, UnitPriceMinor: it.UnitPriceMinor, Download: links[it.ID],
		})
	}
	// The links are bearer secrets: keep them out of caches and Referer headers.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	httpx.WriteJSON(w, http.StatusOK, out)
}
