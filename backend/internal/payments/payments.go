// Package payments hides the payment provider (Stripe) behind a small interface,
// so the API can be tested with an in-memory fake instead of the network.
package payments

import (
	"context"
	"errors"
	"time"
)

// ErrBadSignature means a webhook body was not signed by the provider.
var ErrBadSignature = errors.New("webhook signature check failed")

// Item is one line of a checkout: a single copy of a product.
type Item struct {
	ProductID  string
	Name       string
	PriceMinor int64
}

// SessionRequest describes the checkout page to create for an order.
type SessionRequest struct {
	OrderID   string
	Email     string
	Currency  string // ISO code, upper case
	Items     []Item
	ExpiresAt time.Time
}

// Session is a created hosted checkout page.
type Session struct {
	ID  string
	URL string
}

// EventKind is what a webhook tells us about a checkout session.
type EventKind int

const (
	// EventIgnored covers event types we don't act on.
	EventIgnored EventKind = iota
	// EventPaid: the buyer paid; the order can be fulfilled.
	EventPaid
	// EventExpired: the session ended without payment; release the stock.
	EventExpired
	// EventPending: checkout finished but the money hasn't arrived yet.
	EventPending
)

// Event is a verified webhook, reduced to what the shop needs.
type Event struct {
	ID        string // provider's event id, for logs
	Type      string // provider's event type, for logs
	Kind      EventKind
	OrderID   string
	SessionID string
}

// Provider creates checkout sessions and verifies webhooks.
type Provider interface {
	CreateSession(ctx context.Context, req SessionRequest) (Session, error)
	// ParseWebhook checks the signature header and decodes the event.
	// It returns ErrBadSignature (wrapped) if the body wasn't signed by the provider.
	ParseWebhook(body []byte, signatureHeader string) (Event, error)
}
