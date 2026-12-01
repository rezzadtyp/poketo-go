package poketo

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New("sk_test_x", WithBaseURL(srv.URL+"/api/v1"))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func TestCreateInvoice(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/invoices" {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk_test_x" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Idempotency-Key"); !strings.HasPrefix(got, "poketo-go-") {
			t.Errorf("auto Idempotency-Key = %q", got)
		}
		if got := r.Header.Get("Poketo-Account"); got != "acct_1" {
			t.Errorf("Poketo-Account = %q", got)
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["amount"] != float64(150000) || body["referenceId"] != "order-1" {
			t.Errorf("body = %v", body)
		}
		if _, ok := body["applicationFeeAmount"]; ok {
			t.Error("zero applicationFeeAmount should be omitted")
		}
		w.Header().Set("Poketo-Environment", "sandbox")
		writeJSON(w, 201, map[string]any{"data": map[string]any{
			"object": "invoice", "id": "INV-PKT-1", "referenceId": "order-1", "status": "pending",
			"amount": 150000, "fees": map[string]any{"platform": 450, "gateway": 1180}, "totalAmount": 151630,
			"paymentMethod": nil, "account": "acct_1", "paymentUrl": "https://pay.poketo.id/inv/x",
			"expiresAt": "2026-10-20T09:15:00.000Z", "paidAt": nil,
		}})
	})
	var meta ResponseMeta
	inv, err := c.Invoices.Create(context.Background(), &InvoiceCreateParams{
		Amount: 150000, ReferenceID: "order-1", Customer: &Customer{Name: "Rina"},
	}, WithAccount("acct_1"), WithResponseMeta(&meta))
	if err != nil {
		t.Fatal(err)
	}
	if inv.ID != "INV-PKT-1" || inv.Fees.Gateway != 1180 || inv.PaymentMethod != "" || inv.PaidAt != nil ||
		inv.ExpiresAt == nil || inv.Account != "acct_1" {
		t.Fatalf("invoice = %+v", inv)
	}
	if meta.StatusCode != 201 || meta.Environment != "sandbox" || meta.IdempotencyKey == "" {
		t.Fatalf("meta = %+v", meta)
	}
}

func TestAPIError(t *testing.T) {
	var calls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeJSON(w, 409, map[string]any{"error": map[string]any{"code": "invoice_not_pending", "message": "Tagihan tidak pending."}})
	})
	_, err := c.Invoices.Cancel(context.Background(), "INV/1")
	if !IsCode(err, CodeInvoiceNotPending) {
		t.Fatalf("err = %v", err)
	}
	var e *Error
	if !errors.As(err, &e) || e.StatusCode != 409 || e.Message == "" {
		t.Fatalf("err = %#v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d", calls.Load())
	}
}

func TestRetries(t *testing.T) {
	ctx := context.Background()

	t.Run("429 honours Retry-After", func(t *testing.T) {
		var calls atomic.Int32
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				w.Header().Set("Retry-After", "0")
				writeJSON(w, 429, map[string]any{"error": map[string]any{"code": "too_many_requests", "message": "x"}})
				return
			}
			writeJSON(w, 200, map[string]any{"data": map[string]any{"id": "INV-1"}})
		})
		if _, err := c.Invoices.Get(ctx, "INV-1"); err != nil || calls.Load() != 2 {
			t.Fatalf("err=%v calls=%d", err, calls.Load())
		}
	})

	t.Run("create keeps its idempotency key across 5xx retries", func(t *testing.T) {
		var keys []string
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			keys = append(keys, r.Header.Get("Idempotency-Key"))
			if len(keys) < 3 {
				writeJSON(w, 500, map[string]any{"error": map[string]any{"code": "internal_error", "message": "x"}})
				return
			}
			writeJSON(w, 201, map[string]any{"data": map[string]any{"id": "INV-1"}})
		})
		if _, err := c.Invoices.Create(ctx, &InvoiceCreateParams{Amount: 10000}, WithIdempotencyKey("k1")); err != nil {
			t.Fatal(err)
		}
		if len(keys) != 3 || keys[0] != "k1" || keys[2] != "k1" {
			t.Fatalf("keys = %v", keys)
		}
	})

	t.Run("no retry on 5xx without idempotency", func(t *testing.T) {
		var calls atomic.Int32
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			writeJSON(w, 502, nil)
		})
		_, err := c.PaymentLinks.Create(ctx, &PaymentLinkCreateParams{Title: "x"})
		if !IsCode(err, "http_error") || calls.Load() != 1 {
			t.Fatalf("err=%v calls=%d", err, calls.Load())
		}
	})

	t.Run("simulate never retries", func(t *testing.T) {
		var calls atomic.Int32
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Retry-After", "0")
			writeJSON(w, 429, map[string]any{"error": map[string]any{"code": "too_many_requests", "message": "x"}})
		})
		_, err := c.Invoices.Simulate(ctx, "INV-1", &InvoiceSimulateParams{Result: InvoiceStatusPaid})
		if !IsCode(err, CodeTooManyRequests) || calls.Load() != 1 {
			t.Fatalf("err=%v calls=%d", err, calls.Load())
		}
	})
}

func TestListAllInvoices(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("status") != "paid" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		var data []map[string]any
		for i := off; i < min(off+2, 5); i++ {
			data = append(data, map[string]any{"id": "INV-" + strconv.Itoa(i)})
		}
		writeJSON(w, 200, map[string]any{"data": data, "hasMore": off+2 < 5})
	})
	var ids []string
	for inv, err := range c.Invoices.ListAll(context.Background(), &InvoiceListParams{Status: "paid", ListParams: ListParams{Limit: 2}}) {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, inv.ID)
	}
	if strings.Join(ids, ",") != "INV-0,INV-1,INV-2,INV-3,INV-4" {
		t.Fatalf("ids = %v", ids)
	}
}

func TestPaymentLinkUpdateNullable(t *testing.T) {
	var got string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		writeJSON(w, 200, map[string]any{"data": map[string]any{"id": "plink_1", "amount": nil}})
	})
	link, err := c.PaymentLinks.Update(context.Background(), "plink_1", &PaymentLinkUpdateParams{
		Amount: Null[int64](), MaxAmount: Ptr[int64](200000), Active: Ptr(false),
	})
	if err != nil || link.Amount != nil {
		t.Fatalf("link=%+v err=%v", link, err)
	}
	if got != `{"amount":null,"maxAmount":200000,"active":false}` {
		t.Fatalf("body = %s", got)
	}
}

func TestRenew(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/members/mem_1/renewal" {
			t.Errorf("path = %s", r.URL.Path)
		}
		writeJSON(w, 200, map[string]any{"data": map[string]any{"object": "invoice", "id": "INV-1", "memberId": "mem_1"}})
	})
	inv, err := c.Members.Renew(context.Background(), "mem_1", nil)
	if err != nil || inv.ID != "INV-1" || inv.MemberID != "mem_1" {
		t.Fatalf("inv=%+v err=%v", inv, err)
	}
}

func TestStatus(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/public/status" || r.Header.Get("Authorization") != "" {
			t.Errorf("path=%s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_, _ = io.WriteString(w, `{"success":true,"status":{"overall":"operational","updatedAt":"2026-12-01T04:53:34.220Z",
			"components":[{"key":"api","status":"operational","latencyMs":2,"uptime90d":100,"history":[{"day":"2026-09-03","uptime":null}]}]}}`)
	})
	s, err := c.Status(context.Background())
	if err != nil || s.Overall != "operational" || len(s.Components) != 1 || s.Components[0].History[0].Uptime != nil {
		t.Fatalf("status=%+v err=%v", s, err)
	}
}

func TestWebhookSignature(t *testing.T) {
	secret := "whsec_test"
	body := []byte(`{"id":"evt_1","object":"event","type":"invoice.paid","environment":"sandbox","createdAt":"2026-10-18T09:21:44.000Z","data":{"object":"invoice","id":"INV-1","referenceId":"order-1","status":"paid","amount":10000}}`)
	now := time.Unix(1_800_000_000, 0)
	good := SignatureHeader(secret, body, now)

	if err := VerifySignature(body, good, secret, 0, now.Add(time.Minute)); err != nil {
		t.Fatal("valid signature rejected:", err)
	}
	cases := map[string]struct {
		secret, header string
		body           []byte
		at             time.Time
	}{
		"tampered body": {secret, good, []byte(`{"id":"evt_2"}`), now},
		"wrong secret":  {"whsec_other", good, body, now},
		"too old":       {secret, good, body, now.Add(6 * time.Minute)},
		"from future":   {secret, good, body, now.Add(-6 * time.Minute)},
		"garbage":       {secret, "nonsense", body, now},
		"empty secret":  {"", good, body, now},
	}
	for name, c := range cases {
		if err := VerifySignature(c.body, c.header, c.secret, 0, c.at); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A rotated header with an extra, wrong v1 still verifies.
	ts := strconv.FormatInt(now.Unix(), 10)
	if err := VerifySignature(body, "t="+ts+",v1=00ff,"+strings.SplitN(good, ",", 2)[1], secret, 0, now); err != nil {
		t.Error("multiple v1 values:", err)
	}
}

func TestParseWebhook(t *testing.T) {
	secret := "whsec_test"
	body := `{"id":"evt_1","object":"event","type":"invoice.paid","environment":"sandbox","createdAt":"2026-10-18T09:21:44.000Z","data":{"object":"invoice","id":"INV-1","referenceId":"order-1","status":"paid","amount":10000}}`
	r := httptest.NewRequest(http.MethodPost, "/webhooks/poketo", strings.NewReader(body))
	r.Header.Set(HeaderSignature, SignatureHeader(secret, []byte(body), time.Now()))

	ev, raw, err := ParseWebhook(r, secret)
	if err != nil || string(raw) != body {
		t.Fatal(err)
	}
	inv, err := ev.Invoice()
	if err != nil || inv.ReferenceID != "order-1" || inv.Amount != 10000 {
		t.Fatalf("inv=%+v err=%v", inv, err)
	}
	if _, err := ev.Member(); err == nil {
		t.Fatal("Member() on an invoice event should fail")
	}

	r = httptest.NewRequest(http.MethodPost, "/webhooks/poketo", strings.NewReader(body))
	r.Header.Set(HeaderSignature, SignatureHeader("whsec_wrong", []byte(body), time.Now()))
	if _, _, err := ParseWebhook(r, secret); !errors.Is(err, ErrInvalidSignature) {
		t.Fatalf("err = %v", err)
	}
}
