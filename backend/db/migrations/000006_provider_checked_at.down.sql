ALTER TABLE `orders` DROP KEY `idx_orders_provider_checked`;
ALTER TABLE `orders` DROP COLUMN `provider_checked_at`;
