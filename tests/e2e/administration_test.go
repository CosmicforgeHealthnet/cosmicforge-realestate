package e2e

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// administration is the published catalogue of admin-service.
type administration struct {
	Operations []struct {
		ID, Kind, Method, Path, Target string
		Service                        platform.Service
		NoBody                         bool `json:"no_body"`
	}
	Views []struct {
		Service      platform.Service
		Name, Module string
	}
}

func filledPath(path string) string {
	for {
		before, rest, ok := strings.Cut(path, "{")
		if !ok {
			return path
		}
		name, after, _ := strings.Cut(rest, "}")
		value := ids.New().String()
		if name == "template_key" {
			value = "activity.generic_update"
		}
		path = before + value + after
	}
}

// staffMember signs in a member of the administration staff.
func (p *crossEnv) staffMember(name string) (token string, id ids.ID, factor *bizUser) {
	p.t.Helper()
	token, id = p.domainUser(platform.DomainAdmin, name+"@admin.cross")
	return token, id, p.adminMFA(token)
}

// TestAdministrationAcrossServices drives platform administration through the
// gateway against the real services: every list and record can be read, every
// action reaches an endpoint its owner really has, and suspending an owner, a
// company, a customer and a member of staff takes effect where they work.
func TestAdministrationAcrossServices(t *testing.T) {
	// Exercise every service and worker inside the 100-connection test budget.
	t.Setenv("CF_E2E_DB_MAX_CONNS", "3")
	p := startCrossPlatformWithOwner(t, true)
	var all administration
	raw, err := os.ReadFile("../../contracts/registry/administration.json")
	if err == nil {
		err = json.Unmarshal(raw, &all)
	}
	if err != nil || len(all.Operations) < 50 || len(all.Views) < 100 {
		t.Fatal("catalogue", len(all.Operations), len(all.Views), err)
	}
	admin, adminID, adminFactor := p.staffMember("platform1")
	named := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: adminID}
	get := func(token, path string) response {
		return adminRequest(t, p.gateway, token, "GET", path, nil, "", "")
	}
	// PROVIDER_UNAVAILABLE is the owner's answer about an unknown provider account.
	reached := func(what string, r response) {
		t.Helper()
		if r.status == 401 || r.status == 403 || r.status == 405 || r.status >= 500 && !strings.Contains(string(r.body), "PROVIDER_UNAVAILABLE") || strings.Contains(string(r.body), "ROUTE_NOT_FOUND") {
			t.Errorf("%s: %d %s", what, r.status, r.body)
		}
	}

	t.Run("every list of every service", func(t *testing.T) {
		offered := map[platform.Service][]string{}
		for _, v := range all.Views {
			base := "/records/" + string(v.Service) + "/" + v.Name
			for path, want := range map[string]int{base + "?limit=1": 200, base + "/summary": 200, base + "/" + ids.New().String(): 404} {
				if r := get(admin, path); r.status != want || want == 404 && !strings.Contains(string(r.body), "RECORD_NOT_FOUND") {
					t.Errorf("%s: %d %s", path, r.status, r.body)
				}
			}
			offered[v.Service] = append(offered[v.Service], v.Name)
		}
		// No service offers a list that administration cannot show.
		for service, names := range offered {
			var list struct {
				Items []struct{ Name string }
			}
			mustStatus(t, p.signedCall(platform.AdminService, service, named, "GET", "/internal/v1/oversight", nil, ""), 200).data(t, &list)
			for _, v := range list.Items {
				if !slices.Contains(names, v.Name) {
					t.Errorf("%s offers %s, which administration does not show", service, v.Name)
				}
			}
		}
	})

	t.Run("every operation exists at its owner", func(t *testing.T) {
		for _, o := range all.Operations {
			if o.Kind == "READ" {
				reached(o.ID, get(admin, filledPath(o.Path)))
				continue
			}
			// An empty decision about a record that does not exist: refused
			// by the owner's own rules, never by a missing route.
			var body any
			if !o.NoBody {
				body = map[string]any{}
			}
			r := p.signedCall(platform.AdminService, o.Service, named, o.Method, filledPath(o.Target), body, "probe-"+ids.New().String())
			if reached(o.ID, r); r.status < 300 {
				t.Errorf("%s accepted an empty decision: %d %s", o.ID, r.status, r.body)
			}
		}
	})

	t.Run("reports and health", func(t *testing.T) {
		var health struct{ Ready bool }
		if mustStatus(t, get(admin, "/platform/health"), 200).data(t, &health); !health.Ready {
			t.Fatal("a running service is reported as not ready")
		}
		modules := map[string]bool{}
		for _, v := range all.Views {
			modules[v.Module] = true
		}
		for m := range modules {
			var report struct{ Complete bool }
			if mustStatus(t, get(admin, "/reports/"+m), 200).data(t, &report); !report.Complete {
				t.Errorf("the report on %s is incomplete", m)
			}
		}
	})

	act := func(token string, factor *bizUser, method, path string, body map[string]any, status int) response {
		t.Helper()
		return mustStatus(t, adminRequest(t, p.gateway, token, method, path, body, factor.code(t), "e2e-"+ids.New().String()), status)
	}

	t.Run("a customer", func(t *testing.T) {
		analyst, _, factor := p.staffMember("fraud1")
		customer, id := p.domainUser(platform.DomainMarketplace, "held@customer.cross")
		mustStatus(t, p.as(customer, "GET", "/api/v1/marketplace/me", nil), 200)
		path := "/marketplace/accounts/" + id.String() + "/decisions"
		act(analyst, factor, "POST", path, map[string]any{"decision": "SUSPEND", "reason": "Several stolen cards", "reference": "e2e-customer-1"}, 200)
		if r := p.as(customer, "GET", "/api/v1/marketplace/me", nil); r.status != 401 && r.status != 403 {
			t.Fatalf("a suspended customer still works: %d %s", r.status, r.body)
		}
		if r := get(analyst, "/records/marketplace-service/accounts/"+id.String()); r.status != 200 || !strings.Contains(string(r.body), "SUSPENDED") {
			t.Fatalf("%d %s", r.status, r.body)
		}
		act(analyst, factor, "POST", path, map[string]any{"decision": "REINSTATE", "reason": "It was not them", "reference": "e2e-customer-2"}, 200)
	})

	// onSale is a company with one listing that customers find on the
	// Marketplace; shown tells whether they still do.
	// Own the shared policy in the parent fixture. A later listing failure
	// must never cause the next subtest to re-author an active version.
	fees := p.paymentPolicy()
	onSale := func(t *testing.T) (b *bizEnv, shown func() bool) {
		previous := p.t
		p.t = t
		t.Cleanup(func() { p.t = previous })
		b = onboardBusiness(t, p)
		b.supplyBusiness()
		b.paymentPolicy = fees
		title := b.distribute()
		shown = func() bool {
			r := mustStatus(t, send(t, "GET", p.gateway+"/api/v1/marketplace/listings?q="+strings.Fields(title)[2], "", "", nil, ""), 200)
			return strings.Contains(string(r.body), title)
		}
		eventually(t, 60*time.Second, "the listing on the Marketplace", shown)
		return b, shown
	}

	t.Run("a listing", func(t *testing.T) {
		b, shown := onSale(t)
		var mine struct {
			Items []struct {
				Listing struct {
					ID ids.ID `json:"id"`
				} `json:"listing"`
			} `json:"items"`
		}
		if b.must(b.owner, "GET", "/listings", nil, 200).data(t, &mine); len(mine.Items) != 1 {
			t.Fatalf("%d listings", len(mine.Items))
		}
		id := mine.Items[0].Listing.ID
		moderator, _, factor := p.staffMember("moderator")
		path := "/companies/" + b.owner.org.String() + "/listings/" + id.String() + "/decisions"
		pause := map[string]any{"decision": "PAUSE", "reason": "Photos of another building", "reference": "e2e-listing-1"}
		support, _, supportFactor := p.staffMember("support2")
		act(support, supportFactor, "POST", path, pause, 403)
		if !shown() {
			t.Fatal("a refused decision took the listing down")
		}
		act(moderator, factor, "POST", path, pause, 200)
		eventually(t, 60*time.Second, "the held listing to leave the Marketplace", func() bool { return !shown() })
		// The release gives the company the right to publish, nothing more.
		act(moderator, factor, "POST", path, map[string]any{"decision": "RELEASE", "reason": "New photos are correct", "reference": "e2e-listing-2"}, 200)
		time.Sleep(3 * time.Second)
		if shown() {
			t.Fatal("the released listing came back without being published")
		}
	})

	t.Run("a property without proof", func(t *testing.T) {
		b, shown := onSale(t)
		title := dataOf[struct {
			ID ids.ID `json:"case_id"`
		}](t, b.must(b.owner, "GET", "/inventory-nodes/"+b.property.String()+"/verification", nil, 200))
		expireCompanyCase(t, p, title.ID, "PROPERTY_AUTHORITY", "PROPERTY", b.property)
		eventually(t, 90*time.Second, "the unproven property to leave the Marketplace", func() bool { return !shown() })

		// The company reviews its listing again, but review is no proof.
		type listed struct {
			Listing struct {
				Version int64 `json:"version"`
			} `json:"listing"`
			Version struct {
				ID ids.ID `json:"id"`
			} `json:"current_version"`
		}
		path := "/listings/" + b.listing.String()
		b.draft["version"] = dataOf[listed](t, b.must(b.owner, "GET", path, nil, 200)).Listing.Version
		again := dataOf[listed](t, b.must(b.owner, "PATCH", path, b.draft, 200))
		review := dataOf[struct {
			Version int64 `json:"version"`
		}](t, b.must(b.owner, "POST", path+"/submit", map[string]any{"version": again.Listing.Version, "reason": "Submit it once more"}, 200))
		b.publish["version"], b.publish["listing_version_id"] = review.Version, again.Version.ID
		if r := b.must(b.owner, "POST", path+"/publish", b.publish, 403); !strings.Contains(string(r.body), "property verification is required") {
			t.Fatalf("refused for another reason: %s", r.body)
		}
		// Administration can end a hold that exists. It cannot publish either.
		moderator, _, factor := p.staffMember("moderator2")
		act(moderator, factor, "POST", "/companies/"+b.owner.org.String()+path+"/decisions", map[string]any{"decision": "RELEASE", "reason": "The company asked for it", "reference": "e2e-proof-1"}, 409)
		if shown() {
			t.Fatal("an unproven property is on the Marketplace")
		}
	})

	t.Run("a company", func(t *testing.T) {
		analyst, _, factor := p.staffMember("fraud2")
		b, shown := onSale(t)
		b.must(b.owner, "GET", "/properties", nil, 200)
		path := "/companies/" + b.owner.org.String() + "/decisions"
		act(analyst, factor, "POST", path, map[string]any{"decision": "SUSPEND", "reason": "Forged company papers", "reference": "e2e-company-1"}, 200)
		eventually(t, 60*time.Second, "the suspended company to leave the Marketplace", func() bool { return !shown() })
		b.stepUp(b.owner)
		branch := map[string]any{"name": "Second branch", "timezone": "Africa/Lagos", "currency": "NGN"}
		if r := b.call(b.owner, "POST", "/branches", branch); r.status != 403 && r.status != 409 {
			t.Fatalf("a suspended company still works: %d %s", r.status, r.body)
		}
		act(analyst, factor, "POST", path, map[string]any{"decision": "RELEASE", "reason": "Papers are genuine", "reference": "e2e-company-2"}, 200)
		b.stepUp(b.owner)
		b.must(b.owner, "POST", "/branches", branch, 201)
	})

	t.Run("staff", func(t *testing.T) {
		agent, agentID, agentFactor := p.staffMember("support")
		owners := "/records/property-operations-service/owners"
		mustStatus(t, get(agent, owners), 200)
		mustStatus(t, get(agent, "/records/payment-service/refunds"), 403)
		act(agent, agentFactor, "POST", "/marketplace/accounts/"+ids.New().String()+"/decisions", map[string]any{"decision": "SUSPEND", "reason": "Not mine to do", "reference": "e2e-support-1"}, 403)
		act(admin, adminFactor, "POST", "/staff/"+agentID.String()+"/suspend", map[string]any{"reason": "Left the company"}, 200)
		if r := get(agent, owners); r.status != 401 && r.status != 403 {
			t.Fatalf("suspended staff still work: %d %s", r.status, r.body)
		}
		// Nobody but administration is answered, whatever domain they are in.
		customer, _ := p.domainUser(platform.DomainMarketplace, "curious@customer.cross")
		if r := get(customer, owners); r.status != 401 && r.status != 403 {
			t.Fatalf("a customer reads administration: %d %s", r.status, r.body)
		}
		if r := get(admin, "/audit-events?target_id="+agentID.String()); r.status != 200 || !strings.Contains(string(r.body), "staff.status_changed") {
			t.Fatalf("%d %s", r.status, r.body)
		}
	})
}
