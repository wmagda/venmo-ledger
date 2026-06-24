-- v1__init.sql
-- Venmo Ledger — initial schema
-- Run in Supabase SQL Editor or via migration tooling

-- ── transactions ───────────────────────────────────────────────
create table if not exists transactions (
  id                uuid primary key default gen_random_uuid(),
  venmo_txn_id      text,                          -- Venmo's internal transaction ID (unique per Venmo)
  txn_type          text not null,                  -- payment_received | payment_sent | bank_transfer | expense
  amount            numeric(12,2) not null,         -- always positive; txn_type indicates direction
  counterparty      text not null,                  -- who sent or received money
  venmo_handle      text,                           -- @username on Venmo
  note              text,                           -- Venmo note or description
  category          text,                           -- optional grouping (class, social, dues, expense)
  txn_date          timestamptz not null,           -- date of the actual transaction
  gmail_message_id  text,                           -- Gmail message ID for dedup (unique per email)
  created_at        timestamptz not null default now()
);

create unique index if not exists idx_txn_venmo_id     on transactions(venmo_txn_id) where venmo_txn_id is not null;
create unique index if not exists idx_txn_gmail_msg_id on transactions(gmail_message_id) where gmail_message_id is not null;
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

-- ── Row Level Security (RLS) ──────────────────────────────────
alter table transactions enable row level security;
alter table raw_emails   enable row level security;

create policy "allow-all-authenticated" on transactions for all using (true);
create policy "allow-all-authenticated" on raw_emails   for all using (true);
