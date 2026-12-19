package store_test

// PostgreSQL integration tests for Razorpay refunds. Run with TEST_DATABASE_URL set
// (see postgres_integration_test.go).

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"mms-backend-api/internal/store"
)

// paidOnlineOrder creates an order paid through Razorpay with payment id paymentID.
func paidOnlineOrder(t *testing.T, s *store.PostgresStore, gatewayOrderID, paymentID string) store.Order {
	t.Helper()
	ctx := context.Background()
	input := order(item("dock-business-usbc", 2))
	input.PaymentMethod = "razorpay"
	created, err := s.CreateOrder(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetOrderGatewayOrderID(ctx, created.ID, "razorpay", gatewayOrderID); err != nil {
		t.Fatal(err)
	}
	paid, err := s.RecordGatewayPayment(ctx, store.GatewayPayment{Provider: "razorpay", GatewayOrderID: gatewayOrderID, PaymentID: paymentID, Status: "paid", Currency: "INR", AmountPaise: int64(created.TotalAmount) * 100})
	if err != nil {
		t.Fatal(err)
	}
	if paid.PaymentStatus != "paid" || paid.TotalAmount <= 10 {
		t.Fatalf("setup order = %+v", paid)
	}
	return paid
}

func TestPartialThenFullRefund(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()
	paid := paidOnlineOrder(t, s, "order_R1", "pay_R1")

	first, err := s.StartRefund(ctx, paid.ID, store.RefundInput{Amount: 10, Reason: "price match", RequestedBy: "owner@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != store.RefundRequested || first.PaymentID != "pay_R1" || first.Amount != 10 {
		t.Fatalf("first refund = %+v", first)
	}

	// Pending refunds hold their amount: asking for the full total now is too much.
	if _, err := s.StartRefund(ctx, paid.ID, store.RefundInput{Amount: paid.TotalAmount}); !errors.Is(err, store.ErrRefundNotAllowed) {
		t.Fatalf("over-refund err = %v, want ErrRefundNotAllowed", err)
	}

	afterPending, _, err := s.FinishRefund(ctx, first.ID, store.RefundResult{GatewayRefundID: "rfnd_A", Status: store.RefundPending})
	if err != nil {
		t.Fatal(err)
	}
	if afterPending.PaymentStatus != "paid" || afterPending.RefundedAmount != 0 {
		t.Fatalf("pending refund must not change the payment yet: %+v", afterPending)
	}

	afterProcessed, err := s.RecordGatewayRefund(ctx, store.GatewayRefund{Provider: "razorpay", GatewayRefundID: "rfnd_A", PaymentID: "pay_R1", AmountPaise: 1000, Status: store.RefundProcessed})
	if err != nil {
		t.Fatal(err)
	}
	if afterProcessed.PaymentStatus != "partially_refunded" || afterProcessed.RefundedAmount != 10 ||
		!strings.Contains(afterProcessed.SettlementNotes, "rfnd_A") {
		t.Fatalf("after partial refund = %+v", afterProcessed)
	}

	// Amount 0 refunds the rest.
	rest, err := s.StartRefund(ctx, paid.ID, store.RefundInput{})
	if err != nil {
		t.Fatal(err)
	}
	if rest.Amount != paid.TotalAmount-10 {
		t.Fatalf("rest amount = %d, want %d", rest.Amount, paid.TotalAmount-10)
	}
	full, _, err := s.FinishRefund(ctx, rest.ID, store.RefundResult{GatewayRefundID: "rfnd_B", Status: store.RefundProcessed})
	if err != nil {
		t.Fatal(err)
	}
	if full.PaymentStatus != "refunded" || full.RefundedAmount != paid.TotalAmount {
		t.Fatalf("after full refund = %+v", full)
	}
	if _, err := s.StartRefund(ctx, paid.ID, store.RefundInput{Amount: 1}); !errors.Is(err, store.ErrRefundNotAllowed) {
		t.Fatalf("refund after full refund err = %v", err)
	}

	refunds, err := s.OrderRefunds(ctx, paid.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(refunds) != 2 || refunds[0].GatewayRefundID != "rfnd_B" || refunds[1].RequestedBy != "owner@example.com" {
		t.Fatalf("refund list = %+v", refunds)
	}
	if _, err := s.OrderRefunds(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown order refunds err = %v", err)
	}
}

func TestFailedRefundFreesTheAmountAndWebhooksNeverGoBackwards(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()
	paid := paidOnlineOrder(t, s, "order_R2", "pay_R2")

	attempt, err := s.StartRefund(ctx, paid.ID, store.RefundInput{})
	if err != nil {
		t.Fatal(err)
	}
	failedOrder, failed, err := s.FinishRefund(ctx, attempt.ID, store.RefundResult{Status: store.RefundFailed, FailureReason: "payment not captured"})
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != store.RefundFailed || failedOrder.PaymentStatus != "paid" || !strings.Contains(failedOrder.SettlementNotes, "payment not captured") {
		t.Fatalf("failed refund = %+v / %+v", failed, failedOrder)
	}

	// The failed attempt no longer holds the money.
	retry, err := s.StartRefund(ctx, paid.ID, store.RefundInput{})
	if err != nil {
		t.Fatalf("retry after failure: %v", err)
	}
	if _, _, err := s.FinishRefund(ctx, retry.ID, store.RefundResult{GatewayRefundID: "rfnd_C", Status: store.RefundProcessed}); err != nil {
		t.Fatal(err)
	}
	// A late refund.created webhook must not move processed back to pending.
	late, err := s.RecordGatewayRefund(ctx, store.GatewayRefund{Provider: "razorpay", GatewayRefundID: "rfnd_C", PaymentID: "pay_R2", Status: store.RefundPending})
	if err != nil {
		t.Fatal(err)
	}
	refunds, _ := s.OrderRefunds(ctx, paid.ID)
	if late.PaymentStatus != "refunded" || refunds[0].Status != store.RefundProcessed {
		t.Fatalf("late webhook moved refund backwards: %+v %+v", late, refunds[0])
	}
}

func TestRefundWebhookMatchesUnansweredAndDashboardRefunds(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()
	paid := paidOnlineOrder(t, s, "order_R3", "pay_R3")

	// The API never saw Razorpay's reply: the webhook finds the refund by its mms_refund_id note.
	lost, err := s.StartRefund(ctx, paid.ID, store.RefundInput{Amount: 5})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordGatewayRefund(ctx, store.GatewayRefund{Provider: "razorpay", GatewayRefundID: "rfnd_D", PaymentID: "pay_R3", AmountPaise: 500, Status: store.RefundProcessed, MMSRefundID: lost.ID}); err != nil {
		t.Fatal(err)
	}

	// A refund made in the Razorpay dashboard is added to the order.
	dashboard, err := s.RecordGatewayRefund(ctx, store.GatewayRefund{Provider: "razorpay", GatewayRefundID: "rfnd_E", PaymentID: "pay_R3", AmountPaise: 250, Status: store.RefundProcessed})
	if err != nil {
		t.Fatal(err)
	}
	if dashboard.RefundedAmount != 8 || dashboard.PaymentStatus != "partially_refunded" {
		t.Fatalf("after dashboard refund = %+v (₹2.50 rounds up to ₹3)", dashboard)
	}
	refunds, _ := s.OrderRefunds(ctx, paid.ID)
	if len(refunds) != 2 || refunds[0].RequestedBy != "Razorpay dashboard" || refunds[1].GatewayRefundID != "rfnd_D" {
		t.Fatalf("refunds = %+v", refunds)
	}

	// Repeating the webhook changes nothing.
	again, err := s.RecordGatewayRefund(ctx, store.GatewayRefund{Provider: "razorpay", GatewayRefundID: "rfnd_E", PaymentID: "pay_R3", AmountPaise: 250, Status: store.RefundProcessed})
	if err != nil || again.RefundedAmount != 8 {
		t.Fatalf("repeat webhook = %+v %v", again, err)
	}
	if _, err := s.RecordGatewayRefund(ctx, store.GatewayRefund{Provider: "razorpay", GatewayRefundID: "rfnd_X", PaymentID: "pay_unknown", AmountPaise: 100, Status: store.RefundProcessed}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown payment err = %v, want ErrNotFound", err)
	}
}

func TestOnlyRazorpayPaidOrdersCanBeRefunded(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()

	unpaid, err := s.CreateOrder(ctx, order(item("dock-business-usbc", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartRefund(ctx, unpaid.ID, store.RefundInput{}); !errors.Is(err, store.ErrRefundNotAllowed) {
		t.Fatalf("unpaid order err = %v", err)
	}
	// Paid at the counter: refunds are manual.
	if _, err := s.UpdateOrderPaymentStatus(ctx, unpaid.ID, "paid"); err != nil {
		t.Fatal(err)
	}
	_, err = s.StartRefund(ctx, unpaid.ID, store.RefundInput{})
	if !errors.Is(err, store.ErrRefundNotAllowed) || !strings.Contains(err.Error(), "original method") {
		t.Fatalf("offline-paid order err = %v", err)
	}
	if _, err := s.StartRefund(ctx, 999999, store.RefundInput{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown order err = %v", err)
	}
	// Manual partial refund status is allowed, and refunded stays final.
	for _, step := range []string{"partially_refunded", "refunded"} {
		if _, err := s.UpdateOrderPaymentStatus(ctx, unpaid.ID, step); err != nil {
			t.Fatalf("payment → %s: %v", step, err)
		}
	}
}

func TestConcurrentRefundsNeverExceedTheTotal(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()
	paid := paidOnlineOrder(t, s, "order_R4", "pay_R4")

	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.StartRefund(ctx, paid.ID, store.RefundInput{Amount: paid.TotalAmount / 2}); err == nil {
				mu.Lock()
				succeeded++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if succeeded != 2 {
		t.Fatalf("%d refunds of half the total were accepted, want exactly 2", succeeded)
	}
}
