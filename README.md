# venmo-ledger

Automatically track Venmo transactions from email receipts — no API, no Plaid, no bank connection.

## The problem

Venmo has no public API for reading your own transactions. If you run a small business, dance studio, or collective that accepts Venmo payments, you have no way to automatically record who paid, when, or for what. You're stuck manually copying receipts from your inbox into a spreadsheet.

Other tools (Copilot Money, Lunch Money) are paid, closed-source, and aimed at personal finance — not at a small business that needs to answer "who paid for classes this month?"

## The solution

Venmo sends an email receipt for every transaction. This project reads those emails from Gmail, extracts the payment details, and writes them to a database — automatically, every few minutes.

You get:

- **Automatic income tracking** — every Venmo payment appears in your database within minutes
- **Expense recording** — manually log non-Venmo spending alongside your income
- **Open source** — self-host on a $5 VPS or your Raspberry Pi
- **Admin UI** — Lovable or any Supabase-connected frontend to see who paid, filter by date/type/category, and run weekly or monthly totals

---

## What it does

1. **Polls Gmail** for emails from Venmo
2. **Parses** each email to extract: amount, counterparty, note, transaction ID, date
3. **Saves** to Postgres — one table for transactions, one for raw emails (dedup)
4. **Skips** non-payment emails (monthly statements, etc.)

Supports both **payment received** (someone paid you) and **payment sent** (you paid someone). The schema also supports manual expense entries.

---

## Tech stack

| Layer | Choice |
|-------|--------|
| Worker | Go 1.23 |
| Database | Postgres 15 (Docker local, Supabase prod) |
| Gmail | OAuth2 (`credentials.json` + `token.json`) |
| Email parser | Regex-based (no LLM needed — Venmo emails are predictable) |

---

## Quick start

### 1. Clone and configure

```bash
git clone <your-repo-url> venmo-ledger
cd venmo-ledger
cp .env.example .env
```

Edit `.env` — set `DATABASE_URL` and Gmail credentials path.

### 2. Database

```bash
docker compose up -d
```

The migration in `supabase/migrations/v1__init.sql` runs automatically on first boot.

### 3. Gmail OAuth (once per inbox)

```bash
go run ./cmd/generate_token
```

This saves `token.json`. You need a Google Cloud project with the Gmail API enabled and an OAuth 2.0 desktop client ID (download as `credentials.json`).

### 4. Run the worker

```bash
make run
```

Or with a one-shot lookback:

```bash
GMAIL_INITIAL_LOOKBACK=168h go run ./cmd/worker
```

---

## Commands

| Command | Purpose |
|---------|---------|
| `make run` | Start the Gmail poll worker |
| `make generate-token` | Refresh Gmail OAuth token |
| `make docker-up` | Start local Postgres |
| `make docker-down` | Stop local Postgres |
| `make test` | Run unit tests |

---

## Schema

### `transactions`

| Column | Type | Description |
|--------|------|-------------|
| `id` | uuid (PK) | Auto-generated |
| `venmo_txn_id` | text (unique) | Venmo's internal transaction ID |
| `txn_type` | text | `payment_received`, `payment_sent`, `bank_transfer`, or `expense` |
| `amount` | numeric(12,2) | Always positive; direction is in `txn_type` |
| `counterparty` | text | Name of the person who paid / was paid |
| `venmo_handle` | text | @username on Venmo |
| `note` | text | Venmo note (e.g. "Class", "June dues") |
| `category` | text | Optional grouping (UI-managed) |
| `txn_date` | timestamptz | When the transaction actually happened |
| `gmail_message_id` | text (unique) | For dedup |
| `created_at` | timestamptz | When we imported it |

### `raw_emails`

Stores every processed Gmail message for dedup and re-parsing.

---

## Admin UI (Lovable)

See [`ui/admin/README.md`](ui/admin/README.md) for the complete Lovable build spec.

Points to the same Supabase database. Query `transactions` directly:

```sql
-- Who paid and how much, this month
SELECT counterparty, SUM(amount) FROM transactions
WHERE txn_type = 'payment_received'
  AND txn_date >= date_trunc('month', now())
GROUP BY counterparty
ORDER BY SUM(amount) DESC;

-- Weekly totals
SELECT date_trunc('week', txn_date) AS week, SUM(amount) AS total
FROM transactions
WHERE txn_type = 'payment_received'
GROUP BY week
ORDER BY week DESC;

-- All transactions (for the UI list)
SELECT * FROM transactions ORDER BY txn_date DESC;
```

The UI (Lovable or React) talks to Supabase directly — same pattern as [tanda](https://github.com/wmagda/tanda-lead-intake).

<img width="1414" height="929" alt="Screenshot 2026-08-17 at 5 59 22 PM" src="https://github.com/user-attachments/assets/e16be651-e0e2-450e-a626-5b5cc259de1e" />


---

## Production notes

- Run the worker on an always-on host (VM, RasPi, Cloud Run job)
- Point at Supabase for production
- Gmail OAuth token auto-refreshes via the refresh token
- Start with `GMAIL_INITIAL_LOOKBACK=168h` for backfill, then use the default `24h` for daily polling

---

## Safety

- Ingest is transactional: transaction + raw_email are written atomically
- Dedup via `gmail_message_id`: re-running is safe
- Gmail is read-only scope: the worker never sends email

---

## Roadmap

- [x] Gmail polling for Venmo emails
- [x] Email parser (payment received / sent)
- [x] Postgres schema with dedup
- [x] Docker dev environment
- [ ] Expense recording (manual entry API)
- [ ] Admin UI (Lovable or React)
- [ ] Weekly/monthly reporting
- [ ] Category tagging
