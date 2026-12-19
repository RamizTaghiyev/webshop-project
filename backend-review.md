# Backend review

Written 2026-12-18 at `main` = `b1df072` (Milestone 5 merged, PR #8). It covers the Go backend, about 8k lines. Tracked as **Milestone 5b** in `webshop-plan.md`.
To pick it up again, say **"review backend"** (skill `.claude/skills/review-backend`). It re-checks these findings and asks which groups to do.

Effort: S = under 1 h, M = a few hours, L = a day.

---

## A. Polling fixes (recommended)

Payments are found by polling Xsolla (no webhooks on the demo project). How the polling is scheduled has three real problems and one robustness gap.

| # | Finding | Where | Evidence | Fix | Effort |
|---|---|---|---|---|---|
| A1 | **Starvation.** A batch takes the 200 orders with the oldest `expires_at`. Once more than 200 PENDING/EXPIRED/PAID orders are in the 24 h window, the newest PENDING orders aren't polled by the sweeper. They're only seen at the sweeper's last look before release, about 35 min after checkout, so payment and email arrive late. | `backend/db/queries/orders.sql:84-89`, `backend/internal/api/checkout/orders.go:31,183` | `ORDER BY expires_at LIMIT ?` with `pollBatch = 200` | Pick orders that are *due*, oldest check first (see A-fix) | M |
| A2 | **Wasted calls.** PAID and EXPIRED orders are polled every minute for 24 h after their hold, about 1,400 Xsolla calls per order, only to catch rare refunds or late payments. | `backend/internal/api/checkout/orders.go:28-30` | `pollWindow = 24h`, the sweeper runs every minute | Back off: EXPIRED/PAID checked after 5 min, then every 30 min | S (with A-fix) |
| A3 | **Public endpoint calls Xsolla on every view.** `GET /api/orders/{id}` polls Xsolla each time a PENDING order is viewed. The M6 success page will reload it every few seconds, and anyone can call it. | `backend/internal/api/checkout/status.go:43-53` | `h.pollOrder(pctx, o)` on each request | Poll only if the last check is more than 5 s old | S |
| A4 | **One slow call holds up the sweeper.** Orders are polled one at a time with a 15 s HTTP timeout, so 200 slow answers could hold one sweeper run for minutes. Releasing holds and sending emails wait behind it. | `backend/internal/api/checkout/orders.go:179-196`, `backend/internal/payments/xsolla.go:68` | sequential `for` loop, `Timeout: 15 * time.Second` | 4 workers, 10 s timeout per poll | S |

**A-fix.** Migration `000006` adds `orders.provider_checked_at TIMESTAMP NULL`, with an index on `(status, provider_checked_at)`.
- `pollOrder` sets it on every check.
- `ListOrdersToPoll` selects PENDING orders every run, and EXPIRED/PAID orders inside the 24 h window when `provider_checked_at` is older than the back-off interval. It orders by `provider_checked_at` (NULL first).
- This keeps the rule that each change locks the order row and only moves it out of the expected status.
- New integration tests: no starvation with more than 200 orders, the back-off, and the GET throttle.

---

## B. Efficiency

| # | Finding | Where | Evidence | Fix | Effort |
|---|---|---|---|---|---|
| B1 | **3 round trips per query.** Without `interpolateParams`, go-sql-driver prepares, executes and closes a server-side statement for every query that has arguments. | `backend/internal/config/config.go:181-191` | `DSN()` doesn't set `InterpolateParams` | `cfg.InterpolateParams = true` (safe: utf8mb4, no SJIS/BIG5) | S |
| B2 | **The image import has no timeout.** Catalog images are fetched with `http.DefaultClient`. A hanging image host stalls the import request, which can also outlive the 15 s write timeout. | `backend/internal/api/admin/xsolla.go:172-180` | `http.DefaultClient.Do(req)` | A dedicated `http.Client{Timeout: 20s}`, and extend the write deadline as uploads do | S |
| B3 | **No fsync before rename.** After a crash, an upload can be renamed into place while its data isn't on disk yet, leaving an empty or partial file under a valid key. | `backend/internal/storage/storage.go:93-96` | `tmp.Close()` then `os.Rename` | `tmp.Sync()` before `Close()` | S |

---

## C. Faster test suite

Measured on 2026-12-18 with `go test -v ./tests/integration/` against the compose MySQL:

| Test | Time |
|---|---|
| TestAdminAuthIntegration | 16.3 s |
| TestAdminCatalogIntegration | 11.5 s |
| TestCheckoutIntegration | 10.4 s |
| TestDeliveryIntegration | 10.7 s |
| TestCatalogIntegration | 9.2 s |
| TestXsollaImportIntegration | **123.8 s** (10.0 s when run alone) |
| **Package total** | **about 2.5 min** |

| # | Finding | Where | Fix | Effort |
|---|---|---|---|---|
| C1 | Each test spends about 9 s creating its database and applying 5 migrations plus the seed, and they run one after another, although every test has its own `webshop_test_*` database. | `backend/tests/integration/setup_test.go:52` (`newTestDB`) | `t.Parallel()` in each top-level test | S |
| C2 | bcrypt cost 12 makes every password hash and login in tests slow, and slower still under `-race`. | `backend/internal/auth/auth.go:19` | Lower `auth.BcryptCost` (e.g. to `bcrypt.MinCost`) in the integration `TestMain` | S |
| C3 | **Unexplained outlier:** the import test took 124 s in the full run but 10 s alone. The guess is two 50 s `innodb_lock_wait_timeout` waits, for example `DROP DATABASE` waiting on a metadata lock that a connection left open by an earlier test still holds. | `backend/tests/integration/xsolla_import_test.go` | Reproduce with `-v` and timestamps; check `SHOW PROCESSLIST` during the wait; close the connection pools before the drop | M |

Target: about 30 s for the package.

---

## D. Housekeeping

| # | Finding | Where | Fix | Effort |
|---|---|---|---|---|
| D1 | Expired `admin_sessions` rows are never deleted; the table only grows. | `backend/db/queries/admin.sql:35` (`GetActiveSession` only filters them) | `DeleteExpiredSessions` in the sweeper, for example sessions that expired over a day ago | S |
| D2 | `PUBLIC_BASE_URL` sits in `config.Xsolla`, but delivery uses it too. `checkout.Delivery` duplicates `config.Delivery`. | `backend/internal/config/config.go:59-61`, `backend/internal/api/checkout/handler.go:20` | Make `Config.PublicBaseURL` top-level; pass `config.Delivery` straight to checkout | S |
| D3 | Formatting money (`FormatAmount`, `currencyDecimals`) lives in the Xsolla client, but the delivery email uses it. | `backend/internal/payments/xsolla.go:250-275` | A small `internal/money` package (decimals, Format, Parse) | S |
| D4 | The download listing returns relative file URLs (`/api/downloads/…`). Pasted into a browser, Firefox treated one as a local file (manual test, 2026-12-18). | `backend/internal/api/delivery/delivery.go:106` | Absolute URLs from `PUBLIC_BASE_URL`, like the order page and the email | S |
| D5 | The test helpers `buy`, `providerID`, `poll` and `pay` are copied between test files. | `backend/tests/integration/checkout_test.go:85`, `delivery_test.go:85` | A shared `orderHarness` in `setup_test.go` | S |
| D6 | CLAUDE.md doesn't mention `internal/api/delivery`, `internal/mail`, Mailpit or the `DOWNLOAD_*`/`SMTP_*` settings. | `CLAUDE.md` (Layout, Commands) | Add them | S |

---

## Later, not in this round

- Rate limiting on checkout, downloads and admin login, and GitHub Actions CI: Milestone 7.
- Structured logging (`log/slog`) with request ids.
- Signed Xsolla webhooks instead of polling: needs our own Xsolla project (see `webshop-plan.md` §8.4).
- Catalog list in one query (`COUNT(*) OVER()` instead of COUNT + SELECT): small gain at this size.

---

## Decision

**Decided 2026-12-19:** A. Polling fixes, B. Efficiency, C. Faster test suite, D. Housekeeping (all four). The user added: analyze carefully, keep the existing functionality, and add nothing unnecessary.

The scope question, as asked:

> I reviewed the backend (about 8k lines) and grouped what I found. Which groups should go into this cleanup round? (Rate limiting and CI stay in Milestone 7.)

| Option | Description |
|---|---|
| A. Polling fixes (Recommended) | Real issues: the batch of 200 polled orders always takes the oldest first, so a new PENDING order can wait until the sweeper's last check about 35 min later; a PAID order is polled every minute for ~24 h (~1,400 Xsolla calls); every view of the order page calls Xsolla; one slow Xsolla call holds up the whole sweeper. Fix: track when each order was last checked, back off for PAID/EXPIRED orders, poll a few at a time with a timeout. |
| B. Efficiency | MySQL connection option interpolateParams: each query takes 1 network round trip instead of 3. The catalog image import gets an HTTP client with a timeout. Uploaded files are flushed to disk (fsync) before they're renamed into place. |
| C. Faster test suite | Integration tests ~2.5 min → ~30 s: run them in parallel (each already has its own database), use a cheap password-hashing cost in tests, and find out why the import test took 124 s in the full run but 10 s alone. |
| D. Housekeeping | Sweeper deletes expired admin sessions; PUBLIC_BASE_URL becomes a top-level setting; a small money package for amounts; the file list on a download link returns full URLs; shared test helpers; CLAUDE.md updated for delivery and mail. |

### Outcome (2026-12-19, branch `feature/backend-cleanup`)

All four groups are implemented. Where the result differs from the proposal:

- **A.** As proposed: migration `000006` (`orders.provider_checked_at` + index), back-off 5 min for the first hour after the hold then 30 min, 4 workers with 10 s per poll (also for the sweeper's last look before a release), and the 5 s throttle on `GET /api/orders/{id}`. New `TestSweeperIntegration` covers starvation, both back-off steps and the throttle. Each of those tests was checked to fail against the old code.
- **B2.** The import already extended its write deadline; only the client timeout (20 s) was missing.
- **C1/C2.** Test runs: 45 s → ~31 s without `-race`, 151 s → ~31 s with `-race`.
- **C3.** Not a lock held by a test connection. During a stalled run, all six test databases sat for ~5 min in migration DDL (`ALTER TABLE … ADD FULLTEXT INDEX`: "committing alter table to storage engine"). `performance_schema` shows single file I/O waits of 79 s (data file), 76 s (temp file), 74 s (redo log) and 27 s (binlog). The disk under the Docker Desktop VM stalls; the 308 s metadata-lock wait is a statement queued behind the stuck DDL. It is intermittent (2 of 9 parallel runs that day; also seen on a sequential run in the original review). Closing pools before the drop would not help, so nothing was added for it.
- **D2.** `PUBLIC_BASE_URL` is now `Config.PublicBaseURL`. `checkout.Delivery` stays: it holds the resolved secret (random fallback) and the mailer, which `config.Delivery` doesn't have, so merging them would only move code around.
- **D5.** `orderHarness` in `setup_test.go` (`buy`, `providerID`, `poll`, `pollAt`, `pollLater`, `pay`).
