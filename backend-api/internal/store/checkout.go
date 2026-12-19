package store

import "context"

type CheckoutAddress struct {
	Line1   string `json:"line1"`
	Line2   string `json:"line2,omitempty"`
	City    string `json:"city"`
	State   string `json:"state"`
	PINCode string `json:"pinCode"`
}

type CheckoutBilling struct {
	Address      CheckoutAddress `json:"address"`
	BusinessName string          `json:"businessName,omitempty"`
	GSTIN        string          `json:"gstin,omitempty"`
}

type CheckoutDetails struct {
	Mode                 string           `json:"mode"`
	RecipientName        string           `json:"recipientName"`
	Phone                string           `json:"phone"`
	Address              *CheckoutAddress `json:"address,omitempty"`
	Landmark             string           `json:"landmark,omitempty"`
	DeliveryInstructions string           `json:"deliveryInstructions,omitempty"`
	Billing              *CheckoutBilling `json:"billing,omitempty"`
}

func (s *PostgresStore) CheckoutProfile(ctx context.Context, userID int64) (*CheckoutDetails, error) {
	var profile *CheckoutDetails
	err := s.pool.QueryRow(ctx, `select checkout_profile from users where id = $1`, userID).Scan(&profile)
	return profile, err
}

func (s *PostgresStore) SaveCheckoutProfile(ctx context.Context, userID int64, profile *CheckoutDetails) error {
	tag, err := s.pool.Exec(ctx, `update users set checkout_profile = $2, updated_at = now() where id = $1`, userID, profile)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
