package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mms-backend-api/internal/payments"
	"mms-backend-api/internal/store"
)

// Refund state on the fake store.
type fakeRefunds struct {
	startIn      store.RefundInput
	startErr     error
	started      store.Refund
	finished     []store.RefundResult
	gateway      []store.GatewayRefund
	gatewayErr   error
	listed       []store.Refund
	refundsCalls int
}

func (f *fakeStore) refundState() *fakeRefunds {
	if f.refunds == nil {
		f.refunds = &fakeRefunds{}
	}
	return f.refunds
}

func (f *fakeStore) StartRefund(_ context.Context, orderID int64, input store.RefundInput) (store.Refund, error) {
	state := f.refundState()
	state.startIn = input
	if state.startErr != nil {
		return store.Refund{}, state.startErr
	}
	state.started.OrderID = orderID
	refund := state.started
	refund.Status = store.RefundRequested
	if input.Amount > 0 {
		refund.Amount = input.Amount
	}
	return refund, nil
}

func (f *fakeStore) FinishRefund(_ context.Context, refundID int64, result store.RefundResult) (store.Order, store.Refund, error) {
	state := f.refundState()
	state.finished = append(state.finished, result)
	refund := state.started
	refund.ID = refundID
	refund.Status = result.Status
	refund.GatewayRefundID = result.GatewayRefundID
	refund.FailureReason = result.FailureReason
	return store.Order{ID: refund.OrderID, PaymentStatus: "partially_refunded"}, refund, nil
}

func (f *fakeStore) RecordGatewayRefund(_ context.Context, refund store.GatewayRefund) (store.Order, error) {
	state := f.refundState()
	state.gateway = append(state.gateway, refund)
	if state.gatewayErr != nil {
		return store.Order{}, state.gatewayErr
	}
	return store.Order{ID: 11}, nil
}

func (f *fakeStore) OrderRefunds(context.Context, int64) ([]store.Refund, error) {
	state := f.refundState()
	state.refundsCalls++
	return state.listed, nil
}

// fakeRazorpayRefunds stands in for POST /v1/payments/{id}/refund.
func fakeRazorpayRefunds(t *testing.T, handler func(paymentID string, request payments.RefundRequest) (int, string)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "rzp_test_key" || pass != "key-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/v1/payments/") || !strings.HasSuffix(r.URL.Path, "/refund") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		paymentID := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/payments/"), "/refund")
		var request payments.RefundRequest
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &request)
		status, body := handler(paymentID, request)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestRefundAcceptedByRazorpay(t *testing.T) {
	clearAdminEnv(t)
	var gotPayment string
	var gotRequest payments.RefundRequest
	gateway := fakeRazorpayRefunds(t, func(paymentID string, request payments.RefundRequest) (int, string) {
		gotPayment, gotRequest = paymentID, request
		return http.StatusOK, `{"id":"rfnd_1","amount":150000,"status":"processed"}`
	})
	enableRazorpay(t, gateway.URL)
	fake := &fakeStore{refunds: &fakeRefunds{started: store.Refund{ID: 5, PaymentID: "pay_42", Amount: 1500, Provider: "razorpay"}}}
	server := NewServer(fake)

	response := serve(server, http.MethodPost, "/api/admin/orders/9/refunds", `{"amount":1500,"reason":"  Returned unopened  "}`, adminSession(fake))
	if response.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", response.Code, response.Body.String())
	}
	if gotPayment != "pay_42" || gotRequest.Amount != 150000 || gotRequest.Speed != "normal" ||
		gotRequest.Notes["mms_refund_id"] != "5" || gotRequest.Notes["mms_order_id"] != "9" || gotRequest.Receipt != "mms-refund-5" {
		t.Fatalf("razorpay refund request = %s %+v", gotPayment, gotRequest)
	}
	if fake.refunds.startIn.Reason != "Returned unopened" || fake.refunds.startIn.RequestedBy == "" {
		t.Fatalf("refund input = %+v", fake.refunds.startIn)
	}
	if len(fake.refunds.finished) != 1 || fake.refunds.finished[0].GatewayRefundID != "rfnd_1" || fake.refunds.finished[0].Status != "processed" {
		t.Fatalf("finish = %+v", fake.refunds.finished)
	}
	var body struct {
		Order  store.Order  `json:"order"`
		Refund store.Refund `json:"refund"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Refund.GatewayRefundID != "rfnd_1" || body.Order.ID != 9 {
		t.Fatalf("response = %s (%v)", response.Body.String(), err)
	}
}

func TestRefundRejectedByRazorpayIsRecordedAsFailed(t *testing.T) {
	clearAdminEnv(t)
	gateway := fakeRazorpayRefunds(t, func(string, payments.RefundRequest) (int, string) {
		return http.StatusBadRequest, `{"error":{"code":"BAD_REQUEST_ERROR","description":"The refund amount provided is greater than amount captured"}}`
	})
	enableRazorpay(t, gateway.URL)
	fake := &fakeStore{refunds: &fakeRefunds{started: store.Refund{ID: 6, PaymentID: "pay_42", Amount: 99}}}
	server := NewServer(fake)

	response := serve(server, http.MethodPost, "/api/admin/orders/9/refunds", `{}`, adminSession(fake))
	if response.Code != http.StatusBadGateway || !strings.Contains(response.Body.String(), "greater than amount captured") {
		t.Fatalf("expected 502 with Razorpay's reason, got %d: %s", response.Code, response.Body.String())
	}
	if len(fake.refunds.finished) != 1 || fake.refunds.finished[0].Status != store.RefundFailed ||
		!strings.Contains(fake.refunds.finished[0].FailureReason, "greater than amount captured") {
		t.Fatalf("finish = %+v", fake.refunds.finished)
	}
}

func TestRefundWithUnknownOutcomeIsLeftForTheWebhook(t *testing.T) {
	clearAdminEnv(t)
	gateway := fakeRazorpayRefunds(t, func(string, payments.RefundRequest) (int, string) {
		return http.StatusBadGateway, `upstream timeout`
	})
	enableRazorpay(t, gateway.URL)
	fake := &fakeStore{refunds: &fakeRefunds{started: store.Refund{ID: 7, PaymentID: "pay_42", Amount: 99}}}
	server := NewServer(fake)

	response := serve(server, http.MethodPost, "/api/admin/orders/9/refunds", `{}`, adminSession(fake))
	if response.Code != http.StatusAccepted || !strings.Contains(response.Body.String(), "webhook") {
		t.Fatalf("expected 202, got %d: %s", response.Code, response.Body.String())
	}
	if len(fake.refunds.finished) != 0 {
		t.Fatalf("an unknown outcome must not be marked failed: %+v", fake.refunds.finished)
	}
}

func TestRefundRulesAndAccess(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{refunds: &fakeRefunds{}}
	server := NewServer(fake)

	// Razorpay off: refunds are manual.
	if got := serve(server, http.MethodPost, "/api/admin/orders/9/refunds", `{}`, adminSession(fake)).Code; got != http.StatusServiceUnavailable {
		t.Fatalf("razorpay off: expected 503, got %d", got)
	}

	enableRazorpay(t, "http://127.0.0.1:1")
	server = NewServer(fake)
	if got := serve(server, http.MethodPost, "/api/admin/orders/9/refunds", `{"amount":-5}`, adminSession(fake)).Code; got != http.StatusBadRequest {
		t.Fatalf("negative amount: expected 400, got %d", got)
	}
	if got := serve(server, http.MethodPost, "/api/admin/orders/9/refunds", `{"amount":5,"extra":1}`, adminSession(fake)).Code; got != http.StatusBadRequest {
		t.Fatalf("unknown field: expected 400, got %d", got)
	}
	fake.refunds.startErr = &store.RefundError{Reason: "only paid orders can be refunded"}
	response := serve(server, http.MethodPost, "/api/admin/orders/9/refunds", `{}`, adminSession(fake))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "only paid orders") {
		t.Fatalf("not refundable: expected 409, got %d %s", response.Code, response.Body.String())
	}
	fake.refunds.startErr = store.ErrNotFound
	if got := serve(server, http.MethodPost, "/api/admin/orders/9/refunds", `{}`, adminSession(fake)).Code; got != http.StatusNotFound {
		t.Fatalf("unknown order: expected 404, got %d", got)
	}

	// Staff can see refunds but only admins can start one (it moves money).
	t.Setenv("STAFF_EMAILS", "staff@example.com")
	fake.sessions = map[string]store.SessionUser{
		"staff-token": {User: store.User{ID: 2, Email: "staff@example.com", Role: "staff"}, SessionProvider: "google"},
	}
	staff := map[string]string{"Authorization": "Bearer staff-token"}
	if got := serve(server, http.MethodGet, "/api/admin/orders/9/refunds", "", staff).Code; got != http.StatusOK {
		t.Fatalf("staff list refunds: expected 200, got %d", got)
	}
	if got := serve(server, http.MethodPost, "/api/admin/orders/9/refunds", `{}`, staff).Code; got != http.StatusForbidden {
		t.Fatalf("staff refund: expected 403, got %d", got)
	}
	if got := serve(server, http.MethodGet, "/api/admin/orders/9/refunds", "", nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("anonymous list refunds: expected 401, got %d", got)
	}
}

func TestRazorpayRefundWebhook(t *testing.T) {
	clearAdminEnv(t)
	enableRazorpay(t, "http://127.0.0.1:1")
	fake := &fakeStore{refunds: &fakeRefunds{}}
	server := NewServer(fake)

	send := func(body string) int {
		return serve(server, http.MethodPost, "/api/payments/razorpay/webhook", body,
			map[string]string{"X-Razorpay-Signature": payments.Sign([]byte(body), "webhook-secret")}).Code
	}

	processed := `{"event":"refund.processed","payload":{"refund":{"entity":{"id":"rfnd_9","payment_id":"pay_42","amount":50000,"status":"processed","notes":{"mms_refund_id":"5"}}},"payment":{"entity":{"id":"pay_42","order_id":"order_X"}}}}`
	if got := send(processed); got != http.StatusOK {
		t.Fatalf("refund webhook: expected 200, got %d", got)
	}
	got := fake.refunds.gateway
	if len(got) != 1 || got[0].GatewayRefundID != "rfnd_9" || got[0].PaymentID != "pay_42" || got[0].Status != "processed" ||
		got[0].AmountPaise != 50000 || got[0].MMSRefundID != 5 {
		t.Fatalf("recorded refund = %+v", got)
	}
	if len(fake.payments) != 0 {
		t.Fatalf("a refund event must not be treated as a payment: %+v", fake.payments)
	}

	// Razorpay sends "notes": [] when a refund has no notes (dashboard refunds).
	dashboard := `{"event":"refund.failed","payload":{"refund":{"entity":{"id":"rfnd_10","payment_id":"pay_42","amount":100,"status":"failed","notes":[]}}}}`
	if code := send(dashboard); code != http.StatusOK || fake.refunds.gateway[1].Status != "failed" || fake.refunds.gateway[1].MMSRefundID != 0 {
		t.Fatalf("dashboard refund webhook: %d %+v", code, fake.refunds.gateway)
	}

	fake.refunds.gatewayErr = store.ErrNotFound
	if code := send(strings.Replace(processed, "rfnd_9", "rfnd_11", 1)); code != http.StatusOK {
		t.Fatalf("foreign refund: expected 200, got %d", code)
	}
	fake.refunds.gatewayErr = errors.New("db down")
	if code := send(strings.Replace(processed, "rfnd_9", "rfnd_12", 1)); code != http.StatusInternalServerError {
		t.Fatalf("store failure: expected 500, got %d", code)
	}
}

func TestCreateRefundTimesOutWithoutHanging(t *testing.T) {
	clearAdminEnv(t)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
	}))
	t.Cleanup(gateway.Close)
	client := &payments.Razorpay{KeyID: "rzp_test_key", KeySecret: "key-secret", BaseURL: gateway.URL, HTTP: &http.Client{Timeout: 50 * time.Millisecond}}
	_, err := client.CreateRefund(context.Background(), "pay_1", payments.RefundRequest{Amount: 100})
	var rejected *payments.RefundRejectedError
	if err == nil || errors.As(err, &rejected) {
		t.Fatalf("timeout must be an unknown outcome, got %v", err)
	}
}
