# Lovable Admin UI — `/admin/payments` Design Notes

This doc tells Lovable exactly what to build for the Venmo transaction tracker
that lives inside the existing Salsa Collective admin panel.

**Integration:** The Go worker (`venmo-ledger`) only **writes** to Postgres.
Lovable reads the same Supabase tables directly — the two never talk to each other.

**Same DB as Tanda:** These tables go into your **existing Supabase project**
(right alongside `leads`, `email_threads`, `draft_responses`, `tasks`).

---

## 1. What Lovable needs to create in Supabase

Run this SQL in your Supabase SQL Editor to create the two new tables.
They coexist peacefully with the existing tanda tables.

**Before running:** Change `YOURPROJECTREF` in the RLS policies to match
your actual Supabase project reference.

```sql
-- ── transactions ───────────────────────────────────────────────
create table if not exists transactions (
  id                uuid primary key default gen_random_uuid(),
  venmo_txn_id      text,                          -- Venmo's internal ID
  txn_type          text not null,                  -- payment_received | payment_sent | bank_transfer | expense
  amount            numeric(12,2) not null,         -- always positive; txn_type says direction
  counterparty      text not null,                  -- who sent or received money
  venmo_handle      text,                           -- @username on Venmo
  note              text,                           -- what the Venmo note said
  category          text,                           -- manual grouping: "class", "social", "dues", etc.
  txn_date          timestamptz not null,           -- when the Venmo transaction happened
  gmail_message_id  text,                           -- dedup against the Gmail message
  created_at        timestamptz not null default now()
);

create unique index if not exists idx_txn_venmo_id
  on transactions(venmo_txn_id) where venmo_txn_id is not null;
create unique index if not exists idx_txn_gmail_msg_id
  on transactions(gmail_message_id) where gmail_message_id is not null;
create index if not exists idx_txn_type     on transactions(txn_type);
create index if not exists idx_txn_date     on transactions(txn_date desc);
create index if not exists idx_txn_counterparty on transactions(counterparty);
create index if not exists idx_txn_category on transactions(category);

-- ── raw_emails ─────────────────────────────────────────────────
create table if not exists raw_emails (
  id                uuid primary key default gen_random_uuid(),
  gmail_message_id  text unique not null,
  transaction_id    uuid references transactions(id) on delete set null,
  subject           text,
  sender            text,
  body              text,
  skipped           boolean not null default false,
  skip_reason       text,
  received_at       timestamptz not null default now()
);

create index if not exists idx_raw_emails_gmail_msg on raw_emails(gmail_message_id);

-- ── Row Level Security ─────────────────────────────────────────
alter table transactions enable row level security;
alter table raw_emails   enable row level security;

-- Allow all authenticated users (same as existing tanda tables):
create policy "allow-all-authenticated" on transactions for all using (true);
create policy "allow-all-authenticated" on raw_emails   for all using (true);
```

---

## 2. Screens / Components

### 2.1 PaymentsList (route: `/admin/payments`)

A sortable, filterable table of all Venmo transactions.

**Columns:**

| Column | Source | Notes |
|--------|--------|-------|
| Date | `txn_date` | Format: "Mon, Jan 2" |
| Type | `txn_type` | Badge: green for `payment_received`, red for `payment_sent`, gray for others |
| Counterparty | `counterparty` | Person's name |
| Amount | `amount` | Format: `+$12.00` or `-$10.00` based on type |
| Note | `note` | Truncate at 40 chars |
| Category | `category` | Editable inline or via dropdown |
| Venmo Link | `venmo_txn_id` | Link to `https://venmo.com/story/{venmo_txn_id}` |

**Filters (sidebar or top bar):**

- **Type** — checkboxes: `payment_received`, `payment_sent`, `bank_transfer`, `expense`
- **Date range** — date picker (start/end)
- **Counterparty** — text search (case-insensitive)
- **Category** — dropdown of existing categories

**Default sort:** `txn_date DESC` (newest first).

---

### 2.2 PaymentsDashboard (route: `/admin` widget area)

Small dashboard widgets alongside the existing lead widgets.

**Widget 1: Income this month**
```sql
-- Total payments received this calendar month
select
  coalesce(sum(amount), 0) as total,
  count(*) as count
from transactions
where txn_type = 'payment_received'
  and txn_date >= date_trunc('month', now());
```

**Widget 2: Recent payments (last 5)**
```sql
select counterparty, amount, note, txn_date
from transactions
where txn_type = 'payment_received'
order by txn_date desc
limit 5;
```

**Widget 3: Who hasn't paid yet?**
This one is manual — you'd compare `transactions` against a class roster
or use categories. For example:
```sql
-- People who paid for "Class" this month
select counterparty, sum(amount), count(*)
from transactions
where txn_type = 'payment_received'
  and note ilike '%class%'
  and txn_date >= date_trunc('month', now())
group by counterparty
order by sum(amount) desc;
```

---

### 2.3 ExpenseEntry (route: `/admin/payments/new` or a modal)

A form to manually record expenses / non-Venmo transactions.

**Fields:**
- Type: dropdown (expense, bank_transfer, payment_sent)
- Amount: number input
- Counterparty: text (e.g. "Studio rent", "DJ for social")
- Note: textarea
- Category: dropdown or free-text
- Date: date picker (defaults to today)

**Supabase insert:**
```ts
await supabase.from('transactions').insert({
  txn_type: 'expense',
  amount: 150.00,
  counterparty: 'Studio Rent',
  note: 'June rent payment',
  category: 'overhead',
  txn_date: new Date().toISOString(),
});
```

---

## 3. Query Reference

### Full payment list (with counts)

```sql
select
  t.*,
  case
    when t.txn_type = 'payment_received' then '+' || t.amount::text
    else '-' || t.amount::text
  end as signed_amount
from transactions t
order by t.txn_date desc;
```

Or with Supabase JS:

```ts
const { data } = await supabase
  .from('transactions')
  .select('*')
  .order('txn_date', { ascending: false });
```

### Filtered list (example: payments received in June)

```ts
const startOfMonth = new Date();
startOfMonth.setDate(1);
startOfMonth.setHours(0, 0, 0, 0);

const { data } = await supabase
  .from('transactions')
  .select('*')
  .eq('txn_type', 'payment_received')
  .gte('txn_date', startOfMonth.toISOString())
  .order('txn_date', { ascending: false });
```

### Weekly totals

```ts
// This needs a raw SQL query via supabase.rpc() or a custom view.
// Lovable can create a helper view:
```

**Recommended: create a Supabase view for reporting:**

```sql
create or replace view weekly_totals as
select
  date_trunc('week', txn_date) as week,
  txn_type,
  sum(amount) as total,
  count(*) as count
from transactions
group by week, txn_type
order by week desc;
```

Then in Lovable:
```ts
const { data } = await supabase.from('weekly_totals').select('*');
```

---

## 4. Schema columns reference (transactions)

| Column | Type | Required | Notes |
|--------|------|----------|-------|
| `id` | uuid | auto | Primary key |
| `venmo_txn_id` | text | no | Venmo's ID; unique when set |
| `txn_type` | text | **yes** | `payment_received`, `payment_sent`, `bank_transfer`, or `expense` |
| `amount` | numeric(12,2) | **yes** | Always positive; direction is in `txn_type` |
| `counterparty` | text | **yes** | Person or entity name |
| `venmo_handle` | text | no | e.g. `@salsacollective` |
| `note` | text | no | Venmo note or description |
| `category` | text | no | For manual grouping (UI-managed) |
| `txn_date` | timestamptz | **yes** | When the transaction actually happened |
| `gmail_message_id` | text | no | For dedup (set by worker) |
| `created_at` | timestamptz | auto | When we imported it |

Note: A venmo transaction can only have one category. If you want multi-tag,
add a separate `transaction_tags` table later.

---

## 5. How this lives alongside Tanda

The existing Salsa Collective admin panel (`/admin/inbox`) stays exactly as-is.
This adds a **new tab/section** called "Payments" at `/admin/payments`.

Navigation suggestion:
```
/admin/
  ├── Inbox     (existing — leads, drafts, tasks)
  └── Payments  (new — Venmo transactions + expenses)
```

Both share the same Supabase client, same auth, same project. No cross-table
queries needed between leads and transactions — they're independent features
that just happen to share a database.

---

## 6. Estimated MVP effort

| Screen | Components | Effort |
|--------|-----------|--------|
| PaymentsList | Table, filters, pagination, inline category edit | ~1 week |
| PaymentsDashboard | 3 widgets on the main dashboard | ~2 days |
| ExpenseEntry | Form + validation + insert | ~1 day |
| Weekly totals view | Create view, simple chart | ~1 day |

**Total: ~2 weeks for one Lovable dev.**

---

## 7. Notes for the Lovable dev

- All `payment_received` amounts from Venmo are **net** (Venmo doesn't take fees from personal payments).
- The category column is UI-managed — start with common ones: "class", "social", "dues", "overhead", "event".
- The worker auto-imports Venmo emails every 2 minutes. New payments appear without any manual action.
- For expenses, create a simple manual entry form (see §2.3).
- Do NOT modify `raw_emails` in the UI — that's the worker's dedup table.
- The `venmo_txn_id` links to `https://venmo.com/story/{id}` — useful for looking up the original transaction.
