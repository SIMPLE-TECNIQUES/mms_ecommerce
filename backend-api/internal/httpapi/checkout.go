package httpapi

import (
	"errors"
	"net/http"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"mms-backend-api/internal/store"
)

var (
	indianMobile = regexp.MustCompile(`^[6-9][0-9]{9}$`)
	indianPIN    = regexp.MustCompile(`^[1-9][0-9]{5}$`)
	gstinFormat  = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
)

func payOnDeliveryEnabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("PAY_ON_DELIVERY_ENABLED")), "true")
}

func (s *Server) checkoutProfile(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireVerifiedCustomer(w, r)
	if !ok {
		return
	}
	profile, err := s.store.CheckoutProfile(r.Context(), session.User.ID)
	if err != nil {
		writeStoreError(w, err, "could not load checkout profile")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) saveCheckoutProfile(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireVerifiedCustomer(w, r)
	if !ok {
		return
	}
	var profile store.CheckoutDetails
	if !decodeJSON(w, r, &profile, "invalid checkout profile") {
		return
	}
	if err := validateCheckoutDetails(&profile); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.SaveCheckoutProfile(r.Context(), session.User.ID, &profile); err != nil {
		writeStoreError(w, err, "could not save checkout profile")
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (s *Server) deleteCheckoutProfile(w http.ResponseWriter, r *http.Request) {
	session, ok := s.requireVerifiedCustomer(w, r)
	if !ok {
		return
	}
	if err := s.store.SaveCheckoutProfile(r.Context(), session.User.ID, nil); err != nil {
		writeStoreError(w, err, "could not remove checkout profile")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validateCheckoutDetails(details *store.CheckoutDetails) error {
	if details == nil {
		return errors.New("checkout details are required")
	}
	details.Mode = strings.TrimSpace(details.Mode)
	if details.Mode != "delivery" && details.Mode != "pickup" {
		return errors.New("choose delivery or store pickup")
	}
	details.RecipientName = strings.TrimSpace(details.RecipientName)
	if details.RecipientName == "" || utf8.RuneCountInString(details.RecipientName) > 100 {
		return errors.New("enter a recipient name of up to 100 characters")
	}
	details.Phone = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(strings.TrimSpace(details.Phone))
	details.Phone = strings.TrimPrefix(details.Phone, "+91")
	if !indianMobile.MatchString(details.Phone) {
		return errors.New("enter a valid 10-digit Indian mobile number")
	}
	details.Phone = "+91" + details.Phone
	if details.Mode == "delivery" {
		if err := validateCheckoutAddress(details.Address, "delivery"); err != nil {
			return err
		}
		details.Landmark = strings.TrimSpace(details.Landmark)
		details.DeliveryInstructions = strings.TrimSpace(details.DeliveryInstructions)
		if utf8.RuneCountInString(details.Landmark) > 120 || utf8.RuneCountInString(details.DeliveryInstructions) > 300 {
			return errors.New("landmarks are limited to 120 characters and delivery notes to 300")
		}
	} else {
		details.Address = nil
		details.Landmark = ""
		details.DeliveryInstructions = ""
	}
	if billing := details.Billing; billing != nil {
		if err := validateCheckoutAddress(&billing.Address, "billing"); err != nil {
			return err
		}
		billing.GSTIN = strings.ToUpper(strings.TrimSpace(billing.GSTIN))
		billing.BusinessName = strings.TrimSpace(billing.BusinessName)
		if (billing.GSTIN != "" || billing.BusinessName != "") &&
			(!gstinFormat.MatchString(billing.GSTIN) || billing.BusinessName == "" || utf8.RuneCountInString(billing.BusinessName) > 150) {
			return errors.New("enter a valid GSTIN and a registered business name of up to 150 characters")
		}
	}
	return nil
}

func validateCheckoutAddress(address *store.CheckoutAddress, label string) error {
	if address == nil {
		return errors.New(label + " address is required")
	}
	address.Line1 = strings.TrimSpace(address.Line1)
	address.Line2 = strings.TrimSpace(address.Line2)
	address.City = strings.TrimSpace(address.City)
	address.State = strings.TrimSpace(address.State)
	address.PINCode = strings.TrimSpace(address.PINCode)
	if address.Line1 == "" || address.City == "" || address.State == "" || !indianPIN.MatchString(address.PINCode) {
		return errors.New("enter the " + label + " street address, city, state and valid six-digit PIN code")
	}
	if utf8.RuneCountInString(address.Line1) > 150 || utf8.RuneCountInString(address.Line2) > 150 ||
		utf8.RuneCountInString(address.City) > 80 || utf8.RuneCountInString(address.State) > 80 {
		return errors.New(label + " address fields are too long")
	}
	return nil
}
