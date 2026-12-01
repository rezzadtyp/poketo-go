//go:build integration

// Integration tests against the real sandbox API. Run with:
//
//	POKETO_SECRET_KEY=sk_test_… go test -tags integration -run Integration -v ./...
package poketo

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func integrationClient(t *testing.T) *Client {
	t.Helper()
	key := os.Getenv("POKETO_SECRET_KEY")
	if !strings.HasPrefix(key, "sk_test_") {
		t.Skip("set POKETO_SECRET_KEY to a sandbox key (sk_test_…)")
	}
	return New(key)
}

func TestIntegrationInvoices(t *testing.T) {
	c := integrationClient(t)
	ctx := context.Background()
	ref := fmt.Sprintf("poketo-go-it-%d", time.Now().UnixNano())

	methods, err := c.PaymentMethods.List(ctx, &PaymentMethodListParams{Amount: 50000})
	if err != nil {
		t.Fatal("payment methods:", err)
	}
	for _, m := range methods {
		t.Logf("method %s available=%v total=%v", m.Code, m.Available, m.Quote)
	}

	var meta ResponseMeta
	inv, err := c.Invoices.Create(ctx, &InvoiceCreateParams{
		Amount:      50000,
		ReferenceID: ref,
		Title:       "poketo-go integration test",
		Customer:    &Customer{Name: "Test", Email: "test@example.com"},
		Items:       []InvoiceItem{{Name: "A", Quantity: 2, Price: 20000}, {Name: "B", Quantity: 1, Price: 10000}},
		Metadata:    map[string]any{"suite": "poketo-go"},
	}, WithResponseMeta(&meta))
	if err != nil {
		t.Fatal("create:", err)
	}
	t.Logf("created %s status=%s total=%d url=%s env=%s", inv.ID, inv.Status, inv.TotalAmount, inv.PaymentURL, meta.Environment)
	if inv.Status != InvoiceStatusPending || inv.Amount != 50000 || inv.PaymentURL == "" || meta.Environment != EnvironmentSandbox {
		t.Fatalf("unexpected invoice %+v meta %+v", inv, meta)
	}

	// Same referenceId returns the same invoice.
	again, err := c.Invoices.Create(ctx, &InvoiceCreateParams{Amount: 50000, ReferenceID: ref})
	if err != nil || again.ID != inv.ID {
		t.Fatalf("dedupe by referenceId: %v %v", again, err)
	}

	byRef, err := c.Invoices.Get(ctx, ref)
	if err != nil || byRef.ID != inv.ID {
		t.Fatalf("get by referenceId: %v %v", byRef, err)
	}

	paid, err := c.Invoices.Simulate(ctx, inv.ID, &InvoiceSimulateParams{Result: InvoiceStatusPaid, PaymentMethod: MethodQRIS})
	if err != nil {
		t.Fatal("simulate:", err)
	}
	t.Logf("simulated: status=%s method=%s paidAt=%v", paid.Status, paid.PaymentMethod, paid.PaidAt)
	if paid.Status != InvoiceStatusPaid || paid.PaymentMethod != MethodQRIS || paid.PaidAt == nil {
		t.Fatalf("after simulate: %+v", paid)
	}

	if _, err := c.Invoices.Cancel(ctx, inv.ID); !IsCode(err, CodeInvoiceNotPending) {
		t.Fatalf("cancel paid invoice: want invoice_not_pending, got %v", err)
	}

	chk, err := c.Invoices.CheckStatus(ctx, inv.ID)
	if err != nil || chk.Invoice == nil || chk.Invoice.ID != inv.ID {
		t.Fatalf("check-status: %+v %v", chk, err)
	}
	t.Logf("check-status: checked=%v provider=%q", chk.Check.Checked, chk.Check.ProviderStatus)

	// A second invoice to cancel.
	inv2, err := c.Invoices.Create(ctx, &InvoiceCreateParams{Amount: 10000, ReferenceID: ref + "-c"})
	if err != nil {
		t.Fatal(err)
	}
	cancelled, err := c.Invoices.Cancel(ctx, inv2.ID)
	if err != nil || cancelled.Status != InvoiceStatusCancelled {
		t.Fatalf("cancel: %+v %v", cancelled, err)
	}

	page, err := c.Invoices.List(ctx, &InvoiceListParams{ListParams: ListParams{Limit: 2}})
	if err != nil || len(page.Data) == 0 {
		t.Fatalf("list: %+v %v", page, err)
	}
	t.Logf("list: %d invoices, hasMore=%v", len(page.Data), page.HasMore)

	n := 0
	for _, err := range c.Invoices.ListAll(ctx, &InvoiceListParams{ListParams: ListParams{Limit: 2}}) {
		if err != nil {
			t.Fatal("list all:", err)
		}
		if n++; n == 5 {
			break
		}
	}
	t.Logf("list all: iterated %d", n)

	if _, err := c.Invoices.Get(ctx, "INV-PKT-DOES-NOT-EXIST"); !IsNotFound(err) {
		t.Fatalf("missing invoice: %v", err)
	}
	if _, err := c.Invoices.Create(ctx, &InvoiceCreateParams{Amount: 5}); !IsCode(err, CodeInvalidRequest) {
		t.Fatalf("invalid amount: %v", err)
	}
}

func TestIntegrationPaymentLinks(t *testing.T) {
	c := integrationClient(t)
	ctx := context.Background()

	link, err := c.PaymentLinks.Create(ctx, &PaymentLinkCreateParams{
		Title: "poketo-go integration", Amount: 25000, AllowQuantity: true, MaxQuantity: 3, StockLimit: Ptr(10),
		CustomFields: []CustomField{{Label: "Ukuran", Type: CustomFieldSelect, Options: []string{"S", "M"}, Required: true}},
	})
	if err != nil {
		t.Fatal("create:", err)
	}
	t.Cleanup(func() {
		if err := c.PaymentLinks.Archive(context.Background(), link.ID); err != nil {
			t.Error("archive:", err)
		}
	})
	t.Logf("link %s url=%s amount=%v stock=%v", link.ID, link.URL, link.Amount, link.StockLimit)

	got, err := c.PaymentLinks.Get(ctx, link.ID)
	if err != nil || got.ID != link.ID {
		t.Fatalf("get: %+v %v", got, err)
	}
	t.Logf("stockLeft=%v", got.StockLeft)

	up, err := c.PaymentLinks.Update(ctx, link.ID, &PaymentLinkUpdateParams{
		Amount: Null[int64](), MinAmount: Ptr[int64](10000), MaxAmount: Ptr[int64](100000),
		AllowQuantity: Ptr(false), StockLimit: Null[int](), Active: Ptr(false),
	})
	if err != nil {
		t.Fatal("update:", err)
	}
	t.Logf("updated amount=%v min=%v max=%v stock=%v active=%v", up.Amount, up.MinAmount, up.MaxAmount, up.StockLimit, up.Active)
	if up.Amount != nil || up.StockLimit != nil || up.Active {
		t.Fatalf("update not applied: %+v", up)
	}

	list, err := c.PaymentLinks.List(ctx, nil)
	if err != nil || len(list.Data) == 0 {
		t.Fatalf("list: %+v %v", list, err)
	}
	t.Logf("list: %d links, hasMore=%v", len(list.Data), list.HasMore)
}

func TestIntegrationMemberships(t *testing.T) {
	c := integrationClient(t)
	ctx := context.Background()

	m, err := c.Memberships.Create(ctx, &MembershipCreateParams{
		Title:        "poketo-go integration",
		Tiers:        []MembershipTier{{Name: "Bulanan", Price: 50000, PeriodMonths: 1}, {Name: "Tahunan", Price: 500000, PeriodMonths: 12}},
		Benefits:     []string{"Test"},
		CustomFields: []CustomField{{Label: "Kota", Type: CustomFieldText}},
	})
	if err != nil {
		t.Fatal("create:", err)
	}
	defer func() {
		if err := c.Memberships.Archive(ctx, m.ID); err != nil {
			t.Error("archive:", err)
		}
	}()
	t.Logf("membership %s url=%s tiers=%+v", m.ID, m.URL, m.Tiers)
	if len(m.Tiers) != 2 || m.Tiers[0].ID == "" {
		t.Fatalf("tiers: %+v", m.Tiers)
	}

	if _, err := c.Memberships.Get(ctx, m.ID); err != nil {
		t.Fatal("get:", err)
	}
	list, err := c.Memberships.List(ctx, nil)
	if err != nil || len(list.Data) == 0 {
		t.Fatalf("list: %+v %v", list, err)
	}
	t.Logf("memberships: %d, stats of first: %+v", len(list.Data), list.Data[0].Stats)

	up, err := c.Memberships.Update(ctx, m.ID, &MembershipUpdateParams{Description: Ptr("updated")})
	if err != nil || up.Description != "updated" {
		t.Fatalf("update: %+v %v", up, err)
	}

	email := fmt.Sprintf("it-%d@example.com", time.Now().UnixNano())
	co, err := c.Memberships.Checkout(ctx, m.ID, &MembershipCheckoutParams{
		TierID: m.Tiers[0].ID, Customer: Customer{Name: "IT", Email: email}, Metadata: map[string]any{"userId": "42"},
		Answers: map[string]string{m.CustomFields[0].Key: "Bandung"},
	})
	if err != nil {
		t.Fatal("checkout:", err)
	}
	t.Logf("member %s status=%s invoice %s memberId=%s", co.Member.ID, co.Member.Status, co.Invoice.ID, co.Invoice.MemberID)
	if co.Member.Status != MemberStatusPending || co.Invoice.MemberID != co.Member.ID ||
		len(co.Member.Answers) != 1 || co.Member.Answers[0].Value != "Bandung" {
		t.Fatalf("checkout: %+v", co)
	}

	if _, err := c.Invoices.Simulate(ctx, co.Invoice.ID, &InvoiceSimulateParams{Result: InvoiceStatusPaid, PaymentMethod: MethodVA}); err != nil {
		t.Fatal("simulate:", err)
	}
	mem, err := c.Members.Get(ctx, co.Member.ID)
	if err != nil {
		t.Fatal("get member:", err)
	}
	t.Logf("after pay: status=%s expiresAt=%v payments=%d", mem.Status, mem.ExpiresAt, mem.Payments)
	if mem.Status != MemberStatusActive || mem.ExpiresAt == nil {
		t.Fatalf("member not active: %+v", mem)
	}

	ext, err := c.Members.Update(ctx, mem.ID, &MemberUpdateParams{Months: 1, Note: Ptr("extended")})
	if err != nil || !ext.ExpiresAt.After(*mem.ExpiresAt) {
		t.Fatalf("extend: %+v %v", ext, err)
	}

	ren, err := c.Members.Renew(ctx, mem.ID, nil)
	if err != nil || ren.ID == "" {
		t.Fatalf("renew: %+v %v", ren, err)
	}
	t.Logf("renewal invoice %s amount=%d", ren.ID, ren.Amount)

	added, err := c.Memberships.AddMember(ctx, m.ID, &MemberAddParams{
		Name: "Offline", Email: "offline-" + email, TierID: m.Tiers[1].ID,
	})
	if err != nil || added.Status != MemberStatusActive {
		t.Fatalf("add member: %+v %v", added, err)
	}

	members, err := c.Memberships.ListMembers(ctx, m.ID, &MemberListParams{Status: MemberStatusActive})
	if err != nil || len(members.Data) < 2 {
		t.Fatalf("list members: %+v %v", members, err)
	}
	t.Logf("members: %d, hasMore=%v", len(members.Data), members.HasMore)

	cancelled, err := c.Members.Update(ctx, added.ID, &MemberUpdateParams{Status: MemberStatusCancelled})
	if err != nil || cancelled.Status != MemberStatusCancelled {
		t.Fatalf("cancel member: %+v %v", cancelled, err)
	}
}

func TestIntegrationConnect(t *testing.T) {
	c := integrationClient(t)
	ctx := context.Background()

	acct, err := c.ConnectAccounts.Create(ctx, &ConnectAccountCreateParams{ReferenceID: "poketo-go-it", Name: "IT"})
	if IsCode(err, CodeConnectNotEnabled) {
		t.Skip("Connect is not enabled for this project")
	}
	if err != nil {
		t.Fatal("create:", err)
	}
	t.Logf("account %s status=%s onboarding=%v", acct.ID, acct.Status, acct.OnboardingURL != "")
	if _, err := c.ConnectAccounts.Get(ctx, acct.ID); err != nil {
		t.Fatal("get:", err)
	}
	list, err := c.ConnectAccounts.List(ctx, nil)
	if err != nil {
		t.Fatal("list:", err)
	}
	t.Logf("accounts: %d", len(list.Data))
	// The ReferenceID is fixed, so the account may already be linked from an earlier run.
	_, err = c.Invoices.Create(ctx, &InvoiceCreateParams{Amount: 10000}, WithAccount(acct.ID))
	switch acct.Status {
	case AccountStatusPending:
		if !IsCode(err, CodeAccountPending) {
			t.Fatalf("invoice for pending account: want %s, got %v", CodeAccountPending, err)
		}
	case AccountStatusActive:
		if err != nil { // sandbox invoices don't need kycVerified
			t.Fatalf("invoice for active account: %v", err)
		}
	case AccountStatusRevoked:
		if !IsCode(err, CodeAccountRevoked) {
			t.Fatalf("invoice for revoked account: want %s, got %v", CodeAccountRevoked, err)
		}
	default:
		t.Fatalf("unexpected account status %q", acct.Status)
	}
}

func TestIntegrationStatus(t *testing.T) {
	s, err := New("").Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("overall=%s components=%d", s.Overall, len(s.Components))
}
