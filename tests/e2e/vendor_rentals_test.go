package e2e

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const gardenCategory = "vendor/garden-outdoor-property-exterior/gardening-tools"
const mowerType = "9303beff-fa8d-5c22-aafa-5603ed3e0fd9"

func (j *providerJourney) rentalMedia(name, purpose string) string {
	t := j.t
	t.Helper()
	document := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(name+" fixture\n"), 50)...)
	mime := "application/pdf"
	path := providerPrefix + "/workspaces/" + j.workspace
	input := map[string]any{"filename": name}
	if purpose == "IMAGE" {
		var buf bytes.Buffer
		img := image.NewRGBA(image.Rect(0, 0, 64, 64))
		copy(img.Pix, []byte(name))
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		document, mime = buf.Bytes(), "image/png"
		input["purpose"] = purpose
		path += "/product-uploads"
	} else {
		path += "/verification-uploads"
		if purpose != "" {
			input["purpose"], input["role"], input["category_key"] = purpose, "VENDOR", gardenCategory
		}
	}
	input["mime_type"], input["checksum_sha256"], input["size_bytes"] = mime, security.SHA256Hex(document), len(document)
	signed := j.request(j.owner, "POST", path, input, 201)
	upload := signed["upload"].(map[string]any)
	id := signed["media"].(map[string]any)["media_id"].(string)
	req, err := http.NewRequestWithContext(t.Context(), upload["method"].(string), upload["url"].(string), bytes.NewReader(document))
	if err != nil {
		t.Fatal(err)
	}
	if headers, ok := upload["headers"].(map[string]any); ok {
		for k, v := range headers {
			req.Header.Set(k, v.(string))
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		t.Fatalf("fixture upload failed: %d", resp.StatusCode)
	}
	path += "/" + id
	j.request(j.owner, "POST", path+"/complete", nil, 200)
	eventually(t, 30*time.Second, "Media scanned "+purpose, func() bool {
		return j.request(j.owner, "GET", path, nil, 200)["status"] == "READY"
	})
	return id
}

func (j *providerJourney) publishRental() string {
	t := j.t
	t.Helper()
	workspace := providerPrefix + "/workspaces/" + j.workspace
	j.request(j.owner, "PATCH", workspace, map[string]any{"expected_version": 1, "legal_name": "Test Garden Limited", "registration_country": "NG", "registration_registry": "CAC", "registration_number": "RC-GARDEN-1234"}, 200)
	verify := func(key, filename string) string {
		t.Helper()
		input := map[string]any{"requirement_key": key}
		purpose := ""
		if key == "CATEGORY_ELIGIBILITY" {
			input["role"], input["category_key"] = "VENDOR", gardenCategory
			purpose = key
		}
		input["media_ids"] = []string{j.rentalMedia(filename, purpose)}
		id := j.request(j.owner, "POST", workspace+"/verification-cases", input, 201)["id"].(string)
		path := providerPrefix + "/verification-cases/" + id
		j.request(j.owner, "POST", path+"/submit", nil, 202)
		eventually(t, 45*time.Second, key+" verified by Verification", func() bool { return j.request(j.owner, "GET", path, nil, 200)["status"] == "VERIFIED" })
		return id
	}
	legal := verify("BUSINESS_REGISTRATION", "registration.pdf")
	j.request(j.owner, "POST", providerPrefix+"/verification-cases/"+legal+"/refresh", nil, 200)
	flow := providerPrefix + "/onboarding/" + j.flow
	j.request(j.owner, "PUT", flow+"/role-details/VENDOR", map[string]any{"expected_version": 1, "details": map[string]any{"categories": []string{gardenCategory}, "merchant_models": []string{"RENTAL"}}}, 200)
	j.request(j.owner, "POST", flow+"/submit", nil, 202)
	category := verify("CATEGORY_ELIGIBILITY", "garden-supply.pdf")
	review := providerPrefix + "/verification-cases/" + category + "/eligibility-review"
	j.request(j.owner, "POST", review, nil, 200)
	j.decideCase(j.openCase("PROVIDER_ELIGIBILITY", "provider-category:"+category), "APPROVED")
	j.request(j.owner, "POST", review, nil, 200)
	const policies = "/vendor-artisan/categories/"
	rule := j.admin(false, policies+"drafts", map[string]any{
		"category_type_id": mowerType, "role": "VENDOR", "schema_version": 1, "version": 1, "effective_at": time.Now().UTC().Add(-time.Minute),
		"listing_modes": []string{"RENTAL"}, "conditions": []string{"NEW"}, "required_proofs": []string{"LEGAL", "CATEGORY"},
	}, 201)
	ruleID := rule["id"].(string)
	path := policies + ruleID
	j.admin(false, path+"/submit", map[string]any{"digest": rule["digest"]}, 200)
	j.admin(true, path+"/approve", map[string]any{"digest": rule["digest"], "rationale": "Confirm equipment rental policy"}, 200)
	mustStatus(t, adminRequest(t, j.gateway, j.supervisor, "POST", path+"/publish", nil, "", ids.New().String()), 200)
	product := j.request(j.owner, "POST", providerPrefix+"/vendor/products", map[string]any{
		"workspace_id": j.workspace, "category_type_id": mowerType, "schema_version": 1,
		"title": "Lawn mower", "description": "Battery mower with safety key", "currency": "NGN", "listing_modes": []string{"RENTAL"}, "media_ids": []string{j.rentalMedia("mower.png", "IMAGE")},
		"attributes": map[string]any{"brand": "Garden", "unit_of_sale": "PIECE", "condition": "NEW", "operator_required": false, "serial_required": true, "inspection_required": true},
		"variants":   []map[string]any{{"sku": "MOWER-ONE", "label": "Electric mower", "price_minor": 6000}},
		"region":     "NG-LA", "delivery_terms": "Pickup only", "return_terms": "Return to the depot", "warranty_terms": "Manufacturer terms apply",
	}, 201)["id"].(string)
	path = providerPrefix + "/vendor/products/" + product
	j.request(j.owner, "POST", path+"/submit", map[string]any{"version": 1}, 200)
	j.decideCase(j.openCase("MODERATION", "vendor-product:"+product+":1:"+ruleID), "KEEP")
	j.request(j.owner, "POST", path+"/publish", map[string]any{"version": 1}, 200)
	return product
}

func (j *providerJourney) activateRentalPolicy() ids.ID {
	j.t.Helper()
	a := j.policyAdmins()
	policy := hotelPolicyDraft("rental-v1", time.Now().UTC().Add(-time.Hour))
	policy["policy_key"], policy["contract_type"], policy["product"] = "VENDOR_RENTAL", "EQUIPMENT", "RENTAL"
	policy["release_conditions"] = []string{"RETURN"}
	policy["evidence_services"] = []string{string(platform.MarketplaceService)}
	rule := func(bearer string, bps int) []any {
		return []any{map[string]any{"component": "RENTAL", "bearer": bearer, "base": "COMPONENT_GROSS", "contract_ref": "test-only", "rate": map[string]any{"bps": bps, "rounding": "DOWN"}}}
	}
	policy["component_fees"], policy["component_taxes"] = rule("BENEFICIARY", 200), rule("PAYER", 100)
	id, v := a.draftAndSubmit(j.crossEnv, policy)
	a.approve(j.crossEnv, a.approver, a.approverMFA, id, v)
	mustStatus(j.t, a.call(j.crossEnv, a.author, "POST", "/financial-policies/"+id.String()+"/activate", map[string]any{}, ""), 200)
	return id
}

// TestVendorRentalAndVerifiedReviewRealProcess covers the buyer and owner
// paths through the gateway with separate signing identities for Payment.
func TestVendorRentalAndVerifiedReviewRealProcess(t *testing.T) {
	j := startProviderJourney(t, true)
	p := j.crossEnv
	customer, buyer := p.domainUser(platform.DomainMarketplace, "mower-buyer@example.test")
	other, _ := p.domainUser(platform.DomainMarketplace, "other-mower@example.test")
	product := j.publishRental()
	policy := j.activateRentalPolicy()
	t.Log("verified Vendor, approved listing and approved financial policy")
	seller := providerPrefix + "/vendor"
	depot := j.request(j.owner, "POST", seller+"/warehouses", map[string]any{"workspace_id": j.workspace, "name": "Garden depot", "region": "NG-LA", "address": "Warehouse A"}, 201)["id"].(string)
	registration := map[string]any{"product_id": product, "product_version": 1, "warehouse_id": depot, "serial": "MOWER-21", "rate_unit": "DAY", "rate_minor": 6000, "minimum_units": 1, "maximum_units": 3, "deposit_minor": 4000, "currency": "NGN", "collection_terms": "Return to original depot"}
	equipment := j.request(j.owner, "POST", seller+"/equipment", registration, 201)["id"].(string)
	j.request(j.owner, "POST", seller+"/equipment", registration, 409)
	j.request(j.owner, "POST", seller+"/equipment/"+equipment+"/inspections", map[string]any{"version": 1, "media_id": j.rentalMedia("safety.png", "IMAGE"), "safe": true, "ends_at": time.Now().UTC().AddDate(0, 0, 9), "detail": "Checked guard, battery and cutting blade"}, 200)
	start := time.Now().UTC().Add(6 * time.Second)
	quote := map[string]any{"equipment_id": equipment, "starts_at": start, "units": 1}
	rentals := buyerPrefix + "/rentals"
	terms := j.request(customer, "POST", rentals+"/quote", quote, 200)
	rental, digest := terms["id"].(string), terms["digest"].(string)
	buyerPath := rentals + "/" + rental + "/"
	ownerPath := seller + "/rentals/" + rental + "/"
	state := func(v int) map[string]any { return map[string]any{"digest": digest, "version": v} }
	j.request(other, "POST", buyerPath+"reserve", state(1), 404)
	j.request(customer, "POST", buyerPath+"reserve", state(1), 200)
	j.request(other, "POST", rentals+"/quote", quote, 409)
	j.request(j.owner, "POST", ownerPath+"earnings", state(2), 200)
	plan := j.request(customer, "GET", buyerPath+"payment-terms", nil, 200)
	if plan["amount_minor"] != float64(10060) || plan["tax_minor"] != float64(60) || plan["vendor_fee_minor"] != float64(120) || plan["deposit_minor"] != float64(4000) || plan["policy_id"] != policy.String() {
		t.Fatal("incorrect rental, deposit or tax terms", plan)
	}
	pay := state(3)
	pay["policy_id"], pay["amount_minor"] = policy, 10059
	j.request(customer, "POST", buyerPath+"pay", pay, 409)
	pay["amount_minor"] = 10060
	checkout := j.request(customer, "POST", buyerPath+"pay", pay, 200)
	intent := checkout["intent_id"].(string)
	ref := strings.TrimPrefix(checkout["checkout_url"].(string), "https://checkout.paystack.test/")
	if !p.paystack.pay(ref, "success") {
		t.Fatal("missing rental collection")
	}
	if hook := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); hook.status >= 300 {
		t.Fatal(string(hook.body))
	}
	eventually(t, 90*time.Second, "receipt and allocation", func() bool {
		return j.request(customer, "POST", buyerPath+"sync-payment", nil, 200)["state"] == "VERIFIED_SUCCESS"
	})
	confirm := state(4)
	confirm["payment_quote_id"] = rental
	j.request(customer, "POST", buyerPath+"confirm", confirm, 409)
	j.paymentCommand("transaction-funding", map[string]any{"intent_id": intent, "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "test-bank-rental", "approvers": []string{"finance-a", "finance-b"}})
	j.request(customer, "POST", buyerPath+"confirm", confirm, 200)
	t.Log("collection verified, segregated deposit and protected allocation confirmed")
	feedback := map[string]any{"source_kind": "RENTAL", "source_id": rental, "dimensions": map[string]int{"quality": 5, "safety": 4}, "detail": "Machine was clean and instructions were clear", "independent": true}
	j.request(customer, "POST", buyerPrefix+"/reviews", feedback, 404)
	handover := state(5)
	handover["detail"], handover["media_id"] = "Owner inspected before collection", j.rentalMedia("handover.png", "IMAGE")
	eventually(t, 10*time.Second, "agreed hire period begins", func() bool { return time.Now().After(start) })
	j.request(j.owner, "POST", ownerPath+"handover", handover, 200)
	returned := state(6)
	returned["detail"], returned["usage_minutes"] = "Returned to original depot", 1
	j.request(j.owner, "POST", ownerPath+"return", returned, 200)
	inspect := state(7)
	inspection := j.rentalMedia("inbound.png", "IMAGE")
	inspect["detail"], inspect["media_id"], inspect["damage_minor"], inspect["safe"] = "Return inspection completed without damage", inspection, 0, true
	j.request(j.owner, "POST", ownerPath+"inspect", inspect, 200)
	j.request(j.owner, "POST", ownerPath+"close", state(8), 409)
	j.refundRentalDeposit(buyer, policy, rental, inspection, digest)
	// A concurrent reconciliation may already have completed the close.
	response := send(t, "POST", p.gateway+ownerPath+"close", j.owner, "", state(8), ids.New().String())
	if response.status != 200 && response.status != 409 {
		t.Fatalf("close %d %s", response.status, response.body)
	}
	records := j.request(customer, "GET", rentals, nil, 200)["items"].([]any)
	if len(records) != 1 || records[0].(map[string]any)["state"] != "CLOSED" || records[0].(map[string]any)["refunded_minor"] != float64(4000) {
		t.Fatal("missing confirmed deposit return")
	}
	j.request(other, "POST", buyerPrefix+"/reviews", feedback, 404)
	review := j.request(customer, "POST", buyerPrefix+"/reviews", feedback, 202)["id"].(string)
	j.request(customer, "POST", buyerPrefix+"/reviews", feedback, 409)
	catalogue := buyerPrefix + "/catalogue/products/" + product + "/reviews"
	read := func() map[string]any { return j.request("", "GET", catalogue, nil, 200) }
	if read()["review_count"] != float64(0) {
		t.Fatal("unmoderated feedback became public")
	}
	j.decideCase(j.openCase("MODERATION", "feedback:"+review), "KEEP")
	eventually(t, 100*time.Second, "verified rental review visible", func() bool {
		d := read()
		if d["review_count"] != float64(1) {
			return false
		}
		raw, _ := json.Marshal(d)
		for _, private := range []string{buyer.String(), rental, digest, inspection, "MOWER-21", j.workspace} {
			if bytes.Contains(raw, []byte(private)) {
				t.Fatal("review disclosed private source data")
			}
		}
		return bytes.Contains(raw, []byte(feedback["detail"].(string)))
	})
}

func (j *providerJourney) paymentCommand(path string, body any) map[string]any {
	j.t.Helper()
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	return j.checked(j.signedCall(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/"+path, body, ids.New().String()), 200)
}

// These are signed test-service commands, not automatic Admin decisions.
// The ledger and remedy checks run in the actual Payment process. Only the
// segregated deposit line can fund this wallet credit.
func (j *providerJourney) refundRentalDeposit(buyer, policy ids.ID, rental, inspection, digest string) {
	t := j.t
	t.Helper()
	actor := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}
	receipt := j.checked(j.signedCall(platform.MarketplaceService, platform.PaymentService, actor, "GET", "/internal/v1/locked-quotes/"+rental+"/receipt", nil, ""), 200)
	allocations := receipt["allocations"].([]any)
	if len(allocations) != 1 {
		t.Fatalf("expected one allocation, found %d", len(allocations))
	}
	var line string
	for _, item := range allocations[0].(map[string]any)["lines"].([]any) {
		row := item.(map[string]any)
		if row["kind"] == "DEPOSIT" {
			if row["amount_minor"] != float64(4000) || row["state"] != "PROTECTED" || line != "" {
				t.Fatal("deposit was not separately protected")
			}
			line = row["line_id"].(string)
		}
	}
	if line == "" {
		t.Fatal("missing deposit liability")
	}
	authority := "rental-return:" + rental + ":" + digest
	j.paymentCommand("remedy-policies", map[string]any{"policy_id": policy, "approval_ref": "test-rental", "claim_seconds": 3600, "challenge_seconds": 3600, "review_seconds": 3600, "refund_seconds": 3600, "escalation_seconds": 3600, "reserve_extension_seconds": 3600, "notice_seconds": 3600, "cooling_seconds": 60, "dual_above_minor": 1, "allow_uncontested": true, "refund_strategies": []string{"WALLET_CREDIT"}, "evidence_services": []string{string(platform.ArtisanService)}})
	ev := ids.New()
	j.checked(j.signedCall(platform.ArtisanService, platform.PaymentService, serviceauth.Delegation{}, "POST", "/internal/v1/remedy-evidence", map[string]any{
		"evidence_id": ev, "business_ref": "rental:" + rental, "reference": inspection, "version": "8", "actor_ref": "inspector", "hash_ref": digest, "observed_at": time.Now().UTC().Add(-time.Second), "expires_at": time.Now().UTC().Add(time.Hour),
	}, ids.New().String()), 200)
	caseID := ids.New()
	j.paymentCommand("financial-cases", map[string]any{"case_id": caseID, "line_id": line, "kind": "REFUND_REVIEW", "contested_minor": 4000, "claimant_ref": "payer", "respondent_ref": rental, "authority_ref": authority, "reason_ref": "returned-equipment", "evidence_ids": []ids.ID{ev}})
	j.paymentCommand("financial-case-facts", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "REVIEW", "actor_ref": "reviewer", "authority_ref": authority, "reason_ref": "checked", "evidence_ids": []ids.ID{ev}})
	j.paymentCommand("financial-case-decisions", map[string]any{"case_id": caseID, "fact_id": ids.New(), "kind": "DECISION", "actor_ref": "decision-maker", "authority_ref": authority, "reason_ref": "return-payer", "evidence_ids": []ids.ID{ev}, "outcome": "RETURN_TO_PAYER", "reviewer_ref": "reviewer", "executor_ref": "executor", "approvers": []string{"approver-a", "approver-b"}})
	attempt := j.paymentCommand("refunds", map[string]any{"case_id": caseID, "line_id": line, "amount_minor": 4000, "destination_strategy": "WALLET_CREDIT", "authority_ref": authority, "approvers": []string{"approver-a", "approver-b"}, "evidence_ids": []ids.ID{ev}})
	j.paymentCommand("refunds/"+attempt["refund_id"].(string)+"/submit", nil)
}
