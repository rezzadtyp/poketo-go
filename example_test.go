package poketo_test

import (
	"context"
	"log"
	"net/http"
	"os"

	"github.com/rezzadtyp/poketo-go"
)

func Example() {
	ctx := context.Background()
	client := poketo.New(os.Getenv("POKETO_SECRET_KEY")) // sk_test_… or sk_live_…

	inv, err := client.Invoices.Create(ctx, &poketo.InvoiceCreateParams{
		Amount:      150000,
		ReferenceID: "order-1042", // the same referenceId returns the first invoice
		Title:       "Pesanan #1042",
		Customer:    &poketo.Customer{Name: "Rina", Email: "rina@example.com"},
		RedirectURL: "https://toko.example/pesanan/1042/selesai",
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Println("send the buyer to", inv.PaymentURL)

	if client.Sandbox() {
		_, err = client.Invoices.Simulate(ctx, inv.ID, &poketo.InvoiceSimulateParams{
			Result: poketo.InvoiceStatusPaid, PaymentMethod: poketo.MethodQRIS,
		})
		if err != nil {
			log.Fatal(err)
		}
	}
}

func ExampleParseWebhook() {
	secret := os.Getenv("POKETO_WEBHOOK_SECRET") // whsec_…

	http.HandleFunc("POST /webhooks/poketo", func(w http.ResponseWriter, r *http.Request) {
		event, _, err := poketo.ParseWebhook(r, secret)
		if err != nil {
			http.Error(w, "invalid signature", http.StatusBadRequest) // 4xx: Poketo stops retrying
			return
		}
		// Deduplicate on event.ID: retries reuse it.
		switch event.Type {
		case poketo.EventInvoicePaid:
			inv, err := event.Invoice()
			if err != nil {
				w.WriteHeader(http.StatusOK)
				return
			}
			log.Printf("order %s paid (Rp%d via %s)", inv.ReferenceID, inv.Amount, inv.PaymentMethod)
		case poketo.EventMembershipActivated, poketo.EventMembershipRenewed:
			m, _ := event.Member()
			log.Printf("open access for %s until %v", m.Email, m.ExpiresAt)
		}
		w.WriteHeader(http.StatusOK) // answer within 10 seconds
	})
}

func ExampleInvoiceService_ListAll() {
	client := poketo.New(os.Getenv("POKETO_SECRET_KEY"))
	for inv, err := range client.Invoices.ListAll(context.Background(), &poketo.InvoiceListParams{
		Status: poketo.InvoiceStatusPaid, CreatedFrom: "2026-11-01",
	}) {
		if err != nil {
			log.Fatal(err)
		}
		log.Println(inv.ID, inv.Amount)
	}
}

func ExampleIsCode() {
	client := poketo.New(os.Getenv("POKETO_SECRET_KEY"))
	_, err := client.Invoices.Cancel(context.Background(), "order-1042")
	if poketo.IsCode(err, poketo.CodeInvoiceNotPending) {
		log.Println("already paid or expired")
	}
}
