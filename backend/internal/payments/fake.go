package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// Fake is an in-memory Provider for tests. Webhook bodies are plain JSON
// (an Event), and the signature header must equal FakeSignature.
type Fake struct {
	mu       sync.Mutex
	Sessions []SessionRequest // every CreateSession call, in order
	// Fail makes CreateSession return an error (simulates Stripe being down).
	Fail bool
}

// FakeSignature is the only signature header Fake accepts.
const FakeSignature = "fake-signature"

func (f *Fake) CreateSession(_ context.Context, req SessionRequest) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail {
		return Session{}, errors.New("fake: provider unavailable")
	}
	f.Sessions = append(f.Sessions, req)
	return Session{ID: "cs_fake_" + req.OrderID, URL: "https://checkout.example/" + req.OrderID}, nil
}

func (f *Fake) ParseWebhook(body []byte, signatureHeader string) (Event, error) {
	if signatureHeader != FakeSignature {
		return Event{}, ErrBadSignature
	}
	var ev Event
	if err := json.Unmarshal(body, &ev); err != nil {
		return Event{}, fmt.Errorf("fake: decode event: %w", err)
	}
	return ev, nil
}
