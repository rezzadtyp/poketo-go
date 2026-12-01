package poketo

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"time"
)

// PaymentLink is a reusable link that many buyers can pay. Each payment becomes an invoice with PaymentLinkID.
type PaymentLink struct {
	Object      string `json:"object"`
	ID          string `json:"id"` // plink_…
	URL         string `json:"url"`
	Environment string `json:"environment"`
	Active      bool   `json:"active"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Amount is the fixed price; nil when the buyer enters the amount between MinAmount and MaxAmount.
	Amount              *int64        `json:"amount"`
	MinAmount           *int64        `json:"minAmount"`
	MaxAmount           *int64        `json:"maxAmount"`
	AskEmail            bool          `json:"askEmail"`
	RedirectURL         string        `json:"redirectUrl"`
	MerchantName        string        `json:"merchantName"`
	AllowQuantity       bool          `json:"allowQuantity"`
	MaxQuantity         int           `json:"maxQuantity"`
	StockLimit          *int          `json:"stockLimit"` // nil means unlimited
	StockLeft           *int          `json:"stockLeft"`
	CustomFields        []CustomField `json:"customFields"`
	AfterPaymentMessage string        `json:"afterPaymentMessage"`
	PaidCount           int           `json:"paidCount"`
	PaidAmount          int64         `json:"paidAmount"`
	CreatedAt           *time.Time    `json:"createdAt"`
}

// PaymentLinkCreateParams creates a payment link. Set Amount for a fixed price, or MinAmount/MaxAmount to let the
// buyer enter the amount (10,000–10,000,000 by default).
type PaymentLinkCreateParams struct {
	Title       string `json:"title"`
	Amount      int64  `json:"amount,omitempty"`
	MinAmount   int64  `json:"minAmount,omitempty"`
	MaxAmount   int64  `json:"maxAmount,omitempty"`
	Description string `json:"description,omitempty"`
	// AskEmail defaults to true.
	AskEmail     *bool  `json:"askEmail,omitempty"`
	RedirectURL  string `json:"redirectUrl,omitempty"`
	MerchantName string `json:"merchantName,omitempty"`
	// AllowQuantity lets the buyer pick 1–MaxQuantity units (fixed amount only; MaxQuantity 1–100, default 10).
	AllowQuantity bool `json:"allowQuantity,omitempty"`
	MaxQuantity   int  `json:"maxQuantity,omitempty"`
	// StockLimit is how many units can be sold (0–1,000,000); leave unset for unlimited.
	StockLimit *int `json:"stockLimit,omitempty"`
	// CustomFields are up to 5 extra questions.
	CustomFields []CustomField `json:"customFields,omitempty"`
	// AfterPaymentMessage is shown after payment (≤ 500 characters).
	AfterPaymentMessage string `json:"afterPaymentMessage,omitempty"`
}

// PaymentLinkUpdateParams changes a payment link. Unset fields are left alone.
type PaymentLinkUpdateParams struct {
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	// Amount: Null[int64]() turns the link into a buyer-entered amount.
	Amount       Nullable[int64] `json:"amount,omitzero"`
	MinAmount    *int64          `json:"minAmount,omitempty"`
	MaxAmount    *int64          `json:"maxAmount,omitempty"`
	AskEmail     *bool           `json:"askEmail,omitempty"`
	RedirectURL  *string         `json:"redirectUrl,omitempty"`
	MerchantName *string         `json:"merchantName,omitempty"`
	// Active false disables the link.
	Active        *bool `json:"active,omitempty"`
	AllowQuantity *bool `json:"allowQuantity,omitempty"`
	MaxQuantity   *int  `json:"maxQuantity,omitempty"`
	// StockLimit: Null[int]() removes the limit.
	StockLimit          Nullable[int] `json:"stockLimit,omitzero"`
	CustomFields        []CustomField `json:"customFields,omitempty"`
	AfterPaymentMessage *string       `json:"afterPaymentMessage,omitempty"`
}

// PaymentLinkService handles /v1/payment-links.
type PaymentLinkService struct{ c *Client }

// Create creates a payment link; share its URL.
func (s *PaymentLinkService) Create(ctx context.Context, p *PaymentLinkCreateParams, opts ...RequestOption) (*PaymentLink, error) {
	return doData[PaymentLink](ctx, s.c, &request{method: http.MethodPost, path: "/payment-links", body: p, opts: opts})
}

// Get returns one payment link, including StockLeft.
func (s *PaymentLinkService) Get(ctx context.Context, id string, opts ...RequestOption) (*PaymentLink, error) {
	return doData[PaymentLink](ctx, s.c, &request{
		method: http.MethodGet, path: pathID("/payment-links", id), opts: opts, idempotent: true,
	})
}

// List returns active and inactive links in this project and environment, newest first.
func (s *PaymentLinkService) List(ctx context.Context, p *ListParams, opts ...RequestOption) (*List[PaymentLink], error) {
	q := url.Values{}
	p.encode(q)
	var out List[PaymentLink]
	if err := s.c.do(ctx, &request{
		method: http.MethodGet, path: "/payment-links", query: q, opts: opts, idempotent: true,
	}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListAll iterates over every payment link.
func (s *PaymentLinkService) ListAll(ctx context.Context, opts ...RequestOption) iter.Seq2[*PaymentLink, error] {
	return paginate(ListParams{}, func(lp ListParams) (*List[PaymentLink], error) { return s.List(ctx, &lp, opts...) })
}

// Update changes a payment link.
func (s *PaymentLinkService) Update(ctx context.Context, id string, p *PaymentLinkUpdateParams, opts ...RequestOption) (*PaymentLink, error) {
	return doData[PaymentLink](ctx, s.c, &request{
		method: http.MethodPatch, path: pathID("/payment-links", id), body: p, opts: opts,
	})
}

// Archive archives a payment link: its URL stops working, paid invoices remain.
func (s *PaymentLinkService) Archive(ctx context.Context, id string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{
		method: http.MethodDelete, path: pathID("/payment-links", id), opts: opts, idempotent: true,
	}, nil)
}
