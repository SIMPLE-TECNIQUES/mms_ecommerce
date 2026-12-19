package store_test

// Integration tests that run against a real PostgreSQL database.
//
// They are skipped unless TEST_DATABASE_URL is set. The tests DELETE ALL DATA in the target
// database, so the database name must contain "test". Example (PowerShell):
//
//	createdb -U postgres mms_test
//	$env:TEST_DATABASE_URL = 'postgres://postgres:postgres@localhost:5432/mms_test?sslmode=disable'
//	go test ./internal/store/ -v
//
// Tests in this file share one database and run sequentially (no t.Parallel).

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"mms-backend-api/internal/database"
	"mms-backend-api/internal/store"
)

func testDB(t *testing.T) (*pgxpool.Pool, *store.PostgresStore) {
	t.Helper()

	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping PostgreSQL integration test")
	}
	parsed, err := url.Parse(dsn)
	if err != nil || !strings.Contains(strings.ToLower(parsed.Path), "test") {
		t.Fatalf("refusing to run: TEST_DATABASE_URL database name must contain 'test' because these tests delete all data")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := database.Connect(ctx, database.Config{DatabaseURL: dsn})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := pool.Exec(ctx, `truncate payment_events, service_requests, order_items, orders, cart_items, carts,
		user_sessions, users, products, categories restart identity cascade`); err != nil {
		t.Fatalf("reset tables: %v", err)
	}
	if err := database.Seed(ctx, pool, true); err != nil {
		t.Fatalf("seed: %v", err)
	}

	return pool, store.NewPostgresStore(pool)
}

func stockOf(t *testing.T, pool *pgxpool.Pool, productID string) int {
	t.Helper()
	var stock int
	if err := pool.QueryRow(context.Background(), `select stock_quantity from products where id = $1`, productID).Scan(&stock); err != nil {
		t.Fatalf("read stock for %s: %v", productID, err)
	}
	return stock
}

func setStock(t *testing.T, pool *pgxpool.Pool, productID string, stock int) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `update products set stock_quantity = $2 where id = $1`, productID, stock); err != nil {
		t.Fatalf("set stock for %s: %v", productID, err)
	}
}

func countRows(t *testing.T, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `select count(*) from `+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func order(items ...store.OrderItemInput) store.OrderInput {
	return store.OrderInput{
		CustomerName:  "Integration Customer",
		CustomerEmail: "customer@example.com",
		PaymentMethod: "pay_later",
		Items:         items,
	}
}

func item(productID string, quantity int) store.OrderItemInput {
	return store.OrderItemInput{ProductID: productID, Quantity: quantity}
}

func TestSeedNeverOverwritesExistingProducts(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	setStock(t, pool, "lap-student-pro", 2)
	if _, err := pool.Exec(ctx, `update products set price = 45000 where id = 'lap-student-pro'`); err != nil {
		t.Fatal(err)
	}

	// Simulates an API restart.
	if err := database.Seed(ctx, pool, true); err != nil {
		t.Fatalf("seed again: %v", err)
	}

	products, err := s.Products(ctx, "laptops")
	if err != nil {
		t.Fatal(err)
	}
	if len(products) != 1 || products[0].Stock != 2 || products[0].Price != 45000 {
		t.Fatalf("restart changed admin data: %+v", products)
	}
}

func TestSeedWithoutDemoProductsCreatesOnlyCategories(t *testing.T) {
	pool, _ := testDB(t)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `truncate products, categories cascade`); err != nil {
		t.Fatal(err)
	}
	if err := database.Seed(ctx, pool, false); err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, pool, "categories"); got != 6 {
		t.Fatalf("categories = %d, want 6", got)
	}
	if got := countRows(t, pool, "products"); got != 0 {
		t.Fatalf("products = %d, want 0 when demo products are disabled", got)
	}
}

func TestEmptyListsEncodeAsArrays(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `truncate products cascade`); err != nil {
		t.Fatal(err)
	}

	products, err := s.Products(ctx, "")
	if err != nil || products == nil {
		t.Fatalf("Products() = %v, %v; want empty non-nil slice", products, err)
	}
	orders, err := s.Orders(ctx)
	if err != nil || orders == nil {
		t.Fatalf("Orders() = %v, %v; want empty non-nil slice", orders, err)
	}
	requests, err := s.ServiceRequests(ctx)
	if err != nil || requests == nil {
		t.Fatalf("ServiceRequests() = %v, %v; want empty non-nil slice", requests, err)
	}
}

func TestCreateOrderReservesStockAndSnapshotsPrice(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	before := stockOf(t, pool, "lap-student-pro")
	created, err := s.CreateOrder(ctx, order(item("lap-student-pro", 2), item("dock-business-usbc", 1)))
	if err != nil {
		t.Fatalf("create order: %v", err)
	}

	if got := stockOf(t, pool, "lap-student-pro"); got != before-2 {
		t.Fatalf("laptop stock = %d, want %d", got, before-2)
	}
	if created.Status != "pending" || created.PaymentStatus != "pending" || created.FulfillmentStatus != "reserved" || !created.InventoryReserved {
		t.Fatalf("unexpected initial order state: %+v", created)
	}
	if created.TotalAmount != 2*48990+8990 {
		t.Fatalf("total = %d, want server-priced %d", created.TotalAmount, 2*48990+8990)
	}

	// A later price change must not alter the stored order.
	if _, err := pool.Exec(ctx, `update products set price = 1, name = 'Renamed' where id = 'lap-student-pro'`); err != nil {
		t.Fatal(err)
	}
	orders, err := s.Orders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 || len(orders[0].Items) != 2 {
		t.Fatalf("orders = %+v", orders)
	}
	first := orders[0].Items[0]
	if first.ProductName != "Student Performance Laptop" || first.UnitPrice != 48990 || orders[0].TotalAmount != 2*48990+8990 {
		t.Fatalf("order snapshot changed after catalogue edit: %+v", orders[0])
	}
}

func TestCreateOrderRollsBackWholeBasketWhenOneItemIsShort(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	setStock(t, pool, "lap-student-pro", 5)
	setStock(t, pool, "cam-creator-kit", 1)

	_, err := s.CreateOrder(ctx, order(item("lap-student-pro", 2), item("cam-creator-kit", 3)))
	if !errors.Is(err, store.ErrInsufficientStock) {
		t.Fatalf("err = %v, want ErrInsufficientStock", err)
	}
	if got := stockOf(t, pool, "lap-student-pro"); got != 5 {
		t.Fatalf("laptop stock = %d, want 5 (first item must be rolled back)", got)
	}
	if got := stockOf(t, pool, "cam-creator-kit"); got != 1 {
		t.Fatalf("camera stock = %d, want 1", got)
	}
	if countRows(t, pool, "orders") != 0 || countRows(t, pool, "order_items") != 0 {
		t.Fatal("a failed checkout left order rows behind")
	}
}

func TestCreateOrderCountsRepeatedProductLinesTogether(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	setStock(t, pool, "lap-student-pro", 3)
	_, err := s.CreateOrder(ctx, order(item("lap-student-pro", 2), item("lap-student-pro", 2)))
	if !errors.Is(err, store.ErrInsufficientStock) {
		t.Fatalf("err = %v, want ErrInsufficientStock for 4 units against stock 3", err)
	}
	if got := stockOf(t, pool, "lap-student-pro"); got != 3 {
		t.Fatalf("stock = %d, want 3", got)
	}
}

func TestCreateOrderUnknownOrInactiveProduct(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	if _, err := s.CreateOrder(ctx, order(item("does-not-exist", 1))); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown product err = %v, want ErrNotFound", err)
	}
	if _, err := pool.Exec(ctx, `update products set active = false where id = 'lap-student-pro'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateOrder(ctx, order(item("lap-student-pro", 1))); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("inactive product err = %v, want ErrNotFound", err)
	}
}

func TestConcurrentCheckoutsNeverOversell(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	const stock, buyers = 5, 25
	setStock(t, pool, "cam-creator-kit", stock)
	setStock(t, pool, "dock-business-usbc", 100)

	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded, shortages, other := 0, 0, []error{}
	for i := 0; i < buyers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// Alternate line order so lock ordering is exercised.
			items := []store.OrderItemInput{item("cam-creator-kit", 1), item("dock-business-usbc", 1)}
			if i%2 == 1 {
				items[0], items[1] = items[1], items[0]
			}
			_, err := s.CreateOrder(ctx, order(items...))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				succeeded++
			case errors.Is(err, store.ErrInsufficientStock):
				shortages++
			default:
				other = append(other, err)
			}
		}(i)
	}
	wg.Wait()

	if len(other) > 0 {
		t.Fatalf("unexpected errors (deadlock or connection busy?): %v", other)
	}
	if succeeded != stock || shortages != buyers-stock {
		t.Fatalf("succeeded=%d shortages=%d, want %d and %d", succeeded, shortages, stock, buyers-stock)
	}
	if got := stockOf(t, pool, "cam-creator-kit"); got != 0 {
		t.Fatalf("camera stock = %d, want 0", got)
	}
	if got := stockOf(t, pool, "dock-business-usbc"); got != 100-stock {
		t.Fatalf("dock stock = %d, want %d (failed baskets must not keep the dock)", got, 100-stock)
	}
}

func TestCancelReleasesStockExactlyOnce(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	setStock(t, pool, "lap-student-pro", 4)
	created, err := s.CreateOrder(ctx, order(item("lap-student-pro", 3)))
	if err != nil {
		t.Fatal(err)
	}
	if got := stockOf(t, pool, "lap-student-pro"); got != 1 {
		t.Fatalf("after order stock = %d, want 1", got)
	}

	cancelled, err := s.UpdateOrderStatus(ctx, created.ID, "cancelled")
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if cancelled.Status != "cancelled" || cancelled.FulfillmentStatus != "cancelled" || cancelled.InventoryReserved {
		t.Fatalf("cancelled order state = %+v", cancelled)
	}
	if len(cancelled.Items) != 1 {
		t.Fatalf("cancelled order should include its items, got %+v", cancelled.Items)
	}
	if got := stockOf(t, pool, "lap-student-pro"); got != 4 {
		t.Fatalf("after cancel stock = %d, want 4", got)
	}

	// Repeating the cancel (double click, retry) must not add stock again.
	if _, err := s.UpdateOrderStatus(ctx, created.ID, "cancelled"); err != nil {
		t.Fatalf("repeat cancel: %v", err)
	}
	if _, err := s.UpdateOrderFulfillmentStatus(ctx, created.ID, "cancelled"); err != nil {
		t.Fatalf("repeat fulfilment cancel: %v", err)
	}
	if got := stockOf(t, pool, "lap-student-pro"); got != 4 {
		t.Fatalf("after repeated cancel stock = %d, want 4", got)
	}

	// A cancelled order cannot be reopened (that would need stock to be reserved again).
	if _, err := s.UpdateOrderStatus(ctx, created.ID, "confirmed"); !errors.Is(err, store.ErrInvalidTransition) {
		t.Fatalf("reopen err = %v, want ErrInvalidTransition", err)
	}
}

func TestConcurrentCancelsReleaseStockOnce(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	setStock(t, pool, "print-office-tank", 10)
	created, err := s.CreateOrder(ctx, order(item("print-office-tank", 4)))
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var err error
			if i%2 == 0 {
				_, err = s.UpdateOrderStatus(ctx, created.ID, "cancelled")
			} else {
				_, err = s.UpdateOrderFulfillmentStatus(ctx, created.ID, "cancelled")
			}
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent cancel: %v", err)
		}
	}

	if got := stockOf(t, pool, "print-office-tank"); got != 10 {
		t.Fatalf("stock = %d, want 10 (released exactly once)", got)
	}
}

func TestFulfilmentCancelAlsoCancelsOrderAndReleasesStock(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	setStock(t, pool, "ups-printer-pc", 6)
	created, err := s.CreateOrder(ctx, order(item("ups-printer-pc", 2)))
	if err != nil {
		t.Fatal(err)
	}

	updated, err := s.UpdateOrderFulfillmentStatus(ctx, created.ID, "cancelled")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "cancelled" || updated.InventoryReserved {
		t.Fatalf("fulfilment cancel must cancel the order and release stock: %+v", updated)
	}
	if got := stockOf(t, pool, "ups-printer-pc"); got != 6 {
		t.Fatalf("stock = %d, want 6", got)
	}
}

func TestDeliveredAndCompletedOrdersKeepStockAndCannotBeCancelled(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	setStock(t, pool, "pc-gaming-build", 5)
	created, err := s.CreateOrder(ctx, order(item("pc-gaming-build", 1)))
	if err != nil {
		t.Fatal(err)
	}

	for _, step := range []string{"packed", "shipped", "delivered"} {
		if _, err := s.UpdateOrderFulfillmentStatus(ctx, created.ID, step); err != nil {
			t.Fatalf("fulfilment %s: %v", step, err)
		}
	}
	delivered, err := s.UpdateOrderStatus(ctx, created.ID, "completed")
	if err != nil {
		t.Fatal(err)
	}
	if delivered.InventoryReserved {
		t.Fatal("delivered/completed order should no longer be marked as a reservation")
	}

	if _, err := s.UpdateOrderStatus(ctx, created.ID, "cancelled"); !errors.Is(err, store.ErrInvalidTransition) {
		t.Fatalf("cancel completed err = %v, want ErrInvalidTransition", err)
	}
	if _, err := s.UpdateOrderFulfillmentStatus(ctx, created.ID, "shipped"); !errors.Is(err, store.ErrInvalidTransition) {
		t.Fatalf("fulfilment backwards err = %v, want ErrInvalidTransition", err)
	}
	if got := stockOf(t, pool, "pc-gaming-build"); got != 4 {
		t.Fatalf("stock = %d, want 4 (sold unit must stay out of stock)", got)
	}
}

func TestPaymentStatusRules(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()

	created, err := s.CreateOrder(ctx, order(item("dock-business-usbc", 1)))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.UpdateOrderPaymentStatus(ctx, created.ID, "refunded"); !errors.Is(err, store.ErrInvalidTransition) {
		t.Fatalf("pending→refunded err = %v, want ErrInvalidTransition", err)
	}
	for _, step := range []string{"failed", "pending", "paid", "refunded"} {
		if _, err := s.UpdateOrderPaymentStatus(ctx, created.ID, step); err != nil {
			t.Fatalf("payment → %s: %v", step, err)
		}
	}
	if _, err := s.UpdateOrderPaymentStatus(ctx, created.ID, "paid"); !errors.Is(err, store.ErrInvalidTransition) {
		t.Fatalf("refunded→paid err = %v, want ErrInvalidTransition", err)
	}
	if _, err := s.UpdateOrderStatus(ctx, 999999, "confirmed"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown order err = %v, want ErrNotFound", err)
	}
}

func TestProductCreateAndUpdateNoLongerUpsert(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()

	input := store.ProductInput{ID: "lap-student-pro", Name: "Overwrite attempt", Category: "laptops", Price: 1, Stock: 1}
	if _, err := s.CreateProduct(ctx, input); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("create duplicate err = %v, want ErrConflict", err)
	}
	if _, err := s.UpdateProduct(ctx, "brand-new-id", input); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update unknown err = %v, want ErrNotFound", err)
	}
	input.ID = "new-item"
	input.Category = "no-such-category"
	if _, err := s.CreateProduct(ctx, input); !errors.Is(err, store.ErrInvalidReference) {
		t.Fatalf("bad category err = %v, want ErrInvalidReference", err)
	}
}

func TestCartQuantitiesAndRemoval(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()

	cart, err := s.CreateCart(ctx, store.CartInput{SessionID: "integration"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if cart, err = s.AddCartItem(ctx, cart.ID, store.CartItemInput{ProductID: "dock-business-usbc", Quantity: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if len(cart.Items) != 1 || cart.Items[0].Quantity != 2 || cart.TotalAmount != 2*8990 {
		t.Fatalf("cart after two adds = %+v", cart)
	}
	if cart, err = s.UpdateCartItem(ctx, cart.ID, "dock-business-usbc", 0); err != nil {
		t.Fatal(err)
	}
	if len(cart.Items) != 0 || cart.TotalAmount != 0 {
		t.Fatalf("cart after quantity 0 = %+v", cart)
	}
	if _, err := s.AddCartItem(ctx, cart.ID, store.CartItemInput{ProductID: "nope", Quantity: 1}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown product err = %v, want ErrNotFound", err)
	}
}

func TestLoginRolesAndSessions(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()

	// Verified Google login listed as admin.
	admin, err := s.Login(ctx, store.LoginInput{Name: "Owner", Email: "owner@example.com", Provider: "google", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	if admin.User.Role != "admin" {
		t.Fatalf("role = %q, want admin", admin.User.Role)
	}

	// A local (unverified) login with the same email must not rename the account, change its
	// provider or create an admin-capable session.
	local, err := s.Login(ctx, store.LoginInput{Name: "Impostor", Email: "owner@example.com", Provider: "local"})
	if err != nil {
		t.Fatal(err)
	}
	if local.User.Name != "Owner" || local.User.Provider != "google" {
		t.Fatalf("local login took over the Google account: %+v", local.User)
	}
	session, err := s.SessionUser(ctx, local.Token)
	if err != nil {
		t.Fatal(err)
	}
	if session.SessionProvider != "local" {
		t.Fatalf("session provider = %q, want local", session.SessionProvider)
	}

	// Later Google login without a configured role must not demote.
	again, err := s.Login(ctx, store.LoginInput{Name: "Owner", Email: "owner@example.com", Provider: "google"})
	if err != nil {
		t.Fatal(err)
	}
	if again.User.Role != "admin" {
		t.Fatalf("role after plain re-login = %q, want admin", again.User.Role)
	}

	// Role change via admin API, then logout removes the session.
	updated, err := s.UpdateUserRole(ctx, admin.User.ID, "staff")
	if err != nil || updated.Role != "staff" {
		t.Fatalf("update role = %+v, %v", updated, err)
	}
	if err := s.DeleteSession(ctx, admin.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionUser(ctx, admin.Token); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("session after logout err = %v, want ErrNotFound", err)
	}
	if _, err := s.UpdateUserRole(ctx, 999999, "staff"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown user err = %v, want ErrNotFound", err)
	}
}

func TestServiceRequestLifecycle(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()

	created, err := s.CreateServiceRequest(ctx, store.ServiceRequestInput{
		CustomerName:  "Customer",
		CustomerEmail: "customer@example.com",
		CategoryID:    "printers",
		IssueSummary:  "Paper jam",
	})
	if err != nil || created.Status != "new" {
		t.Fatalf("create = %+v, %v", created, err)
	}
	updated, err := s.UpdateServiceRequestStatus(ctx, created.ID, "in_progress")
	if err != nil || updated.Status != "in_progress" {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	if _, err := s.CreateServiceRequest(ctx, store.ServiceRequestInput{
		CustomerName: "C", CustomerEmail: "c@example.com", CategoryID: "fridges", IssueSummary: "x",
	}); !errors.Is(err, store.ErrInvalidReference) {
		t.Fatalf("bad category err = %v, want ErrInvalidReference", err)
	}
}
