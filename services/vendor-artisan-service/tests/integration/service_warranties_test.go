package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestInstalledPartCoverage(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	seed, e := catalogue.Open()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = seed.Apply(t.Context(), k.RT.Pool); e != nil {
		t.Fatal(e)
	}
	buyer, next := ids.New(), ids.New()
	booking := seedRentalOperator(t, k, buyer, time.Now().UTC().Add(-48*time.Hour), map[string]map[string]any{})
	var owner ids.ID
	if e = k.RT.Pool.QueryRow(t.Context(), "SELECT worker_id FROM artisan_service_slots").Scan(&owner); e != nil {
		t.Fatal(e)
	}
	exec := func(q string, args ...any) {
		if _, e := k.RT.Pool.Exec(t.Context(), q, args...); e != nil {
			t.Fatal(e)
		}
	}

	offer := map[string]any{"scope": "PART", "part": "Fuel pump", "serial": "ADMIN-009", "batch": "SHIP8", "terms": "Labour and replacement", "exclusions": "Flood or misuse", "days": 365, "response_hours": 24, "transferable": true}
	path := "/artisan/jobs/" + booking.String() + "/service-warranties"
	issue := func(key string, want int) map[string]any {
		t.Helper()
		r := k.Actor(owner, "POST", path, key, offer)
		if r.Status != want {
			t.Fatal(r.Status, string(r.Raw))
		}
		return r.Data()
	}
	issue(ids.New().String(), 409)
	exec(`UPDATE artisan_service_bookings SET visit_state='COMPLETED',report_digest=repeat('e',64) WHERE id=$1`, booking)
	exec(`INSERT INTO artisan_visit_history(booking_id,version,state,action,detail,actor_domain,actor_ref,created_at,digest)
 VALUES($1,1,'COMPLETED','accept','Buyer accepted','marketplace',$2,now()-interval '1 day',repeat('e',64))`, booking, buyer)
	key := ids.New().String()
	id := issue(key, 200)["id"].(string)
	if second := issue(key, 200); second["id"] != id {
		t.Fatal(second)
	}
	issue(ids.New().String(), 409)
	offer["batch"] = "Changed batch"
	issue(ids.New().String(), 409)
	list := func(actor ids.ID, n int) map[string]any {
		t.Helper()
		r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, "GET", "/vendor-artisan/service-warranties", "", nil)
		if r.Status != 200 {
			t.Fatal(r.Status, string(r.Raw))
		}
		items := r.Data()["items"].([]any)
		if len(items) != n {
			t.Fatal(string(r.Raw))
		}
		if n == 0 {
			return nil
		}
		return items[0].(map[string]any)
	}
	action := func(actor ids.ID, version int, name string, args map[string]any, want int) map[string]any {
		t.Helper()
		in := map[string]any{"action": name, "version": version}
		for a, v := range args {
			in[a] = v
		}
		r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, "POST", "/vendor-artisan/service-warranties/"+id+"/actions", ids.New().String(), in)
		if r.Status != want {
			t.Fatal(r.Status, string(r.Raw))
		}
		return r.Data()
	}
	if item := list(buyer, 1); item["state"] != "PROPOSED" || item["claim_eligible"] != false || item["serial"] != "ADMIN-009" {
		t.Fatal(item)
	}
	list(next, 0)
	action(next, 1, "approve", nil, 409)
	action(buyer, 1, "approve", nil, 200)
	until := time.Now().UTC().AddDate(2, 0, 0)
	if r := k.Actor(owner, "POST", "/artisan/service-warranties/"+id+"/extend", ids.New().String(), map[string]any{"version": 2, "ends_at": until}); r.Status != 200 {
		t.Fatal(string(r.Raw))
	}
	if item := list(buyer, 1); item["ends_at"] == item["offered_until"] || item["offered_until"] == nil {
		t.Fatal(item)
	}
	action(buyer, 2, "approve", nil, 409)
	action(buyer, 3, "approve", nil, 200)
	submit := map[string]any{"detail": "Private fault report", "media_id": ids.New()}
	claim := action(buyer, 4, "submit", submit, 200)["id"].(string)
	action(buyer, 4, "submit", submit, 409)
	var open int
	if e = k.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM provider_open_commitments WHERE kind IN ('SERVICE_WARRANTY','SERVICE_CLAIM')").Scan(&open); e != nil || open != 2 {
		t.Fatal(e, open)
	}
	transfer := map[string]any{"recipient_id": next}
	action(buyer, 4, "transfer", transfer, 409)
	change := func(version int, act string) {
		t.Helper()
		in := map[string]any{"version": version, "detail": "Pump seal inspected", "remedy": "REPLACEMENT"}
		if act == "revisit" {
			delete(in, "remedy")
			in["occurred_at"] = time.Now().UTC()
			in["media_id"] = ids.New()
		}
		if r := k.Actor(owner, "POST", "/artisan/claims/"+claim+"/"+act, ids.New().String(), in); r.Status != 200 {
			t.Fatal(string(r.Raw))
		}
	}
	change(1, "diagnose")
	change(2, "revisit")
	change(3, "resolve")
	action(buyer, 4, "accept_claim", map[string]any{"claim_id": claim, "claim_version": 4, "detail": "Replacement accepted"}, 200)
	action(buyer, 4, "transfer", transfer, 200)
	if item := list(next, 1); item["incoming"] != true || item["booking_id"] != nil || item["claim_eligible"] != false || len(item["claims"].([]any)) != 0 {
		t.Fatal(item)
	}
	action(buyer, 5, "approve", nil, 409)
	action(next, 5, "approve", nil, 200)
	list(buyer, 0)
	action(buyer, 6, "submit", submit, 409)
	submit["media_id"] = ids.New()
	claim = action(next, 6, "submit", submit, 200)["id"].(string)
	exec("UPDATE vendor_warranty_claims SET response_due=now()-interval '1 minute' WHERE id=$1", claim)
	exec("UPDATE artisan_service_warranties SET ends_at=now()-interval '1 minute' WHERE id=$1", id)
	for range 2 {
		if e = k.App.Sweep(t.Context()); e != nil {
			t.Fatal(e)
		}
	}
	var notices int
	if e = k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM provider_activity_notices n JOIN outbox_events o ON o.event_id=n.event_id
 WHERE o.event_type='artisan.service_warranty.changed.v1' AND o.payload->>'action'='escalate' AND n.recipient_id=$1`, owner).Scan(&notices); e != nil || notices != 1 {
		t.Fatal(e, notices)
	}
	if item := list(next, 1); item["state"] != "EXPIRED" || item["claim_eligible"] != false || len(item["claims"].([]any)) != 1 || item["claims"].([]any)[0].(map[string]any)["escalated_at"] == nil {
		t.Fatal(item)
	}
	change(1, "diagnose")
	change(2, "reject")
	action(next, 7, "appeal", map[string]any{"claim_id": claim, "claim_version": 3, "detail": "Please reinspect the pump"}, 200)
	change(4, "diagnose")
	change(5, "resolve")
	action(next, 7, "accept_claim", map[string]any{"claim_id": claim, "claim_version": 6, "detail": "Replacement accepted"}, 200)
	action(next, 7, "submit", submit, 409)
	r := k.Actor(owner, "GET", "/artisan/service-warranties", "", nil)
	if r.Status != 200 || r.Data()["items"].([]any)[0].(map[string]any)["recurrent"] != true {
		t.Fatal(string(r.Raw))
	}
	metrics := k.Actor(owner, "GET", "/quality/metrics", "", nil)
	if metrics.Status != 200 {
		t.Fatal(string(metrics.Raw))
	}
	quality := metrics.Data()["items"].([]any)[0].(map[string]any)
	if quality["warranty_escalations"] != float64(1) || quality["warranty"].(map[string]any)["recurrent"] != float64(1) {
		t.Fatal(quality)
	}
	var workspace ids.ID
	if e = k.RT.Pool.QueryRow(t.Context(), "SELECT workspace_id FROM artisan_service_warranties WHERE id=$1", id).Scan(&workspace); e != nil {
		t.Fatal(e)
	}
	dashboard := k.Actor(owner, "GET", "/artisan/analytics?workspace_id="+workspace.String(), "", nil)
	if dashboard.Status != 200 {
		t.Fatal(string(dashboard.Raw))
	}
	totals := dashboard.Data()["metrics"].(map[string]any)["quality"].(map[string]any)
	if totals["recurrent_warranties"] != 1.0 || totals["recurrent_product_reservations"] != 0.0 || totals["warranty_claims"] != 2.0 || totals["supplemental_claims"] != 2.0 || totals["escalated_claims"] != 1.0 || totals["revisited_claims"] != 1.0 || totals["appealed"] != 1.0 {
		t.Fatal("mismatched warranty totals", totals)
	}
	var residual int
	if e = k.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM provider_open_commitments WHERE kind IN ('SERVICE_WARRANTY','SERVICE_CLAIM')").Scan(&residual); e != nil || residual != 0 {
		t.Fatal(e, residual)
	}

	// Additional labour cover does not silently inherit transfer rights.
	offer = map[string]any{"scope": "WORKMANSHIP", "terms": "Labour only", "exclusions": "Parts and materials", "days": 90, "response_hours": 48}
	exec("UPDATE provider_role_grants SET state='SUSPENDED' WHERE role='ARTISAN'")
	issue(ids.New().String(), 409)
	exec("UPDATE provider_role_grants SET state='ACTIVE' WHERE role='ARTISAN'")
	id = issue(ids.New().String(), 200)["id"].(string)
	action(buyer, 1, "approve", nil, 200)
	action(buyer, 2, "transfer", transfer, 409)
	if item := list(buyer, 1); item["issuer"] != "Equipment Ltd" || item["scope"] != "WORKMANSHIP" || item["transferable"] != false {
		t.Fatal(item)
	}
}
