package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/relations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// A buyer follows the closing, reads what the seller shared, and nobody else
// does. Every look is kept.
func TestBuyerReadsWhatTheSellerShares(t *testing.T) {
	b := buildingFixture(t)
	owner, account := b.owner("vendor", "+2348030000341")
	home := b.property(account, "18 Rose Street")
	owner, _ = b.adopt(owner, authority.Owner, home)
	ada, eve := customerNamed(), customerNamed()
	sale := b.sale(home, nil, ada.ActorID)
	b.exec(`INSERT INTO po_owner.closing_milestones(id,sale_id,code,title,kind,required_for_completion,sequence,status,due_date,created_at,updated_at) VALUES($1,$2,'KEYS','Hand over the keys','HANDOVER',true,1,'PENDING',current_date+10,now(),now())`, ids.New(), sale)

	desk := func(want int, who serviceauth.Delegation, method, path string, body any) map[string]any {
		t.Helper()
		return b.signed(want, platform.MarketplaceService, who, method, "/desk"+path, body)
	}
	path := "/deals/individual-owner/sale/" + sale.String()
	desk(404, eve, "GET", path, nil)
	if v := desk(200, ada, "GET", path, nil); len(v["steps"].([]any)) != 1 || obj(v["steps"].([]any)[0])["part"] != "CLOSING" || len(v["files"].([]any)) != 0 {
		t.Fatalf("progress %v", v)
	}
	now := time.Now()
	tx, err := b.rt.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	seller, media := relations.Party{Side: relations.Holder, Actor: owner.ActorID, Account: account}, ids.New()
	in := relations.DealFileInput{Kind: "sale", Record: sale, Property: home, Media: media, Category: "SURVEY", Title: "Survey plan", ExpiresAt: now.Add(48 * time.Hour)}
	if _, _, err = relations.ShareDealFile(t.Context(), tx, relations.Party{Side: relations.Holder, Actor: ids.New(), Account: ids.New()}, in, now); err == nil {
		t.Fatal("somebody else shares files of this sale")
	}
	file, customer, err := relations.ShareDealFile(t.Context(), tx, seller, in, now)
	if err == nil {
		err = tx.Commit(t.Context())
	}
	if err != nil || customer != ada.ActorID {
		t.Fatalf("share %v %v", customer, err)
	}
	read := "/deal-files/" + file.ID.String() + "/read"
	desk(404, eve, "POST", read, map[string]any{})
	if v := desk(200, ada, "POST", read, map[string]any{}); v["media_id"] != media.String() {
		t.Fatalf("file %v", v)
	}
	base := "/workspaces/" + owner.OrganizationID.String() + "/customer-files"
	list := b.must(200, owner, "GET", base+"?property_id="+home.String(), nil).data["items"].([]any)
	if len(list) != 1 || obj(list[0])["reads"].(float64) != 1 {
		t.Fatalf("the seller sees no history: %v", list)
	}
	b.must(200, owner, "POST", base+"/"+file.ID.String()+"/withdraw", map[string]any{})
	desk(404, ada, "POST", read, map[string]any{})
}

// The unit is late against the schedule that was frozen when it was
// allocated. The facts travel with the request; accepting pays nothing.
func TestBuyerAsksARemedyForDelay(t *testing.T) {
	b := buildingFixture(t)
	org, account, branch := b.sellerCompany("Lagoon Homes", "RC-88121")
	ada, eve := customerNamed(), customerNamed()
	estate, unit, milestone, allocation := ids.New(), ids.New(), ids.New(), ids.New()
	for _, x := range []struct {
		id   ids.ID
		kind string
	}{{estate, "DEVELOPMENT"}, {unit, "UNIT"}} {
		b.unlinked(`INSERT INTO po_business.inventory_nodes(id,organisation_id,branch_id,kind,code,name,state,timezone,currency,created_by,updated_by) VALUES($1,$2,$3,$4,$5,'Lagoon Homes phase 2','ACTIVE','UTC','NGN',$6,$6)`, x.id, org, branch, x.kind, x.id.String(), account)
	}
	b.unlinked(`INSERT INTO po_business.construction_milestones(id,organisation_id,scope_kind,scope_id,kind,state,title,ends_at,created_by) VALUES($1,$2,'DEVELOPMENT',$3,'HANDOVER_READY','DELAYED','Ready for handover',now()+interval '90 days',$4)`, milestone, org, estate, account)
	b.unlinked(`INSERT INTO po_business.development_allocations(id,organisation_id,scope_kind,scope_id,subject_id,kind,state,title,counterparty_reference,amount_minor,currency,ends_at,created_by,attributes)
 VALUES($1,$2,'DEVELOPMENT',$3,$4,'OFF_PLAN','CONTRACTED','Flat 4B',$5,900000000,'NGN',now()+interval '7 days',$6,jsonb_build_object('frozen_milestone_schedule',jsonb_build_array(jsonb_build_object('milestone_id',$7::uuid,'due_at',now()-interval '10 days'))))`,
		allocation, org, estate, unit, "marketplace-service:account:"+ada.ActorID.String(), account, milestone)

	desk := func(want int, who serviceauth.Delegation, method, path string, body any) map[string]any {
		t.Helper()
		return b.signed(want, platform.MarketplaceService, who, method, "/desk"+path, body)
	}
	v := desk(200, ada, "GET", "/deals/business-operations/development_allocation/"+allocation.String(), nil)
	if d := obj(v["delay"]); d["late_days"].(float64) != 100 {
		t.Fatalf("delay %v", v)
	}
	ask := map[string]any{"source_domain": "business-operations", "kind": "development_allocation", "record_id": allocation, "reason": "DELAY", "wanted": "COMPENSATION", "statement": "The flat was promised ten days ago."}
	desk(404, eve, "POST", "/remedies", ask)
	r := desk(201, ada, "POST", "/remedies", ask)
	if r["facts_support_it"] != true || r["state"] != "ASKED" {
		t.Fatalf("remedy %v", r)
	}
	desk(409, ada, "POST", "/remedies", ask)
	id := ids.MustParse(r["id"].(string))
	desk(404, eve, "GET", "/remedies/"+id.String(), nil)
	step := func(want int, version int, action string) map[string]any {
		t.Helper()
		return desk(want, ada, "POST", "/remedies/"+id.String()+"/steps", map[string]any{"version": version, "action": action})
	}
	step(409, 1, "ESCALATE") // the company still has time to answer
	step(400, 1, "OFFER")    // that is the company's part
	company := relations.Party{Side: relations.Holder, Actor: ids.New(), Org: org}
	amount := int64(2_500_000)
	holder := func(in relations.RemedyStep) {
		t.Helper()
		tx, err := b.rt.Pool.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = relations.StepRemedy(t.Context(), tx, company, id, in, time.Now()); err == nil {
			err = tx.Commit(t.Context())
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	holder(relations.RemedyStep{Version: 1, Action: "OFFER", Note: "We pay for three months of rent.", Amount: &amount, Currency: "NGN"})
	step(200, 2, "ACCEPT")
	step(409, 3, "CONFIRM") // nothing was paid yet
	holder(relations.RemedyStep{Version: 3, Action: "DONE", Reference: "refund 0192"})
	if out := step(200, 4, "CONFIRM"); out["state"] != "CONFIRMED" || len(out["history"].([]any)) != 5 {
		t.Fatalf("remedy %v", out)
	}
	found := false
	for _, x := range desk(200, ada, "GET", "/records", nil)["items"].([]any) {
		found = found || obj(x)["kind"] == "remedy" && obj(x)["state"] == "CONFIRMED"
	}
	if !found {
		t.Fatal("the remedy is not among the records")
	}
}
