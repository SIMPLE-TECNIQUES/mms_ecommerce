package httpapi

import (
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

const orderBody = `{
	"customerName": "Customer",
	"customerEmail": "customer@example.com",
	"paymentMethod": "%s",
	"expectedTotal": 100,
	"checkoutDetails": {"mode":"pickup","recipientName":"Customer","phone":"9876543210"},
	"items": [{"productId": "lap-student-pro", "quantity": 1}]
}`

func orderJSON(method string) string {
	return strings.Replace(orderBody, "%s", method, 1)
}

// fakeRazorpay starts a stand-in for the Razorpay Orders API.
func fakeRazorpay(t *testing.T, status int, body string, gotAmount *int64) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "rzp_test_key" || pass != "key-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/v1/payments/pay_1" {
			_, _ = w.Write([]byte(`{"id":"pay_1","order_id":"order_RZP123","amount":4899000,"currency":"INR","status":"captured"}`))
			return
		}
		var payload payments.CreateOrderRequest
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &payload)
		if gotAmount != nil {
			*gotAmount = payload.Amount
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	return server
}

func enableRazorpay(t *testing.T, apiBase string) {
	t.Helper()
	t.Setenv("RAZORPAY_KEY_ID", "rzp_test_key")
	t.Setenv("RAZORPAY_KEY_SECRET", "key-secret")
	t.Setenv("RAZORPAY_WEBHOOK_SECRET", "webhook-secret")
	t.Setenv("RAZORPAY_API_BASE", apiBase)
}

func TestCartNeedsMatchingCartSession(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{cart: store.Cart{ID: 7, SessionID: "browser-session-0123456789", Items: []store.CartItem{}}}
	server := NewServer(fake)

	if got := serve(server, http.MethodGet, "/api/carts/7", "", nil).Code; got != http.StatusNotFound {
		t.Fatalf("cart without session header: expected 404, got %d", got)
	}
	wrong := map[string]string{"X-Cart-Session": "someone-else-0123456789"}
	if got := serve(server, http.MethodGet, "/api/carts/7", "", wrong).Code; got != http.StatusNotFound {
		t.Fatalf("cart with wrong session: expected 404, got %d", got)
	}
	if got := serve(server, http.MethodPost, "/api/carts/7/items", `{"productId":"x","quantity":1}`, wrong).Code; got != http.StatusNotFound {
		t.Fatalf("adding to someone else's cart: expected 404, got %d", got)
	}
	right := map[string]string{"X-Cart-Session": "browser-session-0123456789"}
	if got := serve(server, http.MethodGet, "/api/carts/7", "", right).Code; got != http.StatusOK {
		t.Fatalf("own cart: expected 200, got %d", got)
	}
	if got := serve(server, http.MethodPost, "/api/carts", `{"sessionId":"short"}`, nil).Code; got != http.StatusBadRequest {
		t.Fatalf("short cart session id: expected 400, got %d", got)
	}
}

func TestOrderLinksSignedInCustomerAndPassesIdempotencyKey(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{
		orderOut: store.Order{ID: 9, TotalAmount: 100},
		sessions: map[string]store.SessionUser{
			"customer-token": {User: store.User{ID: 42, Email: "c@example.com", Role: "customer"}, SessionProvider: "google"},
		},
	}
	server := NewServer(fake)

	response := serve(server, http.MethodPost, "/api/orders", orderJSON("pay_later"), map[string]string{
		"Authorization":   "Bearer customer-token",
		"Idempotency-Key": "checkout-abc",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", response.Code, response.Body.String())
	}
	if fake.orderIn.UserID == nil || *fake.orderIn.UserID != 42 {
		t.Fatalf("order was not linked to the signed-in user: %+v", fake.orderIn.UserID)
	}
	if fake.orderIn.CustomerEmail != "c@example.com" {
		t.Fatalf("checkout used an unverified email: %q", fake.orderIn.CustomerEmail)
	}
	if fake.orderIn.IdempotencyKey != "checkout-abc" {
		t.Fatalf("idempotency key not passed, got %q", fake.orderIn.IdempotencyKey)
	}
	if fake.orderIn.ReservationTTL != 48*time.Hour {
		t.Fatalf("expected default 48h reservation, got %s", fake.orderIn.ReservationTTL)
	}

	// A replayed order answers 200 instead of 201.
	fake.orderOut.Replayed = true
	if got := serve(server, http.MethodPost, "/api/orders", orderJSON("pay_later"), nil).Code; got != http.StatusOK {
		t.Fatalf("replayed order: expected 200, got %d", got)
	}
	if fake.orderIn.UserID != nil {
		t.Fatalf("guest order must not carry a user id")
	}

	// The same key with another email is refused.
	fake.createOrderErr = store.ErrConflict
	if got := serve(server, http.MethodPost, "/api/orders", orderJSON("pay_later"), nil).Code; got != http.StatusConflict {
		t.Fatalf("idempotency key reuse: expected 409, got %d", got)
	}
}

func TestReservationTTLFromEnvironment(t *testing.T) {
	t.Setenv("ORDER_RESERVATION_TTL", "6h")
	t.Setenv("ONLINE_PAYMENT_TTL", "")
	if got := reservationTTL("upi"); got != 6*time.Hour {
		t.Fatalf("expected 6h, got %s", got)
	}
	if got := reservationTTL("razorpay"); got != 30*time.Minute {
		t.Fatalf("expected 30m default for online payment, got %s", got)
	}
	t.Setenv("ORDER_RESERVATION_TTL", "0")
	if got := reservationTTL("pay_later"); got != 0 {
		t.Fatalf("expected expiry disabled, got %s", got)
	}
	t.Setenv("ORDER_RESERVATION_TTL", "soon")
	if got := reservationTTL("pay_later"); got != 48*time.Hour {
		t.Fatalf("invalid value should fall back to 48h, got %s", got)
	}
}

func TestServiceRequestLinksSignedInCustomer(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{sessions: map[string]store.SessionUser{
		"customer-token": {User: store.User{ID: 5}, SessionProvider: "google"},
	}}
	server := NewServer(fake)
	body := `{"customerName":"A","customerEmail":"a@example.com","issueSummary":"Printer jam"}`
	if got := serve(server, http.MethodPost, "/api/service-requests", body, map[string]string{"Authorization": "Bearer customer-token"}).Code; got != http.StatusCreated {
		t.Fatalf("expected 201, got %d", got)
	}
	if fake.serviceIn.UserID == nil || *fake.serviceIn.UserID != 5 {
		t.Fatalf("service request not linked to user")
	}
}

func TestCustomerHistoryNeedsGoogleSignIn(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{sessions: map[string]store.SessionUser{
		"local-token":  {User: store.User{ID: 1, Email: "victim@example.com"}, SessionProvider: "local"},
		"google-token": {User: store.User{ID: 2, Email: "owner@example.com"}, SessionProvider: "google"},
	}}
	server := NewServer(fake)

	for _, path := range []string{"/api/me/orders", "/api/me/service-requests"} {
		if got := serve(server, http.MethodGet, path, "", nil).Code; got != http.StatusUnauthorized {
			t.Fatalf("%s without sign-in: expected 401, got %d", path, got)
		}
		if got := serve(server, http.MethodGet, path, "", map[string]string{"Authorization": "Bearer local-token"}).Code; got != http.StatusForbidden {
			t.Fatalf("%s with unverified local login: expected 403, got %d", path, got)
		}
		response := serve(server, http.MethodGet, path, "", map[string]string{"Authorization": "Bearer google-token"})
		if response.Code != http.StatusOK {
			t.Fatalf("%s with Google sign-in: expected 200, got %d", path, response.Code)
		}
		if response.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s must not be cached", path)
		}
		if fake.customerQuery != "owner@example.com" {
			t.Fatalf("history must use the verified session email, got %q", fake.customerQuery)
		}
	}
}

func TestRazorpayRejectedWhenNotConfigured(t *testing.T) {
	clearAdminEnv(t)
	server := NewServer(&fakeStore{orderOut: store.Order{ID: 1}})
	if got := serve(server, http.MethodPost, "/api/orders", orderJSON("razorpay"), nil).Code; got != http.StatusBadRequest {
		t.Fatalf("expected 400 when Razorpay is off, got %d", got)
	}
	response := serve(server, http.MethodGet, "/api/payments/config", "", nil)
	if !strings.Contains(response.Body.String(), `"enabled":false`) {
		t.Fatalf("config should report Razorpay disabled: %s", response.Body.String())
	}
}

func TestRazorpayCheckoutAndVerification(t *testing.T) {
	clearAdminEnv(t)
	var amount int64
	gateway := fakeRazorpay(t, http.StatusOK, `{"id":"order_RZP123","amount":4899000,"currency":"INR","receipt":"mms-order-11","status":"created"}`, &amount)
	enableRazorpay(t, gateway.URL)

	fake := &fakeStore{orderOut: store.Order{ID: 11, TotalAmount: 48990, PaymentStatus: "pending", Status: "pending"}}
	server := NewServer(fake)

	response := serve(server, http.MethodPost, "/api/orders", orderJSON("razorpay"), nil)
	if response.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", response.Code, response.Body.String())
	}
	if amount != 4899000 {
		t.Fatalf("Razorpay amount must be in paise (48990 × 100), got %d", amount)
	}
	if fake.orderIn.ReservationTTL != 30*time.Minute {
		t.Fatalf("online orders should hold stock for 30m by default, got %s", fake.orderIn.ReservationTTL)
	}
	var created struct {
		ID      int64 `json:"id"`
		Payment struct {
			KeyID          string `json:"keyId"`
			GatewayOrderID string `json:"gatewayOrderId"`
			Amount         int64  `json:"amount"`
			TestMode       bool   `json:"testMode"`
		} `json:"payment"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Payment.GatewayOrderID != "order_RZP123" || created.Payment.KeyID != "rzp_test_key" || !created.Payment.TestMode {
		t.Fatalf("unexpected payment start: %+v", created.Payment)
	}
	if strings.Contains(response.Body.String(), "key-secret") {
		t.Fatal("the key secret must never be sent to the browser")
	}

	// Wrong signature is refused and nothing is recorded.
	bad := `{"orderId":11,"razorpayOrderId":"order_RZP123","razorpayPaymentId":"pay_1","razorpaySignature":"deadbeef"}`
	if got := serve(server, http.MethodPost, "/api/payments/razorpay/verify", bad, nil).Code; got != http.StatusBadRequest {
		t.Fatalf("bad signature: expected 400, got %d", got)
	}
	if len(fake.payments) != 0 {
		t.Fatal("a payment with a bad signature must not be recorded")
	}

	// Correct signature marks the order paid.
	fake.paidOrder = store.Order{ID: 11, PaymentStatus: "paid"}
	signature := payments.Sign([]byte("order_RZP123|pay_1"), "key-secret")
	good := `{"orderId":11,"razorpayOrderId":"order_RZP123","razorpayPaymentId":"pay_1","razorpaySignature":"` + signature + `"}`
	if got := serve(server, http.MethodPost, "/api/payments/razorpay/verify", good, nil).Code; got != http.StatusOK {
		t.Fatalf("good signature: expected 200, got %d", got)
	}
	if len(fake.payments) != 1 || fake.payments[0].Status != "paid" || fake.payments[0].PaymentID != "pay_1" {
		t.Fatalf("payment not recorded as paid: %+v", fake.payments)
	}

	// A valid signature for a different store order is refused.
	fake.recordPayErr = store.ErrPaymentMismatch
	if got := serve(server, http.MethodPost, "/api/payments/razorpay/verify", good, nil).Code; got != http.StatusBadRequest {
		t.Fatalf("payment for another order: expected 400, got %d", got)
	}
}

func TestRazorpayGatewayFailureKeepsOrderForRetry(t *testing.T) {
	clearAdminEnv(t)
	gateway := fakeRazorpay(t, http.StatusBadRequest, `{"error":{"description":"Authentication failed"}}`, nil)
	enableRazorpay(t, gateway.URL)

	fake := &fakeStore{orderOut: store.Order{ID: 12, TotalAmount: 1000, Status: "pending", PaymentStatus: "pending"}}
	server := NewServer(fake)

	response := serve(server, http.MethodPost, "/api/orders", orderJSON("razorpay"), nil)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("expected 502, got %d", response.Code)
	}
	if len(fake.statusUpdates) != 0 || !strings.Contains(response.Body.String(), "resume the existing order") {
		t.Fatalf("order should stay available for retry, got %v: %s", fake.statusUpdates, response.Body.String())
	}
}

func TestRazorpayCheckoutRecoversExistingReceipt(t *testing.T) {
	clearAdminEnv(t)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/orders" {
			t.Errorf("unexpected gateway path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"description":"Duplicate request"}}`)
			return
		}
		if r.URL.Query().Get("receipt") != "mms-order-12" {
			t.Errorf("unexpected receipt lookup: %s", r.URL)
		}
		_, _ = io.WriteString(w, `{"items":[{"id":"order_recovered","amount":100000,"currency":"INR","receipt":"mms-order-12"}]}`)
	}))
	defer gateway.Close()
	enableRazorpay(t, gateway.URL)
	fake := &fakeStore{orderOut: store.Order{ID: 12, TotalAmount: 1000, Status: "pending", PaymentStatus: "pending", Replayed: true}}
	response := serve(NewServer(fake), http.MethodPost, "/api/orders", orderJSON("razorpay"), nil)
	if response.Code != http.StatusOK || fake.gatewayOrderIDs[12] != "order_recovered" || len(fake.statusUpdates) != 0 {
		t.Fatalf("gateway order was not recovered: %d %s", response.Code, response.Body.String())
	}
}

func TestRazorpayReconciliationRequiresCapture(t *testing.T) {
	clearAdminEnv(t)
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"id":"pay_wait","order_id":"order_A","amount":10000,"currency":"INR","status":"authorized"}`)
	}))
	defer gateway.Close()
	enableRazorpay(t, gateway.URL)
	fake := &fakeStore{}
	admin := adminSession(fake)
	server := NewServer(fake)
	const path = "/api/admin/orders/11/payment-reconcile"
	const body = `{"paymentId":"pay_wait"}`
	if got := serve(server, http.MethodPost, path, body, nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("anonymous reconciliation returned %d", got)
	}
	if got := serve(server, http.MethodPost, path, body, admin).Code; got != http.StatusConflict || len(fake.payments) != 0 {
		t.Fatalf("authorized payment was recorded or returned %d", got)
	}
}

func TestRazorpayWebhook(t *testing.T) {
	clearAdminEnv(t)
	enableRazorpay(t, "http://127.0.0.1:1")
	fake := &fakeStore{paidOrder: store.Order{ID: 11}}
	server := NewServer(fake)

	body := `{"event":"payment.captured","payload":{"payment":{"entity":{"id":"pay_9","order_id":"order_RZP123","status":"captured","amount":4899000,"currency":"INR"}}}}`
	signed := map[string]string{
		"X-Razorpay-Signature": payments.Sign([]byte(body), "webhook-secret"),
		"X-Razorpay-Event-Id":  "evt_1",
	}

	if got := serve(server, http.MethodPost, "/api/payments/razorpay/webhook", body, map[string]string{"X-Razorpay-Signature": "bad"}).Code; got != http.StatusUnauthorized {
		t.Fatalf("unsigned webhook: expected 401, got %d", got)
	}
	if got := serve(server, http.MethodPost, "/api/payments/razorpay/webhook", body, signed).Code; got != http.StatusOK {
		t.Fatalf("signed webhook: expected 200, got %d", got)
	}
	if len(fake.payments) != 1 || fake.payments[0].GatewayOrderID != "order_RZP123" || fake.payments[0].Status != "paid" {
		t.Fatalf("webhook payment not recorded: %+v", fake.payments)
	}

	// Razorpay retries: the same event id is acknowledged without processing again.
	response := serve(server, http.MethodPost, "/api/payments/razorpay/webhook", body, signed)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "duplicate") || len(fake.payments) != 1 {
		t.Fatalf("duplicate event should be skipped: %d %s (%d payments)", response.Code, response.Body.String(), len(fake.payments))
	}

	// A payment can arrive before the local link is written. Keep the delivery retryable.
	fake.recordPayErr = store.ErrNotFound
	other := strings.Replace(body, "order_RZP123", "order_OTHER", 1)
	if got := serve(server, http.MethodPost, "/api/payments/razorpay/webhook", other, map[string]string{"X-Razorpay-Signature": payments.Sign([]byte(other), "webhook-secret")}).Code; got != http.StatusInternalServerError {
		t.Fatalf("unmatched order event: expected 500, got %d", got)
	}

	// A database failure asks Razorpay to retry.
	fake.recordPayErr = errors.New("db down")
	failed := strings.Replace(body, "pay_9", "pay_10", 1)
	if got := serve(server, http.MethodPost, "/api/payments/razorpay/webhook", failed, map[string]string{"X-Razorpay-Signature": payments.Sign([]byte(failed), "webhook-secret")}).Code; got != http.StatusInternalServerError {
		t.Fatalf("store failure: expected 500, got %d", got)
	}
	fake.recordPayErr = nil
	fake.recordEventErr = errors.New("receipt write failed")
	failedReceipt := map[string]string{"X-Razorpay-Event-Id": "evt_receipt", "X-Razorpay-Signature": payments.Sign([]byte(body), "webhook-secret")}
	if got := serve(server, http.MethodPost, "/api/payments/razorpay/webhook", body, failedReceipt).Code; got != http.StatusInternalServerError || fake.events["evt_receipt"] {
		t.Fatalf("failed receipt write was acknowledged: %d", got)
	}
	fake.recordEventErr = nil
	if got := serve(server, http.MethodPost, "/api/payments/razorpay/webhook", body, failedReceipt).Code; got != http.StatusOK || !fake.events["evt_receipt"] {
		t.Fatalf("retried receipt was not recorded: %d", got)
	}
}

func TestProductImageURLValidation(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{}
	server := NewServer(fake)
	admin := adminSession(fake)
	product := func(image string) string {
		return `{"id":"p1","name":"P","category":"laptops","price":1,"stock":1,"imageUrl":"` + image + `"}`
	}
	for _, bad := range []string{"javascript:alert(1)", "//evil.example/x.jpg", "photo.jpg"} {
		if got := serve(server, http.MethodPost, "/api/admin/products", product(bad), admin).Code; got != http.StatusBadRequest {
			t.Fatalf("image %q: expected 400, got %d", bad, got)
		}
	}
	for _, good := range []string{"", "https://cdn.example.com/p1.jpg", "/assets/products/p1.jpg"} {
		if got := serve(server, http.MethodPost, "/api/admin/products", product(good), admin).Code; got != http.StatusCreated {
			t.Fatalf("image %q: expected 201, got %d", good, got)
		}
	}
}

func TestProductDetailAndSitemap(t *testing.T) {
	clearAdminEnv(t)
	t.Setenv("PUBLIC_SITE_ORIGIN", "https://shop.example.com/")
	fake := &fakeStore{products: []store.Product{
		{ID: "lap-1", Name: "Laptop", ImageURL: "/assets/products/lap-1.jpg"},
		{ID: "cam-1", Name: "Camera"},
	}}
	server := NewServer(fake)

	if got := serve(server, http.MethodGet, "/api/products/lap-1", "", nil).Code; got != http.StatusOK {
		t.Fatalf("product detail: expected 200, got %d", got)
	}
	if got := serve(server, http.MethodGet, "/api/products/missing", "", nil).Code; got != http.StatusNotFound {
		t.Fatalf("unknown product: expected 404, got %d", got)
	}

	response := serve(server, http.MethodGet, "/api/sitemap-products.xml", "", nil)
	body := response.Body.String()
	if response.Code != http.StatusOK || !strings.Contains(response.Header().Get("Content-Type"), "xml") {
		t.Fatalf("sitemap: %d %s", response.Code, response.Header().Get("Content-Type"))
	}
	for _, want := range []string{
		"<loc>https://shop.example.com/products/lap-1</loc>",
		"<image:loc>https://shop.example.com/assets/products/lap-1.jpg</image:loc>",
		"<loc>https://shop.example.com/products/cam-1</loc>",
		`xmlns:image="http://www.google.com/schemas/sitemap-image/1.1"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("sitemap missing %s:\n%s", want, body)
		}
	}
	if response.Header().Get("X-Robots-Tag") != "" {
		t.Fatal("the sitemap must not carry a noindex header")
	}
}
