-- Delivery (Milestone 5): download grants for paid orders and the delivery email.

-- name: CreateDownloadGrant :exec
INSERT INTO download_grants (id, order_item_id, token_hash, expires_at, max_downloads)
VALUES (?, ?, ?, ?, ?);

-- ListOrderDownloads returns an order's grants with the item each one is for.
-- name: ListOrderDownloads :many
SELECT g.id, g.order_item_id, g.expires_at, g.download_count, g.max_downloads,
       oi.product_id, oi.product_name
FROM download_grants g
JOIN order_items oi ON oi.id = g.order_item_id
WHERE oi.order_id = ?
ORDER BY oi.product_id, g.created_at;

-- GetDownloadByTokenHash finds a grant by the sha256 of its token, with what
-- the download endpoint needs to decide: the product and the order's status.
-- name: GetDownloadByTokenHash :one
SELECT g.id, g.expires_at, g.download_count, g.max_downloads,
       oi.product_id, oi.product_name, o.status AS order_status
FROM download_grants g
JOIN order_items oi ON oi.id = g.order_item_id
JOIN orders o ON o.id = oi.order_id
WHERE g.token_hash = ?;

-- ListDownloadableFiles: what a buyer of the product may download.
-- name: ListDownloadableFiles :many
SELECT * FROM product_files
WHERE product_id = ? AND upload_status = 'READY' AND access_level = 'PURCHASE_REQUIRED'
ORDER BY created_at, id;

-- UseDownload counts one download; it changes nothing (0 rows) once the grant
-- is used up or expired, so concurrent downloads can't exceed the limit.
-- name: UseDownload :execrows
UPDATE download_grants
SET download_count = download_count + 1
WHERE id = ? AND download_count < max_downloads AND expires_at > sqlc.arg(now);

-- ListOrdersAwaitingEmail returns PAID orders paid after the cutoff whose
-- delivery email hasn't gone out.
-- name: ListOrdersAwaitingEmail :many
SELECT id FROM orders
WHERE status = 'PAID' AND delivery_email_sent_at IS NULL AND paid_at > ?
ORDER BY paid_at
LIMIT ?;

-- ClaimDeliveryEmail marks the email as sent before sending, so two pollers
-- never both send it; 0 rows means someone else has it.
-- name: ClaimDeliveryEmail :execrows
UPDATE orders SET delivery_email_sent_at = CURRENT_TIMESTAMP
WHERE id = ? AND status = 'PAID' AND delivery_email_sent_at IS NULL;

-- UnclaimDeliveryEmail undoes a claim after sending failed, for a retry.
-- name: UnclaimDeliveryEmail :exec
UPDATE orders SET delivery_email_sent_at = NULL WHERE id = ?;
