package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"mms-backend-api/internal/database"
	"mms-backend-api/internal/httpapi"
	"mms-backend-api/internal/store"
)

func main() {
	address := env("HTTP_ADDR", "127.0.0.1:8080")
	if err := httpapi.ValidateAdminConfig(address); err != nil {
		log.Fatalf("admin configuration: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := database.Config{
		DatabaseURL: env("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/mms_commerce?sslmode=disable"),
	}

	pool, err := database.Connect(ctx, cfg)
	if err != nil {
		log.Fatalf("connect database: %v", err)
	}
	defer pool.Close()

	if err := database.Migrate(ctx, pool); err != nil {
		log.Fatalf("migrate database: %v", err)
	}

	// Categories are always ensured. Demo products are inserted only if missing; set
	// SEED_DEMO_PRODUCTS=false for a production catalogue with no sample items.
	demoProducts := !strings.EqualFold(strings.TrimSpace(os.Getenv("SEED_DEMO_PRODUCTS")), "false")
	if err := database.Seed(ctx, pool, demoProducts); err != nil {
		log.Fatalf("seed database: %v", err)
	}

	postgresStore := store.NewPostgresStore(pool)
	api := httpapi.NewServer(postgresStore)
	if api.RazorpayEnabled() {
		log.Printf("Razorpay online payment is enabled")
	} else {
		log.Printf("Razorpay online payment is off (set RAZORPAY_KEY_ID and RAZORPAY_KEY_SECRET to enable)")
	}

	// Release stock held by unpaid orders whose reservation time has passed.
	go expireReservations(ctx, postgresStore)
	server := &http.Server{
		Addr:              address,
		Handler:           api.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()

	log.Printf("MMS backend API listening on %s", server.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("listen: %v", err)
	}
	log.Printf("MMS backend API stopped")
}

func expireReservations(ctx context.Context, s *store.PostgresStore) {
	run := func() {
		runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		expired, err := s.ExpireReservations(runCtx)
		if err != nil && ctx.Err() == nil {
			log.Printf("expire reservations: %v", err)
		}
		if len(expired) > 0 {
			log.Printf("released stock for %d unpaid order(s) past their reservation time: %v", len(expired), expired)
		}
	}

	run()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

func env(key string, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}
