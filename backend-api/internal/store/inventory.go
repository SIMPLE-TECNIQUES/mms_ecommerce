package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type MonthlyInventory struct {
	RecordedSince *time.Time   `json:"recordedSince"`
	Stock         []StockEntry `json:"stock"`
	Sales         []SaleLine   `json:"sales"`
}

type StockEntry struct {
	ProductID   string `json:"productId"`
	ProductName string `json:"productName"`
	Category    string `json:"category"`
	UnitPrice   int    `json:"unitPrice"`
	Available   int    `json:"available"`
}

type SaleLine struct {
	ID                int64     `json:"id"`
	OrderID           int64     `json:"orderId"`
	OrderedAt         time.Time `json:"orderedAt"`
	InvoiceNumber     string    `json:"invoiceNumber"`
	ProductID         string    `json:"productId"`
	ProductName       string    `json:"productName"`
	Quantity          int       `json:"quantity"`
	UnitPrice         int       `json:"unitPrice"`
	PaymentStatus     string    `json:"paymentStatus"`
	FulfillmentStatus string    `json:"fulfillmentStatus"`
}

func (s *PostgresStore) MonthlyInventory(ctx context.Context, start, end time.Time) (MonthlyInventory, error) {
	report := MonthlyInventory{Stock: []StockEntry{}, Sales: []SaleLine{}}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return report, err
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, `select min(recorded_at) from product_stock_history`).Scan(&report.RecordedSince); err != nil {
		return report, err
	}

	stockRows, err := tx.Query(ctx, `
		select product_id, product_name, category_id, unit_price, available_stock
		from (
			select distinct on (product_id) product_id, product_name, category_id, unit_price, available_stock, active
			from product_stock_history
			where recorded_at < $1
			order by product_id, recorded_at desc, id desc
		) latest
		where active
		order by product_name, product_id`, end)
	if err != nil {
		return report, err
	}
	report.Stock, err = pgx.AppendRows(report.Stock, stockRows, pgx.RowToStructByPos[StockEntry])
	if err != nil {
		return report, err
	}

	saleRows, err := tx.Query(ctx, `
		select oi.id, o.id, o.created_at, coalesce(o.invoice_number, ''), oi.product_id, oi.product_name,
			oi.quantity, oi.unit_price, o.payment_status, o.fulfillment_status
		from orders o join order_items oi on oi.order_id = o.id
		where o.created_at >= $1 and o.created_at < $2
			and (o.payment_status in ('paid', 'partially_refunded', 'refunded')
				or (o.status = 'completed' and o.payment_status <> 'failed'))
		order by o.created_at desc, o.id desc, oi.id`, start, end)
	if err != nil {
		return report, err
	}
	report.Sales, err = pgx.AppendRows(report.Sales, saleRows, pgx.RowToStructByPos[SaleLine])
	if err != nil {
		return report, err
	}
	return report, tx.Commit(ctx)
}
