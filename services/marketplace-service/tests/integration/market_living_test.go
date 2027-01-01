package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Somebody joins a rented place only from a group of the tenant, after they
// accepted its invitation. The holder learns who it is from Marketplace.
func TestMarketRoommateComesFromTheTenantsGroup(t *testing.T) {
	m := newMarket(t)
	ada, ben, cyn := m.named("ada.room@example.test"), m.named("ben.room@example.test"), m.named("cyn.room@example.test")
	d := newDesk(m)
	lease := d.add(ada, map[string]any{"kind": "tenancy", "state": "ACTIVE"})
	record := obj(m.get(ada, "/transactions?family=TENANCY", 200).Items()[0])["id"].(string)
	group := obj(m.do(ada, "POST", "/groups", map[string]any{"kind": "HOUSEHOLD", "name": "Lake flat"}, 201).Data()["circle"])["id"].(string)
	invited := func(who ids.ID, role string) any {
		t.Helper()
		x := m.do(ada, "POST", "/groups/"+group+"/invitations", map[string]any{"name": "New " + role, "role": role, "permissions": []string{"VIEW"}}, 201).Data()
		if who != ids.Nil {
			m.do(who, "POST", "/group-invitations/answer", map[string]any{"token": x["token"], "accept": true}, 200)
		}
		return x["member_id"]
	}
	waits, guarantor, mate := invited(ids.Nil, "ROOMMATE"), invited(cyn, "GUARANTOR"), invited(ben, "ROOMMATE")
	change := func(member any) map[string]any {
		return map[string]any{"tenancy_id": record, "joining_member_id": member, "takes_over": "Half of the electricity", "effective_on": "2027-02-01", "reason": "Bola moves out"}
	}
	d.onWrite = func(c domaintest.Call) (int, any) {
		if c.Path != desk+"/occupancy-changes" || c.Actor != ada || c.Body["tenancy_id"] != lease.String() || c.Body["joining_id"] != ben.String() || c.Body["joining_name"] != "Person ben.room" || c.Body["joining_role"] != "ROOMMATE" {
			t.Errorf("unexpected %+v", c)
		}
		return 201, map[string]any{"id": ids.New(), "state": "REQUESTED", "version": 1}
	}
	m.do(ada, "POST", "/occupancy-changes", change(waits), 404)
	m.do(ada, "POST", "/occupancy-changes", change(guarantor), 404)
	m.do(ben, "POST", "/occupancy-changes", change(mate), 404)
	if len(d.writes) != 0 {
		t.Fatalf("the holder was asked %v", d.writes)
	}
	if v := m.do(ada, "POST", "/occupancy-changes", change(mate), 201).Data(); v["state"] != "REQUESTED" {
		t.Fatalf("asked %v", v)
	}
}

// Interest in a joint venture goes only to a company that looks for a partner,
// with no price in it.
func TestMarketJointVentureNeedsACompanyThatAsks(t *testing.T) {
	m := newMarket(t)
	ada := m.named("ada.venture@example.test")
	d := newDesk(m)
	org := ids.New()
	land := func(title string, open bool) string {
		id := ids.New()
		o := offer("LAND_SALE", title, map[string]any{"land_area_sqm": 900, "accepts_joint_venture": open})
		m.companySays(org, id, 4, "PUBLISHED", o)
		d.offers[id] = map[string]any{"record": map[string]any{"id": id, "kind": "LAND_SALE", "state": "PUBLISHED", "title": title, "scope_id": o["scope_id"], "subject_id": o["subject_id"], "amount_minor": 120_000_000, "currency": "NGN", "version": 4}, "attributes": o["attributes"]}
		for _, x := range m.get(ada, "/properties/search?journey=LAND", 200).Items() {
			if obj(x)["title"] == title {
				return obj(x)["id"].(string)
			}
		}
		t.Fatalf("%s is not shown", title)
		return ""
	}
	wanted, closed := land("Partner land", true), land("Plain land", false)
	idea := map[string]any{"property_id": closed, "property_version": 4, "brings": []string{"MONEY"}, "proposal": "We would build twelve flats on it.", "amount_minor": 500}
	m.do(ada, "POST", "/joint-ventures", idea, 409)
	idea["property_id"] = wanted
	idea["brings"] = []string{"LUCK"}
	m.do(ada, "POST", "/joint-ventures", idea, 400)
	idea["brings"] = []string{"MONEY"}
	d.onWrite = func(c domaintest.Call) (int, any) {
		terms := obj(c.Body["terms"])
		if c.Path != company+"/customer-records" || c.Org != org || c.Body["kind"] != "JOINT_VENTURE" || c.Body["amount_minor"] != nil || terms["would_invest_minor"] != 500.0 || terms["currency"] != "NGN" {
			t.Errorf("unexpected %+v", c)
		}
		return 201, map[string]any{"id": d.add(ada, map[string]any{"source_domain": "business-operations", "kind": "land_transaction", "organisation_id": org, "state": "DRAFT"})}
	}
	if r := m.do(ada, "POST", "/joint-ventures", idea, 201).Data(); r["family"] != "LAND" || len(d.writes) != 1 {
		t.Fatalf("interest %v", r)
	}
}
