package checkout

// Order state. Xsolla can't send webhooks for a project we don't own (the demo
// project), so the shop polls Xsolla's order status: in the background every
// minute (api.Server.RunSweeper) and when the buyer looks at the order (GET /api/orders/{id}).
//
// Every change runs in a transaction that locks the order row first and only
// moves an order out of the expected status, so concurrent polls and repeated
// answers are harmless.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
	"github.com/RamizTaghiyev/webshop-project/backend/internal/payments"
)

const (
	// SweepGrace is extra time after the hold before unpaid stock is released,
	// for buyers who are still in the middle of paying.
	SweepGrace = 5 * time.Minute
	sweepBatch = 100
	// pollWindow is how long after its hold an order is still polled, to catch a
	// late payment for an expired order or a refund of a paid one.
	pollWindow = 24 * time.Hour
	pollBatch  = 200
	// EXPIRED and PAID orders are polled again after pollFast while their hold
	// ended less than pollFastFor ago, then after pollSlow. PENDING orders are
	// polled on every run.
	pollFast    = 5 * time.Minute
	pollFastFor = time.Hour
	pollSlow    = 30 * time.Minute
	// pollWorkers polls run at once, each cut off after pollTimeout, so slow
	// answers from Xsolla don't hold up the rest of the sweeper.
	pollWorkers = 4
	pollTimeout = 10 * time.Second
)

// finishOrder marks a PENDING order PAID, moves its copies from reserved to sold
// and issues its download grants. It returns the order's status before the call
// ("" if there is no such order); anything but PENDING means nothing changed.
func (h *Handler) finishOrder(ctx context.Context, orderID string) (string, error) {
	return h.closeOrder(ctx, orderID, (*db.Queries).SellReservedStock, (*db.Queries).MarkOrderPaid, h.issueGrants)
}

// releaseOrder marks a PENDING order EXPIRED and gives its reserved copies back.
// The return value is as for finishOrder.
func (h *Handler) releaseOrder(ctx context.Context, orderID string) (string, error) {
	return h.closeOrder(ctx, orderID, (*db.Queries).ReleaseStock, (*db.Queries).MarkOrderExpired, nil)
}

func (h *Handler) closeOrder(ctx context.Context, orderID string,
	stock func(*db.Queries, context.Context, string) (int64, error),
	mark func(*db.Queries, context.Context, string) (int64, error),
	after func(context.Context, *db.Queries, []db.OrderItem) error, // may be nil
) (string, error) {
	var before string
	err := h.inTx(ctx, func(q *db.Queries) error {
		o, err := q.GetOrderForUpdate(ctx, orderID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		before = o.Status
		if o.Status != db.OrderPending {
			return nil
		}
		items, err := q.ListOrderItems(ctx, orderID)
		if err != nil {
			return err
		}
		for _, it := range items {
			n, err := stock(q, ctx, it.ProductID)
			if err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("order %s: product %s has no reserved copy", orderID, it.ProductID)
			}
		}
		if _, err := mark(q, ctx, orderID); err != nil {
			return err
		}
		if after != nil {
			return after(ctx, q, items)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return before, nil
}

var errSoldOut = errors.New("sold out")

// sellLate handles money that arrived after an order EXPIRED (its hold was
// released): it sells the copies again if every product still has one, and
// marks the order PAID with its download grants. It reports whether it did.
func (h *Handler) sellLate(ctx context.Context, orderID string) (bool, error) {
	err := h.inTx(ctx, func(q *db.Queries) error {
		o, err := q.GetOrderForUpdate(ctx, orderID)
		if err != nil {
			return err
		}
		if o.Status != db.OrderExpired {
			return errSoldOut // already handled
		}
		items, err := q.ListOrderItems(ctx, orderID)
		if err != nil {
			return err
		}
		for _, it := range items {
			n, err := q.SellAvailableStock(ctx, it.ProductID)
			if err != nil {
				return err
			}
			if n == 0 {
				return errSoldOut // rolls back the copies sold so far
			}
		}
		if _, err := q.MarkExpiredOrderPaid(ctx, orderID); err != nil {
			return err
		}
		return h.issueGrants(ctx, q, items)
	})
	if errors.Is(err, errSoldOut) {
		return false, nil
	}
	return err == nil, err
}

// pollOrder asks Xsolla about one order and acts on a status it hasn't seen yet.
func (h *Handler) pollOrder(ctx context.Context, o db.Order) error {
	if h.pay == nil || !o.PaymentOrderID.Valid {
		return nil
	}
	st, err := h.pay.OrderStatus(ctx, o.ID, o.PaymentOrderID.String)
	if errors.Is(err, payments.ErrUnknownOrder) {
		st = payments.StatusExpired // Xsolla forgot it: it was never paid
	} else if err != nil {
		return err
	}
	checked := db.SetOrderProviderStatusParams{
		ProviderStatus:    sql.NullString{String: string(st), Valid: true},
		ProviderCheckedAt: sql.NullTime{Time: time.Now().UTC(), Valid: true},
		ID:                o.ID,
	}
	if o.ProviderStatus.String == string(st) {
		return h.q.SetOrderProviderStatus(ctx, checked) // nothing new: only note the check
	}
	switch {
	case st.Paid() && o.Status == db.OrderPending:
		if _, err := h.finishOrder(ctx, o.ID); err != nil {
			return err
		}
		log.Printf("order %s paid (xsolla order %s)", o.ID, o.PaymentOrderID.String)
	case st.Paid() && o.Status == db.OrderExpired:
		sold, err := h.sellLate(ctx, o.ID)
		if err != nil {
			return err
		}
		if sold {
			log.Printf("order %s paid after its hold ended; copies sold again", o.ID)
		} else {
			log.Printf("WARNING order %s was paid after it EXPIRED and is sold out; refund xsolla order %s", o.ID, o.PaymentOrderID.String)
		}
	case (st == payments.StatusCanceled || st == payments.StatusExpired) && o.Status == db.OrderPending:
		if _, err := h.releaseOrder(ctx, o.ID); err != nil {
			return err
		}
		log.Printf("order %s %s at xsolla; stock released", o.ID, st)
	case st == payments.StatusCanceled && o.Status == db.OrderPaid:
		// A refund. The copies stay sold: the buyer may already have the files.
		if _, err := h.q.MarkOrderRefunded(ctx, o.ID); err != nil {
			return err
		}
		log.Printf("order %s refunded at xsolla", o.ID)
	}
	return h.q.SetOrderProviderStatus(ctx, checked)
}

// pollOrderTimeout is pollOrder cut off after pollTimeout.
func (h *Handler) pollOrderTimeout(ctx context.Context, o db.Order) error {
	ctx, cancel := context.WithTimeout(ctx, pollTimeout)
	defer cancel()
	return h.pollOrder(ctx, o)
}

// PollOrders asks Xsolla about the orders whose payment may still change and
// that are due (see ListOrdersToPoll), pollWorkers at a time. It returns how many
// polls failed (each failure is logged; the next run retries).
func (h *Handler) PollOrders(ctx context.Context, now time.Time) (int, error) {
	if h.pay == nil {
		return 0, nil
	}
	orders, err := h.q.ListOrdersToPoll(ctx, db.ListOrdersToPollParams{
		Since:      now.Add(-pollWindow),
		Recent:     now.Add(-pollFastFor),
		FastBefore: sql.NullTime{Time: now.Add(-pollFast), Valid: true},
		SlowBefore: sql.NullTime{Time: now.Add(-pollSlow), Valid: true},
		Limit:      pollBatch,
	})
	if err != nil {
		return 0, err
	}
	var failed atomic.Int32
	jobs := make(chan db.Order)
	var wg sync.WaitGroup
	for range min(pollWorkers, len(orders)) {
		wg.Go(func() {
			for o := range jobs {
				if ctx.Err() != nil {
					continue // shutting down: drain the rest
				}
				if err := h.pollOrderTimeout(ctx, o); err != nil && ctx.Err() == nil {
					log.Printf("poll order %s: %v", o.ID, err)
					failed.Add(1)
				}
			}
		})
	}
	for _, o := range orders {
		jobs <- o
	}
	close(jobs)
	wg.Wait()
	return int(failed.Load()), ctx.Err()
}

// SweepExpiredOrders releases PENDING orders whose hold ended more than SweepGrace
// before now, after one last look at Xsolla (a payment wins). It returns how many
// orders it released.
func (h *Handler) SweepExpiredOrders(ctx context.Context, now time.Time) (int, error) {
	released := 0
	for {
		ids, err := h.q.ListStalePendingOrders(ctx, db.ListStalePendingOrdersParams{
			ExpiresAt: now.Add(-SweepGrace), Limit: sweepBatch,
		})
		if err != nil {
			return released, err
		}
		for _, id := range ids {
			if o, err := h.q.GetOrder(ctx, id); err == nil {
				if err := h.pollOrderTimeout(ctx, o); err != nil {
					log.Printf("sweeper: poll order %s: %v", id, err)
				}
			}
			before, err := h.releaseOrder(ctx, id)
			if err != nil {
				return released, err
			}
			if before == db.OrderPending {
				released++
			}
		}
		if len(ids) < sweepBatch {
			return released, nil
		}
	}
}
