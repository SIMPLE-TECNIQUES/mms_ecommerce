alter table products add column if not exists stock_version bigint not null default 0;

create or replace function advance_product_stock_version() returns trigger language plpgsql as $$
begin
  if new.stock_quantity is distinct from old.stock_quantity then
    new.stock_version := old.stock_version + 1;
  end if;
  return new;
end;
$$;

drop trigger if exists advance_product_stock_version on products;
create trigger advance_product_stock_version
before update of stock_quantity on products
for each row execute function advance_product_stock_version();
