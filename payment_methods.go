package poketo

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// PaymentMethod is a way to pay, with its fee rule, limits and settlement time.
type PaymentMethod struct {
	Code      string `json:"code"` // QRIS, VA, CARD
	Name      string `json:"name"`
	Type      string `json:"type"` // qris, virtual_account, card
	FeePaidBy string `json:"feePaidBy"`
	Fee       Fee    `json:"fee"`
	Limits    struct {
		Min int64  `json:"min"`
		Max *int64 `json:"max"` // nil means no maximum
	} `json:"limits"`
	// Banks lists the Virtual Account banks.
	Banks []Bank `json:"banks,omitempty"`
	// SettlementDays is when funds become withdrawable; SettlementDayType is "working" or "calendar".
	SettlementDays    int    `json:"settlementDays"`
	SettlementDayType string `json:"settlementDayType"`
	// Enabled is false when the seller turned the method off in the dashboard.
	Enabled   *bool `json:"enabled,omitempty"`
	Available bool  `json:"available"`
	// Quote is set when an amount was given.
	Quote *Quote `json:"quote,omitempty"`
}

// Fee is a method's fee rule. The buyer pays platform + (gatewayPercent of total + gatewayFlat) × (1 + VAT).
type Fee struct {
	Platform struct {
		Percent float64 `json:"percent"`
		Min     int64   `json:"min"`
		Max     int64   `json:"max"`
	} `json:"platform"`
	GatewayPercent   float64 `json:"gatewayPercent"`
	GatewayFlat      int64   `json:"gatewayFlat"`
	GatewaySmallTier *struct {
		UpTo     int64  `json:"upTo"`
		Flat     int64  `json:"flat"`
		FlatFrom int64  `json:"flatFrom"`
		From     string `json:"from"`
	} `json:"gatewaySmallTier,omitempty"`
	VATPercentOnGatewayFee float64 `json:"vatPercentOnGatewayFee"`
}

// Bank is a Virtual Account bank.
type Bank struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Quote is what a buyer pays for an amount with one method.
type Quote struct {
	Amount      int64 `json:"amount"`
	PlatformFee int64 `json:"platformFee"`
	GatewayFee  int64 `json:"gatewayFee"`
	TotalAmount int64 `json:"totalAmount"`
}

// PaymentMethodListParams optionally quotes the buyer's total for an amount.
type PaymentMethodListParams struct {
	Amount int64
}

// PaymentMethodService handles /v1/payment-methods.
type PaymentMethodService struct{ c *Client }

// List returns the payment methods. With WithAccount, that Connect account's settings apply.
func (s *PaymentMethodService) List(ctx context.Context, p *PaymentMethodListParams, opts ...RequestOption) ([]PaymentMethod, error) {
	q := url.Values{}
	if p != nil && p.Amount > 0 {
		q.Set("amount", strconv.FormatInt(p.Amount, 10))
	}
	var out List[PaymentMethod]
	if err := s.c.do(ctx, &request{
		method: http.MethodGet, path: "/payment-methods", query: q, opts: opts, idempotent: true,
	}, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}
