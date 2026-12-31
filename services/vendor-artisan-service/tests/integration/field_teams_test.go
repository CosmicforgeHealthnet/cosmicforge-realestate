package integration

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseCrewLifecycle(t *testing.T, k *domaintest.Kit, owner ids.ID, workspace, category, path string, buyer ids.ID, lost *atomic.Bool, plan domainkit.ProjectSchedule, stale *atomic.Bool, recurringCrew, compensation bool, finance *projectFinance) {
	ctx := t.Context()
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
	session := ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
	if !recurringCrew {
		exec("UPDATE artisan_service_slots SET starts_at=now()-interval '1 minute' WHERE id=(SELECT slot_id FROM artisan_service_bookings WHERE id=$1)", path)
	}
	manage := func(p string, b any) domaintest.Response {
		return k.ActorSession(owner, session, "POST", p, ids.New().String(), b)
	}
	post := func(actor ids.ID, p string, b any) domaintest.Response {
		return k.Actor(actor, "POST", p, ids.New().String(), b)
	}
	var docs sync.Map
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		id := strings.TrimPrefix(c.Path, "/internal/v1/media/")
		worker, _ := docs.Load(id)
		return 200, map[string]any{"media_id": id, "owner_domain": "artisan", "owner_type": "USER", "owner_id": worker, "media_class": "VERIFICATION_DOCUMENT", "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": "CLEAN"}
	}
	var members, shifts []string
	var workers []ids.ID
	workerCount := 21
	if recurringCrew {
		workerCount = 3
	}
	for i := range workerCount {
		email := fmt.Sprintf("field%d@example.test", i)
		worker := k.Account(email)
		workers = append(workers, worker)
		exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", worker)
		member := expect(manage("/workspaces/"+workspace+"/invitations", map[string]any{"email": email, "permissions": []string{"ARTISAN_FIELD"}}), 201)["id"].(string)
		members = append(members, member)
		expect(post(worker, "/invitations/"+member+"/accept", map[string]int{"version": 1}), 200)
		a, b := ids.New(), ids.New()
		docs.Store(a.String(), worker)
		docs.Store(b.String(), worker)
		base := "/memberships/" + member
		q := expect(post(worker, base+"/qualifications", map[string]any{"worker_name": fmt.Sprintf("Field Worker %d", i), "category_key": category, "identity_media_id": a, "credential_media_id": b}), 202)
		now := time.Now().UTC()
		shift := map[string]any{"qualification_id": q["id"], "region": "NG-LA", "starts_at": now.Add(-15 * time.Minute), "ends_at": now.Add(4 * time.Hour)}
		lost.Store(true)
		expect(post(worker, base+"/shifts", shift), 409)
		lost.Store(false)
		const leavePath = "/artisan/workforce/leave"
		away := map[string]any{"starts_at": now.Add(time.Hour), "ends_at": now.Add(3 * time.Hour)}
		if i == 0 && !recurringCrew {
			timeOff := expect(post(worker, leavePath, away), 201)["id"].(string)
			expect(post(worker, leavePath, away), 409)
			expect(post(worker, base+"/shifts", shift), 409)
			expect(post(owner, leavePath+"/"+timeOff+"/cancel", nil), 404)
			for _, who := range []ids.ID{worker, owner} {
				res := k.Actor(who, "GET", leavePath, "", nil)
				expect(res, 200)
				if strings.Contains(string(res.Raw), timeOff) != (who == worker) {
					t.Fatal("leave visibility")
				}
			}
			expect(post(worker, leavePath+"/"+timeOff+"/cancel", nil), 200)
			expect(post(worker, leavePath+"/"+timeOff+"/cancel", nil), 404)
		}
		attempts := 1
		if i == 0 && !recurringCrew {
			attempts = 100
		}
		responses := concurrentRequests(t, "crew", attempts, func(_ int) domaintest.Response { return post(worker, base+"/shifts", shift) })
		for _, r := range responses {
			if r.Status == 201 {
				shifts = append(shifts, r.Data()["id"].(string))
			} else {
				expect(r, 409)
			}
		}
		if i == 0 && !recurringCrew {
			expect(post(worker, leavePath, away), 409)
			adjacent := map[string]any{"starts_at": shift["ends_at"], "ends_at": now.Add(6 * time.Hour)}
			ref := expect(post(worker, leavePath, adjacent), 201)["id"].(string)
			expect(post(worker, leavePath+"/"+ref+"/cancel", nil), 200)
		}
		if len(shifts) != i+1 {
			t.Fatalf("overlap guard failed, %v", shifts)
		}
	}
	book := "/artisan/bookings/" + path
	assign := func(list []string) domaintest.Response {
		return manage("/artisan/jobs/"+path+"/assign-crew", map[string]any{"version": 2, "shift_ids": list, "reason": "Site team assigned"})
	}
	expect(assign([]string{shifts[0], shifts[0]}), 409)
	supervisorDevice := ids.New()
	deviceGrant := expect(post(owner, "/artisan/jobs/"+path+"/offline-grants", map[string]any{"device_id": supervisorDevice, "version": 2}), 201)
	expect(assign(shifts[:2]), 200)
	if recurringCrew {
		if len(readFieldCalendar(t, k, workers[0], workspace, 200).Items()) != 1 || len(readFieldCalendar(t, k, workers[2], workspace, 200).Items()) != 0 {
			t.Fatal("unassigned calendar access")
		}
		exerciseRecurringNotices(t, k, path, owner, workers, func() {
			expect(manage("/memberships/"+members[0]+"/revoke", map[string]any{"version": 2, "reason": "Staff departed"}), 200)
			expect(manage(book+"/assign-crew", map[string]any{"version": 4, "shift_ids": shifts[2:], "reason": "Send a replacement worker"}), 200)
			readFieldCalendar(t, k, workers[0], workspace, 404)
			if len(readFieldCalendar(t, k, workers[1], workspace, 200).Items()) != 0 || len(readFieldCalendar(t, k, workers[2], workspace, 200).Items()) != 1 {
				t.Fatal("crew calendar after handover")
			}
		})
		return
	}
	var revoked bool
	if e := k.RT.Pool.QueryRow(ctx, "SELECT revoked_at IS NOT NULL FROM artisan_field_grants WHERE id=$1", deviceGrant["id"]).Scan(&revoked); e != nil || !revoked {
		t.Fatal("supervisor grant survived crew assignment", e)
	}
	expect(post(owner, "/artisan/jobs/"+path+"/offline-context", map[string]any{"device_id": supervisorDevice, "grant_id": deviceGrant["id"]}), 404)
	verifyRemoved := exerciseCommunications(t, k, buyer, workers[0], workers[2], path)
	expect(assign(shifts[:2]), 409)
	calendar := k.Actor(workers[1], "GET", "/memberships/"+members[1]+"/shifts", "", nil)
	expect(calendar, 200)
	assistant := "/artisan/assignments/" + calendar.Items()[0].(map[string]any)["assignments"].([]any)[0].(map[string]any)["id"].(string)
	field := "/artisan/jobs/" + path
	device := ids.New()
	grantInput := map[string]any{"device_id": device, "version": 3}
	expect(post(workers[2], field+"/offline-grants", grantInput), 404)
	exerciseLostDevice(t, k, owner, workers[0], workers[1], session, field)
	offlineGrant := expect(post(workers[0], field+"/offline-grants", grantInput), 201)
	note := map[string]any{"device_id": device, "grant_id": offlineGrant["id"], "version": 3, "operation_id": ids.New(), "kind": "PROGRESS", "detail": "Materials staged", "observed_at": time.Now().UTC()}
	syncNote := func() domaintest.Response { return post(workers[0], field+"/offline-sync", note) }
	expect(post(workers[1], field+"/offline-sync", note), 409)
	note["kind"] = "APPROVE"
	expect(syncNote(), 400)
	note["kind"] = "PROGRESS"
	firstNote := expect(syncNote(), 201)
	if expect(syncNote(), 200)["id"] != firstNote["id"] {
		t.Fatal("offline operation duplicated")
	}
	note["detail"] = "duplicate operation changed"
	expect(syncNote(), 409)
	code := "abcdabcd12341234"
	check := func(w ids.ID, v int) domaintest.Response {
		return post(w, book+"/visit/check-in", map[string]any{"version": v, "code": code})
	}
	expect(k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+path+"/visit/authorize", ids.New().String(), domainkit.BuyerVisit{Buyer: buyer, VisitInput: domainkit.VisitInput{Version: 3, Code: code}}), 200)
	expect(check(workers[1], 4), 404)
	expect(check(owner, 4), 404)
	lost.Store(true)
	expect(check(workers[0], 4), 409)
	lost.Store(false)
	expect(check(workers[0], 4), 200)
	note["operation_id"] = ids.New()
	expect(post(workers[0], field+"/offline-context", map[string]any{"device_id": device, "grant_id": offlineGrant["id"]}), 409)
	conflict := expect(syncNote(), 202)
	if conflict["status"] != "CONFLICT" {
		t.Fatal(conflict)
	}
	reviewNote := map[string]any{"record_id": conflict["id"], "decision": "ACKNOWLEDGED", "reason": "Recorded before access"}
	expect(manage(field+"/offline-review", reviewNote), 200)
	expect(manage(field+"/offline-review", reviewNote), 409)
	stop := expect(post(workers[1], field+"/stop-work", map[string]string{"reason": "Unsafe access"}), 200)
	expect(syncNote(), 409)
	expect(post(workers[1], assistant+"/arrive", map[string]int{"version": 6}), 409)
	clearStop := map[string]any{"version": 6, "stop_id": stop["id"], "reason": "Owner confirmed corrected access"}
	expect(post(workers[1], field+"/clear-stop", clearStop), 409)
	expect(manage(field+"/clear-stop", clearStop), 200)
	expect(syncNote(), 409)
	safety := map[string]any{"version": 7, "ppe_checked": true, "hazards_controlled": true}
	expect(post(workers[0], field+"/safety-check", safety), 409)
	safety["permits_checked"] = true
	expect(post(workers[0], field+"/safety-check", safety), 200)
	if status := expect(k.Actor(owner, "GET", field+"/field-status", "", nil), 200); len(status["records"].([]any)) != 4 || status["check_required"] != true {
		t.Fatal(status)
	}
	v := map[string]int{"version": 7}
	guestDevice := ids.New()
	guestGrant := expect(post(workers[1], field+"/offline-grants", map[string]any{"device_id": guestDevice, "version": 7}), 201)
	for _, op := range []string{"arrive", "depart"} {
		kind := map[string]string{"arrive": "CHECK_IN", "depart": "CHECK_OUT"}[op]
		pending := map[string]any{"device_id": guestDevice, "grant_id": guestGrant["id"], "observed_at": time.Now().UTC(), "operation_id": ids.New(), "kind": kind, "version": 7}
		observe := func(status int) map[string]any {
			return expect(post(workers[1], field+"/offline-sync", pending), status)
		}
		pending["detail"] = "Private location"
		observe(400)
		delete(pending, "detail")
		if op == "arrive" {
			pending["kind"] = "CHECK_OUT"
			observe(409)
			pending["kind"] = kind
		}
		result := observe(202)
		if result["status"] != "PENDING" || result["received_at"] == nil || result["observed_at"] == nil || observe(200)["id"] != result["id"] {
			t.Fatal("offline attendance was not pending", result)
		}
		pending["operation_id"] = ids.New()
		observe(409)
		expect(manage(field+"/offline-review", map[string]any{"record_id": result["id"], "decision": "ACKNOWLEDGED", "reason": "Confirm offline attendance"}), 409)
		expect(post(workers[1], assistant+"/"+op, v), 200)
		expect(post(workers[1], assistant+"/"+op, v), 409)
		records := expect(k.Actor(owner, "GET", field+"/field-status", "", nil), 200)["records"].([]any)
		matched := false
		for _, value := range records {
			rec := value.(map[string]any)
			if rec["id"] == result["id"] && rec["status"] == "MATCHED" && rec["received_at"] != nil && rec["decided_at"] != nil {
				matched = true
			}
		}
		if !matched {
			t.Fatalf("missing live match for %s", kind)
		}
	}
	sheet := map[string]any{"currency": "NGN", "amount_minor": 2400, "work_note": "Site inspection", "break_seconds": 0}
	expect(post(workers[0], assistant+"/timesheets", sheet), 409)
	submit := func() string {
		return "/artisan/timesheets/" + expect(post(workers[1], assistant+"/timesheets", sheet), 201)["id"].(string) + "/review"
	}
	review := submit()
	expect(post(workers[1], assistant+"/timesheets", sheet), 409)
	decision := map[string]any{"decision": "RETURNED", "amount_minor": 2400, "reason": "Please confirm attendance"}
	expect(manage(review, decision), 200)
	sheet["assignment_id"] = strings.TrimPrefix(assistant, "/artisan/assignments/")
	expect(post(workers[1], "/artisan/jobs/"+ids.New().String()+"/timesheets", sheet), 409)
	review = "/artisan/timesheets/" + expect(post(workers[1], field+"/timesheets", sheet), 201)["id"].(string) + "/review"
	decision["decision"] = "APPROVED"
	decision["amount_minor"] = 2500
	expect(manage(review, decision), 409)
	decision["amount_minor"] = 2400
	expect(manage(review, decision), 200)
	expect(manage(review, decision), 409)
	var obligations int
	if err := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM artisan_labour_obligations").Scan(&obligations); err != nil || obligations != 1 {
		t.Fatalf("labour commitment %d: %v", obligations, err)
	}
	if len(k.Actor(workers[1], "GET", "/artisan/timesheets", "", nil).Items()) != 1 {
		t.Fatal("worker attendance access")
	}
	performance := "/memberships/" + members[1] + "/performance"
	for _, who := range []ids.ID{owner, workers[1]} {
		res := k.Actor(who, "GET", performance, "", nil)
		view := expect(res, 200)
		att := view["attendance"].(map[string]any)
		reviews := view["reviews"].(map[string]any)
		if att["arrivals"] != 1.0 || att["departures"] != 1.0 || reviews["approved_timesheets"] != 1.0 || reviews["returned_submissions"] != 1.0 || strings.Contains(string(res.Raw), "Site inspection") || strings.Contains(string(res.Raw), path) {
			t.Fatal("incorrect assignment or review counts", view)
		}
	}
	expect(k.Actor(workers[0], "GET", performance, "", nil), 404)
	expect(k.Actor(buyer, "GET", performance, "", nil), 403) // Marketplace identity alone has no local session.
	outsider := k.Account("other-supervisor@example.test")
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", outsider)
	expect(k.Actor(outsider, "GET", performance, "", nil), 404)
	if compensation {
		exerciseCrewCompensation(t, k, owner, workers[1], workers[0], session, ids.MustParse(workspace), ids.MustParse(path), ids.MustParse(strings.TrimSuffix(strings.TrimPrefix(review, "/artisan/timesheets/"), "/review")), lost)
		return
	}
	// A separate 20-person quote requires every verified shift. No private shift IDs leave the company.
	service := ids.New()
	exec(`WITH original AS (SELECT t.service_id FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id WHERE b.id=$1), draft AS (
 INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state)
 SELECT $2,s.workspace_id,s.service_type_id,1,'PUBLISHED' FROM artisan_services s JOIN original o ON o.service_id=s.id RETURNING id)
 INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by)
 SELECT $2,1,schema_version,schema_snapshot,jsonb_set(payload||'{"mode":"QUOTE","price_model":"QUOTE_ONLY","rate_minor":0}', '{attributes,crew_size}','20'),created_by FROM artisan_service_versions v JOIN artisan_service_slots t ON t.service_id=v.service_id JOIN artisan_service_bookings b ON b.slot_id=t.id WHERE b.id=$1`, path, service)
	exec(`INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,digest,admin_case,decision)
 SELECT $2,1,policy_id,category_case_id,repeat('c',64),$3,'KEEP' FROM artisan_service_reviews v JOIN artisan_service_slots t ON t.service_id=v.service_id JOIN artisan_service_bookings b ON b.slot_id=t.id WHERE b.id=$1`, path, service, ids.New())
	job := func(tail string, body any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/job-requests"+tail, ids.New().String(), body)
	}
	demand := domainkit.BuyerDemand{Buyer: buyer, JobDemand: domainkit.JobDemand{Service: service, Revision: 1, Region: "NG-LA", Property: "RESIDENTIAL", Description: "Repair rear wall", Access: "Ground floor", Deadline: time.Now().UTC().Add(8 * time.Hour)}}
	request := expect(job("", demand), 200)["id"].(string)
	checkMatches := func(want bool) {
		t.Helper()
		r := manage("/analytics/recommendations", map[string]any{"workspace_id": workspace, "view": "ARTISAN", "category_key": category})
		items := expect(r, 200)["items"].([]any)
		found := false
		for _, item := range items {
			row := item.(map[string]any)
			if row["action"] != "REVIEW_CREW_WINDOW" {
				continue
			}
			ev := row["evidence"].(map[string]any)
			if ev["required_workers"] != 20.0 || ev["available_workers"].(float64) < 20 || ev["request_id"] != request || ev["recheck_required"] != true || ev["starts_at"] == nil {
				t.Fatalf("invalid crew window %v", ev)
			}
			found = true
		}
		if found != want || strings.Contains(string(r.Raw), shifts[0]) || strings.Contains(string(r.Raw), workers[0].String()) || strings.Contains(string(r.Raw), demand.Description) {
			t.Fatalf("wanted match %v without worker or demand disclosure: %s", want, r.Raw)
		}
	}
	checkMatches(true)
	exec("UPDATE artisan_worker_shifts SET withdrawn_at=now() WHERE id IN ($1,$2)", shifts[1], shifts[2])
	checkMatches(false)
	exec("UPDATE artisan_worker_shifts SET withdrawn_at=NULL WHERE id IN ($1,$2)", shifts[1], shifts[2])
	root := "/artisan/job-requests/" + request
	labour := "/artisan/manpower/requests/" + request
	expect(manage(labour+"/accept", map[string]any{"version": 1}), 200)
	expect(manage(labour+"/accept", map[string]any{"version": 2}), 409)
	expect(manage(root+"/assess", map[string]any{"version": 2, "detail": "Staffed shift"}), 200)
	estimate := domainkit.JobEstimate{Scope: "Repair wall", Exclusions: "Painting", Warranty: "30 days", WarrantyDays: 30, Start: time.Now().UTC().Add(3 * time.Hour), Duration: 30, Zone: "Africa/Lagos", Until: time.Now().UTC().Add(30 * time.Minute), Lines: []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Joint repairs", Unit: "workers", Quantity: 20, Rate: 10000}}}
	proposal := map[string]any{"version": 3, "estimate": estimate, "shift_ids": shifts[:19]}
	expect(manage(labour+"/quote", proposal), 409)
	proposal["shift_ids"] = shifts[:20]
	priced := manage(labour+"/quote", proposal)
	checkMatches(false)
	first := expect(priced, 200)["quotes"].([]any)[0].(map[string]any)
	if first["crew_size"] != float64(20) || strings.Contains(string(priced.Raw), shifts[0]) {
		t.Fatal("crew terms or privacy")
	}
	accept := func() domaintest.Response {
		return job("/"+request+"/accept", domainkit.BuyerJobDecision{Buyer: buyer, JobDecision: domainkit.JobDecision{Version: 4, Digest: first["digest"].(string)}})
	}
	lost.Store(true)
	expect(accept(), 409)
	lost.Store(false)
	booking := expect(accept(), 200)["booking_id"].(string)
	expect(accept(), 404)
	expect(post(workers[19], "/artisan/shifts/"+shifts[19]+"/withdraw", nil), 409)
	expect(manage("/memberships/"+members[0]+"/revoke", map[string]any{"version": 2, "reason": "Staff departed"}), 200)
	verifyRemoved()
	handoverQueue := func() string {
		t.Helper()
		r := k.Actor(owner, "GET", "/employees/handovers", "", nil)
		expect(r, 200)
		for _, raw := range r.Items() {
			row := raw.(map[string]any)
			if row["membership_id"] == members[0] {
				if row["released_shift_count"].(float64) < 1 {
					t.Fatal("departing shift still open")
				}
				return fmt.Sprint(row["open_bookings"])
			}
		}
		t.Fatal("missing departure record")
		return ""
	}
	if !strings.Contains(handoverQueue(), booking) {
		t.Fatal("missing pending booking assignment")
	}
	expect(manage("/employees/"+members[0]+"/handover", map[string]any{"membership_version": 3, "reason": "Replacement was requested"}), 409)
	replace := func(team []string) domaintest.Response {
		return manage("/artisan/bookings/"+booking+"/assign-crew", map[string]any{"version": 2, "shift_ids": team, "reason": "New crew lead"})
	}
	expect(replace(shifts[:20]), 409)
	expect(replace(shifts[1:]), 200)
	if strings.Contains(handoverQueue(), booking) {
		t.Fatal("qualified replacement did not resolve booking")
	}
	var count int
	if err := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM artisan_crew_assignments WHERE booking_id=$1 AND released_at IS NULL", booking).Scan(&count); err != nil || count != 20 {
		t.Fatalf("replacement crew: %d %v", count, err)
	}
	expect(check(workers[0], 8), 404)
	if r := check(owner, 8); r.Status < 400 || r.Status >= 500 {
		t.Fatalf("invalidated code: %s", r.Raw)
	}
	var state string
	if err := k.RT.Pool.QueryRow(ctx, "SELECT visit_state FROM artisan_service_bookings WHERE id=$1 AND version=8", path).Scan(&state); err != nil || state != "SCHEDULED" {
		t.Fatalf("handover: %s %v", state, err)
	}

	project := func(actor ids.ID, tail string, body any) domaintest.Response {
		method, key := "POST", ids.New().String()
		if body == nil {
			method, key = "GET", ""
		}
		return k.ServiceAs(platform.ProfessionalServicesService, serviceauth.Delegation{ActorDomain: platform.DomainProfessionalServices, ActorID: actor}, method, "/vendor-artisan/"+tail, key, body)
	}
	contractor, inspector := plan.Grant.Contractor, plan.Grant.Inspector
	demandProject := domainkit.ProjectRequest{Line: plan.Lines[0].ID, Contract: plan.Grant.Contract, Digest: plan.Digest, Listings: []ids.ID{service}, Region: "NG-LA", PropertyType: "RESIDENTIAL", Access: "Ground floor", Deadline: time.Now().UTC().Add(4 * time.Hour)}
	expect(project(inspector, "artisan/work-packages/requests", demandProject), 404)
	trade := expect(project(contractor, "artisan/work-packages/requests", demandProject), 201)["id"].(string)
	root = "/artisan/job-requests/" + trade
	stale.Store(true)
	jobSourceView(t, k, owner, trade, 409)
	expect(manage(root+"/assess", map[string]any{"version": 1, "detail": "Unapproved plan"}), 409)
	stale.Store(false)
	if a := jobSourceView(t, k, owner, trade, 200); a["source"] != "PROFESSIONAL" || a["approval_by"] != "CONTRACTOR" {
		t.Fatal(a)
	}
	expect(manage(root+"/assess", map[string]any{"version": 1, "detail": "Staffed shift"}), 200)
	proposal["version"] = 2
	proposal["shift_ids"] = shifts[1:]
	estimate.Start = time.Now().UTC().Add(130 * time.Minute)
	estimate.Duration = 40
	offer := func() domaintest.Response { proposal["estimate"] = estimate; return manage(root+"/quotes", proposal) }
	estimate.Lines[0].Unit = "HOUR"
	estimate.Scope = "Whole build"
	expect(offer(), 409)
	estimate.Scope = plan.Lines[0].Specification
	estimate.Lines[0].Quantity = 19
	expect(offer(), 409)
	estimate.Lines[0].Quantity = 20
	estimate.Lines[0].Unit = "DAY"
	expect(offer(), 409)
	estimate.Lines[0].Unit = "HOUR"
	terms := expect(offer(), 200)["quotes"].([]any)[0].(map[string]any)
	decisionProject := domainkit.JobDecision{Version: 3, Digest: terms["digest"].(string)}
	route := "project-supply/" + trade
	expect(project(inspector, route+"/accept", decisionProject), 404)
	stale.Store(true)
	expect(project(contractor, route+"/accept", decisionProject), 409)
	stale.Store(false)
	tradeBooking := expect(project(contractor, route+"/accept", decisionProject), 200)["booking_id"].(string)
	pendingPayable := projectPendingItem(t, k, plan, tradeBooking, decisionProject.Digest)
	expect(project(ids.New(), route, nil), 404)
	const meet = "communications/contexts"
	meeting := map[string]any{"resource_id": tradeBooking, "resource_type": "TRADE"}
	expect(project(inspector, meet, meeting), 404)
	expect(project(contractor, meet, map[string]any{"resource_id": tradeBooking, "resource_type": "JOB"}), 404)
	tradeContext := meet + "/" + expect(project(contractor, meet, meeting), 202)["id"].(string)
	expect(project(inspector, tradeContext, nil), 404)
	expect(project(contractor, tradeContext, nil), 200)
	stale.Store(true)
	expect(project(contractor, tradeContext, nil), 409)
	stale.Store(false)
	visit := expect(project(inspector, route, nil), 200)["visit"].(map[string]any)
	if len(visit["worker_names"].([]any)) != 20 {
		t.Fatal("inspector missing crew")
	}
	grant := domainkit.VisitInput{Version: 1, Code: "feab12341234cdab"}
	visitRoute := "project-supply/" + tradeBooking + "/visit/"
	expect(project(inspector, visitRoute+"authorize", grant), 404)
	expect(project(contractor, visitRoute+"authorize", grant), 409)
	exec("UPDATE artisan_service_slots SET starts_at=now()-interval '1 minute' WHERE id=(SELECT slot_id FROM artisan_service_bookings WHERE id=$1)", tradeBooking)
	expect(project(contractor, visitRoute+"authorize", grant), 200)
	expect(project(contractor, visitRoute+"accept", domainkit.VisitInput{Version: 2}), 404)
	completionPath := "project-supply/contracts/" + plan.Grant.Contract.String() + "/completion?digest=" + plan.Digest
	expect(project(inspector, completionPath, nil), 409)
	var leadShift string
	if e := k.RT.Pool.QueryRow(ctx, "SELECT shift_id::text FROM artisan_crew_assignments WHERE booking_id=$1 AND lead_worker AND released_at IS NULL", tradeBooking).Scan(&leadShift); e != nil {
		t.Fatal(e)
	}
	var lead ids.ID
	for i, shift := range shifts {
		if shift == leadShift {
			lead = workers[i]
		}
	}
	if lead.IsZero() {
		t.Fatal("missing project lead")
	}
	visitPath := "/artisan/bookings/" + tradeBooking + "/visit/"
	expect(post(lead, visitPath+"check-in", domainkit.VisitInput{Version: 2, Code: grant.Code}), 200)
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		if strings.HasSuffix(c.Path, "/download-url") {
			media := strings.TrimSuffix(strings.TrimPrefix(c.Path, "/internal/v1/media/"), "/download-url")
			return 200, map[string]any{"media_id": media, "method": "GET", "url": "https://storage.example.test/" + media, "expires_at": time.Now().UTC().Add(time.Minute)}
		}
		return 200, domainkit.MediaRef{ID: ids.MustParse(strings.TrimPrefix(c.Path, "/internal/v1/media/")), OwnerDomain: "artisan", OwnerType: "BUSINESS", OwnerID: ids.MustParse(workspace), Class: "IMAGE", Classification: "DOMAIN_RESTRICTED", Status: "READY", ScanStatus: "CLEAN"}
	}
	proof := func(purpose string) []ids.ID {
		id := ids.New()
		exec("INSERT INTO vendor_product_uploads(media_id,workspace_id,created_by,purpose,booking_id,field_actor) VALUES($1,$2,$3,$4,$5,$6)", id, workspace, owner, purpose, tradeBooking, lead)
		return []ids.ID{id}
	}
	before, after := proof("SERVICE_BEFORE"), proof("SERVICE_AFTER")
	expect(post(lead, visitPath+"start", domainkit.VisitInput{Version: 3, Detail: "Access and safety checked", Media: before}), 200)
	expect(post(lead, visitPath+"submit", domainkit.VisitInput{Version: 4, Detail: "Masonry work finished and checked", Media: after}), 200)
	submitted := expect(project(inspector, route, nil), 200)["visit"].(map[string]any)
	report := domainkit.VisitInput{Version: 5, Detail: "Inspected the completed repair", Digest: submitted["report_digest"].(string)}
	photo := domainkit.ProjectPhoto{Request: ids.MustParse(trade), Booking: ids.MustParse(tradeBooking), Digest: report.Digest, Phase: "BEFORE"}
	photoPath := "project-supply/evidence"
	inspect := func(actor ids.ID, p domainkit.ProjectPhoto) domaintest.Response {
		return project(actor, photoPath, domainkit.ProjectPhotoScope{Photo: p})
	}
	sourcePhoto := func(service platform.Service, grantID ids.ID) domaintest.Response {
		return k.Service(service, ids.Nil, "POST", "/vendor-artisan/"+photoPath, "", domainkit.ProjectPhotoScope{Photo: photo, Grant: &grantID})
	}
	checkPhoto := func(r domaintest.Response, id ids.ID) {
		t.Helper()
		link := expect(r, 200)["link"].(map[string]any)
		if link["url"] != "https://storage.example.test/"+id.String() {
			t.Fatal("incorrect evidence URL")
		}
	}
	expect(inspect(contractor, photo), 404)
	expect(inspect(ids.New(), photo), 404)
	expect(sourcePhoto(platform.BusinessOperationsService, plan.Grant.ID), 404)
	checkPhoto(inspect(inspector, photo), before[0])
	photo.Phase = "AFTER"
	checkPhoto(inspect(inspector, photo), after[0])
	wrong := photo
	wrong.Digest = strings.Repeat("a", 64)
	expect(inspect(inspector, wrong), 404)
	wrong = photo
	wrong.Index = 1
	expect(inspect(inspector, wrong), 404)
	expect(project(contractor, visitRoute+"accept", report), 404)
	expect(project(inspector, visitRoute+"accept", report), 200)
	expect(project(contractor, tradeContext, nil), 404)
	expect(sourcePhoto(platform.IndividualOwnerService, plan.Grant.ID), 404)
	expect(sourcePhoto(platform.BusinessOperationsService, ids.New()), 404)
	checkPhoto(sourcePhoto(platform.BusinessOperationsService, plan.Grant.ID), after[0])
	var inspectorReads, sourceReads int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE access_scope='INSPECTOR' AND actor_ref=$2),count(*) FILTER(WHERE access_scope='PROJECT_SOURCE' AND actor_ref IS NULL)
 FROM artisan_visit_downloads WHERE booking_id=$1 AND grant_ref=$3 AND report_digest=$4 AND expires_at>granted_at`, tradeBooking, inspector, plan.Grant.ID, photo.Digest).Scan(&inspectorReads, &sourceReads); err != nil || inspectorReads != 2 || sourceReads != 1 {
		t.Fatal("missing project receipts", inspectorReads, sourceReads, err)
	}
	if _, err := k.RT.Pool.Exec(ctx, "DELETE FROM artisan_visit_downloads WHERE booking_id=$1", tradeBooking); err == nil {
		t.Fatal("project evidence history removed")
	}
	stale.Store(true)
	expect(inspect(inspector, photo), 409)
	expect(sourcePhoto(platform.BusinessOperationsService, plan.Grant.ID), 409)
	// The source keeps the photographs of works that it accepted, although
	// their contract ended. Nobody else may say so.
	accepted := func(service platform.Service, actor, grantID ids.ID) domaintest.Response {
		return k.Service(service, actor, "POST", "/vendor-artisan/"+photoPath, "", domainkit.ProjectPhotoScope{Photo: photo, Grant: &grantID, Accepted: true})
	}
	checkPhoto(accepted(platform.BusinessOperationsService, ids.Nil, plan.Grant.ID), after[0])
	expect(accepted(platform.BusinessOperationsService, ids.Nil, ids.New()), 404)
	expect(accepted(platform.IndividualOwnerService, ids.Nil, plan.Grant.ID), 404)
	expect(project(inspector, photoPath, domainkit.ProjectPhotoScope{Photo: photo, Accepted: true}), 404)
	stale.Store(false)
	final := expect(project(inspector, completionPath, nil), 200)
	evidence := final["lines"].([]any)[0].(map[string]any)
	cover, ok := evidence["workmanship"].(map[string]any)
	if !ok || len(cover) != 5 || cover["terms"] != estimate.Warranty || cover["booking_id"] != tradeBooking || cover["warranty_id"] == nil {
		t.Fatal("missing approved project warranty", cover)
	}
	starts, se := time.Parse(time.RFC3339Nano, cover["starts_at"].(string))
	ends, ee := time.Parse(time.RFC3339Nano, cover["ends_at"].(string))
	if se != nil || ee != nil || ends.Sub(starts) != time.Duration(estimate.WarrantyDays)*24*time.Hour {
		t.Fatal("warranty dates differ from quote")
	}
	covered := expect(project(contractor, route, nil), 200)["visit"].(map[string]any)["workmanship"].(map[string]any)
	if covered["warranty_id"] != cover["warranty_id"] || covered["terms"] != cover["terms"] || covered["claims"] != nil {
		t.Fatal("incorrect warranty projection")
	}
	if evidence["booking_id"] != tradeBooking || evidence["evidence_digest"] != report.Digest {
		t.Fatal(final)
	}
	t.Run("inspected_trade_scoped_project_earnings", func(t *testing.T) {
		projectAcceptedPayee(t, k, finance, plan, final, owner, pendingPayable, 1)
	})
	t.Run("inspected_trade_cannot_create_direct_customer_earnings", func(t *testing.T) {
		// Use the accepted version and the stepped-up owner. The inspector's
		// acceptance is evidence for the source, not a buyer's payment consent.
		var version int64
		err := k.RT.Pool.QueryRow(ctx, `SELECT b.version FROM project_supply_requests p
 JOIN artisan_job_requests j ON j.id=p.job_id JOIN artisan_service_bookings b ON b.id=j.booking_id
 WHERE p.contract_id=$1 AND p.grant_id=$2 AND p.digest=$3 AND p.line_id=$4 AND p.inspector=$5
 AND p.kind='TRADE' AND b.id=$6 AND b.visit_state='COMPLETED' AND b.report_digest=$7`,
			plan.Grant.Contract, plan.Grant.ID, plan.Digest, plan.Lines[0].ID, inspector, tradeBooking, report.Digest).Scan(&version)
		if err != nil {
			t.Fatalf("missing accepted project trade: %v", err)
		}
		denied := manage("/artisan/bookings/"+tradeBooking+"/earnings", map[string]int64{"version": version})
		if denied.Status != 409 || !strings.Contains(string(denied.Raw), "BOOKING_PAYMENT_CHANGED") {
			t.Fatalf("project booking treated as direct payment: HTTP %d %s", denied.Status, denied.Raw)
		}
		var charged bool
		if err = k.RT.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM artisan_booking_payments WHERE booking_id=$1)", tradeBooking).Scan(&charged); err != nil || charged {
			t.Fatalf("unexpected project booking earnings %v: %v", charged, err)
		}
	})

}
