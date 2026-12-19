package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestDashboard(t *testing.T) { exerciseDashboard(t, nil) }

func exerciseDashboard(t *testing.T, advisor *testAdvisor) {
	ctx := t.Context()
	newApp := usecases.New
	if advisor != nil {
		newApp = func(rt *domainkit.Runtime) domainkit.App { return usecases.NewWithAdvisoryRanker(rt, advisor) }
	}
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, newApp)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	owner, employee, other := k.Account("company@example.test"), k.Account("member@example.test"), k.Account("other@example.test")
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id IS NOT NULL")
	session := ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
	roles := []string{"VENDOR", "ARTISAN"}
	draft := expect(k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "BUSINESS", "roles": roles}), 201)
	workspace := draft["workspace_id"].(string)

	legal, proof := ids.New(), ids.New()
	exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
	for _, name := range roles {
		role, c, v := ids.New(), ids.New(), ids.New()
		category := strings.ToLower(name) + "/test"
		exec("INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,$3,'ACTIVE')", role, workspace, name)
		exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,$4,$5,$6,$7,ARRAY[$8]::uuid[])`, c, workspace, draft["id"], name, category, owner, v, ids.New())
		exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '1 hour')`, c, legal, ids.New(), proof, v)
		exec("INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,$3,$4,'ACTIVE',$5)", role, workspace, name, category, c)
	}
	warehouse, elsewhere := ids.New(), ids.New()
	for _, id := range []ids.ID{warehouse, elsewhere} {
		exec("INSERT INTO vendor_warehouses(id,workspace_id,name,region,address) VALUES($1,$2,$3,'NG-LA','Test address')", id, workspace, id.String())
	}
	member := ids.New()
	exec(`INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,account_id,permissions,warehouse_id,state,notification_recipient,accepted_at)
 VALUES($1,$2,$3,'member@example.test',$4,ARRAY['VENDOR_REPORTS','VENDOR_WAREHOUSE'],$5,'ACTIVE',$6,now())`, member, workspace, owner, employee, warehouse, ids.New())
	for n, branch := range []ids.ID{warehouse, elsewhere} {
		register, shift, device := ids.New(), ids.New(), ids.New()
		exec("INSERT INTO vendor_pos_registers(id,warehouse_id,label,created_by) VALUES($1,$2,'Till 1',$3)", register, branch, owner)
		exec("INSERT INTO vendor_pos_shifts(id,register_id,cashier,device_id,opening_minor) VALUES($1,$2,$3,$4,0)", shift, register, []ids.ID{owner, employee}[n], device)
		exec(`INSERT INTO vendor_pos_receipts(id,shift_id,register_id,device_id,local_id,digest,number,mode,occurred_at,amount_minor,currency,lines,discount_minor)
 VALUES($1,$2,$3,$4,$5,'d',1,'CASH',now(),$6,'NGN','[]',0)`, ids.New(), shift, register, device, ids.New(), (n+1)*100)
	}
	url := "?workspace_id=" + workspace
	get := func(actor ids.ID, path string) domaintest.Response { return k.Actor(actor, "GET", path, "", nil) }
	set := func(name string) domaintest.Response {
		return k.Actor(owner, "PUT", "/dashboard/preferences", ids.New().String(), map[string]any{"workspace_id": workspace, "view": name})
	}
	financial := func(v map[string]any) map[string]any {
		return v["metrics"].(map[string]any)["financial"].(map[string]any)
	}
	expect(get(other, "/dashboard"+url), 403)
	expect(get(employee, "/combined/analytics"+url), 403)
	expect(get(employee, "/artisan/analytics"+url), 403)
	expect(get(employee, "/vendor/analytics"+url+"&warehouse_id="+elsewhere.String()), 403)
	expect(get(owner, "/dashboard"+url+"&currency=USD"), 400)
	expect(get(owner, "/dashboard"+url+"&category_key=unknown"), 403)
	expect(get(owner, "/dashboard"+url+"&from=not-a-date"), 400)
	own := expect(get(owner, "/combined/analytics"+url), 200)
	if a := financial(own); a["cash_minor"] != 300.0 || a["verified_minor"] != 0.0 || a["net_minor"] != nil || len(own["allowed_views"].([]any)) != 3 {
		t.Fatal(own)
	}
	limited := expect(get(employee, "/dashboard"+url), 200)
	if a := financial(limited); a["cash_minor"] != 100.0 || limited["view"] != "VENDOR" {
		t.Fatal(limited)
	}
	expect(set("ARTISAN"), 200)
	if v := expect(get(owner, "/dashboard"+url), 200); v["view"] != "ARTISAN" || financial(v)["cash_minor"] != 0.0 {
		t.Fatal(v)
	}
	exec("UPDATE provider_role_grants SET state='PAUSED' WHERE workspace_id=$1 AND role='ARTISAN'", workspace)
	expect(set("ALL"), 403)
	expect(get(owner, "/combined/alerts"+url), 403)
	expect(get(owner, "/dashboard"+url+"&view=ARTISAN"), 403)
	if v := expect(get(owner, "/dashboard"+url), 200); v["view"] != "VENDOR" {
		t.Fatal(v)
	}
	filter := map[string]any{"workspace_id": workspace, "view": "VENDOR"}
	recommendation := expect(k.Actor(owner, "POST", "/analytics/recommendations", ids.New().String(), filter), 200)
	if recommendation["engine"] != "DETERMINISTIC" || recommendation["advisory_only"] != true || len(recommendation["items"].([]any)) == 0 {
		t.Fatal(recommendation)
	}
	exerciseRanking(t, k, owner, employee, workspace, recommendation, advisor)
	staffKey := ids.New().String()
	staffRequest := func() domaintest.Response {
		return k.Actor(employee, "POST", "/analytics/recommendations", staffKey, filter)
	}
	before := expect(staffRequest(), 200)
	exec("UPDATE provider_staff SET warehouse_id=$2 WHERE id=$1", member, elsewhere)
	if after := expect(staffRequest(), 200); after["id"] == before["id"] {
		t.Fatal("replayed a previous warehouse's advisory receipt")
	}
	exec("UPDATE provider_staff SET warehouse_id=$2 WHERE id=$1", member, warehouse)
	expect(k.Actor(owner, "POST", "/reports/exports", ids.New().String(), filter), 403)
	export := expect(k.ActorSession(owner, session, "POST", "/reports/exports", ids.New().String(), filter), 201)["id"].(string)
	download := func() domaintest.Response {
		return k.ActorSession(owner, session, "GET", "/reports/exports/"+export, "", nil)
	}
	if d := expect(download(), 200); d["state"] != "PENDING" {
		t.Fatal(d)
	}
	for range 2 {
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	if d := expect(download(), 200); financial(d)["cash_minor"] != 300.0 {
		t.Fatal(d)
	}
	var ready int
	if e := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM outbox_events WHERE event_type IN ('artisan.report.ready.v1','artisan.metric_projection.updated.v1')").Scan(&ready); e != nil || ready != 2 {
		t.Fatal(ready, e)
	}
	if advisor == nil {
		// A new POS receipt should invalidate the previously built dashboard
		// immediately. Multiple new events coalesce and the export stays frozen.
		var register, shift, device ids.ID
		if e := k.RT.Pool.QueryRow(ctx, "SELECT register_id,id,device_id FROM vendor_pos_shifts WHERE cashier=$1", owner).Scan(&register, &shift, &device); e != nil {
			t.Fatal(e)
		}
		receipt := ids.New()
		exec(`INSERT INTO vendor_pos_receipts(id,shift_id,register_id,device_id,local_id,digest,number,mode,occurred_at,amount_minor,currency,lines,discount_minor)
 VALUES($1,$2,$3,$4,$5,'d',2,'CASH',now(),400,'NGN','[]',0)`, receipt, shift, register, device, ids.New())
		emitReceipt := func(aggregate ids.ID) {
			exec(`INSERT INTO outbox_events(event_id,event_type,producer,aggregate_id,aggregate_type,payload,subject,occurred_at)
 VALUES($1,'artisan.pos.receipt_changed.v1','artisan-service',$2,'pos_receipt',$3,'realestate.artisan.pos.receipt_changed.v1',now())`, ids.New(), aggregate, map[string]any{"id": aggregate, "state": "RECORDED"})
		}
		emitReceipt(ids.New())
		emitReceipt(receipt)
		emitReceipt(receipt)
		assertProjection := func(version, cash, pending int) {
			t.Helper()
			var ok bool
			if err := k.RT.Pool.QueryRow(ctx, `SELECT revision=$2 AND next_build>now() AND (snapshot#>>'{metrics,financial,cash_minor}')::bigint=$3
 AND (SELECT count(*) FROM provider_metric_invalidations WHERE workspace_id=$1)=$4 FROM provider_metric_projections WHERE workspace_id=$1`, workspace, version, cash, pending).Scan(&ok); err != nil || !ok {
				t.Fatalf("expected revision %d with cash %d and %d pending: %v", version, cash, pending, err)
			}
		}
		assertProjection(1, 300, 2)
		for range 2 {
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
		}
		assertProjection(2, 700, 0)
		if financial(expect(download(), 200))["cash_minor"] != 300.0 {
			t.Fatal("old export mutated")
		}
	}
	exec("UPDATE provider_report_requests SET valid_until=now() WHERE id=$1", export)
	expect(download(), 404)
	exec("UPDATE provider_staff SET state='REVOKED' WHERE id=$1", member)
	expect(get(employee, "/dashboard"+url), 403)
}

func assertCountedInventory(t *testing.T, k *domaintest.Kit, owner, workspace, warehouse, sku ids.ID) {
	t.Helper()
	read := func(branch ids.ID) map[string]any {
		t.Helper()
		d := k.Actor(owner, "GET", "/dashboard?workspace_id="+workspace.String()+"&view=VENDOR&warehouse_id="+branch.String(), "", nil)
		if d.Status != 200 {
			t.Fatal(string(d.Raw))
		}
		return d.Data()["metrics"].(map[string]any)["vendor"].(map[string]any)["inventory"].([]any)[0].(map[string]any)
	}
	// 103 old unpriced units, one serial and seven left after the count.
	// The customer, project and consigned lots are held for third parties.
	unpriced := read(warehouse)
	if unpriced["closing"] != 111.0 || unpriced["on_hand"] != 111.0 || unpriced["sold"] != 0.0 || unpriced["unpriced_lots"] != 3.0 || unpriced["on_hand_value_minor"] != nil {
		t.Fatal("adjustment counted as sale, foreign stock or missing price ignored", unpriced)
	}
	branch := ids.New()
	if _, e := k.RT.Pool.Exec(t.Context(), "INSERT INTO vendor_warehouses(id,workspace_id,name,region,address) VALUES($1,$2,'North depot','NG-LA','Branch')", branch, workspace); e != nil {
		t.Fatal(e)
	}
	lot := k.Actor(owner, "POST", "/vendor/inventory/receive", ids.New().String(), map[string]any{"sku_id": sku, "warehouse_id": branch, "batch": "Costed", "qty": "3", "unit": "BAG", "owner_ref": "VENDOR", "unit_cost_minor": 540, "cost_currency": "NGN"})
	if lot.Status != 201 {
		t.Fatal(string(lot.Raw))
	}
	priced := read(branch)
	if priced["closing"] != 3.0 || priced["on_hand_value_minor"] != 1620.0 || priced["unpriced_lots"] != 0.0 {
		t.Fatal("incorrect cost basis", priced)
	}
}
