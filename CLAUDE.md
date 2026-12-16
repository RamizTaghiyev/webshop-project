# CLAUDE.md

A webshop for limited-stock digital products (portfolio / learning project). Guests buy without an account, pay through a hosted payment page, and get their files after paying. The backend is Go + MySQL. The frontend is a Vite + React + TS + Tailwind storefront that still runs on `frontend/src/mockData.ts`.

- Roadmap, milestones and design decisions: `webshop-plan.md`. Tick items there when you finish them.
- Endpoint reference and setup details: `README.md`.

## Direction: Stripe is being replaced by Xsolla (Milestone 4b)

The code still has the Stripe integration from Milestone 4. It is being replaced; the full plan is in `webshop-plan.md` section 8. Until that lands:

- Don't extend or fix the Stripe code (`internal/payments/stripe.go`, `STRIPE_*`) beyond what's needed to keep tests green. New payment work targets Xsolla.
- **Our MySQL stays the source of truth** for products and stock. Xsolla doesn't enforce our per-product stock, so checkout keeps reserving copies locally (`stock_reserved`, 30-min hold, sweeper). Published products are *pushed* to the Xsolla Catalog as virtual items: `sku` = our product id, `price_minor` converted to major units, disabled (never deleted) when archived.
- Checkout asks Xsolla for a payment token (`POST /v3/project/{project_id}/admin/payment/token`, Basic auth `project_id:api_key`, server-side only) and redirects to Pay Station (`https://sandbox-secure.xsolla.com/paystation4/?token=…` in sandbox). Guests have no account, so **our order id is the Xsolla user id**.
- Webhook `POST /api/xsolla/webhook`: verify `Authorization: Signature sha1(raw_body + webhook_secret)` with a constant-time compare. Handle `user_validation` (204 only for a PENDING order whose hold is still running, else 400 `INVALID_USER`), `order_paid` (→ PAID) and `order_canceled` (PENDING → released, PAID → REFUNDED). Answer 5xx only for our own errors, since a 4xx on `order_paid` can auto-refund.
- Xsolla ships no server-side Go SDK: write plain `net/http` behind `payments.Provider`, and keep `payments.Fake` in step so the tests stay offline.
- Settings: `XSOLLA_PROJECT_ID`, `XSOLLA_API_KEY`, `XSOLLA_WEBHOOK_SECRET`, `XSOLLA_SANDBOX` (default true). They live in `.env`, never in code or chat.
- Still unconfirmed and needing a sandbox check: the signature scheme for Pay Station projects, whether `settings.external_id` comes back in webhooks, and whether `limits.per_item` counts down per purchase. Late payment after a hold expired → try to sell again, else log a WARNING for a manual refund.
- Later: the Xsolla AI Toolkit (Claude Code plugin `xsolla-ai-kit`, https://github.com/xsolla/xsolla-ai-kit) for reviewing the integration. Don't install it unless asked.

## Layout

```
backend/
  main.go, cli.go          server start-up (config → MySQL → HTTP, sweeper, graceful shutdown); `create-superadmin` CLI
  internal/api/server.go   wires the packages below into one mux + GET /api/health
  internal/api/catalog/    public storefront: product list/search, product page, types, categories, GET /api/media/...
  internal/api/admin/      /api/admin/*: login + session middleware (auth.go), admin accounts (admins.go),
                           products, taxonomy, inventory, uploads; input.go has the PATCH helpers (opt[T], slugs)
  internal/api/checkout/   POST /api/checkout, payment webhook (Stripe today, Xsolla soon), order finish/release + sweeper
  internal/httpx/          shared HTTP plumbing: WriteJSON, DecodeJSON, Error/WriteErr, ParsePage, LogRequests
  internal/db/             sqlc output (*.sql.go, models.go, db.go: GENERATED, never edit) plus hand-written
                           tx.go (InTx), audit.go (Audit), errors.go (MySQL error numbers), status.go (enum constants)
  internal/auth/           bcrypt, session tokens, UUIDs, username/email validation
  internal/payments/       Provider interface, Stripe implementation (to be replaced by Xsolla), Fake for tests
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
- **Order state:** order changes only move PENDING orders (`MarkOrder*` / `closeOrder`), so duplicate webhooks and sweeper races are harmless. Keep that property.
- **Tests:** a new endpoint gets coverage in `tests/integration` (black-box: only exported API, DTO types and SQL checks). Unit tests for unexported helpers sit next to the code.
- **Secrets:** `.env` is gitignored; `.env.example` lists every variable. Uploaded files (`backend/storage/`) are never committed.
