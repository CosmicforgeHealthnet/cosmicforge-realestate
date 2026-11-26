package e2e

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestCrossServiceTenantIsolationAndConcurrentInventory runs on the real
// processes (gateway, Business, Marketplace, Payment, Verification, Media,
// Notification and the owning services) and proves, across process
// boundaries:
//
//   - tenant isolation: a second, independently verified organisation cannot
//     read or mutate the first organisation's property, rates, channel,
//     stock or reservation through the gateway;
//   - actor-domain isolation: a token issued by one domain is never accepted
//     by another domain's API;
//   - customer isolation on Marketplace checkouts;
//   - inventory fencing: concurrent Marketplace holds racing for the last
//     unit of canonical Business stock produce exactly one hold.
func TestCrossServiceTenantIsolationAndConcurrentInventory(t *testing.T) {
	p := startCrossPlatform(t)
	a := onboardBusiness(t, p)
	a.supplyBusiness()
	a.distribute()
	other := onboardBusinessAs(t, p, "Ikoyi Lofts", "RC7654321")
	if other.owner.org == a.owner.org {
		t.Fatal("second tenant shares the first organisation")
	}

	denied := func(t *testing.T, what string, r response) {
		t.Helper()
		if r.status != 403 && r.status != 404 {
			t.Fatalf("%s: cross-tenant access returned %d %s", what, r.status, r.body)
		}
	}

	t.Run("tenant isolation through the gateway", func(t *testing.T) {
		other.t = t
		denied(t, "read property", other.call(other.owner, "GET", "/properties/"+a.property.String(), nil))
		denied(t, "read unit", other.call(other.owner, "GET", "/units/"+a.unit.String(), nil))
		denied(t, "read rate plan", other.call(other.owner, "GET", "/rate-plans/"+a.rate.String(), nil))
		denied(t, "read channel health", other.call(other.owner, "GET", "/channels/"+a.connection.String()+"/sync-health", nil))
		other.stepUp(other.owner)
		denied(t, "change rate plan", other.call(other.owner, "PATCH", "/rate-plans/"+a.rate.String(), map[string]any{"version": 1, "state": "PAUSED", "reason": "Cross-tenant attempt must fail"}))
		denied(t, "change stock", other.call(other.owner, "PATCH", "/inventory-pools/"+a.pool.String(), map[string]any{"version": a.poolVersion, "state": "INACTIVE", "reason": "Cross-tenant attempt must fail"}))
		denied(t, "connect channel on foreign property", other.call(other.owner, "POST", "/channels/connections", map[string]any{"property_id": a.property, "provider_code": "COSMICFORGE_MARKETPLACE",
			"provider_account_id": "cf-first-party:" + other.owner.org.String(), "reason": "Cross-tenant attempt must fail"}))
		// A collection read is scoped to the caller's organisation.
		if r := other.call(other.owner, "GET", "/properties", nil); r.status != 200 || strings.Contains(string(r.body), a.property.String()) {
			t.Fatalf("foreign property listed %d %s", r.status, r.body)
		}
		// The first tenant still sees its own resources.
		a.t = t
		a.must(a.owner, "GET", "/properties/"+a.property.String(), nil, 200)
	})

	t.Run("actor-domain isolation", func(t *testing.T) {
		p.t = t
		customer, _ := p.domainUser(platform.DomainMarketplace, "isolation@customer.cross")
		artisan, _ := p.domainUser(platform.DomainArtisan, "isolation@artisan.cross")
		for _, c := range []struct{ name, token, path string }{
			{"marketplace token on Business", customer, "/api/v1/business/organisation"},
			{"artisan token on Business", artisan, "/api/v1/business/properties"},
			{"Business token on Marketplace", a.owner.access, "/api/v1/marketplace/me"},
			{"Business token on artisan", a.owner.access, "/api/v1/artisan/work-requests"},
			{"marketplace token on admin", customer, "/api/v1/admin/cases"},
		} {
			if r := p.as(c.token, "GET", c.path, nil); r.status != 401 && r.status != 403 {
				t.Fatalf("%s: got %d %s", c.name, r.status, r.body)
			}
		}
	})

	var held checkoutView
	t.Run("concurrent holds for the last unit produce exactly one reservation", func(t *testing.T) {
		p.t, a.t = t, t
		const racers = 6
		type racer struct {
			token    string
			checkout checkoutView
		}
		rs := make([]*racer, racers)
		for i := range rs {
			token, _ := p.domainUser(platform.DomainMarketplace, fmt.Sprintf("racer-%d-%s@customer.cross", i, ids.New().String()[30:]))
			q := mustStatus(t, p.as(token, "POST", "/api/v1/marketplace/quotes", map[string]any{"listing_id": a.connection, "date_from": a.dateFrom, "date_to": a.dateTo, "adults": 2}), 201)
			rs[i] = &racer{token: token}
			q.data(t, &rs[i].checkout)
			if rs[i].checkout.State != "QUOTED" {
				t.Fatalf("quote %s", q.body)
			}
		}
		results := make([]response, racers)
		start := make(chan struct{})
		var wg sync.WaitGroup
		for i, r := range rs {
			wg.Add(1)
			go func(i int, r *racer) {
				defer wg.Done()
				<-start
				results[i] = send(t, "POST", p.gateway+"/api/v1/marketplace/checkouts/"+r.checkout.ID.String()+"/hold", r.token, "", map[string]any{}, "race-"+ids.New().String())
			}(i, r)
		}
		close(start)
		wg.Wait()
		winners := 0
		for i, res := range results {
			if res.status == 200 {
				var c checkoutView
				res.data(t, &c)
				if c.State == "HELD" {
					winners++
					held = c
					continue
				}
			}
			if res.status >= 500 {
				t.Fatalf("racer %d failed with a server error %d %s", i, res.status, res.body)
			}
		}
		if winners != 1 {
			t.Fatalf("expected exactly one hold for one unit, got %d: %+v", winners, statuses(results))
		}
		// The losers never hold stock: their checkouts are not HELD.
		for i, r := range rs {
			c := mustStatus(t, p.as(r.token, "GET", "/api/v1/marketplace/checkouts/"+r.checkout.ID.String(), nil), 200)
			var v checkoutView
			c.data(t, &v)
			if v.State == "HELD" && v.ID != held.ID {
				t.Fatalf("racer %d also holds stock %+v", i, v)
			}
		}
		// Business is the stock authority: a further hold attempt for the
		// same dates is refused while the hold lives.
		late, _ := p.domainUser(platform.DomainMarketplace, "late@customer.cross")
		lq := p.as(late, "POST", "/api/v1/marketplace/quotes", map[string]any{"listing_id": a.connection, "date_from": a.dateFrom, "date_to": a.dateTo, "adults": 2})
		if lq.status == 201 {
			var c checkoutView
			lq.data(t, &c)
			if r := p.as(late, "POST", "/api/v1/marketplace/checkouts/"+c.ID.String()+"/hold", map[string]any{}); r.status == 200 {
				t.Fatalf("oversold: a late hold succeeded %s", r.body)
			}
		}
		// Customer isolation: another customer cannot read the winner's checkout.
		if r := p.as(late, "GET", "/api/v1/marketplace/checkouts/"+held.ID.String(), nil); r.status != 403 && r.status != 404 {
			t.Fatalf("foreign checkout readable %d %s", r.status, r.body)
		}
	})

	t.Run("reservation is invisible to other tenants", func(t *testing.T) {
		other.t, a.t = t, t
		if held.BusinessReservationID == nil {
			t.Skip("depends on the concurrent hold")
		}
		rid := held.BusinessReservationID.String()
		a.must(a.owner, "GET", "/reservations/"+rid, nil, 200)
		denied(t, "read reservation", other.call(other.owner, "GET", "/reservations/"+rid, nil))
		other.stepUp(other.owner)
		denied(t, "cancel reservation", other.call(other.owner, "POST", "/reservations/"+rid+"/cancel", map[string]any{"version": 1, "reason": "Cross-tenant attempt must fail"}))
		if r := other.call(other.owner, "GET", "/reservations", nil); r.status == 200 && strings.Contains(string(r.body), rid) {
			t.Fatalf("foreign reservation listed %s", r.body)
		}
	})
}

func statuses(rs []response) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		body := string(r.body)
		if len(body) > 160 {
			body = body[:160]
		}
		out = append(out, fmt.Sprintf("%d %s", r.status, body))
	}
	return out
}
