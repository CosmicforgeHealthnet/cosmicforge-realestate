package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestCustomerCompanyLeaseRealProcess is a business that leases a showroom
// from a company: a proposal, a letter of intent, the lease, and the first
// rent. The customer uses only Marketplace. The company's staff decide in
// their workspace and never see how the customer pays. The rent is paid to
// the company's own wallet, once.
func TestCustomerCompanyLeaseRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("bills belong to the consolidated Property Operations service")
	}
	p := startCrossPlatformWithDelivery(t, true, "", true)
	p.takes("COMMERCIAL_LEASE")
	p.opens("COMMERCIAL_LEASE", "COMMERCIAL_LEASE", "RENT", "ONE_TIME", "EXECUTED_LEASE")
	b := onboardBusinessAs(t, p, "Marina Places", "RC7654321", "leasing:read", "leasing:write", "finance:read", "finance:write", "content:read", "content:write")
	b.supplyBusiness()
	ada, eve := p.shopper("ada.trades@lease.cross"), p.shopper("eve.trades@lease.cross")

	// The company offers the space. Another person of the company approves it.
	const rent = 2400000
	photo := p.upload(b.owner.access, "DOCUMENT", "plan.pdf", "application/pdf", pdf("floor plan"), fields{"document_type": "FLOOR_PLAN"})
	offer := b.opsCreate(b.owner, "/market-offers", fields{"scope_id": b.property, "subject_id": b.unit, "kind": "COMMERCIAL_LEASE", "title": "Showroom on the marina", "amount_minor": rent, "currency": "NGN",
		"attributes": fields{"description": "A bright showroom on the ground floor, with parking and a loading bay behind.", "property_type": "SHOWROOM", "city": "Lagos", "state_region": "Lagos", "country_code": "NG",
			"media": []ids.ID{photo}, "terms": fields{"frequency": "ANNUAL", "term_months": 24, "permitted_use": []string{"RETAIL"}}}})
	offer = b.opsMove(b.owner, "/market-offers", offer, fields{"action": "SUBMIT"})
	b.stepUp(b.approver)
	b.opsMove(b.approver, "/market-offers", offer, fields{"action": "PUBLISH"})
	var place string
	var version any
	eventually(t, 60*time.Second, "the offer at Marketplace", func() bool {
		for _, x := range ada.items("/properties/search?journey=COMMERCIAL&limit=60") {
			if v := x.(fields); v["title"] == "Showroom on the marina" {
				place = idIn(v)
				version = ada.call(200, "GET", "/properties/"+place, nil)["property"].(fields)["version"]
				return true
			}
		}
		return false
	})

	// Everybody who sees the offer can open its plan; nothing else of the company.
	if link := eve.call(200, "POST", "/properties/"+place+"/media/"+photo.String()+"/link", nil); link["url"] == nil {
		t.Fatalf("the floor plan opens as %v", link)
	}
	eve.call(404, "POST", "/properties/"+place+"/media/"+ids.New().String()+"/link", nil)

	// The proposal, the letter and the lease.
	ada.call(201, "POST", "/letters-of-intent", fields{"property_id": place, "property_version": version, "business_name": "Ada Trading Ltd", "rent_minor": rent, "currency": "NGN", "frequency": "ANNUAL", "term_months": 24, "start_on": onDay(0),
		"commercial": fields{"permitted_use": "Retail showroom", "repairs_by": "SHARED", "insurance_by": "TENANT", "service_charge_by": "TENANT"}, "note": "We sell furniture"})
	talks := ada.matter("COMMERCIAL_LEASE", "commercial_deal", "LEAD")
	eve.call(404, "GET", "/transactions/"+idIn(talks), nil)
	var deals struct {
		Items []struct {
			opsRecord
			Counterparty string `json:"counterparty_reference"`
		} `json:"items"`
	}
	b.must(b.owner, "GET", "/commercial/deals?scope_id="+b.property.String(), nil, 200).data(t, &deals)
	if len(deals.Items) != 1 || !strings.HasPrefix(deals.Items[0].Counterparty, "marketplace-service:account:") {
		t.Fatalf("deals of the company %+v", deals.Items)
	}
	deal, customer := deals.Items[0].opsRecord, deals.Items[0].Counterparty
	paper := []ids.ID{p.upload(b.owner.access, "DOCUMENT", "lease.pdf", "application/pdf", pdf("commercial lease"), fields{"document_type": "LEASE_AGREEMENT"})}
	deal = b.opsMove(b.owner, "/commercial/deals", deal, fields{"action": "ISSUE_LOI", "evidence_refs": paper})
	lois := "/commercial/deals/" + deal.ID.String() + "/lois"
	letter := b.opsCreate(b.owner, lois, fields{"kind": "NON_BINDING", "title": "Letter of intent", "counterparty_reference": customer, "ends_at": time.Now().UTC().Add(20 * 24 * time.Hour)})
	b.opsMove(b.owner, lois, letter, fields{"action": "ISSUE", "evidence_refs": paper})
	ada.answers(ada.matter("LETTER_OF_INTENT", "commercial_loi", "ISSUED"), "SIGN", fields{"statement": "Ada Trading Ltd"})
	deal = b.opsMove(b.owner, "/commercial/deals", b.opsGet("/commercial/deals/"+deal.ID.String()), fields{"action": "NEGOTIATE", "amount_minor": rent, "currency": "NGN"})
	amount := int64(rent)
	approval := b.propertyApproval("COMMERCIAL_DEAL", "leasing:write", "", &amount, "NGN", map[string]any{"domain": "commercial_deal", "record_id": deal.ID, "action": "APPROVE", "version": deal.Version})
	b.stepUp(b.owner)
	deal = b.opsMove(b.owner, "/commercial/deals", deal, fields{"action": "APPROVE", "approval_id": approval})
	lease := b.opsCreate(b.owner, "/agreements", fields{"scope_id": b.property, "subject_id": deal.ID, "kind": "COMMERCIAL_LEASE", "title": "Commercial lease", "counterparty_reference": customer, "evidence_refs": paper})
	b.opsMove(b.owner, "/agreements", lease, fields{"action": "ISSUE", "evidence_refs": paper})
	ada.answers(ada.matter("AGREEMENT", "agreement", "ISSUED"), "SIGN", fields{"statement": "Ada Trading Ltd"})
	for _, step := range []fields{{"action": "SIGN", "evidence_refs": paper}, {"action": "ACTIVATE"}} {
		deal = b.opsMove(b.owner, "/commercial/deals", b.opsGet("/commercial/deals/"+deal.ID.String()), step)
	}
	ada.matter("COMMERCIAL_LEASE", "commercial_deal", "ACTIVE")

	// A charge can be paid when finance staff approved it, not before.
	starts := time.Now().UTC()
	charge := b.opsCreate(b.owner, "/rent-obligations", fields{"scope_id": b.property, "subject_id": deal.ID, "kind": "RENT", "title": "First year", "amount_minor": rent, "currency": "NGN", "starts_at": starts, "ends_at": starts.AddDate(1, 0, 0)})
	due := ada.matter("RENT", "rent_obligation")
	path := "/transactions/" + idIn(due) + "/payment"
	if bill := ada.call(200, "GET", path, nil); bill["payable"] != false || bill["reason"] != "NOT_BILLED_YET" {
		t.Fatalf("a charge without an approved receivable: %v", bill)
	}
	ada.call(409, "POST", path, fields{"amount_minor": rent})
	centre := dataOf[opsRecord](t, b.must(b.owner, "POST", "/cost-centres", fields{"property_id": b.property, "code": "LEASES", "name": "Leases", "reason": "Rent of the building"}, 201))
	owed := dataOf[opsRecord](t, b.must(b.owner, "POST", "/financial-obligations", fields{"property_id": b.property, "cost_centre_id": centre.ID, "direction": "RECEIVABLE", "category": "RENT", "counterparty_reference": customer,
		"source_type": "CONTRACT", "source_reference": "rent_obligation:" + charge.ID.String(), "amount_minor": rent, "currency": "NGN", "due_on": onDay(7), "reason": "First year of the lease"}, 201))
	charge = b.opsMove(b.owner, "/rent-obligations", b.opsGet("/rent-obligations/"+charge.ID.String()), fields{"action": "LINK_FINANCIAL_OBLIGATION", "external_reference": owed.ID.String()})
	ada.call(409, "POST", path, fields{"amount_minor": rent})
	approval = b.approval("COMMERCIAL_FINANCIAL_OBLIGATION", "finance:approve", "", &amount, "NGN", map[string]any{"obligation_id": owed.ID, "direction": "RECEIVABLE", "counterparty_reference": customer}, "COMPANY", b.owner.org)
	b.stepUp(b.owner)
	b.must(b.owner, "POST", "/financial-obligations/"+owed.ID.String()+"/approve", fields{"version": owed.Version, "approval_id": approval, "reason": "Due under the signed lease"}, 200)

	eve.call(404, "GET", path, nil)
	eve.call(404, "POST", path, fields{"amount_minor": rent})
	ref, shown := ada.opened(idIn(due), "")
	if shown["amount_minor"] != float64(rent) || shown["deposit_minor"] != 0.0 {
		t.Fatalf("rent bill %v", shown)
	}
	p.receives(ref, true)
	if paid := ada.matter("RENT", "rent_obligation", "SETTLED"); len(paid["next_actions"].([]any)) != 0 {
		t.Fatalf("a paid rent asks for %v", paid["next_actions"])
	}
	ada.call(409, "POST", path, fields{"amount_minor": rent})
	books := dataOf[struct {
		Obligation struct {
			State   string `json:"state"`
			Settled int64  `json:"settled_minor"`
		} `json:"obligation"`
	}](t, b.must(b.owner, "GET", "/financial-obligations/"+owed.ID.String(), nil, 200)).Obligation
	if books.State != "SETTLED" || books.Settled != rent {
		t.Fatalf("books of the company %+v", books)
	}

	// All of it went to the company, whose wallet is not the customer's.
	var intents, wallets int
	if err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT count(DISTINCT i.intent_id),count(DISTINCT l.wallet_id) FROM payment_intents i JOIN locked_quotes q ON q.quote_id=i.locked_quote_id JOIN allocation_snapshots a ON a.intent_id=i.intent_id JOIN allocation_lines l ON l.allocation_id=a.allocation_id WHERE q.business_ref=$1 AND l.wallet_id<>i.wallet_id`,
		"financial_obligation:"+owed.ID.String()+":1").Scan(&intents, &wallets); err != nil || intents != 1 || wallets != 1 {
		t.Fatalf("%d payments to %d wallets: %v", intents, wallets, err)
	}
}
