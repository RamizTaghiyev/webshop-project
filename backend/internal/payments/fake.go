package payments

import (
	"context"
	"errors"
	"strconv"
	"sync"
)

// Fake is an in-memory Provider for tests.
type Fake struct {
	mu       sync.Mutex
	Sessions []SessionRequest // every CreateSession call, in order
	// Fail makes CreateSession and OrderStatus return an error (provider down).
	Fail bool
	// PriceDelta is added to the total CreateSession reports (simulates a changed catalog).
	PriceDelta int64
	// Items is what Catalog returns.
	Items []CatalogItem
	// statuses by provider order id; orders start as StatusNew.
	statuses map[string]OrderStatus
}

var errFakeDown = errors.New("fake: provider unavailable")

// FakeOrderID is the provider order id Fake gives the n-th session (from 1).
func FakeOrderID(n int) string { return "fake-" + strconv.Itoa(n) }

func (f *Fake) CreateSession(_ context.Context, req SessionRequest) (Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail {
		return Session{}, errFakeDown
	}
	f.Sessions = append(f.Sessions, req)
	id := FakeOrderID(len(f.Sessions))
	if f.statuses == nil {
		f.statuses = map[string]OrderStatus{}
	}
	f.statuses[id] = StatusNew
	var total int64
	for _, it := range req.Items {
		total += it.PriceMinor
	}
	return Session{ProviderOrderID: id, URL: "https://pay.example/" + req.OrderID, TotalMinor: total + f.PriceDelta, Currency: req.Currency}, nil
}

// SetStatus changes what OrderStatus reports for a provider order id.
func (f *Fake) SetStatus(providerOrderID string, s OrderStatus) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.statuses == nil {
		f.statuses = map[string]OrderStatus{}
	}
	f.statuses[providerOrderID] = s
}

func (f *Fake) OrderStatus(_ context.Context, _, providerOrderID string) (OrderStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail {
		return "", errFakeDown
	}
	s, ok := f.statuses[providerOrderID]
	if !ok {
		return "", ErrUnknownOrder
	}
	return s, nil
}

func (f *Fake) Catalog(context.Context) ([]CatalogItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Fail {
		return nil, errFakeDown
	}
	return append([]CatalogItem(nil), f.Items...), nil
}
