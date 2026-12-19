package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestConflictProcurement(t *testing.T)   { exerciseProcurement(t, "conflicts") }
func TestConflictProjectAwards(t *testing.T) { exerciseSupplyProject(t, false, true) }

func declareInterest(t *testing.T, k *domaintest.Kit, actor ids.ID, in domainkit.ConflictDeclaration, want int) map[string]any {
	t.Helper()
	var first map[string]any
	key := ids.New().String()
	for range 2 {
		r := k.Actor(actor, "POST", "/conflicts/declarations", key, in)
		if r.Status != want || strings.Contains(string(r.Raw), actor.String()) {
			t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
		}
		if want != 201 {
			return nil
		}
		if first != nil && first["id"] != r.Data()["id"] {
			t.Fatal("unstable disclosure")
		}
		first = r.Data()
	}
	return first
}

func exerciseConflictProcurement(t *testing.T, k *domaintest.Kit, buyer, seller, other ids.ID, first, last string, award func(any, int, int, string, int) domaintest.Response) {
	t.Helper()
	c := domainkit.ConflictDeclaration{Kind: "PURCHASE_BID", Resource: ids.MustParse(first), Version: 1, Relationship: "NONE"}
	declareInterest(t, k, other, c, 404)
	if got := declareInterest(t, k, buyer, c, 201); got["party"] != "PURCHASER" || got["blocks_award"] != false {
		t.Fatal(got)
	}
	c.Version = 2
	declareInterest(t, k, seller, c, 409)
	c.Version = 1
	c.Relationship = "OWNERSHIP"
	conflict := declareInterest(t, k, seller, c, 201)
	if conflict["party"] != "SUPPLIER" || conflict["blocks_award"] != true {
		t.Fatal(conflict)
	}
	declareInterest(t, k, seller, c, 409)
	c.Relationship = "NONE"
	declareInterest(t, k, seller, c, 409)
	if r := award(first, 1, 1, "3", 300); r.Status != 409 || !strings.Contains(string(r.Raw), "CONFLICT_OF_INTEREST") {
		t.Fatal("related party approval", string(r.Raw))
	}
	if r := award(last, 1, 2, "4", 400); r.Status != 201 {
		t.Fatal("unrelated bid blocked", string(r.Raw))
	}
	for actor, n := range map[ids.ID]int{buyer: 1, seller: 1, other: 0} {
		r := k.Actor(actor, "GET", "/conflicts/declarations", "", nil)
		if r.Status != 200 || len(r.Items()) != n || actor != seller && strings.Contains(string(r.Raw), conflict["id"].(string)) {
			t.Fatal("declaration privacy", string(r.Raw))
		}
	}
	if _, e := k.RT.Pool.Exec(t.Context(), "DELETE FROM provider_conflict_declarations WHERE id=$1", conflict["id"]); e == nil {
		t.Fatal("disclosure mutable")
	}
}

func exerciseProjectConflicts(t *testing.T, k *domaintest.Kit, p domainkit.ProjectSchedule, seller, other ids.ID, req, first, last string) {
	t.Helper()
	base := "/vendor-artisan/project-supply/" + req
	call := func(who ids.ID, tail string, body any, want int) domaintest.Response {
		t.Helper()
		r := k.ServiceAs(platform.ProfessionalServicesService, serviceauth.Delegation{ActorDomain: platform.DomainProfessionalServices, ActorID: who}, "POST", base+"/"+tail, ids.New().String(), body)
		if r.Status != want {
			t.Fatalf("%s wanted %d got %d %s", tail, want, r.Status, r.Raw)
		}
		return r
	}
	d := domainkit.ConflictDeclaration{Kind: "PROJECT_OFFER", Resource: ids.MustParse(first), Version: 1, Relationship: "NONE"}
	declareInterest(t, k, other, d, 404)
	if got := declareInterest(t, k, seller, d, 201); got["party"] != "SUPPLIER" {
		t.Fatal(got)
	}
	d.Relationship = "FINANCIAL"
	call(ids.New(), "declarations", d, 404)
	rec := call(p.Grant.Contractor, "declarations", d, 201)
	if rec.Data()["party"] != "CONTRACTOR" || rec.Data()["blocks_award"] != true {
		t.Fatal(string(rec.Raw))
	}
	check := func(id string, amount int) {
		r := call(p.Grant.Contractor, "awards", map[string]any{"version": 1, "offer_id": id, "amount_minor": amount}, 409)
		if !strings.Contains(string(r.Raw), "CONFLICT_OF_INTEREST") {
			t.Fatal(string(r.Raw))
		}
	}
	check(first, 60000)
	d.Kind = "PROJECT_REQUEST"
	d.Resource = ids.MustParse(req)
	d.Relationship = "FAMILY"
	rec = call(p.Grant.Inspector, "declarations", d, 201)
	if rec.Data()["party"] != "INSPECTOR" {
		t.Fatal(string(rec.Raw))
	}
	check(last, 40000)
	var untouched bool
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT version=1 AND committed=0 AND allocated=0 FROM project_supply_requests WHERE id=$1", req).Scan(&untouched); e != nil || !untouched {
		t.Fatal("blocked award modified capacity", e)
	}
}
