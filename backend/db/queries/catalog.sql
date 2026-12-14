-- Public catalog queries (storefront). Only PUBLISHED products are visible.
--
-- Optional filters use the pattern (arg = empty-string OR col = arg), so an empty arg means no filter.
-- search_expr is a ready-made BOOLEAN MODE expression built in Go; search is the same
-- value, used only to switch the filter off when empty (sqlc cannot reuse an arg inside AGAINST).

-- name: ListPublishedProducts :many
SELECT p.id, p.name, p.slug, p.short_description, p.price_minor, p.currency, p.published_at,
       pt.slug AS type_slug, pt.name AS type_name,
       CAST(COALESCE(i.stock_available, 0) AS SIGNED) AS stock_available,
       m.storage_key AS primary_image_key, m.alt_text AS primary_image_alt
FROM products p
JOIN product_types pt ON pt.id = p.product_type_id
LEFT JOIN product_inventory i ON i.product_id = p.id
LEFT JOIN product_media m ON m.product_id = p.id AND m.is_primary = 1
WHERE p.status = 'PUBLISHED'
  AND (sqlc.arg(type_slug) = '' OR pt.slug = sqlc.arg(type_slug))
  AND (sqlc.arg(category_slug) = '' OR EXISTS (
        SELECT 1 FROM product_categories pc JOIN categories c ON c.id = pc.category_id
        WHERE pc.product_id = p.id AND c.slug = sqlc.arg(category_slug) AND c.is_active = 1))
  AND (sqlc.arg(tag_slug) = '' OR EXISTS (
        SELECT 1 FROM product_tags ptg JOIN tags t ON t.id = ptg.tag_id
        WHERE ptg.product_id = p.id AND t.slug = sqlc.arg(tag_slug)))
  AND (sqlc.arg(search) = '' OR MATCH (p.name, p.short_description, p.description) AGAINST (sqlc.arg(search_expr) IN BOOLEAN MODE))
ORDER BY
  CASE WHEN sqlc.arg(sort) = 'price_asc' THEN p.price_minor END ASC,
  CASE WHEN sqlc.arg(sort) = 'price_desc' THEN p.price_minor END DESC,
  p.published_at DESC, p.id
LIMIT ? OFFSET ?;

-- name: CountPublishedProducts :one
SELECT COUNT(*)
FROM products p
JOIN product_types pt ON pt.id = p.product_type_id
WHERE p.status = 'PUBLISHED'
  AND (sqlc.arg(type_slug) = '' OR pt.slug = sqlc.arg(type_slug))
  AND (sqlc.arg(category_slug) = '' OR EXISTS (
        SELECT 1 FROM product_categories pc JOIN categories c ON c.id = pc.category_id
        WHERE pc.product_id = p.id AND c.slug = sqlc.arg(category_slug) AND c.is_active = 1))
  AND (sqlc.arg(tag_slug) = '' OR EXISTS (
        SELECT 1 FROM product_tags ptg JOIN tags t ON t.id = ptg.tag_id
        WHERE ptg.product_id = p.id AND t.slug = sqlc.arg(tag_slug)))
  AND (sqlc.arg(search) = '' OR MATCH (p.name, p.short_description, p.description) AGAINST (sqlc.arg(search_expr) IN BOOLEAN MODE));

-- name: GetPublishedProductBySlug :one
SELECT p.id, p.sku, p.name, p.slug, p.short_description, p.description,
       p.price_minor, p.currency, p.published_at,
       pt.slug AS type_slug, pt.name AS type_name,
       CAST(COALESCE(i.stock_available, 0) AS SIGNED) AS stock_available
FROM products p
JOIN product_types pt ON pt.id = p.product_type_id
LEFT JOIN product_inventory i ON i.product_id = p.id
WHERE p.slug = ? AND p.status = 'PUBLISHED';

-- name: ListProductMedia :many
SELECT id, storage_key, mime_type, width, height, alt_text, is_primary, sort_order
FROM product_media
WHERE product_id = ?
ORDER BY is_primary DESC, sort_order, created_at, id;

-- name: ListProductTags :many
SELECT t.name, t.slug
FROM product_tags ptg JOIN tags t ON t.id = ptg.tag_id
WHERE ptg.product_id = ?
ORDER BY t.name;

-- name: ListProductCategories :many
SELECT c.name, c.slug
FROM product_categories pc JOIN categories c ON c.id = pc.category_id
WHERE pc.product_id = ? AND c.is_active = 1
ORDER BY c.sort_order, c.name;

-- name: ListActiveProductTypes :many
SELECT id, name, slug, description
FROM product_types
WHERE is_active = 1
ORDER BY name;

-- name: ListActiveCategories :many
SELECT id, parent_id, name, slug, description, sort_order
FROM categories
WHERE is_active = 1
ORDER BY sort_order, name;
