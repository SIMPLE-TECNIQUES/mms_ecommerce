package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"os"
	"strconv"
	"strings"
	"time"

	"mms-backend-api/internal/payments"
	"mms-backend-api/internal/store"

	"google.golang.org/api/idtoken"
)

type Store interface {
	Health(ctx context.Context) error
	Categories(ctx context.Context) ([]store.Category, error)
	Products(ctx context.Context, category string) ([]store.Product, error)
	ProductByID(ctx context.Context, id string) (store.Product, error)
	CreateProduct(ctx context.Context, input store.ProductInput) (store.Product, error)
	UpdateProduct(ctx context.Context, id string, input store.ProductInput) (store.Product, error)
	DeleteProduct(ctx context.Context, id string) error
	MonthlyInventory(ctx context.Context, start, end time.Time) (store.MonthlyInventory, error)
	CreateCart(ctx context.Context, input store.CartInput) (store.Cart, error)
	Cart(ctx context.Context, id int64) (store.Cart, error)
	AddCartItem(ctx context.Context, cartID int64, input store.CartItemInput) (store.Cart, error)
	UpdateCartItem(ctx context.Context, cartID int64, productID string, quantity int) (store.Cart, error)
	RemoveCartItem(ctx context.Context, cartID int64, productID string) (store.Cart, error)
	CreateOrder(ctx context.Context, input store.OrderInput) (store.Order, error)
	CreateServiceRequest(ctx context.Context, input store.ServiceRequestInput) (store.ServiceRequest, error)
	Orders(ctx context.Context) ([]store.Order, error)
	UpdateOrderStatus(ctx context.Context, id int64, status string) (store.Order, error)
	UpdateOrderPaymentStatus(ctx context.Context, id int64, status string) (store.Order, error)
	UpdateOrderPaymentDetails(ctx context.Context, id int64, input store.PaymentDetailsInput) (store.Order, error)
	UpdateOrderFulfillmentStatus(ctx context.Context, id int64, status string) (store.Order, error)
	UpdateOrderFulfillmentDetails(ctx context.Context, id int64, input store.FulfillmentInput) (store.Order, error)
	ServiceRequests(ctx context.Context) ([]store.ServiceRequest, error)
	UpdateServiceRequestStatus(ctx context.Context, id int64, status string) (store.ServiceRequest, error)
	Login(ctx context.Context, input store.LoginInput) (store.LoginResult, error)
	SessionUser(ctx context.Context, token string) (store.SessionUser, error)
	DeleteSession(ctx context.Context, token string) error
	Users(ctx context.Context) ([]store.User, error)
	CheckoutProfile(ctx context.Context, userID int64) (*store.CheckoutDetails, error)
	SaveCheckoutProfile(ctx context.Context, userID int64, profile *store.CheckoutDetails) error
	UpdateUserRole(ctx context.Context, id int64, role string) (store.User, error)
	CustomerOrders(ctx context.Context, userID int64, verifiedEmail string) ([]store.Order, error)
	CustomerServiceRequests(ctx context.Context, userID int64, verifiedEmail string) ([]store.ServiceRequest, error)
	SetOrderGatewayOrderID(ctx context.Context, orderID int64, provider string, gatewayOrderID string) (store.Order, error)
	RecordGatewayPayment(ctx context.Context, payment store.GatewayPayment) (store.Order, error)
	PaymentEventSeen(ctx context.Context, eventID string) (bool, error)
	RecordPaymentEvent(ctx context.Context, eventID, provider, eventType string, orderID *int64) error
	StartRefund(ctx context.Context, orderID int64, input store.RefundInput) (store.Refund, error)
	FinishRefund(ctx context.Context, refundID int64, result store.RefundResult) (store.Order, store.Refund, error)
	RecordGatewayRefund(ctx context.Context, refund store.GatewayRefund) (store.Order, error)
	OrderRefunds(ctx context.Context, orderID int64) ([]store.Refund, error)
}

type Server struct {
	store           Store
	razorpay        *payments.Razorpay
	localAdminToken string
	icecatEndpoint  string
}

// NewServer builds the API. Razorpay settings are read from the environment (see payments).
func NewServer(store Store) *Server {
	return &Server{store: store, razorpay: payments.RazorpayFromEnv(), localAdminToken: localAdminToken(), icecatEndpoint: "https://live.icecat.biz/api"}
}

// RazorpayEnabled reports whether online checkout is configured (used for the startup log).
func (s *Server) RazorpayEnabled() bool { return s.razorpay.Enabled() }

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("GET /api/auth/me", s.me)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("GET /api/categories", s.categories)
	mux.HandleFunc("GET /api/products", s.products)
	mux.HandleFunc("GET /api/products/{id}", s.product)
	mux.HandleFunc("GET /api/sitemap-products.xml", s.productSitemap)
	mux.HandleFunc("GET /api/me/orders", s.myOrders)
	mux.HandleFunc("GET /api/me/checkout-profile", s.checkoutProfile)
	mux.HandleFunc("PUT /api/me/checkout-profile", s.saveCheckoutProfile)
	mux.HandleFunc("DELETE /api/me/checkout-profile", s.deleteCheckoutProfile)
	mux.HandleFunc("GET /api/me/service-requests", s.myServiceRequests)
	mux.HandleFunc("GET /api/payments/config", s.paymentConfig)
	mux.HandleFunc("POST /api/payments/razorpay/verify", s.verifyRazorpayPayment)
	mux.HandleFunc("POST /api/payments/razorpay/webhook", s.razorpayWebhook)
	mux.HandleFunc("POST /api/admin/products", s.requireRole(adminOnlyRoles, s.createProduct))
	mux.HandleFunc("GET /api/admin/products/lookup", s.requireRole(adminOnlyRoles, s.lookupProduct))
	mux.HandleFunc("GET /api/admin/products/model-search", s.requireRole(adminOnlyRoles, s.searchProductModel))
	mux.HandleFunc("PUT /api/admin/products/{id}", s.requireRole(adminOnlyRoles, s.updateProduct))
	mux.HandleFunc("DELETE /api/admin/products/{id}", s.requireRole(adminOnlyRoles, s.deleteProduct))
	mux.HandleFunc("GET /api/admin/inventory/monthly", s.requireRole(staffRoles, s.monthlyInventory))
	mux.HandleFunc("POST /api/carts", s.createCart)
	mux.HandleFunc("GET /api/carts/{id}", s.cart)
	mux.HandleFunc("POST /api/carts/{id}/items", s.addCartItem)
	mux.HandleFunc("PUT /api/carts/{id}/items/{productID}", s.updateCartItem)
	mux.HandleFunc("DELETE /api/carts/{id}/items/{productID}", s.removeCartItem)
	mux.HandleFunc("POST /api/orders", s.createOrder)
	mux.HandleFunc("POST /api/service-requests", s.createServiceRequest)
	mux.HandleFunc("GET /api/admin/orders", s.requireRole(staffRoles, s.orders))
	mux.HandleFunc("PUT /api/admin/orders/{id}/status", s.requireRole(staffRoles, s.updateOrderStatus))
	mux.HandleFunc("PUT /api/admin/orders/{id}/payment-status", s.requireRole(staffRoles, s.updateOrderPaymentStatus))
	mux.HandleFunc("POST /api/admin/orders/{id}/payment-reconcile", s.requireRole(staffRoles, s.reconcilePayment))
	mux.HandleFunc("PUT /api/admin/orders/{id}/payment-details", s.requireRole(staffRoles, s.updateOrderPaymentDetails))
	mux.HandleFunc("PUT /api/admin/orders/{id}/fulfillment-status", s.requireRole(staffRoles, s.updateOrderFulfillmentStatus))
	mux.HandleFunc("PUT /api/admin/orders/{id}/fulfillment-details", s.requireRole(staffRoles, s.updateOrderFulfillmentDetails))
	mux.HandleFunc("GET /api/admin/orders/{id}/refunds", s.requireRole(staffRoles, s.orderRefunds))
	mux.HandleFunc("POST /api/admin/orders/{id}/refunds", s.requireRole(adminOnlyRoles, s.createRefund))
	mux.HandleFunc("GET /api/admin/service-requests", s.requireRole(staffRoles, s.serviceRequests))
	mux.HandleFunc("PUT /api/admin/service-requests/{id}/status", s.requireRole(staffRoles, s.updateServiceRequestStatus))
	for _, route := range []string{"GET /api/admin/business/{month}", "PUT /api/admin/business/{month}", "POST /api/admin/business/{month}", "DELETE /api/admin/business/{month}/{id}"} {
		mux.HandleFunc(route, s.requireRole(adminOnlyRoles, s.business))
	}
	mux.HandleFunc("GET /api/admin/users", s.requireRole(adminOnlyRoles, s.users))
	mux.HandleFunc("PUT /api/admin/users/{id}/role", s.requireRole(adminOnlyRoles, s.updateUserRole))

	return securityHeaders(cors(limitBody(mux)))
}

// maxRequestBody caps JSON request bodies (1 MiB is far above any current payload).
const maxRequestBody = 1 << 20

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		}
		next.ServeHTTP(w, r)
	})
}

// decodeJSON decodes a single JSON object, rejecting unknown fields.
func decodeJSON(w http.ResponseWriter, r *http.Request, target any, message string) bool {
	defer r.Body.Close()

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body is too large")
			return false
		}
		writeError(w, http.StatusBadRequest, message)
		return false
	}

	return true
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	var input store.LoginInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid login json")
		return
	}

	input.Name = strings.TrimSpace(input.Name)
	input.Email = strings.TrimSpace(input.Email)
	input.Provider = strings.TrimSpace(input.Provider)
	input.IDToken = strings.TrimSpace(input.IDToken)
	if input.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if input.Email == "" || !strings.Contains(input.Email, "@") {
		writeError(w, http.StatusBadRequest, "valid email is required")
		return
	}
	if input.Provider == "" {
		input.Provider = "local"
	}
	if input.Provider != "local" && input.Provider != "google" {
		writeError(w, http.StatusBadRequest, "unsupported auth provider")
		return
	}
	if input.Provider == "google" && input.IDToken == "" {
		writeError(w, http.StatusBadRequest, "google id token is required")
		return
	}
	if input.Provider == "google" {
		verified, err := verifyGoogleLogin(r.Context(), input.IDToken)
		if err != nil {
			writeError(w, http.StatusUnauthorized, err.Error())
			return
		}
		input.Name = verified.Name
		input.Email = verified.Email
		input.Role = roleForVerifiedEmail(verified.Email)
	}

	result, err := s.store.Login(r.Context(), input)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not login")
		return
	}

	writeJSON(w, http.StatusCreated, result)
}

type verifiedGoogleLogin struct {
	Name  string
	Email string
}

func verifyGoogleLogin(ctx context.Context, idToken string) (verifiedGoogleLogin, error) {
	clientID := strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID"))
	if clientID == "" {
		return verifiedGoogleLogin{}, errors.New("google client id is not configured")
	}

	verifyCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	payload, err := idtoken.Validate(verifyCtx, idToken, clientID)
	if err != nil {
		return verifiedGoogleLogin{}, errors.New("invalid google id token")
	}

	email, _ := payload.Claims["email"].(string)
	name, _ := payload.Claims["name"].(string)
	emailVerified, _ := payload.Claims["email_verified"].(bool)
	if email == "" || !emailVerified {
		return verifiedGoogleLogin{}, errors.New("google email is not verified")
	}
	if name == "" {
		name = email
	}

	return verifiedGoogleLogin{Name: name, Email: email}, nil
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := s.store.Health(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) categories(w http.ResponseWriter, r *http.Request) {
	categories, err := s.store.Categories(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load categories")
		return
	}

	writeJSON(w, http.StatusOK, categories)
}

func (s *Server) products(w http.ResponseWriter, r *http.Request) {
	products, err := s.store.Products(r.Context(), r.URL.Query().Get("category"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load products")
		return
	}

	writeJSON(w, http.StatusOK, products)
}

func (s *Server) createProduct(w http.ResponseWriter, r *http.Request) {
	input, ok := readProductInput(w, r)
	if !ok {
		return
	}
	input.ID = "" // PostgreSQL assigns the ID from the category and sequence.

	product, err := s.store.CreateProduct(r.Context(), input)
	if err != nil {
		writeStoreError(w, err, "could not save product")
		return
	}

	writeJSON(w, http.StatusCreated, product)
}

func (s *Server) updateProduct(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "product id is required")
		return
	}

	input, ok := readProductInput(w, r)
	if !ok {
		return
	}

	product, err := s.store.UpdateProduct(r.Context(), id, input)
	var conflict *store.StockConflict
	if errors.As(err, &conflict) {
		writeJSON(w, http.StatusConflict, struct {
			Error string `json:"error"`
			*store.StockConflict
		}{Error: conflict.Error(), StockConflict: conflict})
		return
	}
	if err != nil {
		writeStoreError(w, err, "could not save product")
		return
	}

	writeJSON(w, http.StatusOK, product)
}

func (s *Server) deleteProduct(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteProduct(r.Context(), r.PathValue("id")); err != nil {
		writeStoreError(w, err, "could not delete product")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) monthlyInventory(w http.ResponseWriter, r *http.Request) {
	india := time.FixedZone("IST", 5*60*60+30*60)
	month := r.URL.Query().Get("month")
	start, err := time.ParseInLocation("2006-01", month, india)
	if err != nil || start.Format("2006-01") != month || start.Year() < 1 || start.After(time.Now()) {
		writeError(w, http.StatusBadRequest, "select a current or past month in YYYY-MM format")
		return
	}
	report, err := s.store.MonthlyInventory(r.Context(), start, start.AddDate(0, 1, 0))
	if err != nil {
		writeStoreError(w, err, "could not load the monthly inventory report")
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func readProductInput(w http.ResponseWriter, r *http.Request) (store.ProductInput, bool) {
	defer r.Body.Close()

	var input store.ProductInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid product json")
		return input, false
	}

	input.ID = strings.TrimSpace(input.ID)
	input.Name = strings.TrimSpace(input.Name)
	input.Category = strings.TrimSpace(input.Category)
	input.UseCase = strings.TrimSpace(input.UseCase)
	input.Icon = strings.TrimSpace(input.Icon)
	input.Badge = strings.TrimSpace(input.Badge)
	input.Description = strings.TrimSpace(input.Description)
	input.ImageURL = strings.TrimSpace(input.ImageURL)

	if !validImageURL(input.ImageURL) {
		writeError(w, http.StatusBadRequest, "image URL must start with https://, http:// or / (a path on this site)")
		return input, false
	}
	if input.Name == "" {
		writeError(w, http.StatusBadRequest, "product name is required")
		return input, false
	}
	if input.Category == "" {
		writeError(w, http.StatusBadRequest, "product category is required")
		return input, false
	}
	if input.Price < 0 {
		writeError(w, http.StatusBadRequest, "product price cannot be negative")
		return input, false
	}
	if input.Stock < 0 {
		writeError(w, http.StatusBadRequest, "product stock cannot be negative")
		return input, false
	}
	if input.StockVersion != nil && *input.StockVersion < 0 {
		writeError(w, http.StatusBadRequest, "product stock version cannot be negative")
		return input, false
	}

	return input, true
}

func (s *Server) createCart(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()

	var input store.CartInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid cart json")
		return
	}
	input.SessionID = strings.TrimSpace(input.SessionID)
	if len(input.SessionID) < 16 || len(input.SessionID) > 200 {
		writeError(w, http.StatusBadRequest, "a cart session id of 16 to 200 characters is required")
		return
	}
	input.UserID = sessionUserID(s.optionalSession(r))

	cart, err := s.store.CreateCart(r.Context(), input)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create cart")
		return
	}

	writeJSON(w, http.StatusCreated, cart)
}

func (s *Server) cart(w http.ResponseWriter, r *http.Request) {
	cartID, ok := readCartID(w, r)
	if !ok {
		return
	}

	cart, ok := s.ownCart(w, r, cartID)
	if !ok {
		return
	}

	writeJSON(w, http.StatusOK, cart)
}

func (s *Server) addCartItem(w http.ResponseWriter, r *http.Request) {
	cartID, ok := readCartID(w, r)
	if !ok {
		return
	}

	if _, ok := s.ownCart(w, r, cartID); !ok {
		return
	}
	input, ok := readCartItemInput(w, r, true)
	if !ok {
		return
	}

	cart, err := s.store.AddCartItem(r.Context(), cartID, input)
	if err != nil {
		writeStoreError(w, err, "could not add cart item")
		return
	}

	writeJSON(w, http.StatusOK, cart)
}

func (s *Server) updateCartItem(w http.ResponseWriter, r *http.Request) {
	cartID, ok := readCartID(w, r)
	if !ok {
		return
	}
	productID := strings.TrimSpace(r.PathValue("productID"))
	if productID == "" {
		writeError(w, http.StatusBadRequest, "product id is required")
		return
	}

	if _, ok := s.ownCart(w, r, cartID); !ok {
		return
	}
	input, ok := readCartItemInput(w, r, false)
	if !ok {
		return
	}

	cart, err := s.store.UpdateCartItem(r.Context(), cartID, productID, input.Quantity)
	if err != nil {
		writeStoreError(w, err, "could not update cart item")
		return
	}

	writeJSON(w, http.StatusOK, cart)
}

func (s *Server) removeCartItem(w http.ResponseWriter, r *http.Request) {
	cartID, ok := readCartID(w, r)
	if !ok {
		return
	}
	productID := strings.TrimSpace(r.PathValue("productID"))
	if productID == "" {
		writeError(w, http.StatusBadRequest, "product id is required")
		return
	}

	if _, ok := s.ownCart(w, r, cartID); !ok {
		return
	}
	cart, err := s.store.RemoveCartItem(r.Context(), cartID, productID)
	if err != nil {
		writeStoreError(w, err, "could not remove cart item")
		return
	}

	writeJSON(w, http.StatusOK, cart)
}

func readCartID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "valid cart id is required")
		return 0, false
	}

	return id, true
}

func readCartItemInput(w http.ResponseWriter, r *http.Request, requireProductID bool) (store.CartItemInput, bool) {
	defer r.Body.Close()

	var input store.CartItemInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid cart item json")
		return input, false
	}

	input.ProductID = strings.TrimSpace(input.ProductID)
	if requireProductID && input.ProductID == "" {
		writeError(w, http.StatusBadRequest, "product id is required")
		return input, false
	}
	if input.Quantity < 0 {
		writeError(w, http.StatusBadRequest, "quantity cannot be negative")
		return input, false
	}

	return input, true
}

// createOrder reserves stock and creates the order. Optional request headers:
//
//	Authorization: Bearer <session>  links the order to the signed-in customer
//	Idempotency-Key: <random id>     a repeated submission returns the first order (HTTP 200)
//
// For paymentMethod "razorpay" the response also carries a "payment" object for Razorpay Checkout.
func (s *Server) createOrder(w http.ResponseWriter, r *http.Request) {
	input, ok := readOrderInput(w, r)
	if !ok {
		return
	}
	if input.PaymentMethod == paymentMethodRazorpay && !s.razorpay.Enabled() {
		writeError(w, http.StatusBadRequest, "online payment is not configured; choose another payment method")
		return
	}

	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) > 100 {
		writeError(w, http.StatusBadRequest, "Idempotency-Key must be at most 100 characters")
		return
	}
	input.IdempotencyKey = key
	if session := s.optionalSession(r); session != nil && session.SessionProvider == "google" {
		input.UserID = &session.User.ID
		input.CustomerEmail = session.User.Email
	}
	input.ReservationTTL = reservationTTL(input.PaymentMethod)

	order, err := s.store.CreateOrder(r.Context(), input)
	if err != nil {
		if errors.Is(err, store.ErrOrderPriceChanged) {
			writeError(w, http.StatusConflict, "cart total changed; review the updated prices before placing your order")
			return
		}
		if errors.Is(err, store.ErrConflict) {
			writeError(w, http.StatusConflict, "this Idempotency-Key was already used for a different order")
			return
		}
		writeStoreError(w, err, "could not create order")
		return
	}

	response := orderResponse{Order: order}
	if order.PaymentMethod == paymentMethodRazorpay {
		updated, start, err := s.startOnlinePayment(r.Context(), order)
		if err != nil {
			log.Printf("could not start online payment for order %d: %v", order.ID, err)
			writeError(w, http.StatusBadGateway, "online payment could not be started; retry this checkout with the same details to resume the existing order")
			return
		}
		if updated.Status == "cancelled" && updated.PaymentStatus != "paid" {
			writeError(w, http.StatusConflict, "this online order was cancelled; submit again to start a new order")
			return
		}
		response = orderResponse{Order: updated, Payment: start}
	}

	status := http.StatusCreated
	if order.Replayed {
		status = http.StatusOK
	}
	response.Order.CheckoutDetails = nil
	writeJSON(w, status, response)
}

func readOrderInput(w http.ResponseWriter, r *http.Request) (store.OrderInput, bool) {
	defer r.Body.Close()

	var input store.OrderInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid order json")
		return input, false
	}

	input.CustomerName = strings.TrimSpace(input.CustomerName)
	input.CustomerEmail = strings.TrimSpace(input.CustomerEmail)
	input.PaymentMethod = strings.TrimSpace(input.PaymentMethod)
	if input.PaymentMethod == "" {
		input.PaymentMethod = "pay_later"
	}
	if email, err := mail.ParseAddress(input.CustomerEmail); err != nil || email.Address != input.CustomerEmail || len(input.CustomerEmail) > 254 {
		writeError(w, http.StatusBadRequest, "enter a valid email for order updates")
		return input, false
	}
	if len(input.Items) == 0 {
		writeError(w, http.StatusBadRequest, "at least one order item is required")
		return input, false
	}
	switch input.PaymentMethod {
	case "pay_later", "upi", "card_terminal", "cash_on_delivery", paymentMethodRazorpay:
	default:
		writeError(w, http.StatusBadRequest, "unsupported payment method")
		return input, false
	}
	if err := validateCheckoutDetails(input.CheckoutDetails); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return input, false
	}
	if input.PaymentMethod == "card_terminal" && input.CheckoutDetails.Mode != "pickup" {
		writeError(w, http.StatusBadRequest, "in-store card payment requires store pickup")
		return input, false
	}
	if input.PaymentMethod == "cash_on_delivery" && (input.CheckoutDetails.Mode != "delivery" || !payOnDeliveryEnabled()) {
		writeError(w, http.StatusBadRequest, "pay on delivery is unavailable for this order")
		return input, false
	}
	if input.ExpectedTotal == nil || *input.ExpectedTotal < 0 {
		writeError(w, http.StatusBadRequest, "review the order total before placing your order")
		return input, false
	}
	input.CustomerName = input.CheckoutDetails.RecipientName

	for index := range input.Items {
		input.Items[index].ProductID = strings.TrimSpace(input.Items[index].ProductID)
		if input.Items[index].ProductID == "" {
			writeError(w, http.StatusBadRequest, "order item product id is required")
			return input, false
		}
		if input.Items[index].Quantity <= 0 {
			writeError(w, http.StatusBadRequest, "order item quantity must be greater than zero")
			return input, false
		}
	}

	return input, true
}

func (s *Server) createServiceRequest(w http.ResponseWriter, r *http.Request) {
	input, ok := readServiceRequestInput(w, r)
	if !ok {
		return
	}
	input.UserID = sessionUserID(s.optionalSession(r))

	request, err := s.store.CreateServiceRequest(r.Context(), input)
	if err != nil {
		writeStoreError(w, err, "could not create service request")
		return
	}

	writeJSON(w, http.StatusCreated, request)
}

func readServiceRequestInput(w http.ResponseWriter, r *http.Request) (store.ServiceRequestInput, bool) {
	defer r.Body.Close()

	var input store.ServiceRequestInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid service request json")
		return input, false
	}

	input.CustomerName = strings.TrimSpace(input.CustomerName)
	input.CustomerEmail = strings.TrimSpace(input.CustomerEmail)
	input.ProductID = strings.TrimSpace(input.ProductID)
	input.CategoryID = strings.TrimSpace(input.CategoryID)
	input.IssueSummary = strings.TrimSpace(input.IssueSummary)

	if input.CustomerName == "" {
		writeError(w, http.StatusBadRequest, "customer name is required")
		return input, false
	}
	if input.CustomerEmail == "" {
		writeError(w, http.StatusBadRequest, "customer email is required")
		return input, false
	}
	if input.IssueSummary == "" {
		writeError(w, http.StatusBadRequest, "issue summary is required")
		return input, false
	}

	return input, true
}

func (s *Server) orders(w http.ResponseWriter, r *http.Request) {
	orders, err := s.store.Orders(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load orders")
		return
	}

	writeJSON(w, http.StatusOK, orders)
}

func (s *Server) updateOrderStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := readPathID(w, r)
	if !ok {
		return
	}
	status, ok := readStatusInput(w, r, store.ValidOrderStatus, store.OrderStatuses)
	if !ok {
		return
	}

	order, err := s.store.UpdateOrderStatus(r.Context(), id, status)
	if err != nil {
		writeStoreError(w, err, "could not update order status")
		return
	}

	writeJSON(w, http.StatusOK, order)
}

func (s *Server) updateOrderPaymentStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := readPathID(w, r)
	if !ok {
		return
	}
	status, ok := readStatusInput(w, r, store.ValidPaymentStatus, store.PaymentStatuses)
	if !ok {
		return
	}

	order, err := s.store.UpdateOrderPaymentStatus(r.Context(), id, status)
	if err != nil {
		writeStoreError(w, err, "could not update payment status")
		return
	}

	writeJSON(w, http.StatusOK, order)
}

func (s *Server) updateOrderPaymentDetails(w http.ResponseWriter, r *http.Request) {
	id, ok := readPathID(w, r)
	if !ok {
		return
	}
	input, ok := readPaymentDetailsInput(w, r)
	if !ok {
		return
	}

	order, err := s.store.UpdateOrderPaymentDetails(r.Context(), id, input)
	if err != nil {
		writeStoreError(w, err, "could not update payment details")
		return
	}

	writeJSON(w, http.StatusOK, order)
}

func readPaymentDetailsInput(w http.ResponseWriter, r *http.Request) (store.PaymentDetailsInput, bool) {
	defer r.Body.Close()

	var input store.PaymentDetailsInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid payment details json")
		return input, false
	}

	input.PaymentProvider = strings.TrimSpace(input.PaymentProvider)
	input.PaymentReference = strings.TrimSpace(input.PaymentReference)
	input.TransactionID = strings.TrimSpace(input.TransactionID)
	input.SettlementNotes = strings.TrimSpace(input.SettlementNotes)

	return input, true
}

func (s *Server) updateOrderFulfillmentStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := readPathID(w, r)
	if !ok {
		return
	}
	status, ok := readStatusInput(w, r, store.ValidFulfillmentStatus, store.FulfillmentStatuses)
	if !ok {
		return
	}

	order, err := s.store.UpdateOrderFulfillmentStatus(r.Context(), id, status)
	if err != nil {
		writeStoreError(w, err, "could not update fulfillment status")
		return
	}

	writeJSON(w, http.StatusOK, order)
}

func (s *Server) updateOrderFulfillmentDetails(w http.ResponseWriter, r *http.Request) {
	id, ok := readPathID(w, r)
	if !ok {
		return
	}
	input, ok := readFulfillmentInput(w, r)
	if !ok {
		return
	}

	order, err := s.store.UpdateOrderFulfillmentDetails(r.Context(), id, input)
	if err != nil {
		writeStoreError(w, err, "could not update fulfillment details")
		return
	}

	writeJSON(w, http.StatusOK, order)
}

func readFulfillmentInput(w http.ResponseWriter, r *http.Request) (store.FulfillmentInput, bool) {
	defer r.Body.Close()

	var input store.FulfillmentInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid fulfillment json")
		return input, false
	}

	input.InvoiceNumber = strings.TrimSpace(input.InvoiceNumber)
	input.TrackingID = strings.TrimSpace(input.TrackingID)
	input.SerialNumbers = strings.TrimSpace(input.SerialNumbers)
	input.AssignedStaff = strings.TrimSpace(input.AssignedStaff)
	input.FulfillmentNotes = strings.TrimSpace(input.FulfillmentNotes)

	return input, true
}

func (s *Server) serviceRequests(w http.ResponseWriter, r *http.Request) {
	requests, err := s.store.ServiceRequests(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load service requests")
		return
	}

	writeJSON(w, http.StatusOK, requests)
}

func (s *Server) updateServiceRequestStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := readPathID(w, r)
	if !ok {
		return
	}
	status, ok := readStatusInput(w, r, store.ValidServiceStatus, store.ServiceStatuses)
	if !ok {
		return
	}

	request, err := s.store.UpdateServiceRequestStatus(r.Context(), id, status)
	if err != nil {
		writeStoreError(w, err, "could not update service request status")
		return
	}

	writeJSON(w, http.StatusOK, request)
}

func readPathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "valid id is required")
		return 0, false
	}

	return id, true
}

func readStatusInput(w http.ResponseWriter, r *http.Request, valid func(string) bool, allowed []string) (string, bool) {
	defer r.Body.Close()

	var input store.StatusInput
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid status json")
		return "", false
	}

	status := strings.TrimSpace(input.Status)
	if status == "" {
		writeError(w, http.StatusBadRequest, "status is required")
		return "", false
	}
	if !valid(status) {
		writeError(w, http.StatusBadRequest, "status must be one of: "+strings.Join(allowed, ", "))
		return "", false
	}

	return status, true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeStoreError(w http.ResponseWriter, err error, fallback string) {
	if errors.Is(err, store.ErrGatewayManaged) {
		writeError(w, http.StatusConflict, "Razorpay payment status is updated by verification or reconciliation")
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if errors.Is(err, store.ErrInsufficientStock) {
		writeError(w, http.StatusConflict, "not enough stock is available for one or more selected products")
		return
	}
	if errors.Is(err, store.ErrInvalidTransition) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if errors.Is(err, store.ErrConflict) {
		writeError(w, http.StatusConflict, "a record with this id already exists")
		return
	}
	if errors.Is(err, store.ErrInvalidReference) {
		writeError(w, http.StatusBadRequest, "unknown category or product reference")
		return
	}

	writeError(w, http.StatusInternalServerError, fallback)
}

// defaultCORSOrigins covers the Angular dev server on both loopback spellings.
const defaultCORSOrigins = "http://127.0.0.1:4200,http://localhost:4200"

// allowedOrigin returns origin if it is listed in CORS_ALLOWED_ORIGINS (comma separated).
func allowedOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	configured := os.Getenv("CORS_ALLOWED_ORIGINS")
	if strings.TrimSpace(configured) == "" {
		configured = defaultCORSOrigins
	}
	for _, candidate := range strings.Split(configured, ",") {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(candidate), "/"), origin) {
			return true
		}
	}
	return false
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "Origin")
		if origin := r.Header.Get("Origin"); allowedOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Admin-Token, X-Cart-Session, Idempotency-Key")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		// API responses are data, not pages: keep them out of search and AI indexes.
		// The product sitemap is the exception: crawlers must be able to read it.
		if r.URL.Path != "/api/sitemap-products.xml" {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		}
		if strings.HasPrefix(r.URL.Path, "/api/admin/") || strings.HasPrefix(r.URL.Path, "/api/auth/") ||
			strings.HasPrefix(r.URL.Path, "/api/me/") || strings.HasPrefix(r.URL.Path, "/api/payments/") || r.URL.Path == "/api/orders" {
			w.Header().Set("Cache-Control", "no-store")
		}

		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		next.ServeHTTP(w, r)
	})
}
