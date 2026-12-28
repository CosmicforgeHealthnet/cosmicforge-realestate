package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestCompanyStaffAccess(t *testing.T) {
	ctx := t.Context()
	var attempts atomic.Int32
	var firstKey atomic.Value
	scopedNotice := captureScopedNotice(t, "company@example.test", "ACCOUNT", "artisan.provider_staff", "artisan.provider_renewal")
	notify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if scopedNotice(w, r) {
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		key := r.Header.Get("Idempotency-Key")
		destination, _ := body["destinations"].(map[string]any)
		if key == "" || key != body["caller_reference"] || r.Header.Get("Authorization") == "" ||
			body["template_key"] != "artisan.staff_invitation" || destination["email"] != "member@example.test" {
			t.Error("unexpected invitation routing")
		}
		if attempts.Add(1) == 1 {
			firstKey.Store(key)
			w.WriteHeader(503)
			return
		}
		if firstKey.Load() != key {
			t.Error("changed invitation retry key")
		}
		body["notification_id"] = ids.New()
		body["deliveries"] = []any{map[string]string{"status": "QUEUED"}}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": body})
	}))
	defer notify.Close()
	t.Setenv("NOTIFICATION_SERVICE_URL", notify.URL)
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Loader = config.New()
		return usecases.NewWithVerification(rt, nil)
	})
	sweep := func() {
		t.Helper()
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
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
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id<>$1", employee)
	session := ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now()-interval '11 minutes')", session, owner)
	roles := []string{"VENDOR", "ARTISAN"}
	draft := expect(k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "BUSINESS", "roles": roles}), 201)
	workspace := draft["workspace_id"].(string)
	base := "/workspaces/" + workspace
	legal, proof := ids.New(), ids.New()
	exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
	for _, name := range roles {
		role, c, v := ids.New(), ids.New(), ids.New()
		category := strings.ToLower(name) + "/test"
		if name == "VENDOR" {
			category = "vendor/building-materials-construction-supplies/cement-concrete-aggregates"
		}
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
	exec("INSERT INTO vendor_pickup_windows(id,warehouse_id,public_point,starts_at,ends_at,capacity,created_by) VALUES($1,$2,'Counter',now(),now()+interval '1 day',3,$3)", ids.New(), elsewhere, owner)
	manage := func(path string, body any) domaintest.Response {
		return k.ActorSession(owner, session, "POST", path, ids.New().String(), body)
	}
	invite := map[string]any{"email": "Member@Example.test", "permissions": []string{"VENDOR_CASHIER"}}
	send := func() domaintest.Response { return manage(base+"/invitations", invite) }
	expect(send(), 403)
	exec("UPDATE auth_sessions SET provider_step_up_at=now() WHERE id=$1", session)
	expect(send(), 409)
	invite["warehouse_id"] = ids.New()
	expect(send(), 409)
	invite["warehouse_id"] = warehouse
	invitation := expect(send(), 201)
	for _, id := range []ids.ID{warehouse, elsewhere} {
		expect(manage("/vendor/warehouses/"+id.String()+"/close", map[string]any{"version": 1, "reason": "Outstanding staff or pickup window"}), 409)
	}
	if invitation["warehouse_name"] != warehouse.String() {
		t.Fatal("missing warehouse scope")
	}
	expect(send(), 409)
	id := invitation["id"].(string)
	for range 3 {
		exec("UPDATE provider_staff SET notify_after=now() WHERE id=$1", id)
		sweep()
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected one retry and no duplicate, got %d calls", attempts.Load())
	}
	// Both category reviews expire in one hour. Repeated invitation sweeps
	// must deliver exactly one reminder for each review to the owner.
	var renewals bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*)=2 AND count(DISTINCT g.role)=2 AND
 bool_and(n.recipient_id=$1 AND n.workspace_id=$2 AND n.renewal_kind='ELIGIBILITY' AND
 n.category='ACCOUNT' AND n.state='SENT' AND n.attempts=1 AND n.notification_id IS NOT NULL)
 FROM provider_activity_notices n LEFT JOIN provider_category_grants g ON g.category_case_id=n.renewal_id
 WHERE n.template_key='artisan.provider_renewal'`, owner, workspace).Scan(&renewals); err != nil || !renewals {
		t.Fatal("missing, misdirected or duplicated eligibility reminders", err)
	}
	path := "/memberships/" + id
	accept := "/invitations/" + id + "/accept"
	version := map[string]int{"version": 1}
	// An account from before sign-in codes has no confirmed address.
	exec("UPDATE domain_accounts SET email_verified_at=NULL WHERE id=$1", employee)
	expect(k.Actor(employee, "POST", accept, ids.New().String(), version), 404)
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", employee)
	expect(k.Actor(other, "POST", accept, ids.New().String(), version), 404)
	expect(k.Actor(employee, "POST", accept, ids.New().String(), map[string]int{"version": 2}), 409)
	exec("UPDATE provider_role_grants SET state='PAUSED' WHERE role='VENDOR'")
	expect(k.Actor(employee, "POST", accept, ids.New().String(), version), 409)
	exec("UPDATE provider_role_grants SET state='ACTIVE' WHERE role='VENDOR'")
	key := ids.New().String()
	for range 2 {
		expect(k.Actor(employee, "POST", accept, key, version), 200)
	}
	expect(k.Actor(employee, "POST", accept, ids.New().String(), version), 404)
	get := func(route string) domaintest.Response { return k.Actor(employee, "GET", route, "", nil) }
	expect(get(base+"/memberships"), 404)
	expect(k.Actor(other, "GET", path+"?view=VENDOR", "", nil), 404)
	expect(get(path+"?view=ALL"), 403)
	expect(get(path+"?view=ARTISAN"), 403)
	counts := expect(get(path+"?view=VENDOR"), 200)["counts"].(map[string]any)
	if len(counts) != 1 || counts["upcoming_pickup_windows"] != float64(0) {
		t.Fatalf("cashier scope leaked: %v", counts)
	}
	expect(k.Actor(employee, "POST", "/vendor/warehouses", ids.New().String(), map[string]any{"workspace_id": workspace, "name": "New", "region": "NG-LA", "address": "Another address"}), 403)
	branch := map[string]any{"label": "Central", "region": "NG-LA"}
	expect(k.Actor(owner, "POST", base+"/branches", ids.New().String(), branch), 403)
	expect(k.Actor(employee, "POST", base+"/branches", ids.New().String(), branch), 404)
	main := expect(manage(base+"/branches", branch), 201)["id"].(string)
	branch["label"] = "central"
	expect(manage(base+"/branches", branch), 409)
	branch["region"] = "NG-FC"
	branch["label"] = "Capital"
	elsewhereBranch := expect(manage(base+"/branches", branch), 201)["id"].(string)
	makeUnit := func(group, parent, name string, want int) map[string]any {
		t.Helper()
		return expect(manage(base+"/"+group, map[string]any{"label": name, "parent_id": parent}), want)
	}
	makeUnit("teams", main, "Billing", 409)
	makeUnit("departments", ids.New().String(), "Sales", 404)
	dep := makeUnit("departments", main, "Sales", 201)["id"].(string)
	east := makeUnit("teams", dep, "East", 201)["id"].(string)
	west := makeUnit("teams", dep, "West", 201)["id"].(string)
	wrong := makeUnit("teams", makeUnit("departments", elsewhereBranch, "Sales", 201)["id"].(string), "East", 201)["id"].(string)
	retire := func(ref string, v int, want int) {
		t.Helper()
		expect(manage("/staff-units/"+ref+"/retire", map[string]any{"version": v}), want)
	}
	rename := map[string]any{"version": 1, "label": "East counter"}
	expect(k.ActorSession(owner, session, "PATCH", "/staff-units/"+east, ids.New().String(), rename), 200)
	expect(k.ActorSession(owner, session, "PATCH", "/staff-units/"+east, ids.New().String(), rename), 409)
	retire(main, 1, 409)
	retire(dep, 1, 409)
	place := func(team string, version int, key string, want int) {
		t.Helper()
		expect(k.ActorSession(owner, session, "PUT", path+"/team", key, map[string]any{"membership_version": 2, "placement_version": version, "team_id": team}), want)
	}
	place(wrong, 0, ids.New().String(), 409)
	placementKey := ids.New().String()
	place(east, 0, placementKey, 200)
	place(east, 0, placementKey, 200)
	place(west, 0, ids.New().String(), 409)
	retire(east, 2, 409)
	place(west, 1, ids.New().String(), 200)
	retire(east, 2, 200)
	expect(get(base+"/employees"), 404)
	roster := k.Actor(owner, "GET", base+"/employees", "", nil)
	expect(roster, 200)
	if len(roster.Items()) != 1 {
		t.Fatal("roster size")
	}
	person := roster.Items()[0].(map[string]any)
	if person["membership_id"] != id || person["branch_id"] != main || person["department_id"] != dep || person["team_id"] != west || person["placement_version"] != float64(2) {
		t.Fatal("placement scope")
	}
	expect(get(path+"?view=ARTISAN"), 403)
	expect(manage(path+"/revoke", version), 409)
	expect(manage(path+"/revoke", map[string]any{"version": 2, "reason": "Staff departed"}), 200)
	expect(get(path+"?view=VENDOR"), 404)
	place(west, 2, ids.New().String(), 404)
	if len(k.Actor(owner, "GET", base+"/employees", "", nil).Items()) != 0 {
		t.Fatal("departed employee still visible")
	}
	retire(west, 1, 200)
	retire(dep, 1, 200)
	retire(main, 1, 200)
	var ended int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM provider_staff_placements WHERE membership_id=$1 AND ended_at IS NOT NULL`, id).Scan(&ended); err != nil || ended != 2 {
		t.Fatal("incomplete placement history", err)
	}
	var audits, events, leaked int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM audit_events WHERE target_id=$1 AND target_type='staff_membership'),
		count(*),count(*) FILTER(WHERE payload::text LIKE '%@%' OR payload ? 'permissions')
		FROM outbox_events WHERE aggregate_id=$1 AND event_type='artisan.membership.changed.v1'`, id).Scan(&audits, &events, &leaked); err != nil || audits != 3 || events != 3 || leaked != 0 {
		t.Fatalf("audit %d, events %d, private fields %d, error %v", audits, events, leaked, err)
	}
	if len(get("/memberships").Items()) != 0 {
		t.Fatal("revoked membership visible")
	}
	delete(invite, "warehouse_id")
	invite["permissions"] = []string{"COMBINED_REPORTS"}
	expect(send(), 409)
	rolesPath := base + "/staff-roles"
	reports := map[string]any{"label": "Dual role analyst", "permissions": []string{"VENDOR_REPORTS", "ARTISAN_REPORTS", "COMBINED_REPORTS"}}
	expect(k.Actor(owner, "POST", rolesPath, ids.New().String(), reports), 403)
	expect(k.Actor(employee, "GET", rolesPath, "", nil), 404)
	expect(manage(rolesPath, map[string]any{"label": "Payment signer", "permissions": []string{"PAYOUT"}}), 409)
	template := expect(manage(rolesPath, reports), 201)["id"].(string)
	expect(manage(rolesPath, reports), 409)
	templates := expect(k.Actor(owner, "GET", rolesPath, "", nil), 200)
	if len(templates["items"].([]any)) != 1 {
		t.Fatal("role template not listed")
	}
	invite["template_id"] = template
	expect(send(), 409) // templates cannot be combined with inline permissions
	delete(invite, "permissions")
	invite["warehouse_id"] = warehouse
	expect(send(), 409)
	delete(invite, "warehouse_id")
	id = expect(send(), 201)["id"].(string)
	invite["email"] = "other@example.test"
	pending := expect(send(), 201)["id"].(string)
	expect(k.Actor(employee, "POST", "/invitations/"+id+"/accept", ids.New().String(), version), 200)
	path = "/memberships/" + id
	counts = expect(get(path+"?view=ALL"), 200)["counts"].(map[string]any)
	if len(counts) != 2 || counts["orders_awaiting_seller"] == nil || counts["open_requests"] == nil {
		t.Fatalf("combined scope: %v", counts)
	}
	expect(manage("/staff-roles/"+template+"/retire", nil), 200)
	expect(k.Actor(other, "POST", "/invitations/"+pending+"/accept", ids.New().String(), version), 409)
	expect(manage("/memberships/"+pending+"/revoke", map[string]any{"version": 1, "reason": "Role retired"}), 200)
	expect(send(), 409)
	expect(get(path+"?view=ALL"), 200)
	delete(invite, "template_id")
	exec("UPDATE provider_role_grants SET state='PAUSED' WHERE role='ARTISAN'")
	expect(get(path+"?view=ALL"), 409)
	expect(get(path+"?view=VENDOR"), 200)
	invite["email"] = "other@example.test"
	invite["permissions"] = []string{"VENDOR_REPORTS"}
	id = expect(send(), 201)["id"].(string)
	expect(k.Actor(other, "POST", "/invitations/"+id+"/decline", ids.New().String(), version), 200)
	id = expect(send(), 201)["id"].(string)
	exec("UPDATE provider_staff SET expires_at=now() WHERE id=$1", id)
	expect(k.Actor(other, "POST", "/invitations/"+id+"/accept", ids.New().String(), version), 404)
	sweep()
	if attempts.Load() != 2 {
		t.Fatal("worker tried to notify an ended invitation")
	}
	var state string
	if err := k.RT.Pool.QueryRow(ctx, "SELECT state FROM provider_staff WHERE id=$1", id).Scan(&state); err != nil || state != "EXPIRED" {
		t.Fatalf("expiry %v %v", state, err)
	}
	id = expect(send(), 201)["id"].(string)
	results := make(chan domaintest.Response, 2)
	for _, action := range []string{"accept", "decline"} {
		go func() {
			results <- k.Actor(other, "POST", "/invitations/"+id+"/"+action, ids.New().String(), version)
		}()
	}
	first, second := <-results, <-results
	if first.Status == 404 {
		first, second = second, first
	}
	expect(first, 200)
	expect(second, 404)

	// A full page of history must not make an older membership unreachable.
	for range 50 {
		exec(`INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,permissions,notification_recipient,state,ended_at)
		 VALUES ($1,$2,$3,'expired@example.test',ARRAY['VENDOR_REPORTS'],$4,'EXPIRED',now())`, ids.New(), workspace, owner, ids.New())
	}
	page := expect(k.Actor(owner, "GET", base+"/memberships", "", nil), 200)
	if len(page["items"].([]any)) != 50 || page["next_before"] == nil {
		t.Fatalf("bad page size or missing cursor")
	}
	next := base + "/memberships?before=" + page["next_before"].(string)
	expect(get(next), 404)
	older := k.Actor(owner, "GET", next, "", nil)
	if expect(older, 200)["next_before"] != nil || !strings.Contains(string(older.Raw), invitation["id"].(string)) {
		t.Fatal("lost original invitation on next page")
	}
	expect(get("/memberships?before=invalid"), 400)
	t.Run("IndependentWarehouseReviewer", func(t *testing.T) {
		expect := func(r domaintest.Response, want int) map[string]any {
			t.Helper()
			if r.Status != want {
				t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
			}
			if want >= 400 {
				return nil
			}
			return r.Data()
		}
		type obj = map[string]any
		addMember := func(email string) (ids.ID, string, ids.ID) {
			user := k.Account(email)
			exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", user)
			login := ids.New()
			exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", login, user)
			grant := expect(manage(base+"/invitations", obj{"email": email, "permissions": []string{"VENDOR_WAREHOUSE", "VENDOR_REPORTS"}, "warehouse_id": warehouse}), 201)["id"].(string)
			expect(k.Actor(user, "POST", "/invitations/"+grant+"/accept", ids.New().String(), version), 200)
			return user, grant, login
		}
		maker, makerID, makerLogin := addMember("maker@example.test")
		checker, checkerID, checkerLogin := addMember("checker@example.test")
		nextChecker, nextID, nextLogin := addMember("reviewer@example.test")
		product, variant, lot := ids.New(), ids.New(), ids.New()
		exec(`WITH p AS (INSERT INTO vendor_products(id,workspace_id,category_type_id,state,version)
 VALUES($1,$2,'0b274e69-abc0-55ce-bb9f-bb9fee0863bf','DRAFT',1) RETURNING *)
 INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by) SELECT id,1,1,'{}',jsonb_build_object('currency','NGN','attributes',jsonb_build_object('unit_of_sale','BAG'),'variants',jsonb_build_array(jsonb_build_object('id',$4::uuid))),$3 FROM p`, product, workspace, owner, variant)
		exec("INSERT INTO vendor_product_skus(workspace_id,product_id,sku,variant_id) VALUES($1,$2,'COUNT-BAG',$3)", workspace, product, variant)
		exec("INSERT INTO vendor_stock_lots(id,workspace_id,warehouse_id,sku_id,batch,unit,owner_ref,on_hand) VALUES($1,$2,$3,$4,'LOT','BAG','VENDOR',5)", lot, workspace, warehouse, variant)
		// Retiring a role closes its pending invitations. A new role with the
		// same label has its own ID and cannot extend an existing membership.
		replacement := expect(manage(rolesPath, obj{"label": "Dual role analyst", "permissions": []string{"VENDOR_PRICING"}}), 201)["id"].(string)
		if replacement == template {
			t.Fatal("reused role identity")
		}
		createPricingUser := func(email string, data obj) (ids.ID, string, ids.ID) {
			user := k.Account(email)
			exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", user)
			login := ids.New()
			exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", login, user)
			data["email"] = email
			grant := expect(manage(base+"/invitations", data), 201)["id"].(string)
			expect(k.Actor(user, "POST", "/invitations/"+grant+"/accept", ids.New().String(), version), 200)
			return user, grant, login
		}
		exec("UPDATE provider_role_grants SET state='ACTIVE' WHERE role='ARTISAN'")
		field, _, fieldLogin := createPricingUser("lead@example.test", obj{"permissions": []string{"ARTISAN_FIELD", "ARTISAN_REPORTS"}})
		seller, pricingID, pricingLogin := createPricingUser("rates@example.test", obj{"template_id": replacement})
		price := func(user, login ids.ID, expected, want int) {
			data := obj{"sku_id": variant, "product_version": 1, "expected_version": expected, "mode": "ALL_UNITS", "tiers": []obj{{"unit_price_minor": 2000}}}
			expect(k.ActorSession(user, login, "POST", "/vendor/products/"+product.String()+"/prices", ids.New().String(), data), want)
		}
		price(field, fieldLogin, 0, 404)
		price(maker, makerLogin, 0, 404)
		price(employee, pricingLogin, 0, 401)
		oldLogin := ids.New()
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", oldLogin, employee)
		price(employee, oldLogin, 0, 404)
		exec("UPDATE auth_sessions SET provider_step_up_at=NULL WHERE id=$1", pricingLogin)
		price(seller, pricingLogin, 0, 403)
		exec("UPDATE auth_sessions SET provider_step_up_at=now() WHERE id=$1", pricingLogin)
		price(seller, pricingLogin, 0, 201)
		price(seller, pricingLogin, 0, 409)
		exec("UPDATE provider_category_grants SET state='PAUSED' WHERE role='VENDOR'")
		price(seller, pricingLogin, 1, 404)
		exec("UPDATE provider_category_grants SET state='ACTIVE' WHERE role='VENDOR'")
		expect(manage("/memberships/"+pricingID+"/revoke", obj{"version": 2, "reason": "Price authority ended"}), 200)
		price(seller, pricingLogin, 1, 404)
		const stock = "/vendor/inventory/"
		const checks = stock + "counterchecks"
		rules := base + "/approval-rules"
		set := obj{"action": "REQUIRE", "warehouse_id": elsewhere, "membership_id": makerID, "expected_version": 0, "reason": "Independent loss review"}
		expect(k.Actor(owner, "POST", rules, ids.New().String(), set), 403)
		expect(manage(rules, set), 409)
		set["warehouse_id"] = warehouse
		rule := expect(manage(rules, set), 201)["id"]
		expect(manage(rules, set), 409)
		expect(get(rules), 404)
		c := expect(k.Actor(maker, "POST", stock+"counts", ids.New().String(), obj{"version": 1, "lot_id": lot, "unit": "BAG", "qty": "4", "reason": "Broken seal"}), 201)["id"]
		verify := obj{"count_id": c, "rule_id": rule, "reason": "Recounted the physical stock"}
		check := func(user, login ids.ID, want int) {
			t.Helper()
			expect(k.ActorSession(user, login, "POST", checks, ids.New().String(), verify), want)
		}
		approve := func(want int) {
			t.Helper()
			expect(manage(stock+"adjust", obj{"count_id": c, "decision": "APPROVE", "reason": "Reviewed loss"}), want)
		}
		check(maker, makerLogin, 409)
		approve(409)
		set["membership_id"], set["expected_version"] = checkerID, 1
		verify["rule_id"] = expect(manage(rules, set), 201)["id"]
		queue := func(user ids.ID) int {
			r := k.Actor(user, "GET", checks, "", nil)
			expect(r, 200)
			return len(r.Items())
		}
		if queue(checker) != 1 || queue(nextChecker) != 0 || queue(maker) != 0 {
			t.Fatal("reviewer queue escaped its scope")
		}
		expect(k.Actor(checker, "POST", checks, ids.New().String(), verify), 403)
		check(nextChecker, nextLogin, 409)
		check(checker, checkerLogin, 201)
		const assets = "/employees/custody"
		const exits = "/employees/handovers"
		issue := func(member, kind string, ref ids.ID, want int) string {
			t.Helper()
			r := manage("/employees/"+member+"/custody", obj{"membership_version": 2, "asset_kind": kind, "asset_id": ref})
			if r.Status != want {
				t.Fatalf("expected %d got %d: %s", want, r.Status, r.Raw)
			}
			if want != 201 {
				return ""
			}
			return r.Data()["id"].(string)
		}
		issue(checkerID, "STOCK_LOT", ids.New(), 409)
		tag := ids.New()
		keyID := issue(checkerID, "WAREHOUSE_KEY", tag, 201)
		lotID := issue(checkerID, "STOCK_LOT", lot, 201)
		issue(nextID, "WAREHOUSE_KEY", tag, 409)
		receive := func(user, login ids.ID, ref string, want int) {
			t.Helper()
			expect(k.ActorSession(user, login, "POST", "/custody/"+ref+"/receive", ids.New().String(), nil), want)
		}
		receive(nextChecker, nextLogin, keyID, 404)
		receive(checker, checkerLogin, keyID, 200)
		receive(checker, checkerLogin, keyID, 404)
		receive(checker, checkerLogin, lotID, 200)
		if queueFor := k.Actor(checker, "GET", assets, "", nil); queueFor.Status != 200 || len(queueFor.Items()) != 2 {
			t.Fatal("missing assigned custody", string(queueFor.Raw))
		}
		check(checker, checkerLogin, 409)
		expect(manage("/memberships/"+checkerID+"/revoke", obj{"version": 2, "reason": "Reviewer transferred"}), 200)
		approve(409)
		if len(k.Actor(checker, "GET", assets, "", nil).Items()) != 0 || len(k.Actor(checker, "GET", exits, "", nil).Items()) != 0 {
			t.Fatal("departed reviewer exposed")
		}
		queueExit := k.Actor(owner, "GET", exits, "", nil)
		expect(queueExit, 200)
		found := false
		for _, raw := range queueExit.Items() {
			row := raw.(obj)
			if row["membership_id"] == checkerID && row["open_assets"] == float64(2) && row["open_rules"] == float64(1) {
				found = true
			}
		}
		if !found {
			t.Fatal("missing member exit", string(queueExit.Raw))
		}
		closeCase := func(want int) {
			t.Helper()
			expect(manage("/employees/"+checkerID+"/handover", obj{"membership_version": 3, "reason": "Key returned, custody and approvals reassigned"}), want)
		}
		closeCase(409)
		recoverAsset := func(ref string, want int) {
			t.Helper()
			expect(manage("/custody/"+ref+"/recover", obj{"reason": "Recovered and checked by owner"}), want)
		}
		recoverAsset(keyID, 200)
		recoverAsset(keyID, 404)
		recoverAsset(lotID, 200)
		closeCase(409)
		receive(nextChecker, nextLogin, issue(nextID, "WAREHOUSE_KEY", tag, 201), 200)
		receive(nextChecker, nextLogin, issue(nextID, "STOCK_LOT", lot, 201), 200)
		status := k.Actor(owner, "GET", rules, "", nil)
		expect(status, 200)
		if status.Items()[0].(obj)["state"] != "REASSIGN" {
			t.Fatal("departed reviewer was retained")
		}
		set["membership_id"], set["expected_version"] = nextID, 2
		verify["rule_id"] = expect(manage(rules, set), 201)["id"]
		approve(409)
		closeCase(200)
		closeCase(409)
		check(nextChecker, nextLogin, 201)
		approve(200)
		approve(409)
		set["expected_version"], set["action"] = 3, "RETIRE"
		delete(set, "membership_id")
		expect(manage(rules, set), 201)
		var total int
		if err := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM provider_stock_counterchecks WHERE count_id=$1", c).Scan(&total); err != nil || total != 2 {
			t.Fatal("lost prior approvals", err)
		}
	})
}

// Invitations and urgent requests have their own retry contracts. Also
// verify independent account or listing messages delivered on the same rail.
func captureScopedNotice(t *testing.T, email, category string, templates ...string) func(http.ResponseWriter, *http.Request) bool {
	var entries sync.Map
	return func(w http.ResponseWriter, r *http.Request) bool {
		var data map[string]any
		switch r.Method {
		case http.MethodGet:
			received, ok := entries.Load(r.URL.Path)
			if !ok {
				return false
			}
			data = received.(map[string]any)
		case http.MethodPost:
			key := r.Header.Get("Idempotency-Key")
			if !strings.HasPrefix(key, "activity:") {
				return false
			}
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
				t.Error(err)
				return true
			}
			destination, _ := data["destinations"].(map[string]any)
			vars, _ := data["variables"].(map[string]any)
			template, _ := data["template_key"].(string)
			if !slices.Contains(templates, template) || destination["email"] != email || data["caller_reference"] != key || len(vars) != 0 {
				t.Errorf("wrong owner notice for %v: %v", templates, template)
			}
			id := ids.New()
			data["notification_id"] = id
			data["requested_by_service"] = platform.ArtisanService
			data["category"] = category
			data["deliveries"] = []map[string]string{{"channel": "EMAIL", "status": "SENT"}}
			entries.Store("/internal/v1/notifications/"+id.String(), data)
		default:
			return false
		}
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned owner notification")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		return true
	}
}
