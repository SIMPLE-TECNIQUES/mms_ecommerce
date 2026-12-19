do $$
begin
  if to_regclass('product_id_sequence') is null then
    create sequence product_id_sequence;
    -- Start above any existing IDs that already use the generated format.
    perform setval('product_id_sequence', greatest(1, coalesce(max(split_part(id, '-', 2)::bigint), 0) + 1), false)
    from products
    where id ~ '^[A-Z]{1,3}-[0-9]{6,15}$';
  end if;
end;
$$;

alter table products add column if not exists deleted_at timestamptz;

create table if not exists product_stock_history (
  id bigint generated always as identity primary key,
  product_id text not null references products(id),
  recorded_at timestamptz not null default clock_timestamp(),
  product_name text not null,
  category_id text not null,
  unit_price integer not null,
  available_stock integer not null,
  active boolean not null
);

create index if not exists product_stock_history_product_date
  on product_stock_history (product_id, recorded_at desc, id desc);

insert into product_stock_history (product_id, recorded_at, product_name, category_id, unit_price, available_stock, active)
select id, statement_timestamp(), name, category_id, price, stock_quantity, active
from products p
where not exists (select 1 from product_stock_history h where h.product_id = p.id);

create or replace function record_product_stock_history() returns trigger language plpgsql as $$
begin
  if tg_op = 'UPDATE' then
    if (new.name, new.category_id, new.price, new.stock_quantity, new.active)
        is not distinct from (old.name, old.category_id, old.price, old.stock_quantity, old.active) then
      return new;
    end if;
  end if;
  insert into product_stock_history (product_id, product_name, category_id, unit_price, available_stock, active)
  values (new.id, new.name, new.category_id, new.price, new.stock_quantity, new.active);
  return new;
end;
$$;

drop trigger if exists record_product_stock_history on products;
create trigger record_product_stock_history
after insert or update on products
for each row execute function record_product_stock_history();
