-- Milestone 4b: Stripe replaced by Xsolla Pay Station (demo project, polled, no webhooks).

-- payment_order_id: Xsolla's order id.
ALTER TABLE `orders` RENAME COLUMN `stripe_session_id` TO `payment_order_id`;
ALTER TABLE `orders` RENAME INDEX `uq_orders_stripe_session` TO `uq_orders_payment_order`;

-- provider_status: the last order status Xsolla reported (new / paid / done /
-- canceled / expired), so a change is acted on and logged once, not on every poll.
ALTER TABLE `orders` ADD COLUMN `provider_status` varchar(20) DEFAULT NULL AFTER `payment_order_id`;
