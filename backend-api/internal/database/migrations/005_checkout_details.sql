alter table users add column if not exists checkout_profile jsonb;
alter table orders add column if not exists checkout_details jsonb;
