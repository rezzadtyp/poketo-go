package poketo

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"time"
)

// Member statuses.
const (
	MemberStatusPending   = "pending" // never paid
	MemberStatusActive    = "active"
	MemberStatusExpiring  = "expiring" // ends within 7 days
	MemberStatusExpired   = "expired"
	MemberStatusCancelled = "cancelled"
)

// Membership is a membership product with tiers of 1, 3, 6 or 12 months.
type Membership struct {
	Object       string           `json:"object"` // membership_product
	ID           string           `json:"id"`     // mbp_…
	Title        string           `json:"title"`
	Description  string           `json:"description"`
	URL          string           `json:"url"` // join page
	Active       bool             `json:"active"`
	Tiers        []MembershipTier `json:"tiers"`
	Benefits     []string         `json:"benefits"`
	CustomFields []CustomField    `json:"customFields"`
	MaxMembers   *int             `json:"maxMembers"`
	// Stats are for the key's environment.
	Stats     *MembershipStats `json:"stats,omitempty"`
	CreatedAt *time.Time       `json:"createdAt"`
}

// MembershipStats counts a membership's members and revenue.
type MembershipStats struct {
	Active   int   `json:"active"`
	Expiring int   `json:"expiring"`
	Expired  int   `json:"expired"`
	Revenue  int64 `json:"revenue"`
}

// MembershipTier is one plan of a membership.
type MembershipTier struct {
	// ID (mbt_…) is set in responses; send it in updates to keep an existing tier.
	ID           string `json:"id,omitempty"`
	Name         string `json:"name"`
	Price        int64  `json:"price"`        // at least 10,000
	PeriodMonths int    `json:"periodMonths"` // 1, 3, 6 or 12
	// PriceUSDC is the optional crypto price (trial).
	PriceUSDC *float64 `json:"priceUsdc,omitempty"`
	// Active is set in responses; send false in an update to retire a tier.
	Active *bool `json:"active,omitempty"`
}

// Member is a subscriber of a membership. Membership webhooks carry the same object.
type Member struct {
	Object    string `json:"object"` // "member", or "membership" in webhooks
	ID        string `json:"id"`     // mem_…
	ProductID string `json:"productId"`
	Product   *struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"product,omitempty"`
	Environment string          `json:"environment"`
	Status      string          `json:"status"`
	Email       string          `json:"email"`
	Name        string          `json:"name"`
	Phone       string          `json:"phone"`
	Note        string          `json:"note"`
	Tier        *MembershipTier `json:"tier"`
	StartedAt   *time.Time      `json:"startedAt"`
	ExpiresAt   *time.Time      `json:"expiresAt"`
	// Answers are the member's answers to the membership's custom fields.
	Answers   []CustomFieldAnswer `json:"answers,omitempty"`
	TotalPaid int64               `json:"totalPaid"`
	Payments  int                 `json:"payments"`
	CreatedAt *time.Time          `json:"createdAt,omitempty"`
}

// MembershipCreateParams creates a membership.
type MembershipCreateParams struct {
	Title        string           `json:"title"`
	Tiers        []MembershipTier `json:"tiers"` // 1–5
	Description  string           `json:"description,omitempty"`
	Benefits     []string         `json:"benefits,omitempty"` // up to 10
	CustomFields []CustomField    `json:"customFields,omitempty"`
	MaxMembers   *int             `json:"maxMembers,omitempty"`
}

// MembershipUpdateParams changes a membership. Tiers must be the complete list; include IDs of tiers to keep.
type MembershipUpdateParams struct {
	Title        *string          `json:"title,omitempty"`
	Tiers        []MembershipTier `json:"tiers,omitempty"`
	Description  *string          `json:"description,omitempty"`
	Benefits     []string         `json:"benefits,omitempty"`
	CustomFields []CustomField    `json:"customFields,omitempty"`
	MaxMembers   Nullable[int]    `json:"maxMembers,omitzero"`
	// Active false closes sign-ups.
	Active *bool `json:"active,omitempty"`
}

// MembershipCheckoutParams signs a customer up (or renews an existing member with the same email).
type MembershipCheckoutParams struct {
	// TierID may be empty when the membership has only one active tier.
	TierID   string   `json:"tierId,omitempty"`
	Customer Customer `json:"customer"`
	// Answers to the membership's custom fields, keyed by CustomField.Key (f1, f2, …).
	Answers          map[string]string `json:"answers,omitempty"`
	ExpiresInMinutes int               `json:"expiresInMinutes,omitempty"`
	RedirectURL      string            `json:"redirectUrl,omitempty"`
	Metadata         map[string]any    `json:"metadata,omitempty"`
}

// MembershipCheckout is a member and the invoice that activates or renews them.
type MembershipCheckout struct {
	Member  Member  `json:"member"`
	Invoice Invoice `json:"invoice"`
}

// MemberListParams filters a membership's members.
type MemberListParams struct {
	ListParams
	Status string
	// Query searches email, name and phone.
	Query string
}

// MemberAddParams adds a member who paid outside Poketo. They are active immediately.
type MemberAddParams struct {
	Name      string     `json:"name"`
	Email     string     `json:"email"`
	TierID    string     `json:"tierId"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	Phone     string     `json:"phone,omitempty"`
	Note      string     `json:"note,omitempty"`
}

// MemberUpdateParams changes a member. Months (1, 3, 6, 12) extends from the end date; ExpiresAt sets it.
type MemberUpdateParams struct {
	Months    int        `json:"months,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	TierID    string     `json:"tierId,omitempty"`
	Note      *string    `json:"note,omitempty"`
	// Status MemberStatusCancelled stops the member (open invoices are cancelled); MemberStatusActive restores it.
	Status string `json:"status,omitempty"`
}

// MemberRenewalParams creates a renewal invoice.
type MemberRenewalParams struct {
	TierID string `json:"tierId,omitempty"`
	// SendEmail emails the renewal link (live only).
	SendEmail        *bool          `json:"sendEmail,omitempty"`
	ExpiresInMinutes int            `json:"expiresInMinutes,omitempty"`
	RedirectURL      string         `json:"redirectUrl,omitempty"`
	Metadata         map[string]any `json:"metadata,omitempty"`
}

// MembershipService handles /v1/memberships.
type MembershipService struct{ c *Client }

// Create creates a membership; share its URL as the join page.
func (s *MembershipService) Create(ctx context.Context, p *MembershipCreateParams, opts ...RequestOption) (*Membership, error) {
	return doData[Membership](ctx, s.c, &request{method: http.MethodPost, path: "/memberships", body: p, opts: opts})
}

// Get returns one membership.
func (s *MembershipService) Get(ctx context.Context, id string, opts ...RequestOption) (*Membership, error) {
	return doData[Membership](ctx, s.c, &request{
		method: http.MethodGet, path: pathID("/memberships", id), opts: opts, idempotent: true,
	})
}

// List returns the project's memberships, newest first.
func (s *MembershipService) List(ctx context.Context, p *ListParams, opts ...RequestOption) (*List[Membership], error) {
	q := url.Values{}
	p.encode(q)
	var out List[Membership]
	if err := s.c.do(ctx, &request{
		method: http.MethodGet, path: "/memberships", query: q, opts: opts, idempotent: true,
	}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Update changes a membership.
func (s *MembershipService) Update(ctx context.Context, id string, p *MembershipUpdateParams, opts ...RequestOption) (*Membership, error) {
	return doData[Membership](ctx, s.c, &request{
		method: http.MethodPatch, path: pathID("/memberships", id), body: p, opts: opts,
	})
}

// Archive archives a membership; its open invoices are cancelled.
func (s *MembershipService) Archive(ctx context.Context, id string, opts ...RequestOption) error {
	return s.c.do(ctx, &request{
		method: http.MethodDelete, path: pathID("/memberships", id), opts: opts, idempotent: true,
	}, nil)
}

// Checkout signs a customer up and returns the member and the invoice to pay (send them to
// Invoice.PaymentURL). Store Member.ID with your user. An Idempotency-Key is generated unless one is given.
func (s *MembershipService) Checkout(ctx context.Context, id string, p *MembershipCheckoutParams, opts ...RequestOption) (*MembershipCheckout, error) {
	return doData[MembershipCheckout](ctx, s.c, &request{
		method: http.MethodPost, path: pathID("/memberships", id, "/checkout"), body: p, opts: opts, autoIdempotency: true,
	})
}

// ListMembers returns one page of a membership's members.
func (s *MembershipService) ListMembers(ctx context.Context, id string, p *MemberListParams, opts ...RequestOption) (*List[Member], error) {
	q := url.Values{}
	if p != nil {
		p.ListParams.encode(q)
		setIf(q, "status", p.Status)
		setIf(q, "q", p.Query)
	}
	var out List[Member]
	if err := s.c.do(ctx, &request{
		method: http.MethodGet, path: pathID("/memberships", id, "/members"), query: q, opts: opts, idempotent: true,
	}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListAllMembers iterates over every member matching p.
func (s *MembershipService) ListAllMembers(ctx context.Context, id string, p *MemberListParams, opts ...RequestOption) iter.Seq2[*Member, error] {
	var base MemberListParams
	if p != nil {
		base = *p
	}
	return paginate(base.ListParams, func(lp ListParams) (*List[Member], error) {
		q := base
		q.ListParams = lp
		return s.ListMembers(ctx, id, &q, opts...)
	})
}

// AddMember adds a member who paid elsewhere.
func (s *MembershipService) AddMember(ctx context.Context, id string, p *MemberAddParams, opts ...RequestOption) (*Member, error) {
	return doData[Member](ctx, s.c, &request{
		method: http.MethodPost, path: pathID("/memberships", id, "/members"), body: p, opts: opts,
	})
}

// MemberService handles /v1/members.
type MemberService struct{ c *Client }

// Get returns one member.
func (s *MemberService) Get(ctx context.Context, id string, opts ...RequestOption) (*Member, error) {
	return doData[Member](ctx, s.c, &request{
		method: http.MethodGet, path: pathID("/members", id), opts: opts, idempotent: true,
	})
}

// Update extends, moves, annotates, cancels or reactivates a member.
func (s *MemberService) Update(ctx context.Context, id string, p *MemberUpdateParams, opts ...RequestOption) (*Member, error) {
	return doData[Member](ctx, s.c, &request{
		method: http.MethodPatch, path: pathID("/members", id), body: p, opts: opts,
	})
}

// Renew returns a renewal invoice for the member's tier (an open one is reused) or for p.TierID.
func (s *MemberService) Renew(ctx context.Context, id string, p *MemberRenewalParams, opts ...RequestOption) (*Invoice, error) {
	if p == nil {
		p = &MemberRenewalParams{}
	}
	return doData[Invoice](ctx, s.c, &request{
		method: http.MethodPost, path: pathID("/members", id, "/renewal"), body: p, opts: opts,
	})
}
