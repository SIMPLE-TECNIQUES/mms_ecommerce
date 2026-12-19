-- 002: customer history, order idempotency, reservation expiry, Razorpay payments, product images.

-- Orders submitted twice with the same Idempotency-Key header return the first order.
alter table orders add column if not exists idempotency_key text;
create unique index if not exists orders_idempotency_key_idx
  on orders (idempotency_key) where idempotency_key is not null;

-- Unpaid pending orders release their stock after this time (see ExpireReservations).
alter table orders add column if not exists reservation_expires_at timestamptz;
create index if not exists orders_reservation_expiry_idx
  on orders (reservation_expires_at)
  where inventory_reserved and status = 'pending';

-- Payment gateway order id (Razorpay order_xxx) created for online payment.
alter table orders add column if not exists gateway_order_id text not null default '';
create unique index if not exists orders_gateway_order_idx
  on orders (gateway_order_id) where gateway_order_id <> '';

-- Customer history lookups.
create index if not exists orders_email_idx on orders (lower(customer_email));
create index if not exists service_requests_user_idx on service_requests (user_id);
create index if not exists service_requests_email_idx on service_requests (lower(customer_email));
create index if not exists carts_user_idx on carts (user_id);

-- Product photo (absolute https URL or a site path such as /assets/products/x.jpg).
alter table products add column if not exists image_url text not null default '';

-- Webhook deliveries already processed (gateways retry, so events can arrive more than once).
create table if not exists payment_events (
  id text primary key,
  provider text not null,
  event_type text not null,
  order_id bigint references orders(id) on delete set null,
  received_at timestamptz not null default now()
);
