package store_test

// PostgreSQL integration tests for migrations, idempotent checkout, reservation expiry,
// gateway payments, customer history and product images. Run with TEST_DATABASE_URL set
// (see postgres_integration_test.go).

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"mms-backend-api/internal/database"
	"mms-backend-api/internal/store"
)

func expirePast(t *testing.T, pool *pgxpool.Pool, orderID int64) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`update orders set reservation_expires_at = now() - interval '1 minute' where id = $1`, orderID); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationsAreVersionedAndRunOnce(t *testing.T) {
	pool, _ := testDB(t)
	ctx := context.Background()

	// testDB already migrated; running again must be a no-op.
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	migrations, err := database.Migrations()
	if err != nil {
		t.Fatal(err)
	}
	if len(migrations) < 2 || migrations[0].Version != "001_initial" {
		t.Fatalf("unexpected migrations: %+v", migrations)
	}
	if got := countRows(t, pool, "schema_migrations"); got != len(migrations) {
		t.Fatalf("schema_migrations rows = %d, want %d", got, len(migrations))
	}

	// A database created before versioning (tables present, no history) upgrades cleanly.
	if _, err := pool.Exec(ctx, `delete from schema_migrations`); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate legacy database: %v", err)
	}
	if got := countRows(t, pool, "schema_migrations"); got != len(migrations) {
		t.Fatalf("after legacy upgrade rows = %d, want %d", got, len(migrations))
	}
}

func TestIdempotencyKeyReturnsFirstOrder(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	input := order(item("lap-student-pro", 2))
	input.IdempotencyKey = "checkout-1"
	first, err := s.CreateOrder(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if first.Replayed {
		t.Fatal("first submission must not be marked replayed")
	}
	second, err := s.CreateOrder(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Replayed || second.ID != first.ID || len(second.Items) != 1 {
		t.Fatalf("replay = %+v, want order %d", second, first.ID)
	}
	if got := stockOf(t, pool, "lap-student-pro"); got != 6 {
		t.Fatalf("stock = %d, want 6 (reserved once)", got)
	}

	// Same key from another email is refused.
	other := input
	other.CustomerEmail = "someone-else@example.com"
	if _, err := s.CreateOrder(ctx, other); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("other email err = %v, want ErrConflict", err)
	}

	// Ten simultaneous submissions with one key create one order.
	burst := order(item("dock-business-usbc", 1))
	burst.IdempotencyKey = "double-click"
	var wg sync.WaitGroup
	ids := make(chan int64, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			created, err := s.CreateOrder(ctx, burst)
			if err != nil {
				t.Errorf("burst: %v", err)
				return
			}
			ids <- created.ID
		}()
	}
	wg.Wait()
	close(ids)
	unique := map[int64]bool{}
	for id := range ids {
		unique[id] = true
	}
	if len(unique) != 1 {
		t.Fatalf("burst created %d orders, want 1", len(unique))
	}
	if got := stockOf(t, pool, "dock-business-usbc"); got != 13 {
		t.Fatalf("dock stock = %d, want 13", got)
	}
}

func TestUnpaidReservationsExpire(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	withTTL := func(productID string) store.OrderInput {
		in := order(item(productID, 1))
		in.ReservationTTL = time.Hour
		return in
	}

	unpaid, err := s.CreateOrder(ctx, withTTL("cam-creator-kit"))
	if err != nil {
		t.Fatal(err)
	}
	if unpaid.ReservationExpiresAt == nil || unpaid.ReservationExpiresAt.Before(time.Now().Add(50*time.Minute)) {
		t.Fatalf("expiry not set about an hour ahead: %v", unpaid.ReservationExpiresAt)
	}
	paid, _ := s.CreateOrder(ctx, withTTL("pc-gaming-build"))
	confirmed, _ := s.CreateOrder(ctx, withTTL("print-office-tank"))
	notYet, _ := s.CreateOrder(ctx, withTTL("ups-printer-pc"))
	noTTL, _ := s.CreateOrder(ctx, order(item("lap-student-pro", 1)))
	if noTTL.ReservationExpiresAt != nil {
		t.Fatal("orders without a TTL must never expire")
	}

	if _, err := s.UpdateOrderPaymentStatus(ctx, paid.ID, "paid"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateOrderStatus(ctx, confirmed.ID, "confirmed"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{unpaid.ID, paid.ID, confirmed.ID} {
		expirePast(t, pool, id)
	}

	expired, err := s.ExpireReservations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(expired) != 1 || expired[0] != unpaid.ID {
		t.Fatalf("expired = %v, want only order %d", expired, unpaid.ID)
	}
	if got := stockOf(t, pool, "cam-creator-kit"); got != 5 {
		t.Fatalf("camera stock = %d, want 5 (released)", got)
	}
	for product, want := range map[string]int{"pc-gaming-build": 2, "print-office-tank": 9, "ups-printer-pc": 5} {
		if got := stockOf(t, pool, product); got != want {
			t.Fatalf("%s stock = %d, want %d (still reserved)", product, got, want)
		}
	}

	orders, err := s.Orders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range orders {
		if o.ID == unpaid.ID {
			if o.Status != "cancelled" || o.FulfillmentStatus != "cancelled" || o.InventoryReserved ||
				!strings.Contains(o.SettlementNotes, "Reservation expired") {
				t.Fatalf("expired order = %+v", o)
			}
		}
		if o.ID == notYet.ID && o.Status != "pending" {
			t.Fatalf("order not yet due was changed: %+v", o)
		}
	}

	// Running again releases nothing more.
	again, err := s.ExpireReservations(ctx)
	if err != nil || len(again) != 0 {
		t.Fatalf("second run = %v, %v", again, err)
	}
	if got := stockOf(t, pool, "cam-creator-kit"); got != 5 {
		t.Fatalf("camera stock after second run = %d, want 5", got)
	}
}

func TestGatewayPaymentRecording(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	in := order(item("lap-student-pro", 1))
	in.PaymentMethod = "razorpay"
	in.ReservationTTL = 30 * time.Minute
	created, err := s.CreateOrder(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	withGateway, err := s.SetOrderGatewayOrderID(ctx, created.ID, "razorpay", "order_A")
	if err != nil || withGateway.GatewayOrderID != "order_A" {
		t.Fatalf("set gateway id = %+v, %v", withGateway, err)
	}
	// The first gateway order id is kept.
	if again, _ := s.SetOrderGatewayOrderID(ctx, created.ID, "razorpay", "order_B"); again.GatewayOrderID != "order_A" {
		t.Fatalf("gateway id overwritten: %q", again.GatewayOrderID)
	}

	base := store.GatewayPayment{Provider: "razorpay", GatewayOrderID: "order_A", Currency: "INR", AmountPaise: int64(created.TotalAmount) * 100}
	wrongAmount := base
	wrongAmount.Status, wrongAmount.PaymentID, wrongAmount.AmountPaise = "paid", "pay_short", 200
	if _, err := s.RecordGatewayPayment(ctx, wrongAmount); !errors.Is(err, store.ErrPaymentMismatch) {
		t.Fatalf("wrong amount returned %v", err)
	}
	wrongOrder := base
	wrongOrder.Status, wrongOrder.PaymentID, wrongOrder.StoreOrderID = "paid", "pay_wrong", created.ID+1
	if _, err := s.RecordGatewayPayment(ctx, wrongOrder); !errors.Is(err, store.ErrPaymentMismatch) {
		t.Fatalf("wrong store order returned %v", err)
	}
	if _, err := s.UpdateOrderPaymentStatus(ctx, created.ID, "paid"); !errors.Is(err, store.ErrGatewayManaged) {
		t.Fatalf("manual status override returned %v", err)
	}
	base.PaymentID, base.Status = "pay_fail", "failed"
	failed, err := s.RecordGatewayPayment(ctx, base)
	if err != nil || failed.PaymentStatus != "failed" {
		t.Fatalf("failed payment = %+v, %v", failed, err)
	}
	base.PaymentID, base.Status = "pay_ok", "paid"
	paid, err := s.RecordGatewayPayment(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if paid.PaymentStatus != "paid" || paid.TransactionID != "pay_ok" || paid.PaymentReference != "order_A" ||
		paid.PaymentProvider != "razorpay" || paid.ReservationExpiresAt != nil {
		t.Fatalf("paid order = %+v", paid)
	}
	// Late "failed" and duplicate "paid" reports change nothing.
	for _, event := range [][2]string{{"failed", "pay_late"}, {"paid", "pay_ok"}} {
		base.Status, base.PaymentID = event[0], event[1]
		again, err := s.RecordGatewayPayment(ctx, base)
		if err != nil || again.PaymentStatus != "paid" || again.TransactionID != "pay_ok" {
			t.Fatalf("after late %s: %+v, %v", event[0], again, err)
		}
	}
	if _, err := s.RecordGatewayPayment(ctx, store.GatewayPayment{Provider: "razorpay", GatewayOrderID: "order_missing", PaymentID: "x", Status: "paid"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown gateway order err = %v", err)
	}

	// Paid after the reservation expired: recorded, with a refund note for staff.
	late, _ := s.CreateOrder(ctx, in)
	if _, err := s.SetOrderGatewayOrderID(ctx, late.ID, "razorpay", "order_LATE"); err != nil {
		t.Fatal(err)
	}
	expirePast(t, pool, late.ID)
	if _, err := s.ExpireReservations(ctx); err != nil {
		t.Fatal(err)
	}
	base.GatewayOrderID, base.PaymentID, base.Status = "order_LATE", "pay_late", "paid"
	afterCancel, err := s.RecordGatewayPayment(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	if afterCancel.Status != "cancelled" || afterCancel.PaymentStatus != "paid" || !strings.Contains(afterCancel.SettlementNotes, "refund") {
		t.Fatalf("late payment order = %+v", afterCancel)
	}

	// Webhook event ids are remembered.
	if seen, _ := s.PaymentEventSeen(ctx, "evt_1"); seen {
		t.Fatal("event seen before recording")
	}
	if err := s.RecordPaymentEvent(ctx, "evt_1", "razorpay", "payment.captured", &created.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordPaymentEvent(ctx, "evt_1", "razorpay", "payment.captured", &created.ID); err != nil {
		t.Fatalf("recording twice: %v", err)
	}
	if seen, _ := s.PaymentEventSeen(ctx, "evt_1"); !seen {
		t.Fatal("event not remembered")
	}
}

func TestCustomerHistory(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()

	owner, err := s.Login(ctx, store.LoginInput{Name: "Owner", Email: "owner@example.com", Provider: "google"})
	if err != nil {
		t.Fatal(err)
	}
	ownerID := owner.User.ID

	// Signed in, different contact email on the form: linked by user id.
	signedIn := order(item("dock-business-usbc", 1))
	signedIn.UserID = &ownerID
	signedIn.CustomerEmail = "office@example.com"
	linked, _ := s.CreateOrder(ctx, signedIn)

	// Guest order under the verified email (case differs): matched by email.
	guest := order(item("dock-business-usbc", 1))
	guest.CustomerEmail = "OWNER@example.com"
	byEmail, _ := s.CreateOrder(ctx, guest)

	// Somebody else's order.
	stranger, _ := s.CreateOrder(ctx, order(item("dock-business-usbc", 1)))

	orders, err := s.CustomerOrders(ctx, ownerID, "owner@example.com")
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]bool{}
	for _, o := range orders {
		got[o.ID] = true
		if len(o.Items) != 1 || o.CreatedAt.IsZero() {
			t.Fatalf("history order missing items or date: %+v", o)
		}
	}
	if !got[linked.ID] || !got[byEmail.ID] || got[stranger.ID] || len(orders) != 2 {
		t.Fatalf("history = %v (linked %d, byEmail %d, stranger %d)", got, linked.ID, byEmail.ID, stranger.ID)
	}

	ticket, err := s.CreateServiceRequest(ctx, store.ServiceRequestInput{
		CustomerName: "Owner", CustomerEmail: "repairs@example.com", IssueSummary: "Laptop fan", UserID: &ownerID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateServiceRequest(ctx, store.ServiceRequestInput{
		CustomerName: "Other", CustomerEmail: "other@example.com", IssueSummary: "Printer",
	}); err != nil {
		t.Fatal(err)
	}
	tickets, err := s.CustomerServiceRequests(ctx, ownerID, "owner@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(tickets) != 1 || tickets[0].ID != ticket.ID || tickets[0].CreatedAt.IsZero() {
		t.Fatalf("tickets = %+v", tickets)
	}

	// Carts remember the signed-in user.
	cart, err := s.CreateCart(ctx, store.CartInput{SessionID: "cart-session-owner-123", UserID: &ownerID})
	if err != nil || cart.SessionID != "cart-session-owner-123" {
		t.Fatalf("cart = %+v, %v", cart, err)
	}
}

func TestProductImageAndDetail(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()

	created, err := s.CreateProduct(ctx, store.ProductInput{
		ID: "cam-photo", Name: "Camera With Photo", Category: "cameras", Price: 1000, Stock: 2,
		ImageURL: "/assets/products/cam-photo.jpg",
		Catalog:  &store.ProductCatalog{IcecatID: 12, Brand: "Example", PartCode: "CAM-12", GTINs: []string{}},
	})
	if err != nil || created.ImageURL != "/assets/products/cam-photo.jpg" {
		t.Fatalf("create = %+v, %v", created, err)
	}
	updated, err := s.UpdateProduct(ctx, "cam-photo", store.ProductInput{
		Name: "Camera With Photo", Category: "cameras", Price: 1000, Stock: 2,
		ImageURL: "https://cdn.example.com/cam.jpg",
	})
	if err != nil || updated.ImageURL != "https://cdn.example.com/cam.jpg" {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	detail, err := s.ProductByID(ctx, "cam-photo")
	if err != nil || detail.ImageURL != "https://cdn.example.com/cam.jpg" || detail.Catalog == nil || detail.Catalog.PartCode != "CAM-12" {
		t.Fatalf("detail = %+v, %v", detail, err)
	}
	if _, err := pool.Exec(ctx, `update products set active = false where id = 'cam-photo'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProductByID(ctx, "cam-photo"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("inactive product err = %v, want ErrNotFound", err)
	}
}
