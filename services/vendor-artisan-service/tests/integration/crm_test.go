package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestContactPrivacy(t *testing.T) {
	ctx := t.Context()
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { return usecases.NewWithVerification(rt, nil) })
	type body = map[string]any
	expect := func(r domaintest.Response, want int) body {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	sessions := map[ids.ID]ids.ID{}
	newSession := func(actor ids.ID) ids.ID {
		id := ids.New()
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", id, actor)
		return id
	}
	request := func(actor ids.ID, method, path string, b any) domaintest.Response {
		key := ""
		if method != "GET" {
			key = ids.New().String()
		}
		return k.ActorSession(actor, sessions[actor], method, path, key, b)
	}
	merchant := func(email string, roles ...string) (ids.ID, string, ids.ID) {
		owner := k.Account(email)
		sessions[owner] = newSession(owner)
		exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
		draft := expect(request(owner, "POST", "/onboarding", body{"legal_type": "BUSINESS", "roles": roles}), 201)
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
		depot, reg, shift, device, receipt := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
		exec("INSERT INTO vendor_warehouses(id,workspace_id,name,region,address) VALUES($1,$2,'Depot','NG-LA','Site')", depot, workspace)
		exec("INSERT INTO vendor_pos_registers(id,warehouse_id,label,created_by) VALUES($1,$2,'Front',$3)", reg, depot, owner)
		exec("INSERT INTO vendor_pos_shifts(id,register_id,cashier,device_id,opening_minor) VALUES($1,$2,$3,$4,0)", shift, reg, owner, device)
		exec(`INSERT INTO vendor_pos_receipts(id,shift_id,register_id,device_id,local_id,digest,number,mode,occurred_at,amount_minor,currency,lines,discount_minor)
 VALUES($1,$2,$3,$4,$5,repeat('b',64),1,'CASH',now(),1000,'NGN','[]',0)`, receipt, shift, reg, device, ids.New())
		return owner, workspace, receipt
	}
	owner, ws, receipt := merchant("first@example.test", "VENDOR", "ARTISAN")
	other, elsewhere, foreign := merchant("second@example.test", "VENDOR")
	const supplierRoot = "/vendor/suppliers"
	supplier := body{"workspace_id": ws, "label": "Direct parts company", "reference": "SUP-A", "retain_until": time.Now().UTC().Add(48 * time.Hour)}
	sid := expect(request(owner, "POST", supplierRoot, supplier), 201)["id"].(string)
	supplier["reference"] = " sup-a "
	expect(request(owner, "POST", supplierRoot, supplier), 409)
	profile := supplierRoot + "/" + sid
	update := body{"version": 1, "label": "Parts and Service", "reference": "new-a"}
	expect(request(other, "PATCH", profile, update), 404)
	expect(request(owner, "PATCH", profile, update), 200)
	expect(request(owner, "PATCH", profile, update), 409)
	export := supplierRoot + "/exports/" + expect(request(owner, "POST", profile+"/export-request", body{"version": 2}), 201)["export_id"].(string)
	expect(request(other, "GET", export, nil), 404)
	expect(k.ActorSession(owner, newSession(owner), "GET", export, "", nil), 404)
	item := expect(request(owner, "GET", export, nil), 200)
	if item["label"] != "Parts and Service" || item["reference"] != "NEW-A" || item["purpose"] != "PROCUREMENT" || item["kind"] != "DIRECT" || item["workspace_id"] != nil {
		t.Fatal("supplier export scope")
	}
	exec("UPDATE vendor_supplier_profiles SET preservation_ref=$2 WHERE id=$1", sid, ids.New())
	expect(request(owner, "POST", profile+"/erase", body{"version": 2}), 409)
	exec("UPDATE vendor_supplier_profiles SET retain_until=now()-interval '1 minute' WHERE id=$1", sid)
	expect(request(owner, "GET", export, nil), 404)
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	var retained bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_supplier_profiles WHERE id=$1 AND erased_at IS NULL)
 AND EXISTS(SELECT FROM provider_open_commitments WHERE resource_id=$1 AND kind='LEGAL_HOLD')`, sid).Scan(&retained); err != nil || !retained {
		t.Fatal("supplier preservation", err)
	}
	exec("UPDATE vendor_supplier_profiles SET preservation_ref=NULL WHERE id=$1", sid)
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	if err := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_supplier_profiles WHERE id=$1 AND erased_at IS NOT NULL AND label IS NULL AND reference IS NULL AND version=3)
 AND NOT EXISTS(SELECT FROM vendor_supplier_exports WHERE supplier_id=$1)
 AND EXISTS(SELECT FROM audit_events WHERE target_id=$1 AND action='crm.supplier_export_read')
 AND NOT EXISTS(SELECT FROM outbox_events WHERE aggregate_id=$1 AND (payload::text LIKE '%Parts and Service%' OR payload::text LIKE '%NEW-A%'))`, sid).Scan(&retained); err != nil || !retained {
		t.Fatal("supplier privacy retention", err)
	}
	expect(request(owner, "POST", profile+"/export-request", body{"version": 3}), 404)
	vendor := "/vendor/customers"
	artisan := "/artisan/customers"
	walkIn := body{"label": "Ada Visitor", "organization": "Hotel", "group": "Property supplies", "email": "Second@Example.test", "channel": "EMAIL"}
	input := body{"workspace_id": ws, "evidence_ref": ids.New(), "retain_until": time.Now().UTC().AddDate(0, 1, 0), "purpose": "PURCHASE_SUPPORT", "details": walkIn}
	expect(k.Actor(owner, "POST", vendor, ids.New().String(), input), 403)
	expect(request(other, "POST", vendor, input), 404)
	contact := expect(request(owner, "POST", vendor, input), 201)["id"].(string)
	expect(request(owner, "POST", vendor, input), 409)
	path := vendor + "/" + contact
	expect(request(other, "GET", path, nil), 404)
	expect(request(owner, "GET", artisan+"/"+contact, nil), 404)
	expect(request(owner, "GET", vendor+"?workspace_id="+elsewhere, nil), 404)
	expect(request(other, "GET", artisan+"?workspace_id="+elsewhere, nil), 409)
	view := request(owner, "GET", vendor+"?workspace_id="+ws, nil)
	expect(view, 200)
	if len(view.Items()) != 1 || strings.Contains(string(view.Raw), "second@example.test") {
		t.Fatalf("summary %s", view.Raw)
	}
	expect(request(owner, "GET", artisan+"?workspace_id="+ws+"&source=PLATFORM", nil), 200)
	firstProof := input["evidence_ref"]
	input["purpose"] = "SERVICE_SUPPORT"
	expect(request(owner, "POST", artisan, input), 409)
	input["evidence_ref"] = ids.New()
	trade := expect(request(owner, "POST", artisan, input), 201)["id"].(string)
	if trade == contact {
		t.Fatal("cross-purpose link")
	}
	expect(request(owner, "POST", path+"/notes", body{"version": 1, "detail": "Asked for a replacement bag"}), 200)
	expect(request(owner, "POST", path+"/notes", body{"version": 1, "detail": "Stale note"}), 409)
	expect(request(owner, "POST", path+"/receipts", body{"version": 2, "receipt_id": foreign, "evidence_ref": ids.New()}), 409)
	expect(request(owner, "POST", path+"/receipts", body{"version": 2, "receipt_id": receipt, "evidence_ref": firstProof}), 409)
	receiptProof := ids.New()
	expect(request(owner, "POST", path+"/receipts", body{"version": 2, "receipt_id": receipt, "evidence_ref": receiptProof}), 200)
	expect(request(owner, "PATCH", path, body{"version": 3, "details": walkIn, "evidence_ref": receiptProof}), 409)
	walkIn["group"] = "Hospitality customers"
	walkIn["label"] = "Ada Guest"
	expect(request(owner, "PATCH", path, body{"version": 3, "details": walkIn, "evidence_ref": ids.New()}), 200)
	download := vendor + "/exports/" + expect(request(owner, "POST", path+"/export-request", body{"version": 4}), 201)["export_id"].(string)
	expect(request(other, "GET", download, nil), 404)
	expect(k.ActorSession(owner, newSession(owner), "GET", download, "", nil), 404)
	result := request(owner, "GET", download, nil)
	data := expect(result, 200)
	if data["details"].(body)["group"] != "Hospitality customers" {
		t.Fatal("corrected group missing from export")
	}
	if data["source"] != "WALK_IN" || len(data["receipts"].([]any)) != 1 || len(data["notes"].([]any)) != 1 || strings.Contains(string(result.Raw), other.String()) || strings.Contains(string(result.Raw), trade) {
		t.Fatalf("scope %s", result.Raw)
	}
	revoked := ids.New()
	expect(request(owner, "POST", path+"/consent", body{"version": 4, "decision": "REVOKED", "evidence_ref": revoked}), 200)
	expect(request(owner, "GET", download, nil), 404)
	expect(request(owner, "GET", path, nil), 404)
	expect(request(owner, "POST", path+"/notes", body{"version": 5, "detail": "Prohibited"}), 409)
	expect(request(owner, "POST", path+"/consent", body{"version": 5, "decision": "GRANTED", "evidence_ref": revoked}), 409)
	expect(request(owner, "POST", path+"/consent", body{"version": 5, "decision": "GRANTED", "evidence_ref": ids.New()}), 200)
	data = expect(request(owner, "GET", path, nil), 200)
	if data["details"].(body)["channel"] != "NONE" {
		t.Fatal("channel silently reenabled")
	}
	exec("INSERT INTO provider_crm_holds(contact_id,case_ref) VALUES($1,$2)", trade, ids.New())
	expect(request(owner, "POST", artisan+"/"+trade+"/erase", body{"version": 1}), 409)
	exec("UPDATE provider_crm_contacts SET retain_until=now()-interval '1 hour'")
	expect(request(owner, "GET", path, nil), 404)
	for range 2 {
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	var ok bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_crm_contacts WHERE id=$1 AND state='ERASED' AND email IS NULL)
 AND EXISTS(SELECT FROM provider_crm_contacts WHERE id=$2 AND email IS NOT NULL) AND NOT EXISTS(SELECT FROM provider_crm_notes)
 AND NOT EXISTS(SELECT FROM vendor_crm_receipts) AND EXISTS(SELECT FROM vendor_pos_receipts WHERE id=$3)
 AND EXISTS(SELECT FROM audit_events WHERE target_id=$1 AND action='crm.export_read')
 AND NOT EXISTS(SELECT FROM outbox_events WHERE aggregate_id=$1 AND payload::text LIKE '%example.test%')`, contact, trade, receipt).Scan(&ok); err != nil || !ok {
		t.Fatalf("retention and audit: %v %v", ok, err)
	}
	quote, hold, order := ids.New(), ids.New(), ids.New()
	exec("INSERT INTO vendor_commerce_quotes(id,buyer_ref,checkout_ref,digest,snapshot,expires_at) VALUES($1,$2,$3,repeat('a',64),'{}',now()+interval '1 day')", quote, other, ids.New())
	exec("INSERT INTO vendor_checkout_holds(id,quote_id,state) VALUES($1,$2,'PAID')", hold, quote)
	exec(`INSERT INTO vendor_seller_orders(id,hold_id,workspace_id,acceptance_ref,terms_digest,policy_ref,policy_version,pickup,expires_at,state)
 VALUES($1,$2,$3,$4,repeat('a',64),$5,'1','{}',now()+interval '1 day','PAID')`, order, hold, ws, ids.New(), ids.New())
	platformList := request(owner, "GET", vendor+"?workspace_id="+ws+"&source=PLATFORM", nil)
	expect(platformList, 200)
	if len(platformList.Items()) != 1 || !strings.Contains(string(platformList.Raw), order.String()) || strings.Contains(string(platformList.Raw), other.String()) || strings.Contains(string(platformList.Raw), contact) {
		t.Fatal("platform identity isolation")
	}
	exerciseOrderPreferences(t, k, ws, elsewhere, func() domaintest.Response {
		return request(owner, "GET", vendor+"?workspace_id="+ws+"&source=PLATFORM", nil)
	})
}
