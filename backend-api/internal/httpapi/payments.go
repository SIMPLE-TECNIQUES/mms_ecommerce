package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"mms-backend-api/internal/payments"
	"mms-backend-api/internal/store"
)

const (
	paymentMethodRazorpay = "razorpay"
	storeReceiptPrefix    = "mms-order-"

	defaultOrderReservationTTL = 48 * time.Hour
	defaultOnlinePaymentTTL    = 30 * time.Minute
)

// reservationTTL is how long an unpaid pending order keeps its stock.
//
//	ORDER_RESERVATION_TTL  pay later / UPI on confirmation / card terminal (default 48h)
//	ONLINE_PAYMENT_TTL     Razorpay checkout that was never completed (default 30m)
//
// Values use Go duration syntax (30m, 2h, 72h). "0" disables expiry for that kind of order.
func reservationTTL(paymentMethod string) time.Duration {
	if paymentMethod == paymentMethodRazorpay {
		return durationEnv("ONLINE_PAYMENT_TTL", defaultOnlinePaymentTTL)
	}
	return durationEnv("ORDER_RESERVATION_TTL", defaultOrderReservationTTL)
}

func durationEnv(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	if raw == "0" {
		return 0
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value < 0 {
		log.Printf("WARNING: %s=%q is not a valid duration; using %s", key, raw, fallback)
		return fallback
	}
	return value
}

// PaymentStart tells the browser how to open the gateway checkout for a new order.
type PaymentStart struct {
	Provider       string `json:"provider"`
	KeyID          string `json:"keyId"`
	GatewayOrderID string `json:"gatewayOrderId"`
	// Amount is in paise (rupees × 100), as Razorpay Checkout expects.
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Name     string `json:"name"`
	TestMode bool   `json:"testMode"`
}

type orderResponse struct {
	store.Order
	Payment *PaymentStart `json:"payment,omitempty"`
}

// startOnlinePayment creates the Razorpay order for a store order (once) and returns the data
// the browser needs to open Razorpay Checkout. An uncertain response leaves the reservation
// available for an idempotent retry with the same receipt.
func (s *Server) startOnlinePayment(ctx context.Context, order store.Order) (store.Order, *PaymentStart, error) {
	if paymentClosed(order) {
		return order, nil, nil
	}

	amount := int64(order.TotalAmount) * 100
	if order.GatewayOrderID == "" {
		request := payments.CreateOrderRequest{
			Amount:   amount,
			Currency: "INR",
			Receipt:  storeReceiptPrefix + strconv.FormatInt(order.ID, 10),
			Notes: map[string]string{
				"mms_order_id": strconv.FormatInt(order.ID, 10),
			},
		}
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		createCtx, finishCreate := context.WithTimeout(ctx, 5*time.Second)
		gatewayOrderID, err := s.razorpay.CreateOrder(createCtx, request)
		finishCreate()
		if err != nil {
			var lookupErr error
			gatewayOrderID, lookupErr = s.razorpay.FindOrderByReceipt(ctx, request)
			if lookupErr != nil || gatewayOrderID == "" {
				return order, nil, fmt.Errorf("razorpay order %d: create: %v; receipt recovery: %v", order.ID, err, lookupErr)
			}
		}

		updated, err := s.store.SetOrderGatewayOrderID(ctx, order.ID, "razorpay", gatewayOrderID)
		if err != nil {
			return order, nil, err
		}
		order = updated
	}
	if paymentClosed(order) {
		return order, nil, nil
	}

	return order, &PaymentStart{
		Provider:       "razorpay",
		KeyID:          s.razorpay.KeyID,
		GatewayOrderID: order.GatewayOrderID,
		Amount:         amount,
		Currency:       "INR",
		Name:           "MMS Electronics",
		TestMode:       s.razorpay.TestMode(),
	}, nil
}

func paymentClosed(order store.Order) bool {
	return order.Status == "cancelled" || order.PaymentStatus == "paid" ||
		order.PaymentStatus == "refunded" || order.PaymentStatus == "partially_refunded"
}

// paymentConfig tells the storefront which online payment options are available.
func (s *Server) paymentConfig(w http.ResponseWriter, r *http.Request) {
	razorpay := map[string]any{"enabled": s.razorpay.Enabled()}
	if s.razorpay.Enabled() {
		razorpay["keyId"] = s.razorpay.KeyID
		razorpay["testMode"] = s.razorpay.TestMode()
	}
	writeJSON(w, http.StatusOK, map[string]any{"razorpay": razorpay, "payOnDelivery": payOnDeliveryEnabled()})
}

type razorpayVerifyInput struct {
	OrderID           int64  `json:"orderId"`
	RazorpayOrderID   string `json:"razorpayOrderId"`
	RazorpayPaymentID string `json:"razorpayPaymentId"`
	RazorpaySignature string `json:"razorpaySignature"`
}

// verifyRazorpayPayment is called by the browser after Razorpay Checkout succeeds.
func (s *Server) verifyRazorpayPayment(w http.ResponseWriter, r *http.Request) {
	if !s.razorpay.Enabled() {
		writeError(w, http.StatusServiceUnavailable, "online payment is not configured")
		return
	}

	var input razorpayVerifyInput
	if !decodeJSON(w, r, &input, "invalid payment verification json") {
		return
	}
	input.RazorpayOrderID = strings.TrimSpace(input.RazorpayOrderID)
	input.RazorpayPaymentID = strings.TrimSpace(input.RazorpayPaymentID)
	input.RazorpaySignature = strings.TrimSpace(input.RazorpaySignature)
	if input.OrderID <= 0 || input.RazorpayOrderID == "" || input.RazorpayPaymentID == "" || input.RazorpaySignature == "" {
		writeError(w, http.StatusBadRequest, "orderId, razorpayOrderId, razorpayPaymentId and razorpaySignature are required")
		return
	}
	if !s.razorpay.VerifyPaymentSignature(input.RazorpayOrderID, input.RazorpayPaymentID, input.RazorpaySignature) {
		writeError(w, http.StatusBadRequest, "payment signature is invalid")
		return
	}

	if order, ok := s.reconcileCapturedPayment(w, r, input.OrderID, input.RazorpayOrderID, input.RazorpayPaymentID); ok {
		writeJSON(w, http.StatusOK, map[string]any{"id": order.ID, "paymentStatus": order.PaymentStatus})
	}
}

func (s *Server) reconcilePayment(w http.ResponseWriter, r *http.Request) {
	id, ok := readPathID(w, r)
	if !ok {
		return
	}
	if !s.razorpay.Enabled() {
		writeError(w, http.StatusServiceUnavailable, "online payment is not configured")
		return
	}
	var input struct {
		PaymentID string `json:"paymentId"`
	}
	if !decodeJSON(w, r, &input, "invalid payment reconciliation request") {
		return
	}
	if order, ok := s.reconcileCapturedPayment(w, r, id, "", strings.TrimSpace(input.PaymentID)); ok {
		writeJSON(w, http.StatusOK, order)
	}
}

func (s *Server) reconcileCapturedPayment(w http.ResponseWriter, r *http.Request, orderID int64, gatewayOrderID, paymentID string) (store.Order, bool) {
	if !strings.HasPrefix(paymentID, "pay_") || strings.ContainsAny(paymentID, "/\\?#") || len(paymentID) > 100 {
		writeError(w, http.StatusBadRequest, "enter a Razorpay payment ID")
		return store.Order{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	payment, err := s.razorpay.FetchPayment(ctx, paymentID)
	if err != nil {
		log.Printf("razorpay: could not look up payment for order %d: %v", orderID, err)
		writeError(w, http.StatusBadGateway, "could not check payment with Razorpay; retry shortly")
		return store.Order{}, false
	}
	if payment.ID != paymentID || payment.OrderID == "" || (gatewayOrderID != "" && payment.OrderID != gatewayOrderID) {
		writeError(w, http.StatusBadRequest, "payment does not belong to this order")
		return store.Order{}, false
	}
	if payment.Status != "captured" {
		writeError(w, http.StatusConflict, "Razorpay has not confirmed capture; check the payment again shortly")
		return store.Order{}, false
	}
	order, err := s.store.RecordGatewayPayment(ctx, gatewayPayment(payment, orderID, "paid"))
	if errors.Is(err, store.ErrPaymentMismatch) || errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusBadRequest, "payment does not match the stored order, amount, currency or recorded transaction")
		return store.Order{}, false
	}
	if err != nil {
		writeStoreError(w, err, "could not record the payment")
		return store.Order{}, false
	}
	return order, true
}

func gatewayPayment(payment payments.PaymentEntity, orderID int64, outcome string) store.GatewayPayment {
	return store.GatewayPayment{Provider: "razorpay", GatewayOrderID: payment.OrderID, PaymentID: payment.ID,
		StoreOrderID: orderID, AmountPaise: payment.Amount, Currency: payment.Currency, Status: outcome}
}

// razorpayWebhook records payments and refunds reported by Razorpay's servers. Configure it in
// the Razorpay dashboard (Settings > Webhooks) for payment.captured, payment.failed, order.paid,
// refund.created, refund.processed and refund.failed.
func (s *Server) razorpayWebhook(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	if s.razorpay == nil || s.razorpay.WebhookSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "razorpay webhook secret is not configured")
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
			return
		}
		writeError(w, http.StatusBadRequest, "could not read webhook body")
		return
	}
	if !s.razorpay.VerifyWebhookSignature(body, r.Header.Get("X-Razorpay-Signature")) {
		writeError(w, http.StatusUnauthorized, "webhook signature is invalid")
		return
	}

	var event payments.WebhookEvent
	if err := json.Unmarshal(body, &event); err != nil {
		writeError(w, http.StatusBadRequest, "invalid webhook json")
		return
	}

	eventID := strings.TrimSpace(r.Header.Get("X-Razorpay-Event-Id"))
	if eventID == "" {
		eventID = fmt.Sprintf("razorpay-body:%x", sha256.Sum256(body))
	}
	seen, err := s.store.PaymentEventSeen(r.Context(), eventID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not check webhook event")
		return
	}
	if seen {
		writeJSON(w, http.StatusOK, map[string]string{"status": "duplicate"})
		return
	}

	outcome := event.Outcome()
	gatewayOrderID := event.GatewayOrderID()
	var orderID *int64
	if event.IsRefund() {
		orderID, err = s.recordRefundEvent(r.Context(), event)
		if err != nil {
			log.Printf("razorpay webhook: refund %s: %v", event.Payload.Refund.Entity.ID, err)
			// Returning 5xx makes Razorpay retry later.
			writeError(w, http.StatusInternalServerError, "could not record the refund")
			return
		}
	} else if outcome != "" {
		payment := event.Payload.Payment.Entity
		wantedStatus := "failed"
		if outcome == "paid" {
			wantedStatus = "captured"
		}
		if payment.ID == "" || payment.OrderID == "" || payment.Status != wantedStatus ||
			(event.Payload.Order.Entity.ID != "" && event.Payload.Order.Entity.ID != payment.OrderID) {
			log.Printf("razorpay webhook %s: incomplete or inconsistent %s event for gateway order %s", eventID, event.Event, gatewayOrderID)
			writeError(w, http.StatusUnprocessableEntity, "event does not contain matching payment details")
			return
		}
		order, err := s.store.RecordGatewayPayment(r.Context(), gatewayPayment(payment, 0, outcome))
		if errors.Is(err, store.ErrNotFound) {
			lookupCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			receipt, lookupErr := s.razorpay.FetchOrderReceipt(lookupCtx, payment.OrderID)
			cancel()
			if lookupErr == nil && !strings.HasPrefix(receipt, storeReceiptPrefix) {
				// On a shared Razorpay account an order can belong to a different integration.
				writeJSON(w, http.StatusOK, map[string]string{"status": "ignored"})
				return
			}
		}
		if err != nil {
			log.Printf("razorpay webhook %s: payment %s for gateway order %s: %v", eventID, payment.ID, payment.OrderID, err)
			if errors.Is(err, store.ErrPaymentMismatch) {
				writeError(w, http.StatusUnprocessableEntity, "payment needs reconciliation")
			} else {
				// An event may arrive while a gateway order is being linked. Let Razorpay retry.
				writeError(w, http.StatusInternalServerError, "could not record the payment")
			}
			return
		}
		orderID = &order.ID
	}

	if err := s.store.RecordPaymentEvent(r.Context(), eventID, "razorpay", event.Event, orderID); err != nil {
		log.Printf("razorpay webhook: could not record event %s: %v", eventID, err)
		writeError(w, http.StatusInternalServerError, "could not record webhook receipt; retry delivery")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
