-- Orders and checkout (Milestone 4).

-- LockProductsForCheckout locks the products and their inventory rows in id
-- order, so two checkouts that share products always lock in the same order
-- (no deadlocks). A product without an inventory row counts as 0 available.
-- name: LockProductsForCheckout :many
SELECT p.id, p.name, p.status, p.price_minor, p.currency,
       COALESCE(i.stock_available, 0) AS stock_available
FROM products p
LEFT JOIN product_inventory i ON i.product_id = p.id
WHERE p.id IN (sqlc.slice(ids))
ORDER BY p.id
FOR UPDATE;

-- ReserveStock holds one copy; it changes nothing (0 rows) if none is available.
-- name: ReserveStock :execrows
UPDATE product_inventory
SET stock_reserved = stock_reserved + 1
WHERE product_id = ? AND stock_total - stock_reserved - stock_sold >= 1;

-- name: ReleaseStock :execrows
UPDATE product_inventory
SET stock_reserved = stock_reserved - 1
WHERE product_id = ? AND stock_reserved >= 1;

-- name: SellReservedStock :execrows
UPDATE product_inventory
SET stock_reserved = stock_reserved - 1, stock_sold = stock_sold + 1
WHERE product_id = ? AND stock_reserved >= 1;

-- name: CreateOrder :exec
INSERT INTO orders (id, email, status, total_minor, currency, expires_at)
VALUES (?, ?, 'PENDING', ?, ?, ?);

-- name: CreateOrderItem :exec
INSERT INTO order_items (id, order_id, product_id, product_name, unit_price_minor, currency)
VALUES (?, ?, ?, ?, ?, ?);

-- name: SetOrderStripeSession :exec
UPDATE orders SET stripe_session_id = ? WHERE id = ?;

-- name: GetOrder :one
SELECT * FROM orders WHERE id = ?;

-- name: GetOrderForUpdate :one
SELECT * FROM orders WHERE id = ? FOR UPDATE;

-- name: ListOrderItems :many
SELECT * FROM order_items WHERE order_id = ? ORDER BY product_id;

-- MarkOrderPaid and MarkOrderExpired only move a PENDING order, so a repeated
-- webhook or a race with the sweeper changes nothing the second time.
-- name: MarkOrderPaid :execrows
UPDATE orders SET status = 'PAID', paid_at = CURRENT_TIMESTAMP
WHERE id = ? AND status = 'PENDING';

-- name: MarkOrderExpired :execrows
UPDATE orders SET status = 'EXPIRED'
WHERE id = ? AND status = 'PENDING';

-- ListStalePendingOrders returns PENDING orders whose hold ended before the cutoff.
-- name: ListStalePendingOrders :many
SELECT id FROM orders
WHERE status = 'PENDING' AND expires_at < ?
ORDER BY expires_at
LIMIT ?;
