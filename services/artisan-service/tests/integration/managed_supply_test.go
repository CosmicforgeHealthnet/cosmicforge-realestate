package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestManagedSupply(t *testing.T) {
	exerciseCommerce(t, func(t *testing.T, k *domaintest.Kit, owner, other, warehouse ids.ID, line domainkit.CommerceLine) {
		g := domainkit.ManagedGrant{Command: ids.New(), Assignment: ids.New(), Property: ids.New(), Actor: ids.New(), Manager: ids.New(), Approval: ids.New(), Action: domainkit.ManagedPurchase, Digest: strings.Repeat("a", 64), Terms: domainkit.ManagedTerms{SourceVersion: 1, Listing: line.Product, Revision: 1, Amount: 100, Currency: "NGN", Deadline: time.Now().UTC().Add(10 * time.Minute), Variant: &line.Variant, Unit: "BAG", Quantity: "1"}}
		original := g.Command
		const base = "/vendor-artisan/managed-supply"
		k.Owner.Reply = func(c domaintest.Call) (int, any) {
			if c.Path != "/internal/v1/owner/managed-supply/"+g.Command.String() {
				t.Errorf("path %s", c.Path)
			}
			return 200, g
		}
		call := func(actor ids.ID, method, path string, body any, want int) map[string]any {
			t.Helper()
			r := k.ServiceAs(platform.PropertyManagerService, serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: actor}, method, base+path, ids.New().String(), body)
			if r.Status != want {
				t.Fatalf("%s %d expected %d %s", path, r.Status, want, r.Raw)
			}
			if want >= 300 {
				return nil
			}
			return r.Data()
		}
		if len(call(g.Actor, "GET", "/vendors", nil, 200)["items"].([]any)) != 2 {
			t.Fatal("missing vendor")
		}
		call(g.Actor, "GET", "/products", nil, 200)
		call(g.Actor, "GET", "/services", nil, 200)
		call(g.Actor, "GET", "/equipment", nil, 200)
		request := domainkit.ManagedDispatch{Source: "OWNER", Command: g.Command}
		call(other, "POST", "", request, 409)
		out := call(g.Actor, "POST", "", request, 201)
		if out["state"] != "RESERVED" || out["warranty_days"] != float64(30) {
			t.Fatalf("reservation %+v", out)
		}
		call(g.Actor, "POST", "", request, 409)
		call(other, "GET", "/"+original.String(), nil, 409)
		call(g.Actor, "GET", "/"+original.String(), nil, 200)
		if r := k.Actor(owner, "GET", "/vendor/managed-supply", "", nil); r.Status != 200 || !strings.Contains(string(r.Raw), out["id"].(string)) || strings.Contains(string(r.Raw), g.Property.String()) {
			t.Fatalf("seller projection %s", r.Raw)
		}
		g.Action = domainkit.ManagedReturn
		g.Command = ids.New()
		g.Approval = ids.New()
		g.Terms = domainkit.ManagedTerms{SourceVersion: 1, Listing: line.Product, Revision: 1, Original: &original, Scope: "Incorrect quantity", Currency: "NGN", Deadline: time.Now().UTC().Add(10 * time.Minute)}
		request.Command = g.Command
		g.Terms.Listing = ids.New()
		call(g.Actor, "POST", "", request, 409)
		g.Terms.Listing = line.Product
		call(g.Actor, "POST", "", request, 201)
		if state := call(g.Actor, "GET", "/"+original.String(), nil, 200)["state"]; state != "CANCELLED" {
			t.Fatalf("return %v", state)
		}
	})
}

// Exercise the same signed Business receipt on the existing published service
// and inspected equipment fixtures. The acting employee is never the buyer.
func managedBusinessFixture(t *testing.T, k *domaintest.Kit, action string, terms domainkit.ManagedTerms, seller ...ids.ID) {
	t.Helper()
	g := domainkit.ManagedGrant{Command: ids.New(), Assignment: ids.New(), Property: ids.New(), Actor: ids.New(), Manager: ids.New(), Approval: ids.New(), Action: action, Digest: strings.Repeat("b", 64), Terms: terms}
	org := ids.New()
	previous := k.Business.Reply
	defer func() { k.Business.Reply = previous }()
	k.Business.Reply = func(c domaintest.Call) (int, any) {
		if c.Path != domainkit.BusinessPrefix+"/managed-supply/"+g.Command.String() || c.Org != org {
			t.Error("wrong business receipt scope")
		}
		return 200, g
	}
	in := domainkit.ManagedDispatch{Source: "BUSINESS", Command: g.Command, Organisation: &org}
	post := func() domaintest.Response {
		return k.ServiceAs(platform.PropertyManagerService, serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: g.Actor}, "POST", "/vendor-artisan/managed-supply", ids.New().String(), in)
	}
	r := post()
	if r.Status != 201 {
		t.Fatalf("managed request %s %d %s", action, r.Status, r.Raw)
	}
	if action == domainkit.ManagedRental {
		if r.Data()["state"] != "RESERVED" {
			t.Fatal("rental not held")
		}
		g.Action = domainkit.ManagedReturn
		g.Approval = ids.New()
		original := g.Command
		g.Command = ids.New()
		in.Command = g.Command
		g.Terms = domainkit.ManagedTerms{SourceVersion: 1, Listing: terms.Listing, Revision: 1, Currency: "NGN", Deadline: terms.Deadline, Original: &original, Scope: "Rental no longer required"}
		if r = post(); r.Status != 201 || r.Data()["state"] != "CANCELLED" {
			t.Fatalf("rental cancellation %d %s", r.Status, r.Raw)
		}
	} else if r.Data()["state"] != "REQUESTED" {
		t.Fatalf("service request %s", r.Raw)
	} else {
		id := r.Data()["id"].(string)
		post := func(action string, body any) map[string]any {
			t.Helper()
			res := k.Actor(seller[0], "POST", "/artisan/job-requests/"+id+"/"+action, ids.New().String(), body)
			if res.Status != 200 {
				t.Fatalf("%s %d %s", action, res.Status, res.Raw)
			}
			return res.Data()
		}
		exerciseManagedJobOrigin(t, k, seller[0], id, &g)
		exerciseDirectOwnerJobOrigin(t, k, seller[0], terms)
		post("assess", map[string]any{"version": 1, "detail": "Needs mortar repairs"})
		estimate := domainkit.JobEstimate{Scope: "Repair wall", Exclusions: "Painting", Warranty: "30 days", WarrantyDays: 30, Start: time.Now().UTC().Add(5 * time.Hour), Duration: 30, Zone: "Africa/Lagos", Until: time.Now().UTC().Add(30 * time.Minute), Lines: []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Repair walls", Unit: "hours", Quantity: 2, Rate: 10000}}}
		priced := post("quotes", map[string]any{"version": 2, "estimate": estimate})
		decision := domainkit.BuyerJobDecision{Buyer: ids.MustParse(id), JobDecision: domainkit.JobDecision{Version: 3, Digest: priced["quotes"].([]any)[0].(map[string]any)["digest"].(string)}}
		accept := func(want int) {
			t.Helper()
			res := k.Service(platform.BusinessOperationsService, org, "POST", "/vendor-artisan/managed-supply/"+id+"/accept", ids.New().String(), decision)
			if res.Status != want {
				t.Fatalf("accept %d %s", res.Status, res.Raw)
			}
		}
		accept(409)
		g.Decision = &domainkit.SupplyDecision{Action: "ACCEPT_QUOTE", ID: ids.New(), JobDecision: decision.JobDecision}
		proof := g.Approval
		g.Approval = ids.New()
		accept(409)
		g.Approval = proof
		accept(200)
		if v := jobSourceView(t, k, seller[0], id, 200); v["booking_id"] == nil || v["state"] != "ACCEPTED" {
			t.Fatal(v)
		}
		exerciseManagedVisit(t, k, org, decision.Buyer, seller[0], &g)
		pm := serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: g.Actor}
		path := "/vendor-artisan/managed-supply/" + g.Command.String() + "/manager-feedback"
		check := func(actor serviceauth.Delegation, want int) map[string]any {
			t.Helper()
			result := k.ServiceAs(platform.PropertyManagerService, actor, "GET", path, "", nil)
			if result.Status != want {
				t.Fatalf("manager feedback %d want %d %s", result.Status, want, result.Raw)
			}
			if want != 200 {
				return nil
			}
			return result.Data()
		}
		unrelated := pm
		unrelated.ActorID = ids.New()
		check(unrelated, 404)
		scoped := check(pm, 200)
		if len(scoped["items"].([]any)) != 0 || scoped["source_digest"] != g.Digest {
			t.Fatal("manager inherited the Business review")
		}
		body := domainkit.SupplyFeedbackCommand{Command: g.Command, Request: decision.Buyer, Digest: g.Digest, EmailHash: strings.Repeat("a", 64), Input: domainkit.SupplyFeedbackInput{Version: 11, Report: scoped["report_digest"].(string), Kind: "COMPLAINT", Reason: "QUALITY", Detail: "Inspect the final wall finish"}}
		if result := k.ServiceAs(platform.PropertyManagerService, pm, "POST", path, ids.New().String(), body); result.Status != 202 {
			t.Fatalf("manager complaint %d %s", result.Status, result.Raw)
		}
		if len(check(pm, 200)["items"].([]any)) != 1 {
			t.Fatal("missing manager complaint receipt")
		}
		g.Approval = ids.New()
		check(pm, 404)
		var leak bool
		if e := k.RT.Pool.QueryRow(t.Context(), "SELECT EXISTS(SELECT FROM provider_communication_resources WHERE buyer_ref=$1)", decision.Buyer).Scan(&leak); e != nil || leak {
			t.Fatalf("marketplace grant leak %v %v", leak, e)
		}
	}
}
