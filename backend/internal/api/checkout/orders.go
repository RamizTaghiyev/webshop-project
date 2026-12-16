package checkout

// Order state changes shared by the Stripe webhook and the sweeper. Each one
// runs in a transaction that locks the order row first, and only moves a PENDING
// order, so repeated webhooks and sweeper races are harmless.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/RamizTaghiyev/webshop-project/backend/internal/db"
)

// finishOrder marks a PENDING order PAID and moves its copies from reserved to sold.
// It returns the order's status before the call ("" if there is no such order);
// anything but PENDING means nothing changed.
func (h *Handler) finishOrder(ctx context.Context, orderID string) (string, error) {
	return h.closeOrder(ctx, orderID, (*db.Queries).SellReservedStock, (*db.Queries).MarkOrderPaid)
}

// releaseOrder marks a PENDING order EXPIRED and gives its reserved copies back.
// The return value is as for finishOrder.
func (h *Handler) releaseOrder(ctx context.Context, orderID string) (string, error) {
	return h.closeOrder(ctx, orderID, (*db.Queries).ReleaseStock, (*db.Queries).MarkOrderExpired)
}

func (h *Handler) closeOrder(ctx context.Context, orderID string,
	stock func(*db.Queries, context.Context, string) (int64, error),
	mark func(*db.Queries, context.Context, string) (int64, error),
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
		_, err = mark(q, ctx, orderID)
		return err
	})
	if err != nil {
		return "", err
	}
	return before, nil
}

const (
	// SweepGrace lets Stripe's own expiry webhook arrive first; the sweeper is only a safety net.
	SweepGrace = 5 * time.Minute
	sweepBatch = 100
)

// SweepExpiredOrders releases PENDING orders whose hold ended more than SweepGrace
// before now. It returns how many orders it released.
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

// RunSweeper calls SweepExpiredOrders every interval until ctx is cancelled.
func (h *Handler) RunSweeper(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			n, err := h.SweepExpiredOrders(ctx, time.Now())
			if err != nil && ctx.Err() == nil {
				log.Printf("sweeper: %v", err)
			}
			if n > 0 {
				log.Printf("sweeper: released %d expired order(s)", n)
			}
		}
	}
}
