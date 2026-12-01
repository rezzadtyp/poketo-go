package poketo

import (
	"context"
	"encoding/json"
	"iter"
	"net/http"
	"net/url"
	"time"
)

// Invoice statuses: pending → paid | expired | cancelled; paid → refunded. A buyer who still pays an expired or
// cancelled invoice makes it paid.
const (
	InvoiceStatusPending   = "pending"
	InvoiceStatusPaid      = "paid"
	InvoiceStatusExpired   = "expired"
	InvoiceStatusCancelled = "cancelled"
	InvoiceStatusRefunded  = "refunded"
)

// Payment method codes.
const (
	MethodQRIS = "QRIS"
	MethodVA   = "VA"
	MethodCard = "CARD"
	// MethodAkulaku is PayLater, no longer offered since 27 November 2026; older invoices keep it.
	MethodAkulaku = "AKULAKU"
	// MethodCrypto is USDC/USDT (trial).
	MethodCrypto = "CRYPTO"
)

// Invoice purposes.
const (
	PurposeInvoice = "invoice"
	// PurposeDonation makes the payment page say "Dukungan untuk" / "Dari".
	PurposeDonation = "donation"
)

// Invoice is a bill for one buyer.
type Invoice struct {
	Object string `json:"object"`
	// ID is the invoice number, e.g. INV-PKT-20261022-12345.
	ID          string `json:"id"`
	ReferenceID string `json:"referenceId"`
	Environment string `json:"environment"`
	Status      string `json:"status"`
	// Amount is what the seller receives, in whole rupiah.
	Amount int64       `json:"amount"`
	Fees   InvoiceFees `json:"fees"`
	// TotalAmount is what the buyer pays. Before a method is chosen it is the QRIS estimate.
	TotalAmount int64  `json:"totalAmount"`
	Currency    string `json:"currency"`
	// PaymentMethod is empty until paid, then QRIS, VA, CARD, AKULAKU or CRYPTO.
	PaymentMethod string `json:"paymentMethod"`
	Purpose       string `json:"purpose"`
	// Account is the Connect account (acct_…) the invoice belongs to, empty without Connect.
	Account              string         `json:"account"`
	ApplicationFeeAmount int64          `json:"applicationFeeAmount"`
	Title                string         `json:"title"`
	Description          string         `json:"description"`
	MerchantName         string         `json:"merchantName"`
	Customer             *Customer      `json:"customer"`
	Items                []InvoiceItem  `json:"items"`
	Metadata             map[string]any `json:"metadata"`
	RedirectURL          string         `json:"redirectUrl"`
	PaymentURL           string         `json:"paymentUrl"`
	ExpiresAt            *time.Time     `json:"expiresAt"`
	PaidAt               *time.Time     `json:"paidAt"`
	RefundedAt           *time.Time     `json:"refundedAt"`
	CreatedAt            *time.Time     `json:"createdAt"`

	// Set on invoices from a payment link.
	PaymentLinkID  string `json:"paymentLinkId,omitempty"`
	Quantity       int    `json:"quantity,omitempty"`
	DiscountAmount int64  `json:"discountAmount,omitempty"`
	// CustomFields holds the buyer's answers to a payment link's custom fields, as returned by the API.
	CustomFields json.RawMessage `json:"customFields,omitempty"`

	// MemberID is set on membership invoices.
	MemberID string `json:"memberId,omitempty"`

	// Crypto payments (trial).
	AmountUSDC *float64       `json:"amountUsdc,omitempty"`
	Crypto     *CryptoPayment `json:"crypto,omitempty"`
}

// InvoiceFees splits the buyer's service fee.
type InvoiceFees struct {
	Platform int64 `json:"platform"`
	Gateway  int64 `json:"gateway"`
}

// InvoiceItem is a line on an invoice.
type InvoiceItem struct {
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
	Price    int64  `json:"price"`
	// Total is Quantity × Price, set in responses.
	Total int64 `json:"total,omitempty"`
}

// CryptoPayment describes an invoice paid in crypto.
type CryptoPayment struct {
	Currency string      `json:"currency"` // USDC or USDT
	Network  string      `json:"network"`  // base or bsc
	Amount   json.Number `json:"amount"`
	TxHash   string      `json:"txHash"`
	From     string      `json:"from"`
}

// InvoiceCreateParams creates an invoice.
type InvoiceCreateParams struct {
	// Amount is what you receive, at least 10,000. Required.
	Amount int64 `json:"amount"`
	// ReferenceID is your order ID (1–64 characters: letters, digits, . _ : -). Creating an invoice with an existing
	// ReferenceID returns the first invoice instead of a new one.
	ReferenceID string    `json:"referenceId,omitempty"`
	Title       string    `json:"title,omitempty"`
	Description string    `json:"description,omitempty"`
	Customer    *Customer `json:"customer,omitempty"`
	// Items (up to 50) must add up to Amount.
	Items []InvoiceItem `json:"items,omitempty"`
	// ExpiresInMinutes is 5–43200 (default 1440).
	ExpiresInMinutes int `json:"expiresInMinutes,omitempty"`
	// RedirectURL is an https:// URL the buyer returns to after paying.
	RedirectURL string `json:"redirectUrl,omitempty"`
	// Metadata has up to 20 keys with string (≤ 500 chars), number, boolean or null values, 4 KB in total.
	Metadata     map[string]any `json:"metadata,omitempty"`
	MerchantName string         `json:"merchantName,omitempty"`
	// Purpose is PurposeInvoice (default) or PurposeDonation.
	Purpose string `json:"purpose,omitempty"`
	// ApplicationFeeAmount is the platform's commission, 0 ≤ fee < Amount. Only with WithAccount (Connect).
	ApplicationFeeAmount int64 `json:"applicationFeeAmount,omitempty"`
	// AmountUSDC is a trial USD price (0.10–1000) for buyers outside Indonesia paying in crypto. Live keys only.
	AmountUSDC *float64 `json:"amountUsdc,omitempty"`
}

// InvoiceListParams filters a list of invoices (newest first).
type InvoiceListParams struct {
	ListParams
	Status string
	// CreatedFrom and CreatedTo are ISO 8601 dates or times; a date alone covers 00:00–23:59 WIB.
	CreatedFrom   string
	CreatedTo     string
	PaymentLinkID string
}

func (p *InvoiceListParams) query() url.Values {
	q := url.Values{}
	if p == nil {
		return q
	}
	p.ListParams.encode(q)
	setIf(q, "status", p.Status)
	setIf(q, "createdFrom", p.CreatedFrom)
	setIf(q, "createdTo", p.CreatedTo)
	setIf(q, "paymentLinkId", p.PaymentLinkID)
	return q
}

// InvoiceSimulateParams settles a sandbox invoice.
type InvoiceSimulateParams struct {
	// Result is InvoiceStatusPaid or InvoiceStatusExpired.
	Result string `json:"result"`
	// PaymentMethod is MethodQRIS, MethodVA or MethodCard for a paid result.
	PaymentMethod string `json:"paymentMethod,omitempty"`
}

// InvoiceStatusCheck is the result of CheckStatus.
type InvoiceStatusCheck struct {
	Invoice *Invoice `json:"data"`
	Check   struct {
		Checked        bool   `json:"checked"`
		ProviderStatus string `json:"providerStatus"`
	} `json:"check"`
}

// InvoiceService handles /v1/invoices.
type InvoiceService struct{ c *Client }

// Create creates an invoice; send the buyer to its PaymentURL. An Idempotency-Key is generated unless one is given
// with WithIdempotencyKey, so retries never create a second invoice. Use WithAccount to bill for a Connect account.
func (s *InvoiceService) Create(ctx context.Context, p *InvoiceCreateParams, opts ...RequestOption) (*Invoice, error) {
	return doData[Invoice](ctx, s.c, &request{
		method: http.MethodPost, path: "/invoices", body: p, opts: opts, autoIdempotency: true,
	})
}

// Get returns one invoice by Poketo ID (INV-PKT-…) or by your ReferenceID.
func (s *InvoiceService) Get(ctx context.Context, id string, opts ...RequestOption) (*Invoice, error) {
	return doData[Invoice](ctx, s.c, &request{
		method: http.MethodGet, path: pathID("/invoices", id), opts: opts, idempotent: true,
	})
}

// List returns one page of invoices, newest first.
func (s *InvoiceService) List(ctx context.Context, p *InvoiceListParams, opts ...RequestOption) (*List[Invoice], error) {
	var out List[Invoice]
	err := s.c.do(ctx, &request{
		method: http.MethodGet, path: "/invoices", query: p.query(), opts: opts, idempotent: true,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListAll iterates over every invoice matching p, fetching pages as needed.
//
//	for inv, err := range client.Invoices.ListAll(ctx, &poketo.InvoiceListParams{Status: poketo.InvoiceStatusPaid}) {
//		if err != nil { return err }
//		…
//	}
func (s *InvoiceService) ListAll(ctx context.Context, p *InvoiceListParams, opts ...RequestOption) iter.Seq2[*Invoice, error] {
	var base InvoiceListParams
	if p != nil {
		base = *p
	}
	return paginate(base.ListParams, func(lp ListParams) (*List[Invoice], error) {
		q := base
		q.ListParams = lp
		return s.List(ctx, &q, opts...)
	})
}

// Cancel cancels a pending invoice. Other statuses fail with CodeInvoiceNotPending. Never retried.
func (s *InvoiceService) Cancel(ctx context.Context, id string, opts ...RequestOption) (*Invoice, error) {
	return doData[Invoice](ctx, s.c, &request{
		method: http.MethodPost, path: pathID("/invoices", id, "/cancel"), opts: opts, noRetry: true,
	})
}

// CheckStatus asks the payment provider for the latest status and settles the invoice if it was paid. At most
// once per 10 seconds per invoice; sandbox invoices come back unchanged.
func (s *InvoiceService) CheckStatus(ctx context.Context, id string, opts ...RequestOption) (*InvoiceStatusCheck, error) {
	var out InvoiceStatusCheck
	err := s.c.do(ctx, &request{
		method: http.MethodPost, path: pathID("/invoices", id, "/check-status"), opts: opts, idempotent: true,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Simulate pays or expires a sandbox invoice and sends its webhook. Live keys get CodeSandboxOnly. Never retried.
func (s *InvoiceService) Simulate(ctx context.Context, id string, p *InvoiceSimulateParams, opts ...RequestOption) (*Invoice, error) {
	return doData[Invoice](ctx, s.c, &request{
		method: http.MethodPost, path: pathID("/invoices", id, "/simulate"), body: p, opts: opts, noRetry: true,
	})
}

// CustomFieldAnswers decodes CustomFields, the buyer's answers on a payment-link invoice.
func (inv *Invoice) CustomFieldAnswers() ([]CustomFieldAnswer, error) {
	if len(inv.CustomFields) == 0 || string(inv.CustomFields) == "null" {
		return nil, nil
	}
	var out []CustomFieldAnswer
	if err := json.Unmarshal(inv.CustomFields, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func setIf(q url.Values, k, v string) {
	if v != "" {
		q.Set(k, v)
	}
}
