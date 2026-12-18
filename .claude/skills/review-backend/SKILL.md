---
name: review-backend
description: Resume the saved backend review (Milestone 5b). Use when the user says "review backend", "backend review", "backend cleanup" or types /review-backend. Reads backend-review.md, re-checks the findings, then asks the exact A/B/C/D scope question saved on 2026-12-18.
---

# Review backend (Milestone 5b)

The backend review was written on 2026-12-18 and saved in `backend-review.md` at the repo root. It is tracked as Milestone 5b in `webshop-plan.md`.

## Steps

1. **Read** `backend-review.md`, including its "Decision" section. If a decision is already recorded there, say so, and ask whether to go on with it or choose again before step 3.

2. **Re-check the findings briefly.** The code may have changed since the report. For each finding (A1–A4, B1–B3, C1–C3, D1–D6), look at the file and line it cites, using grep or read; don't do a full re-review. Report in a short list which findings still hold and which are fixed or changed (one line each). Keep this short.

3. **Ask the scope question** with the AskUserQuestion tool, using exactly this input, word for word: same question, header, multiSelect and options, in this order.

```json
{
  "questions": [
    {
      "question": "I reviewed the backend (about 8k lines) and grouped what I found. Which groups should go into this cleanup round? (Rate limiting and CI stay in Milestone 7.)",
      "header": "Scope",
      "multiSelect": true,
      "options": [
        {
          "label": "A. Polling fixes (Recommended)",
          "description": "Real issues: the batch of 200 polled orders always takes the oldest first, so a new PENDING order can wait until the sweeper's last check about 35 min later; a PAID order is polled every minute for ~24 h (~1,400 Xsolla calls); every view of the order page calls Xsolla; one slow Xsolla call holds up the whole sweeper. Fix: track when each order was last checked, back off for PAID/EXPIRED orders, poll a few at a time with a timeout."
        },
        {
          "label": "B. Efficiency",
          "description": "MySQL connection option interpolateParams: each query takes 1 network round trip instead of 3. The catalog image import gets an HTTP client with a timeout. Uploaded files are flushed to disk (fsync) before they're renamed into place."
        },
        {
          "label": "C. Faster test suite",
          "description": "Integration tests ~2.5 min → ~30 s: run them in parallel (each already has its own database), use a cheap password-hashing cost in tests, and find out why the import test took 124 s in the full run but 10 s alone."
        },
        {
          "label": "D. Housekeeping",
          "description": "Sweeper deletes expired admin sessions; PUBLIC_BASE_URL becomes a top-level setting; a small money package for amounts; the file list on a download link returns full URLs; shared test helpers; CLAUDE.md updated for delivery and mail."
        }
      ]
    }
  ]
}
```

4. **After the answer:**
   - Write `**Decided <date>:** <chosen groups>` into the "Decision" section of `backend-review.md`.
   - In `webshop-plan.md`, Milestone 5b: tick "Choose the scope", and mark each group that wasn't chosen "(skipped)". Don't delete any group.
   - Plan the chosen groups, using the fixes the report proposes. Follow CLAUDE.md conventions (new migration `000006`, sqlc, integration tests, `httpx` errors, order-state locking). Then implement on a branch such as `feature/backend-cleanup`.
   - Verify: `go vet ./...`, and `TEST_DB_DSN=... go test -race ./...` against the compose MySQL. Commit and push only when the user asks.
