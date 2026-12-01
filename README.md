# poketo-go

Unofficial Go client for the [Poketo](https://poketo.id) payments API: invoices, payment links, memberships, Connect, and
signed webhooks. No dependencies outside the standard library; Go 1.24+.

```sh
go get github.com/rezzadtyp/poketo-go
```

## Invoices

```go
client := poketo.New(os.Getenv("POKETO_SECRET_KEY")) // sk_test_… sandbox, sk_live_… live

inv, err := client.Invoices.Create(ctx, &poketo.InvoiceCreateParams{
	Amount:      150000,          // what you receive; the buyer pays the service fee on top
	ReferenceID: order.ID,        // same referenceId returns the first invoice
	Title:       "Pesanan #1042",
	Customer:    &poketo.Customer{Name: "Rina", Email: "rina@example.com"},
	Items:       []poketo.InvoiceItem{{Name: "Kaos", Quantity: 1, Price: 150000}},
	RedirectURL: "https://toko.example/pesanan/1042/selesai",
	Metadata:    map[string]any{"orderId": order.ID},
})
// redirect the buyer to inv.PaymentURL (append ?method=qris to open QRIS directly)

client.Invoices.Get(ctx, order.ID)             // Poketo id or your referenceId
client.Invoices.List(ctx, &poketo.InvoiceListParams{Status: poketo.InvoiceStatusPaid})
client.Invoices.Cancel(ctx, inv.ID)
client.Invoices.CheckStatus(ctx, inv.ID)
client.Invoices.Simulate(ctx, inv.ID, &poketo.InvoiceSimulateParams{Result: "paid", PaymentMethod: poketo.MethodQRIS}) // sandbox

for inv, err := range client.Invoices.ListAll(ctx, &poketo.InvoiceListParams{CreatedFrom: "2026-11-01"}) { … }
```

`Invoices.Create` and `Memberships.Checkout` send a generated `Idempotency-Key` unless you pass
`poketo.WithIdempotencyKey(key)`, so retries never bill twice.

## Webhooks

```go
http.HandleFunc("POST /webhooks/poketo", func(w http.ResponseWriter, r *http.Request) {
	event, rawBody, err := poketo.ParseWebhook(r, os.Getenv("POKETO_WEBHOOK_SECRET")) // whsec_…
	if err != nil {
		http.Error(w, "invalid signature", http.StatusBadRequest)
		return
	}
	// dedupe on event.ID (same across retries); store rawBody if you like
	if event.Type == poketo.EventInvoicePaid {
		inv, _ := event.Invoice()
		markPaid(inv.ReferenceID, inv.Amount)
	}
	w.WriteHeader(http.StatusOK) // within 10 seconds
})
```

If you already have the body, use `poketo.ConstructEvent(body, header, secret)` or
`poketo.VerifySignature(body, header, secret, tolerance, now)`. `poketo.SignatureHeader` signs payloads for tests.
`event.Member()` and `event.Account()` decode `membership.*` and `account.*` events.

## Other resources

```go
client.PaymentMethods.List(ctx, &poketo.PaymentMethodListParams{Amount: 50000}) // fees + buyer's total

link, _ := client.PaymentLinks.Create(ctx, &poketo.PaymentLinkCreateParams{Title: "Traktir kopi", MinAmount: 10000})
client.PaymentLinks.Update(ctx, link.ID, &poketo.PaymentLinkUpdateParams{
	Amount:     poketo.Null[int64](), // switch to buyer-entered amount
	StockLimit: poketo.Value(100),
	Active:     poketo.Ptr(true),
})
client.PaymentLinks.Archive(ctx, link.ID)

m, _ := client.Memberships.Create(ctx, &poketo.MembershipCreateParams{
	Title: "Kelas Musik",
	Tiers: []poketo.MembershipTier{{Name: "Bulanan", Price: 50000, PeriodMonths: 1}},
})
co, _ := client.Memberships.Checkout(ctx, m.ID, &poketo.MembershipCheckoutParams{
	Customer: poketo.Customer{Name: "Budi", Email: "budi@example.com"},
	Answers:  map[string]string{"f1": "Bandung"}, // keyed by m.CustomFields[i].Key
})
// co.Invoice.PaymentURL, co.Member.ID
client.Members.Update(ctx, co.Member.ID, &poketo.MemberUpdateParams{Months: 3})
client.Members.Renew(ctx, co.Member.ID, &poketo.MemberRenewalParams{SendEmail: poketo.Ptr(true)})

// Connect: bill on behalf of your platform's users
acct, _ := client.ConnectAccounts.Create(ctx, &poketo.ConnectAccountCreateParams{ReferenceID: "creator-42"})
// send the user to acct.OnboardingURL, then:
client.Invoices.Create(ctx, &poketo.InvoiceCreateParams{
	Amount: 100000, Purpose: poketo.PurposeDonation, ApplicationFeeAmount: 5000,
}, poketo.WithAccount(acct.ID))

client.Status(ctx) // public service status, no key needed
```

## Errors and retries

API errors are `*poketo.Error` with `StatusCode`, `Code` (stable, English), `Message` (Indonesian) and `RetryAfter`:

```go
if poketo.IsCode(err, poketo.CodeInvoiceNotPending) { /* already paid or expired */ }
```

Requests are retried up to 2 times (`poketo.WithMaxRetries`): 429 always (after `Retry-After`); 5xx, 408 and
network errors only for reads and requests carrying an Idempotency-Key. `Cancel` and `Simulate` are never retried.
Use `poketo.WithResponseMeta(&meta)` to read `Poketo-Environment` and `Idempotent-Replayed`.

Client options: `WithBaseURL`, `WithHTTPClient`, `WithTimeout` (30 s default), `WithMaxRetries`, `WithUserAgent`.

## Testing

```sh
go test -race ./...                                                  # unit tests, local fake server
POKETO_SECRET_KEY=sk_test_… go test -tags integration -run Integration -v ./...   # real sandbox API
```

The integration tests only run with a sandbox key (`sk_test_…`); no money moves. They create test invoices, a payment
link (archived afterwards) and a membership with test members in the sandbox.

### Results (sandbox, 2026-12-01)

| Area | Covered | Result |
|---|---|---|
| Payment methods | Quotes for Rp 50,000: QRIS Rp 51,310 · VA Rp 54,640 · card Rp 54,102 | ✅ pass |
| Invoices | Create with items and metadata, `Poketo-Environment: sandbox`, same `referenceId` returns the same invoice, get by `referenceId`, simulate paid by QRIS, cancel a paid invoice → `invoice_not_pending`, check-status, cancel a pending invoice, list, auto-paging `ListAll`, missing invoice → 404, amount below minimum → `invalid_request` | ✅ pass |
| Payment links | Create with quantity, stock limit and custom fields; get (`stockLeft`); update with `null` amount and stock limit and `active: false`; list; archive | ✅ pass |
| Memberships | Create with two tiers and a custom field, get, list (with stats), update, checkout with custom-field answers, simulate paid by VA → member `active`, extend by 1 month, renewal invoice, add a member who paid elsewhere, list members, cancel a member | ✅ pass |
| Connect | Skipped: the test project doesn't have Connect enabled (`connect_not_enabled`) | ⏭ skipped |
| Public status | `GET /api/public/status` → `operational`, 4 components | ✅ pass |

Unit tests (`go test -race`) cover request headers, the auto-generated Idempotency-Key, retry rules (429 with
`Retry-After`, 5xx retried only when idempotent, `Simulate` never retried), API error decoding, pagination, `null`
PATCH fields, the public status endpoint, and webhook signature verification (tampered body, wrong secret, stale or
future timestamp, multiple `v1` values).

Notes from comparing the SDK's types with the sandbox's raw JSON:

- Payment link and membership pages are served from `pay.poketo.id`.
- Only the invoice and member lists return `hasMore`; payment links and memberships come back in a single response.
- Membership checkout `answers` are keyed by each custom field's `key` (`f1`, `f2`, …), not its label.
- `Members.Renew` returns a bare invoice.
- Not exercised: Connect, and the buyer's custom-field answers on payment-link invoices
  (`Invoice.CustomFieldAnswers()`).
