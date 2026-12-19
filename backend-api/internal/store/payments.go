package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrPaymentMismatch = errors.New("gateway payment does not match the stored order")
var ErrGatewayManaged = errors.New("payment status is managed by the gateway")

func expiresAt(ttl time.Duration) *time.Time {
	if ttl <= 0 {
		return nil
	}
	t := time.Now().Add(ttl)
	return &t
}

// appendNote adds a line to an existing notes field.
func appendNote(existing, note string) string {
	existing = strings.TrimSpace(existing)
	if existing == "" {
		return note
	}
	return existing + "\n" + note
}

// SetOrderGatewayOrderID stores the gateway order id (e.g. Razorpay order_xxx) created for an
// order. An order keeps its first gateway order id; later calls return the order unchanged.
func (s *PostgresStore) SetOrderGatewayOrderID(ctx context.Context, orderID int64, provider string, gatewayOrderID string) (Order, error) {
	order, err := scanOrder(s.pool.QueryRow(ctx, `
		update orders
		set gateway_order_id = $2,
			payment_provider = $3,
			updated_at = now()
		where id = $1 and gateway_order_id = ''
		returning `+orderColumns,
		orderID,
		gatewayOrderID,
		provider,
	))
	if errors.Is(err, pgx.ErrNoRows) {
		order, err = scanOrder(s.pool.QueryRow(ctx, `select `+orderColumns+` from orders where id = $1`, orderID))
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
	}
	if err != nil {
		return Order{}, mapPgError(err)
	}

	items, err := orderItems(ctx, s.pool, order.ID)
	if err != nil {
		return Order{}, err
	}
	order.Items = items
	return order, nil
}

// RecordGatewayPayment applies a verified gateway result to the order that owns the gateway
// order id. It is idempotent: browser callbacks and webhooks may report the same payment more
// than once and in any order.
//
//   - paid: payment status becomes paid, the gateway ids are recorded and the reservation stops
//     expiring. If the order had already been cancelled (for example its reservation expired),
//     a settlement note asks staff to refund or re-confirm.
//   - failed: only a pending payment becomes failed; a paid order is never downgraded.
func (s *PostgresStore) RecordGatewayPayment(ctx context.Context, payment GatewayPayment) (Order, error) {
	if payment.Status != "paid" && payment.Status != "failed" {
		return Order{}, fmt.Errorf("unsupported gateway payment status %q", payment.Status)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback(ctx)

	var id int64
	var status, paymentStatus, notes, transactionID string
	var total int64
	err = tx.QueryRow(ctx, `
		select id, status, payment_status, settlement_notes, transaction_id, total_amount
		from orders
		where gateway_order_id = $1 and payment_method = $2
		for update`,
		payment.GatewayOrderID, payment.Provider,
	).Scan(&id, &status, &paymentStatus, &notes, &transactionID, &total)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		return Order{}, err
	}
	if (payment.StoreOrderID != 0 && payment.StoreOrderID != id) || payment.PaymentID == "" ||
		payment.Currency != "INR" || payment.AmountPaise <= 0 || payment.AmountPaise != total*100 {
		return Order{}, ErrPaymentMismatch
	}
	settled := paymentStatus == "paid" || paymentStatus == "refunded" || paymentStatus == "partially_refunded"
	if payment.Status == "paid" && settled && transactionID != payment.PaymentID {
		return Order{}, ErrPaymentMismatch
	}

	switch {
	case payment.Status == "paid" && !settled:
		if status == "cancelled" {
			notes = appendNote(notes, fmt.Sprintf(
				"%s payment %s was received after this order was cancelled: refund it or re-confirm the order with the customer.",
				payment.Provider, payment.PaymentID))
		}
		_, err = tx.Exec(ctx, `
			update orders
			set payment_status = 'paid',
				payment_provider = $2,
				payment_reference = $3,
				transaction_id = $4,
				settlement_notes = $5,
				reservation_expires_at = null,
				updated_at = now()
			where id = $1`,
			id, payment.Provider, payment.GatewayOrderID, payment.PaymentID, notes)
	case payment.Status == "failed" && paymentStatus == "pending":
		_, err = tx.Exec(ctx, `
			update orders
			set payment_status = 'failed',
				payment_provider = $2,
				payment_reference = $3,
				transaction_id = $4,
				updated_at = now()
			where id = $1`,
			id, payment.Provider, payment.GatewayOrderID, payment.PaymentID)
	}
	if err != nil {
		return Order{}, err
	}

	order, err := scanOrder(tx.QueryRow(ctx, `select `+orderColumns+` from orders where id = $1`, id))
	if err != nil {
		return Order{}, err
	}
	items, err := orderItems(ctx, tx, id)
	if err != nil {
		return Order{}, err
	}
	order.Items = items

	if err := tx.Commit(ctx); err != nil {
		return Order{}, err
	}
	return order, nil
}

// PaymentEventSeen reports whether a webhook event id has already been processed.
func (s *PostgresStore) PaymentEventSeen(ctx context.Context, eventID string) (bool, error) {
	var seen bool
	err := s.pool.QueryRow(ctx, `select exists(select 1 from payment_events where id = $1)`, eventID).Scan(&seen)
	return seen, err
}

// RecordPaymentEvent remembers a processed webhook event id. Recording twice is harmless.
func (s *PostgresStore) RecordPaymentEvent(ctx context.Context, eventID, provider, eventType string, orderID *int64) error {
	_, err := s.pool.Exec(ctx, `
		insert into payment_events (id, provider, event_type, order_id)
		values ($1, $2, $3, $4)
		on conflict (id) do nothing`,
		eventID, provider, eventType, orderID)
	return err
}

// ExpireReservations cancels unpaid pending orders whose reservation time has passed and returns
// their stock. Orders that staff confirmed, or that were paid, never expire. It returns the ids
// of the orders it cancelled.
func (s *PostgresStore) ExpireReservations(ctx context.Context) ([]int64, error) {
	rows, err := s.pool.Query(ctx, `
		select id
		from orders
		where inventory_reserved
		  and status = 'pending'
		  and payment_status in ('pending', 'failed')
		  and reservation_expires_at is not null
		  and reservation_expires_at <= now()
		order by reservation_expires_at
		limit 200`)
	if err != nil {
		return nil, err
	}
	candidates := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	expired := make([]int64, 0, len(candidates))
	for _, id := range candidates {
		done, err := s.expireOrder(ctx, id)
		if err != nil {
			return expired, err
		}
		if done {
			expired = append(expired, id)
		}
	}
	return expired, nil
}

func (s *PostgresStore) expireOrder(ctx context.Context, id int64) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)

	// Re-check under the row lock: the order may have been paid or confirmed meanwhile.
	var notes string
	err = tx.QueryRow(ctx, `
		select settlement_notes
		from orders
		where id = $1
		  and inventory_reserved
		  and status = 'pending'
		  and payment_status in ('pending', 'failed')
		  and reservation_expires_at is not null
		  and reservation_expires_at <= now()
		for update`,
		id,
	).Scan(&notes)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	if err := restoreStock(ctx, tx, id); err != nil {
		return false, err
	}
	notes = appendNote(notes, "Reservation expired without payment on "+
		time.Now().Format("2006-01-02 15:04 MST")+"; stock was released.")
	if _, err := tx.Exec(ctx, `
		update orders
		set status = 'cancelled',
			fulfillment_status = 'cancelled',
			inventory_reserved = false,
			settlement_notes = $2,
			updated_at = now()
		where id = $1`,
		id, notes,
	); err != nil {
		return false, err
	}

	return true, tx.Commit(ctx)
}
