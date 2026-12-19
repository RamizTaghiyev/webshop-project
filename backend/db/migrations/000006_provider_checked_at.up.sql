-- Milestone 5b: poll Xsolla by when each order was last checked, not by expires_at.

-- provider_checked_at: when Xsolla was last asked about the order. The sweeper polls
-- the orders checked longest ago first (no starvation), backs off for EXPIRED and
-- PAID orders, and GET /api/orders/{id} skips the call if the last check is fresh.
ALTER TABLE `orders` ADD COLUMN `provider_checked_at` timestamp NULL DEFAULT NULL AFTER `provider_status`;
ALTER TABLE `orders` ADD KEY `idx_orders_provider_checked` (`status`, `provider_checked_at`);
