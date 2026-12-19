package store

import (
	"errors"
	"fmt"
	"slices"
)

// Allowed status values. These match the option lists shown in the Angular admin page.
var (
	OrderStatuses       = []string{"pending", "confirmed", "packed", "shipped", "completed", "cancelled"}
	PaymentStatuses     = []string{"pending", "paid", "failed", "partially_refunded", "refunded"}
	FulfillmentStatuses = []string{"reserved", "packed", "shipped", "delivered", "cancelled"}
	ServiceStatuses     = []string{"new", "assigned", "in_progress", "waiting_customer", "resolved", "closed"}
	UserRoles           = []string{"customer", "staff", "admin"}
)

// ErrInvalidTransition is returned (wrapped in a TransitionError) when a status change is
// not allowed from the order's current state.
var ErrInvalidTransition = errors.New("invalid status transition")

type TransitionError struct {
	Field string
	From  string
	To    string
}

func (e *TransitionError) Error() string {
	return fmt.Sprintf("%s cannot change from %q to %q", e.Field, e.From, e.To)
}

func (e *TransitionError) Unwrap() error { return ErrInvalidTransition }

func ValidOrderStatus(status string) bool       { return slices.Contains(OrderStatuses, status) }
func ValidPaymentStatus(status string) bool     { return slices.Contains(PaymentStatuses, status) }
func ValidFulfillmentStatus(status string) bool { return slices.Contains(FulfillmentStatuses, status) }
func ValidServiceStatus(status string) bool     { return slices.Contains(ServiceStatuses, status) }
func ValidUserRole(role string) bool            { return slices.Contains(UserRoles, role) }

// orderStatusAllowed: forward-only along pending → confirmed → packed → shipped → completed.
// Steps may be skipped. Cancellation is allowed until the order is completed (a shipped order
// can be cancelled for a returned/RTO parcel). completed and cancelled are final.
func orderStatusAllowed(from, to string) bool {
	if from == to {
		return true
	}
	if from == "completed" || from == "cancelled" {
		return false
	}
	if to == "cancelled" {
		return true
	}
	return rank(OrderStatuses, to) > rank(OrderStatuses, from)
}

// fulfillmentStatusAllowed: forward-only along reserved → packed → shipped → delivered.
// Cancellation is allowed until delivered. delivered and cancelled are final.
// Legacy values such as "unfulfilled" rank below every allowed value.
func fulfillmentStatusAllowed(from, to string) bool {
	if from == to {
		return true
	}
	if from == "delivered" || from == "cancelled" {
		return false
	}
	if to == "cancelled" {
		return true
	}
	return rank(FulfillmentStatuses, to) > rank(FulfillmentStatuses, from)
}

// paymentStatusAllowed: pending → paid/failed, failed → pending/paid,
// paid → partially_refunded/refunded, partially_refunded → refunded. refunded is final.
// Recording a status never moves money; it is a manual record. Razorpay refunds started from
// Admin (POST /api/admin/orders/{id}/refunds) set these statuses automatically.
func paymentStatusAllowed(from, to string) bool {
	if from == to {
		return true
	}
	switch from {
	case "pending":
		return to == "paid" || to == "failed"
	case "failed":
		return to == "pending" || to == "paid"
	case "paid":
		return to == "refunded" || to == "partially_refunded"
	case "partially_refunded":
		return to == "refunded"
	case "refunded":
		return false
	default:
		// Unknown legacy value: allow moving to any valid status.
		return true
	}
}

func rank(list []string, value string) int {
	return slices.Index(list, value)
}
