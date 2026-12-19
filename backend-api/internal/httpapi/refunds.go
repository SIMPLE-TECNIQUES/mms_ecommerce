package httpapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"mms-backend-api/internal/payments"
	"mms-backend-api/internal/store"
)

const maxRefundReason = 500

type refundResponse struct {
	Order   *store.Order `json:"order,omitempty"`
	Refund  store.Refund `json:"refund"`
	Message string       `json:"message,omitempty"`
	Error   string       `json:"error,omitempty"`
}

// createRefund refunds (part of) a Razorpay-paid order. Admin only, because it moves money.
//
//	POST /api/admin/orders/{id}/refunds  {"amount": 1500, "reason": "Returned unopened"}
//
// amount is in whole rupees; leave it out (or 0) to refund everything not yet refunded.
// Responses:
//
//	201  Razorpay accepted the refund (status pending or processed)
//	409  the order cannot be refunded (not paid online, nothing left, amount too high)
//	502  Razorpay refused the refund (the attempt is recorded as failed)
//	202  Razorpay did not answer; the refund may still happen and the webhook will report it
func (s *Server) createRefund(w http.ResponseWriter, r *http.Request) {
	if !s.razorpay.Enabled() {
		writeError(w, http.StatusServiceUnavailable, "online payment is not configured; return the money by the original payment method and set the payment status to refunded")
		return
	}
	id, ok := readPathID(w, r)
	if !ok {
		return
	}
	var input store.RefundInput
	if !decodeJSON(w, r, &input, "invalid refund json") {
		return
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if input.Amount < 0 {
		writeError(w, http.StatusBadRequest, "refund amount cannot be negative")
		return
	}
	if len(input.Reason) > maxRefundReason {
		writeError(w, http.StatusBadRequest, "refund reason must be at most 500 characters")
		return
	}
	input.RequestedBy = s.requester(r)

	refund, err := s.store.StartRefund(r.Context(), id, input)
	if err != nil {
		if errors.Is(err, store.ErrRefundNotAllowed) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeStoreError(w, err, "could not start the refund")
		return
	}

	notes := map[string]string{
		"mms_order_id":  strconv.FormatInt(id, 10),
		"mms_refund_id": strconv.FormatInt(refund.ID, 10),
	}
	if input.Reason != "" {
		reason := input.Reason
		if len(reason) > 250 {
			reason = reason[:250]
		}
		notes["reason"] = reason
	}
	gateway, err := s.razorpay.CreateRefund(r.Context(), refund.PaymentID, payments.RefundRequest{
		Amount:  int64(refund.Amount) * 100,
		Receipt: "mms-refund-" + strconv.FormatInt(refund.ID, 10),
		Notes:   notes,
	})

	// The gateway call has happened; record its result even if the browser has gone away.
	ctx := context.WithoutCancel(r.Context())

	var rejected *payments.RefundRejectedError
	switch {
	case errors.As(err, &rejected):
		order, failed, finishErr := s.store.FinishRefund(ctx, refund.ID, store.RefundResult{
			Status:        store.RefundFailed,
			FailureReason: rejected.Description,
		})
		if finishErr != nil {
			log.Printf("refund %d: could not record rejection: %v", refund.ID, finishErr)
			writeError(w, http.StatusBadGateway, "Razorpay refused the refund: "+rejected.Description)
			return
		}
		writeJSON(w, http.StatusBadGateway, refundResponse{Order: &order, Refund: failed, Error: "Razorpay refused the refund: " + rejected.Description})
	case err != nil:
		log.Printf("refund %d for order %d: outcome unknown: %v", refund.ID, id, err)
		writeJSON(w, http.StatusAccepted, refundResponse{
			Refund:  refund,
			Message: "Razorpay did not answer in time. The refund may still go through; its status updates automatically from the Razorpay webhook. Check the Razorpay dashboard before trying again.",
		})
	default:
		order, done, finishErr := s.store.FinishRefund(ctx, refund.ID, store.RefundResult{
			GatewayRefundID: gateway.ID,
			Status:          gateway.Status,
		})
		if finishErr != nil {
			log.Printf("refund %d (%s): accepted by Razorpay but not recorded: %v", refund.ID, gateway.ID, finishErr)
			writeJSON(w, http.StatusAccepted, refundResponse{
				Refund:  refund,
				Message: "Razorpay accepted the refund (" + gateway.ID + ") but it could not be saved here yet; the Razorpay webhook will record it.",
			})
			return
		}
		writeJSON(w, http.StatusCreated, refundResponse{Order: &order, Refund: done})
	}
}

// orderRefunds lists an order's refunds for the Admin orders screen.
func (s *Server) orderRefunds(w http.ResponseWriter, r *http.Request) {
	id, ok := readPathID(w, r)
	if !ok {
		return
	}
	refunds, err := s.store.OrderRefunds(r.Context(), id)
	if err != nil {
		writeStoreError(w, err, "could not load refunds")
		return
	}
	writeJSON(w, http.StatusOK, refunds)
}

// requester names who started an admin action, for the refund record.
func (s *Server) requester(r *http.Request) string {
	if s.hasLocalAdminToken(r) {
		return "local admin token"
	}
	if session := s.optionalSession(r); session != nil {
		return session.User.Email
	}
	return ""
}

// recordRefundEvent applies a refund.* webhook. It returns the order it touched, if any.
func (s *Server) recordRefundEvent(ctx context.Context, event payments.WebhookEvent) (*int64, error) {
	status := event.RefundStatus()
	entity := event.Payload.Refund.Entity
	if status == "" || entity.ID == "" {
		return nil, nil
	}
	mmsRefundID, _ := strconv.ParseInt(event.RefundNote("mms_refund_id"), 10, 64)
	order, err := s.store.RecordGatewayRefund(ctx, store.GatewayRefund{
		Provider:        "razorpay",
		GatewayRefundID: entity.ID,
		PaymentID:       entity.PaymentID,
		AmountPaise:     entity.Amount,
		Status:          status,
		MMSRefundID:     mmsRefundID,
	})
	if errors.Is(err, store.ErrNotFound) {
		// A refund for a payment that is not an MMS order. Acknowledge it.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &order.ID, nil
}
