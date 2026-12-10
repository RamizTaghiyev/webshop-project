# BotBreaker WebShop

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
