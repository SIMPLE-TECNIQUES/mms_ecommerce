package store_test

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"mms-backend-api/internal/store"
)

func TestMonthlyInventoryPreservesSalesAfterProductDeletion(t *testing.T) {
	pool, s := testDB(t)
	ctx := context.Background()
	input := store.ProductInput{Category: "laptops", Name: "Original laptop", Price: 5000, Stock: 4}
	product, err := s.CreateProduct(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^LAP-[0-9]{6,}$`).MatchString(product.ID) {
		t.Fatalf("generated ID = %q", product.ID)
	}
	created, err := s.CreateOrder(ctx, order(item(product.ID, 2)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateOrderPaymentStatus(ctx, created.ID, "paid"); err != nil {
		t.Fatal(err)
	}
	input.Name, input.Price, input.Stock = "Renamed laptop", 6000, 2
	if _, err := s.UpdateProduct(ctx, product.ID, input); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2025, 3, 1, 0, 0, 0, 0, time.UTC)
	end := start.AddDate(0, 1, 0)
	if _, err := pool.Exec(ctx, `update orders set created_at = $2 where id = $1`, created.ID, start); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `update product_stock_history set recorded_at = $2 where product_id = $1`, product.ID, start); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProduct(ctx, product.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ProductByID(ctx, product.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("archived listing still visible: %v", err)
	}
	if _, err := s.UpdateProduct(ctx, product.ID, input); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("updating deleted listing returned %v", err)
	}
	monthly, err := s.MonthlyInventory(ctx, start, end)
	if err != nil {
		t.Fatal(err)
	}
	if len(monthly.Sales) != 1 || monthly.Sales[0].ProductName != product.Name || monthly.Sales[0].UnitPrice != product.Price || monthly.Sales[0].Quantity != 2 {
		t.Fatalf("historical sale was lost or modified: %+v", monthly.Sales)
	}
	if len(monthly.Stock) != 1 || monthly.Stock[0].ProductName != input.Name || monthly.Stock[0].Available != 2 {
		t.Fatalf("wrong end-of-month stock: %+v", monthly.Stock)
	}
	recent, err := s.MonthlyInventory(ctx, end, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range recent.Stock {
		if entry.ProductID == product.ID {
			t.Fatalf("deleted listing still appears in current stock: %+v", entry)
		}
	}
}
