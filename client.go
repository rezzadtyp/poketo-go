// Package poketo is a Go client for the Poketo payments API (https://poketo.id/docs).
//
// Poketo bills buyers in whole rupiah (IDR) through QRIS, bank Virtual Accounts and Visa/Mastercard debit cards.
// The secret key decides the environment: sk_test_… is the sandbox (no money moves, use Simulate) and sk_live_… is
// live.
//
//	client := poketo.New(os.Getenv("POKETO_SECRET_KEY"))
//	inv, err := client.Invoices.Create(ctx, &poketo.InvoiceCreateParams{
//		Amount:      50000,
//		ReferenceID: order.ID,
//		Title:       "Pesanan #1042",
//	})
//	// send the buyer to inv.PaymentURL, then mark the order paid from the invoice.paid webhook
package poketo

import (
	"bytes"
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the Poketo API root.
	DefaultBaseURL = "https://poketo.id/api/v1"
	// Version is this SDK's version, sent in the User-Agent header.
	Version = "0.1.0"

	defaultTimeout    = 30 * time.Second
	defaultMaxRetries = 2
	maxRetryAfter     = 60 * time.Second
	maxResponseBytes  = 8 << 20
)

// Client talks to the Poketo API. It is safe for concurrent use.
type Client struct {
	key        string
	baseURL    string
	http       *http.Client
	maxRetries int
	userAgent  string

	// Invoices creates, reads, cancels and simulates invoices.
	Invoices *InvoiceService
	// PaymentMethods lists the methods buyers can pay with and their fees.
	PaymentMethods *PaymentMethodService
	// PaymentLinks manages reusable links that many buyers can pay.
	PaymentLinks *PaymentLinkService
	// Memberships manages membership products, checkouts and their members.
	Memberships *MembershipService
	// Members reads and changes individual members.
	Members *MemberService
	// ConnectAccounts links platform users' own Poketo accounts (Connect).
	ConnectAccounts *ConnectAccountService
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL points the client at another API root, for example a test server.
func WithBaseURL(u string) Option {
	return func(c *Client) { c.baseURL = strings.TrimRight(u, "/") }
}

// WithHTTPClient sets the HTTP client used for requests. Its Timeout applies to each attempt.
func WithHTTPClient(h *http.Client) Option {
	return func(c *Client) {
		if h != nil {
			c.http = h
		}
	}
}

// WithTimeout sets the per-attempt timeout of the default HTTP client (30 seconds by default).
func WithTimeout(d time.Duration) Option {
	return func(c *Client) { c.http = &http.Client{Timeout: d} }
}

// WithMaxRetries sets how many times a failed request is retried (2 by default, 0 disables retries).
//
// Rate-limited requests (429) are retried after Retry-After. Server errors, timeouts and network errors are retried
// only for reads and for requests carrying an Idempotency-Key, so a retry never creates a second object. Cancel and
// Simulate are never retried.
func WithMaxRetries(n int) Option {
	return func(c *Client) { c.maxRetries = max(n, 0) }
}

// WithUserAgent prepends an application name to the User-Agent header, e.g. "myshop/1.2".
func WithUserAgent(ua string) Option {
	return func(c *Client) {
		if ua != "" {
			c.userAgent = ua + " " + c.userAgent
		}
	}
}

// New returns a client for a project secret key (sk_test_… or sk_live_…).
func New(secretKey string, opts ...Option) *Client {
	c := &Client{
		key:        secretKey,
		baseURL:    DefaultBaseURL,
		http:       &http.Client{Timeout: defaultTimeout},
		maxRetries: defaultMaxRetries,
		userAgent:  "poketo-go/" + Version,
	}
	for _, o := range opts {
		o(c)
	}
	c.Invoices = &InvoiceService{c}
	c.PaymentMethods = &PaymentMethodService{c}
	c.PaymentLinks = &PaymentLinkService{c}
	c.Memberships = &MembershipService{c}
	c.Members = &MemberService{c}
	c.ConnectAccounts = &ConnectAccountService{c}
	return c
}

// Sandbox reports whether the client uses a sandbox key (sk_test_…).
func (c *Client) Sandbox() bool { return strings.HasPrefix(c.key, "sk_test_") }

// RequestOption changes a single request.
type RequestOption func(*requestConfig)

type requestConfig struct {
	idempotencyKey string
	account        string
	meta           *ResponseMeta
}

// WithIdempotencyKey sends an Idempotency-Key header (1–255 characters, no spaces, kept for 24 hours). Repeating a
// request with the same key returns the first response. Invoices.Create and Memberships.Checkout generate one when
// none is given.
func WithIdempotencyKey(key string) RequestOption {
	return func(r *requestConfig) { r.idempotencyKey = key }
}

// WithAccount sends the Poketo-Account header so the request acts for a linked Connect account (acct_…). The
// invoice and its money then belong to that user.
func WithAccount(accountID string) RequestOption {
	return func(r *requestConfig) { r.account = accountID }
}

// WithResponseMeta stores details of the final HTTP response in m, for both successes and API errors.
func WithResponseMeta(m *ResponseMeta) RequestOption {
	return func(r *requestConfig) { r.meta = m }
}

// ResponseMeta describes an HTTP response from Poketo.
type ResponseMeta struct {
	StatusCode int
	// Environment is the Poketo-Environment header: "sandbox" or "live".
	Environment string
	// IdempotentReplayed is true when the response is a replay of an earlier request with the same Idempotency-Key.
	IdempotentReplayed bool
	// IdempotencyKey is the key that was sent, including one the SDK generated.
	IdempotencyKey string
	Header         http.Header
}

type request struct {
	method string
	path   string
	query  url.Values
	body   any
	opts   []RequestOption
	// idempotent requests (reads, archive) may be retried after server and network errors.
	idempotent bool
	// autoIdempotency generates an Idempotency-Key when the caller did not give one.
	autoIdempotency bool
	noRetry         bool
}

func (c *Client) do(ctx context.Context, r *request, out any) error {
	var cfg requestConfig
	for _, o := range r.opts {
		if o != nil {
			o(&cfg)
		}
	}
	var body []byte
	if r.body != nil {
		b, err := json.Marshal(r.body)
		if err != nil {
			return fmt.Errorf("poketo: encode request: %w", err)
		}
		body = b
	}
	if cfg.idempotencyKey == "" && r.autoIdempotency {
		cfg.idempotencyKey = newIdempotencyKey()
	}
	u := c.baseURL + r.path
	if len(r.query) > 0 {
		u += "?" + r.query.Encode()
	}
	safe := r.idempotent || cfg.idempotencyKey != ""
	retries := c.maxRetries
	if r.noRetry {
		retries = 0
	}

	for attempt := 0; ; attempt++ {
		resp, raw, err := c.send(ctx, r.method, u, body, &cfg)
		if err != nil {
			if ctx.Err() != nil {
				return fmt.Errorf("poketo: %s %s: %w", r.method, r.path, ctx.Err())
			}
			if attempt < retries && safe {
				if werr := sleep(ctx, backoff(attempt)); werr != nil {
					return werr
				}
				continue
			}
			return fmt.Errorf("poketo: %s %s: %w", r.method, r.path, err)
		}
		if cfg.meta != nil {
			*cfg.meta = ResponseMeta{
				StatusCode:         resp.StatusCode,
				Environment:        resp.Header.Get("Poketo-Environment"),
				IdempotentReplayed: resp.Header.Get("Idempotent-Replayed") == "true",
				IdempotencyKey:     cfg.idempotencyKey,
				Header:             resp.Header,
			}
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if out == nil || len(bytes.TrimSpace(raw)) == 0 {
				return nil
			}
			if err := json.Unmarshal(raw, out); err != nil {
				return fmt.Errorf("poketo: decode response: %w (body: %.200s)", err, raw)
			}
			return nil
		}
		apiErr := newError(resp, raw)
		if attempt < retries {
			if wait, ok := retryDelay(apiErr, attempt, safe); ok {
				if werr := sleep(ctx, wait); werr != nil {
					return werr
				}
				continue
			}
		}
		return apiErr
	}
}

func (c *Client) send(ctx context.Context, method, u string, body []byte, cfg *requestConfig) (*http.Response, []byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cfg.idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", cfg.idempotencyKey)
	}
	if cfg.account != "" {
		req.Header.Set("Poketo-Account", cfg.account)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, nil, fmt.Errorf("read response: %w", err)
	}
	return resp, raw, nil
}

// retryDelay decides whether an API error is worth retrying and how long to wait first.
func retryDelay(e *Error, attempt int, safe bool) (time.Duration, bool) {
	switch {
	case e.StatusCode == http.StatusTooManyRequests:
		// Rejected before any work was done, so always safe to repeat.
	case e.Code == CodeIdempotencyInProgress && safe:
	case (e.StatusCode >= 500 || e.StatusCode == http.StatusRequestTimeout) && safe:
	default:
		return 0, false
	}
	if e.RetryAfter > 0 {
		if e.RetryAfter > maxRetryAfter {
			return 0, false
		}
		return e.RetryAfter, true
	}
	return backoff(attempt), true
}

func backoff(attempt int) time.Duration {
	d := 500 * time.Millisecond << min(attempt, 4)
	return d + time.Duration(rand.Int64N(int64(d/4)+1))
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("poketo: %w", ctx.Err())
	case <-t.C:
		return nil
	}
}

func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if s, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
		return time.Duration(max(s, 0)) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

func newIdempotencyKey() string {
	var b [16]byte
	_, _ = crand.Read(b[:])
	return "poketo-go-" + hex.EncodeToString(b[:])
}

// envelope is the {"data": …} wrapper around every successful response.
type envelope[T any] struct {
	Data *T `json:"data"`
}

func doData[T any](ctx context.Context, c *Client, r *request) (*T, error) {
	var env envelope[T]
	if err := c.do(ctx, r, &env); err != nil {
		return nil, err
	}
	if env.Data == nil {
		return nil, errors.New("poketo: response has no data")
	}
	return env.Data, nil
}

func pathID(prefix, id string, suffix ...string) string {
	return prefix + "/" + url.PathEscape(id) + strings.Join(suffix, "")
}

// Ptr returns a pointer to v, for optional request fields such as AskEmail.
func Ptr[T any](v T) *T { return &v }
