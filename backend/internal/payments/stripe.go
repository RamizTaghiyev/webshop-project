package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

// Stripe is the Provider for Stripe Checkout (hosted payment page).
type Stripe struct {
	client        *stripe.Client
	webhookSecret string
	successURL    string
	cancelURL     string
}

// NewStripe needs the secret API key (sk_test_… in test mode), the webhook signing
// secret (whsec_…) and the shop's public URL, used for the success and cancel pages.
func NewStripe(secretKey, webhookSecret, publicBaseURL string) *Stripe {
	base := strings.TrimRight(publicBaseURL, "/")
	return &Stripe{
		client:        stripe.NewClient(secretKey),
		webhookSecret: webhookSecret,
		// Stripe replaces {CHECKOUT_SESSION_ID} with the real id.
		successURL: base + "/checkout/success?session_id={CHECKOUT_SESSION_ID}",
		cancelURL:  base + "/checkout/cancel",
	}
}

func (s *Stripe) CreateSession(ctx context.Context, req SessionRequest) (Session, error) {
	params := &stripe.CheckoutSessionCreateParams{
		Mode:              stripe.String(string(stripe.CheckoutSessionModePayment)),
		CustomerEmail:     stripe.String(req.Email),
		ClientReferenceID: stripe.String(req.OrderID),
		Metadata:          map[string]string{"order_id": req.OrderID},
		ExpiresAt:         stripe.Int64(req.ExpiresAt.Unix()),
		SuccessURL:        stripe.String(s.successURL),
		CancelURL:         stripe.String(s.cancelURL),
		// Cards only: a card payment is confirmed when checkout completes. Delayed
		// methods (bank debits) would need the async_payment_* events and a longer hold.
		AllowedPaymentMethodTypes: []*string{stripe.String("card")},
	}
	currency := strings.ToLower(req.Currency)
	for _, it := range req.Items {
		params.LineItems = append(params.LineItems, &stripe.CheckoutSessionCreateLineItemParams{
			Quantity: stripe.Int64(1),
			PriceData: &stripe.CheckoutSessionCreateLineItemPriceDataParams{
				Currency:    stripe.String(currency),
				UnitAmount:  stripe.Int64(it.PriceMinor),
				ProductData: &stripe.CheckoutSessionCreateLineItemPriceDataProductDataParams{Name: stripe.String(it.Name)},
			},
		})
	}
	// The order id doubles as the idempotency key: a retried request can't create a second session.
	params.SetIdempotencyKey("checkout-" + req.OrderID)

	cs, err := s.client.V1CheckoutSessions.Create(ctx, params)
	if err != nil {
		return Session{}, fmt.Errorf("stripe: create checkout session: %w", err)
	}
	return Session{ID: cs.ID, URL: cs.URL}, nil
}

func (s *Stripe) ParseWebhook(body []byte, signatureHeader string) (Event, error) {
	// The API version check is skipped: events use the account's default version,
	// and the few session fields read here are the same in every version.
	ev, err := webhook.ConstructEventWithOptions(body, signatureHeader, s.webhookSecret,
		webhook.ConstructEventOptions{IgnoreAPIVersionMismatch: true})
	if err != nil {
		return Event{}, fmt.Errorf("%w: %v", ErrBadSignature, err)
	}
	out := Event{ID: ev.ID, Type: string(ev.Type)}

	var kind EventKind
	switch ev.Type {
	case stripe.EventTypeCheckoutSessionCompleted, stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded:
		kind = EventPaid
	case stripe.EventTypeCheckoutSessionExpired, stripe.EventTypeCheckoutSessionAsyncPaymentFailed:
		kind = EventExpired
	default:
		return out, nil
	}

	var cs stripe.CheckoutSession
	if ev.Data == nil || json.Unmarshal(ev.Data.Raw, &cs) != nil {
		return Event{}, fmt.Errorf("stripe: %s event %s has no checkout session", ev.Type, ev.ID)
	}
	if kind == EventPaid && cs.PaymentStatus == stripe.CheckoutSessionPaymentStatusUnpaid {
		kind = EventPending
	}
	out.Kind = kind
	out.SessionID = cs.ID
	out.OrderID = cs.ClientReferenceID
	if out.OrderID == "" {
		out.OrderID = cs.Metadata["order_id"]
	}
	return out, nil
}
