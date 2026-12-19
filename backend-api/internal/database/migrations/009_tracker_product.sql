-- Keep old manual entries intact, including entries without a catalog match.
alter table business_entries add column product_id text references products(id);
