package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type privacyAuthorities struct {
	legalHold, paymentBlocked, wrong, spoof atomic.Bool
}

func (flags *privacyAuthorities) handler(t *testing.T) http.Handler {
	type body = map[string]any
	var cases sync.Map

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned authority readback")
		}
		var d body
		switch {
		case r.URL.Path == "/internal/v1/cases" && r.Method == "POST":
			if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
				t.Error(err)
				return
			}
			ref := d["source_reference"].(string)
			if r.Header.Get("Idempotency-Key") != ref || !strings.HasPrefix(ref, "provider-privacy:") || d["kind"] != "PRIVACY_REQUEST" {
				t.Error("unbound source")
			}
			encoded, _ := json.Marshal(d)
			if strings.Contains(string(encoded), "private detail") {
				t.Error("unnecessary disclosure")
			}
			d["id"], d["version"], d["source_service"], d["state"], d["outcome"] = ids.New(), 3, "artisan-service", "DECIDED", "APPROVED"
			d["proposed_by"], d["decided_by"] = ids.New(), ids.New()
			cases.LoadOrStore(ref, d)
		case r.URL.Path == "/internal/v1/cases/by-source":
			v, ok := cases.Load(r.URL.Query().Get("reference"))
			if !ok {
				t.Error("unknown reference")
				return
			}
			d = body{}
			for k, x := range v.(body) {
				d[k] = x
			}
			if flags.spoof.Load() {
				d["decided_by"] = d["proposed_by"]
			}
		case r.URL.Path == "/internal/v1/vendor-artisan/holds":
			d = body{"subject_ref": r.URL.Query().Get("subject_ref"), "held": flags.legalHold.Load()}
		case strings.HasPrefix(r.URL.Path, "/internal/v1/provider-clearance/"):
			d = body{"account_id": strings.TrimPrefix(r.URL.Path, "/internal/v1/provider-clearance/"), "vendor_blocked": flags.paymentBlocked.Load(), "artisan_blocked": flags.paymentBlocked.Load()}
			if flags.wrong.Load() {
				d["account_id"] = ids.New()
			}
		default:
			t.Error("unexpected path", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body{"data": d})
	})

}
func TestProviderPrivacyAndClosure(t *testing.T) {
	ctx := t.Context()
	type body = map[string]any
	var flags privacyAuthorities
	authority := httptest.NewServer(flags.handler(t))
	defer authority.Close()
	t.Setenv("ADMIN_SERVICE_URL", authority.URL)
	t.Setenv("PAYMENT_SERVICE_URL", authority.URL)
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { rt.Cfg.Loader = config.New(); return usecases.New(rt) })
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

		return owner, workspace, legal
	}
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}

	booking := seedRentalOperator(t, k, ids.New(), time.Now().UTC().Add(time.Hour), map[string]body{})
	var owner, worker, workspace ids.ID
	var version int
	if err = k.RT.Pool.QueryRow(ctx, "SELECT g.invited_by,g.account_id,g.workspace_id,w.version FROM provider_staff g JOIN provider_workspaces w ON w.id=g.workspace_id").Scan(&owner, &worker, &workspace, &version); err != nil {
		t.Fatal(err)
	}
	sessions[worker], sessions[owner] = newSession(worker), newSession(owner)
	other, elsewhere, _ := merchant("successor@example.test", "ARTISAN", "VENDOR")
	force := func() { exec("UPDATE provider_privacy_requests SET next_check=now() WHERE resolved_at IS NULL") }
	sweep := func() {
		t.Helper()
		force()
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	assertSQL := func(q string, args ...any) {
		t.Helper()
		var ok bool
		if e := k.RT.Pool.QueryRow(ctx, q, args...).Scan(&ok); e != nil || !ok {
			t.Fatal(q, e)
		}
	}
	prefs := "/privacy/preferences"
	input := body{"version": 1, "optional_consent": true, "accessible_format": "SCREEN_READER", "assistant_id": worker, "assisted_until": time.Now().Add(time.Hour)}
	expect(k.Actor(owner, "POST", prefs, ids.New().String(), input), 403)
	expect(request(owner, "POST", prefs, input), 200)
	expect(request(owner, "POST", prefs, input), 409)
	if d := expect(request(owner, "GET", prefs, nil), 200); d["assistant_id"] != worker.String() || d["optional_consent"] != true {
		t.Fatal(d)
	}
	path := "/workspaces/" + workspace.String() + "/closure-requests"
	closeBody := body{"version": version, "detail": "private detail of dissolution"}
	expect(request(worker, "POST", path, closeBody), 404)
	req := "/privacy/requests/" + expect(request(owner, "POST", path, closeBody), 202)["id"].(string)
	expect(request(owner, "POST", path, closeBody), 409)
	read := func(ref string) body { t.Helper(); return expect(request(owner, "GET", ref, nil), 200) }
	expect(request(other, "GET", req, nil), 404)
	if d := expect(request(worker, "GET", req, nil), 200); d["reason"] != nil || d["commitments"] != nil || d["admin_case_id"] != nil {
		t.Fatal("assistant saw sensitive data")
	}
	flags.spoof.Store(true)
	if k.App.Sweep(ctx) == nil || read(req)["state"] != "PENDING_ADMIN" {
		t.Fatal("accepted same maker and checker")
	}
	flags.spoof.Store(false)
	flags.legalHold.Store(true)
	sweep()
	if d := read(req); d["reason"] != "LEGAL_HOLD" {
		t.Fatal(d)
	}
	flags.legalHold.Store(false)
	sweep()
	if d := read(req); d["reason"] != "OPEN_COMMITMENTS" || len(d["commitments"].([]any)) != 1 {
		t.Fatal(d)
	}
	invitation := body{"kind": "JOB", "resource_id": booking, "successor_workspace_id": elsewhere}
	hid := expect(request(owner, "POST", req+"/handovers", invitation), 201)["id"].(string)
	expect(request(owner, "POST", req+"/handovers", invitation), 409)
	if r := request(other, "GET", "/privacy/handovers", nil); len(r.Items()) != 1 || strings.Contains(string(r.Raw), booking.String()) {
		t.Fatal(string(r.Raw))
	}
	decision := "/privacy/handovers/" + hid + "/decide"
	expect(request(worker, "POST", decision, body{"accept": true}), 404)
	expect(request(other, "POST", decision, body{"accept": true}), 200)
	sweep()
	if d := read(req); d["state"] != "BLOCKED" || d["commitments"].([]any)[0].(body)["handover_state"] != "ACKNOWLEDGED" {
		t.Fatal(d)
	}
	exec("UPDATE artisan_service_bookings SET visit_state='COMPLETED' WHERE id=$1", booking)
	sweep()
	if d := read(req); d["state"] != "READY" {
		t.Fatal(d)
	}
	finalize := func(status int) {
		t.Helper()
		expect(request(owner, "POST", req+"/complete", body{"version": read(req)["version"]}), status)
	}
	exec(`INSERT INTO artisan_booking_payments(id,booking_id,workspace_id,owner_id,buyer_ref,wallet_ref,proof_ref,version,expires_at,agreement_digest,report_digest,labour_minor,materials_minor,callout_minor)
 SELECT $1,id,$2,$3,buyer_ref,$4,$5,1,now()+interval '10 minutes',repeat('c',64),repeat('d',64),15000,0,0 FROM artisan_service_bookings WHERE id=$6`, ids.New(), workspace, owner, ids.New(), ids.New(), booking)
	finalize(409)
	exec("UPDATE artisan_booking_payments SET state='EXPIRED' WHERE booking_id=$1", booking)
	flags.legalHold.Store(true)
	finalize(409)
	flags.legalHold.Store(false)
	flags.paymentBlocked.Store(true)
	finalize(409)
	flags.paymentBlocked.Store(false)
	flags.spoof.Store(true)
	finalize(409)
	flags.spoof.Store(false)
	flags.wrong.Store(true)
	finalize(503)
	flags.wrong.Store(false)
	finalize(200)
	assertSQL("SELECT closed_at IS NOT NULL FROM provider_workspaces WHERE id=$1", workspace)
	assertSQL("SELECT state='REVOKED' FROM provider_staff WHERE workspace_id=$1", workspace)
	assertSQL("SELECT state='PAUSED' FROM artisan_services WHERE workspace_id=$1", workspace)
	assertSQL("SELECT count(DISTINCT account_id)=2 AND bool_and(revoked_at IS NOT NULL) FROM auth_sessions WHERE account_id IN ($1,$2)", owner, worker)
	assertSQL("SELECT state='WITHDRAWN' FROM provider_role_grants WHERE workspace_id=$1", workspace)
	assertSQL("SELECT visit_state='COMPLETED' FROM artisan_service_bookings WHERE id=$1", booking)
	sessions[owner], sessions[worker] = newSession(owner), newSession(worker)
	expect(request(worker, "GET", req, nil), 404)
	personal := func(action string) string {
		t.Helper()
		data := body{"action": action, "detail": "private detail of my request"}
		if action == "CORRECT" {
			data["display_name"] = "Revised Name"
		}
		id := expect(request(owner, "POST", "/privacy/requests", data), 202)["id"].(string)
		sweep()
		return "/privacy/requests/" + id
	}
	correction := personal("CORRECT")
	if receipt := read(correction)["outcome_receipt"].(body); receipt["action"] != "CORRECT" || receipt["display_name_erased"] != false || receipt["account_version"] == nil {
		t.Fatal(receipt)
	}
	policy, media := ids.New(), ids.New()
	exec(`INSERT INTO provider_cover_versions(id,workspace_id,role,category_case_id,subject_type,subject_id,created_by,kind,starts_at,ends_at,terms,evidence,reference,verification_id)
 SELECT $1,$2,'ARTISAN',category_case_id,'USER',$3,$3,'PUBLIC_LIABILITY',now(),now()+interval '1 month','{}',$4,'personal',$5 FROM provider_category_grants WHERE workspace_id=$2`, policy, workspace, owner, media, ids.New())
	var dirty, expired atomic.Bool
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		if c.Method == "POST" {
			end := time.Now().Add(4 * time.Minute)
			if expired.Load() {
				end = time.Now().Add(-1 * time.Minute)
			}
			return 200, body{"media_id": media, "url": "https://storage.example.test/temporary", "expires_at": end, "method": "GET"}
		}
		status := "CLEAN"
		if dirty.Load() {
			status = "PENDING"
		}
		return 200, body{"media_id": media, "owner_domain": "artisan", "owner_type": "USER", "owner_id": owner, "media_class": "VERIFICATION_DOCUMENT", "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": status}
	}
	export := personal("EXPORT")
	doc := export + "/document?policy_id=" + policy.String()
	if d := read(prefs); d["assistant_id"] != nil {
		t.Fatal("revoked staff still assisted", d)
	}
	refs := make([]ids.ID, 51)
	for i := range refs {
		refs[i] = ids.New()
	}
	privateSite := ids.New()
	exec(`INSERT INTO work_requests(id,business_assignment_id,organisation_id,property_id,work_order_id,artisan_account_id,kind,title,scope_of_work,state)
 SELECT id,id,$2,$3,id,$4,'STANDARD','Private customer','Restricted directions','COMPLETED' FROM unnest($1::uuid[]) AS v(id)`, refs, ids.New(), privateSite, owner)
	exec(`INSERT INTO work_requests(id,business_assignment_id,organisation_id,property_id,work_order_id,artisan_account_id,kind,title,scope_of_work,state)
 VALUES($1,$1,$2,$3,$1,$4,'STANDARD','Other job','Not visible','COMPLETED')`, ids.New(), ids.New(), privateSite, other)
	page := export + "/records?source="
	expect(request(owner, "GET", page+"UNSUPPORTED", nil), 400)
	expect(request(owner, "GET", page+"BUSINESS_WORK&before=invalid", nil), 400)
	expect(k.Actor(owner, "GET", page+"BUSINESS_WORK", "", nil), 403)
	expect(request(worker, "GET", page+"BUSINESS_WORK", nil), 404)
	first := request(owner, "GET", page+"BUSINESS_WORK", nil)
	expect(first, 200)
	if len(first.Items()) != 50 || strings.Contains(string(first.Raw), privateSite.String()) || strings.Contains(string(first.Raw), "Private customer") || strings.Contains(string(first.Raw), "Restricted directions") {
		t.Fatalf("customer scope leaked or export unbounded: %s", first.Raw)
	}
	next := first.Data()["next_before"].(string)
	second := request(owner, "GET", page+"BUSINESS_WORK&before="+next, nil)
	if second.Status != 200 || len(second.Items()) != 1 || strings.Contains(string(first.Raw), second.Items()[0].(body)["id"].(string)) {
		t.Fatalf("bad next page %s", second.Raw)
	}
	for _, src := range []string{"OWNER_WORK", "OWNER_QUOTES", "MEMBERSHIPS", "TIMESHEETS", "ATTENDANCE", "POLICIES", "WORKSPACES", "REQUESTS"} {
		r := request(owner, "GET", page+src, nil)
		expect(r, 200)
		if strings.Contains(string(r.Raw), media.String()) || strings.Contains(string(r.Raw), "private detail") || strings.Contains(string(r.Raw), "proposed_name") || strings.Contains(string(r.Raw), "assistant_id") {
			t.Fatal("unnecessary disclosure", src, string(r.Raw))
		}
	}
	workerReq := expect(request(worker, "POST", "/privacy/requests", body{"action": "ACCESS", "detail": "Review my own attendance"}), 202)
	sweep()
	workerPage := "/privacy/requests/" + workerReq["id"].(string) + "/records?source="
	if list := expect(request(worker, "GET", workerPage+"MEMBERSHIPS", nil), 200)["items"].([]any); len(list) != 1 || list[0].(body)["state"] != "REVOKED" {
		t.Fatal("worker history", list)
	}
	if list := expect(request(worker, "GET", workerPage+"ATTENDANCE", nil), 200)["items"].([]any); len(list) != 1 || list[0].(body)["booking_id"] != nil {
		t.Fatal("worker attendance", list)
	}
	expect(request(owner, "GET", workerPage+"ATTENDANCE", nil), 404)
	expect(request(worker, "GET", doc, nil), 404)
	dirty.Store(true)
	expect(request(owner, "GET", doc, nil), 404)
	dirty.Store(false)
	expired.Store(true)
	expect(request(owner, "GET", doc, nil), 503)
	expired.Store(false)
	if d := read(doc); d["media_id"] != media.String() {
		t.Fatal("wrong download media")
	}
	expect(request(worker, "GET", export+"/export", nil), 404)
	if d := read(export + "/export"); d["display_name"] != "Revised Name" || d["accessible_format"] != "SCREEN_READER" {
		t.Fatal(d)
	}
	exec("UPDATE provider_privacy_requests SET valid_until=now() WHERE action='EXPORT'")
	expect(request(owner, "GET", export+"/export", nil), 404)
	expect(request(owner, "GET", doc, nil), 404)
	expect(request(owner, "GET", page+"BUSINESS_WORK", nil), 404)
	access := personal("ACCESS")
	expect(request(owner, "GET", access+"/records?source=WORKSPACES", nil), 200)
	restriction := personal("RESTRICT")
	expect(request(owner, "GET", access+"/records?source=WORKSPACES", nil), 404)
	if d := read(restriction)["outcome_receipt"].(body); d["retired_exports"] != 1.0 || d["optional_contact_blocked"] != true || d["directory_hidden"] != true {
		t.Fatal("unbound restriction", d)
	}
	if d := read(prefs); d["optional_consent"] != false || d["restricted"] != true || d["assistant_id"] != nil {
		t.Fatal(d)
	}
	flags.legalHold.Store(true)
	erasure := personal("ERASE")
	if d := read(erasure); d["reason"] != "LEGAL_HOLD" {
		t.Fatal(d)
	}
	expect(request(owner, "POST", "/privacy/requests", body{"action": "CORRECT", "display_name": "Rejected name", "detail": "Overlapping remedy"}), 409)
	exec("UPDATE provider_privacy_requests SET scrub_at=now() WHERE action='CORRECT'")
	sweep()
	assertSQL("SELECT proposed_name IS NOT NULL FROM provider_privacy_requests WHERE action='CORRECT'")
	exec("UPDATE provider_privacy_requests SET scrub_at=now() WHERE action='CORRECT'")
	flags.legalHold.Store(false)
	sweep()
	assertSQL("SELECT proposed_name IS NULL AND detail IS NULL FROM provider_privacy_requests WHERE action='CORRECT'")
	assertSQL("SELECT display_name='Former provider' FROM domain_accounts WHERE id=$1", owner)
	if d := read(erasure)["outcome_receipt"].(body); d["display_name_erased"] != true || d["assistance_revoked"] != true || d["retained"] == nil {
		t.Fatal("unbound erasure", d)
	}
	expect(request(worker, "GET", erasure, nil), 404)
	var role ids.ID
	if err = k.RT.Pool.QueryRow(ctx, "SELECT id FROM provider_role_grants WHERE workspace_id=$1 AND role='VENDOR'", elsewhere).Scan(&role); err != nil {
		t.Fatal(err)
	}
	mixed := k.Account("mixed-worker@example.test")
	exec(`INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,account_id,permissions,state,notification_recipient,accepted_at)
 VALUES($1,$2,$3,'mixed-worker@example.test',$4,ARRAY['ARTISAN_REPORTS','VENDOR_REPORTS','COMBINED_REPORTS'],'ACTIVE',$5,now())`, ids.New(), elsewhere, other, mixed, ids.New())
	exec(`UPDATE provider_role_applications SET details=jsonb_build_object('categories',jsonb_build_array(lower(role)||'/test'))
 WHERE flow_id IN (SELECT id FROM provider_onboarding_flows WHERE workspace_id=$1)`, elsewhere)
	depot, register, device := ids.New(), ids.New(), ids.New()
	exec("INSERT INTO vendor_warehouses(id,workspace_id,name,region,address) VALUES($1,$2,'Office','NG-LA','Site')", depot, elsewhere)
	exec("INSERT INTO vendor_pos_registers(id,warehouse_id,label,created_by) VALUES($1,$2,'Closure',$3)", register, depot, other)
	shiftBody := body{"register_id": register, "device_id": device, "opening_minor": 12500}
	shift := expect(request(other, "POST", "/vendor/pos/shifts", shiftBody), 201)["id"].(string)
	withdraw := "/roles/" + role.String() + "/withdraw"
	req = "/privacy/requests/" + expect(request(other, "POST", withdraw, body{"version": 1}), 202)["id"].(string)
	sweep()
	readWithdrawal := func() body { return expect(request(other, "GET", req, nil), 200) }
	caps := request(other, "GET", "/capabilities?workspace_id="+elsewhere, nil)
	if caps.Status != 200 || len(caps.Items()) != 2 {
		t.Fatal(string(caps.Raw))
	}
	for _, row := range caps.Items() {
		grant := row.(body)
		want := map[string]string{"VENDOR": "WITHDRAWING", "ARTISAN": "ACTIVE"}[grant["role"].(string)]
		if grant["role_state"] != want || grant["category_state"] != want {
			t.Fatal(grant)
		}
	}
	pending := readWithdrawal()
	if pending["reason"] != "OPEN_COMMITMENTS" || pending["state"] != "BLOCKED" || !strings.Contains(fmt.Sprint(pending["commitments"]), "POS_SHIFT") {
		t.Fatal(pending)
	}
	expect(request(other, "POST", req+"/complete", body{"version": pending["version"]}), 409)
	assertSQL("SELECT EXISTS(SELECT FROM provider_intake_paused WHERE workspace_id=$1 AND role='VENDOR') AND NOT EXISTS(SELECT FROM provider_intake_paused WHERE workspace_id=$1 AND role='ARTISAN')", elsewhere)
	expect(request(other, "POST", "/vendor/pos/registers", body{"warehouse_id": depot, "label": "New register"}), 409)
	exec("UPDATE provider_role_grants SET state='PAUSED' WHERE id=$1", role)
	expect(request(other, "POST", "/vendor/pos/shifts/"+shift+"/close", body{"counted_minor": 12500}), 200)
	exec("UPDATE provider_role_grants SET state='ACTIVE' WHERE id=$1", role)
	expect(request(other, "POST", "/vendor/pos/shifts", shiftBody), 409)
	sweep()
	expect(request(other, "POST", req+"/complete", body{"version": readWithdrawal()["version"]}), 200)
	assertSQL("SELECT state='CLOSED' AND counted_minor=12500 FROM vendor_pos_shifts WHERE id=$1", shift)
	assertSQL("SELECT state='WITHDRAWN' FROM provider_role_grants WHERE id=$1", role)
	assertSQL("SELECT state='ACTIVE' FROM provider_role_grants WHERE workspace_id=$1 AND role='ARTISAN'", elsewhere)
	assertSQL("SELECT closed_at IS NULL FROM provider_workspaces WHERE id=$1", elsewhere)
	assertSQL("SELECT state='ACTIVE' AND permissions=ARRAY['ARTISAN_REPORTS'] FROM provider_staff WHERE account_id=$1", mixed)
}

// The same view is consulted by the approval sweep and again under lock at
// final closure. Keep real live obligations in the relevant lifecycle tests.
func assertClosureGuard(t *testing.T, k *domaintest.Kit, workspace any, role, kind, id string, want bool) {
	t.Helper()
	var pending bool
	err := k.RT.Pool.QueryRow(t.Context(), `SELECT EXISTS(SELECT FROM provider_open_commitments
 WHERE workspace_id=$1 AND role=$2 AND kind=$3 AND resource_id=$4)`, workspace, role, kind, id).Scan(&pending)
	if err != nil || pending != want {
		t.Fatalf("closure guard %s %s pending %v, want %v, error %v", role, kind, pending, want, err)
	}
}
