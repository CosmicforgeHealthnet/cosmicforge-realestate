package e2e

import (
	"maps"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The same verified supplier rents a separate self-operated unit to the
// property owner. A Marketplace operator agreement cannot authorize this hire.
func (j *providerJourney) exerciseOwnerHire(rule string, equipmentTemplate map[string]any, policy ids.ID) {
	t, p := j.t, j.crossEnv
	t.Helper()
	const vendor = providerPrefix + "/vendor"
	const amount int64 = 10060
	type obj = map[string]any
	candidate := consolidatePropertyOperations()
	var owner ownerProcurement
	if !candidate {
		owner = verifiedOwnerProcurement(t, p)
		j.stepUp()
	}
	registration := maps.Clone(equipmentTemplate)
	registration["product_id"], registration["serial"] = j.publishMower(rule, "MOWER-SELF", false), "MOWER-OWNER"
	equipment := j.request(j.owner, "POST", vendor+"/equipment", registration, 201)["id"].(string)
	j.request(j.owner, "POST", vendor+"/equipment/"+equipment+"/inspections", obj{"version": 1, "media_id": j.rentalMedia("owner-safety.png", "IMAGE"), "safe": true, "ends_at": time.Now().UTC().AddDate(0, 0, 9), "detail": "Battery and safety key inspected"}, 200)
	// The handback invalidates the inspection. Exercise later, non-overlapping
	// holds while this serial is still safe, before starting the Owner clock.
	if candidate {
		j.exerciseBusinessHires(ids.MustParse(equipment))
		// Seller earnings and handover need a verified session. Request one
		// challenge here so the unpaid holds do not consume the resend window.
		owner = verifiedOwnerProcurement(t, p)
		j.stepUp()
	}
	start := time.Now().UTC().Add(95 * time.Second).Truncate(time.Second)
	terms := domainkit.ManagedTerms{SourceVersion: owner.version, Listing: ids.MustParse(equipment), Revision: 1, Currency: "NGN", Deadline: start.Add(-5 * time.Second), Start: &start, Duration: 1, RentalTax: 60, RentalDeposit: 4000, Amount: amount}
	order := domainkit.SupplyInput{Action: domainkit.ManagedRental, Property: owner.property, Terms: terms}
	path := "/supply/orders"
	draft := dataOf[domainkit.SupplyOrder](t, owner.post(path, order, 201))
	path += "/" + draft.ID.String()
	authorize := func(o domainkit.SupplyOrder, action, digest string) domainkit.SupplyOrder {
		t.Helper()
		review := domainkit.SupplyReview{Version: o.Version, Action: action, Digest: digest}
		if action == "RETURN_RENTAL" {
			review.Usage = 1
			review.Reason = "Verified equipment returned to the original depot"
		}
		return dataOf[domainkit.SupplyOrder](t, owner.post(path+"/authorize", review, 200))
	}
	refresh := func(state string) domainkit.SupplyOrder {
		t.Helper()
		for range 4 {
			current := dataOf[domainkit.SupplyOrder](t, owner.get(path))
			res := owner.request("POST", path+"/reconcile", obj{"version": current.Version})
			if res.status == 409 {
				time.Sleep(150 * time.Millisecond)
				continue
			}
			updated := dataOf[domainkit.SupplyOrder](t, mustStatus(t, res, 200))
			if updated.State == state && updated.Pending == nil && updated.Provider != nil {
				return updated
			}
		}
		t.Fatalf("Owner hire did not reach %s", state)
		return domainkit.SupplyOrder{}
	}
	authorize(draft, "AUTHORIZE", draft.Digest)
	held := refresh("HELD")
	rental := held.Provider.ID.String()
	seller := vendor + "/rentals/" + rental + "/"
	var agreement string
	for _, item := range j.request(j.owner, "GET", vendor+"/rentals", nil, 200)["items"].([]any) {
		row := item.(map[string]any)
		if row["id"] == rental {
			agreement = row["digest"].(string)
		}
	}
	if len(agreement) != 64 {
		t.Fatal("seller missing the property hire agreement")
	}
	j.request(j.owner, "POST", seller+"earnings", obj{"version": 1, "digest": agreement}, 200)
	billed := refresh("PAYMENT_PENDING")
	invoice := billed.Provider.Invoice
	if invoice == nil || !invoice.Valid(billed) || invoice.Amount != amount || invoice.Policy != policy || invoice.Rental == nil || invoice.Rental.Agreement != agreement || invoice.Rental.Deposit != 4000 || invoice.Fee != 120 {
		t.Fatal("incorrect property-linked rental invoice")
	}
	approved := authorize(billed, "PAY", invoice.Digest)
	owner.post(path+"/authorize", domainkit.SupplyReview{Version: approved.Version, Action: "CONFIRM_RENTAL", Digest: invoice.Digest}, 409)
	checkout := domainkit.SupplyCheckout{Version: approved.Version, Digest: invoice.Digest, Email: "owner@example.test"}
	collection := dataOf[domainkit.SupplyCheckoutResult](t, owner.post(path+"/checkout", checkout, 200))
	if collection.Intent.IsZero() || collection.Checkout == nil || collection.Amount != amount {
		t.Fatal("incorrect property hire checkout")
	}
	ref := strings.TrimPrefix(*collection.Checkout, "https://checkout.paystack.test/")
	if ref == *collection.Checkout || !p.paystack.pay(ref, "success") {
		t.Fatal("missing disposable equipment charge")
	}
	if res := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); res.status >= 300 {
		t.Fatal("equipment webhook", res.status)
	}
	payment := func() domainkit.SupplyPayment { return dataOf[domainkit.SupplyPayment](t, owner.get(path+"/payment")) }
	eventually(t, 60*time.Second, "verified equipment charge", func() bool {
		v := payment()
		if v.Funded || v.Allocation != nil {
			t.Fatal("funded before settlement")
		}
		return v.State == "VERIFIED_SUCCESS"
	})
	j.paymentCommand("transaction-funding", obj{"intent_id": collection.Intent, "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "owner-bank-" + collection.Intent.String(), "approvers": []string{"finance-a", "finance-b"}})
	eventually(t, 60*time.Second, "allocated equipment invoice", func() bool { return payment().Funded })
	funded := refresh("PAYMENT_PENDING")
	if !funded.RentalFundingConfirmed() || funded.Payment.Allocation.Seller != 5880 {
		t.Fatal("deposit or tax included in seller's hire allocation")
	}
	authorize(funded, "CONFIRM_RENTAL", invoice.Digest)
	confirmed := refresh("CONFIRMED")
	evidence := j.rentalMedia("owner-handover.png", "IMAGE")
	eventually(t, 100*time.Second, "authorized equipment collection starts", func() bool { return time.Now().After(start) })
	j.request(j.owner, "POST", seller+"handover", obj{"version": confirmed.Provider.Version, "digest": agreement, "detail": "Keys and machine checked by the owner", "media_id": evidence}, 200)
	out := refresh("OUT")
	j.request(j.owner, "POST", seller+"return", obj{"version": out.Provider.Version, "digest": agreement, "detail": "Unilateral return denied", "usage_minutes": 1}, 409)
	authorize(out, "RETURN_RENTAL", invoice.Digest)
	returned := refresh("RETURNED")
	j.request(j.owner, "POST", seller+"inspect", obj{"version": returned.Provider.Version, "digest": agreement, "detail": "Safe after use", "safe": true, "damage_minor": 0, "media_id": j.rentalMedia("owner-inspection.png", "IMAGE")}, 200)
	due := refresh("REFUND_DUE")
	if due.Payment == nil || due.Payment.Intent != collection.Intent || due.Payment.Refunded != 0 {
		t.Fatal("inspection misrepresented deposit settlement")
	}
	j.request(j.owner, "POST", seller+"close", obj{"version": due.Provider.Version, "digest": agreement}, 409)
	t.Log("Direct Owner hire confirmed, collected and returned with the segregated deposit still awaiting settlement")
}
