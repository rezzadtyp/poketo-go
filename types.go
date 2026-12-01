package poketo

import (
	"encoding/json"
	"iter"
	"net/url"
	"strconv"
)

// Environments.
const (
	EnvironmentSandbox = "sandbox"
	EnvironmentLive    = "live"
)

// Customer is the buyer on an invoice.
type Customer struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
	Phone string `json:"phone,omitempty"`
}

// List is one page of a list endpoint.
type List[T any] struct {
	Data []T `json:"data"`
	// HasMore is true when more results follow; request the next page with Offset += len(Data).
	HasMore bool `json:"hasMore"`
}

// ListParams pages through a list. Limit is 1–100 (20 by default).
type ListParams struct {
	Limit  int
	Offset int
}

func (p *ListParams) encode(q url.Values) {
	if p == nil {
		return
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Offset > 0 {
		q.Set("offset", strconv.Itoa(p.Offset))
	}
}

// paginate walks every page, calling fetch with increasing offsets.
func paginate[T any](start ListParams, fetch func(ListParams) (*List[T], error)) iter.Seq2[*T, error] {
	return func(yield func(*T, error) bool) {
		p := start
		for {
			page, err := fetch(p)
			if err != nil {
				yield(nil, err)
				return
			}
			for i := range page.Data {
				if !yield(&page.Data[i], nil) {
					return
				}
			}
			if !page.HasMore || len(page.Data) == 0 {
				return
			}
			p.Offset += len(page.Data)
		}
	}
}

// CustomField is an extra question on a payment link or membership sign-up page.
type CustomField struct {
	// Key (f1, f2, …) is assigned by Poketo; answers are keyed by it.
	Key   string `json:"key,omitempty"`
	Label string `json:"label"`
	// Type is CustomFieldText, CustomFieldPhone or CustomFieldSelect.
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Options  []string `json:"options,omitempty"` // 2–10 options for select
}

// CustomFieldAnswer is a buyer's or member's answer to a custom field.
type CustomFieldAnswer struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// Custom field types.
const (
	CustomFieldText   = "text"
	CustomFieldPhone  = "phone"
	CustomFieldSelect = "select"
)

// Nullable is a request field that can be left out, set to a value, or explicitly set to JSON null, which PATCH
// endpoints use to clear a value (for example a payment link's Amount or StockLimit).
type Nullable[T any] struct {
	value T
	null  bool
	set   bool
}

// Value sets a Nullable field to v.
func Value[T any](v T) Nullable[T] { return Nullable[T]{value: v, set: true} }

// Null sets a Nullable field to JSON null.
func Null[T any]() Nullable[T] { return Nullable[T]{null: true, set: true} }

// IsZero reports whether the field is unset, so `omitzero` leaves it out of the request.
func (n Nullable[T]) IsZero() bool { return !n.set }

// Get returns the value and whether it is set and not null.
func (n Nullable[T]) Get() (T, bool) { return n.value, n.set && !n.null }

// MarshalJSON implements json.Marshaler.
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	if !n.set || n.null {
		return []byte("null"), nil
	}
	return json.Marshal(n.value)
}
