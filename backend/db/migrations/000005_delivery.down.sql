ALTER TABLE `orders` DROP KEY `idx_orders_delivery_email`;
ALTER TABLE `orders` DROP COLUMN `delivery_email_sent_at`;
