package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// linkRegistry stands in for the registry of linked accounts. The real one is
// proved with this service in tests/e2e.
type linkRegistry struct{ links map[string][]map[string]any }

func (l *linkRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.URL.Path, "/")
	list := l.links[parts[len(parts)-2]]
	if r.URL.Query().Get("scope") != "acquisitions.read" || r.URL.Query().Get("product") != "marketplace" || list == nil {
		list = []map[string]any{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": list})
}

type purchases struct {
	*fixture
	registry         *linkRegistry
	reviewer, second serviceauth.Delegation
}

func purchaseFixture(t *testing.T, peers ...string) *purchases {
	f, _ := canonicalFixture(t, peers...)
	reg := &linkRegistry{links: map[string][]map[string]any{}}
	srv := httptest.NewServer(reg)
	t.Cleanup(srv.Close)
	client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: string(platform.VerificationService), Tokens: f.signers[platform.PropertyOperationsService], Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	f.rt.Links.Registry = client
	admin := func() serviceauth.Delegation {
		return serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	}
	return &purchases{fixture: f, registry: reg, reviewer: admin(), second: admin()}
}

func (p *purchases) link(who serviceauth.Delegation) serviceauth.Delegation {
	customer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	p.registry.links[who.ActorID.String()] = append(p.registry.links[who.ActorID.String()], map[string]any{"link_id": ids.New(), "product": "marketplace", "subject_id": customer.ActorID, "scopes": []string{"acquisitions.read"}, "version": 1})
	return customer
}

func (p *purchases) owner(name, phone string) (serviceauth.Delegation, ids.ID) {
	p.t.Helper()
	me := p.join(&person{email: name + "@purchase.invalid", phone: phone})
	var account ids.ID
	if err := p.rt.Pool.QueryRow(p.t.Context(), `SELECT source_account_id FROM property_operations.account_origins WHERE account_id=$1 AND origin='OWNER'`, me.ActorID).Scan(&account); err != nil {
		p.t.Fatal(err)
	}
	// Verification decided about the person; the process journey takes the public path.
	p.exec(`INSERT INTO po_owner.verification_links(id,verification_id,verification_type,subject_type,subject_id,account_id,status,decided_at,expires_at,last_synced_at,created_at)
 VALUES($1,$2,'IDENTITY','USER',$3,$3,'VERIFIED',now(),now()+interval '1 day',now(),now())`, ids.New(), ids.New(), account)
	return me, account
}

func (p *purchases) property(owner ids.ID, line string) ids.ID {
	id := ids.New()
	p.ownerProperty(id, owner)
	p.exec(`INSERT INTO po_owner.property_addresses(property_id,line1,city,state_region,country_code,visibility,fingerprint,geocode_source,updated_at) VALUES($1,$2,'Lagos','Lagos','NG','APPROXIMATE',encode(sha256($2::text::bytea),'hex'),'OWNER',now())`, id, line)
	return id
}

func (p *purchases) sale(property ids.ID, unit *ids.ID, buyer ids.ID) ids.ID {
	p.t.Helper()
	id, offer := ids.New(), ids.New()
	p.exec(`INSERT INTO po_owner.sale_transactions(id,property_id,unit_id,sale_kind,status,currency,created_at,updated_at) VALUES($1,$2,$3,'PROPERTY','OFFERING','NGN',now(),now())`, id, property, unit)
	p.exec(`INSERT INTO po_owner.sale_offers(id,sale_id,buyer_ref_id,buyer_display_name,made_by,amount_minor,currency,financing,status,expires_at,created_at,updated_at) VALUES($1,$2,$3,'Buyer','BUYER',5000000000,'NGN','CASH','ACCEPTED',now()+interval '1 day',now(),now())`, offer, id, buyer)
	p.exec(`UPDATE po_owner.sale_transactions SET status='COMPLETED',accepted_offer_id=$2,buyer_ref_id=$3,agreed_price_minor=5000000000,completed_at=now() WHERE id=$1`, id, offer, buyer)
	return id
}

func (p *purchases) desk(want int, who serviceauth.Delegation, method, path string, body any) map[string]any {
	p.t.Helper()
	return p.signed(want, platform.MarketplaceService, who, method, "/desk/purchases"+path, body)
}

func (p *purchases) one(who serviceauth.Delegation) map[string]any {
	p.t.Helper()
	items := p.desk(200, who, "GET", "", nil)["items"].([]any)
	if len(items) != 1 {
		p.t.Fatalf("purchases %v", items)
	}
	return items[0].(map[string]any)
}

func satisfied() []map[string]any {
	var out []map[string]any
	for _, c := range []string{"HOLDER_IDENTITY", "AUTHORITY_TO_OFFER", "TITLE_DOCUMENT", "DUPLICATES_AND_CONFLICTS"} {
		out = append(out, map[string]any{"code": c, "outcome": "SATISFIED", "method": "DOCUMENT_REVIEW", "note": "Read the documents and compared the records."})
	}
	return out
}

// cleared shares the purchase and has the documents reviewed.
func (p *purchases) cleared(buyer serviceauth.Delegation) string {
	p.t.Helper()
	v := p.one(buyer)
	id := v["id"].(string)
	p.desk(400, buyer, "POST", "/"+id+"/sharing", map[string]any{"documents": true})
	p.desk(200, buyer, "POST", "/"+id+"/sharing", map[string]any{"documents": true, "consent_text_version": passport.ConsentText})
	v = p.desk(200, buyer, "POST", "/"+id+"/review", map[string]any{"version": v["version"], "evidence": []ids.ID{ids.New()}, "ask_to_build": true})
	decision := map[string]any{"version": v["version"], "decision": "CLEAR", "reason": "Deed and survey agree with the sale", "checks": satisfied(), "build": "CONFIRM", "build_until": time.Now().AddDate(1, 0, 0)}
	p.signed(403, platform.MarketplaceService, buyer, "POST", "/passports/purchases/"+id+"/decision", decision)
	if out := p.signed(200, platform.AdminService, p.reviewer, "POST", "/passports/purchases/"+id+"/decision", decision); out["title_state"] != "CLEARED" || out["build_state"] != "CONFIRMED" {
		p.t.Fatalf("decision %v", out)
	}
	return id
}

func (p *purchases) candidate(who serviceauth.Delegation) map[string]any {
	p.t.Helper()
	list := p.must(200, who, "GET", "/property-claims/candidates", nil).data["items"].([]any)
	if len(list) != 1 {
		p.t.Fatalf("candidates %v", list)
	}
	return list[0].(map[string]any)
}

func start(c map[string]any, workspace ids.ID) map[string]any {
	return map[string]any{"candidate_ref": c["candidate_ref"], "consent_ref": c["consent_ref"], "expected_version": c["expected_version"], "workspace_id": workspace}
}

func (p *purchases) confirmed(who serviceauth.Delegation) map[string]any {
	p.t.Helper()
	c := p.must(201, who, "POST", "/property-claims", start(p.candidate(who), who.OrganizationID)).data
	return p.must(200, who, "POST", "/property-claims/"+c["id"].(string)+"/confirm", map[string]any{"version": c["version"]}).data
}

func (p *purchases) approve(want string, c map[string]any) map[string]any {
	p.t.Helper()
	out := p.signed(200, platform.AdminService, p.reviewer, "POST", "/passports/claims/"+c["id"].(string)+"/decision", map[string]any{"version": c["version"], "decision": "APPROVE", "reason_code": "PURCHASE_PROVEN", "reason": "The purchase, the buyer and the documents agree"})
	if out["state"] != want {
		p.t.Fatalf("claim %v %v %v, want %s", out["state"], out["reason_code"], out["decision_reason"], want)
	}
	return out
}

// Somebody buys before they have an account here. Later their linked account
// receives exactly that property, the seller loses it, and nothing about the
// buyer was guessed from a name, a contact or the link alone.
func TestPurchaseBecomesTheBuyersProperty(t *testing.T) {
	p := purchaseFixture(t)
	seller, sellerAccount := p.owner("seller", "+2348030000101")
	home := p.property(sellerAccount, "4 Palm Road")
	seller, canonical := p.adopt(seller, authority.Owner, home)
	buyerHere, buyerAccount := p.owner("buyer", "+2348030000102")
	buyerHere, _ = p.adopt(buyerHere, authority.Owner)
	stranger, _ := p.owner("stranger", "+2348030000103")
	stranger, _ = p.adopt(stranger, authority.Owner)
	buyer := p.link(buyerHere)
	p.link(stranger)
	p.sale(home, nil, buyer.ActorID)

	v := p.one(buyer)
	if v["title_state"] != "PENDING" || v["state"] != "OPEN" || v["facts"].(map[string]any)["registration"] != "NOT_RECORDED" {
		t.Fatalf("purchase %v", v)
	}
	if p.count(`SELECT count(*) FROM property_operations.passport_gate('individual-owner',$1,'SALE',true,now()) WHERE problems @> '["PROOF_BLOCKING:SOLD"]'`, home) != 1 {
		t.Fatal("the sold property can be offered again")
	}
	if items := p.desk(200, p.link(stranger), "GET", "", nil)["items"].([]any); len(items) != 0 {
		t.Fatalf("another customer reads %v", items)
	}
	// Linking alone shares nothing: the buyer decides at Marketplace first.
	if r := p.must(200, buyerHere, "GET", "/property-claims/candidates", nil); len(r.data["items"].([]any)) != 0 || r.data["waiting_at_marketplace"].(float64) != 1 {
		t.Fatalf("shared without consent: %s", r.raw)
	}
	p.cleared(buyer)
	if r := p.must(200, stranger, "GET", "/property-claims/candidates", nil); len(r.data["items"].([]any)) != 0 {
		t.Fatalf("a stranger sees a purchase: %s", r.raw)
	}
	in := start(p.candidate(buyerHere), buyerHere.OrganizationID)
	stolen := map[string]any{}
	for k, x := range in {
		stolen[k] = x
	}
	stolen["workspace_id"] = stranger.OrganizationID
	if r := p.must(404, stranger, "POST", "/property-claims", stolen); r.code != "PURCHASE_NOT_FOUND" {
		t.Fatal(r.raw)
	}
	stolen["workspace_id"] = buyerHere.OrganizationID
	p.must(403, stranger, "POST", "/property-claims", stolen)
	c := p.must(201, buyerHere, "POST", "/property-claims", in).data
	p.must(409, buyerHere, "POST", "/property-claims", in)
	p.must(404, stranger, "GET", "/property-claims/"+c["id"].(string), nil)
	c = p.must(200, buyerHere, "POST", "/property-claims/"+c["id"].(string)+"/confirm", map[string]any{"version": c["version"]}).data
	if c["state"] != "UNDER_REVIEW" {
		t.Fatalf("claim %v", c)
	}
	// Neither a claim nor its confirmation moves anything.
	if p.count(`SELECT count(*) FROM po_owner.properties WHERE id=$1 AND owner_account_id=$2`, home, sellerAccount) != 1 {
		t.Fatal("moved without a decision")
	}
	// A link that ended meanwhile stops the approval.
	saved := p.registry.links[buyerHere.ActorID.String()]
	p.registry.links[buyerHere.ActorID.String()] = nil
	p.signed(409, platform.AdminService, p.reviewer, "POST", "/passports/claims/"+c["id"].(string)+"/decision", map[string]any{"version": c["version"], "decision": "APPROVE", "reason_code": "PURCHASE_PROVEN", "reason": "The purchase agrees"})
	p.registry.links[buyerHere.ActorID.String()] = saved
	p.approve("ATTACHED", c)
	if p.count(`SELECT count(*) FROM po_owner.properties p JOIN po_owner.ownership_records r ON r.property_id=p.id AND r.is_primary WHERE p.id=$1 AND p.owner_account_id=$2 AND r.claimant_account_id=$2 AND r.status='DRAFT'`, home, buyerAccount) != 1 {
		t.Fatal("the buyer did not receive the property for verification")
	}
	if p.count(`SELECT count(*) FROM po_owner.authority_documents WHERE property_id=$1 AND document_type='PURCHASE_EVIDENCE'`, home) != 1 {
		t.Fatal("the shared document was not reused")
	}
	if p.count(`SELECT count(*) FROM po_owner.ownership_parties WHERE property_id=$1 AND account_id=$2 AND status='ACTIVE'`, home, sellerAccount) != 0 {
		t.Fatal("the seller is still a party")
	}
	p.must(404, seller, "GET", "/properties/"+canonical[0].String(), nil)
	if p.count(`SELECT count(*) FROM property_operations.passport_gate('individual-owner',$1,'SALE',true,now()) WHERE problems @> '["PROOF_BLOCKING:SOLD"]'`, home) != 0 {
		t.Fatal("the new owner cannot ever offer the property")
	}
	if v = p.one(buyer); v["state"] != "ATTACHED" || v["claim_state"] != "ATTACHED" {
		t.Fatalf("purchase %v", v)
	}
	// Ending the sharing later does not undo a decided ownership.
	p.desk(200, buyer, "POST", "/"+v["id"].(string)+"/sharing/end", map[string]any{})
	if p.count(`SELECT count(*) FROM po_owner.properties WHERE id=$1 AND owner_account_id=$2`, home, buyerAccount) != 1 {
		t.Fatal("ending the consent took the property away")
	}
	// The seller may still object; that opens a case and moves nothing back.
	sold := p.must(200, seller, "GET", "/workspaces/"+seller.OrganizationID.String()+"/sold-claims", nil).data["items"].([]any)
	if len(sold) != 1 || strings.Contains(p.must(200, seller, "GET", "/workspaces/"+seller.OrganizationID.String()+"/sold-claims", nil).raw, buyer.ActorID.String()) {
		t.Fatalf("sold %v", sold)
	}
	claim := sold[0].(map[string]any)
	p.must(200, seller, "POST", "/workspaces/"+seller.OrganizationID.String()+"/sold-claims/"+claim["id"].(string)+"/contest", map[string]any{"version": claim["version"], "statement": "I never signed the final deed."})
	if p.count(`SELECT count(*) FROM property_operations.risk_cases WHERE property_id=$1 AND category='FALSE_OWNERSHIP' AND state='OPEN'`, home) != 1 {
		t.Fatal("the objection opened no case")
	}
}

// Two people buy a flat together. Each speaks only for themselves, and the
// building stays with its owner.
func TestJointPurchaseOfAUnit(t *testing.T) {
	p := purchaseFixture(t)
	_, sellerAccount := p.owner("landlord", "+2348030000111")
	house := p.property(sellerAccount, "9 Creek Lane")
	unit := ids.New()
	p.exec(`INSERT INTO po_owner.property_units(id,property_id,unit_type,label,status,created_at,updated_at) VALUES($1,$2,'UNIT','Flat 3','ACTIVE',now(),now())`, unit, house)
	ada, adaAccount := p.owner("ada", "+2348030000112")
	ada, _ = p.adopt(ada, authority.Owner)
	obi, obiAccount := p.owner("obi", "+2348030000113")
	obi, _ = p.adopt(obi, authority.Owner)
	first, other := p.link(ada), p.link(obi)
	p.sale(house, &unit, first.ActorID)
	v := p.one(first)
	id := v["id"].(string)
	buyers := func(a, b int) map[string]any {
		return map[string]any{"version": v["version"], "buyers": []map[string]any{{"kind": "PERSON", "customer_id": first.ActorID, "name": "Ada Buyer", "share_bps": a}, {"kind": "PERSON", "customer_id": other.ActorID, "name": "Obi Buyer", "share_bps": b}}}
	}
	p.desk(400, first, "POST", "/"+id+"/buyers", buyers(6000, 3000))
	p.desk(404, other, "POST", "/"+id+"/buyers", buyers(1000, 9000))
	v = p.desk(200, first, "POST", "/"+id+"/buyers", buyers(6000, 4000))
	p.desk(409, first, "POST", "/"+id+"/review", map[string]any{"version": v["version"], "evidence": []ids.ID{ids.New()}})
	seen := p.one(other)
	if seen["amount_minor"] != nil || seen["next_actions"].([]any)[0] != "CONFIRM_SHARE" {
		t.Fatalf("co-buyer reads %v", seen)
	}
	p.desk(200, other, "POST", "/"+id+"/answer", map[string]any{"decision": "CONFIRM"})
	p.cleared(first)
	p.approve("ATTACHED", p.confirmed(ada))
	if p.count(`SELECT count(*) FROM po_owner.property_units WHERE id=$1 AND status='ARCHIVED'`, unit) != 1 || p.count(`SELECT count(*) FROM po_owner.properties WHERE id=$1 AND owner_account_id=$2 AND status='ACTIVE'`, house, sellerAccount) != 1 {
		t.Fatal("the seller's building or unit is wrong")
	}
	var flat ids.ID
	if err := p.rt.Pool.QueryRow(t.Context(), `SELECT held_property FROM property_operations.acquisitions WHERE id=$1`, id).Scan(&flat); err != nil || flat == house {
		t.Fatalf("no record of its own: %v %v", flat, err)
	}
	if p.count(`SELECT count(*) FROM property_operations.property_lineage WHERE from_property=$1 AND from_unit=$2 AND to_property=$3 AND relation='SPLIT_FROM'`, house, unit, flat) != 1 {
		t.Fatal("the flat lost where it came from")
	}
	if p.count(`SELECT count(*) FROM po_owner.ownership_parties WHERE property_id=$1 AND account_id=$2`, flat, obiAccount) != 0 {
		t.Fatal("the co-buyer got access without claiming")
	}
	p.desk(200, other, "POST", "/"+id+"/sharing", map[string]any{"consent_text_version": passport.ConsentText})
	p.approve("ATTACHED", p.confirmed(obi))
	if p.count(`SELECT count(*) FROM po_owner.ownership_parties WHERE property_id=$1 AND ((account_id=$2 AND party_role='OWNER' AND share_bps=6000) OR (account_id=$3 AND party_role='CO_OWNER' AND share_bps=4000)) AND status='ACTIVE'`, flat, adaAccount, obiAccount) != 2 {
		t.Fatal("the shares are wrong")
	}
}

// A company's purchase reaches only that company, and a person's purchase
// never lands in a company.
func TestCompanyPurchaseKeepsLegalIdentity(t *testing.T) {
	p := purchaseFixture(t)
	sellerOrg, sellerRep, sellerBranch := p.sellerCompany("Harbour Developers", "RC-900")
	tower := ids.New()
	p.companyProperty(tower, sellerOrg, sellerRep, sellerBranch, true)
	p.company(`UPDATE po_business.inventory_nodes SET attributes='{"address":"2 Marina","city":"Lagos","jurisdiction":"NG"}',version=version+1 WHERE id=$1`, tower)
	here, _ := p.owner("dee", "+2348030000121")
	p.must(201, here, "POST", "/companies", map[string]any{"name": "Dee Holdings"})
	org, _, _ := p.verifiedCompany("dee@purchase.invalid")
	p.company(`UPDATE po_business.organisations SET registration_number='RC 123' WHERE id=$1`, org)
	personal, _ := p.adopt(here, authority.Owner)
	company, _ := p.adopt(here, authority.Business)
	buyer := p.link(here)
	p.companySale(sellerOrg, sellerRep, tower, nil, buyer.ActorID)
	v := p.one(buyer)
	name := func(registration string, evidence ...ids.ID) map[string]any {
		return map[string]any{"version": v["version"], "buyers": []map[string]any{{"kind": "COMPANY", "customer_id": buyer.ActorID, "name": "Dee Holdings Ltd", "registration_number": registration, "share_bps": 10000, "evidence": evidence}}}
	}
	path := "/" + v["id"].(string) + "/buyers"
	p.desk(400, buyer, "POST", path, name("RC123"))
	v = p.desk(200, buyer, "POST", path, name("RC-999", ids.New()))
	p.cleared(buyer)
	c := p.candidate(here)
	if r := p.must(409, personal, "POST", "/property-claims", start(c, personal.OrganizationID)); r.code != "COMPANY_MISMATCH" {
		t.Fatal(r.raw)
	}
	if r := p.must(409, company, "POST", "/property-claims", start(c, company.OrganizationID)); r.code != "COMPANY_MISMATCH" {
		t.Fatal(r.raw)
	}
	v = p.one(buyer)
	p.desk(200, buyer, "POST", path, name("rc 123", ids.New()))
	p.cleared(buyer)
	claim := p.confirmed(company)
	// An open tenancy at the seller stops the move; nothing is half done.
	tenancy := ids.New()
	p.company(`INSERT INTO po_business.tenancies(id,organisation_id,scope_kind,scope_id,property_id,subject_id,kind,state,title,counterparty_reference,amount_minor,currency,starts_at,created_by_service) VALUES($1,$2,'PROPERTY',$3,$3,$3,'FIXED_TERM','ACTIVE','Sitting tenant','x:account:y',1000,'NGN',now(),'marketplace-service')`, tenancy, sellerOrg, tower)
	p.approve("CONFLICT", claim)
	if p.count(`SELECT count(*) FROM po_business.inventory_nodes WHERE id=$1 AND state='ACTIVE'`, tower) != 1 || p.count(`SELECT count(*) FROM property_operations.property_lineage`) != 0 {
		t.Fatal("a refused move left traces")
	}
	p.company(`UPDATE po_business.tenancies SET state='TERMINATED',version=version+1 WHERE id=$1`, tenancy)
	claim = p.must(200, company, "GET", "/property-claims/"+claim["id"].(string), nil).data
	p.approve("ATTACHED", claim)
	if p.count(`SELECT count(*) FROM po_business.inventory_nodes WHERE id=$1 AND state='RETIRED'`, tower) != 1 ||
		p.count(`SELECT count(*) FROM po_business.inventory_nodes n JOIN property_operations.property_lineage l ON l.to_property=n.id WHERE n.organisation_id=$1 AND n.kind='PROPERTY' AND n.state='DRAFT' AND l.from_property=$2 AND l.relation='CONTINUES'`, org, tower) != 1 {
		t.Fatal("the company did not receive the property")
	}
}

// A person buys from a company; the seller objects before the decision, so a
// second reviewer must decide, and a refusal says nothing about the seller.
func TestContestedAndRefusedClaims(t *testing.T) {
	p := purchaseFixture(t)
	org, rep, branch := p.sellerCompany("Lagoon Homes", "RC-77")
	villa := ids.New()
	p.companyProperty(villa, org, rep, branch, true)
	p.company(`UPDATE po_business.inventory_nodes SET attributes='{"address":"5 Lagoon View","city":"Lagos","jurisdiction":"NG"}',version=version+1 WHERE id=$1`, villa)
	me, account := p.owner("kemi", "+2348030000131")
	me, _ = p.adopt(me, authority.Owner)
	buyer := p.link(me)
	p.companySale(org, rep, villa, nil, buyer.ActorID)
	p.cleared(buyer)
	c := p.confirmed(me)
	refuse := map[string]any{"version": c["version"], "decision": "REJECT", "reason_code": "DOCUMENT_UNREADABLE", "reason": "The deed cannot be read"}
	p.signed(200, platform.AdminService, p.reviewer, "POST", "/passports/claims/"+c["id"].(string)+"/decision", refuse)
	c = p.must(200, me, "GET", "/property-claims/"+c["id"].(string), nil).data
	if c["state"] != "REJECTED" || c["next_actions"].([]any)[0] != "contest" {
		t.Fatalf("claim %v", c)
	}
	c = p.must(200, me, "POST", "/property-claims/"+c["id"].(string)+"/contest", map[string]any{"version": c["version"], "statement": "The deed is readable; please look again."}).data
	again := map[string]any{"version": c["version"], "decision": "APPROVE", "reason_code": "PURCHASE_PROVEN", "reason": "The registry copy is readable"}
	p.signed(403, platform.AdminService, p.reviewer, "POST", "/passports/claims/"+c["id"].(string)+"/decision", again)
	out := p.signed(200, platform.AdminService, p.second, "POST", "/passports/claims/"+c["id"].(string)+"/decision", again)
	if out["state"] != "ATTACHED" {
		t.Fatalf("claim %v %v", out["reason_code"], out["decision_reason"])
	}
	if p.count(`SELECT count(*) FROM po_owner.properties WHERE id=$1 AND owner_account_id=$2 AND status='DRAFT'`, ids.MustParse(out["attached_property"].(string)), account) != 1 {
		t.Fatal("the buyer has no record")
	}
	// A dispute stops a purchase; a claim cannot start on it.
	p.sale(p.property(account, "1 Other Street"), nil, buyer.ActorID)
	for _, x := range p.desk(200, buyer, "GET", "", nil)["items"].([]any) {
		if v := x.(map[string]any); v["state"] == "OPEN" {
			if v = p.desk(200, buyer, "POST", "/"+v["id"].(string)+"/dispute", map[string]any{"statement": "I did not buy this property at all."}); v["state"] != "HELD" || len(v["history"].([]any)) == 0 {
				t.Fatalf("dispute %v", v)
			}
		}
	}
	if n := p.count(`SELECT count(*) FROM property_operations.claim_notices WHERE account_id=$1`, me.ActorID); n < 2 {
		t.Fatalf("%d notices", n)
	}
}

func (p *purchases) sellerCompany(name, registration string) (org, account, branch ids.ID) {
	p.t.Helper()
	org, account, branch = ids.New(), ids.New(), ids.New()
	p.company(`INSERT INTO po_business.business_accounts(id,email,display_name,status) VALUES($1,$2,'Seller','ACTIVE')`, account, account.String()+"@seller.invalid")
	p.company(`INSERT INTO po_business.organisations(id,name,state,representative_account_id,registration_number) VALUES($1,$2,'ACTIVE',$3,$4)`, org, name, account, registration)
	p.company(`INSERT INTO po_business.branches(id,organisation_id,name,timezone,currency) VALUES($1,$2,'Main','UTC','NGN')`, branch, org)
	return org, account, branch
}

func (p *purchases) companySale(org, account, property ids.ID, unit *ids.ID, buyer ids.ID) ids.ID {
	p.t.Helper()
	id := ids.New()
	p.company(`INSERT INTO po_business.sale_transactions(id,organisation_id,scope_kind,scope_id,property_id,subject_id,kind,state,title,amount_minor,currency,created_by,closed_at) VALUES($1,$2,'PROPERTY',$3,$3,$4,'UNIT_SALE','COMPLETED','Sale',700000000,'NGN',$5,now())`, id, org, property, unit, account)
	p.company(`INSERT INTO po_business.sale_offers(id,organisation_id,scope_kind,scope_id,property_id,parent_id,kind,state,title,counterparty_reference,amount_minor,currency,created_by) VALUES($1,$2,'PROPERTY',$3,$3,$4,'CASH','ACCEPTED','Offer',$5,700000000,'NGN',$6)`, ids.New(), org, property, id, "marketplace-service:account:"+buyer.String(), account)
	return id
}
