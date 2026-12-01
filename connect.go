package poketo

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"time"
)

// Connect account statuses.
const (
	AccountStatusPending = "pending"
	AccountStatusActive  = "active"
	AccountStatusRevoked = "revoked"
)

// ConnectAccount is a platform user's own Poketo account linked to your project. Bill for it with
// Invoices.Create(…, WithAccount(account.ID)).
type ConnectAccount struct {
	Object      string `json:"object"`
	ID          string `json:"id"` // acct_…
	ReferenceID string `json:"referenceId"`
	Email       string `json:"email"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	// KYCVerified must be true before live invoices can be created for the account.
	KYCVerified bool `json:"kycVerified"`
	// OnboardingURL is a single-use link (7 days) to send the user to while the account is pending.
	OnboardingURL string     `json:"onboardingUrl,omitempty"`
	LinkedAt      *time.Time `json:"linkedAt"`
	RevokedAt     *time.Time `json:"revokedAt"`
	RevokedBy     string     `json:"revokedBy"`
	CreatedAt     *time.Time `json:"createdAt"`
}

// ConnectAccountCreateParams creates (or returns) the account for one of your users.
type ConnectAccountCreateParams struct {
	// ReferenceID is your user's ID. The same ReferenceID returns the same account.
	ReferenceID string `json:"referenceId"`
	Email       string `json:"email,omitempty"`
	Name        string `json:"name,omitempty"`
}

// ConnectAccountListParams filters Connect accounts.
type ConnectAccountListParams struct {
	ListParams
	Status string
}

// ConnectAccountService handles /v1/connect/accounts. Connect must be enabled for the project by Poketo.
type ConnectAccountService struct{ c *Client }

// Create creates an account for a user and returns it with a fresh OnboardingURL while it is pending.
func (s *ConnectAccountService) Create(ctx context.Context, p *ConnectAccountCreateParams, opts ...RequestOption) (*ConnectAccount, error) {
	return doData[ConnectAccount](ctx, s.c, &request{method: http.MethodPost, path: "/connect/accounts", body: p, opts: opts})
}

// Get returns one account.
func (s *ConnectAccountService) Get(ctx context.Context, id string, opts ...RequestOption) (*ConnectAccount, error) {
	return doData[ConnectAccount](ctx, s.c, &request{
		method: http.MethodGet, path: pathID("/connect/accounts", id), opts: opts, idempotent: true,
	})
}

// List returns the project's accounts, newest first.
func (s *ConnectAccountService) List(ctx context.Context, p *ConnectAccountListParams, opts ...RequestOption) (*List[ConnectAccount], error) {
	q := url.Values{}
	if p != nil {
		p.ListParams.encode(q)
		setIf(q, "status", p.Status)
	}
	var out List[ConnectAccount]
	if err := s.c.do(ctx, &request{
		method: http.MethodGet, path: "/connect/accounts", query: q, opts: opts, idempotent: true,
	}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListAll iterates over every account matching p.
func (s *ConnectAccountService) ListAll(ctx context.Context, p *ConnectAccountListParams, opts ...RequestOption) iter.Seq2[*ConnectAccount, error] {
	var base ConnectAccountListParams
	if p != nil {
		base = *p
	}
	return paginate(base.ListParams, func(lp ListParams) (*List[ConnectAccount], error) {
		q := base
		q.ListParams = lp
		return s.List(ctx, &q, opts...)
	})
}

// Delete unlinks an account. Existing invoices are unaffected.
func (s *ConnectAccountService) Delete(ctx context.Context, id string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{
		method: http.MethodDelete, path: pathID("/connect/accounts", id), opts: opts, idempotent: true,
	}, nil)
}
