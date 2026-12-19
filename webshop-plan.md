# Webshop Plan: Limited-Stock Digital Products

Working checklist. Tick items off (`- [x]`) as they're done; a milestone is ✅ once its PR is merged.

## 1. Context

The project felt stuck, so we stepped back to look at the whole project, compare it with what a webshop for limited-stock digital products needs, and agree on what's left.

The block most likely came from the unclear buying flow. That flow is now decided (guest checkout + Stripe), so the rest of the path is clear.

### Decisions

| Topic            | Decision                                      |
|------------------|-----------------------------------------------|
| Project type     | Portfolio / learning project                  |
| Buyer accounts   | Guest checkout with email (no customer login) |
| Payments         | ~~Stripe Checkout~~ → Xsolla Pay Station, **demo project 44056, sandbox, no credentials** |
| Catalog source   | Products are imported *from* the Xsolla demo catalog (by SKU); our MySQL owns stock and publishing |
| Payment status   | Polled from Xsolla (a project we don't own can't send webhooks) |
| Where to start   | Real backend first: DB + sqlc + products API  |

---

## 2. Current State

| Status          | What                                                                                                   |
|-----------------|--------------------------------------------------------------------------------------------------------|
| ✅ Done         | Schema: 13 tables (catalog, admins, sessions, audit log, settings, inventory), tested end to end      |
| ✅ Done         | Docker Compose: MySQL → migrate → API                                                                  |
| ✅ Done         | Milestone 1: catalog API (sqlc, public endpoints, seed data, tests): PR #2                            |
| ✅ Done         | Milestone 2: admin auth (sessions, roles, superadmin management): PR #3                               |
| 🟡 Mock only    | Storefront UI (Vite + React + TS + Tailwind) on `mockData.ts`, not calling the API yet: PR #1         |
| ✅ Done         | Milestone 3: admin catalog management (CRUD, publishing, inventory, uploads, audit log): PR #4        |
| ✅ Done         | Milestone 4: sales + Stripe Checkout (orders, stock holds, webhooks, sweeper): PR #5                  |
| ✅ Done         | Milestone 4b: Stripe → Xsolla demo (catalog import, Pay Station, status polling): PR #6                |
| ✅ Done         | Milestone 5: delivery (download links, email, Mailpit): PR #8                                          |
| ✅ Done         | Milestone 5b: backend cleanup and review (`backend-review.md`): PR #10                                 |
| ❌ Missing      | Real frontend                                                                                          |

---

## 3. Roadmap

One milestone ≈ one branch / PR.

| #  | Milestone                | Summary                                                                 | Status |
|----|--------------------------|-------------------------------------------------------------------------|--------|
| 1  | Catalog API              | Go ↔ MySQL via sqlc, public read endpoints, dev seed data, tests        | ✅ |
| 2  | Admin auth               | Superadmin bootstrap, login, sessions, role-checking middleware         | ✅ |
| 3  | Admin catalog management | CRUD, publish/archive, inventory, uploads, audit log                    | ✅ |
| 4  | Sales + Stripe           | Orders, stock reservation, Checkout Session, webhooks                   | ✅ |
| 4b | Stripe → Xsolla (demo)   | Remove Stripe; import the Xsolla demo catalog, Pay Station checkout, status polling | ✅ |
| 5  | Delivery                 | Download links, delivery email (success page → M6)                      | ✅ |
| 5b | Backend cleanup & review | Polling fixes, efficiency, faster tests, housekeeping (see backend-review.md) | ✅ |
| 6  | Frontend                 | Storefront, cart, checkout redirect, admin panel                        | 🟡 mock UI |
| 7  | Portfolio polish         | CI, README, rate limiting, optional deploy                              | ⬜ |

### Milestone 2: Admin auth
- [x] Bootstrap the superadmin with a CLI command (`server create-superadmin`).
- [x] Login with bcrypt.
- [x] Session cookie; store the **sha256 of the token** in `admin_sessions.token_hash`.
- [x] Auth middleware with role checks (`ADMIN` / `SUPERADMIN`).
- [x] Logout.
- [x] Superadmin management of admins.
- [x] Extras: change own password, CSRF guard (SameSite=Strict + Origin check), audit log for logins and account changes, integration tests.
- [x] PR opened and merged (#3).

Details: see section 5.

### Milestone 3: Admin catalog management
- [x] CRUD for products, types, categories and tags.
- [x] Publish and archive (`POST …/status`; publishing needs a downloadable file).
- [x] Inventory edits (can't go below reserved + sold).
- [x] Uploads of preview media and product files to local `STORAGE_DIR` (`storage_key`, sha256 checksum).
- [x] Write every change to `audit_logs`.
- [x] Extras: public `GET /api/media/…` for previews (+ `url` in product responses), admin file download, integration tests.
- [x] PR opened and merged (#4).

Details: see section 6.

### Milestone 4: Sales + Stripe

**Migration `000003`**

| Table             | Columns / notes                                                                                     |
|-------------------|-----------------------------------------------------------------------------------------------------|
| `orders`          | email, status (`PENDING` / `PAID` / `EXPIRED` / `REFUNDED`), total, currency, stripe_session_id, paid_at |
| `order_items`     | Price snapshot; one copy per product                                                                |
| `download_grants` | token_hash, expires_at, download_count, max_downloads                                               |

**Checkout flow**

1. `POST /api/checkout` reserves stock in a transaction (`SELECT … FOR UPDATE`, `stock_reserved + 1`).
2. Creates a Stripe Checkout Session that expires after **30 minutes**.
3. Stripe calls our webhook:

| Webhook event                 | Action                                                                 |
|-------------------------------|------------------------------------------------------------------------|
| `checkout.session.completed`  | Move stock from reserved → sold, mark order `PAID` (download grants: Milestone 5) |
| `checkout.session.expired`    | Release the reserved stock                                             |

4. A **sweeper job** also releases stale reservations (safety net if a webhook is missed).

- [x] Migration `000003` (orders, order_items, download_grants)
- [x] `POST /api/checkout` with stock reservation
- [x] Stripe Checkout Session (30 min expiry)
- [x] Webhook: `checkout.session.completed`
- [x] Webhook: `checkout.session.expired`
- [x] Sweeper job for stale reservations
- [x] PR opened and merged (#5, together with the backend restructure).

Details: see section 7.

### Milestone 4b: Replace Stripe with Xsolla (demo project, no credentials)
- [x] Remove Stripe: `payments/stripe.go`, its test, the `stripe-go` dependency, `STRIPE_*` config, compose env, README section.
- [x] Migration `000004`: `orders.stripe_session_id` → `payment_order_id` (Xsolla's order id), plus `orders.provider_status`.
- [x] `payments/xsolla.go`: plain REST client (Xsolla has no server-side Go SDK) for the catalog, guest cart → Pay Station token, and order status.
- [x] `POST /api/admin/xsolla/import`: demo catalog → DRAFT products (SKU, name, texts, price, image); re-import refreshes them.
- [x] Checkout via Xsolla: products need a SKU; Xsolla's cart total must equal ours; returns the sandbox Pay Station URL.
- [x] Payment status by polling (sweeper every minute + `GET /api/orders/{id}`): paid, cancelled/expired, refund, late payment.
- [x] Tests: client unit tests on `httptest`; integration tests on the fake (checkout, polling, sweeper, import).
- [x] Live check against the demo in a throwaway database: import of 36 items in 3 s, publish, checkout → sandbox Pay Station opens, status polled.
- [x] A sandbox payment with a test card: order PAID, Xsolla status `done`, stock 5 → 1 sold (2026-12-16).
- [x] PR opened and merged (#6).

Details: see section 8.

### Milestone 5: Delivery
- [x] Issue download grants when an order becomes PAID (moved here from M4: the raw token is shown once, so it's created where it's delivered).
- [x] `GET /api/downloads/{token}` checks the grant, then streams files with `PURCHASE_REQUIRED` access.
- [x] Emails sent over SMTP; add **Mailpit** to compose for development.
- [x] PR opened and merged (#8).

### Milestone 5b: Backend cleanup and review
Findings, evidence and proposed fixes: `backend-review.md`. Say "review backend" to re-check them and choose the scope.
- [x] Review the backend; findings in `backend-review.md` (2026-12-18).
- [x] Choose the scope: all four groups, A–D (2026-12-19).
- [x] A. Polling: track the last check per order (migration 000006), back off for PAID/EXPIRED, no starvation, throttle `GET /api/orders/{id}`, poll a few at a time with a timeout.
- [x] B. Efficiency: `InterpolateParams`, a timeout on the image import client, `Sync()` before rename.
- [x] C. Tests: run in parallel, cheap bcrypt in tests, explain the 124 s import-test outlier (Docker Desktop disk stalls, see backend-review.md).
- [x] D. Housekeeping: delete expired sessions, top-level `PUBLIC_BASE_URL`, `internal/money`, absolute download URLs, shared test helpers, CLAUDE.md.
- [x] PR opened and merged (#10).

### Milestone 6: Frontend (Vite + React + TS + Tailwind)
- [x] Mock storefront UI (layout, product cards, sidebar filters)
- [ ] Storefront on the real API: list, search, filters, product page.
- [ ] Cart in `localStorage`.
- [ ] Redirect to Xsolla Pay Station, then a success page that polls `GET /api/orders/{id}`.
- [ ] The success page shows each item's download link (moved here from M5: the API already returns them).
- [ ] Admin panel.

### Milestone 7: Portfolio polish
- [ ] GitHub Actions CI: `go vet`, tests, migrations.
- [ ] README with screenshots and architecture.
- [ ] Rate limiting on checkout, downloads and admin login.
- [ ] Optional deploy.
- [ ] Later: try the [Xsolla AI Toolkit](https://github.com/xsolla/xsolla-ai-kit) (Claude Code plugin: `/plugin marketplace add xsolla/xsolla-ai-kit`, then `/plugin install xsolla-ai-kit@xsolla-ai-kit`; needs the Xsolla CLI ≥ 1.9.4). Its `webhooks-impl` / `headless-checkout-integration` skills can review 4b.

---

## 4. Milestone 1: Catalog API ✅ (merged in PR #2)

### 4.1 Setup

- **Branch:** `catalog-api`, from `main`.
- **Dependencies:**
  - `github.com/go-sql-driver/mysql`
  - sqlc v2 for code generation
- **sqlc config** (`backend/sqlc.yaml`):

  | Setting  | Value            |
  |----------|------------------|
  | engine   | `mysql`          |
  | schema   | `db/migrations`  |
  | queries  | `db/queries`     |
  | output   | `internal/db`    |

  The generated code is committed.

### 4.2 Files

| File                                   | Purpose                                                                                       |
|----------------------------------------|-----------------------------------------------------------------------------------------------|
| `backend/sqlc.yaml`                    | sqlc configuration (above)                                                                    |
| `backend/db/queries/catalog.sql`       | Catalog queries (see 4.3)                                                                     |
| `backend/internal/config/config.go`    | Reads `PORT`, `DB_HOST`, `DB_PORT`, `DB_NAME`, `DB_USER`, `DB_PASSWORD` (same names as `docker-compose.yml` and `.env`). DSN uses `parseTime=true&loc=UTC` |
| `backend/internal/api/server.go`       | Mux; `writeJSON` and `logRequests` moved here from `main.go`                                 |
| `backend/internal/api/products.go`     | Product handlers                                                                              |
| `backend/internal/api/taxonomy.go`     | Product type and category handlers                                                            |
| `backend/internal/api/errors.go`       | Consistent `{"error": "..."}` responses                                                       |
| `backend/main.go`                      | Load config, open `sql.DB` (pool limits, ping with retry), keep graceful shutdown, DB-aware health check |
| `backend/db/seed/dev.sql`              | Dev seed data (not a migration; see 4.6)                                                      |
| `README.md`                            | Endpoints, sqlc regeneration command, seed command                                            |

### 4.3 Queries (`catalog.sql`)

| Query                        | Details                                                                                     |
|------------------------------|---------------------------------------------------------------------------------------------|
| `ListPublishedProducts`      | Filters: type slug, category slug, tag slug, `MATCH … AGAINST` search. Sort: newest or price. `LIMIT` / `OFFSET`. Joins inventory for `stock_available` and the primary media |
| `CountPublishedProducts`     | Same filters, for pagination                                                                |
| `GetPublishedProductBySlug`  | Plus that product's media, tags and categories                                              |
| `ListActiveProductTypes`     | —                                                                                           |
| `ListActiveCategories`       | —                                                                                           |

> **Optional filters** use the `(? = '' OR col = ?)` pattern, because sqlc and MySQL don't support dynamic SQL.

### 4.4 Endpoints

| Method | Path                        | Notes                                                                                   |
|--------|-----------------------------|-----------------------------------------------------------------------------------------|
| GET    | `/api/health`               | Reports DB status via `db.PingContext`; **503** if the DB is down                       |
| GET    | `/api/products`             | Params: `q`, `type`, `category`, `tag`, `sort` (`newest` \| `price_asc` \| `price_desc`), `page`, `limit` (max 50) |
| GET    | `/api/products/{slug}`      | **404** unless status is `PUBLISHED`                                                    |
| GET    | `/api/product-types`        | Active product types                                                                    |
| GET    | `/api/categories`           | Active categories                                                                       |

### 4.5 Response Shape

- **Product fields:** `price_minor` + `currency`, `stock_available`, `primary_image` (the `storage_key` for now).
- **List wrapper:**
  ```json
  { "items": [...], "total": 0, "page": 1, "limit": 20 }
  ```

### 4.6 Seed Data (`db/seed/dev.sql`)

- One admin
- Product types (3D model, audio, image, …)
- Categories and tags
- About 8 published products with inventory

Applied with `docker compose exec db mysql` (command documented in the README).

### 4.7 Tests

| Kind              | Location / setup                                                                  | Covers                                                                 |
|-------------------|-----------------------------------------------------------------------------------|------------------------------------------------------------------------|
| Integration       | `backend/internal/api/*_test.go`, real MySQL from `TEST_DB_DSN` (compose DB on port 3307); **skipped if unset**. Seed in a transaction or fixture | Filters, search, pagination, 404 for drafts, `stock_available` |
| Handler unit      | `backend/internal/api/*_test.go`                                                  | Query-param validation                                                 |

### 4.8 Verification Checklist

- [ ] `docker compose down -v && docker compose up --build -d`, then apply `dev.sql`.
- [ ] `curl localhost:$BACKEND_PORT/api/health` returns `{"status":"ok","db":"ok"}`.
- [ ] Stop the `db` container: health returns **503**.
- [ ] Manual `curl` checks:
  - [ ] `/api/products`: seeded items with `total`
  - [ ] `/api/products?q=tree`
  - [ ] `/api/products?type=audio`
  - [ ] `/api/products?sort=price_asc`
  - [ ] `/api/products/<slug>`
  - [ ] A draft slug returns 404
- [ ] `cd backend && go vet ./... && TEST_DB_DSN=... go test ./...` passes.
- [ ] `sqlc generate` produces no diff (the generated code is current).

> ⚠️ **Port note:** your own `go run` is still on `:8080`. Use `BACKEND_PORT=8081`, or stop it first.

---

## 5. Milestone 2: Admin auth (implementation)

- **Branch:** `feature/admin-auth`, from `main`.
- **Dependencies:** `golang.org/x/crypto/bcrypt`, `golang.org/x/term` (pinned to versions that support Go 1.25).

### 5.1 Files

| File                                  | Purpose                                                                                   |
|---------------------------------------|-------------------------------------------------------------------------------------------|
| `backend/db/queries/admin.sql`        | Admin users, sessions and audit log queries (sqlc → `internal/db/admin.sql.go`)          |
| `backend/internal/auth/`              | bcrypt hashing (cost 12, 10-72 chars), session tokens + sha256, UUIDs, username/email validation |
| `backend/internal/api/auth.go`        | Login, logout, `me`, change password, `requireAdmin` / `requireSuperadmin` middleware, audit helper |
| `backend/internal/api/admins.go`      | Superadmin: list, create, update (role / status / password reset) admins                 |
| `backend/internal/api/json.go`        | Strict JSON body decoding (Content-Type, size limit, unknown fields)                     |
| `backend/cli.go`                      | `server create-superadmin -username … -email …`                                          |
| `backend/internal/config/config.go`   | `ADMIN_SESSION_TTL` (default `12h`), `COOKIE_SECURE`; DB session forced to UTC           |

### 5.2 Endpoints

| Method | Path                          | Access     |
|--------|-------------------------------|------------|
| POST   | `/api/admin/login`            | public     |
| POST   | `/api/admin/logout`           | public     |
| GET    | `/api/admin/me`               | admin      |
| POST   | `/api/admin/me/password`      | admin      |
| GET    | `/api/admin/admins`           | superadmin |
| POST   | `/api/admin/admins`           | superadmin |
| PATCH  | `/api/admin/admins/{id}`      | superadmin |

### 5.3 Rules

- Same **401** for unknown user, wrong password and disabled account (and the same bcrypt cost, so timing doesn't reveal accounts).
- Disabling an admin or resetting their password revokes all their sessions; changing your own password keeps only the current one.
- A superadmin can't change their own role or status, so there is always one active superadmin.
- Expired and revoked sessions older than 7 days are deleted on each login.
- Login rate limiting is left for milestone 7.

### 5.4 Verification Checklist

- [x] `go vet ./... && TEST_DB_DSN=... go test ./...` passes (`TestAdminAuthIntegration` covers login, roles, disable, password reset/change, expiry, logout, audit log).
- [x] `sqlc generate` leaves the catalog code unchanged; `admin.sql.go` is generated.
- [x] `create-superadmin` works, rejects duplicates and weak passwords.
- [x] Manual `curl`: login sets the cookie, `me` works, logout → `me` returns 401.
- [ ] Same checks against Docker Compose (`docker compose exec backend /app/server create-superadmin …`).

---

## 6. Milestone 3: Admin catalog management (implementation)

- **Branch:** `feature/admin-catalog`, from `main`. No new dependencies, no migration (the schema already had every table).

### 6.1 Files

| File                                    | Purpose                                                                                 |
|-----------------------------------------|-----------------------------------------------------------------------------------------|
| `backend/db/queries/admin_catalog.sql`  | Admin queries: all statuses, taxonomy CRUD, links, inventory, media, files              |
| `backend/internal/storage/`             | Local disk storage: atomic writes (temp file + rename), streaming sha256, size limit, safe keys |
| `backend/internal/api/admin_taxonomy.go`| Product types, categories (cycle check), tags                                           |
| `backend/internal/api/admin_products.go`| Product CRUD, status changes, inventory                                                 |
| `backend/internal/api/admin_uploads.go` | Media and file uploads (streamed multipart), public media serving, admin download       |
| `backend/internal/api/admin_helpers.go` | PATCH fields (absent / null / value), slugs, MySQL error → HTTP status mapping          |
| `backend/internal/config/config.go`     | `STORAGE_DIR`, `MAX_IMAGE_MB` (10), `MAX_FILE_MB` (512)                                 |

### 6.2 Rules

- New products are **DRAFT**; only drafts can be deleted (published / archived ones may have buyers later).
- Publishing needs an active product type and at least one READY `PURCHASE_REQUIRED` file; the last such file of a published product can't be deleted or hidden.
- Re-publishing keeps the first `published_at`.
- `stock_total` can't go below `stock_reserved + stock_sold`.
- Exactly one primary image per product: the first upload becomes primary, deleting it promotes the next.
- Images are checked by content (PNG/JPEG/GIF/WebP), not by file name; previews are public, product files never are.
- Uploads stream to disk and get a 30-minute deadline (the server's normal timeouts are 15 s).
- Errors: validation **400**, unknown id **404**, duplicate slug/SKU or rule violation **409**, too large **413**, wrong type **415**.

### 6.3 Verification Checklist

- [x] `go vet ./... && TEST_DB_DSN=... go test ./...` passes (`TestAdminCatalogIntegration`: taxonomy, product CRUD, publish rules, media + primary handling, files + checksum, inventory, archive/delete, exact audit counts).
- [x] `sqlc generate` leaves the earlier generated code unchanged.
- [x] Real server: 300 MB upload over a throttled 20 s connection succeeds; sha256 matches.
- [x] Same checks against Docker Compose (tests against the compose DB + end-to-end smoke run against the container).

---

## 7. Milestone 4: Sales + Stripe (implementation) ✅ (merged in PR #5)

- **Branch:** `feature/sales-stripe`, from `main`. New dependency: `github.com/stripe/stripe-go/v87`.

### 7.1 Files

| File                                     | Purpose                                                                                 |
|------------------------------------------|-----------------------------------------------------------------------------------------|
| `backend/db/migrations/000003_orders.*`  | `orders`, `order_items` (name/price snapshot), `download_grants` (used in M5)           |
| `backend/db/queries/orders.sql`          | Lock products + inventory, reserve / release / sell stock, order status changes         |
| `backend/internal/payments/`             | `Provider` interface; Stripe implementation (Checkout Session, webhook signature); fake for tests |
| `backend/internal/api/checkout.go`       | `POST /api/checkout`                                                                     |
| `backend/internal/api/webhook.go`        | `POST /api/stripe/webhook`                                                               |
| `backend/internal/api/orders.go`         | `finishOrder` / `releaseOrder` (shared), sweeper                                         |
| `backend/internal/config/config.go`      | `STRIPE_SECRET_KEY`, `STRIPE_WEBHOOK_SECRET`, `PUBLIC_BASE_URL`                          |

### 7.2 Rules

- Checkout locks the products and inventory rows (`FOR UPDATE`, in id order: no deadlocks), checks PUBLISHED, stock and one currency, holds one copy each and writes a PENDING order, all in one transaction.
- The Stripe call happens after commit (no locks held while waiting on the network). If it fails, the hold is released and the order marked EXPIRED (**502**).
- The Stripe session expires with the hold (30 min). The order id is the session's `client_reference_id` and its idempotency key.
- Cards only, so a completed checkout means paid. `payment_status: unpaid` is logged and waited on.
- Webhook state changes only move PENDING orders, so duplicate events and sweeper races change nothing. Events for another session id are ignored. Only DB errors return 500 (Stripe retries).
- The sweeper waits a 5-minute grace period after the hold, so Stripe's own `expired` event wins. A `completed` for an EXPIRED order is logged as a WARNING for a manual refund.
- No Stripe key: the shop runs, checkout and webhook answer **503**.

### 7.3 Verification Checklist

- [x] `go vet ./... && TEST_DB_DSN=... go test -race ./...` passes (`TestCheckoutIntegration`: validation, reserve, webhook paid/expired/duplicates/mismatch, provider failure, 10 concurrent buyers for the last copy, sweeper; `TestStripeParseWebhook`: real Stripe signatures, tampered/old/wrong-secret rejected).
- [ ] Docker Compose: migration 000003 applies, and down/up works.
- [ ] Real Stripe test-mode payment (needs a Stripe account + CLI; see README "Checkout and payments").

---

## 8. Milestone 4b: Replace Stripe with Xsolla (implementation) ✅ (merged in PR #6)

- **Branch:** `feature/xsolla`, from `main`. The `stripe-go` dependency is removed, and nothing new replaces it: `net/http` only.
- **Mode, as the user decided:** Xsolla's **public demo project `44056`**, **sandbox**, **no credentials, no changes on Xsolla's side**. That rules out the admin API (pushing products, server-side tokens) and webhooks, so:
  - products are imported *from* the demo catalog instead of pushed to it;
  - payment status is polled instead of received.
- **Checked live against the demo (2026-12-16):** the catalog read, guest cart fill, `payment/cart` with `sandbox` and `return_url`, and order status with the same guest header all work without credentials. A UUID is accepted as the guest id.

### 8.1 Flow

1. **Import** (`POST /api/admin/xsolla/import`, admin). `GET /v2/project/44056/items/virtual_items` (paged) lists the real-money items. Free ones and virtual-currency-only ones are skipped (36 of 38 items are kept).
   - A new SKU becomes a DRAFT product: `sku`, name, description, `price_minor` (decimal → minor units by currency), type "Xsolla items" (created once, slug `xsolla-items`), stock 0, plus its image downloaded (HTTPS only, size-capped, checked by content, 6 at a time) as the primary preview.
   - A known SKU gets Xsolla's current name, texts and price.
   - Everything runs in one transaction with one audit row. Images are fetched after commit.
   - The admin then sets stock, uploads the file and publishes, as before.
2. **Checkout** (`POST /api/checkout`, body unchanged). Same transaction as before: lock, check, reserve, PENDING order. A product without a SKU → 409. After commit:
   1. `PUT …/cart/fill` with `x-unauthorized-id: <our order id>` (the buyer's guest id).
   2. `POST …/payment/cart` with `{"sandbox": true, "settings": {"return_url": PUBLIC_BASE_URL/checkout/success?order_id=…}}` returns the token and Xsolla's order id. The id is saved in `orders.payment_order_id`; if saving fails, the order is released (500), since we couldn't find the payment later.
   3. If the cart total or currency differs from our order, the order is released and the answer is 409 (the demo prices changed: re-import).
   4. Answer: `{order_id, checkout_url: https://sandbox-secure.xsolla.com/paystation4/?token=…, expires_at}`.
3. **Polling** (`GET …/order/{xsolla id}`, same guest header). The sweeper runs every minute for PENDING orders, and for EXPIRED or PAID orders whose hold ended less than 24 h ago, after a back-off (5 min in the first hour after the hold, then 30 min; `orders.provider_checked_at`, M5b). `GET /api/orders/{id}` also polls a PENDING order at once, at most every 5 s. `orders.provider_status` stores the last status seen, so each change is handled once:

   | Xsolla | Our order | Result |
   |---|---|---|
   | `paid` / `done` | PENDING | PAID; held copies → sold |
   | `paid` / `done` | EXPIRED | Copies sold again if available (PAID); else a WARNING for a manual refund |
   | `canceled` / `expired` / unknown | PENDING | EXPIRED; held copies released |
   | `canceled` | PAID | REFUNDED (copies stay sold: the buyer may have the files) |

4. **Sweeper:** after the 30-min hold and a 5-min grace, it polls once more (a payment wins) and then releases the order.

### 8.2 Files

| File | Change |
|---|---|
| `internal/payments/payments.go` | `Provider`: `CreateSession`, `OrderStatus`, `Catalog`. Types `Item{SKU}`, `Session{ProviderOrderID, URL, TotalMinor, Currency}`, `OrderStatus`, `CatalogItem`. |
| `internal/payments/xsolla.go` (+ test) | The client and `parseAmount` (exact decimal → minor units, 0/2/3-decimal currencies). |
| `internal/payments/fake.go` | Settable statuses, price drift, catalog, and failure mode. |
| `internal/api/checkout/` | `checkout.go` (SKU and price checks), `orders.go` (polling, `sellLate`, sweeper), `status.go` (`GET /api/orders/{id}`). `webhook.go` removed. |
| `internal/api/admin/xsolla.go` | The import. `uploads.go` gains the shared `imageSize`. |
| `db/migrations/000004_xsolla.*`, `db/queries/` | Column rename, `provider_status`, and queries for polling, late sale, refund, and SKU lookup. |
| `internal/config`, `main.go` | `XSOLLA_PROJECT_ID` (default 44056; empty = checkout off), `XSOLLA_SANDBOX` (default true), `XSOLLA_API_URL`. |

### 8.3 Known limits

- **Late payment:** Pay Station tokens outlive our 30-min hold and can't be shortened, so a buyer can pay after the hold. Covered by `sellLate` and the WARNING.
- **Demo prices** can change at any time: checkout refuses on a mismatch, and re-running the import fixes it.
- Demo orders are shared with everyone who uses the demo project. Never use it with real money (`XSOLLA_SANDBOX=false`).

### 8.4 Later, with our own Xsolla project (needs credentials)

- Push our own products to the Catalog with the admin API (`POST/PUT /v2/project/{id}/admin/items/virtual_items`, Basic auth `project_id:api_key`). Our MySQL stays the stock authority.
- Create server-side tokens (`POST /v3/project/{id}/admin/payment/token`, user id = order id, `settings.external_id`).
- Signed webhooks instead of polling: `Authorization: Signature sha1(raw_body + secret)`. `user_validation` answers 204 or 400 `INVALID_USER` and blocks expired orders. `order_paid`, `order_canceled`. Answer 5xx only for our own errors, since a 4xx can auto-refund.
- Then the Xsolla AI Toolkit (Milestone 7) to review the integration.

### 8.5 Verification

- [x] `go vet ./... && TEST_DB_DSN=... go test -race ./...` passes.
- [x] Migration 000004 up, down and up again on a fresh database.
- [x] `grep -ri stripe backend` finds only migrations 000003 and 000004 (history).
- [x] Live demo, in a throwaway DB: import (36 items, 35 images, 3 s), publish, checkout → sandbox Pay Station loads (200), `provider_status = new` after polling.
- [x] Pay with a sandbox test card in the browser → the order turned PAID (Xsolla order 825034823, status `done`; stock 1 sold, 4 available).

---

## 9. Milestone 5: Delivery (implementation) ✅ (merged in PR #8)

Branch `feature/delivery`.

### 9.1 Flow

- `finishOrder` and `sellLate` create one `download_grants` row per order item in the transaction that marks the order PAID.
- Token = `base64url(HMAC-SHA256(DOWNLOAD_SECRET, "download:" + grant id))`; only `sha256(token)` is stored, and the server recomputes the token for the order page and the email.
- `GET /api/downloads/{token}` lists the files; `…/files/{file_id}` streams one and counts it with a conditional `UPDATE` (`download_count < max_downloads AND expires_at > now`), so parallel downloads can't pass the limit.
- The sweeper sends the delivery email: it claims `orders.delivery_email_sent_at` first (no double sends) and clears it again if sending fails (retry). Orders paid longer ago than the link TTL are skipped.

### 9.2 Files

| File | What |
|---|---|
| `db/migrations/000005_delivery.*.sql` | `orders.delivery_email_sent_at` + index. |
| `db/queries/delivery.sql` | Grants, downloadable files, download counting, email claim. |
| `internal/api/checkout/delivery.go` | Issue grants, links, delivery email. |
| `internal/api/delivery/` | Download endpoints. |
| `internal/mail/` | SMTP sender, log sender, fake for tests. |
| `internal/auth` | `DownloadToken`. |
| `internal/config`, `main.go` | `DOWNLOAD_SECRET`, `DOWNLOAD_TTL`, `DOWNLOAD_MAX`, `SMTP_*`, `MAIL_FROM`. |
| `docker-compose.yml` | Mailpit (SMTP 1025, inbox 8025). |
| `tests/integration/delivery_test.go` | `TestDeliveryIntegration`. |

### 9.3 Verification

- [x] `go vet ./... && go test ./...` passes (unit tests; integration tests compile).
- [x] `TEST_DB_DSN=... go test -race ./...` passes (`TestDeliveryIntegration`: grants on payment and late payment, order-page links, listing, download counting, Range/HEAD, other files 404, used up/expired 410, refund 403, concurrent downloads, email once + retry + TTL cutoff).
- [x] Migration 000005 up, down and up again (dev database: 5 → 4 → 5).
- [x] Compose starts Mailpit; the backend logs `mail: smtp mailpit:1025`; `mail.SMTP` delivers to Mailpit (UTF-8 subject intact).
- [x] Live (2026-12-18): sandbox card payment → order PAID (Xsolla `done`), download link on the order page, delivery email in Mailpit in the same second, link lists `pack.zip`, download matches the uploaded sha256, `downloads_left` 5 → 4.
