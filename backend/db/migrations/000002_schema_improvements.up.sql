-- Admin roles (admin vs superadmin, see README).
ALTER TABLE `admin_users`
  ADD COLUMN `role` varchar(20) NOT NULL DEFAULT 'ADMIN' AFTER `password_hash`,
  ADD CONSTRAINT `chk_admin_role` CHECK (`role` IN ('ADMIN', 'SUPERADMIN'));

-- Storefront search.
ALTER TABLE `products`
  ADD FULLTEXT INDEX `ft_products_search` (`name`, `short_description`, `description`);

-- Storefront listing: "published, newest first". Replaces the single-column status index.
-- Also: currency must be a 3-letter upper-case ISO code ('c' = case-sensitive match).
ALTER TABLE `products`
  DROP INDEX `idx_products_status`,
  ADD INDEX `idx_products_status_published` (`status`, `published_at`),
  ADD CONSTRAINT `chk_products_currency` CHECK (REGEXP_LIKE(`currency`, '^[A-Z]{3}$', 'c'));

-- At most one primary image per product: the generated column is NULL for
-- non-primary rows, and a UNIQUE index allows any number of NULLs.
ALTER TABLE `product_media`
  ADD COLUMN `primary_product_id` char(36) GENERATED ALWAYS AS (IF(`is_primary`, `product_id`, NULL)) VIRTUAL,
  ADD UNIQUE INDEX `uq_product_media_primary` (`primary_product_id`),
  ADD CONSTRAINT `chk_product_media_size` CHECK (`file_size` > 0),
  ADD CONSTRAINT `chk_product_media_width` CHECK (`width` IS NULL OR `width` > 0),
  ADD CONSTRAINT `chk_product_media_height` CHECK (`height` IS NULL OR `height` > 0),
  ADD CONSTRAINT `chk_product_media_sort` CHECK (`sort_order` >= 0);

ALTER TABLE `categories`
  ADD CONSTRAINT `chk_categories_sort` CHECK (`sort_order` >= 0);
