package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Refund states. See migrations/003_refunds.sql.
const (
	RefundRequested = "requested"
	RefundPending   = "pending"
	RefundProcessed = "processed"
	RefundFailed    = "failed"
)

// ErrRefundNotAllowed is returned (wrapped in a RefundError) when an order cannot be refunded
// through the gateway, or the amount is more than what is left to refund.
var ErrRefundNotAllowed = errors.New("refund not allowed")

type RefundError struct{ Reason string }

func (e *RefundError) Error() string { return e.Reason }
func (e *RefundError) Unwrap() error { return ErrRefundNotAllowed }

type Refund struct {
	ID              int64     `json:"id"`
	OrderID         int64     `json:"orderId"`
	Provider        string    `json:"provider"`
	PaymentID       string    `json:"paymentId"`
	GatewayRefundID string    `json:"gatewayRefundId"`
	Amount          int       `json:"amount"`
	Status          string    `json:"status"`
	Reason          string    `json:"reason"`
	RequestedBy     string    `json:"requestedBy"`
	FailureReason   string    `json:"failureReason"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// RefundInput starts a refund. Amount is in whole rupees; 0 means "everything not yet refunded".
type RefundInput struct {
	Amount int    `json:"amount"`
	Reason string `json:"reason"`
	// RequestedBy is set by the server (staff email or "admin token"), never read from JSON.
	RequestedBy string `json:"-"`
}

// RefundResult is what the gateway said about a refund.
type RefundResult struct {
	GatewayRefundID string
	// Status is pending, processed or failed.
	Status        string
	FailureReason string
}

// GatewayRefund is a refund reported by a gateway webhook. It may belong to a refund started
// from Admin (matched by GatewayRefundID, or by MMSRefundID from the refund notes), or to one
// made directly in the gateway dashboard (matched to the order by PaymentID).
type GatewayRefund struct {
	Provider        string
	GatewayRefundID string
	PaymentID       string
	// Amount is in paise, as gateways report it.
	AmountPaise int64
	Status      string
	MMSRefundID int64
}

const refundColumns = `id, order_id, provider, payment_id, coalesce(gateway_refund_id, ''), amount,
	status, reason, requested_by, failure_reason, created_at, updated_at`

func scanRefund(row pgx.Row) (Refund, error) {
	var r Refund
	err := row.Scan(&r.ID, &r.OrderID, &r.Provider, &r.PaymentID, &r.GatewayRefundID, &r.Amount,
		&r.Status, &r.Reason, &r.RequestedBy, &r.FailureReason, &r.CreatedAt, &r.UpdatedAt)
	return r, err
}

// StartRefund checks that the order can be refunded and records a refund in the "requested"
// state, before the gateway is called. The order row is locked, so two staff members cannot
// refund the same money twice. Refunds still in flight (requested / pending) count against
// the refundable amount; failed ones do not.
func (s *PostgresStore) StartRefund(ctx context.Context, orderID int64, input RefundInput) (Refund, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Refund{}, err
	}
	defer tx.Rollback(ctx)

	var paymentStatus, provider, paymentID string
	var total int
	err = tx.QueryRow(ctx, `
		select payment_status, payment_provider, transaction_id, total_amount
		from orders
		where id = $1
		for update`,
		orderID,
	).Scan(&paymentStatus, &provider, &paymentID, &total)
	if errors.Is(err, pgx.ErrNoRows) {
		return Refund{}, ErrNotFound
	}
	if err != nil {
		return Refund{}, err
	}

	if paymentStatus != "paid" && paymentStatus != "partially_refunded" {
		return Refund{}, &RefundError{Reason: fmt.Sprintf("only paid orders can be refunded (payment status is %q)", paymentStatus)}
	}
	if provider != "razorpay" || paymentID == "" {
		return Refund{}, &RefundError{Reason: "this order was not paid online through Razorpay; return the money by the original method and set the payment status to refunded"}
	}

	var committed int
	if err := tx.QueryRow(ctx, `
		select coalesce(sum(amount), 0)::int
		from refunds
		where order_id = $1 and status <> $2`,
		orderID, RefundFailed,
	).Scan(&committed); err != nil {
		return Refund{}, err
	}
	remaining := total - committed
	if remaining <= 0 {
		return Refund{}, &RefundError{Reason: "this order has already been fully refunded (or a refund for the rest is still in progress)"}
	}
	amount := input.Amount
	if amount == 0 {
		amount = remaining
	}
	if amount < 0 {
		return Refund{}, &RefundError{Reason: "refund amount cannot be negative"}
	}
	if amount > remaining {
		return Refund{}, &RefundError{Reason: fmt.Sprintf("refund amount %s is more than the %s left to refund", rupees(amount), rupees(remaining))}
	}

	refund, err := scanRefund(tx.QueryRow(ctx, `
		insert into refunds (order_id, provider, payment_id, amount, status, reason, requested_by)
		values ($1, $2, $3, $4, $5, $6, $7)
		returning `+refundColumns,
		orderID, provider, paymentID, amount, RefundRequested, input.Reason, input.RequestedBy))
	if err != nil {
		return Refund{}, err
	}
	return refund, tx.Commit(ctx)
}

// FinishRefund records the gateway's answer to a refund started with StartRefund and updates
// the order's refunded amount and payment status. It returns the updated order and refund.
func (s *PostgresStore) FinishRefund(ctx context.Context, refundID int64, result RefundResult) (Order, Refund, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, Refund{}, err
	}
	defer tx.Rollback(ctx)

	refund, err := scanRefund(tx.QueryRow(ctx, `select `+refundColumns+` from refunds where id = $1 for update`, refundID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, Refund{}, ErrNotFound
	}
	if err != nil {
		return Order{}, Refund{}, err
	}

	refund, err = applyRefundState(ctx, tx, refund, result.GatewayRefundID, result.Status, result.FailureReason)
	if err != nil {
		return Order{}, Refund{}, err
	}
	order, err := settleRefunds(ctx, tx, refund.OrderID)
	if err != nil {
		return Order{}, Refund{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Order{}, Refund{}, err
	}
	return order, refund, nil
}

// RecordGatewayRefund applies a refund webhook. It is idempotent and never moves a refund
// backwards (a processed refund stays processed). Refunds made directly in the gateway
// dashboard are added to the order whose transaction id is the refunded payment.
func (s *PostgresStore) RecordGatewayRefund(ctx context.Context, report GatewayRefund) (Order, error) {
	if report.GatewayRefundID == "" {
		return Order{}, errors.New("gateway refund id is required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback(ctx)

	refund, err := scanRefund(tx.QueryRow(ctx,
		`select `+refundColumns+` from refunds where gateway_refund_id = $1 for update`, report.GatewayRefundID))
	if errors.Is(err, pgx.ErrNoRows) && report.MMSRefundID > 0 {
		// Started from Admin, but the API never saw the gateway's reply (timeout or crash).
		refund, err = scanRefund(tx.QueryRow(ctx, `
			select `+refundColumns+` from refunds
			where id = $1 and payment_id = $2 and gateway_refund_id is null
			for update`, report.MMSRefundID, report.PaymentID))
	}
	if errors.Is(err, pgx.ErrNoRows) {
		// Made in the gateway dashboard: attach it to the order that owns the payment.
		var orderID int64
		lookup := tx.QueryRow(ctx, `
			select id from orders
			where payment_provider = $1 and transaction_id = $2
			for update`, report.Provider, report.PaymentID).Scan(&orderID)
		if errors.Is(lookup, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		if lookup != nil {
			return Order{}, lookup
		}
		amount := int((report.AmountPaise + 99) / 100)
		if amount <= 0 {
			return Order{}, errors.New("gateway refund amount must be positive")
		}
		refund, err = scanRefund(tx.QueryRow(ctx, `
			insert into refunds (order_id, provider, payment_id, gateway_refund_id, amount, status, requested_by)
			values ($1, $2, $3, $4, $5, $6, 'Razorpay dashboard')
			returning `+refundColumns,
			orderID, report.Provider, report.PaymentID, report.GatewayRefundID, amount, RefundRequested))
	}
	if err != nil {
		return Order{}, err
	}

	refund, err = applyRefundState(ctx, tx, refund, report.GatewayRefundID, report.Status, "")
	if err != nil {
		return Order{}, err
	}
	order, err := settleRefunds(ctx, tx, refund.OrderID)
	if err != nil {
		return Order{}, err
	}
	return order, tx.Commit(ctx)
}

// OrderRefunds lists an order's refunds, newest first.
func (s *PostgresStore) OrderRefunds(ctx context.Context, orderID int64) ([]Refund, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, `select exists(select 1 from orders where id = $1)`, orderID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `select `+refundColumns+` from refunds where order_id = $1 order by id desc`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refunds := make([]Refund, 0)
	for rows.Next() {
		refund, err := scanRefund(rows)
		if err != nil {
			return nil, err
		}
		refunds = append(refunds, refund)
	}
	return refunds, rows.Err()
}

// refundStateRank orders states so updates only move forward. processed and failed are final.
func refundStateRank(status string) int {
	switch status {
	case RefundRequested:
		return 0
	case RefundPending:
		return 1
	case RefundProcessed, RefundFailed:
		return 2
	default:
		return -1
	}
}

func applyRefundState(ctx context.Context, tx pgx.Tx, refund Refund, gatewayRefundID, status, failure string) (Refund, error) {
	if refundStateRank(status) < 0 {
		return Refund{}, fmt.Errorf("unsupported refund status %q", status)
	}
	if refundStateRank(status) <= refundStateRank(refund.Status) {
		// Same or older news (webhooks can repeat and arrive out of order). Keep the gateway id
		// if we did not have it yet.
		status = refund.Status
		failure = refund.FailureReason
	}
	if gatewayRefundID == "" {
		gatewayRefundID = refund.GatewayRefundID
	}

	var gatewayID any
	if gatewayRefundID != "" {
		gatewayID = gatewayRefundID
	}
	updated, err := scanRefund(tx.QueryRow(ctx, `
		update refunds
		set gateway_refund_id = $2,
			status = $3,
			failure_reason = $4,
			updated_at = now()
		where id = $1
		returning `+refundColumns,
		refund.ID, gatewayID, status, failure))
	if err != nil {
		return Refund{}, mapPgError(err)
	}

	if updated.Status != refund.Status && (updated.Status == RefundProcessed || updated.Status == RefundFailed) {
		note := fmt.Sprintf("Refund #%d of %s via %s (%s) %s on %s.", updated.ID, rupees(updated.Amount), updated.Provider,
			updated.GatewayRefundID, updated.Status, time.Now().Format("2006-01-02 15:04 MST"))
		if updated.Status == RefundFailed && updated.FailureReason != "" {
			note = fmt.Sprintf("Refund #%d of %s via %s failed: %s", updated.ID, rupees(updated.Amount), updated.Provider, updated.FailureReason)
		}
		if _, err := tx.Exec(ctx, `
			update orders
			set settlement_notes = case when settlement_notes = '' then $2 else settlement_notes || E'\n' || $2 end,
				updated_at = now()
			where id = $1`, updated.OrderID, note); err != nil {
			return Refund{}, err
		}
	}
	return updated, nil
}

// settleRefunds recomputes refunded_amount from processed refunds and moves the payment status
// to partially_refunded / refunded accordingly.
func settleRefunds(ctx context.Context, tx pgx.Tx, orderID int64) (Order, error) {
	order, err := scanOrder(tx.QueryRow(ctx, `
		update orders o
		set refunded_amount = r.total,
			payment_status = case
				when o.payment_status not in ('paid', 'partially_refunded', 'refunded') then o.payment_status
				when r.total >= o.total_amount and r.total > 0 then 'refunded'
				when r.total > 0 then 'partially_refunded'
				else o.payment_status
			end,
			updated_at = now()
		from (
			select coalesce(sum(amount), 0)::int as total
			from refunds
			where order_id = $1 and status = 'processed'
		) r
		where o.id = $1
		returning `+orderColumns,
		orderID))
	if err != nil {
		return Order{}, err
	}
	items, err := orderItems(ctx, tx, orderID)
	if err != nil {
		return Order{}, err
	}
	order.Items = items
	return order, nil
}

// rupees formats whole rupees with Indian digit grouping, e.g. 118500 → ₹1,18,500.
func rupees(amount int) string {
	sign := ""
	if amount < 0 {
		sign, amount = "-", -amount
	}
	digits := strconv.Itoa(amount)
	if len(digits) <= 3 {
		return sign + "₹" + digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	groups := []string{}
	for len(head) > 2 {
		groups = append([]string{head[len(head)-2:]}, groups...)
		head = head[:len(head)-2]
	}
	groups = append([]string{head}, groups...)
	return sign + "₹" + strings.Join(groups, ",") + "," + tail
}
