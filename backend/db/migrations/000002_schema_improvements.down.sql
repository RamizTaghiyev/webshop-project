ALTER TABLE `categories`
  DROP CHECK `chk_categories_sort`;

ALTER TABLE `product_media`
  DROP CHECK `chk_product_media_sort`,
  DROP CHECK `chk_product_media_height`,
  DROP CHECK `chk_product_media_width`,
  DROP CHECK `chk_product_media_size`,
  DROP INDEX `uq_product_media_primary`,
  DROP COLUMN `primary_product_id`;

ALTER TABLE `products`
  DROP CHECK `chk_products_currency`,
  DROP INDEX `idx_products_status_published`,
  ADD INDEX `idx_products_status` (`status`);

ALTER TABLE `products`
  DROP INDEX `ft_products_search`;

ALTER TABLE `admin_users`
  DROP CHECK `chk_admin_role`,
  DROP COLUMN `role`;
