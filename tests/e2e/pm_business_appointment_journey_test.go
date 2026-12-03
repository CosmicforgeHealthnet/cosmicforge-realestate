package e2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// addVerifiedProperty adds another hospitality property (with its own
// branch) through the Business API; its authority is verified by the real
// verification-service and it is activated.
func (b *bizEnv) addVerifiedProperty(code, name string) ids.ID {
	t, p := b.t, b.p
	t.Helper()
	branch := dataOf[struct {
		ID ids.ID `json:"id"`
	}](t, b.must(b.owner, "POST", "/branches", map[string]any{"name": name + " branch", "timezone": "Africa/Lagos", "currency": "NGN"}, 201))
	prop := dataOf[bizNode](t, b.must(b.owner, "POST", "/properties", map[string]any{"branch_id": branch.ID, "code": code, "name": name, "capacity_code": "HOSPITALITY", "attributes": map[string]any{"classification": "HOTEL"}}, 201))
	deed := p.upload(b.owner.access, "VERIFICATION_DOCUMENT", "deed.pdf", "application/pdf", pdf("certificate of occupancy "+code), map[string]any{"document_type": "TITLE_DEED"})
	b.must(b.owner, "POST", "/inventory-nodes/"+prop.ID.String()+"/verification", map[string]any{"version": prop.Version, "create_case": true, "evidence_media_id": deed, "evidence_type": "TITLE_DEED"}, 200)
	eventually(t, 60*time.Second, "second property authority VERIFIED", func() bool {
		r := b.call(b.owner, "GET", "/inventory-nodes/"+prop.ID.String()+"/verification", nil)
		var v struct {
			CaseID ids.ID `json:"case_id"`
			Status string `json:"status"`
		}
		_ = json.Unmarshal(dataRaw(r), &v)
		if v.Status == "VERIFIED" {
			return true
		}
		if !v.CaseID.IsZero() {
			b.stepUp(b.owner)
			b.call(b.owner, "POST", "/inventory-nodes/"+prop.ID.String()+"/verification", map[string]any{"version": b.node(prop.ID).Version, "verification_id": v.CaseID})
		}
		return false
	})
	n := b.node(prop.ID)
	b.must(b.owner, "POST", "/inventory-nodes/"+prop.ID.String()+"/lifecycle", map[string]any{"version": n.Version, "tree_version": n.TreeVersion, "state": "ACTIVE", "reason": "Activate verified physical inventory"}, 200)
	return prop.ID
}

// TestPMJ04J15BusinessVolumeAppointmentAndFeeRealProcess certifies J04 and
// the Business-paid half of J15 with real processes (gateway, Business,
// property-manager, payment with a provider double, verification, media,
// notification, admin): an organisation finds a verified hospitality manager
// in the Business app, locks one quote for two of its verified properties,
// appoints; the manager accepts and both sides accept the exact agreement
// digest; Business creates one source assignment per property and activates
// each under its own approval, evidence and MFA; PM projects both mandates
// and bills the fee. The organisation registers its payer wallet at
// payment-service and pays through the Business app (quote locked for the
// organisation's wallet under the Admin-authored MANAGER_FEE policy); after
// the provider's signed webhook Business allocates the manager's share to an
// authority it issues (payment-service posts the policy commission), PM
// reads the allocation back (collected, not yet earned), finance attests the
// provider settlement and Business releases on mandate, agreement and
// service-period evidence; PM settles the fee from payment-service's line.
func TestPMJ04J15BusinessVolumeAppointmentAndFeeRealProcess(t *testing.T) {
	p := startCrossPlatform(t)
	b := onboardBusiness(t, p)
	b.supplyBusiness()
	second := b.addVerifiedProperty("IKOYI-HOTEL", "Ikoyi Hotel")
	p.platformEnv.managerFeePolicy(t)

	tok, _ := p.domainUser(platform.DomainPropertyManager, "j04@manager.cross")
	pm := func(method, path string, body any) response {
		return p.as(tok, method, "/api/v1/property-manager"+path, body)
	}
	data := func(r response, status int) map[string]any {
		t.Helper()
		mustStatus(t, r, status)
		var out map[string]any
		r.data(t, &out)
		return out
	}
	profile, book := publishManagerOffer(t, p, tok, "J04 Hospitality", "HOSPITALITY_OPERATIONS", "HOSPITALITY",
		map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 2500000})

	// Discovery and a locked volume quote for two attested properties.
	if r := b.must(b.owner, "GET", "/managers/search?region_code=NG-LA", nil, 200); !strings.Contains(string(r.body), profile) {
		t.Fatalf("the Business app finds the manager: %s", r.body)
	}
	quote := dataOf[map[string]any](t, b.must(b.owner, "POST", "/manager-quotes", map[string]any{"profile_id": profile, "price_book_id": book,
		"billing_start": time.Now().UTC().Format("2006-01-02"), "term_months": 12, "properties": []map[string]any{
			{"property_id": b.property, "property_category": "HOSPITALITY", "region_code": "NG-LA"},
			{"property_id": second, "property_category": "HOSPITALITY", "region_code": "NG-LA"}}}, 201))
	if s, _ := json.Marshal(quote); !strings.Contains(string(s), b.property.String()) || !strings.Contains(string(s), second.String()) {
		t.Fatalf("quote scope %s", s)
	}
	appt := dataOf[map[string]any](t, b.must(b.owner, "POST", "/manager-appointments", map[string]any{"quote_id": quote["id"]}, 201))

	// The manager accepts; both sides accept the exact agreement digest.
	var request map[string]any
	eventually(t, 60*time.Second, "appointment request reaches the manager", func() bool {
		var list struct {
			Items []map[string]any `json:"items"`
		}
		pm("GET", "/appointment-requests", nil).data(t, &list)
		for _, it := range list.Items {
			if it["id"] == appt["id"] {
				request = it
			}
		}
		return request != nil
	})
	agreementID := data(pm("POST", "/appointment-requests/"+appt["id"].(string)+"/accept", map[string]any{"version": request["version"]}), 200)["agreement_id"].(string)
	agreement := data(pm("GET", "/agreements/"+agreementID, nil), 200)
	data(pm("POST", "/agreements/"+agreementID+"/accept", map[string]any{"digest": agreement["digest"]}), 200)
	b.must(b.owner, "POST", "/manager-agreements/"+agreementID+"/accept", map[string]any{"digest": strings.Repeat("0", 64)}, 409)
	accepted := dataOf[struct {
		Assignments []ids.ID `json:"assignment_ids"`
	}](t, b.must(b.owner, "POST", "/manager-agreements/"+agreementID+"/accept", map[string]any{"digest": agreement["digest"]}, 200))
	if len(accepted.Assignments) != 2 {
		t.Fatalf("one source assignment per property: %v", accepted.Assignments)
	}

	// Each assignment is activated under its own approval, evidence and MFA.
	for _, id := range accepted.Assignments {
		as := b.opsGet("/manager-assignments/" + id.String())
		property := b.property
		if r := b.call(b.owner, "GET", "/manager-assignments/"+id.String(), nil); strings.Contains(string(r.body), second.String()) {
			property = second
		}
		evidence := []ids.ID{p.upload(b.owner.access, "DOCUMENT", "agreement.pdf", "application/pdf", pdf("signed management agreement "+id.String()), map[string]any{"document_type": "MANAGEMENT_AGREEMENT"})}
		approval := b.approval("EXTERNAL_MANAGER_ACCESS", "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": as.ID, "action": "ACTIVATE", "version": as.Version}, "PROPERTY", property)
		b.opsMove(b.owner, "/manager-assignments", as, map[string]any{"action": "ACTIVATE", "approval_id": approval, "evidence_refs": evidence})
	}
	eventually(t, 90*time.Second, "both Business mandates projected and the agreement ACTIVE", func() bool {
		var list struct {
			Items []map[string]any `json:"items"`
		}
		pm("GET", "/mandates", nil).data(t, &list)
		return len(list.Items) == 2 && data(pm("GET", "/agreements/"+agreementID, nil), 200)["state"] == "ACTIVE"
	})

	// J15 (Business payer): PM bills; the fee becomes payable once the
	// manager's earnings wallet is attested.
	var fee map[string]any
	eventually(t, 90*time.Second, "the fee is billed", func() bool {
		var list struct {
			Items []map[string]any `json:"items"`
		}
		pm("GET", "/fees", nil).data(t, &list)
		if len(list.Items) > 0 && list.Items[0]["state"] == "DUE" {
			fee = list.Items[0]
		}
		return fee != nil
	})
	fid := fee["id"].(string)
	amount := int64(fee["amount_minor"].(float64))
	if amount != 2*2500000 {
		t.Fatalf("fee for two units at the published price: %d", amount)
	}
	if inv := dataOf[map[string]any](t, b.must(b.owner, "GET", "/manager-fees/"+fid, nil, 200)); inv["payable"] != false {
		t.Fatalf("payable before the manager's earnings wallet: %v", inv)
	}
	if ben := data(pm("PUT", "/payout-beneficiary", map[string]any{"currency": "NGN"}), 200); ben["state"] != "VERIFIED" {
		t.Fatalf("beneficiary %v", ben)
	}
	b.stepUp(b.owner)
	wallet := dataOf[map[string]any](t, b.must(b.owner, "POST", "/manager-fees/payer-wallet", map[string]any{"currency": "NGN"}, 200))
	b.stepUp(b.owner)
	pay := dataOf[map[string]any](t, b.must(b.owner, "POST", "/manager-fees/"+fid+"/checkout", map[string]any{"payer_wallet_id": wallet["wallet_id"], "legal_party_reference": wallet["legal_party_reference"],
		"consent_reference": "board-resolution-j04", "email": "finance@lekki-suites.cross", "reason": "First month of hospitality management"}, 200))
	checkout, _ := pay["checkout_url"].(string)
	if pay["state"] != "CHECKOUT_PENDING" || !strings.HasPrefix(checkout, "https://checkout.paystack.test/") {
		t.Fatalf("checkout %v", pay)
	}
	ref := strings.TrimPrefix(checkout, "https://checkout.paystack.test/")
	if !p.paystack.pay(ref, "success") {
		t.Fatalf("unknown provider reference %s", ref)
	}
	if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); r.status >= 300 {
		t.Fatalf("webhook %d %s", r.status, r.body)
	}

	// Collected and allocated: VERIFIED at PM, net of the policy commission.
	var ob map[string]any
	eventually(t, 150*time.Second, "PM reads the Business allocation back", func() bool {
		ob = data(pm("GET", "/fees/"+fid, nil), 200)["obligation"].(map[string]any)
		return ob["state"] == "VERIFIED"
	})
	collection := ob["collection"].(map[string]any)
	if net := int64(collection["net_minor"].(float64)); net != amount-amount/10 {
		t.Fatalf("net of the 10%% commission: %v", collection)
	}

	// Finance attests the provider settlement; Business releases on
	// evidence and PM settles from payment-service's line state.
	p.checked(p.asServiceActor(platform.AdminService, platform.PaymentService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, "POST", "/internal/v1/transaction-funding",
		map[string]any{"intent_id": collection["intent_id"], "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "e2e-bank-reconciled", "approvers": []string{"finance-a", "finance-b"}}), 200)
	eventually(t, 240*time.Second, "the fee settles after the Business release", func() bool {
		return data(pm("GET", "/fees/"+fid, nil), 200)["obligation"].(map[string]any)["state"] == "SETTLED"
	})
	if r := b.must(b.owner, "GET", "/manager-fees/"+fid, nil, 200); !strings.Contains(string(r.body), `"state":"RELEASED"`) {
		t.Fatalf("the organisation's payment is RELEASED: %s", r.body)
	}
	other := onboardBusinessAs(t, p, "Other Hotels", "RC5550001")
	if r := other.call(other.owner, "GET", "/manager-fees/"+fid, nil); r.status < 400 {
		t.Fatalf("another organisation read the invoice: %d", r.status)
	}
}
