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
  internal/config/      env vars (PORT, DB_*)
  internal/api/         HTTP handlers + tests
  internal/db/          sqlc-generated code (do not edit; regenerate)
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

```sh
curl 'localhost:8080/api/products?q=tree&sort=price_asc&limit=5'
```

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
go vet ./... && go test ./...          # unit tests; MySQL tests are skipped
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
