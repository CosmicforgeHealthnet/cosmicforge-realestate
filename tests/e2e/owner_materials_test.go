package e2e

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

type ownerProcurement struct {
	principal, property ids.ID
	token               string
	version             int64
	request             func(string, string, any) response
	get                 func(string) response
	post                func(string, any, int) response
}

func verifiedOwnerProcurement(t *testing.T, p *crossEnv) ownerProcurement {
	t.Helper()
	owner, principal := p.activeOwner(t)
	const prefix = "/api/v1/owner"
	pdf := func(label string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(label), 200)...) }
	idDoc := p.platformEnv.upload(t, owner, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("owner identity "))
	mustStatus(t, p.asUser(owner, "POST", prefix+"/verification", map[string]any{"evidence": []map[string]any{{"media_id": idDoc, "evidence_type": "ID_DOCUMENT_FRONT"}}}, ids.New().String()), 201)
	eventually(t, 45*time.Second, "material buyer identity", func() bool {
		return bytes.Contains(mustStatus(t, p.asUser(owner, "GET", prefix+"/verification", nil, ""), 200).body, []byte(`"status":"VERIFIED"`))
	})
	created := mustStatus(t, p.asUser(owner, "POST", prefix+"/properties", map[string]any{"category": "RESIDENTIAL", "property_type": "APARTMENT", "title": "Material delivery site", "address": map[string]string{"line1": ids.New().String() + " Supply Road", "city": "Lagos", "state_region": "Lagos", "country_code": "NG"}}, ids.New().String()), 201)
	buyer := titledOwner(t, p, owner, principal, ids.MustParse(idOf(dataOf[map[string]any](t, created))))
	p.secureOwnerFixture(owner)
	return buyer
}

// titledOwner proves the owner's title to a property and buys for it.
func titledOwner(t *testing.T, p *crossEnv, owner string, principal, property ids.ID) ownerProcurement {
	t.Helper()
	request := func(method, path string, body any) response {
		t.Helper()
		key := ""
		if method == "POST" {
			key = ids.New().String()
		}
		return p.asUser(owner, method, "/api/v1/owner"+path, body, key)
	}
	get := func(path string) response { t.Helper(); return mustStatus(t, request("GET", path, nil), 200) }
	post := func(path string, body any, status int) response {
		t.Helper()
		return mustStatus(t, request("POST", path, body), status)
	}
	deed := p.platformEnv.upload(t, owner, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("owner deed "+property.String()), 200)...))
	pp := "/properties/" + property.String()
	post(pp+"/ownership", map[string]any{"documents": []map[string]any{{"media_id": deed, "document_type": "DEED_OF_ASSIGNMENT"}}}, 200)
	post(pp+"/verification", nil, 200)
	var sourceVersion int64
	eventually(t, 45*time.Second, "owner property authority", func() bool {
		var v struct {
			Primary struct {
				Status  string
				Version int64
			}
		}
		get(pp+"/ownership").data(t, &v)
		sourceVersion = v.Primary.Version
		return v.Primary.Status == "VERIFIED" && sourceVersion > 0
	})
	return ownerProcurement{principal, property, owner, sourceVersion, request, get, post}
}

// supplier is a verified seller with one published product in stock.
type supplier struct {
	token, email, warehouse, product, variant string
	policy                                    ids.ID
	mason                                     string // an approved artisan of another company
}

// This buyer is an independent property owner. Every approval, dispatch,
// invoice and refund below uses the same published listing and test rail.
func exerciseOwnerMaterials(t *testing.T, p *crossEnv, s supplier, reviewer, supervisor string, mfa *bizUser) {
	t.Helper()
	s.sells(t, p, verifiedOwnerProcurement(t, p), func(claimID string, principal ids.ID, purchase domainkit.SupplyOrder, admin func(string, string, any) map[string]any) {
		exerciseOwnerRefund(t, p, reviewer, supervisor, mfa, claimID, principal, purchase, admin)
	})
	t.Log("Owner accepted partial deliveries and reconciled a protected purchase, return and full refund to the original instrument")
}

// sells delivers two bags in two parts, invoices them and is paid. With
// refund the owner sends both back; without it they stay on the site.
func (s supplier) sells(t *testing.T, p *crossEnv, buyer ownerProcurement, refund func(string, ids.ID, domainkit.SupplyOrder, func(string, string, any) map[string]any)) domainkit.SupplyOrder {
	t.Helper()
	seller, email, warehouse, product, variant, policy := s.token, s.email, s.warehouse, s.product, s.variant, s.policy
	tag := "OWNER-" + buyer.property.String()[24:]
	const vendor = platform.VendorArtisanAPIPrefix + "/vendor"
	const amount int64 = 1717000
	const tax int64 = 17000
	const orders = "/supply/orders"
	principal, property, sourceVersion := buyer.principal, buyer.property, buyer.version
	request, get, post := buyer.request, buyer.get, buyer.post
	// This session may already have verified earlier provider operations.
	// Refresh it before requesting a seller invoice or approving a return.
	oldCode := p.capturedCode(email)
	var challenge struct {
		ID string `json:"challenge_id"`
	}
	mustStatus(t, p.as(seller, "POST", platform.VendorArtisanAPIPrefix+"/auth/step-up/request", nil), 202).data(t, &challenge)
	var code string
	eventually(t, 25*time.Second, "supply seller step-up", func() bool { code = p.capturedCode(email); return code != oldCode })
	mustStatus(t, p.as(seller, "POST", platform.VendorArtisanAPIPrefix+"/auth/step-up/verify", map[string]string{"challenge_id": challenge.ID, "code": code}), 200)
	mustStatus(t, p.as(seller, "POST", vendor+"/inventory/receive", map[string]any{"warehouse_id": warehouse, "sku_id": variant, "batch": tag, "qty": "2", "unit": "BAG", "owner_ref": "VENDOR"}), 201)
	if !bytes.Contains(get("/supply/catalogue?kind=products&property_id="+property.String()).body, []byte(product)) {
		t.Fatal("missing owner supply catalogue entry")
	}
	read := func(id ids.ID) domainkit.SupplyOrder {
		t.Helper()
		return dataOf[domainkit.SupplyOrder](t, get(orders+"/"+id.String()))
	}
	refresh := func(id ids.ID) domainkit.SupplyOrder {
		t.Helper()
		for range 4 {
			current := read(id)
			r := request("POST", orders+"/"+id.String()+"/reconcile", map[string]any{"version": current.Version})
			if r.status == 409 {
				time.Sleep(150 * time.Millisecond)
				continue
			}
			return dataOf[domainkit.SupplyOrder](t, mustStatus(t, r, 200))
		}
		t.Fatal("owner failed to reconcile current supply order")
		return domainkit.SupplyOrder{}
	}
	approve := func(o domainkit.SupplyOrder, action, digest string) domainkit.SupplyOrder {
		t.Helper()
		body := domainkit.SupplyReview{Version: o.Version, Action: action, Digest: digest}
		return dataOf[domainkit.SupplyOrder](t, post(orders+"/"+o.ID.String()+"/authorize", body, 200))
	}
	order := func(in domainkit.SupplyInput) domainkit.SupplyOrder {
		t.Helper()
		draft := dataOf[domainkit.SupplyOrder](t, post(orders, in, 201))
		path := orders + "/" + draft.ID.String()
		post(path+"/authorize", domainkit.SupplyReview{Version: draft.Version, Action: "AUTHORIZE", Digest: strings.Repeat("0", 64)}, 409)
		approve(draft, "AUTHORIZE", draft.Digest)
		return refresh(draft.ID)
	}
	sku := ids.MustParse(variant)
	terms := domainkit.ManagedTerms{Listing: ids.MustParse(product), Revision: 1, Currency: "NGN", Deadline: time.Now().UTC().Add(10 * time.Minute), SourceVersion: sourceVersion, Unit: "BAG", Quantity: "2", Tax: tax, Amount: amount, Variant: &sku}
	input := domainkit.SupplyInput{Action: domainkit.ManagedPurchase, Property: property, Terms: terms}
	stale := input
	stale.Terms.SourceVersion++
	post(orders, stale, 409)
	purchase := order(input)
	if purchase.State != "RESERVED" || purchase.Provider == nil {
		t.Fatal("owner purchase not reserved")
	}
	supplier := vendor + "/managed-supply/" + purchase.Provider.ID.String()
	for i, ref := range []string{tag + "-1", tag + "-2"} {
		dispatch := map[string]any{"version": purchase.Provider.Version, "quantity": "1", "reference": ref}
		mustStatus(t, p.as(seller, "POST", supplier+"/dispatch", dispatch), 200)
		mustStatus(t, p.as(seller, "POST", supplier+"/dispatch", dispatch), 409)
		purchase = refresh(purchase.ID)
		if purchase.State != "DISPATCHED" || purchase.Provider == nil || len(purchase.Provider.Deliveries) != i+1 {
			t.Fatal("missing owner dispatch")
		}
		approve(purchase, "ACCEPT", purchase.Provider.Deliveries[0].Digest)
		purchase = refresh(purchase.ID)
		if purchase.Pending != nil || purchase.Provider.Deliveries[0].Decision != "ACCEPT" {
			t.Fatal("missing delivery acceptance")
		}
		if i == 0 {
			if purchase.State != "RESERVED" {
				t.Fatal("partial delivery closed the whole order")
			}
			mustStatus(t, p.as(seller, "POST", supplier+"/invoice", map[string]int64{"version": purchase.Provider.Version}), 409)
		}
	}
	if purchase.State != "ACCEPTED" {
		t.Fatal("delivery did not complete")
	}
	var invoice domainkit.SupplyInvoice
	mustStatus(t, p.as(seller, "POST", supplier+"/invoice", map[string]int64{"version": purchase.Provider.Version}), 201).data(t, &invoice)
	purchase = refresh(purchase.ID)
	if !invoice.Valid(purchase) || invoice.Policy != policy || invoice.Amount != amount || invoice.Tax != tax || invoice.Fee != 34000 {
		t.Fatal("wrong owner invoice")
	}
	path := orders + "/" + purchase.ID.String()
	checkout := domainkit.SupplyCheckout{Version: purchase.Version, Digest: invoice.Digest, Email: "owner@example.test"}
	post(path+"/checkout", checkout, 409)
	purchase = approve(purchase, "PAY", invoice.Digest)
	checkout.Version = purchase.Version
	collection := dataOf[domainkit.SupplyCheckoutResult](t, post(path+"/checkout", checkout, 200))
	if collection.Intent == ids.Nil || collection.Checkout == nil || collection.Amount != amount {
		t.Fatal("wrong owner checkout")
	}
	post(path+"/checkout", checkout, 409)
	ref := strings.TrimPrefix(*collection.Checkout, "https://checkout.paystack.test/")
	if ref == *collection.Checkout || !p.paystack.pay(ref, "success") {
		t.Fatal("missing disposable charge")
	}
	if res := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); res.status >= 300 {
		t.Fatal("charge webhook", res.status)
	}
	payment := func() domainkit.SupplyPayment {
		t.Helper()
		return dataOf[domainkit.SupplyPayment](t, get(path+"/payment"))
	}
	eventually(t, 90*time.Second, "verified owner collection", func() bool {
		v := payment()
		if v.Funded || v.Allocation != nil {
			t.Fatal("owner charge reported as funded before settlement")
		}
		return v.State == "VERIFIED_SUCCESS"
	})
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	admin := func(method, path string, body any) map[string]any {
		t.Helper()
		return p.checked(p.signedCall(platform.AdminService, platform.PaymentService, finance, method, "/internal/v1/"+path, body, ids.New().String()), 200)
	}
	admin("POST", "transaction-funding", map[string]any{"intent_id": collection.Intent, "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "owner-bank-" + collection.Intent.String(), "approvers": []string{"finance-a", "finance-b"}})
	purchase = refresh(purchase.ID)
	if purchase.Payment == nil || !purchase.Payment.Funded || purchase.Payment.Intent != collection.Intent || purchase.Payment.Allocation == nil || purchase.Payment.Allocation.Seller != 1666000 || purchase.Payment.Allocation.Released != 0 {
		t.Fatal("missing protected owner allocation")
	}
	if refund == nil {
		return purchase
	}
	claimInput := domainkit.SupplyInput{Action: domainkit.ManagedReturn, Property: property, Terms: domainkit.ManagedTerms{SourceVersion: sourceVersion, Listing: terms.Listing, Revision: purchase.Provider.Version, Currency: "NGN", Deadline: time.Now().UTC().Add(10 * time.Minute), Original: &purchase.ID, Claim: "RETURN", Scope: "Return both unopened bags", Delivery: invoice.Delivery}}
	claim := order(claimInput)
	if claim.Provider == nil || claim.State != "CLAIM_OPEN" {
		t.Fatal("missing owner claim")
	}
	claimID := claim.Provider.ID.String()
	for n, action := range []string{"AUTHORIZE", "RECEIVED"} {
		if len(claim.Provider.Claim) != n+1 {
			t.Fatal("missing source receipt evidence")
		}
		step := map[string]any{"version": claim.Provider.Version, "action": action, "digest": claim.Provider.Claim[n].Digest, "reason": "Both unopened bags returned intact", "reference": tag + "-RETURN"}
		mustStatus(t, p.as(seller, "POST", vendor+"/managed-supply/"+claimID+"/claim", step), 200)
		claim = refresh(claim.ID)
	}
	if claim.State != "CLAIM_OFFERED" || len(claim.Provider.Claim) != 3 {
		t.Fatal("missing return receipt")
	}
	approve(claim, "ACCEPT", claim.Provider.Claim[2].Digest)
	if v := refresh(claim.ID); v.State != "CLAIM_CLOSED" || payment().Refunded != 0 {
		t.Fatal("physical acknowledgement moved money")
	}
	refund(claimID, principal, purchase, admin)
	purchase = refresh(purchase.ID)
	if purchase.Payment == nil || purchase.Payment.Refunded != amount || payment().Refunded != amount {
		t.Fatal("refund missing from original owner invoice")
	}
	today := time.Now().UTC()
	var report struct {
		Supply struct{ Funded, Refunded map[string]int64 }
	}
	get("/reports/portfolio?property_id="+property.String()+"&from="+today.AddDate(0, 0, -1).Format(time.DateOnly)+"&to="+today.Format(time.DateOnly)).data(t, &report)
	if report.Supply.Funded["NGN"] != amount || report.Supply.Refunded["NGN"] != amount {
		t.Fatal("owner property report did not reconcile")
	}
	return purchase
}

func exerciseOwnerRefund(t *testing.T, p *crossEnv, reviewer, supervisor string, mfa *bizUser, claimID string, principal ids.ID, purchase domainkit.SupplyOrder, admin func(string, string, any) map[string]any) {
	t.Helper()
	var caseID string
	eventually(t, 90*time.Second, "property return reaches Admin", func() bool {
		var cases struct{ Items []struct{ ID string } }
		mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases?kind=FINANCIAL_REMEDY&state=OPEN", nil, "", ""), 200).data(t, &cases)
		for _, item := range cases.Items {
			r := mustStatus(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases/"+item.ID, nil, "", ""), 200)
			if bytes.Contains(r.body, []byte("goods-return:"+claimID)) {
				for _, field := range []string{"PROPERTY_SUPPLY", "receipt_digest", "source_digest", purchase.Provider.ID.String()} {
					if !bytes.Contains(r.body, []byte(field)) {
						t.Fatal("missing property return evidence", field)
					}
				}
				caseID = item.ID
				return true
			}
		}
		return false
	})
	path := "/cases/" + caseID
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", path+"/claim", map[string]any{}, "", ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", path+"/propose", map[string]string{"outcome": "APPROVED", "rationale": "Owner and supplier confirmed both bags returned"}, "", ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", path+"/decide", map[string]string{"rationale": "Verified invoice and receipt digests"}, mfa.code(t), ids.New().String()), 200)
	var review map[string]any
	eventually(t, 45*time.Second, "approved managed refund", func() bool {
		review = admin("GET", "goods-return-reviews/"+claimID, nil)
		return review["decision"] == "APPROVED"
	})
	if review["order_id"] != purchase.Provider.ID.String() || review["quote_id"] != purchase.ID.String() || review["allocation_id"] != purchase.Payment.Allocation.ID.String() || review["amount_minor"] != float64(purchase.Terms.Amount) {
		t.Fatal("wrong managed return authority")
	}
	allocation := p.checked(p.signedCall(platform.IndividualOwnerService, platform.PaymentService, serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: principal}, "GET", "/internal/v1/allocations/"+purchase.Payment.Allocation.ID.String(), nil, ""), 200)
	if allocation["intent_id"] != purchase.Payment.Intent.String() || len(allocation["lines"].([]any)) != 3 {
		t.Fatal("incorrect owner allocation")
	}
	ev := ids.New()
	p.checked(p.signedCall(platform.ArtisanService, platform.PaymentService, serviceauth.Delegation{}, "POST", "/internal/v1/remedy-evidence", map[string]any{"evidence_id": ev, "business_ref": "property-supply:" + purchase.Provider.ID.String(), "reference": claimID, "version": "1", "actor_ref": "inspector", "hash_ref": review["digest"], "observed_at": time.Now().Add(-time.Minute), "expires_at": time.Now().Add(time.Hour)}, ids.New().String()), 200)
	authority := "goods-return:" + claimID + ":" + review["digest"].(string)
	exerciseRefundShares(t, admin, review, allocation, ev, authority, claimID, "goods", "tax", purchase.Terms.Amount, 1, "ORIGINAL_INSTRUMENT")
}
