package poketo

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Webhook event types.
const (
	EventInvoicePaid         = "invoice.paid"
	EventInvoiceExpired      = "invoice.expired"
	EventInvoiceCancelled    = "invoice.cancelled"
	EventInvoiceRefunded     = "invoice.refunded"
	EventMembershipActivated = "membership.activated"
	EventMembershipRenewed   = "membership.renewed"
	EventMembershipUpdated   = "membership.updated"
	EventMembershipCancelled = "membership.cancelled"
	EventMembershipExpired   = "membership.expired"
	EventAccountUpdated      = "account.updated"
	EventAccountRevoked      = "account.revoked"
	EventPing                = "ping"
)

// Webhook headers.
const (
	HeaderSignature = "Poketo-Signature"
	HeaderEvent     = "Poketo-Event"
	HeaderEventID   = "Poketo-Event-Id"
	HeaderDelivery  = "Poketo-Delivery"
)

// DefaultWebhookTolerance is how far a webhook's signed timestamp may be from now.
const DefaultWebhookTolerance = 5 * time.Minute

// maxWebhookBytes caps the body ParseWebhook reads.
const maxWebhookBytes = 1 << 20

// ErrInvalidSignature is returned (wrapped) when a webhook signature is missing, malformed, wrong or too old.
var ErrInvalidSignature = errors.New("poketo: invalid webhook signature")

// Event is a webhook delivery. Data holds the object: an invoice for invoice.*, a member for membership.*, and a
// Connect account for account.*.
type Event struct {
	// ID (evt_…) is the same on every retry; use it to deduplicate.
	ID          string          `json:"id"`
	Object      string          `json:"object"`
	Type        string          `json:"type"`
	Environment string          `json:"environment"`
	CreatedAt   time.Time       `json:"createdAt"`
	Data        json.RawMessage `json:"data"`
}

// Invoice decodes Data for invoice.* events.
func (e *Event) Invoice() (*Invoice, error) { return decodeEventData[Invoice](e, "invoice.") }

// Member decodes Data for membership.* events.
func (e *Event) Member() (*Member, error) { return decodeEventData[Member](e, "membership.") }

// Account decodes Data for account.* events.
func (e *Event) Account() (*ConnectAccount, error) {
	return decodeEventData[ConnectAccount](e, "account.")
}

func decodeEventData[T any](e *Event, prefix string) (*T, error) {
	if !strings.HasPrefix(e.Type, prefix) {
		return nil, fmt.Errorf("poketo: event %s is not a %s* event", e.Type, prefix)
	}
	var v T
	if err := json.Unmarshal(e.Data, &v); err != nil {
		return nil, fmt.Errorf("poketo: decode %s data: %w", e.Type, err)
	}
	return &v, nil
}

// VerifySignature checks a Poketo-Signature header ("t=<unix seconds>,v1=<hex>") against the raw body: v1 must be
// HMAC-SHA256 of "<t>.<body>" keyed with the whsec_… secret, and t must be within tolerance of now. A tolerance of
// 0 means DefaultWebhookTolerance.
func VerifySignature(payload []byte, header, secret string, tolerance time.Duration, now time.Time) error {
	if secret == "" {
		return errors.New("poketo: webhook secret is empty")
	}
	if tolerance <= 0 {
		tolerance = DefaultWebhookTolerance
	}
	var ts string
	var sigs [][]byte
	for part := range strings.SplitSeq(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			ts = v
		case "v1":
			if b, err := hex.DecodeString(v); err == nil {
				sigs = append(sigs, b)
			}
		}
	}
	unix, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || len(sigs) == 0 {
		return fmt.Errorf("%w: malformed header", ErrInvalidSignature)
	}
	if d := now.Sub(time.Unix(unix, 0)); d > tolerance || d < -tolerance {
		return fmt.Errorf("%w: timestamp outside tolerance", ErrInvalidSignature)
	}
	want := sign(secret, ts, payload)
	for _, s := range sigs {
		if hmac.Equal(s, want) {
			return nil
		}
	}
	return fmt.Errorf("%w: no matching signature", ErrInvalidSignature)
}

// ConstructEvent verifies the signature with the default tolerance and decodes the event.
//
//	event, err := poketo.ConstructEvent(body, r.Header.Get(poketo.HeaderSignature), secret)
func ConstructEvent(payload []byte, header, secret string) (*Event, error) {
	if err := VerifySignature(payload, header, secret, DefaultWebhookTolerance, time.Now()); err != nil {
		return nil, err
	}
	var e Event
	if err := json.Unmarshal(payload, &e); err != nil {
		return nil, fmt.Errorf("poketo: decode event: %w", err)
	}
	return &e, nil
}

// ParseWebhook reads, verifies and decodes a webhook request. It also returns the raw body, for storing.
// Answer 2xx within 10 seconds; Poketo retries on 5xx, 408, 429 and timeouts, and gives up on other 4xx.
func ParseWebhook(r *http.Request, secret string) (*Event, []byte, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBytes))
	if err != nil {
		return nil, nil, fmt.Errorf("poketo: read webhook: %w", err)
	}
	e, err := ConstructEvent(body, r.Header.Get(HeaderSignature), secret)
	return e, body, err
}

// SignatureHeader builds a Poketo-Signature header for payload signed at t, for testing webhook handlers.
func SignatureHeader(secret string, payload []byte, t time.Time) string {
	ts := strconv.FormatInt(t.Unix(), 10)
	return "t=" + ts + ",v1=" + hex.EncodeToString(sign(secret, ts, payload))
}

func sign(secret, ts string, payload []byte) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(ts))
	m.Write([]byte("."))
	m.Write(payload)
	return m.Sum(nil)
}

func decodeJSON(r io.Reader, v any) error {
	return json.NewDecoder(io.LimitReader(r, maxResponseBytes)).Decode(v)
}
