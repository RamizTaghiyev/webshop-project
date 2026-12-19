# WebShop

A web shop for digital products: 3D models, audio, images, archives and documents.
Products have limited stock (a fixed number of copies per product).

## Views
- **Storefront**: browse, search and filter products (no account needed)
- **Admin**: manage products, previews, files and stock
- **Superadmin**: everything admins can do, plus managing admin accounts

## Stack
| Layer      | Technology                     |
|------------|--------------------------------|
| Frontend   | React + TypeScript + Tailwind  |
| Backend    | Go (REST API)                  |
| Database   | MySQL 8                        |
| DB access  | sqlc                           |
| Migrations | golang-migrate                 |
| Storage    | Local disk (S3 later)          |
| Deployment | Docker Compose                 |

## Layout
```
backend/
  main.go               config -> MySQL pool -> HTTP server (graceful shutdown)
  cli.go                CLI subcommands (create-superadmin)
  internal/config/      env vars (PORT, DB_*, ADMIN_SESSION_TTL, COOKIE_SECURE, STORAGE_DIR, MAX_*_MB, XSOLLA_*, PUBLIC_BASE_URL)
  internal/auth/        bcrypt passwords, session tokens, validation
  internal/storage/     uploaded files on local disk (STORAGE_DIR)
  internal/payments/    Xsolla client (catalog, Pay Station token, order status) and a fake for tests
  internal/api/         route wiring (server.go) + one package per area:
    catalog/            public storefront: products, taxonomy, preview images
    admin/              admin login/sessions, admin accounts, catalog management, uploads
    checkout/           guest checkout, order status, Xsolla polling + stock-hold sweeper
  internal/httpx/       shared HTTP helpers: JSON in/out, error mapping, paging, request log
  internal/db/          sqlc-generated code (do not edit; regenerate) + hand-written
                        tx.go, audit.go, errors.go, status.go
  tests/integration/    MySQL integration tests (black-box, through the HTTP handler)
  db/migrations/        golang-migrate schema files
  db/queries/           SQL that sqlc turns into Go
  db/seed/dev.sql       demo data for local development (not a migration)
  sqlc.yaml
frontend/   React app
```

## Local setup
1. Copy `.env.example` to `.env` and fill in your MySQL credentials.
2. Run the API against your local MySQL (after applying the migrations below):
   ```sh
   set -a; . ./.env; set +a
   cd backend && go run .
   ```

## API (public catalog)
All responses are JSON; errors look like `{"error": "..."}`. Prices are in minor units (`price_minor: 1200` = 12.00).

| Endpoint | Notes |
|---|---|
| `GET /api/health` | `{"status":"ok","db":"ok"}`, or **503** `{"status":"degraded","db":"down"}` |
| `GET /api/products` | Published products. Query: `q` (full-text, prefix match), `type`, `category`, `tag` (slugs), `sort=newest\|price_asc\|price_desc`, `page` (from 1), `limit` (default 20, max 50). Returns `{items, total, page, limit}`. |
| `GET /api/products/{slug}` | One published product with `media`, `categories`, `tags`. **404** for drafts/archived/unknown. |
| `GET /api/product-types` | Active product types: `{items}` |
| `GET /api/categories` | Active categories, flat with `parent_id`: `{items}` |
| `GET /api/media/{...}` | Preview images uploaded by admins. Images in product responses carry a `url` (null for seed placeholders). |

```sh
curl 'localhost:8080/api/products?q=tree&sort=price_asc&limit=5'
```

## Admin auth
Admins sign in with a session cookie (`webshop_admin`, HttpOnly, SameSite=Strict, path `/api/admin`). The database
stores only the sha256 of the token (`admin_sessions.token_hash`). Passwords are bcrypt-hashed (10-72 characters).

Create the first superadmin with the CLI (the password is prompted for, or read from piped stdin):
```sh
set -a; . ./.env; set +a
cd backend && go run . create-superadmin -username alice -email alice@example.com
# Docker Compose:
docker compose exec backend /app/server create-superadmin -username alice -email alice@example.com
```

| Endpoint | Who | Notes |
|---|---|---|
| `POST /api/admin/login` | anyone | `{"login": "<username or email>", "password": "..."}` → sets the cookie, returns `{admin, expires_at}`. **401** for any bad login. |
| `POST /api/admin/logout` | anyone | Revokes the session and clears the cookie. **204** |
| `GET /api/admin/me` | admin | The signed-in admin |
| `POST /api/admin/me/password` | admin | `{"current_password", "new_password"}`; signs out your other sessions. **204** |
| `GET /api/admin/admins` | superadmin | All admin accounts: `{items}` |
| `POST /api/admin/admins` | superadmin | `{"username", "email", "password", "role"?}` (role `ADMIN` default, or `SUPERADMIN`). **201**, **409** if taken |
| `PATCH /api/admin/admins/{id}` | superadmin | Any of `{"role", "status", "password"}`. Disabling or a password reset signs the admin out. You can't change your own role or status. |

Without a valid session: **401**; wrong role: **403**. Request bodies must be `Content-Type: application/json`, and
POST/PATCH requests with a foreign `Origin` header are rejected (CSRF). Admin logins and account changes are written
to `audit_logs`.

Settings: `ADMIN_SESSION_TTL` (default `12h`), `COOKIE_SECURE=true` when served over HTTPS.
Upload limits: `MAX_IMAGE_MB` (default 10), `MAX_FILE_MB` (default 512).

```sh
curl -c jar -H 'Content-Type: application/json' -d '{"login":"alice","password":"..."}' localhost:8080/api/admin/login
curl -b jar localhost:8080/api/admin/me
```

## Admin catalog management
Any signed-in admin (ADMIN or SUPERADMIN). JSON bodies unless noted; every change is written to `audit_logs`.
PATCH bodies are partial: a missing key keeps the value, `null` clears it.

| Endpoint | Notes |
|---|---|
| `GET/POST /api/admin/product-types`, `PATCH/DELETE …/{id}` | `name`, `slug` (derived from the name if omitted), `description`, `is_active`. DELETE → **409** while products use it. |
| `GET/POST /api/admin/categories`, `PATCH/DELETE …/{id}` | Also `parent_id` (no cycles), `sort_order`. DELETE → **409** while it has subcategories. |
| `GET/POST /api/admin/tags`, `PATCH/DELETE …/{id}` | `name`, `slug`. DELETE removes it from products. |
| `GET /api/admin/products` | Every status. Query: `status`, `q` (name, SKU, slug), `page`, `limit`. |
| `POST /api/admin/products` | `name`, `price_minor`, `product_type_id` required; `slug`, `sku`, `short_description`, `description`, `currency` (USD), `category_ids`, `tag_ids`, `stock_total`. Creates a **DRAFT**. |
| `GET/PATCH /api/admin/products/{id}` | Full product with stock, media and files. PATCH `category_ids` / `tag_ids` replace the lists. |
| `POST /api/admin/products/{id}/status` | `{"status": "DRAFT" \| "PUBLISHED" \| "ARCHIVED"}`. Publishing needs an active type and a `PURCHASE_REQUIRED` file (**409** otherwise); re-publishing keeps the first `published_at`. |
| `PUT /api/admin/products/{id}/inventory` | `{"stock_total": n}`; **409** below reserved + sold. |
| `DELETE /api/admin/products/{id}` | Drafts only (**409** otherwise: archive instead). Removes its stored files. |
| `POST /api/admin/products/{id}/media` | multipart: `file` (PNG/JPEG/GIF/WebP, ≤ `MAX_IMAGE_MB`), `alt_text`, `is_primary`, `sort_order`. The first image becomes primary. |
| `PATCH/DELETE /api/admin/media/{id}` | `alt_text`, `sort_order`, `is_primary: true`. Deleting the primary promotes the next image. |
| `POST /api/admin/products/{id}/files` | multipart: `file` (≤ `MAX_FILE_MB`), `access_level` (`PURCHASE_REQUIRED` default, `PUBLIC`, `ADMIN_ONLY`). Stored with its sha256. |
| `PATCH/DELETE /api/admin/files/{id}` | `access_level`. The last downloadable file of a published product can't be removed (**409**). |
| `GET /api/admin/files/{id}/download` | Admin download. |

Uploads go to `STORAGE_DIR` (default `./storage`, i.e. `backend/storage` with `go run`; `/app/storage` in Docker),
as `media/<product>/<id>.<ext>` (public previews) and `files/<product>/<id>.<ext>` (never public).

```sh
curl -b jar -H 'Content-Type: application/json' -d '{"name":"My Pack","price_minor":900,"product_type_id":"<type id>","stock_total":10}' localhost:8080/api/admin/products
curl -b jar -F file=@cover.png -F alt_text='Cover' localhost:8080/api/admin/products/<id>/media
curl -b jar -F file=@pack.zip localhost:8080/api/admin/products/<id>/files
curl -b jar -H 'Content-Type: application/json' -d '{"status":"PUBLISHED"}' localhost:8080/api/admin/products/<id>/status
```

## Checkout and payments (Xsolla Pay Station, demo project)
Guest checkout: no customer account, only an email. The buyer pays on Xsolla's hosted **Pay Station**. By default the
shop uses Xsolla's public **demo project** (`44056`) in **sandbox** mode: no Xsolla account, no API key, nothing to set
up, and no real money.

The demo project's catalog can't be changed, so products come *from* Xsolla: an admin imports the catalog, then sets
stock, adds the downloadable file and publishes, as for any product. Xsolla sells by SKU, so only products with a SKU
can be bought (imported ones always have one). A project we don't own can't send webhooks, so the shop **polls**
Xsolla's order status instead.

| Endpoint | Notes |
|---|---|
| `POST /api/admin/xsolla/import` | Admin. Copies the Xsolla catalog (real-money items) into our products: new SKUs become **DRAFT** products (type "Xsolla items", stock 0, image downloaded as the primary preview); SKUs we already have get Xsolla's current name, texts and price. Safe to re-run. Returns `{created, updated, items}`. |
| `POST /api/checkout` | `{"email": "...", "product_ids": ["..."]}` (1–20 products, one copy each, one currency). Holds one copy of each for **30 minutes** and returns **201** `{order_id, checkout_url, expires_at}`: send the buyer to `checkout_url`. **404** unknown/unpublished product, **409** out of stock / no SKU / Xsolla's price differs from ours (re-import), **502** Xsolla unreachable (nothing stays held), **503** payments off. |
| `GET /api/orders/{id}` | The buyer's order: `{id, status, total_minor, currency, expires_at, paid_at, items}` (no email). A PENDING order is checked with Xsolla first (at most every 5 s per order), so the success page sees a payment at once. |

Behind the scenes a sweeper runs every minute:
- It polls Xsolla for orders whose payment may still change. Paid → order **PAID**, held copies become sold.
  Cancelled or expired → **EXPIRED**, copies released. A refund of a paid order → **REFUNDED**.
  PENDING orders are polled every run; EXPIRED and PAID orders (for 24 h after their hold) every 5 minutes for the
  first hour, then every 30 minutes. The orders checked longest ago go first, four at a time.
- It releases orders still PENDING 5 minutes after their hold ended.
- A payment that arrives after the hold ended sells the copies again if any are left; if not, it logs a `WARNING` for
  a manual refund.
- It sends delivery emails and deletes admin sessions that expired more than a day ago.

Settings: `XSOLLA_PROJECT_ID` (default `44056`; set it empty to turn checkout off), `XSOLLA_SANDBOX` (default `true`),
`PUBLIC_BASE_URL` (the storefront, where Pay Station sends the buyer back: `/checkout/success?order_id=…`; download
links use it too).

### Try it (sandbox, no account needed)
```sh
# as an admin (see "Admin auth" for the login and the cookie jar)
curl -b jar -X POST localhost:8080/api/admin/xsolla/import          # 36 demo items as DRAFT products
curl -b jar -H 'Content-Type: application/json' -X PUT -d '{"stock_total":5}' localhost:8080/api/admin/products/<id>/inventory
curl -b jar -F file=@pack.zip localhost:8080/api/admin/products/<id>/files
curl -b jar -H 'Content-Type: application/json' -d '{"status":"PUBLISHED"}' localhost:8080/api/admin/products/<id>/status

# as a buyer
curl -H 'Content-Type: application/json' localhost:8080/api/checkout \
  -d '{"email":"buyer@example.com","product_ids":["<id>"]}'
```
Open the returned `checkout_url` (sandbox Pay Station) and pay with one of Xsolla's
[sandbox test cards](https://developers.xsolla.com/doc/pay-station/testing/test-cards/). Within a minute, or at once with
`curl localhost:8080/api/orders/<order_id>`, the order is PAID. The success page itself (`/checkout/success`) comes
with the frontend (Milestone 6).

## Delivery (download links and email)

When an order becomes **PAID**, each item gets a **download link**. A link works for `DOWNLOAD_TTL` (default 7 days)
and `DOWNLOAD_MAX` downloads (default 5), and only while the order stays PAID: a refund turns it off. The link's
token is an HMAC of the grant id under `DOWNLOAD_SECRET`; only its sha256 is stored. Keep the secret stable: a new one
breaks every link already sent. Without it the server picks a random one at startup and logs a warning.

| Endpoint | Notes |
|---|---|
| `GET /api/orders/{id}` | For a PAID order each item has `download: {url, expires_at, downloads_left}` (otherwise `null`). |
| `GET /api/downloads/{token}` | What the link gives: `{product_id, name, expires_at, downloads_left, files: [{id, filename, size, url}]}` (`url` is absolute, under `PUBLIC_BASE_URL`). Only READY files with access `PURCHASE_REQUIRED`. Not counted. |
| `GET /api/downloads/{token}/files/{file_id}` | The file, as an attachment. Counts one download; a resumed download (`Range` not starting at 0) and `HEAD` don't. **404** unknown link or file, **403** order not paid / refunded, **410** expired or used up. |

The sweeper also emails each newly paid order its links (once; retried at the next run if sending fails). Settings:
`SMTP_HOST`, `SMTP_PORT` (default 1025), `SMTP_USER`, `SMTP_PASSWORD` (login only if a user is set; STARTTLS when the
server offers it), `MAIL_FROM` (default `shop@localhost`). With `SMTP_HOST` empty the email is only written to the log.

In development the emails go to **Mailpit**, a fake mail server that delivers nothing and shows every message in a web
inbox:

```sh
docker compose up -d mailpit          # SMTP on 127.0.0.1:1025, inbox at http://localhost:8025
```

The compose backend always sends to its `mailpit` service; for `go run .` set `SMTP_HOST=127.0.0.1`.

## sqlc
Queries live in `backend/db/queries/*.sql`; the schema is read from the migrations. After changing either, regenerate
(the generated code in `internal/db` is committed):
```sh
cd backend
docker run --rm -u "$(id -u):$(id -g)" -v "$PWD":/src -w /src sqlc/sqlc:1.30.0 generate
# or, with sqlc installed: sqlc generate
```
`... sqlc/sqlc:1.30.0 diff` exits non-zero if the committed code is out of date.

## Dev seed data
`backend/db/seed/dev.sql` adds product types, categories, tags and 8 published products (+1 draft) with stock and
preview metadata. It is safe to re-run. With Docker Compose running:
```sh
docker compose exec -T db sh -c 'mysql -u"$MYSQL_USER" -p"$MYSQL_PASSWORD" "$MYSQL_DATABASE"' < backend/db/seed/dev.sql
```

## Tests
```sh
cd backend
go vet ./... && go test ./...          # unit tests; MySQL tests (tests/integration) are skipped
```
The integration tests need a MySQL user that can create databases. Each run creates a throwaway `webshop_test_*`
database, applies the migrations and the dev seed, and drops it afterwards, so your data is not touched:
```sh
set -a; . ../.env; set +a
TEST_DB_DSN="root:${DB_ROOT_PASSWORD}@tcp(127.0.0.1:${DB_DOCKER_PORT:-3307})/" go test ./...
```

## Frontend (mock UI)
```sh
cd frontend
npm install
npm run dev        # http://localhost:5173 (proxies /api to the Go server on :8080)
```
The storefront currently uses mock data from `frontend/src/mockData.ts`.

## Database migrations
Schema changes live in `backend/db/migrations` as [golang-migrate](https://github.com/golang-migrate/migrate) files
(`NNNNNN_name.up.sql` / `.down.sql`). Never change the schema by hand; add a new migration instead.

Install the CLI (MySQL driver only):
```sh
go install -tags 'mysql' github.com/golang-migrate/migrate/v4/cmd/migrate@latest
```

Run from the repo root (loads `DB_*` from `.env`):
```sh
set -a; . ./.env; set +a
DB_URL="mysql://${DB_USER}:${DB_PASSWORD}@tcp(${DB_HOST}:${DB_PORT})/${DB_NAME}?multiStatements=true"

migrate -path backend/db/migrations -database "$DB_URL" up        # apply all pending
migrate -path backend/db/migrations -database "$DB_URL" down 1    # roll back the last one
migrate -path backend/db/migrations -database "$DB_URL" version   # show current version
migrate create -ext sql -dir backend/db/migrations -seq <name>   # new migration
```

If your database was created by hand before migrations existed (schema already matches `000001`),
mark it as baselined once with `migrate ... force 1`, then run `up`.

## Running with Docker Compose
```sh
cp .env.example .env          # fill in DB_USER, DB_PASSWORD, DB_ROOT_PASSWORD
docker compose up --build     # MySQL -> migrations -> API
```
- API: http://localhost:8080/api/health
- MySQL (container): `127.0.0.1:3307` (3307 so it doesn't clash with a local MySQL on 3306)
- Data persists in the `db_data` and `storage` volumes; `docker compose down -v` wipes them.
- Port 8080 already taken (e.g. by `go run`)? `BACKEND_PORT=8081 docker compose up --build`.

### Full-text search misses a product?
InnoDB can reuse a full-text doc id after rows were deleted and MySQL restarted, which hides the new row from
search. Rebuild the index: `docker compose exec db sh -c 'mysql -uroot -p"$MYSQL_ROOT_PASSWORD" "$MYSQL_DATABASE" -e "OPTIMIZE TABLE products"'`.
