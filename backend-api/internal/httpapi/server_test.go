package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"mms-backend-api/internal/store"
)

type fakeStore struct {
	checkoutProfile      *store.CheckoutDetails
	checkoutProfileUser  int64
	createOrderErr       error
	paymentDetailsIn     store.PaymentDetailsInput
	fulfillmentDetailsIn store.FulfillmentInput
	orderStatusErr       error
	createProductErr     error
	sessions             map[string]store.SessionUser
	loginIn              store.LoginInput
	deletedSession       string

	// Fields used by the customer, cart and payment tests.
	cart            store.Cart
	orderIn         store.OrderInput
	orderOut        store.Order
	serviceIn       store.ServiceRequestInput
	statusUpdates   []string
	gatewayOrderIDs map[int64]string
	payments        []store.GatewayPayment
	paidOrder       store.Order
	recordPayErr    error
	events          map[string]bool
	recordEventErr  error
	products        []store.Product
	customerQuery   string
	refunds         *fakeRefunds
}

func (f *fakeStore) Health(context.Context) error { return nil }

func (f *fakeStore) Categories(context.Context) ([]store.Category, error) { return nil, nil }

func (f *fakeStore) Products(context.Context, string) ([]store.Product, error) {
	return f.products, nil
}

func (f *fakeStore) ProductByID(_ context.Context, id string) (store.Product, error) {
	for _, product := range f.products {
		if product.ID == id {
			return product, nil
		}
	}
	return store.Product{}, store.ErrNotFound
}

func (f *fakeStore) CreateProduct(context.Context, store.ProductInput) (store.Product, error) {
	return store.Product{}, f.createProductErr
}

func (f *fakeStore) UpdateProduct(context.Context, string, store.ProductInput) (store.Product, error) {
	return store.Product{}, nil
}

func (f *fakeStore) DeleteProduct(context.Context, string) error { return nil }

func (f *fakeStore) MonthlyInventory(context.Context, time.Time, time.Time) (store.MonthlyInventory, error) {
	return store.MonthlyInventory{}, nil
}

func (f *fakeStore) CreateCart(context.Context, store.CartInput) (store.Cart, error) {
	return store.Cart{}, nil
}

func (f *fakeStore) Cart(_ context.Context, id int64) (store.Cart, error) {
	if f.cart.ID == 0 || f.cart.ID != id {
		return store.Cart{}, store.ErrNotFound
	}
	return f.cart, nil
}

func (f *fakeStore) AddCartItem(context.Context, int64, store.CartItemInput) (store.Cart, error) {
	return store.Cart{}, nil
}

func (f *fakeStore) UpdateCartItem(context.Context, int64, string, int) (store.Cart, error) {
	return store.Cart{}, nil
}

func (f *fakeStore) RemoveCartItem(context.Context, int64, string) (store.Cart, error) {
	return store.Cart{}, nil
}

func (f *fakeStore) CreateOrder(_ context.Context, input store.OrderInput) (store.Order, error) {
	f.orderIn = input
	if f.createOrderErr != nil {
		return store.Order{}, f.createOrderErr
	}
	order := f.orderOut
	if order.PaymentMethod == "" {
		order.PaymentMethod = input.PaymentMethod
	}
	return order, nil
}

func (f *fakeStore) CreateServiceRequest(_ context.Context, input store.ServiceRequestInput) (store.ServiceRequest, error) {
	f.serviceIn = input
	return store.ServiceRequest{ID: 1}, nil
}

func (f *fakeStore) Orders(context.Context) ([]store.Order, error) { return []store.Order{}, nil }

func (f *fakeStore) UpdateOrderStatus(_ context.Context, id int64, status string) (store.Order, error) {
	f.statusUpdates = append(f.statusUpdates, status)
	if f.orderStatusErr != nil {
		return store.Order{}, f.orderStatusErr
	}
	return store.Order{ID: id, Status: status}, nil
}

func (f *fakeStore) UpdateOrderPaymentStatus(context.Context, int64, string) (store.Order, error) {
	return store.Order{}, nil
}

func (f *fakeStore) UpdateOrderPaymentDetails(_ context.Context, id int64, input store.PaymentDetailsInput) (store.Order, error) {
	f.paymentDetailsIn = input
	return store.Order{
		ID:               id,
		PaymentProvider:  input.PaymentProvider,
		PaymentReference: input.PaymentReference,
		TransactionID:    input.TransactionID,
		SettlementNotes:  input.SettlementNotes,
	}, nil
}

func (f *fakeStore) UpdateOrderFulfillmentStatus(context.Context, int64, string) (store.Order, error) {
	return store.Order{}, nil
}

func (f *fakeStore) UpdateOrderFulfillmentDetails(_ context.Context, id int64, input store.FulfillmentInput) (store.Order, error) {
	f.fulfillmentDetailsIn = input
	return store.Order{
		ID:               id,
		InvoiceNumber:    input.InvoiceNumber,
		TrackingID:       input.TrackingID,
		SerialNumbers:    input.SerialNumbers,
		AssignedStaff:    input.AssignedStaff,
		FulfillmentNotes: input.FulfillmentNotes,
	}, nil
}

func (f *fakeStore) ServiceRequests(context.Context) ([]store.ServiceRequest, error) {
	return nil, nil
}

func (f *fakeStore) UpdateServiceRequestStatus(context.Context, int64, string) (store.ServiceRequest, error) {
	return store.ServiceRequest{}, nil
}

func (f *fakeStore) Login(_ context.Context, input store.LoginInput) (store.LoginResult, error) {
	f.loginIn = input
	return store.LoginResult{}, nil
}

func (f *fakeStore) SessionUser(_ context.Context, token string) (store.SessionUser, error) {
	session, ok := f.sessions[token]
	if !ok {
		return store.SessionUser{}, store.ErrNotFound
	}
	return session, nil
}

func (f *fakeStore) DeleteSession(_ context.Context, token string) error {
	f.deletedSession = token
	return nil
}

func (f *fakeStore) Users(context.Context) ([]store.User, error) { return []store.User{}, nil }

func (f *fakeStore) CheckoutProfile(_ context.Context, id int64) (*store.CheckoutDetails, error) {
	f.checkoutProfileUser = id
	return f.checkoutProfile, nil
}

func (f *fakeStore) SaveCheckoutProfile(_ context.Context, id int64, profile *store.CheckoutDetails) error {
	f.checkoutProfileUser = id
	f.checkoutProfile = profile
	return nil
}

func (f *fakeStore) UpdateUserRole(_ context.Context, id int64, role string) (store.User, error) {
	return store.User{ID: id, Role: role}, nil
}

// clearAdminEnv makes each test independent of the developer's shell environment.
func clearAdminEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "")
	t.Setenv("GOOGLE_CLIENT_ID", "")
	t.Setenv("ADMIN_TOKEN", "")
	t.Setenv("ADMIN_EMAILS", "")
	t.Setenv("STAFF_EMAILS", "")
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	t.Setenv("RAZORPAY_KEY_ID", "")
	t.Setenv("RAZORPAY_KEY_SECRET", "")
	t.Setenv("RAZORPAY_WEBHOOK_SECRET", "")
	t.Setenv("RAZORPAY_API_BASE", "")
}

func adminSession(fake *fakeStore) map[string]string {
	if fake.sessions == nil {
		fake.sessions = make(map[string]store.SessionUser)
	}
	fake.sessions["test-admin"] = store.SessionUser{
		User: store.User{ID: 1, Email: "owner@example.com", Role: "admin"}, SessionProvider: "google",
	}
	return map[string]string{"Authorization": "Bearer test-admin"}
}

func serve(server *Server, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	var reader *bytes.Buffer
	if body == "" {
		reader = bytes.NewBufferString("")
	} else {
		reader = bytes.NewBufferString(body)
	}
	request := httptest.NewRequest(method, path, reader)
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response := httptest.NewRecorder()
	server.Routes().ServeHTTP(response, request)
	return response
}

func TestAdminTokenProtectsAdminRoutes(t *testing.T) {
	clearAdminEnv(t)
	t.Setenv("ADMIN_TOKEN", "secret-admin-token")
	for _, tc := range []struct {
		name, mode, peer, token string
		want                    int
	}{
		{"production rejects token", "production", "127.0.0.1:1234", "secret-admin-token", 401},
		{"remote peer rejected", "local", "192.0.2.1:1234", "secret-admin-token", 401},
		{"local without token", "local", "127.0.0.1:1234", "", 401},
		{"local with valid token", "local", "127.0.0.1:1234", "secret-admin-token", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_ENV", tc.mode)
			request := httptest.NewRequest(http.MethodGet, "/api/admin/orders", nil)
			request.RemoteAddr = tc.peer
			request.Header.Set("X-Admin-Token", tc.token)
			response := httptest.NewRecorder()
			NewServer(&fakeStore{}).Routes().ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("expected %d, got %d", tc.want, response.Code)
			}
		})
	}
}

func TestCreateOrderInsufficientStockReturnsConflict(t *testing.T) {
	clearAdminEnv(t)
	server := NewServer(&fakeStore{createOrderErr: store.ErrInsufficientStock})
	body := bytes.NewBufferString(orderJSON("pay_later"))
	request := httptest.NewRequest(http.MethodPost, "/api/orders", body)
	response := httptest.NewRecorder()

	server.Routes().ServeHTTP(response, request)

	if response.Code != http.StatusConflict {
		t.Fatalf("expected conflict for insufficient stock, got %d", response.Code)
	}
}

func TestUpdatePaymentDetailsTrimsInput(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{}
	server := NewServer(fake)
	body := bytes.NewBufferString(`{
		"paymentProvider": " Razorpay ",
		"paymentReference": " PAY-1001 ",
		"transactionId": " TXN-1001 ",
		"settlementNotes": " Awaiting settlement "
	}`)
	request := httptest.NewRequest(http.MethodPut, "/api/admin/orders/42/payment-details", body)
	request.Header.Set("Authorization", adminSession(fake)["Authorization"])
	response := httptest.NewRecorder()

	server.Routes().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected ok updating payment details, got %d", response.Code)
	}
	if fake.paymentDetailsIn.PaymentProvider != "Razorpay" {
		t.Fatalf("expected trimmed payment provider, got %q", fake.paymentDetailsIn.PaymentProvider)
	}
	if fake.paymentDetailsIn.TransactionID != "TXN-1001" {
		t.Fatalf("expected trimmed transaction id, got %q", fake.paymentDetailsIn.TransactionID)
	}
}

func TestUpdateFulfillmentDetailsTrimsInput(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{}
	server := NewServer(fake)
	body := bytes.NewBufferString(`{
		"invoiceNumber": " INV-1001 ",
		"trackingId": " SHIP-1001 ",
		"serialNumbers": " SN123, SN124 ",
		"assignedStaff": " Priya ",
		"fulfillmentNotes": " Packed "
	}`)
	request := httptest.NewRequest(http.MethodPut, "/api/admin/orders/42/fulfillment-details", body)
	request.Header.Set("Authorization", adminSession(fake)["Authorization"])
	response := httptest.NewRecorder()

	server.Routes().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("expected ok updating fulfillment details, got %d", response.Code)
	}
	if fake.fulfillmentDetailsIn.InvoiceNumber != "INV-1001" {
		t.Fatalf("expected trimmed invoice number, got %q", fake.fulfillmentDetailsIn.InvoiceNumber)
	}
	if fake.fulfillmentDetailsIn.TrackingID != "SHIP-1001" {
		t.Fatalf("expected trimmed tracking id, got %q", fake.fulfillmentDetailsIn.TrackingID)
	}
}

func TestStaffRolesViaGoogleSession(t *testing.T) {
	clearAdminEnv(t)
	t.Setenv("ADMIN_EMAILS", "owner@example.com")
	fake := &fakeStore{sessions: map[string]store.SessionUser{
		"admin-google": {User: store.User{ID: 1, Role: "admin"}, SessionProvider: "google"},
		"staff-google": {User: store.User{ID: 2, Role: "staff"}, SessionProvider: "google"},
		"admin-local":  {User: store.User{ID: 1, Role: "admin"}, SessionProvider: "local"},
		"customer":     {User: store.User{ID: 3, Role: "customer"}, SessionProvider: "google"},
	}}
	server := NewServer(fake)
	product := `{"id":"x","name":"X","category":"laptops","price":1}`

	cases := []struct {
		name   string
		method string
		path   string
		body   string
		token  string
		want   int
	}{
		{"no credentials", http.MethodGet, "/api/admin/orders", "", "", http.StatusUnauthorized},
		{"unknown session", http.MethodGet, "/api/admin/orders", "", "nope", http.StatusUnauthorized},
		{"staff reads orders", http.MethodGet, "/api/admin/orders", "", "staff-google", http.StatusOK},
		{"guest cannot edit products", http.MethodPost, "/api/admin/products", product, "", http.StatusUnauthorized},
		{"customer cannot edit products", http.MethodPost, "/api/admin/products", product, "customer", http.StatusForbidden},
		{"local cannot edit products", http.MethodPost, "/api/admin/products", product, "admin-local", http.StatusForbidden},
		{"staff cannot edit products", http.MethodPost, "/api/admin/products", product, "staff-google", http.StatusForbidden},
		{"admin edits products", http.MethodPost, "/api/admin/products", product, "admin-google", http.StatusCreated},
		{"local session never counts", http.MethodGet, "/api/admin/orders", "", "admin-local", http.StatusForbidden},
		{"customer forbidden", http.MethodGet, "/api/admin/orders", "", "customer", http.StatusForbidden},
		{"staff cannot manage users", http.MethodGet, "/api/admin/users", "", "staff-google", http.StatusForbidden},
		{"admin manages users", http.MethodPut, "/api/admin/users/3/role", `{"role":"staff"}`, "admin-google", http.StatusOK},
		{"invalid role rejected", http.MethodPut, "/api/admin/users/3/role", `{"role":"owner"}`, "admin-google", http.StatusBadRequest},
	}
	for _, tc := range cases {
		headers := map[string]string{}
		if tc.token != "" {
			headers["Authorization"] = "Bearer " + tc.token
		}
		response := serve(server, tc.method, tc.path, tc.body, headers)
		if response.Code != tc.want {
			t.Errorf("%s: expected %d, got %d (%s)", tc.name, tc.want, response.Code, response.Body.String())
		}
	}
}

func TestAdminRejectsUnauthenticatedRequestsWithoutConfiguration(t *testing.T) {
	clearAdminEnv(t)
	for _, mode := range []string{"", "production", "local"} {
		t.Setenv("APP_ENV", mode)
		server := NewServer(&fakeStore{})
		if response := serve(server, http.MethodGet, "/api/admin/orders", "", nil); response.Code != http.StatusUnauthorized {
			t.Errorf("APP_ENV=%q: expected 401, got %d", mode, response.Code)
		}
	}
}

func TestValidateAdminConfig(t *testing.T) {
	for _, tc := range []struct {
		name, mode, address, googleID, admins, staff, token, wantError string
	}{
		{name: "production default", address: ":8080", wantError: "GOOGLE_CLIENT_ID"},
		{name: "production needs admin", mode: "production", googleID: "client-id", staff: "staff@example.com", wantError: "ADMIN_EMAILS"},
		{name: "production allows named accounts", mode: "production", googleID: "client-id", admins: " owner@example.com ", staff: "staff@example.com"},
		{name: "production rejects shared token", mode: "production", token: "test-secret", wantError: "ADMIN_TOKEN"},
		{name: "local without credentials", mode: "local", address: "127.0.0.1:8080"},
		{name: "local IPv6 token", mode: "local", address: "[::1]:8080", token: "test-secret"},
		{name: "local wildcard binding rejected", mode: "local", address: ":8080", token: "test-secret", wantError: "loopback"},
		{name: "invalid mode", mode: "prodution", wantError: "APP_ENV"},
		{name: "invalid named admin", mode: "production", googleID: "client-id", admins: "owner", wantError: "email addresses"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearAdminEnv(t)
			t.Setenv("APP_ENV", tc.mode)
			t.Setenv("GOOGLE_CLIENT_ID", tc.googleID)
			t.Setenv("ADMIN_EMAILS", tc.admins)
			t.Setenv("STAFF_EMAILS", tc.staff)
			t.Setenv("ADMIN_TOKEN", tc.token)
			err := ValidateAdminConfig(tc.address)
			if tc.wantError == "" {
				if err != nil {
					t.Fatalf("expected valid config, got %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("expected error containing %q, got %v", tc.wantError, err)
			}
		})
	}
}

func TestStatusValuesAreValidated(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{}
	server := NewServer(fake)
	admin := adminSession(fake)

	paths := []string{
		"/api/admin/orders/1/status",
		"/api/admin/orders/1/payment-status",
		"/api/admin/orders/1/fulfillment-status",
		"/api/admin/service-requests/1/status",
	}
	for _, path := range paths {
		response := serve(server, http.MethodPut, path, `{"status":"teleported"}`, admin)
		if response.Code != http.StatusBadRequest {
			t.Errorf("%s: expected 400 for unknown status, got %d", path, response.Code)
		}
	}

	if response := serve(server, http.MethodPut, "/api/admin/orders/1/status", `{"status":"confirmed"}`, admin); response.Code != http.StatusOK {
		t.Fatalf("expected valid status to pass, got %d", response.Code)
	}
}

func TestInvalidTransitionReturnsConflict(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{orderStatusErr: &store.TransitionError{Field: "order status", From: "cancelled", To: "pending"}}
	server := NewServer(fake)

	response := serve(server, http.MethodPut, "/api/admin/orders/1/status", `{"status":"pending"}`, adminSession(fake))
	if response.Code != http.StatusConflict {
		t.Fatalf("expected 409 for blocked transition, got %d", response.Code)
	}
	if !strings.Contains(response.Body.String(), "cannot change") {
		t.Fatalf("expected transition message, got %s", response.Body.String())
	}
}

func TestProductErrorsMapToClientStatuses(t *testing.T) {
	clearAdminEnv(t)
	product := `{"id":"x","name":"X","category":"laptops","price":1}`

	duplicate := &fakeStore{createProductErr: store.ErrConflict}
	if response := serve(NewServer(duplicate), http.MethodPost, "/api/admin/products", product, adminSession(duplicate)); response.Code != http.StatusConflict {
		t.Errorf("duplicate product: expected 409, got %d", response.Code)
	}
	invalid := &fakeStore{createProductErr: store.ErrInvalidReference}
	if response := serve(NewServer(invalid), http.MethodPost, "/api/admin/products", product, adminSession(invalid)); response.Code != http.StatusBadRequest {
		t.Errorf("unknown category: expected 400, got %d", response.Code)
	}
}

func TestCORSAllowsConfiguredOrigins(t *testing.T) {
	clearAdminEnv(t)
	server := NewServer(&fakeStore{})

	for _, origin := range []string{"http://127.0.0.1:4200", "http://localhost:4200"} {
		response := serve(server, http.MethodOptions, "/api/products", "", map[string]string{"Origin": origin})
		if got := response.Header().Get("Access-Control-Allow-Origin"); got != origin {
			t.Errorf("expected %s to be allowed by default, got %q", origin, got)
		}
	}

	response := serve(server, http.MethodOptions, "/api/products", "", map[string]string{"Origin": "https://evil.example"})
	if got := response.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("expected unknown origin to be refused, got %q", got)
	}

	t.Setenv("CORS_ALLOWED_ORIGINS", "https://shop.example.com")
	response = serve(server, http.MethodOptions, "/api/products", "", map[string]string{"Origin": "https://shop.example.com"})
	if got := response.Header().Get("Access-Control-Allow-Origin"); got != "https://shop.example.com" {
		t.Errorf("expected configured origin, got %q", got)
	}
}

func TestLogoutDeletesServerSession(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{}
	response := serve(NewServer(fake), http.MethodPost, "/api/auth/logout", "", map[string]string{"Authorization": "Bearer abc123"})
	if response.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", response.Code)
	}
	if fake.deletedSession != "abc123" {
		t.Fatalf("expected session abc123 to be deleted, got %q", fake.deletedSession)
	}
}

func TestLocalLoginCannotSetRole(t *testing.T) {
	clearAdminEnv(t)
	t.Setenv("ADMIN_EMAILS", "owner@example.com")
	fake := &fakeStore{}
	server := NewServer(fake)

	response := serve(server, http.MethodPost, "/api/auth/login", `{"name":"Owner","email":"owner@example.com","provider":"local"}`, nil)
	if response.Code != http.StatusCreated {
		t.Fatalf("expected local login to succeed, got %d", response.Code)
	}
	if fake.loginIn.Role != "" {
		t.Fatalf("local login must not receive a role, got %q", fake.loginIn.Role)
	}

	response = serve(server, http.MethodPost, "/api/auth/login", `{"name":"Owner","email":"owner@example.com","provider":"local","role":"admin"}`, nil)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("expected a client-supplied role field to be rejected, got %d", response.Code)
	}
}

func TestAPIResponsesAreNoindexAndAdminIsNotCached(t *testing.T) {
	t.Setenv("ADMIN_TOKEN", "")
	t.Setenv("ADMIN_EMAILS", "")
	t.Setenv("STAFF_EMAILS", "")
	server := NewServer(&fakeStore{})

	recorder := httptest.NewRecorder()
	server.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/admin/orders", nil))
	if got := recorder.Header().Get("X-Robots-Tag"); got != "noindex, nofollow" {
		t.Fatalf("X-Robots-Tag = %q", got)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("admin Cache-Control = %q, want no-store", got)
	}
}

func (f *fakeStore) CustomerOrders(_ context.Context, userID int64, email string) ([]store.Order, error) {
	f.customerQuery = email
	return []store.Order{}, nil
}

func (f *fakeStore) CustomerServiceRequests(_ context.Context, userID int64, email string) ([]store.ServiceRequest, error) {
	f.customerQuery = email
	return []store.ServiceRequest{}, nil
}

func (f *fakeStore) SetOrderGatewayOrderID(_ context.Context, orderID int64, provider string, gatewayOrderID string) (store.Order, error) {
	if f.gatewayOrderIDs == nil {
		f.gatewayOrderIDs = map[int64]string{}
	}
	f.gatewayOrderIDs[orderID] = gatewayOrderID
	order := f.orderOut
	order.GatewayOrderID = gatewayOrderID
	order.PaymentProvider = provider
	return order, nil
}

func (f *fakeStore) RecordGatewayPayment(_ context.Context, payment store.GatewayPayment) (store.Order, error) {
	f.payments = append(f.payments, payment)
	if f.recordPayErr != nil {
		return store.Order{}, f.recordPayErr
	}
	return f.paidOrder, nil
}

func (f *fakeStore) PaymentEventSeen(_ context.Context, eventID string) (bool, error) {
	return f.events[eventID], nil
}

func (f *fakeStore) RecordPaymentEvent(_ context.Context, eventID, provider, eventType string, orderID *int64) error {
	if f.recordEventErr != nil {
		return f.recordEventErr
	}
	if f.events == nil {
		f.events = map[string]bool{}
	}
	f.events[eventID] = true
	return nil
}

func TestNamedLocalOwner(t *testing.T) {
	clearAdminEnv(t)
	t.Setenv("APP_ENV", "local")
	t.Setenv("ADMIN_EMAILS", "owner@example.com")
	t.Setenv("ADMIN_TOKEN", "legacy")
	if localAdminToken() != "" {
		t.Fatal("shared access still enabled")
	}
	fake := &fakeStore{}
	headers := adminSession(fake)
	server := NewServer(fake)
	if r := serve(server, http.MethodGet, "/api/admin/orders", "", headers); r.Code != 200 {
		t.Fatal(r.Code)
	}
	t.Setenv("ADMIN_EMAILS", "another@example.com")
	if r := serve(server, http.MethodGet, "/api/admin/orders", "", headers); r.Code != 403 {
		t.Fatal(r.Code)
	}
}
