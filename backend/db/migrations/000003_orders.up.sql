-- Milestone 4: guest orders paid through Stripe Checkout.

-- One checkout attempt by a guest buyer. Stock is held (product_inventory.stock_reserved)
-- while the order is PENDING, and moves to stock_sold when it becomes PAID.
CREATE TABLE `orders` (
  `id` char(36) NOT NULL,
  `email` varchar(255) NOT NULL,
  `status` varchar(20) NOT NULL DEFAULT 'PENDING',
  `total_minor` bigint NOT NULL,
  `currency` char(3) NOT NULL,
  `stripe_session_id` varchar(255) DEFAULT NULL,
  `expires_at` timestamp NOT NULL,
  `paid_at` timestamp NULL DEFAULT NULL,
  `created_at` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_orders_stripe_session` (`stripe_session_id`),
  KEY `idx_orders_status_expires` (`status`, `expires_at`),
  KEY `idx_orders_email` (`email`),
  CONSTRAINT `chk_orders_status` CHECK (`status` IN ('PENDING', 'PAID', 'EXPIRED', 'REFUNDED')),
  CONSTRAINT `chk_orders_total` CHECK (`total_minor` >= 0),
  CONSTRAINT `chk_orders_currency` CHECK (REGEXP_LIKE(`currency`, '^[A-Z]{3}$', 'c'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- One copy of one product in an order. Name and price are copied so the order
-- still shows what was bought if the product changes later.
CREATE TABLE `order_items` (
  `id` char(36) NOT NULL,
  `order_id` char(36) NOT NULL,
  `product_id` char(36) NOT NULL,
  `product_name` varchar(255) NOT NULL,
  `unit_price_minor` bigint NOT NULL,
  `currency` char(3) NOT NULL,
  `created_at` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_order_items_product` (`order_id`, `product_id`),
  KEY `idx_order_items_product` (`product_id`),
  CONSTRAINT `fk_order_items_order` FOREIGN KEY (`order_id`) REFERENCES `orders` (`id`) ON DELETE CASCADE,
  CONSTRAINT `fk_order_items_product` FOREIGN KEY (`product_id`) REFERENCES `products` (`id`) ON DELETE RESTRICT,
  CONSTRAINT `chk_order_items_price` CHECK (`unit_price_minor` >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- A buyer's right to download what they paid for (issued in Milestone 5).
-- Only the sha256 of the token is stored; the token itself is sent to the buyer once.
CREATE TABLE `download_grants` (
  `id` char(36) NOT NULL,
  `order_item_id` char(36) NOT NULL,
  `token_hash` char(64) NOT NULL,
  `expires_at` timestamp NOT NULL,
  `download_count` int NOT NULL DEFAULT '0',
  `max_downloads` int NOT NULL DEFAULT '5',
  `created_at` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uq_download_grants_token` (`token_hash`),
  KEY `idx_download_grants_item` (`order_item_id`),
  CONSTRAINT `fk_download_grants_item` FOREIGN KEY (`order_item_id`) REFERENCES `order_items` (`id`) ON DELETE CASCADE,
  CONSTRAINT `chk_download_grants_count` CHECK (`download_count` >= 0),
  CONSTRAINT `chk_download_grants_max` CHECK (`max_downloads` > 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
