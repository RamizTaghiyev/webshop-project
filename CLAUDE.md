# CLAUDE.md

A webshop for limited-stock digital products (portfolio / learning project). Guests buy without an account, pay through Xsolla Pay Station (sandbox, demo project), and get their files after paying. The backend is Go + MySQL. The frontend is a Vite + React + TS + Tailwind storefront that still runs on `frontend/src/mockData.ts`.

- Roadmap, milestones and design decisions: `webshop-plan.md`. Tick items there when you finish them.
- Endpoint reference and setup details: `README.md`.

## Payments: Xsolla Pay Station, demo mode (Milestone 4b)

Stripe is gone. Payments go through Xsolla, against Xsolla's **public demo project `44056`** in **sandbox**: no account, no API key, and nothing is ever changed on Xsolla's side. The user asked for this setup; keep it credential-free unless they say otherwise. The details are in `webshop-plan.md` section 8.

- **Products come from Xsolla.** `POST /api/admin/xsolla/import` copies the demo catalog's real-money items into `products`:
  - The Xsolla SKU goes into `products.sku`.
  - New SKUs become DRAFT products (type `xsolla-items`, stock 0, image downloaded as the primary preview).
  - Existing SKUs get Xsolla's name, texts and price.
  - Stock, publishing, files, categories and tags stay ours. **MySQL is the source of truth for stock**, because Xsolla doesn't enforce it.
- **Checkout** keeps our holds (`stock_reserved`, 30 min). It then calls Xsolla as a **guest** whose id is **our order id**:
  1. `PUT /v2/project/44056/cart/fill`, then `POST …/payment/cart` with `sandbox: true` and header `x-unauthorized-id: <order id>`.
  2. Xsolla returns a token and Xsolla's order id (saved as `orders.payment_order_id`).
  3. We redirect to `https://sandbox-secure.xsolla.com/paystation4/?token=…`.

  Products without a SKU can't be bought (409). If Xsolla's cart total differs from ours, the order is refused (409: re-import).
- **No webhooks** (we don't own the project). `GET …/order/{id}` (same guest header) is **polled** by the sweeper every minute and by `GET /api/orders/{id}`.
  - `orders.provider_status` stores the last status Xsolla reported, so each change is acted on once.
  - paid/done → PAID. canceled/expired → EXPIRED (stock released). canceled after PAID → REFUNDED.
  - Paid after EXPIRED → sell again if stock is left, else log a WARNING for a manual refund.
- Code: `internal/payments/xsolla.go` is plain `net/http`; Xsolla has no server-side Go SDK. It sits behind `payments.Provider`. Keep `payments.Fake` in step: integration tests never touch the network. The unit tests (`xsolla_test.go`) run against an `httptest` server.
- Settings: `XSOLLA_PROJECT_ID` (default `44056`; empty turns checkout off), `XSOLLA_SANDBOX` (default true), `XSOLLA_API_URL`, `PUBLIC_BASE_URL` (return URL `/checkout/success?order_id=…`).
- **Later**, with the user's own Xsolla project: push our products to the Catalog with the admin API (Basic auth, API key), and receive signed webhooks (`Authorization: Signature sha1(body + secret)`, `user_validation` / `order_paid` / `order_canceled`) instead of polling. Not built yet. Also later: the Xsolla AI Toolkit (Claude Code plugin `xsolla-ai-kit`, https://github.com/xsolla/xsolla-ai-kit). Don't install it unless asked.

## Layout

```
backend/
  main.go, cli.go          server start-up (config → MySQL → HTTP, sweeper, graceful shutdown); `create-superadmin` CLI
  internal/api/server.go   wires the packages below into one mux + GET /api/health
  internal/api/catalog/    public storefront: product list/search, product page, types, categories, GET /api/media/...
  internal/api/admin/      /api/admin/*: login + session middleware (auth.go), admin accounts (admins.go),
                           products, taxonomy, inventory, uploads, Xsolla catalog import (xsolla.go);
                           input.go has the PATCH helpers (opt[T], slugs)
  internal/api/checkout/   POST /api/checkout, GET /api/orders/{id}, Xsolla polling, order finish/release + sweeper
  internal/httpx/          shared HTTP plumbing: WriteJSON, DecodeJSON, Error/WriteErr, ParsePage, LogRequests
  internal/db/             sqlc output (*.sql.go, models.go, db.go: GENERATED, never edit) plus hand-written
                           tx.go (InTx), audit.go (Audit), errors.go (MySQL error numbers), status.go (enum constants)
  internal/auth/           bcrypt, session tokens, UUIDs, username/email validation
  internal/payments/       Provider interface, Xsolla client (catalog, cart → Pay Station token, order status), Fake for tests
  internal/storage/        local-disk uploads (atomic writes, sha256), storage keys, MediaURL
  internal/config/         env vars → Config
  db/migrations/           golang-migrate files (sqlc also reads them as the schema)
  db/queries/              SQL for sqlc, one file per area
  db/seed/dev.sql          demo data (the integration tests rely on it)
  tests/integration/       black-box MySQL tests through api.NewServer(...).Handler()
frontend/                  React storefront (mock data)
```

Where new code goes: storefront endpoints go in `catalog`, admin endpoints in `admin`, payment and order logic in `checkout`. A brand-new area gets its own package under `internal/api/` with a `Handler`, `New(...)` and `Register(mux)`, wired up in `server.go`. Helpers that more than one package needs go in `httpx` (HTTP) or `db` (data).

## Commands

Run backend commands from `backend/` after loading the env: `set -a; . ../.env; set +a`.

```sh
go run .                                   # API on :8080
go run . create-superadmin -username alice -email alice@example.com
go vet ./... && go test ./...              # unit tests; integration tests skip without TEST_DB_DSN
TEST_DB_DSN="root:${DB_ROOT_PASSWORD}@tcp(127.0.0.1:${DB_DOCKER_PORT:-3307})/" go test -race ./...
sqlc generate                              # after editing db/queries or db/migrations; commit the output
```

The integration tests create and drop a throwaway `webshop_test_*` database. They need the compose DB running: `docker compose start db` (or `up`).

From the repo root:

```sh
docker compose up --build                  # MySQL → migrate → API
docker compose exec -T db sh -c 'mysql -u"$MYSQL_USER" -p"$MYSQL_PASSWORD" "$MYSQL_DATABASE"' < backend/db/seed/dev.sql
cd frontend && npm run dev                 # :5173, proxies /api to :8080
```

## Conventions

- **Errors:** return `httpx.Invalid(...)` (400), `httpx.Conflict(...)` (409) or `httpx.NewError(status, msg)` from validation code and transactions, then answer with `httpx.WriteErr(w, "what failed", err)`. `WriteErr` also maps `sql.ErrNoRows` → 404 and MySQL duplicate key / FK / CHECK errors. Every error body is `{"error": "..."}`. Never send internal error text to the client; `httpx.ServerError` logs it and returns a generic 500.
- **Request bodies:** go through `httpx.DecodeJSON`, which is strict: Content-Type, size limit, no unknown fields. PATCH inputs use `opt[T]` so "absent", `null` and a value are distinct.
- **Admin writes:** every admin change runs in `h.inTx(...)` and writes an audit row in the same transaction (`auditTx(r, q, "entity.action", ...)`). Lock the product with `GetProductForUpdate` before changing its media, files or stock.
- **Enum values:** use the constants in `internal/db/status.go`, never string literals like `"PUBLISHED"`. They mirror the CHECK constraints.
- **SQL:** all queries are in `db/queries` (sqlc, MySQL). Optional filters use `(sqlc.arg(x) = '' OR col = sqlc.arg(x))`; there is no dynamic SQL. Checkout locks rows `FOR UPDATE` in id order to avoid deadlocks.
- **Schema changes:** add a new numbered migration `00000N_name.up.sql` + `.down.sql`, then run `sqlc generate`. Never edit a migration that has already been applied.
- **Money and time:** money is `int64` minor units (`price_minor`) with a 3-letter upper-case currency. All times are UTC (the DSN forces the session time zone).
- **Order state:** every change locks the order row and only moves an order out of the expected status (`closeOrder`, `sellLate`, `MarkOrder*`), so concurrent polls and sweeper races are harmless. Keep that property.
- **Tests:** a new endpoint gets coverage in `tests/integration` (black-box: only exported API, DTO types and SQL checks). Unit tests for unexported helpers sit next to the code.
- **Secrets:** `.env` is gitignored; `.env.example` lists every variable. Uploaded files (`backend/storage/`) are never committed.
