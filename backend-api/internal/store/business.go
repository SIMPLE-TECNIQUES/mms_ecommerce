package store

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"time"
)

type BusinessEntry struct {
	ProductID   string `json:"productId,omitempty"`
	ID          string `json:"id"`
	Day         string `json:"day"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Units       int    `json:"units"`
	Amount      int64  `json:"amount"`
	Rep         string `json:"rep"`
	Online      bool   `json:"online"`
}
type BusinessMonth struct {
	Target  int             `json:"target"`
	Start   string          `json:"start"`
	Entries []BusinessEntry `json:"entries"`
}

func (s *PostgresStore) BusinessMonth(ctx context.Context, month time.Time) (BusinessMonth, error) {
	m := BusinessMonth{Entries: []BusinessEntry{}}
	day := month.Format("2006-01-02")
	err := s.pool.QueryRow(ctx, `select coalesce(target,300),to_char(coalesce(start_day,$1::date),'YYYY-MM-DD') from (select 1) a left join business_goals on month_start=$1::date`, day).Scan(&m.Target, &m.Start)
	if err != nil {
		return m, err
	}
	rows, err := s.pool.Query(ctx, `
 with bounds as (select $1::date as lo, ($1::date + interval '1 month')::date as hi)
 select id::text,to_char(sold_on,'YYYY-MM-DD') as day,category,description,units::bigint,amount,representative,false,coalesce(product_id,'')
 from business_entries,bounds where voided_at is null and sold_on>=lo and sold_on<hi
 union all
 select 'order-'||o.id, to_char(o.created_at at time zone 'Asia/Kolkata','YYYY-MM-DD'),'Storefront',
 'Order #'||o.id, sum(i.quantity),greatest(0,o.total_amount-o.refunded_amount)::bigint,o.assigned_staff,true,''
 from orders o join order_items i on i.order_id=o.id cross join bounds
 where o.created_at >= (lo::timestamp at time zone 'Asia/Kolkata') and o.created_at < (hi::timestamp at time zone 'Asia/Kolkata')
 and o.payment_status in ('paid','partially_refunded') and o.status not in ('cancelled','canceled','expired')
 group by o.id order by 2 desc,1 desc`, day)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var e BusinessEntry
		if err = rows.Scan(&e.ID, &e.Day, &e.Category, &e.Description, &e.Units, &e.Amount, &e.Rep, &e.Online, &e.ProductID); err != nil {
			return m, err
		}
		m.Entries = append(m.Entries, e)
	}
	return m, rows.Err()
}
func (s *PostgresStore) SetBusinessGoal(ctx context.Context, month, start string, target int) error {
	_, err := s.pool.Exec(ctx, `insert into business_goals values($1,$2,$3) on conflict(month_start) do update set start_day=excluded.start_day,target=excluded.target`, month, target, start)
	return err
}

// Resolve the most recent catalogue snapshot on or before the sale day in IST.
// Filter inactive products after choosing the latest snapshot to avoid stale prices.
func (s *PostgresStore) SaleProduct(ctx context.Context, productID, day string) (BusinessEntry, error) {
	e := BusinessEntry{Day: day, ProductID: productID, Units: 1}
	err := s.pool.QueryRow(ctx, `select h.product_name,c.label,h.unit_price
 from (select product_name,category_id,unit_price,active from product_stock_history
 where product_id=$1 and recorded_at < (($2::date + 1)::timestamp at time zone 'Asia/Kolkata')
 order by recorded_at desc,id desc limit 1) h
 join categories c on c.id=h.category_id where h.active`, productID, day).Scan(&e.Description, &e.Category, &e.Amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, ErrNotFound
	}
	return e, err
}
func (s *PostgresStore) AddBusinessEntry(ctx context.Context, id, productID, day, rep string) error {
	e, err := s.SaleProduct(ctx, productID, day)
	if err != nil {
		return err
	}
	result, err := s.pool.Exec(ctx, `insert into business_entries(id,sold_on,product_id,category,description,units,amount,representative)
 values($1,$2,$3,$4,$5,1,$6,$7) on conflict(id) do nothing`, id, day, productID, e.Category, e.Description, e.Amount, rep)
	if err != nil || result.RowsAffected() == 1 {
		return err
	}
	var same bool
	err = s.pool.QueryRow(ctx, `select coalesce(product_id=$2 and sold_on=$3 and voided_at is null,false) from business_entries where id=$1`, id, productID, day).Scan(&same)
	if err == nil && !same {
		return ErrConflict
	}
	return err
}
func (s *PostgresStore) VoidBusinessEntry(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `update business_entries set voided_at=now() where id=$1 and voided_at is null`, id)
	return err
}
