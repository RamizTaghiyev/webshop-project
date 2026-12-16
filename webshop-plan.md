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
| Payments         | ~~Stripe Checkout~~ → Xsolla Pay Station (sandbox), items synced to the Xsolla Catalog |
| Catalog source   | Our MySQL stays the source of truth (stock!); products are pushed to Xsolla by SKU |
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
| ❌ Missing      | Delivery (downloads, emails), real frontend                                                            |

---

## 3. Roadmap

One milestone ≈ one branch / PR.

| #  | Milestone                | Summary                                                                 | Status |
|----|--------------------------|-------------------------------------------------------------------------|--------|
| 1  | Catalog API              | Go ↔ MySQL via sqlc, public read endpoints, dev seed data, tests        | ✅ |
| 2  | Admin auth               | Superadmin bootstrap, login, sessions, role-checking middleware         | ✅ |
| 3  | Admin catalog management | CRUD, publish/archive, inventory, uploads, audit log                    | ✅ |
| 4  | Sales + Stripe           | Orders, stock reservation, Checkout Session, webhooks                   | ✅ |
| 4b | Stripe → Xsolla          | Remove Stripe; Xsolla payment token + Pay Station, webhooks, catalog item sync | ⬜ |
| 5  | Delivery                 | Download endpoint, emails, success page                                 | ⬜ |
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

### Milestone 4b: Replace Stripe with Xsolla
- [ ] Remove Stripe: `payments/stripe.go`, its test, the `stripe-go` dependency, `STRIPE_*` config, compose env, README section.
- [ ] Migration `000004`: `orders.stripe_session_id` → `payment_order_id` (Xsolla's order id); `products.xsolla_synced_at`.
- [ ] `payments/xsolla.go`: REST client (no official Go SDK), Basic auth, payment token, webhook signature.
- [ ] Checkout creates an Xsolla payment token and returns the Pay Station URL.
- [ ] `POST /api/xsolla/webhook`: `user_validation`, `order_paid`, `order_canceled`.
- [ ] Catalog sync: publishing/editing/archiving a product upserts or disables its Xsolla item.
- [ ] Integration tests on the fake provider; a real sandbox purchase.
- [ ] PR opened and merged.

Details: see section 8.

### Milestone 5: Delivery
- [ ] Issue download grants when an order becomes PAID (moved here from M4: the raw token is shown once, so it's created where it's delivered).
- [ ] `GET /api/downloads/{token}` checks the grant, then streams files with `PURCHASE_REQUIRED` access.
- [ ] Emails sent over SMTP; add **Mailpit** to compose for development.
- [ ] The order success page shows the download links.

### Milestone 6: Frontend (Vite + React + TS + Tailwind)
- [x] Mock storefront UI (layout, product cards, sidebar filters)
- [ ] Storefront on the real API: list, search, filters, product page.
- [ ] Cart in `localStorage`.
- [ ] Redirect to Stripe, then a success page.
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

## 8. Milestone 4b: Replace Stripe with Xsolla (plan)

- **Branch:** `feature/xsolla`, from `main`. Xsolla publishes no server-side Go SDK, so the client is plain REST (`net/http`, Basic auth) in `internal/payments/xsolla.go`, behind the existing `payments.Provider` interface. The checkout, order and sweeper logic stays as it is.
- **Needs from you:** a Publisher Account project with Web Shop / Catalog enabled: project id, API key, webhook secret, and the webhook URL set to `<public URL>/api/xsolla/webhook` (use a tunnel such as `ngrok` in development).

### 8.1 Flow

1. **Catalog sync.** When a product is published or a published product changes, upsert the Xsolla virtual item: `POST /v2/project/{project_id}/admin/items/virtual_items`, or `PUT …/sku/{sku}` if it exists.
   - Fields: `sku` = our product id (UUID; letters, digits and dashes are allowed, and it never changes the way a slug can), `name` / `description` as `{"en": …}`, `prices: [{amount, currency, is_default: true}]`, `is_enabled`, and `image_url` (public HTTPS URL of the primary image).
   - Archive or unpublish → `is_enabled: false`. Items are never deleted, so old orders keep their SKU.
   - Price: `price_minor` → `amount` in major units, by the currency's decimal places (USD 2, JPY 0).
   - The sync runs after commit, like the current Stripe call. On failure the product stays published locally with `xsolla_synced_at` NULL, and the sweeper loop retries unsynced products every minute.
2. **Checkout** (`POST /api/checkout`, body unchanged). Same transaction as today: lock, reserve, PENDING order. Then `POST /v3/project/{project_id}/admin/payment/token` with:
   - `user.id.value` = **our order id** (Xsolla requires a user id; guests have none). Also `user.email.value`, and `user.country.value` or `X-User-Ip` (one of the two is required; IPv4 only).
   - `purchase.items: [{sku, quantity: 1}]`.
   - `settings.external_id` = order id, `settings.return_url` = `PUBLIC_BASE_URL/checkout/success?order_id=…`.
   - `sandbox` from `XSOLLA_SANDBOX` (default true).
   - The response (`token`, `order_id`) gives us `payment_order_id`. The buyer is sent to `https://(sandbox-)secure.xsolla.com/paystation4/?token=…`.
   - Provider failure → release the hold and answer 502, as now.
3. **Webhooks** (`POST /api/xsolla/webhook`). Verify `Authorization: Signature <sha1(raw_body + webhook_secret)>` with a constant-time compare, else answer 400 `INVALID_SIGNATURE`.
   - `user_validation`: the user id is the order id. Answer 204 if the order is PENDING and its hold hasn't run out, else 400 `INVALID_USER`. This blocks paying for expired or unknown orders.
   - `order_paid` (order id in `user.external_id` / `billing.transaction.external_id`): run `finishOrder` (PENDING → PAID, reserved → sold).
   - `order_canceled`: if the order is PENDING, `releaseOrder`. If it is PAID (a refund), mark it REFUNDED and keep the copy counted as sold (the buyer may already have it; Milestone 5 revokes the download grants).
   - Answer 5xx only for our own DB errors, so Xsolla retries. A 4xx on `order_paid` can trigger an automatic refund, so unknown or mismatched orders are logged and answered 200. Transitions only move PENDING orders, so retries change nothing (as today).
4. **Sweeper:** unchanged (30-min hold + 5-min grace). It also retries the catalog sync.

### 8.2 Code changes

| Where | Change |
|---|---|
| `internal/payments/payments.go` | `Session` → `{OrderRef, URL}`. New event kind `EventValidateUser`. `Item` gets `SKU`. |
| `internal/payments/xsolla.go` (+ test) | Client: `CreateSession`, `ParseWebhook` (signature + the 3 types), `UpsertItem` / `DisableItem`. Tests use `httptest` against canned Xsolla responses and signed webhook bodies. |
| `internal/payments/fake.go` | Same new methods, so the integration tests keep running without the network. |
| `internal/api/checkout/` | Webhook route renamed to `/api/xsolla/webhook`. `user_validation` answers 204/400. Store `payment_order_id`. |
| `internal/api/admin/products.go` | After a status change or update, call the catalog sync (after commit). |
| `db/migrations/000004_xsolla.*` | Rename the column (unique index kept), add `products.xsolla_synced_at`. |
| `internal/config` | `XSOLLA_PROJECT_ID`, `XSOLLA_API_KEY`, `XSOLLA_WEBHOOK_SECRET`, `XSOLLA_SANDBOX`. Drop `STRIPE_*`. With no key, checkout answers 503 as before. |
| compose, `.env.example`, README, CLAUDE.md | Swap the Stripe settings and docs for Xsolla. |

### 8.3 Risks and things to confirm in the sandbox first

- **Token lifetime vs our 30-min hold.** Xsolla tokens live for days and can't be shortened per request. `user_validation` blocks *opening* Pay Station after the hold ends, but someone who opened it at minute 29 could still pay later. Plan: on `order_paid` for an EXPIRED order, try to reserve and sell a copy again. If none is left, log a WARNING for a manual refund, as today. Possible extra guard: Xsolla's `limits.per_item` ("global item limitation"), if the sandbox shows it decrements per purchase.
- Which webhook model the project uses. Projects created after 2025-01-22 get `order_paid` / `order_canceled`; older ones get `payment` / `refund`. The plan targets the new model.
- Whether `settings.external_id` is echoed back in webhooks (we don't depend on it: the user id already is the order id), and whether it is mandatory.
- `image_url` limits (280×280, ≤150 KB PNG/JPG, HTTPS): our uploads can be larger. First version: send it only when the file meets the limits, otherwise leave it out.
- Whether an order can be cancelled server-side when checkout fails after the token is created. Not found in the docs; harmless, because `user_validation` rejects it.

### 8.4 Verification

- [ ] `go vet ./... && TEST_DB_DSN=... go test -race ./...` passes. `TestCheckoutIntegration` is ported to the new webhook types, plus `user_validation` and catalog-sync cases. `TestXsollaParseWebhook` covers good, tampered and wrong-secret signatures.
- [ ] `grep -ri stripe backend` is empty, apart from migration 000003.
- [ ] Sandbox: publish a product → the item appears in Publisher Account. Checkout → Pay Station test card → `order_paid` → order PAID, stock sold. Abandon → the sweeper releases the stock. Refund in Publisher Account → REFUNDED.

