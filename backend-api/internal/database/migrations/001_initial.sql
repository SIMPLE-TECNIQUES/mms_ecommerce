create table if not exists categories (
  id text primary key,
  label text not null,
  description text not null default '',
  active boolean not null default true,
  sort_order integer not null default 100,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create table if not exists products (
  id text primary key,
  category_id text not null references categories(id),
  name text not null,
  use_case text not null default '',
  price integer not null check (price >= 0),
  icon text not null default 'laptop',
  badge text not null default '',
  description text not null default '',
  specs text[] not null default '{}',
  services text[] not null default '{}',
  active boolean not null default true,
  stock_quantity integer not null default 0 check (stock_quantity >= 0),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create table if not exists users (
  id bigserial primary key,
  name text not null,
  email text not null unique,
  phone text,
  auth_provider text not null default 'local',
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

alter table users add column if not exists auth_provider text not null default 'local';
alter table users add column if not exists role text not null default 'customer';

do $$
begin
  if not exists (select 1 from pg_constraint where conname = 'users_role_check') then
    alter table users add constraint users_role_check check (role in ('customer', 'staff', 'admin'));
  end if;
end $$;

create table if not exists user_sessions (
  token text primary key,
  user_id bigint not null references users(id) on delete cascade,
  provider text not null default 'local',
  expires_at timestamptz not null,
  created_at timestamptz not null default now()
);

create table if not exists carts (
  id bigserial primary key,
  user_id bigint references users(id),
  session_id text,
  status text not null default 'active',
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  constraint carts_owner_check check (user_id is not null or session_id is not null)
);

create table if not exists cart_items (
  id bigserial primary key,
  cart_id bigint not null references carts(id) on delete cascade,
  product_id text not null references products(id),
  quantity integer not null default 1 check (quantity > 0),
  unit_price integer not null check (unit_price >= 0),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  unique (cart_id, product_id)
);

create table if not exists orders (
  id bigserial primary key,
  user_id bigint references users(id),
  customer_name text not null,
  customer_email text not null,
  status text not null default 'pending',
  payment_method text not null default 'pay_later',
  payment_status text not null default 'pending',
  payment_provider text not null default '',
  payment_reference text not null default '',
  transaction_id text not null default '',
  settlement_notes text not null default '',
  fulfillment_status text not null default 'unfulfilled',
  inventory_reserved boolean not null default false,
  invoice_number text not null default '',
  tracking_id text not null default '',
  serial_numbers text not null default '',
  assigned_staff text not null default '',
  fulfillment_notes text not null default '',
  total_amount integer not null default 0 check (total_amount >= 0),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

alter table orders add column if not exists payment_method text not null default 'pay_later';
alter table orders add column if not exists payment_status text not null default 'pending';
alter table orders add column if not exists payment_provider text not null default '';
alter table orders add column if not exists payment_reference text not null default '';
alter table orders add column if not exists transaction_id text not null default '';
alter table orders add column if not exists settlement_notes text not null default '';
alter table orders add column if not exists fulfillment_status text not null default 'unfulfilled';
alter table orders add column if not exists inventory_reserved boolean not null default false;
alter table orders add column if not exists invoice_number text not null default '';
alter table orders add column if not exists tracking_id text not null default '';
alter table orders add column if not exists serial_numbers text not null default '';
alter table orders add column if not exists assigned_staff text not null default '';
alter table orders add column if not exists fulfillment_notes text not null default '';

create table if not exists order_items (
  id bigserial primary key,
  order_id bigint not null references orders(id) on delete cascade,
  product_id text not null references products(id),
  product_name text not null,
  quantity integer not null check (quantity > 0),
  unit_price integer not null check (unit_price >= 0),
  created_at timestamptz not null default now()
);

create table if not exists service_requests (
  id bigserial primary key,
  user_id bigint references users(id),
  product_id text references products(id),
  customer_name text not null,
  customer_email text not null,
  category_id text references categories(id),
  issue_summary text not null,
  status text not null default 'new',
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create index if not exists products_category_idx on products(category_id);
create index if not exists cart_items_cart_idx on cart_items(cart_id);
create index if not exists orders_user_idx on orders(user_id);
create index if not exists service_requests_status_idx on service_requests(status);
create index if not exists user_sessions_user_idx on user_sessions(user_id);
create index if not exists user_sessions_expires_idx on user_sessions(expires_at);
create index if not exists order_items_order_idx on order_items(order_id);
