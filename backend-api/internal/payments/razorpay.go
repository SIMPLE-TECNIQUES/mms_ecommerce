// Package payments integrates online payment gateways. Razorpay is the only provider for now.
//
// Flow (Razorpay Standard Checkout):
//  1. POST /api/orders with paymentMethod "razorpay": the API reserves stock, creates the store
//     order, then creates a Razorpay order for the same amount (in paise) and returns its id.
//  2. The browser opens Razorpay Checkout with that order id. Razorpay collects the payment.
//  3. The browser posts razorpay_order_id, razorpay_payment_id and razorpay_signature to
//     POST /api/payments/razorpay/verify. The API checks the HMAC signature with the key secret
//     and fetches the payment to confirm capture before recording it.
//  4. Razorpay also calls POST /api/payments/razorpay/webhook (signed with the webhook secret),
//     so the payment is recorded even if the customer closes the browser before step 3.
//
// Refunds: Admin calls POST /api/admin/orders/{id}/refunds, the API calls Razorpay's refund API
// for the order's payment, and refund.created / refund.processed / refund.failed webhooks keep
// the refund status current (including refunds made directly in the Razorpay dashboard).
//
// The key secret and webhook secret never leave the server. Only the key id is sent to browsers.
package payments

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const defaultRazorpayAPI = "https://api.razorpay.com"

// Razorpay holds the merchant credentials from the environment:
//
//	RAZORPAY_KEY_ID          rzp_test_... or rzp_live_... (public, sent to the browser)
//	RAZORPAY_KEY_SECRET      server only
//	RAZORPAY_WEBHOOK_SECRET  server only; the secret entered when creating the webhook in the
//	                         Razorpay dashboard (different from the key secret)
type Razorpay struct {
	KeyID         string
	KeySecret     string
	WebhookSecret string
	// BaseURL is the Razorpay API origin; tests point it at a fake server.
	BaseURL string
	HTTP    *http.Client
}

// RazorpayFromEnv reads the Razorpay settings. The result is disabled when keys are missing.
func RazorpayFromEnv() *Razorpay {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("RAZORPAY_API_BASE")), "/")
	if base == "" {
		base = defaultRazorpayAPI
	}
	return &Razorpay{
		KeyID:         strings.TrimSpace(os.Getenv("RAZORPAY_KEY_ID")),
		KeySecret:     strings.TrimSpace(os.Getenv("RAZORPAY_KEY_SECRET")),
		WebhookSecret: strings.TrimSpace(os.Getenv("RAZORPAY_WEBHOOK_SECRET")),
		BaseURL:       base,
		HTTP:          &http.Client{Timeout: 15 * time.Second},
	}
}

// Enabled reports whether online checkout can be offered.
func (r *Razorpay) Enabled() bool {
	return r != nil && r.KeyID != "" && r.KeySecret != ""
}

// TestMode reports whether test keys are configured (no real money moves).
func (r *Razorpay) TestMode() bool {
	return r != nil && strings.HasPrefix(r.KeyID, "rzp_test_")
}

// CreateOrderRequest is the Razorpay Orders API payload. Amount is in paise.
type CreateOrderRequest struct {
	Amount   int64             `json:"amount"`
	Currency string            `json:"currency"`
	Receipt  string            `json:"receipt"`
	Notes    map[string]string `json:"notes,omitempty"`
}

type createOrderResponse struct {
	ID       string `json:"id"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Receipt  string `json:"receipt"`
	Error    *struct {
		Description string `json:"description"`
	} `json:"error"`
}

// CreateOrder creates a Razorpay order and returns its id (order_...).
func (r *Razorpay) CreateOrder(ctx context.Context, request CreateOrderRequest) (string, error) {
	if !r.Enabled() {
		return "", errors.New("razorpay is not configured")
	}
	if request.Amount <= 0 {
		return "", errors.New("razorpay amount must be greater than zero")
	}
	if request.Currency == "" {
		request.Currency = "INR"
	}

	body, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.BaseURL+"/v1/orders", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(r.KeyID, r.KeySecret)
	req.Header.Set("Content-Type", "application/json")

	client := r.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("razorpay create order: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var parsed createOrderResponse
	_ = json.Unmarshal(raw, &parsed)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := resp.Status
		if parsed.Error != nil && parsed.Error.Description != "" {
			message = parsed.Error.Description
		}
		return "", fmt.Errorf("razorpay create order failed: %s", message)
	}
	return parsed.match(request)
}

func (order createOrderResponse) match(request CreateOrderRequest) (string, error) {
	if order.ID == "" || order.Amount != request.Amount || order.Currency != request.Currency || order.Receipt != request.Receipt {
		return "", errors.New("razorpay order does not match the requested receipt, amount and currency")
	}
	return order.ID, nil
}

// FindOrderByReceipt recovers an order after a duplicate or uncertain create response.
func (r *Razorpay) FindOrderByReceipt(ctx context.Context, request CreateOrderRequest) (string, error) {
	var collection struct {
		Items []createOrderResponse `json:"items"`
	}
	if err := r.get(ctx, "/v1/orders?receipt="+url.QueryEscape(request.Receipt), &collection); err != nil {
		return "", err
	}
	var id string
	for _, order := range collection.Items {
		if order.Receipt != request.Receipt {
			continue
		}
		if id != "" {
			return "", errors.New("razorpay returned multiple orders for the same receipt")
		}
		var err error
		id, err = order.match(request)
		if err != nil {
			return "", err
		}
	}
	return id, nil
}

type PaymentEntity struct {
	ID       string `json:"id"`
	OrderID  string `json:"order_id"`
	Status   string `json:"status"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

func (r *Razorpay) FetchPayment(ctx context.Context, id string) (PaymentEntity, error) {
	var payment PaymentEntity
	err := r.get(ctx, "/v1/payments/"+url.PathEscape(id), &payment)
	return payment, err
}

// FetchOrderReceipt identifies unlinked webhook events from a shared Razorpay account.
func (r *Razorpay) FetchOrderReceipt(ctx context.Context, id string) (string, error) {
	var order createOrderResponse
	if err := r.get(ctx, "/v1/orders/"+url.PathEscape(id), &order); err != nil {
		return "", err
	}
	if order.ID != id {
		return "", errors.New("razorpay returned a different order")
	}
	return order.Receipt, nil
}

func (r *Razorpay) get(ctx context.Context, path string, result any) error {
	if !r.Enabled() {
		return errors.New("razorpay is not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.BaseURL+path, nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(r.KeyID, r.KeySecret)
	client := r.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("razorpay lookup returned HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result)
}

// VerifyPaymentSignature checks the signature Razorpay Checkout returns to the browser:
// hex(HMAC_SHA256(order_id + "|" + payment_id, key_secret)).
func (r *Razorpay) VerifyPaymentSignature(gatewayOrderID, paymentID, signature string) bool {
	if !r.Enabled() || gatewayOrderID == "" || paymentID == "" || signature == "" {
		return false
	}
	return validHMAC([]byte(gatewayOrderID+"|"+paymentID), r.KeySecret, signature)
}

// VerifyWebhookSignature checks the X-Razorpay-Signature header against the raw request body.
func (r *Razorpay) VerifyWebhookSignature(body []byte, signature string) bool {
	if r == nil || r.WebhookSecret == "" || signature == "" {
		return false
	}
	return validHMAC(body, r.WebhookSecret, signature)
}

// Sign returns hex(HMAC_SHA256(message, secret)). Exported for tests and tooling.
func Sign(message []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(message)
	return hex.EncodeToString(mac.Sum(nil))
}

func validHMAC(message []byte, secret, signature string) bool {
	expected := Sign(message, secret)
	return hmac.Equal([]byte(expected), []byte(strings.ToLower(strings.TrimSpace(signature))))
}

// RefundRequest is the Razorpay refund payload. Amount is in paise.
type RefundRequest struct {
	Amount  int64             `json:"amount"`
	Speed   string            `json:"speed,omitempty"`
	Receipt string            `json:"receipt,omitempty"`
	Notes   map[string]string `json:"notes,omitempty"`
}

// RefundResponse is the part of Razorpay's refund entity the store uses.
type RefundResponse struct {
	ID     string `json:"id"`
	Amount int64  `json:"amount"`
	// Status is pending, processed or failed.
	Status string `json:"status"`
}

// RefundRejectedError means Razorpay answered and refused the refund (for example the amount is
// more than what was captured). No refund exists, so it is safe to mark the attempt failed.
type RefundRejectedError struct{ Description string }

func (e *RefundRejectedError) Error() string { return "razorpay refused the refund: " + e.Description }

// CreateRefund refunds (part of) a captured payment: POST /v1/payments/{id}/refund.
//
// A *RefundRejectedError means Razorpay refused it. Any other error (timeout, 5xx) means the
// outcome is unknown: Razorpay may still have created the refund, and its refund webhook will
// report it. Callers must not retry blindly in that case.
func (r *Razorpay) CreateRefund(ctx context.Context, paymentID string, request RefundRequest) (RefundResponse, error) {
	if !r.Enabled() {
		return RefundResponse{}, errors.New("razorpay is not configured")
	}
	if paymentID == "" {
		return RefundResponse{}, errors.New("razorpay payment id is required")
	}
	if request.Amount <= 0 {
		return RefundResponse{}, errors.New("razorpay refund amount must be greater than zero")
	}
	if request.Speed == "" {
		request.Speed = "normal"
	}

	body, err := json.Marshal(request)
	if err != nil {
		return RefundResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		r.BaseURL+"/v1/payments/"+url.PathEscape(paymentID)+"/refund", bytes.NewReader(body))
	if err != nil {
		return RefundResponse{}, err
	}
	req.SetBasicAuth(r.KeyID, r.KeySecret)
	req.Header.Set("Content-Type", "application/json")

	client := r.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return RefundResponse{}, fmt.Errorf("razorpay create refund: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return RefundResponse{}, err
	}
	var parsed struct {
		RefundResponse
		Error *struct {
			Description string `json:"description"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &parsed)
	if resp.StatusCode >= 400 && resp.StatusCode < 500 {
		message := resp.Status
		if parsed.Error != nil && parsed.Error.Description != "" {
			message = parsed.Error.Description
		}
		return RefundResponse{}, &RefundRejectedError{Description: message}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return RefundResponse{}, fmt.Errorf("razorpay create refund: unexpected %s", resp.Status)
	}
	if parsed.ID == "" {
		return RefundResponse{}, errors.New("razorpay create refund returned no refund id")
	}
	if parsed.Status == "" {
		parsed.Status = "pending"
	}
	return parsed.RefundResponse, nil
}

// WebhookEvent is the subset of a Razorpay webhook body the store uses.
type WebhookEvent struct {
	Event   string `json:"event"`
	Payload struct {
		Refund struct {
			Entity struct {
				ID        string `json:"id"`
				PaymentID string `json:"payment_id"`
				Amount    int64  `json:"amount"`
				Status    string `json:"status"`
				// Notes is an object, or [] when empty, so it is decoded lazily.
				Notes json.RawMessage `json:"notes"`
			} `json:"entity"`
		} `json:"refund"`
		Payment struct {
			Entity PaymentEntity `json:"entity"`
		} `json:"payment"`
		Order struct {
			Entity struct {
				ID string `json:"id"`
			} `json:"entity"`
		} `json:"order"`
	} `json:"payload"`
}

// Outcome maps a webhook event to a store payment status ("paid", "failed" or "" to ignore).
func (e WebhookEvent) Outcome() string {
	switch e.Event {
	case "payment.captured", "order.paid":
		return "paid"
	case "payment.failed":
		return "failed"
	default:
		return ""
	}
}

// IsRefund reports whether the event is about a refund.
func (e WebhookEvent) IsRefund() bool {
	return strings.HasPrefix(e.Event, "refund.")
}

// RefundStatus maps a refund event to a store refund status ("" to ignore).
func (e WebhookEvent) RefundStatus() string {
	switch e.Event {
	case "refund.processed":
		return "processed"
	case "refund.failed":
		return "failed"
	case "refund.created":
		return "pending"
	default:
		return ""
	}
}

// RefundNote returns a note set when the refund was created (e.g. mms_refund_id).
func (e WebhookEvent) RefundNote(key string) string {
	var notes map[string]any
	if err := json.Unmarshal(e.Payload.Refund.Entity.Notes, &notes); err != nil {
		return ""
	}
	value, _ := notes[key].(string)
	return value
}

// GatewayOrderID returns the Razorpay order id the event belongs to.
func (e WebhookEvent) GatewayOrderID() string {
	if id := e.Payload.Payment.Entity.OrderID; id != "" {
		return id
	}
	return e.Payload.Order.Entity.ID
}
