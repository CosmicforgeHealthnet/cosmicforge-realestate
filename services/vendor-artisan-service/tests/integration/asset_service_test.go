package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestAssignedAssetHistoryAndMaintenance(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	actor, outsider := k.Account("assigned@asset.test"), k.Account("other@asset.test")
	for _, source := range []string{"OWNER", "BUSINESS", "PREVENTIVE"} {
		owner := source == "OWNER"
		job, request, work, asset, org := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
		now := time.Now().UTC()
		due := now.AddDate(0, 6, 0)
		report := domainkit.AssetServiceReport{AssetID: asset, Version: 4, Fault: "Overheating", Service: "Replaced one filter", Checklist: "Pressure and thermal cutoff tested", Part: "Filter", Serial: "FX1938", NextDue: &due}
		out := domainkit.AssetHistory{JobID: job, RequestID: request, Version: 4, AssetID: asset, State: "COMPLETED", Name: "Generator", Serial: "GX854"}
		var err error
		if source == "PREVENTIVE" {
			out.Plan = &domainkit.PreventivePlan{ID: ids.New(), Version: 2, Kind: "SERVICE", State: "ACTIVE", DueOn: now.Format(time.DateOnly), NextDueOn: now.AddDate(0, 0, 30).Format(time.DateOnly)}
		}
		if owner {
			_, err = k.RT.Pool.Exec(t.Context(), `INSERT INTO owner_work_requests(id,owner_request_id,property_id,category,priority,title,status,job_id,provider_ref,owner_version)
 VALUES($1,$2,$3,'ELECTRICAL','HIGH','Heating','COMPLETED',$4,$5,4)`, work, request, ids.New(), job, actor)
			out.State = "ACCEPTED"
		} else {
			_, err = k.RT.Pool.Exec(t.Context(), `INSERT INTO work_requests(id,business_assignment_id,organisation_id,property_id,work_order_id,artisan_account_id,kind,title,state)
 VALUES($1,$2,$3,$4,$5,$6,'STANDARD','Heating','COMPLETED')`, work, job, org, ids.New(), request, actor)
		}
		if err != nil {
			t.Fatal(err)
		}
		respond := func(c domaintest.Call) (int, any) {
			if owner {
				if c.Actor != actor || c.Path != domainkit.OwnerPrefix+"/maintenance-jobs/"+job.String()+"/asset-service" {
					t.Errorf("wrong owner actor %+v", c)
				}
			} else if c.Org != org || c.Query != "account_id="+actor.String() || c.Path != domainkit.BusinessPrefix+"/provider-assignments/"+job.String()+"/asset-service" {
				t.Errorf("wrong business actor %+v", c)
			}
			d := out
			if c.Method == "POST" {
				if c.Key == "" || c.Body["part_serial"] != "FX1938" {
					t.Errorf("wrong request %+v", c)
				}
				d.RecordDigest = report.Digest()
			}
			return 200, d
		}
		if owner {
			k.Owner.Reply = respond
		} else {
			k.Business.Reply = respond
		}
		path := "/artisan/assets/" + work.String() + "/service-history"
		if r := k.Actor(outsider, "GET", path, "", nil); r.Status != 404 {
			t.Fatal("unassigned access", r.Status)
		}
		if r := k.Actor(actor, "GET", path, "", nil); r.Status != 200 || r.Data()["serial"] != "GX854" {
			t.Fatal("readback", string(r.Raw))
		}
		if out.Plan != nil {
			out.Plan.NextDueOn = out.Plan.DueOn
			if r := k.Actor(actor, "GET", path, "", nil); r.Status != 409 {
				t.Fatal("invalid source schedule", string(r.Raw))
			}
			out.Plan.NextDueOn = now.AddDate(0, 0, 30).Format(time.DateOnly)
		}
		path = "/artisan/jobs/" + work.String() + "/asset-record"
		if r := k.Actor(outsider, "POST", path, ids.New().String(), report); r.Status != 404 {
			t.Fatal("unassigned report", r.Status)
		}
		wrong := report
		wrong.Fault = "Changed"
		if r := k.Actor(actor, "POST", path, ids.New().String(), wrong); r.Status != 409 {
			t.Fatal("substituted receipt", string(r.Raw))
		}
		for range 2 {
			if r := k.Actor(actor, "POST", path, ids.New().String(), report); r.Status != 200 {
				t.Fatal("report", string(r.Raw))
			}
		}
		var scheduled bool
		if e := k.RT.Pool.QueryRow(t.Context(), "SELECT next_due IS NOT NULL FROM artisan_asset_service_refs WHERE id=$1", work).Scan(&scheduled); e != nil || scheduled != (out.Plan == nil) {
			t.Fatal("duplicate reminder authority", e)
		}
	}
	if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE artisan_asset_service_refs SET next_due=now()-interval '1 minute' WHERE next_due IS NOT NULL"); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := k.App.Sweep(t.Context()); e != nil {
			t.Fatal(e)
		}
	}
	if events := outbox(t, k, "artisan.asset.serviced.v1"); len(events) != 5 || events[4]["state"] != "DUE" {
		t.Fatal(events)
	}
}

func TestTimelyWorkmanshipClaim(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	seed, e := catalogue.Open()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = seed.Apply(t.Context(), k.RT.Pool); e != nil {
		t.Fatal(e)
	}
	buyer, warranty := ids.New(), ids.New()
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
	exec("UPDATE artisan_service_bookings SET visit_state='COMPLETED' WHERE id=$1", booking)
	exec(`INSERT INTO artisan_workmanship_warranties(id,booking_id,issuer,terms,starts_at,ends_at,state) VALUES($1,$2,'Maintenance','Labour only',now()-interval '1 day',now()+interval '1 day','ACTIVE')`, warranty, booking)
	action := map[string]any{"buyer_ref": buyer, "action": "submit", "detail": "Fault has returned", "warranty_id": warranty}
	submit := func(status int) map[string]any {
		t.Helper()
		r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+booking.String()+"/claims", ids.New().String(), action)
		if r.Status != status {
			t.Fatal(r.Status, string(r.Raw))
		}
		return r.Data()
	}
	id := submit(200)["id"].(string)
	submit(409)
	exec("UPDATE artisan_workmanship_warranties SET ends_at=now()-interval '1 minute' WHERE id=$1", warranty)
	if e = k.App.Sweep(t.Context()); e != nil {
		t.Fatal(e)
	}
	change := func(version int, act string, want int) {
		t.Helper()
		r := k.Actor(owner, "POST", "/artisan/claims/"+id+"/"+act, ids.New().String(), map[string]any{"version": version, "detail": "Inspected the original work", "remedy": "REWORK"})
		if r.Status != want {
			t.Fatal(string(r.Raw))
		}
	}
	change(1, "diagnose", 200)
	change(2, "reject", 200)
	action["action"], action["version"], action["claim_id"] = "appeal", 3, id
	submit(200)
	change(4, "diagnose", 200)
	visit := map[string]any{"version": 5, "detail": "Confirmed replacement on site", "media_id": ids.New(), "occurred_at": time.Now().UTC()}
	path := "/artisan/claims/" + id + "/revisit"
	if r := k.Actor(owner, "POST", path, ids.New().String(), visit); r.Status != 200 {
		t.Fatal(string(r.Raw))
	}
	visit["version"] = 6
	visit["occurred_at"] = time.Now().UTC()
	if r := k.Actor(owner, "POST", path, ids.New().String(), visit); r.Status != 409 {
		t.Fatal(string(r.Raw))
	}
	change(6, "resolve", 200)
	action["action"], action["version"] = "accept", 7
	submit(200)
	list := k.Actor(owner, "GET", "/artisan/warranties", "", nil)
	if list.Status != 200 || len(list.Items()) != 1 {
		t.Fatal(string(list.Raw))
	}
	w := list.Items()[0].(map[string]any)
	if w["state"] != "EXPIRED" || w["claims"].([]any)[0].(map[string]any)["state"] != "ACCEPTED" {
		t.Fatal(w)
	}
}
