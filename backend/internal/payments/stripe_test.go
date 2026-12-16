package payments

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stripe/stripe-go/v87/webhook"
)

const testSecret = "whsec_test_secret"

func stripeEvent(typ, paymentStatus string) []byte {
	return fmt.Appendf(nil, `{
  "id": "evt_123", "object": "event", "type": %q, "api_version": "2020-08-27",
  "data": {"object": {"id": "cs_test_1", "object": "checkout.session",
    "client_reference_id": "order-1", "payment_status": %q, "metadata": {"order_id": "order-1"}}}
}`, typ, paymentStatus)
}

func sign(body []byte, secret string) string {
	return webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: body, Secret: secret}).Header
}

func TestStripeParseWebhook(t *testing.T) {
	s := NewStripe("sk_test_unused", testSecret, "http://localhost:5173/")

	for _, tc := range []struct {
		typ, payment string
		want         EventKind
	}{
		{"checkout.session.completed", "paid", EventPaid},
		{"checkout.session.completed", "unpaid", EventPending},
		{"checkout.session.async_payment_succeeded", "paid", EventPaid},
		{"checkout.session.expired", "unpaid", EventExpired},
		{"checkout.session.async_payment_failed", "unpaid", EventExpired},
		{"customer.created", "", EventIgnored},
	} {
		body := stripeEvent(tc.typ, tc.payment)
		ev, err := s.ParseWebhook(body, sign(body, testSecret))
		if err != nil {
			t.Fatalf("%s: %v", tc.typ, err)
		}
		if ev.Kind != tc.want || ev.ID != "evt_123" || ev.Type != tc.typ {
			t.Fatalf("%s/%s: event = %+v, want kind %d", tc.typ, tc.payment, ev, tc.want)
		}
		if tc.want != EventIgnored && (ev.OrderID != "order-1" || ev.SessionID != "cs_test_1") {
			t.Fatalf("%s: ids = %+v", tc.typ, ev)
		}
	}

	body := stripeEvent("checkout.session.completed", "paid")
	header := sign(body, testSecret)
	tampered := append([]byte{}, body...)
	tampered[len(tampered)-3] = ' '
	old := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{
		Payload: body, Secret: testSecret, Timestamp: time.Now().Add(-time.Hour),
	}).Header
	for name, c := range map[string]struct {
		body   []byte
		header string
	}{
		"tampered body":     {tampered, header},
		"wrong secret":      {body, sign(body, "whsec_other")},
		"missing header":    {body, ""},
		"replayed (1h old)": {body, old},
	} {
		if _, err := s.ParseWebhook(c.body, c.header); !errors.Is(err, ErrBadSignature) {
			t.Fatalf("%s: err = %v, want ErrBadSignature", name, err)
		}
	}

	if s.successURL != "http://localhost:5173/checkout/success?session_id={CHECKOUT_SESSION_ID}" {
		t.Fatalf("success URL = %s", s.successURL)
	}
}
