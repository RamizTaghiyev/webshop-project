ALTER TABLE `orders` DROP COLUMN `provider_status`;
ALTER TABLE `orders` RENAME INDEX `uq_orders_payment_order` TO `uq_orders_stripe_session`;
ALTER TABLE `orders` RENAME COLUMN `payment_order_id` TO `stripe_session_id`;
