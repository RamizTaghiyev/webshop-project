-- Admin catalog management (milestone 3). Unlike catalog.sql these see every
-- status and inactive types/categories.

-- ---------- product types ----------

-- name: AdminListProductTypes :many
SELECT pt.*, (SELECT COUNT(*) FROM products p WHERE p.product_type_id = pt.id) AS product_count
FROM product_types pt ORDER BY pt.name;

-- name: AdminGetProductType :one
SELECT pt.*, (SELECT COUNT(*) FROM products p WHERE p.product_type_id = pt.id) AS product_count
FROM product_types pt WHERE pt.id = ?;

-- name: GetProductType :one
SELECT * FROM product_types WHERE id = ?;

-- name: CreateProductType :exec
INSERT INTO product_types (id, name, slug, description, is_active) VALUES (?, ?, ?, ?, ?);

-- name: UpdateProductType :exec
UPDATE product_types SET name = ?, slug = ?, description = ?, is_active = ? WHERE id = ?;

-- name: DeleteProductType :execrows
DELETE FROM product_types WHERE id = ?;

-- ---------- categories ----------

-- name: AdminListCategories :many
SELECT * FROM categories ORDER BY sort_order, name;

-- name: GetCategory :one
SELECT * FROM categories WHERE id = ?;

-- name: CreateCategory :exec
INSERT INTO categories (id, parent_id, name, slug, description, sort_order, is_active)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: UpdateCategory :exec
UPDATE categories SET parent_id = ?, name = ?, slug = ?, description = ?, sort_order = ?, is_active = ?
WHERE id = ?;

-- name: DeleteCategory :execrows
DELETE FROM categories WHERE id = ?;

-- ---------- tags ----------

-- name: AdminListTags :many
SELECT t.*, (SELECT COUNT(*) FROM product_tags pt WHERE pt.tag_id = t.id) AS product_count
FROM tags t ORDER BY t.name;

-- name: AdminGetTag :one
SELECT t.*, (SELECT COUNT(*) FROM product_tags pt WHERE pt.tag_id = t.id) AS product_count
FROM tags t WHERE t.id = ?;

-- name: GetTag :one
SELECT * FROM tags WHERE id = ?;

-- name: CreateTag :exec
INSERT INTO tags (id, name, slug) VALUES (?, ?, ?);

-- name: UpdateTag :exec
UPDATE tags SET name = ?, slug = ? WHERE id = ?;

-- name: DeleteTag :execrows
DELETE FROM tags WHERE id = ?;

-- ---------- products ----------

-- name: AdminListProducts :many
SELECT p.id, p.sku, p.name, p.slug, p.status, p.price_minor, p.currency,
       p.published_at, p.created_at, p.updated_at,
       pt.id AS type_id, pt.name AS type_name, pt.slug AS type_slug,
       CAST(COALESCE(i.stock_total, 0) AS SIGNED) AS stock_total,
       CAST(COALESCE(i.stock_reserved, 0) AS SIGNED) AS stock_reserved,
       CAST(COALESCE(i.stock_sold, 0) AS SIGNED) AS stock_sold,
       CAST(COALESCE(i.stock_available, 0) AS SIGNED) AS stock_available
FROM products p
JOIN product_types pt ON pt.id = p.product_type_id
LEFT JOIN product_inventory i ON i.product_id = p.id
WHERE (sqlc.arg(status) = '' OR p.status = sqlc.arg(status))
  AND (sqlc.arg(q) = '' OR CONCAT_WS(' ', p.name, p.sku, p.slug) LIKE sqlc.arg(q_like))
ORDER BY p.updated_at DESC, p.id
LIMIT ? OFFSET ?;

-- name: AdminCountProducts :one
SELECT COUNT(*) FROM products p
WHERE (sqlc.arg(status) = '' OR p.status = sqlc.arg(status))
  AND (sqlc.arg(q) = '' OR CONCAT_WS(' ', p.name, p.sku, p.slug) LIKE sqlc.arg(q_like));

-- name: AdminGetProduct :one
SELECT p.*,
       pt.name AS type_name, pt.slug AS type_slug,
       CAST(COALESCE(i.stock_total, 0) AS SIGNED) AS stock_total,
       CAST(COALESCE(i.stock_reserved, 0) AS SIGNED) AS stock_reserved,
       CAST(COALESCE(i.stock_sold, 0) AS SIGNED) AS stock_sold,
       CAST(COALESCE(i.stock_available, 0) AS SIGNED) AS stock_available
FROM products p
JOIN product_types pt ON pt.id = p.product_type_id
LEFT JOIN product_inventory i ON i.product_id = p.id
WHERE p.id = ?;

-- GetProductForUpdate locks the product row for the rest of the transaction.
-- name: GetProductIDBySKU :one
SELECT id FROM products WHERE sku = ?;

-- UpdateProductFromXsolla refreshes what the Xsolla catalog owns: name, texts, price.
-- name: UpdateProductFromXsolla :exec
UPDATE products
SET name = ?, short_description = ?, description = ?, price_minor = ?, currency = ?
WHERE id = ?;

-- name: GetProductTypeBySlug :one
SELECT * FROM product_types WHERE slug = ?;

-- name: GetProductForUpdate :one
SELECT * FROM products WHERE id = ? FOR UPDATE;

-- name: CreateProduct :exec
INSERT INTO products (id, product_type_id, sku, name, slug, short_description, description,
                      price_minor, currency, status, created_by)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'DRAFT', ?);

-- name: UpdateProduct :exec
UPDATE products
SET product_type_id = ?, sku = ?, name = ?, slug = ?, short_description = ?, description = ?,
    price_minor = ?, currency = ?
WHERE id = ?;

-- Publishing keeps the first published_at, so "newest" doesn't jump on re-publish.
-- name: SetProductStatus :exec
UPDATE products
SET status = sqlc.arg(status),
    published_at = CASE WHEN sqlc.arg(status) = 'PUBLISHED' THEN COALESCE(published_at, CURRENT_TIMESTAMP)
                        ELSE published_at END
WHERE id = sqlc.arg(id);

-- name: DeleteProduct :exec
DELETE FROM products WHERE id = ?;

-- name: AdminListProductCategories :many
SELECT c.id, c.name, c.slug
FROM product_categories pc JOIN categories c ON c.id = pc.category_id
WHERE pc.product_id = ? ORDER BY c.sort_order, c.name;

-- name: AdminListProductTags :many
SELECT t.id, t.name, t.slug
FROM product_tags ptg JOIN tags t ON t.id = ptg.tag_id
WHERE ptg.product_id = ? ORDER BY t.name;

-- name: ClearProductCategories :exec
DELETE FROM product_categories WHERE product_id = ?;

-- name: AddProductCategory :exec
INSERT INTO product_categories (product_id, category_id) VALUES (?, ?);

-- name: ClearProductTags :exec
DELETE FROM product_tags WHERE product_id = ?;

-- name: AddProductTag :exec
INSERT INTO product_tags (product_id, tag_id) VALUES (?, ?);

-- ---------- inventory ----------

-- name: GetInventory :one
SELECT * FROM product_inventory WHERE product_id = ?;

-- name: CreateInventory :exec
INSERT INTO product_inventory (id, product_id, stock_total) VALUES (?, ?, ?);

-- SetStockTotal only succeeds if the new total still covers reserved + sold copies.
-- name: SetStockTotal :execrows
UPDATE product_inventory
SET stock_total = sqlc.arg(stock_total)
WHERE product_id = sqlc.arg(product_id) AND stock_reserved + stock_sold <= sqlc.arg(stock_total);

-- ---------- media (public previews) ----------

-- name: AdminListProductMedia :many
SELECT * FROM product_media WHERE product_id = ? ORDER BY is_primary DESC, sort_order, created_at, id;

-- name: GetMedia :one
SELECT * FROM product_media WHERE id = ?;

-- name: CountProductMedia :one
SELECT COUNT(*) FROM product_media WHERE product_id = ?;

-- name: CreateMedia :exec
INSERT INTO product_media (id, product_id, original_filename, storage_key, mime_type, file_size,
                           width, height, alt_text, is_primary, sort_order)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateMedia :exec
UPDATE product_media SET alt_text = ?, is_primary = ?, sort_order = ? WHERE id = ?;

-- name: ClearPrimaryMedia :exec
UPDATE product_media SET is_primary = 0 WHERE product_id = ? AND is_primary = 1;

-- PromoteFirstMedia makes the first image primary; call it only after deleting the primary one.
-- name: PromoteFirstMedia :exec
UPDATE product_media SET is_primary = 1
WHERE product_id = ?
ORDER BY sort_order, created_at, id
LIMIT 1;

-- name: DeleteMedia :exec
DELETE FROM product_media WHERE id = ?;

-- name: ListAllStorageKeysForProduct :many
SELECT storage_key FROM product_media WHERE product_media.product_id = sqlc.arg(product_id)
UNION ALL
SELECT storage_key FROM product_files WHERE product_files.product_id = sqlc.arg(product_id);

-- ---------- product files (the paid downloads) ----------

-- name: AdminListProductFiles :many
SELECT * FROM product_files WHERE product_id = ? ORDER BY created_at, id;

-- name: GetProductFile :one
SELECT * FROM product_files WHERE id = ?;

-- name: CreateProductFile :exec
INSERT INTO product_files (id, product_id, original_filename, storage_key, file_extension, mime_type,
                           file_size, checksum_sha256, access_level, upload_status)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'READY');

-- name: UpdateProductFileAccess :exec
UPDATE product_files SET access_level = ? WHERE id = ?;

-- name: DeleteProductFile :exec
DELETE FROM product_files WHERE id = ?;

-- name: CountReadyPurchaseFiles :one
SELECT COUNT(*) FROM product_files
WHERE product_id = ? AND upload_status = 'READY' AND access_level = 'PURCHASE_REQUIRED';
