package store_test

import (
	"context"
	"errors"
	"testing"

	"mms-backend-api/internal/store"
)

func TestOrderKeepsCheckoutSnapshotAndRejectsStaleTotal(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()
	account, err := s.Login(ctx, store.LoginInput{Name: "Sample Buyer", Email: "buyer@example.com", Provider: "google"})
	if err != nil {
		t.Fatal(err)
	}
	details := &store.CheckoutDetails{Mode: "delivery", RecipientName: "Sample Recipient", Phone: "+919876543210",
		Address: &store.CheckoutAddress{Line1: "1 Example Street", City: "Chennai", State: "Tamil Nadu", PINCode: "600001"}}
	if err := s.SaveCheckoutProfile(ctx, account.User.ID, details); err != nil {
		t.Fatal(err)
	}
	users, err := s.Users(ctx)
	if err != nil || len(users) != 1 || users[0].CheckoutProfile == nil || users[0].CheckoutProfile.Phone != details.Phone {
		t.Fatalf("saved profile missing from admin users: %v", err)
	}
	session, err := s.SessionUser(ctx, account.Token)
	if err != nil || session.User.CheckoutProfile != nil {
		t.Fatalf("ordinary session response exposed the private profile: %v", err)
	}

	input := order(item("lap-student-pro", 1))
	input.CustomerEmail, input.UserID, input.CheckoutDetails = account.User.Email, &account.User.ID, details
	price := 1
	input.ExpectedTotal = &price
	if _, err := s.CreateOrder(ctx, input); !errors.Is(err, store.ErrOrderPriceChanged) {
		t.Fatalf("stale total returned %v", err)
	}
	if got := stockOf(t, pool, "lap-student-pro"); got != 8 {
		t.Fatalf("rejected order reserved stock: %d left", got)
	}
	price = 48990
	created, err := s.CreateOrder(ctx, input)
	if err != nil || created.CheckoutDetails == nil {
		t.Fatalf("order snapshot was not created: %v", err)
	}
	if err := s.SaveCheckoutProfile(ctx, account.User.ID, nil); err != nil {
		t.Fatal(err)
	}
	profile, err := s.CheckoutProfile(ctx, account.User.ID)
	if err != nil || profile != nil {
		t.Fatalf("saved profile was not removed: %v", err)
	}
	orders, err := s.CustomerOrders(ctx, account.User.ID, account.User.Email)
	if err != nil || len(orders) != 1 || orders[0].CheckoutDetails == nil || orders[0].CheckoutDetails.Address.PINCode != "600001" {
		t.Fatalf("order snapshot was not retained: %v", err)
	}
}
