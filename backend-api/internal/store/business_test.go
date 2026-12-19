package store

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"testing"
	"time"
)

func TestBusinessTemporaryLedger(t *testing.T) {
	url := os.Getenv("MMS_TRACKER_TEST_URL")
	if url == "" {
		t.Skip("set MMS_TRACKER_TEST_URL to test with isolated temp tables")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, `create temporary table business_entries (like public.business_entries including all);
 create temporary table business_goals (like public.business_goals including all);
 create temporary table categories(id text,label text);
create temporary table product_stock_history(id int,product_id text,product_name text,category_id text,unit_price int,recorded_at timestamptz,active boolean);
insert into categories values('rep','Repairs');
insert into product_stock_history values (1,'P1','test','rep',400,'2026-12-02 20:00+00',true),(2,'P1','test','rep',600,'2026-12-03 18:30+00',true),(3,'P1','test','rep',600,'2026-12-05',false);
create temporary table orders(id bigint primary key,created_at timestamptz,status text,payment_status text,total_amount int,refunded_amount int,assigned_staff text);
 create temporary table order_items(order_id bigint,quantity int);
 insert into orders values(1,'2026-11-30 19:00+00','confirmed','partially_refunded',1000,300,''),(2,'2026-12-02','confirmed','pending',500,0,'');
 insert into order_items values(1,2),(1,1),(2,9);`)
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := NewPostgresStore(pool)
	month := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	read := func() BusinessMonth {
		m, err := s.BusinessMonth(ctx, month)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := read()
	if m.Target != 300 || len(m.Entries) != 1 || m.Entries[0].Units != 3 || m.Entries[0].Amount != 700 {
		t.Fatal(m)
	}
	if err = s.SetBusinessGoal(ctx, "2026-12-01", "2026-12-02", 250); err != nil {
		t.Fatal(err)
	}
	e := BusinessEntry{ID: "a9200181-c37a-46e5-b840-170069cf08a4", Day: "2026-12-03", Category: "Repairs", Description: "test", ProductID: "P1", Units: 1, Amount: 400, Rep: "Admin"}
	for i := 0; i < 2; i++ {
		if err = s.AddBusinessEntry(ctx, e.ID, e.ProductID, e.Day, e.Rep); err != nil {
			t.Fatal(err)
		}
	}
	m = read()
	if len(m.Entries) != 2 || m.Start != "2026-12-02" || m.Target != 250 || m.Entries[0] != e {
		t.Fatal(m)
	}
	if _, err = s.SaleProduct(ctx, "P1", "2026-12-02"); err != ErrNotFound {
		t.Fatal("before product creation")
	}
	if _, err = s.SaleProduct(ctx, "P1", "2026-12-06"); err != ErrNotFound {
		t.Fatal("inactive product")
	}
	if _, err = s.SaleProduct(ctx, "unknown", e.Day); err != ErrNotFound {
		t.Fatal("unknown product")
	}
	if next, err := s.SaleProduct(ctx, "P1", "2026-12-04"); err != nil || next.Amount != 600 {
		t.Fatal("wrong price")
	}
	if err = s.AddBusinessEntry(ctx, e.ID, e.ProductID, "2026-12-04", e.Rep); err != ErrConflict {
		t.Fatal("reused key")
	}
	if err = s.VoidBusinessEntry(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if len(read().Entries) != 1 {
		t.Fatal("void failed")
	}
}
