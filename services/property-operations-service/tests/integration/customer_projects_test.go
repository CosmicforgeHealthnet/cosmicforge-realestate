package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

// siteDouble stands in for Professional Services (quantities, handover) and
// Vendor and Artisan (bills). The real ones are proved in tests/e2e.
type siteDouble struct {
	sync.Mutex
	schedule *domainkit.ProjectSchedule
	handover *domainkit.ProjectHandover
	bills    []domainkit.ProjectPayable
}

func (d *siteDouble) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.Lock()
	defer d.Unlock()
	var out any
	switch {
	case strings.HasSuffix(r.URL.Path, "/schedule") && d.schedule != nil:
		out = d.schedule
	case strings.HasSuffix(r.URL.Path, "/handover") && d.handover != nil:
		out = d.handover
	case strings.HasSuffix(r.URL.Path, "/payables"):
		out = map[string]any{"items": d.bills}
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
}

type building struct {
	*purchases
	site                          *siteDouble
	customer                      serviceauth.Delegation
	contractor, inspector, artist ids.ID
	id                            string
	view                          map[string]any
}

func buildingFixture(t *testing.T) *building {
	d := &siteDouble{}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	return &building{purchases: purchaseFixture(t, srv.URL), site: d, contractor: ids.New(), inspector: ids.New(), artist: ids.New()}
}

func (b *building) as(want int, who serviceauth.Delegation, method, path string, body any) map[string]any {
	b.t.Helper()
	return b.signed(want, platform.MarketplaceService, who, method, "/desk/projects"+path, body)
}

// do is a step of the customer. A successful step answers with the project.
func (b *building) do(want int, step string, body map[string]any) {
	b.t.Helper()
	if out := b.as(want, b.customer, "POST", "/"+b.id+step, body); want == 200 {
		b.view = out
	}
}

func (b *building) read() {
	b.t.Helper()
	b.view = b.as(200, b.customer, "GET", "/"+b.id, nil)
}

func at(v any, path ...any) any {
	for _, k := range path {
		switch key := k.(type) {
		case string:
			v = v.(map[string]any)[key]
		case int:
			v = v.([]any)[key]
		}
	}
	return v
}

func pro(id ids.ID) serviceauth.Delegation {
	return serviceauth.Delegation{ActorDomain: platform.DomainProfessionalServices, ActorID: id}
}

func (b *building) onSite(want int, who ids.ID, contract any, body map[string]any) map[string]any {
	b.t.Helper()
	return b.signed(want, platform.ProfessionalServicesService, pro(who), "POST", "/desk/sites/"+contract.(string), body)
}

func today(days int) string { return time.Now().AddDate(0, 0, days).Format(time.DateOnly) }

func planOf(title, kind string, budget int64) map[string]any {
	return map[string]any{"title": title, "kind": kind, "budget_minor": budget, "starts_on": today(0), "ends_on": today(300), "brief": map[string]any{"purpose": "Homes to live in and to let", "storeys": 3}}
}

func with(m map[string]any, k string, v any) map[string]any { m[k] = v; return m }

// unlinked writes a row without the agreement behind it, which other tests
// cover.
func (b *building) unlinked(sql string, args ...any) {
	b.t.Helper()
	err := database.WithTx(b.t.Context(), b.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role=replica`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
	if err != nil {
		b.t.Fatal(err)
	}
}

// contract offers and approves works, then approves the quantities.
func (b *building) contract(budget int64) (works map[string]any) {
	b.t.Helper()
	b.do(200, "/works", map[string]any{"contractor_account_id": b.contractor, "inspector_account_id": b.inspector, "scope": "Build three storeys with six flats", "budget_minor": budget, "expires_at": time.Now().AddDate(0, 6, 0)})
	list := b.view["works"].([]any)
	works = list[len(list)-1].(map[string]any)
	path := "/works/" + works["id"].(string)
	b.do(409, path+"/approve", map[string]any{"version": works["version"], "digest": strings.Repeat("0", 64)})
	b.do(200, path+"/approve", map[string]any{"version": works["version"], "digest": works["digest"]})
	list = b.view["works"].([]any)
	works = list[len(list)-1].(map[string]any)

	var grant domainkit.ProjectGrant
	raw, _ := json.Marshal(b.source(200, platform.ProfessionalServicesService, serviceauth.Delegation{}, works["id"].(string), ""))
	_ = json.Unmarshal(raw, &grant)
	s := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: []domainkit.ProjectLine{{ID: ids.New(), Kind: domainkit.ProjectTrade, Type: ids.New(), Specification: "Blockwork for three storeys", Quantity: "40", Unit: "HOUR", Ceiling: budget / 2}}}
	s.Digest = s.ComputeDigest()
	b.site.schedule = &s
	shown := b.as(200, b.customer, "GET", "/"+b.id+path+"/schedule", nil)
	b.do(200, path+"/schedule", map[string]any{"version": shown["boq_version"], "digest": shown["digest"]})
	return works
}

func (b *building) source(want int, as platform.Service, who serviceauth.Delegation, works, rest string) map[string]any {
	b.t.Helper()
	return b.signed(want, as, who, "GET", strings.TrimPrefix(domainkit.CustomerProjects, "/internal/v1/property-operations")+"/project-authorizations/"+works+rest, nil)
}

func (b *building) inspected() {
	s := b.site.schedule
	booking := ids.New()
	h := domainkit.ProjectHandover{ID: ids.New(), Version: 1, State: "APPROVED", Contractor: b.contractor, Summary: "All six flats are finished", Inspector: &b.inspector, Finding: "The works follow the drawings"}
	h.Outcome = domainkit.ProjectOutcome{Grant: s.Grant.ID, Contract: s.Grant.Contract, Schedule: s.Digest, Currency: "NGN", Total: s.Lines[0].Ceiling,
		Lines: []domainkit.ProjectLineOutcome{{Line: s.Lines[0].ID, Request: ids.New(), Amount: s.Lines[0].Ceiling, Evidence: strings.Repeat("b", 64), Booking: &booking}}}
	h.Outcome.Digest = h.Outcome.ComputeDigest()
	h.Digest = h.ComputeDigest()
	b.site.handover = &h
}

// A customer without any owner account buys land, builds six flats on it and
// later receives exactly these flats in Property Operations, once.
func TestCustomerBuildsSixUnits(t *testing.T) {
	b := buildingFixture(t)
	seller, sellerAccount := b.owner("landseller", "+2348030000301")
	land := b.property(sellerAccount, "Plot 7 Lekki")
	b.adopt(seller, authority.Owner, land)
	buyerHere, buyerAccount := b.owner("builder", "+2348030000302")
	buyerHere, _ = b.adopt(buyerHere, authority.Owner)
	b.customer = b.link(buyerHere)
	b.sale(land, nil, b.customer.ActorID)
	purchase := b.one(b.customer)["id"].(string)
	stranger := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	helper := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}

	const budget = 40_000_000_00
	in := with(planOf("Six flats", "NEW_BUILD", budget), "acquisition_id", purchase)
	b.as(404, stranger, "POST", "", in)
	b.view = b.as(201, b.customer, "POST", "", in)
	b.id = b.view["id"].(string)
	// A sale is not a right to build: the documents come first.
	if b.view["may_build"] != false || b.view["barrier"] == "" {
		t.Fatalf("barrier %v", b.view)
	}
	b.do(409, "/start", map[string]any{"version": b.view["version"]})
	b.cleared(b.customer)
	units := []map[string]any{{"kind": "BUILDING", "code": "A", "name": "Block A"}}
	for _, n := range []string{"1", "2", "3", "4", "5", "6"} {
		units = append(units, map[string]any{"kind": "UNIT", "code": "A" + n, "in": "A", "name": "Flat " + n, "floor": 1, "bedrooms": 3, "bathrooms": 2, "area_sqm": 120})
	}
	b.read()
	b.do(200, "/units", map[string]any{"version": b.view["version"], "units": units})
	b.do(409, "/start", map[string]any{"version": 1})
	b.do(200, "/start", map[string]any{"version": b.view["version"]})
	b.as(404, stranger, "GET", "/"+b.id, nil)

	// A relative watches the site. They never decide about money.
	b.do(200, "/people", map[string]any{"customer_id": helper.ActorID, "name": "My sister", "permissions": []string{"EVIDENCE"}, "days": 90})
	if v := b.as(200, helper, "GET", "/"+b.id, nil); v["role"] != "INVITED" || v["money"] != nil {
		t.Fatalf("invited %v", v)
	}
	b.as(200, helper, "POST", "/"+b.id+"/people/answer", map[string]any{"accept": true})

	b.do(409, "/works", map[string]any{"contractor_account_id": b.contractor, "inspector_account_id": b.inspector, "scope": "Too much", "budget_minor": budget + 1, "expires_at": time.Now().AddDate(0, 6, 0)})
	b.do(400, "/works", map[string]any{"contractor_account_id": b.contractor, "inspector_account_id": b.contractor, "scope": "Inspect my own work", "budget_minor": 100, "expires_at": time.Now().AddDate(0, 6, 0)})
	works := b.contract(30_000_000_00)
	contract := works["contract_id"]
	path := "/works/" + works["id"].(string)
	for _, who := range []serviceauth.Delegation{helper, stranger} {
		b.as(map[bool]int{true: 403, false: 404}[who == helper], who, "GET", "/"+b.id+path+"/schedule", nil)
	}

	b.read()
	b.do(200, "/milestones", map[string]any{"version": b.view["version"], "milestones": []map[string]any{
		{"works_id": works["id"], "name": "Foundation", "needs": []string{"PHOTO"}, "starts_on": today(0), "ends_on": today(60), "cost_minor": 10_000_000_00},
		{"works_id": works["id"], "name": "Structure", "after": []int{1}, "starts_on": today(60), "ends_on": today(200), "cost_minor": 20_000_000_00}}})
	first, second := at(b.view, "milestones", 0).(map[string]any), at(b.view, "milestones", 1).(map[string]any)
	stage := func(m map[string]any, action string, version any, more ...any) map[string]any {
		out := map[string]any{"action": action, "milestone_id": m["id"], "version": version, "text": "Looked at it on site"}
		if len(more) > 0 {
			out["files"] = more
		}
		return out
	}
	b.onSite(404, ids.New(), contract, stage(first, "START", 1))
	b.onSite(403, b.inspector, contract, stage(first, "START", 1))
	b.onSite(409, b.contractor, contract, stage(second, "START", 1))
	site := b.onSite(200, b.contractor, contract, stage(first, "START", 1))
	if raw, _ := json.Marshal(site); strings.Contains(string(raw), b.customer.ActorID.String()) || strings.Contains(string(raw), "budget") {
		t.Fatalf("the site tells who pays: %s", raw)
	}
	b.onSite(409, b.contractor, contract, stage(first, "REPORT", 2))
	photo := map[string]any{"kind": "PHOTO", "title": "Foundation", "media_id": ids.New()}
	b.onSite(200, b.contractor, contract, stage(first, "REPORT", 2, photo))
	b.do(409, "/milestones/"+first["id"].(string)+"/decision", map[string]any{"version": 3, "action": "ACCEPT"})
	b.onSite(200, b.inspector, contract, stage(first, "FAIL", 3))
	b.do(200, "/milestones/"+first["id"].(string)+"/decision", map[string]any{"version": 4, "action": "REWORK", "note": "Repair the honeycombed concrete"})
	b.onSite(200, b.contractor, contract, stage(first, "START", 5))
	b.onSite(200, b.contractor, contract, stage(first, "REPORT", 6))
	b.onSite(200, b.inspector, contract, stage(first, "PASS", 7))
	b.do(200, "/milestones/"+first["id"].(string)+"/decision", map[string]any{"version": 8, "action": "ACCEPT"})
	if f := at(b.view, "files", 0).(map[string]any); f["given_by"] != "CONTRACTOR" || len(f["doubts"].([]any)) == 0 {
		t.Fatalf("a photograph without time and place counts as proof: %v", f)
	}
	b.as(200, helper, "POST", "/"+b.id+"/files", map[string]any{"kind": "PHOTO", "title": "Seen today", "media_id": ids.New(), "captured_at": time.Now()})
	b.as(403, helper, "POST", "/"+b.id+"/milestones/"+second["id"].(string)+"/decision", map[string]any{"version": 1, "action": "HOLD", "note": "I am not sure"})

	// The contractor asks for more money. Nothing changes until the customer agrees.
	b.onSite(200, b.contractor, contract, map[string]any{"action": "ASK_CHANGE", "change": map[string]any{"kind": "COST", "reason": "The soil needs deeper piles", "amount_minor": 1_000_000_00}})
	b.read()
	if at(b.view, "money", "approved_changes_minor").(float64) != 0 {
		t.Fatal("a request changed the budget")
	}
	change := at(b.view, "changes", 0).(map[string]any)
	b.do(200, "/changes/"+change["id"].(string)+"/answer", map[string]any{"version": change["version"], "accept": true, "note": "The report proves it"})
	if m := b.view["money"].(map[string]any); m["original_budget_minor"].(float64) != budget || m["budget_minor"].(float64) != budget+1_000_000_00 || m["committed_minor"].(float64) != 30_000_000_00 || m["approved_for_payment_minor"].(float64) != 0 {
		t.Fatalf("money %v", m)
	}

	// Accepted work never pays. Each payment is its own exact yes.
	b.payment(works)

	b.onSite(200, b.contractor, contract, stage(second, "START", 1))
	b.onSite(200, b.contractor, contract, stage(second, "REPORT", 2))
	b.onSite(200, b.inspector, contract, stage(second, "PASS", 3))
	b.inspected()
	h := b.as(200, b.customer, "GET", "/"+b.id+path+"/handover", nil)["handover"].(map[string]any)
	accept := map[string]any{"version": h["version"], "digest": h["digest"]}
	b.do(409, path+"/handover", accept)
	b.do(200, "/milestones/"+second["id"].(string)+"/decision", map[string]any{"version": 4, "action": "ACCEPT"})
	b.do(409, "/complete", map[string]any{"version": b.view["version"], "units": []any{}})
	b.do(200, path+"/handover", accept)
	b.source(404, platform.ProfessionalServicesService, serviceauth.Delegation{}, works["id"].(string), "")
	b.source(200, platform.ProfessionalServicesService, serviceauth.Delegation{}, works["id"].(string), "/defect-authority")

	var built []map[string]any
	for _, u := range b.view["units"].([]any) {
		built = append(built, map[string]any{"id": at(u, "id"), "built": true})
	}
	b.do(400, "/complete", map[string]any{"version": b.view["version"], "units": built[1:]})
	built[2]["bedrooms"], built[2]["name"] = 2, "Corner flat"
	b.do(200, "/complete", map[string]any{"version": b.view["version"], "units": built})
	if b.view["state"] != "COMPLETED" || at(b.view, "units", 1, "record_id") != nil {
		t.Fatalf("completed %v", b.view)
	}
	if n := b.count(`SELECT count(*) FROM po_owner.property_units WHERE property_id=$1`, land); n != 0 {
		t.Fatalf("%d flats entered the seller's record", n)
	}
	b.do(200, "/aftercare", map[string]any{"kind": "SERVICING", "title": "Service the lifts", "due_on": today(90), "every_days": 90})
	care := at(b.view, "aftercare", 0).(map[string]any)
	b.do(200, "/aftercare/"+care["id"].(string)+"/done", map[string]any{"version": care["version"], "reason": "Oil changed"})
	if len(b.view["aftercare"].([]any)) != 2 {
		t.Fatalf("aftercare %v", b.view["aftercare"])
	}

	// Now the buyer opens Property Operations and asks for what they bought.
	b.approve("ATTACHED", b.confirmed(buyerHere))
	if n := b.count(`SELECT count(*) FROM po_owner.property_units u JOIN po_owner.properties p ON p.id=u.property_id WHERE p.id=$1 AND p.owner_account_id=$2 AND u.unit_type='UNIT'`, land, buyerAccount); n != 6 {
		t.Fatalf("%d flats reached the buyer, want 6", n)
	}
	b.read()
	if at(b.view, "units", 1, "record_id") == nil {
		t.Fatalf("the project does not name the flats: %v", b.view["units"])
	}
	b.do(200, "/units/record", map[string]any{})
	if n := b.count(`SELECT count(*) FROM po_owner.property_units WHERE property_id=$1 AND unit_type='UNIT'`, land); n != 6 {
		t.Fatalf("a repeated request made %d flats", n)
	}
	if n := b.count(`SELECT count(*) FROM po_owner.property_units WHERE property_id=$1 AND bedrooms=2`, land); n != 1 {
		t.Fatal("the record keeps the plan and not what was built")
	}
}

// payment approves one bill and proves what Payment and a supplier may read.
func (b *building) payment(works map[string]any) {
	b.t.Helper()
	s := b.site.schedule
	bill := domainkit.ProjectPayable{Kind: domainkit.ProjectTrade, Line: s.Lines[0].ID, Request: ids.New(), Reference: ids.New(), Workspace: ids.New(), Seller: b.artist, Category: "artisan/building/masonry", Amount: 500_000_00, Currency: "NGN", EvidenceDigest: strings.Repeat("a", 64)}
	b.site.bills = []domainkit.ProjectPayable{bill}
	base := "/" + b.id + "/works/" + works["id"].(string)
	if n := len(b.as(200, b.customer, "GET", base+"/payables", nil)["items"].([]any)); n != 1 {
		b.t.Fatalf("%d bills", n)
	}
	proposal := func(amount int64) map[string]any {
		return map[string]any{"charge_id": ids.New(), "reference_id": bill.Reference, "payer_wallet_id": ids.New(), "policy_id": ids.New(), "policy_version": "v1", "phase": "INSTALLMENT", "mode": domainkit.ProjectInApp, "amount_minor": amount, "expires_at": time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)}
	}
	b.as(409, b.customer, "POST", base+"/charges/preview", proposal(bill.Amount+1))
	in := proposal(300_000_00)
	in["approval_digest"] = b.as(200, b.customer, "POST", base+"/charges/preview", in)["approval_digest"]
	changed := map[string]any{}
	for k, v := range in {
		changed[k] = v
	}
	changed["amount_minor"] = 400_000_00
	b.as(409, b.customer, "POST", base+"/charges", changed)
	charge := b.as(201, b.customer, "POST", base+"/charges", in)
	second := proposal(300_000_00)
	second["approval_digest"] = b.as(200, b.customer, "POST", base+"/charges/preview", second)["approval_digest"]
	b.as(409, b.customer, "POST", base+"/charges", second)
	ask := "/charges/" + charge["charge_id"].(string) + "?digest=" + charge["digest"].(string) + "&sponsor_id=" + b.customer.ActorID.String()
	id := works["id"].(string)
	b.source(200, platform.PaymentService, b.customer, id, ask)
	b.source(200, platform.ArtisanService, serviceauth.Delegation{}, id, ask)
	b.source(403, platform.ArtisanService, b.customer, id, ask)
	b.source(403, platform.PaymentService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}, id, ask)
	b.as(409, b.customer, "GET", base+"/charges/"+charge["charge_id"].(string)+"/release-proof", nil)
	b.site.bills[0].ReceiptDigest = strings.Repeat("c", 64)
	if p := b.as(200, b.customer, "GET", base+"/charges/"+charge["charge_id"].(string)+"/release-proof", nil); p["ReceiptDigest"] != strings.Repeat("c", 64) {
		b.t.Fatalf("proof %v", p)
	}
	b.read()
	if at(b.view, "money", "approved_for_payment_minor").(float64) != 300_000_00 {
		b.t.Fatalf("money %v", b.view["money"])
	}
}

// Two buyers: nothing starts until the other agrees to exactly this plan, and
// a changed plan asks again. Each sees the money; only one decides.
func TestJointBuyersAgreeBeforeBuilding(t *testing.T) {
	b := buildingFixture(t)
	seller, sellerAccount := b.owner("jointseller", "+2348030000311")
	land := b.property(sellerAccount, "Plot 9 Epe")
	b.adopt(seller, authority.Owner, land)
	b.customer = serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	partner := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	b.sale(land, nil, b.customer.ActorID)
	v := b.one(b.customer)
	purchase := v["id"].(string)
	b.desk(200, b.customer, "POST", "/"+purchase+"/buyers", map[string]any{"version": v["version"], "buyers": []map[string]any{{"kind": "PERSON", "customer_id": b.customer.ActorID, "name": "Ada Buyer", "share_bps": 5000}, {"kind": "PERSON", "customer_id": partner.ActorID, "name": "Obi Buyer", "share_bps": 5000}}})
	b.desk(200, partner, "POST", "/"+purchase+"/answer", map[string]any{"decision": "CONFIRM"})
	b.cleared(b.customer)

	b.view = b.as(201, b.customer, "POST", "", with(planOf("Two houses", "NEW_BUILD", 10_000_000_00), "acquisition_id", purchase))
	b.id = b.view["id"].(string)
	if at(b.view, "consents", 0, "answer") != "WAITING" {
		t.Fatalf("consents %v", b.view["consents"])
	}
	b.do(409, "/start", map[string]any{"version": b.view["version"]})
	if p := b.as(200, partner, "GET", "/"+b.id, nil); p["role"] != "CO_BUYER" || p["money"] == nil {
		t.Fatalf("partner %v", p)
	}
	b.as(200, partner, "POST", "/"+b.id+"/consent", map[string]any{"plan_version": b.view["plan_version"], "agree": true})
	b.read()
	b.do(200, "/plan", with(planOf("Three houses", "NEW_BUILD", 12_000_000_00), "version", b.view["version"]))
	b.do(409, "/start", map[string]any{"version": b.view["version"]})
	b.as(409, partner, "POST", "/"+b.id+"/consent", map[string]any{"plan_version": 1, "agree": true})
	b.as(200, partner, "POST", "/"+b.id+"/consent", map[string]any{"plan_version": b.view["plan_version"], "agree": true})
	b.read()
	b.do(200, "/start", map[string]any{"version": b.view["version"]})
	b.as(403, partner, "POST", "/"+b.id+"/works", map[string]any{"contractor_account_id": b.contractor, "inspector_account_id": b.inspector, "scope": "Build three houses", "budget_minor": 100, "expires_at": time.Now().AddDate(0, 1, 0)})
	works := b.contract(5_000_000_00)
	id := works["id"].(string)

	// A doubt about the place stops the contract at every service at once.
	b.signed(200, platform.AdminService, b.reviewer, "POST", "/passports/purchases/"+purchase+"/decision", map[string]any{"version": b.one(b.customer)["version"], "decision": "HOLD", "reason": "Another family claims this land"})
	b.source(409, platform.ProfessionalServicesService, serviceauth.Delegation{}, id, "")
	b.read()
	if b.view["may_build"] != false {
		t.Fatalf("still allowed %v", b.view)
	}
	// The customer can always end a contract and the project.
	works = at(b.view, "works", 0).(map[string]any)
	b.do(200, "/works/"+id+"/revoke", map[string]any{"version": works["version"], "digest": works["digest"], "reason": "The land is in dispute"})
	b.onSite(404, b.contractor, works["contract_id"], map[string]any{"action": "ASK_CHANGE", "change": map[string]any{"kind": "SCOPE", "reason": "Please let me finish"}})
	b.do(200, "/cancel", map[string]any{"version": b.view["version"], "reason": "The land is in dispute"})
	b.do(409, "/milestones", map[string]any{"version": b.view["version"], "milestones": []any{}})
}

// A tenant renovates only what the owner allowed, for as long as it is allowed.
func TestTenantNeedsTheOwnersPermission(t *testing.T) {
	b := buildingFixture(t)
	owner, account := b.owner("landlady", "+2348030000321")
	home := b.property(account, "12 Rose Street")
	owner, _ = b.adopt(owner, authority.Owner, home)
	other, _ := b.owner("otherowner", "+2348030000322")
	other, _ = b.adopt(other, authority.Owner)
	b.customer = serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	tenancy := ids.New()
	b.unlinked(`INSERT INTO po_owner.tenancies(id,property_id,agreement_id,customer_ref_id,tenant_display_name,status,start_date,rent_minor,currency,frequency,due_day,rent_collection,deposit_handling,created_at,updated_at)
 VALUES($1,$2,$1,$3,'Tenant','ACTIVE',current_date,100000,'NGN','ANNUAL',1,'OFF_PLATFORM','NONE',now(),now())`, tenancy, home, b.customer.ActorID)

	desk := func(want int, who serviceauth.Delegation, method, path string, body any) map[string]any {
		t.Helper()
		return b.signed(want, platform.MarketplaceService, who, method, "/desk/works-permissions"+path, body)
	}
	ask := map[string]any{"tenancy_id": tenancy, "works": "Replace the kitchen cabinets and paint the walls", "evidence": []ids.ID{}}
	desk(404, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}, "POST", "", ask)
	p := desk(201, b.customer, "POST", "", ask)
	id := p["id"].(string)
	base := "/workspaces/" + owner.OrganizationID.String() + "/works-permissions"
	renovate := with(planOf("New kitchen", "FIT_OUT", 2_000_000_00), "permission_id", id)
	b.as(404, b.customer, "POST", "", renovate)
	b.must(404, other, "POST", "/workspaces/"+other.OrganizationID.String()+"/works-permissions/"+id+"/answer", map[string]any{"version": 1, "decision": "GRANT", "until": today(60)})
	list := b.must(200, owner, "GET", base, nil)
	if len(list.data["items"].([]any)) != 1 || strings.Contains(list.raw, b.customer.ActorID.String()) {
		t.Fatalf("requests %s", list.raw)
	}
	granted := b.must(200, owner, "POST", base+"/"+id+"/answer", map[string]any{"version": 1, "decision": "GRANT", "conditions": "Keep the old cabinets", "until": today(60)}).data
	b.as(403, b.customer, "POST", "", with(planOf("New house", "NEW_BUILD", 100), "permission_id", id))
	b.view = b.as(201, b.customer, "POST", "", renovate)
	b.id = b.view["id"].(string)
	b.do(403, "/units", map[string]any{"version": b.view["version"], "units": []map[string]any{{"kind": "UNIT", "code": "X", "name": "Extra room"}}})
	b.do(200, "/start", map[string]any{"version": b.view["version"]})
	works := b.contract(1_000_000_00)
	b.source(200, platform.ProfessionalServicesService, serviceauth.Delegation{}, works["id"].(string), "")
	b.must(200, owner, "POST", base+"/"+id+"/answer", map[string]any{"version": granted["version"], "decision": "REVOKE", "conditions": "The neighbours complained"})
	b.source(409, platform.ProfessionalServicesService, serviceauth.Delegation{}, works["id"].(string), "")
}

// A roommate is replaced only when the holder agrees, and who joins agrees to
// the words the holder approved.
func TestRoommateIsReplacedWithTheHoldersApproval(t *testing.T) {
	b := buildingFixture(t)
	owner, account := b.owner("landlord", "+2348030000331")
	home := b.property(account, "14 Rose Street")
	owner, _ = b.adopt(owner, authority.Owner, home)
	other, _ := b.owner("neighbour", "+2348030000332")
	other, _ = b.adopt(other, authority.Owner)
	person := func() serviceauth.Delegation {
		return serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	}
	tenant, joins, stranger := person(), person(), person()
	tenancy := ids.New()
	b.unlinked(`INSERT INTO po_owner.tenancies(id,property_id,agreement_id,customer_ref_id,tenant_display_name,status,start_date,rent_minor,currency,frequency,due_day,rent_collection,deposit_handling,created_at,updated_at)
 VALUES($1,$2,$1,$3,'Tenant','ACTIVE',current_date,100000,'NGN','ANNUAL',1,'OFF_PLATFORM','NONE',now(),now())`, tenancy, home, tenant.ActorID)
	desk := func(want int, who serviceauth.Delegation, method, path string, body any) map[string]any {
		t.Helper()
		return b.signed(want, platform.MarketplaceService, who, method, "/desk/occupancy-changes"+path, body)
	}
	mine := func(who serviceauth.Delegation) int {
		t.Helper()
		return len(desk(200, who, "GET", "", nil)["items"].([]any))
	}
	ask := func(change map[string]any) map[string]any {
		out := map[string]any{"tenancy_id": tenancy, "leaving_name": "Bola", "joining_id": joins.ActorID, "joining_name": "Chidi", "joining_role": "ROOMMATE", "takes_over": "Half of the electricity", "effective_on": today(20), "reason": "Bola moves to Abuja"}
		for k, v := range change {
			out[k] = v
		}
		return out
	}
	base := "/workspaces/" + owner.OrganizationID.String() + "/occupancy-changes"
	desk(404, stranger, "POST", "", ask(nil))
	desk(400, tenant, "POST", "", ask(map[string]any{"joining_id": tenant.ActorID}))
	desk(400, tenant, "POST", "", ask(map[string]any{"joining_id": nil}))
	desk(400, tenant, "POST", "", ask(map[string]any{"effective_on": today(-30)}))
	c := desk(201, tenant, "POST", "", ask(nil))
	desk(409, tenant, "POST", "", ask(nil))
	id := c["id"].(string)
	if c["state"] != "REQUESTED" || c["addendum"] != "" || mine(joins) != 0 || mine(stranger) != 0 {
		t.Fatalf("a question is no decision: %v", c)
	}
	desk(404, joins, "POST", "/"+id+"/agree", map[string]any{"version": 1, "decision": "AGREE"})
	b.must(404, other, "POST", "/workspaces/"+other.OrganizationID.String()+"/occupancy-changes/"+id+"/answer", map[string]any{"version": 1, "decision": "APPROVE"})
	list := b.must(200, owner, "GET", base, nil)
	if len(list.data["items"].([]any)) != 1 || strings.Contains(list.raw, tenant.ActorID.String()) || strings.Contains(list.raw, joins.ActorID.String()) {
		t.Fatalf("requests %s", list.raw)
	}
	b.must(400, owner, "POST", base+"/"+id+"/answer", map[string]any{"version": 1, "decision": "REFUSE"})
	approved := b.must(200, owner, "POST", base+"/"+id+"/answer", map[string]any{"version": 1, "decision": "APPROVE", "conditions": "No pets", "releases_leaving": true}).data
	text := approved["addendum"].(string)
	for _, words := range []string{"Bola owes the holder nothing", "Chidi lives there", "Half of the electricity", "No pets", "stay with whoever signed it"} {
		if !strings.Contains(text, words) {
			t.Fatalf("%q is missing in %s", words, text)
		}
	}
	if approved["state"] != "APPROVED" || mine(joins) != 1 || mine(stranger) != 0 {
		t.Fatalf("approved %v", approved)
	}
	agree := map[string]any{"version": approved["version"], "decision": "AGREE", "addendum_digest": strings.Repeat("0", 64)}
	desk(409, joins, "POST", "/"+id+"/agree", agree)
	agree["addendum_digest"] = approved["addendum_digest"]
	desk(404, stranger, "POST", "/"+id+"/agree", agree)
	desk(404, tenant, "POST", "/"+id+"/agree", agree)
	if v := desk(200, joins, "POST", "/"+id+"/agree", agree); v["state"] != "AGREED" || v["agreed_at"] == nil || v["addendum"] != text {
		t.Fatalf("agreed %v", v)
	}
	desk(404, tenant, "POST", "/"+id+"/withdraw", map[string]any{"version": 3})

	// Nobody joins: the holder's approval is enough. And what the tenant takes
	// back cannot be approved any more.
	alone := map[string]any{"joining_id": nil, "joining_name": "", "joining_role": "", "takes_over": "", "leaving_name": "Chidi"}
	c = desk(201, tenant, "POST", "", ask(alone))
	if v := b.must(200, owner, "POST", base+"/"+c["id"].(string)+"/answer", map[string]any{"version": 1, "decision": "APPROVE"}).data; v["state"] != "AGREED" || !strings.Contains(v["addendum"].(string), "is not released") {
		t.Fatalf("who leaves %v", v)
	}
	c = desk(201, tenant, "POST", "", ask(nil))
	desk(200, tenant, "POST", "/"+c["id"].(string)+"/withdraw", map[string]any{"version": 1})
	b.must(404, owner, "POST", base+"/"+c["id"].(string)+"/answer", map[string]any{"version": 2, "decision": "APPROVE"})

	// On a tenancy that is over nobody moves in.
	c = desk(201, tenant, "POST", "", ask(nil))
	b.unlinked(`UPDATE po_owner.tenancies SET status='ENDED' WHERE id=$1`, tenancy)
	b.must(409, owner, "POST", base+"/"+c["id"].(string)+"/answer", map[string]any{"version": 1, "decision": "APPROVE"})
}
