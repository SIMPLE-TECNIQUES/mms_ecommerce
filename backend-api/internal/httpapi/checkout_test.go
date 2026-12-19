package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"mms-backend-api/internal/store"
)

func TestCheckoutRequiresDeliveryDetailsAndExpectedTotal(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{}
	server := NewServer(fake)
	for name, payload := range map[string]string{
		"missing details": strings.Replace(orderJSON("pay_later"), `"checkoutDetails": {"mode":"pickup","recipientName":"Customer","phone":"9876543210"},`, "", 1),
		"missing address": strings.Replace(orderJSON("pay_later"), `"pickup"`, `"delivery"`, 1),
		"invalid phone":   strings.Replace(orderJSON("pay_later"), `9876543210`, `123`, 1),
		"missing total":   strings.Replace(orderJSON("pay_later"), `"expectedTotal": 100,`, "", 1),
		"pickup COD":      orderJSON("cash_on_delivery"),
	} {
		t.Run(name, func(t *testing.T) {
			response := serve(server, http.MethodPost, "/api/orders", payload, nil)
			if response.Code != http.StatusBadRequest || fake.orderIn.CheckoutDetails != nil {
				t.Fatalf("rejected checkout reached the store or returned %d: %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestCheckoutProfileRequiresVerifiedSession(t *testing.T) {
	clearAdminEnv(t)
	fake := &fakeStore{sessions: map[string]store.SessionUser{
		"local":  {User: store.User{ID: 5}, SessionProvider: "local"},
		"google": {User: store.User{ID: 5}, SessionProvider: "google"},
	}}
	server := NewServer(fake)
	const path = "/api/me/checkout-profile"
	const profile = `{"mode":"delivery","recipientName":"Sample Recipient","phone":"+91 98765 43210","address":{"line1":"1 Example Street","city":"Chennai","state":"Tamil Nadu","pinCode":"600001"}}`
	local := map[string]string{"Authorization": "Bearer local"}
	verified := map[string]string{"Authorization": "Bearer google"}
	if got := serve(server, http.MethodPut, path, profile, local); got.Code != http.StatusForbidden {
		t.Fatalf("local login saved a checkout profile: %d", got.Code)
	}
	if got := serve(server, http.MethodPut, path, profile, verified); got.Code != http.StatusOK || fake.checkoutProfile.Phone != "+919876543210" || fake.checkoutProfileUser != 5 {
		t.Fatalf("verified save failed: %d %s", got.Code, got.Body.String())
	}
	if got := serve(server, http.MethodGet, path, "", verified); got.Code != http.StatusOK || got.Header().Get("Cache-Control") != "no-store" || !strings.Contains(got.Body.String(), "600001") {
		t.Fatalf("verified load failed: %d %s", got.Code, got.Body.String())
	}
	if got := serve(server, http.MethodDelete, path, "", verified); got.Code != http.StatusNoContent || fake.checkoutProfile != nil {
		t.Fatalf("verified removal failed: %d", got.Code)
	}
}
