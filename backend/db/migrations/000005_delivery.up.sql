-- Milestone 5: delivery. download_grants (000003) already holds the download links;
-- this only records whether the buyer's delivery email went out.

-- delivery_email_sent_at: set when the email is claimed for sending (and cleared
-- again if sending fails), so each paid order is emailed once and retried on failure.
ALTER TABLE `orders` ADD COLUMN `delivery_email_sent_at` timestamp NULL DEFAULT NULL AFTER `paid_at`;
ALTER TABLE `orders` ADD KEY `idx_orders_delivery_email` (`status`, `delivery_email_sent_at`, `paid_at`);
