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
backend/    Go API server
frontend/   React app
```

## Local setup
1. Copy `.env.example` to `.env` and fill in your MySQL credentials.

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
