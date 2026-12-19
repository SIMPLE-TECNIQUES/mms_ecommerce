package store

import "time"

type Category struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type Product struct {
	Catalog      *ProductCatalog `json:"catalog,omitempty"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Category     string          `json:"category"`
	UseCase      string          `json:"useCase"`
	Price        int             `json:"price"`
	Stock        int             `json:"stock"`
	StockVersion int64           `json:"stockVersion"`
	Icon         string          `json:"icon"`
	Badge        string          `json:"badge"`
	Description  string          `json:"description"`
	Specs        []string        `json:"specs"`
	Services     []string        `json:"services"`
	ImageURL     string          `json:"imageUrl"`
}

type ProductInput struct {
	Catalog      *ProductCatalog `json:"catalog,omitempty"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Category     string          `json:"category"`
	UseCase      string          `json:"useCase"`
	Price        int             `json:"price"`
	Stock        int             `json:"stock"`
	StockVersion *int64          `json:"stockVersion,omitempty"`
	Icon         string          `json:"icon"`
	Badge        string          `json:"badge"`
	Description  string          `json:"description"`
	Specs        []string        `json:"specs"`
	Services     []string        `json:"services"`
	ImageURL     string          `json:"imageUrl"`
	Active       *bool           `json:"active,omitempty"`
}

type ProductCatalog struct {
	IcecatID  int64    `json:"icecatId,omitempty"`
	SourceURL string   `json:"sourceUrl,omitempty"`
	Brand     string   `json:"brand"`
	PartCode  string   `json:"partCode"`
	ModelCode string   `json:"modelCode,omitempty"`
	GTINs     []string `json:"gtins"`
}

type StockConflict struct {
	CurrentStock int   `json:"currentStock"`
	StockVersion int64 `json:"stockVersion"`
}

func (*StockConflict) Error() string { return "stock changed while this product was open for editing" }

type Cart struct {
	ID          int64      `json:"id"`
	SessionID   string     `json:"sessionId,omitempty"`
	Status      string     `json:"status"`
	Items       []CartItem `json:"items"`
	TotalAmount int        `json:"totalAmount"`
}

type CartItem struct {
	ID          int64  `json:"id"`
	ProductID   string `json:"productId"`
	ProductName string `json:"productName"`
	Quantity    int    `json:"quantity"`
	UnitPrice   int    `json:"unitPrice"`
	LineTotal   int    `json:"lineTotal"`
}

type CartInput struct {
	SessionID string `json:"sessionId"`
	// UserID links the cart to a signed-in customer. Set by the server, never read from JSON.
	UserID *int64 `json:"-"`
}

type CartItemInput struct {
	ProductID string `json:"productId"`
	Quantity  int    `json:"quantity"`
}

type Order struct {
	ID                int64  `json:"id"`
	CustomerName      string `json:"customerName"`
	CustomerEmail     string `json:"customerEmail"`
	Status            string `json:"status"`
	PaymentMethod     string `json:"paymentMethod"`
	PaymentStatus     string `json:"paymentStatus"`
	PaymentProvider   string `json:"paymentProvider"`
	PaymentReference  string `json:"paymentReference"`
	TransactionID     string `json:"transactionId"`
	SettlementNotes   string `json:"settlementNotes"`
	FulfillmentStatus string `json:"fulfillmentStatus"`
	InventoryReserved bool   `json:"inventoryReserved"`
	InvoiceNumber     string `json:"invoiceNumber"`
	TrackingID        string `json:"trackingId"`
	SerialNumbers     string `json:"serialNumbers"`
	AssignedStaff     string `json:"assignedStaff"`
	FulfillmentNotes  string `json:"fulfillmentNotes"`
	TotalAmount       int    `json:"totalAmount"`
	// RefundedAmount is the total of processed gateway refunds, in rupees.
	RefundedAmount int    `json:"refundedAmount"`
	GatewayOrderID string `json:"gatewayOrderId"`
	// ReservationExpiresAt is when an unpaid pending order releases its stock (nil = never).
	ReservationExpiresAt *time.Time       `json:"reservationExpiresAt"`
	CreatedAt            time.Time        `json:"createdAt"`
	Items                []OrderItem      `json:"items"`
	CheckoutDetails      *CheckoutDetails `json:"checkoutDetails,omitempty"`
	// Replayed is true when an Idempotency-Key matched an existing order.
	Replayed bool `json:"-"`
}

type OrderItem struct {
	ID          int64  `json:"id"`
	ProductID   string `json:"productId"`
	ProductName string `json:"productName"`
	Quantity    int    `json:"quantity"`
	UnitPrice   int    `json:"unitPrice"`
	LineTotal   int    `json:"lineTotal"`
}

type OrderInput struct {
	CustomerName    string           `json:"customerName"`
	CustomerEmail   string           `json:"customerEmail"`
	PaymentMethod   string           `json:"paymentMethod"`
	Items           []OrderItemInput `json:"items"`
	CheckoutDetails *CheckoutDetails `json:"checkoutDetails"`
	ExpectedTotal   *int             `json:"expectedTotal"`

	// Set by the server, never read from JSON.
	UserID         *int64        `json:"-"`
	IdempotencyKey string        `json:"-"`
	ReservationTTL time.Duration `json:"-"`
}

type OrderItemInput struct {
	ProductID string `json:"productId"`
	Quantity  int    `json:"quantity"`
}

type FulfillmentInput struct {
	InvoiceNumber    string `json:"invoiceNumber"`
	TrackingID       string `json:"trackingId"`
	SerialNumbers    string `json:"serialNumbers"`
	AssignedStaff    string `json:"assignedStaff"`
	FulfillmentNotes string `json:"fulfillmentNotes"`
}

type PaymentDetailsInput struct {
	PaymentProvider  string `json:"paymentProvider"`
	PaymentReference string `json:"paymentReference"`
	TransactionID    string `json:"transactionId"`
	SettlementNotes  string `json:"settlementNotes"`
}

type ServiceRequest struct {
	ID            int64     `json:"id"`
	CustomerName  string    `json:"customerName"`
	CustomerEmail string    `json:"customerEmail"`
	ProductID     string    `json:"productId,omitempty"`
	CategoryID    string    `json:"categoryId,omitempty"`
	IssueSummary  string    `json:"issueSummary"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"createdAt"`
}

type ServiceRequestInput struct {
	CustomerName  string `json:"customerName"`
	CustomerEmail string `json:"customerEmail"`
	ProductID     string `json:"productId"`
	CategoryID    string `json:"categoryId"`
	IssueSummary  string `json:"issueSummary"`
	// UserID links the request to a signed-in customer. Set by the server, never read from JSON.
	UserID *int64 `json:"-"`
}

type StatusInput struct {
	Status string `json:"status"`
}

type User struct {
	ID              int64            `json:"id"`
	Name            string           `json:"name"`
	Email           string           `json:"email"`
	Phone           string           `json:"phone,omitempty"`
	Provider        string           `json:"provider"`
	Role            string           `json:"role"`
	CheckoutProfile *CheckoutDetails `json:"checkoutProfile,omitempty"`
}

// SessionUser is the user behind a bearer session token, plus how that session was created.
type SessionUser struct {
	User            User
	SessionProvider string
}

type RoleInput struct {
	Role string `json:"role"`
}

type LoginInput struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Provider string `json:"provider"`
	IDToken  string `json:"idToken,omitempty"`
	// Role is set by the server for verified Google logins listed in ADMIN_EMAILS/STAFF_EMAILS.
	// It is never read from the request body.
	Role string `json:"-"`
}

type LoginResult struct {
	User  User   `json:"user"`
	Token string `json:"token"`
}

// GatewayPayment is a payment result reported by a payment gateway (verified callback or webhook).
type GatewayPayment struct {
	Provider       string
	GatewayOrderID string
	PaymentID      string
	StoreOrderID   int64 // Optional expected MMS order ID supplied by an authenticated flow or checkout.
	AmountPaise    int64
	Currency       string
	// Status is "paid" or "failed".
	Status string
}
