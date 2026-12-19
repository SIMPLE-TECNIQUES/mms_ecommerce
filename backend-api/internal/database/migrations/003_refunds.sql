-- 003: refunds through the payment gateway (Razorpay) started from Admin.
-- Written to be re-runnable, like 001, so the legacy-upgrade path stays safe.

-- Total of processed refunds, in rupees. Payment status follows it:
-- 0 = paid, between 0 and total = partially_refunded, total = refunded.
alter table orders add column if not exists refunded_amount integer not null default 0
  check (refunded_amount >= 0);

-- One row per refund attempt.
--   requested  saved before calling the gateway (if the call's result is unknown, the row stays
--              here until the gateway webhook reports it)
--   pending    accepted by the gateway, money not yet back with the customer
--   processed  money returned (final)
--   failed     rejected by the gateway (final; does not count against the refundable amount)
create table if not exists refunds (
  id bigserial primary key,
  order_id bigint not null references orders(id) on delete cascade,
  provider text not null,
  payment_id text not null,
  gateway_refund_id text,
  amount integer not null check (amount > 0),
  status text not null default 'requested',
  reason text not null default '',
  requested_by text not null default '',
  failure_reason text not null default '',
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create unique index if not exists refunds_gateway_refund_idx
  on refunds (gateway_refund_id) where gateway_refund_id is not null;
create index if not exists refunds_order_idx on refunds (order_id);
create index if not exists orders_transaction_idx on orders (transaction_id) where transaction_id <> '';
