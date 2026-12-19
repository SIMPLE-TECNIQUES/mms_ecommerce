create table business_goals (
  month_start date primary key,
  target integer not null check (target between 1 and 3000),
  start_day date not null check (start_day >= month_start and start_day < month_start + interval '1 month')
);
create table business_entries (
  id uuid primary key,
  sold_on date not null,
  category text not null,
  description text not null,
  units integer not null check (units between 1 and 10000),
  amount bigint not null check (amount between 0 and 1000000000),
  representative text not null,
  created_at timestamptz not null default now(),
  voided_at timestamptz
);
create index business_entries_date on business_entries(sold_on) where voided_at is null;
