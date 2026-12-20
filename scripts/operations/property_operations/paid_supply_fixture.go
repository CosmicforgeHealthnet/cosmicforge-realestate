//go:build ignore

// Test input for offline.py rehearse --paid-supply. Build only with "go run"
// from the legacy Owner module. This emits synthetic data without opening a
// database, signing a live grant or contacting Provider or Payment.
package main

import (
	"encoding/json"
	"os"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/idempotency"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	owner := ids.MustParse("01900000-0000-7000-8000-000000000001")
	property := ids.MustParse("01900000-0000-7000-8000-000000000004")
	now := time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC)
	variant := ids.New()
	in := domainkit.SupplyInput{Property: property, Action: domainkit.ManagedPurchase,
		Terms: domainkit.ManagedTerms{SourceVersion: 1, Listing: ids.New(), Revision: 1,
			Variant: &variant, Quantity: "1", Unit: "BAG", Deadline: now.Add(time.Hour),
			Amount: 10100, Tax: 100, Currency: "NGN"}}
	s := domainkit.ProposeSupply(owner, ids.New(), owner, in, nil, nil)
	history := []domainkit.SupplyOrder{s.Order}
	record := func(err error) {
		check(err)
		history = append(history, s.Order)
	}
	record(s.Review(domainkit.SupplyReview{Version: 1, Action: "AUTHORIZE", Digest: s.Order.Digest}, ids.New(), now))
	invoice := domainkit.SupplyInvoice{Order: ids.New(), Command: s.Order.ID,
		SourceDigest: s.Order.Digest, Delivery: strings.Repeat("a", 64),
		Amount: 10100, Tax: 100, Fee: 200, Currency: "NGN", Policy: ids.New(),
		Revision: "fixture-v1", Expires: now.Add(time.Hour)}
	invoice.Digest = invoice.ComputeDigest()
	status := domainkit.SupplyStatus{
		ManagedResult: domainkit.ManagedResult{Command: invoice.Command, ID: invoice.Order, State: "ACCEPTED", Version: 4},
		Digest:        invoice.SourceDigest, Invoice: &invoice,
		Deliveries: []domainkit.SupplyDelivery{{ID: ids.New(), Quantity: "1", Reference: "fixture",
			Digest: invoice.Delivery, Dispatched: now.Add(-time.Minute), Decision: "ACCEPT", Decided: &now}}}
	record(s.Observe(status, 2, now))
	record(s.Review(domainkit.SupplyReview{Version: 3, Action: "PAY", Digest: invoice.Digest}, ids.New(), now))

	// A checkout receipt has an intent. Only a later source observation
	// confirms funding and binds the protected net allocation.
	body, err := json.Marshal(domainkit.SupplyCheckout{Version: 4, Digest: invoice.Digest, Email: "collision@example.invalid"})
	check(err)
	hash, err := idempotency.Fingerprint("POST", "/api/v1/owner/supply/orders/"+s.Order.ID.String()+"/checkout", body)
	check(err)
	payment := domainkit.SupplyPayment{Intent: ids.New(), Amount: invoice.Amount, Currency: invoice.Currency,
		State: "PENDING", Settlement: "PENDING"}
	record(s.ApplySupplyPayment(4, payment))
	payment.State, payment.Funded = "VERIFIED_SUCCESS", true
	payment.Allocation = &domainkit.SupplyAllocation{ID: ids.New(), Version: 1, Seller: 9800}
	s.Order.Payment = &payment
	record(s.Observe(status, 5, now.Add(time.Minute)))
	check(json.NewEncoder(os.Stdout).Encode(map[string]any{
		"owner": owner, "authority": s.Authority, "grant": s.Grant, "history": history,
		"receipt": ids.New(), "hash": hash, "response": map[string]any{"data": history[4].Payment},
	}))
}
