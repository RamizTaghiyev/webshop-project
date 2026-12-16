// Package payments hides the payment provider (Xsolla) behind a small interface,
// so the API can be tested with an in-memory fake instead of the network.
package payments

import (
	"context"
	"errors"
)

// ErrUnknownOrder means the provider has no such order for that buyer.
var ErrUnknownOrder = errors.New("payment provider: unknown order")

// Item is one line of a checkout: a single copy of a product, by the provider's SKU.
type Item struct {
	SKU        string
	Name       string
	PriceMinor int64
}

// SessionRequest describes the hosted payment page to create for an order.
type SessionRequest struct {
	// OrderID is our order id; it is also the buyer's id at the provider (guests have no account).
	OrderID  string
	Email    string
	Currency string // ISO code, upper case
	Items    []Item
}

// Session is a created hosted payment page.
type Session struct {
	ProviderOrderID string
	URL             string
	// TotalMinor and Currency are what the provider will charge; checkout refuses
	// the order if they differ from our prices (the provider's catalog changed).
	TotalMinor int64
	Currency   string
}

// OrderStatus is the provider's view of an order.
type OrderStatus string

const (
	StatusNew      OrderStatus = "new"      // payment page created, not paid
	StatusPaid     OrderStatus = "paid"     // paid
	StatusDone     OrderStatus = "done"     // paid and delivered on the provider's side
	StatusCanceled OrderStatus = "canceled" // cancelled or refunded
	StatusExpired  OrderStatus = "expired"  // never paid
)

// Paid reports whether the money arrived.
func (s OrderStatus) Paid() bool { return s == StatusPaid || s == StatusDone }

// CatalogItem is a purchasable item from the provider's catalog.
type CatalogItem struct {
	SKU         string
	Name        string
	Description string
	ImageURL    string
	PriceMinor  int64
	Currency    string
}

// Provider creates payment pages, reports order status and lists the catalog.
type Provider interface {
	CreateSession(ctx context.Context, req SessionRequest) (Session, error)
	// OrderStatus looks up an order; orderID is ours (the buyer id), providerOrderID the provider's.
	OrderStatus(ctx context.Context, orderID, providerOrderID string) (OrderStatus, error)
	// Catalog lists the items that can be bought with real money.
	Catalog(ctx context.Context) ([]CatalogItem, error)
}
