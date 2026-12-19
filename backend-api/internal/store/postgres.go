package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound          = errors.New("not found")
	ErrInsufficientStock = errors.New("insufficient stock")
	ErrOrderPriceChanged = errors.New("order price changed")
	ErrConflict          = errors.New("already exists")
	ErrInvalidReference  = errors.New("invalid reference")
)

type PostgresStore struct {
	pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{pool: pool}
}

func (s *PostgresStore) Health(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func (s *PostgresStore) Categories(ctx context.Context) ([]Category, error) {
	rows, err := s.pool.Query(ctx, `
		select id, label, description
		from categories
		where active = true
		order by sort_order, label`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	categories := make([]Category, 0)
	for rows.Next() {
		var category Category
		if err := rows.Scan(&category.ID, &category.Label, &category.Description); err != nil {
			return nil, err
		}
		categories = append(categories, category)
	}

	return categories, rows.Err()
}

// ---------------------------------------------------------------------------
// Users and sessions
// ---------------------------------------------------------------------------

const userColumns = `id, name, email, coalesce(phone, ''), auth_provider, role`

func scanUser(row pgx.Row) (User, error) {
	var user User
	err := row.Scan(&user.ID, &user.Name, &user.Email, &user.Phone, &user.Provider, &user.Role)
	return user, err
}

func (s *PostgresStore) Login(ctx context.Context, input LoginInput) (LoginResult, error) {
	if input.Provider == "" {
		input.Provider = "local"
	}

	// A local (unverified) login must never take over a Google-verified account's name or
	// provider, and only the server-assigned Role from a verified Google login can promote.
	// Roles are never demoted here; use the admin users API for that.
	user, err := scanUser(s.pool.QueryRow(ctx, `
		insert into users (name, email, auth_provider, role, updated_at)
		values ($1, $2, $3, coalesce(nullif($4, ''), 'customer'), now())
		on conflict (email) do update set
			name = case
				when users.auth_provider = 'google' and excluded.auth_provider <> 'google' then users.name
				else excluded.name
			end,
			auth_provider = case
				when users.auth_provider = 'google' then 'google'
				else excluded.auth_provider
			end,
			role = case
				when $4 = 'admin' then 'admin'
				when $4 = 'staff' and users.role <> 'admin' then 'staff'
				else users.role
			end,
			updated_at = now()
		returning `+userColumns,
		input.Name,
		input.Email,
		input.Provider,
		input.Role,
	))
	if err != nil {
		return LoginResult{}, err
	}

	token, err := randomToken()
	if err != nil {
		return LoginResult{}, err
	}

	_, err = s.pool.Exec(ctx, `
		insert into user_sessions (token, user_id, provider, expires_at)
		values ($1, $2, $3, $4)`,
		token,
		user.ID,
		input.Provider,
		time.Now().Add(30*24*time.Hour),
	)
	if err != nil {
		return LoginResult{}, err
	}

	return LoginResult{User: user, Token: token}, nil
}

// SessionUser resolves an unexpired session token to its user.
func (s *PostgresStore) SessionUser(ctx context.Context, token string) (SessionUser, error) {
	var result SessionUser
	err := s.pool.QueryRow(ctx, `
		select u.id, u.name, u.email, coalesce(u.phone, ''), u.auth_provider, u.role, us.provider
		from user_sessions us
		join users u on u.id = us.user_id
		where us.token = $1 and us.expires_at > now()`,
		token,
	).Scan(
		&result.User.ID,
		&result.User.Name,
		&result.User.Email,
		&result.User.Phone,
		&result.User.Provider,
		&result.User.Role,
		&result.SessionProvider,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SessionUser{}, ErrNotFound
		}
		return SessionUser{}, err
	}

	return result, nil
}

func (s *PostgresStore) DeleteSession(ctx context.Context, token string) error {
	_, err := s.pool.Exec(ctx, `delete from user_sessions where token = $1 or expires_at <= now()`, token)
	return err
}

func (s *PostgresStore) Users(ctx context.Context) ([]User, error) {
	rows, err := s.pool.Query(ctx, `select `+userColumns+`, checkout_profile from users order by created_at desc, id desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := make([]User, 0)
	for rows.Next() {
		var user User
		if err := rows.Scan(&user.ID, &user.Name, &user.Email, &user.Phone, &user.Provider, &user.Role, &user.CheckoutProfile); err != nil {
			return nil, err
		}
		users = append(users, user)
	}

	return users, rows.Err()
}

func (s *PostgresStore) UpdateUserRole(ctx context.Context, id int64, role string) (User, error) {
	user, err := scanUser(s.pool.QueryRow(ctx, `
		update users
		set role = $2,
			updated_at = now()
		where id = $1
		returning `+userColumns,
		id,
		role,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrNotFound
		}
		return User{}, err
	}

	return user, nil
}

func randomToken() (string, error) {
	var bytes [32]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes[:]), nil
}

// ---------------------------------------------------------------------------
// Products
// ---------------------------------------------------------------------------

const productColumns = `id, name, category_id, use_case, price, stock_quantity, stock_version, icon, badge, description, specs, services, image_url, catalog`

func scanProduct(row pgx.Row) (Product, error) {
	var product Product
	err := row.Scan(
		&product.ID,
		&product.Name,
		&product.Category,
		&product.UseCase,
		&product.Price,
		&product.Stock,
		&product.StockVersion,
		&product.Icon,
		&product.Badge,
		&product.Description,
		&product.Specs,
		&product.Services,
		&product.ImageURL,
		&product.Catalog,
	)
	if product.Specs == nil {
		product.Specs = []string{}
	}
	if product.Services == nil {
		product.Services = []string{}
	}
	return product, err
}

func (s *PostgresStore) Products(ctx context.Context, category string) ([]Product, error) {
	rows, err := s.pool.Query(ctx, `
		select `+productColumns+`
		from products
		where active = true
		  and ($1 = '' or category_id = $1)
		order by created_at, name`, category)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	products := make([]Product, 0)
	for rows.Next() {
		product, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		products = append(products, product)
	}

	return products, rows.Err()
}

// ProductByID returns one active product, or ErrNotFound.
func (s *PostgresStore) ProductByID(ctx context.Context, id string) (Product, error) {
	product, err := scanProduct(s.pool.QueryRow(ctx, `
		select `+productColumns+`
		from products
		where id = $1 and active = true`, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Product{}, ErrNotFound
		}
		return Product{}, err
	}
	return product, nil
}

// CreateProduct inserts a new product. It returns ErrConflict when the ID already exists
// (it no longer silently overwrites), and ErrInvalidReference for an unknown category.
func (s *PostgresStore) CreateProduct(ctx context.Context, input ProductInput) (Product, error) {
	input = normalizeProductInput(input)
	active := true
	if input.Active != nil {
		active = *input.Active
	}

	product, err := scanProduct(s.pool.QueryRow(ctx, `
		insert into products (
			id, category_id, name, use_case, price, stock_quantity, icon, badge,
			description, specs, services, active, image_url, updated_at, catalog
		) values (
			coalesce(nullif($1, ''),
				coalesce(nullif(left(upper(regexp_replace($2, '[^a-zA-Z]', '', 'g')), 3), ''), 'PRD')
				|| '-' || (select lpad(seq, greatest(6, length(seq)), '0')
					from (select nextval('product_id_sequence')::text as seq) as generated)),
			$2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, now(), $14
		)
		on conflict (id) do nothing
		returning `+productColumns,
		input.ID,
		input.Category,
		input.Name,
		input.UseCase,
		input.Price,
		input.Stock,
		input.Icon,
		input.Badge,
		input.Description,
		input.Specs,
		input.Services,
		active,
		input.ImageURL,
		input.Catalog,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Product{}, ErrConflict
		}
		return Product{}, mapPgError(err)
	}

	return product, nil
}

// UpdateProduct updates an existing product and returns ErrNotFound if the ID is unknown.
// The version check and write share one UPDATE so a concurrent reservation cannot be overwritten.
// Older clients can still save other fields if their request leaves the current stock unchanged.
func (s *PostgresStore) UpdateProduct(ctx context.Context, id string, input ProductInput) (Product, error) {
	input = normalizeProductInput(input)

	product, err := scanProduct(s.pool.QueryRow(ctx, `
		update products set
			category_id = $2,
			name = $3,
			use_case = $4,
			price = $5,
			stock_quantity = $6,
			icon = $7,
			badge = $8,
			description = $9,
			specs = $10,
			services = $11,
			active = coalesce($12, active),
			image_url = $13,
			catalog = coalesce($15, catalog),
			updated_at = now()
		where id = $1 and deleted_at is null
			and (stock_version = $14 or ($14 is null and stock_quantity = $6))
		returning `+productColumns,
		id,
		input.Category,
		input.Name,
		input.UseCase,
		input.Price,
		input.Stock,
		input.Icon,
		input.Badge,
		input.Description,
		input.Specs,
		input.Services,
		input.Active,
		input.ImageURL,
		input.StockVersion,
		input.Catalog,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			var conflict StockConflict
			err = s.pool.QueryRow(ctx, `select stock_quantity, stock_version from products where id = $1 and deleted_at is null`, id).
				Scan(&conflict.CurrentStock, &conflict.StockVersion)
			if err == nil {
				return Product{}, &conflict
			}
			if errors.Is(err, pgx.ErrNoRows) {
				return Product{}, ErrNotFound
			}
		}
		return Product{}, mapPgError(err)
	}

	return product, nil
}

// DeleteProduct removes a listing while retaining references from historical orders and services.
func (s *PostgresStore) DeleteProduct(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, `
		update products set active = false, deleted_at = now(), updated_at = now()
		where id = $1 and deleted_at is null`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func normalizeProductInput(input ProductInput) ProductInput {
	if input.Icon == "" {
		input.Icon = "laptop"
	}
	if input.Specs == nil {
		input.Specs = []string{}
	}
	if input.Services == nil {
		input.Services = []string{}
	}
	return input
}

// mapPgError converts constraint violations into store errors the HTTP layer can map to 4xx.
func mapPgError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23503": // foreign_key_violation
			return ErrInvalidReference
		case "23505": // unique_violation
			return ErrConflict
		}
	}
	return err
}

// ---------------------------------------------------------------------------
// Carts
// ---------------------------------------------------------------------------

func (s *PostgresStore) CreateCart(ctx context.Context, input CartInput) (Cart, error) {
	var cartID int64
	err := s.pool.QueryRow(ctx, `
		insert into carts (session_id, user_id)
		values ($1, $2)
		returning id`,
		input.SessionID,
		input.UserID,
	).Scan(&cartID)
	if err != nil {
		return Cart{}, err
	}

	return s.Cart(ctx, cartID)
}

func (s *PostgresStore) Cart(ctx context.Context, id int64) (Cart, error) {
	var cart Cart
	err := s.pool.QueryRow(ctx, `
		select id, coalesce(session_id, ''), status
		from carts
		where id = $1`,
		id,
	).Scan(&cart.ID, &cart.SessionID, &cart.Status)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Cart{}, ErrNotFound
		}
		return Cart{}, err
	}

	items, total, err := s.cartItems(ctx, id)
	if err != nil {
		return Cart{}, err
	}
	cart.Items = items
	cart.TotalAmount = total

	return cart, nil
}

func (s *PostgresStore) AddCartItem(ctx context.Context, cartID int64, input CartItemInput) (Cart, error) {
	if input.Quantity <= 0 {
		input.Quantity = 1
	}
	if _, err := s.Cart(ctx, cartID); err != nil {
		return Cart{}, err
	}

	tag, err := s.pool.Exec(ctx, `
		insert into cart_items (cart_id, product_id, quantity, unit_price)
		select $1, p.id, $3, p.price
		from products p
		where p.id = $2 and p.active = true
		on conflict (cart_id, product_id) do update set
			quantity = cart_items.quantity + excluded.quantity,
			unit_price = excluded.unit_price,
			updated_at = now()`,
		cartID,
		input.ProductID,
		input.Quantity,
	)
	if err != nil {
		return Cart{}, err
	}
	if tag.RowsAffected() == 0 {
		return Cart{}, ErrNotFound
	}

	return s.Cart(ctx, cartID)
}

func (s *PostgresStore) UpdateCartItem(ctx context.Context, cartID int64, productID string, quantity int) (Cart, error) {
	if quantity <= 0 {
		return s.RemoveCartItem(ctx, cartID, productID)
	}

	tag, err := s.pool.Exec(ctx, `
		update cart_items
		set quantity = $3,
			updated_at = now()
		where cart_id = $1 and product_id = $2`,
		cartID,
		productID,
		quantity,
	)
	if err != nil {
		return Cart{}, err
	}
	if tag.RowsAffected() == 0 {
		return Cart{}, ErrNotFound
	}

	return s.Cart(ctx, cartID)
}

func (s *PostgresStore) RemoveCartItem(ctx context.Context, cartID int64, productID string) (Cart, error) {
	_, err := s.pool.Exec(ctx, `
		delete from cart_items
		where cart_id = $1 and product_id = $2`,
		cartID,
		productID,
	)
	if err != nil {
		return Cart{}, err
	}

	return s.Cart(ctx, cartID)
}

func (s *PostgresStore) cartItems(ctx context.Context, cartID int64) ([]CartItem, int, error) {
	rows, err := s.pool.Query(ctx, `
		select ci.id, ci.product_id, p.name, ci.quantity, ci.unit_price
		from cart_items ci
		join products p on p.id = ci.product_id
		where ci.cart_id = $1 and p.deleted_at is null
		order by ci.created_at, ci.id`,
		cartID,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]CartItem, 0)
	total := 0
	for rows.Next() {
		var item CartItem
		if err := rows.Scan(&item.ID, &item.ProductID, &item.ProductName, &item.Quantity, &item.UnitPrice); err != nil {
			return nil, 0, err
		}
		item.LineTotal = item.Quantity * item.UnitPrice
		total += item.LineTotal
		items = append(items, item)
	}

	return items, total, rows.Err()
}

// ---------------------------------------------------------------------------
// Orders
// ---------------------------------------------------------------------------

const orderColumns = `id,
	customer_name,
	customer_email,
	status,
	payment_method,
	payment_status,
	payment_provider,
	payment_reference,
	transaction_id,
	settlement_notes,
	fulfillment_status,
	inventory_reserved,
	invoice_number,
	tracking_id,
	serial_numbers,
	assigned_staff,
	fulfillment_notes,
	total_amount,
	refunded_amount,
	gateway_order_id,
	reservation_expires_at,
	created_at,
	checkout_details`

func scanOrder(row pgx.Row) (Order, error) {
	return scanOrderWith(row)
}

// scanOrderWith scans orderColumns followed by any extra selected columns.
func scanOrderWith(row pgx.Row, extra ...any) (Order, error) {
	var order Order
	err := row.Scan(append([]any{
		&order.ID,
		&order.CustomerName,
		&order.CustomerEmail,
		&order.Status,
		&order.PaymentMethod,
		&order.PaymentStatus,
		&order.PaymentProvider,
		&order.PaymentReference,
		&order.TransactionID,
		&order.SettlementNotes,
		&order.FulfillmentStatus,
		&order.InventoryReserved,
		&order.InvoiceNumber,
		&order.TrackingID,
		&order.SerialNumbers,
		&order.AssignedStaff,
		&order.FulfillmentNotes,
		&order.TotalAmount,
		&order.RefundedAmount,
		&order.GatewayOrderID,
		&order.ReservationExpiresAt,
		&order.CreatedAt,
		&order.CheckoutDetails,
	}, extra...)...)
	order.Items = []OrderItem{}
	return order, err
}

// queryer is satisfied by both the pool and a transaction.
type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// CreateOrder reserves stock and creates the order in one transaction. Product rows are locked
// in a stable (sorted) order so that concurrent checkouts and cancellations cannot deadlock.
//
// With an IdempotencyKey, a repeated submission (double click, network retry) returns the order
// created by the first submission, marked Replayed, instead of reserving stock twice. The key is
// only honoured for the same customer email; another email gets ErrConflict.
//
// With a ReservationTTL, the unpaid order releases its stock after that time (ExpireReservations).
func (s *PostgresStore) CreateOrder(ctx context.Context, input OrderInput) (Order, error) {
	if input.IdempotencyKey != "" {
		existing, err := s.orderByIdempotencyKey(ctx, input.IdempotencyKey, input.CustomerEmail)
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return Order{}, err
		}
	}

	order, err := s.createOrder(ctx, input)
	if err != nil && input.IdempotencyKey != "" && errors.Is(err, ErrConflict) {
		// A concurrent submission with the same key won the race; return its order.
		return s.orderByIdempotencyKey(ctx, input.IdempotencyKey, input.CustomerEmail)
	}
	return order, err
}

func (s *PostgresStore) orderByIdempotencyKey(ctx context.Context, key string, email string) (Order, error) {
	var ownerEmail string
	order, err := scanOrderWith(s.pool.QueryRow(ctx, `
		select `+orderColumns+`, customer_email
		from orders
		where idempotency_key = $1`, key), &ownerEmail)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		return Order{}, err
	}
	if !strings.EqualFold(strings.TrimSpace(ownerEmail), strings.TrimSpace(email)) {
		return Order{}, ErrConflict
	}

	items, err := orderItems(ctx, s.pool, order.ID)
	if err != nil {
		return Order{}, err
	}
	order.Items = items
	order.Replayed = true
	return order, nil
}

func (s *PostgresStore) createOrder(ctx context.Context, input OrderInput) (Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback(ctx)

	ids := make([]string, 0, len(input.Items))
	seen := map[string]bool{}
	for _, item := range input.Items {
		if !seen[item.ProductID] {
			seen[item.ProductID] = true
			ids = append(ids, item.ProductID)
		}
	}
	sort.Strings(ids)

	type productRow struct {
		name  string
		price int
	}
	products := make(map[string]productRow, len(ids))
	rows, err := tx.Query(ctx, `
		select id, name, price
		from products
		where id = any($1) and active = true
		order by id
		for update`,
		ids,
	)
	if err != nil {
		return Order{}, err
	}
	for rows.Next() {
		var id string
		var row productRow
		if err := rows.Scan(&id, &row.name, &row.price); err != nil {
			rows.Close()
			return Order{}, err
		}
		products[id] = row
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Order{}, err
	}
	if len(products) != len(ids) {
		return Order{}, ErrNotFound
	}

	type pricedItem struct {
		productID   string
		productName string
		quantity    int
		unitPrice   int
	}
	pricedItems := make([]pricedItem, 0, len(input.Items))
	total := 0
	for _, item := range input.Items {
		quantity := item.Quantity
		if quantity <= 0 {
			quantity = 1
		}
		product := products[item.ProductID]

		tag, err := tx.Exec(ctx, `
			update products
			set stock_quantity = stock_quantity - $2,
				updated_at = now()
			where id = $1 and stock_quantity >= $2`,
			item.ProductID,
			quantity,
		)
		if err != nil {
			return Order{}, err
		}
		if tag.RowsAffected() == 0 {
			return Order{}, ErrInsufficientStock
		}

		total += quantity * product.price
		pricedItems = append(pricedItems, pricedItem{
			productID:   item.ProductID,
			productName: product.name,
			quantity:    quantity,
			unitPrice:   product.price,
		})
	}
	if input.ExpectedTotal != nil && *input.ExpectedTotal != total {
		return Order{}, ErrOrderPriceChanged
	}

	order, err := scanOrder(tx.QueryRow(ctx, `
		insert into orders (
			customer_name,
			customer_email,
			total_amount,
			payment_method,
			payment_status,
			fulfillment_status,
			inventory_reserved,
			user_id,
			idempotency_key,
			reservation_expires_at,
			checkout_details
		) values (
			$1, $2, $3, $4, 'pending', 'reserved', true, $5, nullif($6, ''), $7, $8
		)
		returning `+orderColumns,
		input.CustomerName,
		input.CustomerEmail,
		total,
		input.PaymentMethod,
		input.UserID,
		input.IdempotencyKey,
		expiresAt(input.ReservationTTL),
		input.CheckoutDetails,
	))
	if err != nil {
		return Order{}, mapPgError(err)
	}

	for _, item := range pricedItems {
		var orderItem OrderItem
		err := tx.QueryRow(ctx, `
			insert into order_items (order_id, product_id, product_name, quantity, unit_price)
			values ($1, $2, $3, $4, $5)
			returning id, product_id, product_name, quantity, unit_price`,
			order.ID,
			item.productID,
			item.productName,
			item.quantity,
			item.unitPrice,
		).Scan(&orderItem.ID, &orderItem.ProductID, &orderItem.ProductName, &orderItem.Quantity, &orderItem.UnitPrice)
		if err != nil {
			return Order{}, err
		}
		orderItem.LineTotal = orderItem.Quantity * orderItem.UnitPrice
		order.Items = append(order.Items, orderItem)
	}

	if err := tx.Commit(ctx); err != nil {
		return Order{}, err
	}

	return order, nil
}

func (s *PostgresStore) CreateServiceRequest(ctx context.Context, input ServiceRequestInput) (ServiceRequest, error) {
	var productID *string
	if input.ProductID != "" {
		productID = &input.ProductID
	}

	var categoryID *string
	if input.CategoryID != "" {
		categoryID = &input.CategoryID
	}

	request, err := scanServiceRequest(s.pool.QueryRow(ctx, `
		insert into service_requests (
			customer_name,
			customer_email,
			product_id,
			category_id,
			issue_summary,
			user_id
		) values (
			$1, $2, $3, $4, $5, $6
		)
		returning `+serviceRequestColumns,
		input.CustomerName,
		input.CustomerEmail,
		productID,
		categoryID,
		input.IssueSummary,
		input.UserID,
	))
	if err != nil {
		return ServiceRequest{}, mapPgError(err)
	}

	return request, nil
}

func (s *PostgresStore) Orders(ctx context.Context) ([]Order, error) {
	return s.listOrders(ctx, `
		select `+orderColumns+`
		from orders
		order by created_at desc, id desc`)
}

// CustomerOrders lists orders placed by a signed-in customer or under their verified email.
// Callers must only pass an email the customer has proved they own (Google sign-in).
func (s *PostgresStore) CustomerOrders(ctx context.Context, userID int64, verifiedEmail string) ([]Order, error) {
	return s.listOrders(ctx, `
		select `+orderColumns+`
		from orders
		where user_id = $1 or (checkout_details is null and lower(customer_email) = lower($2))
		order by created_at desc, id desc
		limit 100`, userID, verifiedEmail)
}

func (s *PostgresStore) listOrders(ctx context.Context, query string, args ...any) ([]Order, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}

	orders := make([]Order, 0)
	for rows.Next() {
		order, err := scanOrder(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		orders = append(orders, order)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(orders) == 0 {
		return orders, nil
	}

	// Load the items of these orders in one query after the order cursor is closed.
	ids := make([]int64, len(orders))
	for i, order := range orders {
		ids[i] = order.ID
	}
	itemRows, err := s.pool.Query(ctx, `
		select order_id, id, product_id, product_name, quantity, unit_price
		from order_items
		where order_id = any($1)
		order by order_id, id`, ids)
	if err != nil {
		return nil, err
	}
	defer itemRows.Close()

	index := make(map[int64]int, len(orders))
	for i, order := range orders {
		index[order.ID] = i
	}
	for itemRows.Next() {
		var orderID int64
		var item OrderItem
		if err := itemRows.Scan(&orderID, &item.ID, &item.ProductID, &item.ProductName, &item.Quantity, &item.UnitPrice); err != nil {
			return nil, err
		}
		item.LineTotal = item.Quantity * item.UnitPrice
		if i, ok := index[orderID]; ok {
			orders[i].Items = append(orders[i].Items, item)
		}
	}

	return orders, itemRows.Err()
}

func (s *PostgresStore) UpdateOrderStatus(ctx context.Context, id int64, status string) (Order, error) {
	return s.transitionOrder(ctx, id, "status", status)
}

func (s *PostgresStore) UpdateOrderPaymentStatus(ctx context.Context, id int64, status string) (Order, error) {
	return s.transitionOrder(ctx, id, "payment_status", status)
}

func (s *PostgresStore) UpdateOrderFulfillmentStatus(ctx context.Context, id int64, status string) (Order, error) {
	return s.transitionOrder(ctx, id, "fulfillment_status", status)
}

// transitionOrder applies one status change atomically:
//   - the order row is locked and the change is validated against the workflow rules;
//   - cancelling (via order status or fulfilment status) cancels both and returns reserved
//     stock exactly once, in the same transaction as the status change;
//   - completed / delivered clear the reservation flag because the stock has left the store.
func (s *PostgresStore) transitionOrder(ctx context.Context, id int64, field string, to string) (Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback(ctx)

	var status, payment, fulfillment, method string
	var reserved bool
	err = tx.QueryRow(ctx, `
		select status, payment_status, fulfillment_status, inventory_reserved, payment_method
		from orders
		where id = $1
		for update`,
		id,
	).Scan(&status, &payment, &fulfillment, &reserved, &method)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		return Order{}, err
	}

	newStatus, newPayment, newFulfillment, newReserved := status, payment, fulfillment, reserved
	cancel := false

	switch field {
	case "status":
		if !orderStatusAllowed(status, to) {
			return Order{}, &TransitionError{Field: "order status", From: status, To: to}
		}
		newStatus = to
		if to == "cancelled" && status != "cancelled" {
			cancel = true
		}
		if to == "completed" {
			newReserved = false
		}
	case "fulfillment_status":
		if !fulfillmentStatusAllowed(fulfillment, to) {
			return Order{}, &TransitionError{Field: "fulfilment status", From: fulfillment, To: to}
		}
		newFulfillment = to
		if to == "cancelled" && fulfillment != "cancelled" {
			if !orderStatusAllowed(status, "cancelled") {
				return Order{}, &TransitionError{Field: "order status", From: status, To: "cancelled"}
			}
			cancel = true
		}
		if to == "delivered" {
			newReserved = false
		}
	case "payment_status":
		if method == "razorpay" && to != payment {
			return Order{}, ErrGatewayManaged
		}
		if !paymentStatusAllowed(payment, to) {
			return Order{}, &TransitionError{Field: "payment status", From: payment, To: to}
		}
		newPayment = to
	default:
		return Order{}, errors.New("unknown order workflow field")
	}

	if cancel {
		newStatus = "cancelled"
		newFulfillment = "cancelled"
		if reserved {
			if err := restoreStock(ctx, tx, id); err != nil {
				return Order{}, err
			}
		}
		newReserved = false
	}

	order, err := scanOrder(tx.QueryRow(ctx, `
		update orders
		set status = $2,
			payment_status = $3,
			fulfillment_status = $4,
			inventory_reserved = $5,
			updated_at = now()
		where id = $1
		returning `+orderColumns,
		id,
		newStatus,
		newPayment,
		newFulfillment,
		newReserved,
	))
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

// restoreStock returns an order's quantities to product stock. The item rows are fully read
// and closed before any update runs, so the transaction connection is never busy.
func restoreStock(ctx context.Context, tx pgx.Tx, orderID int64) error {
	rows, err := tx.Query(ctx, `
		select product_id, sum(quantity)::int
		from order_items
		where order_id = $1
		group by product_id
		order by product_id`,
		orderID,
	)
	if err != nil {
		return err
	}

	type line struct {
		productID string
		quantity  int
	}
	lines := make([]line, 0)
	for rows.Next() {
		var l line
		if err := rows.Scan(&l.productID, &l.quantity); err != nil {
			rows.Close()
			return err
		}
		lines = append(lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, l := range lines {
		if _, err := tx.Exec(ctx, `
			update products
			set stock_quantity = stock_quantity + $2,
				updated_at = now()
			where id = $1`,
			l.productID,
			l.quantity,
		); err != nil {
			return err
		}
	}

	return nil
}

func (s *PostgresStore) UpdateOrderPaymentDetails(ctx context.Context, id int64, input PaymentDetailsInput) (Order, error) {
	order, err := scanOrder(s.pool.QueryRow(ctx, `
		update orders
		set payment_provider = case when payment_method = 'razorpay' then payment_provider else $2 end,
			payment_reference = case when payment_method = 'razorpay' then payment_reference else $3 end,
			transaction_id = case when payment_method = 'razorpay' then transaction_id else $4 end,
			settlement_notes = $5,
			updated_at = now()
		where id = $1
		returning `+orderColumns,
		id,
		input.PaymentProvider,
		input.PaymentReference,
		input.TransactionID,
		input.SettlementNotes,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		return Order{}, err
	}

	items, err := orderItems(ctx, s.pool, order.ID)
	if err != nil {
		return Order{}, err
	}
	order.Items = items

	return order, nil
}

func (s *PostgresStore) UpdateOrderFulfillmentDetails(ctx context.Context, id int64, input FulfillmentInput) (Order, error) {
	order, err := scanOrder(s.pool.QueryRow(ctx, `
		update orders
		set invoice_number = $2,
			tracking_id = $3,
			serial_numbers = $4,
			assigned_staff = $5,
			fulfillment_notes = $6,
			updated_at = now()
		where id = $1
		returning `+orderColumns,
		id,
		input.InvoiceNumber,
		input.TrackingID,
		input.SerialNumbers,
		input.AssignedStaff,
		input.FulfillmentNotes,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		return Order{}, err
	}

	items, err := orderItems(ctx, s.pool, order.ID)
	if err != nil {
		return Order{}, err
	}
	order.Items = items

	return order, nil
}

func orderItems(ctx context.Context, q queryer, orderID int64) ([]OrderItem, error) {
	rows, err := q.Query(ctx, `
		select id, product_id, product_name, quantity, unit_price
		from order_items
		where order_id = $1
		order by id`,
		orderID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]OrderItem, 0)
	for rows.Next() {
		var item OrderItem
		if err := rows.Scan(&item.ID, &item.ProductID, &item.ProductName, &item.Quantity, &item.UnitPrice); err != nil {
			return nil, err
		}
		item.LineTotal = item.Quantity * item.UnitPrice
		items = append(items, item)
	}

	return items, rows.Err()
}

// ---------------------------------------------------------------------------
// Service requests
// ---------------------------------------------------------------------------

const serviceRequestColumns = `id,
	customer_name,
	customer_email,
	coalesce(product_id, ''),
	coalesce(category_id, ''),
	issue_summary,
	status,
	created_at`

func scanServiceRequest(row pgx.Row) (ServiceRequest, error) {
	var request ServiceRequest
	err := row.Scan(
		&request.ID,
		&request.CustomerName,
		&request.CustomerEmail,
		&request.ProductID,
		&request.CategoryID,
		&request.IssueSummary,
		&request.Status,
		&request.CreatedAt,
	)
	return request, err
}

func (s *PostgresStore) ServiceRequests(ctx context.Context) ([]ServiceRequest, error) {
	return s.listServiceRequests(ctx, `
		select `+serviceRequestColumns+`
		from service_requests
		order by created_at desc, id desc`)
}

// CustomerServiceRequests lists tickets raised by a signed-in customer or under their verified
// email. Callers must only pass an email the customer has proved they own (Google sign-in).
func (s *PostgresStore) CustomerServiceRequests(ctx context.Context, userID int64, verifiedEmail string) ([]ServiceRequest, error) {
	return s.listServiceRequests(ctx, `
		select `+serviceRequestColumns+`
		from service_requests
		where user_id = $1 or lower(customer_email) = lower($2)
		order by created_at desc, id desc
		limit 100`, userID, verifiedEmail)
}

func (s *PostgresStore) listServiceRequests(ctx context.Context, query string, args ...any) ([]ServiceRequest, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	requests := make([]ServiceRequest, 0)
	for rows.Next() {
		request, err := scanServiceRequest(rows)
		if err != nil {
			return nil, err
		}
		requests = append(requests, request)
	}

	return requests, rows.Err()
}

func (s *PostgresStore) UpdateServiceRequestStatus(ctx context.Context, id int64, status string) (ServiceRequest, error) {
	request, err := scanServiceRequest(s.pool.QueryRow(ctx, `
		update service_requests
		set status = $2,
			updated_at = now()
		where id = $1
		returning `+serviceRequestColumns,
		id,
		status,
	))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ServiceRequest{}, ErrNotFound
		}
		return ServiceRequest{}, err
	}

	return request, nil
}
