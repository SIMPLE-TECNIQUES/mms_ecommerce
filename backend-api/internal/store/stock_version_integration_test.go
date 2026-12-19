package store_test

import (
	"context"
	"errors"
	"testing"

	"mms-backend-api/internal/store"
)

func TestAdminStockEditRejectsCheckoutChanges(t *testing.T) {
	_, s := testDB(t)
	ctx := context.Background()
	product, err := s.ProductByID(ctx, "lap-student-pro")
	if err != nil {
		t.Fatal(err)
	}
	draft := store.ProductInput{
		Name: "Updated laptop", Category: product.Category, Price: product.Price,
		Stock: product.Stock, StockVersion: &product.StockVersion,
	}
	checkout, err := s.CreateOrder(ctx, order(item(product.ID, 2)))
	if err != nil {
		t.Fatal(err)
	}
	var conflict *store.StockConflict
	if _, err := s.UpdateProduct(ctx, product.ID, draft); !errors.As(err, &conflict) ||
		conflict.CurrentStock != product.Stock-2 || conflict.StockVersion <= product.StockVersion {
		t.Fatalf("stale save returned %v (%+v)", err, conflict)
	}
	current, err := s.ProductByID(ctx, product.ID)
	if err != nil || current.Name != product.Name || current.Stock != product.Stock-2 {
		t.Fatalf("rejected edit changed the product: %+v, %v", current, err)
	}
	draft.StockVersion = nil
	if _, err := s.UpdateProduct(ctx, product.ID, draft); !errors.As(err, &conflict) {
		t.Fatalf("unversioned stock overwrite returned %v", err)
	}
	if _, err := s.UpdateOrderStatus(ctx, checkout.ID, "cancelled"); err != nil {
		t.Fatal(err)
	}
	// Even though cancellation restores the original quantity, the old version is stale.
	draft.StockVersion = &product.StockVersion
	if _, err := s.UpdateProduct(ctx, product.ID, draft); !errors.As(err, &conflict) ||
		conflict.CurrentStock != product.Stock || conflict.StockVersion != product.StockVersion+2 {
		t.Fatalf("save after cancellation returned %v (%+v)", err, conflict)
	}
	draft.StockVersion = &conflict.StockVersion
	draft.Stock = conflict.CurrentStock + 1
	updated, err := s.UpdateProduct(ctx, product.ID, draft)
	if err != nil || updated.Name != draft.Name || updated.Stock != draft.Stock || updated.StockVersion != conflict.StockVersion+1 {
		t.Fatalf("reviewed stock update returned %+v, %v", updated, err)
	}
}
