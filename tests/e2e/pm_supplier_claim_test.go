package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func exerciseManagerWarranty(t *testing.T, p *crossEnv, b *bizEnv, seller string, purchase managerPurchase, paid domainkit.SupplyOrder) {
	t.Helper()
	m := purchase.manager
	base := "/api/v1/property-manager"
	mandate := "/mandates/" + m.mandate.String()
	pm := func(method, path string, body any, want int) response {
		t.Helper()
		return mustStatus(t, p.as(m.tok, method, base+path, body), want)
	}
	receipt := func(id ids.ID) domainkit.ManagedResult {
		t.Helper()
		var status struct{ Provider domainkit.ManagedResult }
		pm("GET", mandate+"/supply-commands/"+id.String(), nil, 200).data(t, &status)
		return status.Provider
	}
	accepted := receipt(purchase.id)
	if accepted.State != "ACCEPTED" || accepted.Delivery == "" || accepted.Delivery != paid.Provider.Invoice.Delivery || accepted.Version != paid.Provider.Version || accepted.WarrantyDays < 1 {
		t.Fatal("manager did not receive the current signed delivery")
	}
	m.stepUp(t)
	// The original purchase and a later claim can straddle a permission revision.
	// Use the live, signed mandate scope for the separate approval.
	var authority struct {
		Version int64 `json:"source_version"`
	}
	pm("GET", "/supply-offers?mandate_source=BUSINESS&mandate_id="+m.mandate.String()+"&kind=GOODS", nil, 200).data(t, &authority)
	if authority.Version < paid.Terms.SourceVersion {
		t.Fatal("supplier mandate version moved backwards")
	}
	terms := map[string]any{"listing_id": paid.Terms.Listing, "listing_version": accepted.Version, "source_version": authority.Version, "original_command_id": purchase.id, "claim_kind": "WARRANTY", "delivery_digest": accepted.Delivery, "scope": "Material found damaged on opening", "currency": "NGN", "amount_minor": 0, "deadline": time.Now().UTC().Add(10 * time.Minute)}
	var ap struct{ ID ids.ID }
	pm("POST", "/approval-requests", map[string]any{"mandate_source": "BUSINESS", "mandate_id": m.mandate, "action": "SUPPLY_RETURN", "payload": terms, "amount_minor": 0, "currency": "NGN", "summary": "Repair material warranty"}, 201).data(t, &ap)
	b.stepUp(b.owner)
	b.must(b.owner, "POST", "/manager-approval-requests/"+ap.ID.String()+"/decision", map[string]any{"decision": "APPROVE", "version": 1}, 200)
	eventually(t, 30*time.Second, "zero amount warranty approval", func() bool {
		var state struct{ State string }
		pm("GET", "/approval-requests/"+ap.ID.String(), nil, 200).data(t, &state)
		return state.State == "APPROVED"
	})
	request := map[string]any{"mandate_source": "BUSINESS", "approval_request_id": ap.ID, "payload": terms}
	terms["claim_kind"] = "RETURN"
	pm("POST", mandate+"/returns", request, 409)
	terms["claim_kind"] = "WARRANTY"
	result := dataOf[pmReceipt](t, pm("POST", mandate+"/returns", request, 201))
	if result.State != "COMMITTED" {
		t.Fatalf("warranty source command %+v", result)
	}
	claim := receipt(result.ID)
	if claim.State != "CLAIM_OPEN" {
		t.Fatalf("warranty state %s", claim.State)
	}
	orderPath := "/supply/orders/" + result.ID.String()
	reconcile := func() domainkit.SupplyOrder {
		t.Helper()
		for range 3 {
			b.stepUp(b.owner)
			current := dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "GET", orderPath, nil, 200))
			res := b.call(b.owner, "POST", orderPath+"/reconcile", map[string]any{"version": current.Version})
			if res.status == 409 {
				continue
			}
			return dataOf[domainkit.SupplyOrder](t, mustStatus(t, res, 200))
		}
		t.Fatal("cannot read signed warranty evidence")
		return domainkit.SupplyOrder{}
	}
	record := reconcile()
	previous := accepted.Delivery
	for idx, action := range []string{"AUTHORIZE", "REPLACED"} {
		if record.Provider == nil || len(record.Provider.Claim) != idx+1 {
			t.Fatal("warranty evidence missing")
		}
		last := record.Provider.Claim[idx]
		if last.Digest != last.ComputeDigest() || last.Previous != previous || last.Kind != "WARRANTY" {
			t.Fatal("invalid warranty chain")
		}
		previous = last.Digest
		command := map[string]any{"version": last.Version, "digest": last.Digest, "reference": "MATERIAL-" + action, "action": action, "reason": "Replacement under the original warranty"}
		path := platform.VendorArtisanAPIPrefix + "/vendor/managed-supply/" + claim.ID.String() + "/claim"
		mustStatus(t, p.as(seller, "POST", path, command), 200)
		mustStatus(t, p.as(seller, "POST", path, command), 409)
		record = reconcile()
	}
	if record.State != "CLAIM_OFFERED" || len(record.Provider.Claim) != 3 {
		t.Fatal("seller cannot close a warranty")
	}
	decision := map[string]any{"version": record.Version, "action": "ACCEPT", "digest": previous}
	b.must(b.owner, "POST", orderPath+"/approve", decision, 409)
	decision["digest"] = record.Provider.Claim[2].Digest
	b.must(b.owner, "POST", orderPath+"/approve", decision, 200)
	closed := reconcile()
	if closed.State != "CLAIM_CLOSED" || closed.Pending != nil || len(closed.Provider.Claim) != 4 || receipt(result.ID).State != closed.State {
		t.Fatal("source approved warranty did not close")
	}
	t.Log("PM warranty approved, replacement reported and accepted by Business with immutable evidence")
}
