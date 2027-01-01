package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Use one private batch. A final cash sale consumes the returned unit so
// the following online checkout has exactly its own stock available.
func exerciseElectronicRegister(t *testing.T, p *crossEnv, owner, cashier, buyer, other string, buyerID ids.ID, workspace, warehouse, product, sku, reviewer, supervisor string, mfa *bizUser) {
	t.Helper()
	t.Log("Electronic register and offline cash reconciliation")
	policy := providerTestPolicy(t, p, "COMMERCE_POS", "RETAIL", "POS", "GOODS")
	vendor := platform.VendorArtisanAPIPrefix + "/vendor"
	post := func(token, path string, b any, want int) map[string]any {
		t.Helper()
		return providerRoute(t, p, token, "POST", vendor+"/pos/"+path, b, want)
	}
	lot := providerRoute(t, p, owner, "POST", vendor+"/inventory/receive", map[string]any{"warehouse_id": warehouse, "sku_id": sku, "batch": "REGISTER-1", "qty": "1", "unit": "BAG", "owner_ref": "VENDOR"}, 201)["lot_id"].(string)
	register := post(owner, "registers", map[string]any{"warehouse_id": warehouse, "label": "Collection counter"}, 201)["id"]
	device := ids.New()
	shift := post(cashier, "shifts", map[string]any{"register_id": register, "device_id": device, "opening_minor": 500}, 201)["id"].(string)
	line := map[string]any{"lot_id": lot, "product_id": product, "product_version": 1, "variant_id": sku, "quantity": "1", "unit": "BAG", "subtotal_minor": 850000}
	cart := map[string]any{"local_id": ids.New(), "device_id": device, "shift_id": shift, "currency": "NGN", "mode": "ELECTRONIC", "occurred_at": time.Now().UTC(), "lines": []any{line}, "amount_minor": 850000}
	post(cashier, "sync", cart, 400)
	sale := post(cashier, "electronic", map[string]any{"cart": cart, "buyer_ref": buyerID}, 201)
	id := sale["payment_id"].(string)
	approve := "electronic/" + id + "/earnings"
	agreement := map[string]any{"agreement_digest": sale["agreement_digest"]}
	post(cashier, approve, agreement, 403)
	post(owner, approve, agreement, 200)
	receipt := vendor + "/pos/receipts/" + id
	providerRoute(t, p, cashier, "GET", receipt, nil, 404)
	post(cashier, "shifts/"+shift+"/close", map[string]int{"counted_minor": 500}, 409)
	cart["mode"], cart["local_id"] = "OFFLINE_CASH", ids.New()
	conflict := post(cashier, "sync", cart, 202)
	if conflict["state"] != "REVIEW" || conflict["number"] != nil {
		t.Fatal("unreviewed offline sale", conflict)
	}
	post(owner, "sales/"+conflict["id"].(string)+"/dismiss", map[string]any{"amount_minor": 850000, "reason": "Unit is reserved for an electronic sale"}, 200)
	path := "/api/v1/marketplace/pos-charges/" + id
	providerRoute(t, p, other, "GET", path, nil, 404)
	terms := providerRoute(t, p, buyer, "GET", path, nil, 200)
	if terms["payment_id"] != id || terms["amount_minor"] != 858500.0 {
		t.Fatal("incorrect register total", terms)
	}
	consent := map[string]any{"payment_id": id, "terms_digest": terms["terms_digest"], "amount_minor": 850000, "authorize": true}
	providerRoute(t, p, buyer, "POST", path, consent, 409)
	consent["amount_minor"] = terms["amount_minor"]
	intent := fundProviderCharge(t, p, buyer, path, consent)
	eventually(t, 90*time.Second, "funded register receipt", func() bool {
		d := providerRoute(t, p, cashier, "GET", vendor+"/pos/electronic/"+id, nil, 200)
		return d["state"] == "SETTLED" && d["receipt_number"] == 1.0
	})
	d := providerRoute(t, p, cashier, "GET", receipt, nil, 200)
	if d["mode"] != "ELECTRONIC" || d["amount_minor"] != 858500.0 || d["included_tax_minor"] != 8500.0 {
		t.Fatal("incorrect receipt", d)
	}
	invoice := issueProviderInvoice(t, p, owner, workspace, "POS", id, 858500)
	checkProviderInvoice(t, p, owner, invoice, "COLLECTED", 858500, 0, 0)
	note := map[string]any{"version": 2, "reference": "POS-CREDIT-01", "reason": "Return of inspected goods", "amount_minor": 858500, "tax_minor": 8500}
	providerRoute(t, p, owner, "POST", invoice+"/credit-note", note, 200)
	providerRoute(t, p, owner, "POST", invoice+"/credit-note", note, 409)
	checkProviderInvoice(t, p, owner, invoice, "REVIEW", 858500, 0, 0)
	adjustment := map[string]any{"amount_minor": 858500, "reason": "Inspected unopened bag"}
	post(cashier, "sales/"+id+"/return", adjustment, 403)
	post(owner, "sales/"+id+"/return", adjustment, 202)
	providerRoute(t, p, buyer, "POST", path+"/release", consent, 409)
	refundRegister(t, p, id, intent, policy, reviewer, supervisor, mfa)
	eventually(t, 90*time.Second, "Payment-confirmed register refund", func() bool {
		d := providerRoute(t, p, owner, "GET", receipt, nil, 200)
		return d["state"] == "RETURN" && d["payment_state"] == "REFUNDED" && d["refunded_minor"] == 858500.0
	})
	if r := checkProviderInvoice(t, p, owner, invoice, "CREDITED", 858500, 0, 0); r["refunded_minor"] != 858500.0 || r["credit_minor"] != 858500.0 {
		t.Fatal("refund and credit", r)
	}
	cart["local_id"], cart["occurred_at"] = ids.New(), time.Now().UTC()
	external := post(cashier, "sync", cart, 201)
	if external["number"] != 2.0 || external["payment_id"] != nil || post(cashier, "sync", cart, 200)["id"] != external["id"] {
		t.Fatal("offline numbering or replay", external)
	}
	cart["local_id"], cart["occurred_at"], cart["mode"] = ids.New(), time.Now().UTC(), "CASH"
	post(cashier, "sales", cart, 409)
	// A second charge is kept: the customer releases it after the handover.
	kept := providerRoute(t, p, owner, "POST", vendor+"/inventory/receive", map[string]any{"warehouse_id": warehouse, "sku_id": sku, "batch": "REGISTER-2", "qty": "1", "unit": "BAG", "owner_ref": "VENDOR"}, 201)["lot_id"]
	line["lot_id"], cart["mode"], cart["local_id"], cart["occurred_at"] = kept, "ELECTRONIC", ids.New(), time.Now().UTC()
	second := post(cashier, "electronic", map[string]any{"cart": cart, "buyer_ref": buyerID}, 201)
	charge := second["payment_id"].(string)
	post(owner, "electronic/"+charge+"/earnings", map[string]any{"agreement_digest": second["agreement_digest"]}, 200)
	path = "/api/v1/marketplace/pos-charges/" + charge
	terms = providerRoute(t, p, buyer, "GET", path, nil, 200)
	consent = map[string]any{"payment_id": charge, "terms_digest": terms["terms_digest"], "amount_minor": terms["amount_minor"], "authorize": true}
	providerRoute(t, p, buyer, "POST", path+"/release", consent, 409)
	fundProviderCharge(t, p, buyer, path, consent)
	eventually(t, 90*time.Second, "second register receipt", func() bool {
		return providerRoute(t, p, cashier, "GET", vendor+"/pos/electronic/"+charge, nil, 200)["state"] == "SETTLED"
	})
	providerRoute(t, p, other, "POST", path+"/release", consent, 404)
	providerRoute(t, p, buyer, "POST", path+"/release", map[string]any{"payment_id": charge, "terms_digest": terms["terms_digest"], "amount_minor": 1, "authorize": true}, 409)
	if v := providerRoute(t, p, buyer, "POST", path+"/release", consent, 200); v["state"] != "RELEASED" {
		t.Fatal("released register charge", v)
	}
	line["lot_id"] = lot
	count := map[string]any{"counted_minor": 850400}
	closing := post(cashier, "shifts/"+shift+"/close", count, 200)
	if closing["variance_minor"] != -100.0 || closing["state"] != "VARIANCE" {
		t.Fatal("electronic amounts included in drawer", closing)
	}
	count["reason"] = "Supervisor confirmed the physical count"
	post(owner, "shifts/"+shift+"/approve-variance", count, 200)
	if v := providerRoute(t, p, owner, "GET", vendor+"/inventory/"+lot+"/reconciliation", nil, 200); v["balanced"] != true {
		t.Fatal("register lot mismatch", v)
	}
	exerciseCashInvoice(t, p, owner, cashier, workspace, warehouse, external["id"].(string))
	t.Log("Electronic refund confirmed and external register count approved")
}

// Review through Admin first, then use the same signed and dual-approved
// Payment case procedures as other protected collections.
func refundRegister(t *testing.T, p *crossEnv, id, intent string, policy ids.ID, reviewer, supervisor string, mfa *bizUser) {
	t.Helper()
	var detail struct {
		Case struct {
			ID         string
			Currency   string `json:"currency"`
			Ref        string `json:"source_reference"`
			Amount     int64  `json:"amount_minor"`
			Attributes struct {
				Digest     string `json:"digest"`
				Allocation string `json:"allocation_id"`
				Quote      string `json:"quote_id"`
			} `json:"attributes"`
		} `json:"case"`
	}
	eventually(t, 90*time.Second, "Admin register return review", func() bool {
		var cases struct {
			Items []struct {
				ID  string
				Ref string `json:"source_reference"`
			}
		}
		mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases?kind=FINANCIAL_REMEDY&state=OPEN", nil, "", ""), 200).data(t, &cases)
		for _, c := range cases.Items {
			if c.Ref == "pos-refund:"+id {
				mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases/"+c.ID, nil, "", ""), 200).data(t, &detail)
				if detail.Case.ID != c.ID || detail.Case.Ref != c.Ref {
					t.Fatal("wrong register case identity")
				}
				return true
			}
		}
		return false
	})
	review := detail.Case
	if review.Currency != "NGN" || review.Amount != 858500 || review.Attributes.Quote != id || len(review.Attributes.Digest) != 64 || review.Attributes.Allocation == "" {
		t.Fatal("wrong register review", review)
	}
	path := "/cases/" + review.ID
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", path+"/claim", map[string]any{}, "", ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", path+"/propose", map[string]any{"outcome": "APPROVED", "rationale": "Reviewed the original register receipt"}, "", ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", path+"/decide", map[string]any{"rationale": "Confirmed the exact payment and inspected goods"}, mfa.code(t), ids.New().String()), 200)
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	admin := func(path string, b any) map[string]any {
		t.Helper()
		return p.checked(p.signedCall(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/"+path, b, ids.New().String()), 200)
	}
	allocation := p.checked(p.signedCall(platform.MarketplaceService, platform.PaymentService, serviceauth.Delegation{}, "GET", "/internal/v1/allocations/"+review.Attributes.Allocation, nil, ""), 200)
	if allocation["intent_id"] != intent || len(allocation["lines"].([]any)) != 3 {
		t.Fatal("wrong register allocation", allocation)
	}
	admin("remedy-policies", map[string]any{"policy_id": policy, "approval_ref": review.ID, "claim_seconds": 3600, "challenge_seconds": 3600, "review_seconds": 3600, "refund_seconds": 3600, "escalation_seconds": 3600, "reserve_extension_seconds": 3600, "notice_seconds": 3600, "cooling_seconds": 60, "dual_above_minor": 1, "allow_uncontested": true, "refund_strategies": []string{"WALLET_CREDIT"}, "evidence_services": []string{string(platform.ArtisanService)}})
	ev := ids.New()
	p.checked(p.signedCall(platform.ArtisanService, platform.PaymentService, serviceauth.Delegation{}, "POST", "/internal/v1/remedy-evidence", map[string]any{"evidence_id": ev, "business_ref": "pos:" + id, "reference": review.ID, "version": "1", "actor_ref": "inspector", "hash_ref": review.Attributes.Digest, "observed_at": time.Now().Add(-time.Minute), "expires_at": time.Now().Add(time.Hour)}, ids.New().String()), 200)
	var refunded int64
	for _, raw := range allocation["lines"].([]any) {
		line := raw.(map[string]any)
		share := int64(line["amount_minor"].(float64))
		caseID := ids.New()
		authority := "pos-refund:" + review.ID
		admin("financial-cases", map[string]any{"case_id": caseID, "line_id": line["line_id"], "kind": "REFUND_REVIEW", "contested_minor": share, "claimant_ref": "payer", "respondent_ref": id, "authority_ref": authority, "reason_ref": "returned-goods", "evidence_ids": []ids.ID{ev}})
		admin("financial-case-facts", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "REVIEW", "actor_ref": "reviewer", "authority_ref": authority, "reason_ref": "checked", "evidence_ids": []ids.ID{ev}})
		admin("financial-case-decisions", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "DECISION", "actor_ref": "decision-maker", "authority_ref": authority, "reason_ref": "return-payer", "evidence_ids": []ids.ID{ev}, "outcome": "RETURN_TO_PAYER", "reviewer_ref": "reviewer", "executor_ref": "executor", "approvers": []string{"approver-a", "approver-b"}})
		attempt := admin("refunds", map[string]any{"case_id": caseID, "line_id": line["line_id"], "amount_minor": share, "destination_strategy": "WALLET_CREDIT", "authority_ref": authority, "approvers": []string{"approver-a", "approver-b"}, "evidence_ids": []ids.ID{ev}})
		admin("refunds/"+attempt["refund_id"].(string)+"/submit", nil)
		refunded += share
	}
	if refunded != review.Amount {
		t.Fatal("incomplete register remedy", refunded)
	}
}
