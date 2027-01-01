package e2e

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

const plumbingCategory = "artisan/plumbing-water-sanitation/plumbing"
const plumbingType = "f0482de1-fcd3-5848-ba56-491d87900b04"

type plumbingJourney struct {
	*providerJourney
	buyerID                                        ids.ID
	buyer, other, emergency, followUp, maintenance string
}

func TestVendorEmergencyAndRecurringRealProcess(t *testing.T) {
	j := plumbingJourney{providerJourney: startProviderTest(t, []string{"ARTISAN"}, "ARTISAN_SERVICE", "ARTISAN_RECURRING")}
	j.buyer, j.buyerID = j.domainUser(platform.DomainMarketplace, "service-customer@example.test")
	j.other, _ = j.domainUser(platform.DomainMarketplace, "other-service-customer@example.test")
	j.registerTrade()
	j.priceComponents()
	t.Log("J30 emergency attendance and separately authorized follow-up")
	followUp := j.emergencyRepair()
	t.Log("J31 recurring maintenance and missed occurrence recovery")
	j.recurringMaintenance()
	t.Log("J29 and J33 licensed crew handover on the permanent repair")
	j.staffedRepair(followUp)
}

func (j *plumbingJourney) registerTrade() {
	t := j.t
	t.Helper()
	workspace := providerPrefix + "/workspaces/" + j.workspace
	j.request(j.owner, "PATCH", workspace, map[string]any{"expected_version": 1, "legal_name": "Water Works Limited", "registration_country": "NG", "registration_registry": "CAC", "registration_number": "RC-PLUMB-9881"}, 200)
	cert := j.workspaceDocument("plumber-reg.pdf", "", "", "")
	id, _ := j.submitProof(map[string]any{"requirement_key": "BUSINESS_REGISTRATION", "media_ids": []string{cert}})
	cases := providerPrefix + "/verification-cases/"
	if j.request(j.owner, "POST", cases+id+"/refresh", nil, 200)["registry_status"] != "REGISTERED" {
		t.Fatal("company registration missing")
	}
	flow := providerPrefix + "/onboarding/" + j.flow
	j.request(j.owner, "PUT", flow+"/role-details/ARTISAN", map[string]any{"expected_version": 1, "details": map[string]any{"regions": []string{"NG-LA"}, "categories": []string{plumbingCategory}}}, 200)
	j.request(j.owner, "POST", flow+"/submit", nil, 202)
	doc := j.workspaceDocument("plumber-eligibility.pdf", "CATEGORY_ELIGIBILITY", "ARTISAN", plumbingCategory)
	check, _ := j.submitProof(map[string]any{"requirement_key": "CATEGORY_ELIGIBILITY", "role": "ARTISAN", "category_key": plumbingCategory, "media_ids": []string{doc}})
	review := cases + check + "/eligibility-review"
	j.request(j.owner, "POST", review, nil, 200)
	j.decideCase(j.openCase("PROVIDER_ELIGIBILITY", "provider-category:"+check), "APPROVED")
	j.request(j.owner, "POST", review, nil, 200)

	const root = "/vendor-artisan/categories/"
	rule := j.admin(false, root+"drafts", map[string]any{
		"category_type_id": plumbingType, "role": "ARTISAN", "schema_version": 1, "version": 1, "effective_at": time.Now().UTC().Add(-time.Minute),
		"listing_modes": []string{"BOOKING", "RECURRING", "QUOTE", "EMERGENCY"}, "conditions": []string{}, "required_proofs": []string{"LEGAL", "CATEGORY", "CERTIFICATION"},
	}, 201)
	policy := rule["id"].(string)
	j.admin(false, root+policy+"/submit", map[string]any{"digest": rule["digest"]}, 200)
	j.admin(true, root+policy+"/approve", map[string]any{"digest": rule["digest"], "rationale": "Reviewed the plumbing eligibility and licence requirements"}, 200)
	mustStatus(t, adminRequest(t, j.gateway, j.supervisor, "POST", root+policy+"/publish", nil, "", ids.New().String()), 200)

	publish := func(scope, mode, model string, rate int) string {
		t.Helper()
		cert := j.workspaceDocument(mode+"-plumbing.pdf", "SERVICE_QUALIFICATION", "", "")
		root := providerPrefix + "/artisan/services"
		service := j.request(j.owner, "POST", root, map[string]any{
			"workspace_id": j.workspace, "service_type_id": plumbingType, "schema_version": 1, "scope": scope, "exclusions": "Structural work",
			"materials": "Labour only", "booking_conditions": "Clear access to pipe", "warranty_terms": "Workmanship for 30 days", "price_model": model, "rate_minor": rate, "currency": "NGN", "capacity": 1, "service_areas": []string{"NG-LA"}, "mode": mode,
			"attributes": map[string]any{"property_type": []string{"RESIDENTIAL"}, "pricing_model": model, "duration_minutes": 60, "crew_size": 1, "materials_included": false, "emergency_available": mode == "EMERGENCY", "recurring_available": mode == "BOOKING", "warranty_days": 30, "qualification_refs": []string{cert}},
		}, 201)["id"].(string)
		v := map[string]int{"version": 1}
		j.request(j.owner, "POST", root+"/"+service+"/submit", v, 200)
		j.decideCase(j.openCase("MODERATION", "artisan-service:"+service+":1:"+policy), "KEEP")
		j.request(j.owner, "POST", root+"/"+service+"/publish", v, 200)
		return service
	}
	j.emergency = publish("Emergency leak response", "EMERGENCY", "CALLOUT", 150000)
	j.followUp = publish("Permanent pipe repairs", "QUOTE", "QUOTE_ONLY", 0)
	j.maintenance = publish("Leak detection and maintenance", "BOOKING", "FIXED", 150000)
}

func (j *plumbingJourney) priceComponents() {
	a := j.policyAdmins()
	policy := hotelPolicyDraft("plumbing-service-v1", time.Now().UTC().Add(-time.Hour))
	policy["policy_key"], policy["contract_type"], policy["product"] = "ARTISAN_SERVICE", "VISIT", "SERVICE"
	policy["release_conditions"] = []string{"ACCEPTANCE"}
	policy["evidence_services"] = []string{string(platform.MarketplaceService)}
	rule := func(bearer string, bps int) []any {
		var out []any
		for _, component := range []string{"LABOUR", "CALL_OUT"} {
			out = append(out, map[string]any{"component": component, "bearer": bearer, "base": "COMPONENT_GROSS", "contract_ref": "plumbing-fixture", "rate": map[string]any{"bps": bps, "rounding": "DOWN"}})
		}
		return out
	}
	fees, taxes := rule("BENEFICIARY", 200), rule("PAYER", 100)
	policy["component_fees"], policy["component_taxes"] = fees, taxes
	id, version := a.draftAndSubmit(j.crossEnv, policy)
	a.approve(j.crossEnv, a.approver, a.approverMFA, id, version)
	mustStatus(j.t, a.call(j.crossEnv, a.author, "POST", "/financial-policies/"+id.String()+"/activate", map[string]any{}, ""), 200)
	// Every accepted occurrence needs separate buyer consent. The policy
	// cannot include the emergency call-out component for a service period.
	policy["policy_key"], policy["contract_type"], policy["version"] = "ARTISAN_RECURRING", "SERVICE_PERIOD", "plumbing-period-v1"
	policy["component_fees"], policy["component_taxes"] = fees[:1], taxes[:1]
	id, version = a.draftAndSubmit(j.crossEnv, policy)
	a.approve(j.crossEnv, a.approver, a.approverMFA, id, version)
	mustStatus(j.t, a.call(j.crossEnv, a.author, "POST", "/financial-policies/"+id.String()+"/activate", map[string]any{}, ""), 200)
}

func (j *plumbingJourney) emergencyRepair() string {
	t := j.t
	const root = buyerPrefix + "/service-requests"
	const work = providerPrefix + "/artisan/job-requests/"
	listing := j.request(j.buyer, "GET", buyerPrefix+"/catalogue/services/"+j.emergency, nil, 200)
	if listing["incident"] != "PIPE_LEAK" || listing["response_target_minutes"] != 15.0 || listing["rate_minor"] != 150000.0 || listing["public_emergency_guidance"] == nil {
		t.Fatal("missing emergency terms", listing)
	}
	check := map[string]any{"incident": "PIPE_LEAK", "immediate_danger": "NO", "hazard_present": "NO", "safe_access": "YES"}
	calm := j.request(j.buyer, "POST", root+"/safety-check", check, 200)
	check["immediate_danger"] = "YES"
	if danger := j.request(j.buyer, "POST", root+"/safety-check", check, 200); danger["step"] == calm["step"] || danger["step"] != "PUBLIC_EMERGENCY" {
		t.Fatal("the advice does not depend on the danger", calm, danger)
	}
	j.request(j.buyer, "POST", root+"/safety-check", map[string]any{"incident": "PIPE_LEAK", "contact": "private"}, 400)
	j.scopeQuestions()
	now := time.Now().UTC()
	request := domainkit.JobDemand{Service: ids.MustParse(j.emergency), Revision: 1, Region: "NG-LA", Property: "RESIDENTIAL", Description: "Repair leaking pipe", Access: "Ground floor", Budget: 180000, Deadline: now.Add(4 * time.Hour), Urgent: &domainkit.UrgentRepair{Incident: "PIPE_LEAK", Callout: 150000}}
	j.request(j.buyer, "POST", root, request, 409)
	request.Urgent.Safe = true
	request.Urgent.Incident = "BLOCKED_DRAIN"
	j.request(j.buyer, "POST", root, request, 409)
	request.Urgent.Incident = "PIPE_LEAK"
	const dispatch = providerPrefix + "/artisan/emergency/availability"
	if current := j.request(j.owner, "GET", dispatch+"?service_id="+j.emergency, nil, 200); current["state"] != "LISTING" || current["version"] != 0.0 {
		t.Fatal("unexpected initial emergency availability")
	}
	pause := map[string]any{"service_id": j.emergency, "service_version": 1, "expected_version": 0, "state": "PAUSED"}
	j.request(j.owner, "PUT", dispatch, pause, 200)
	j.request(j.buyer, "GET", buyerPrefix+"/catalogue/services/"+j.emergency, nil, 404)
	j.request(j.buyer, "POST", root, request, 409)
	window := map[string]any{"service_id": j.emergency, "service_version": 1, "expected_version": 1, "state": "AVAILABLE", "regions": []string{"NG-LA"}, "starts_at": now.Add(-time.Minute), "ends_at": now.Add(3 * time.Hour)}
	if live := j.request(j.owner, "PUT", dispatch, window, 200); live["state"] != "AVAILABLE" || live["version"] != 2.0 {
		t.Fatal("missing emergency window")
	}
	j.request(j.owner, "PUT", dispatch, pause, 409)
	j.activityEmail(false)
	first := j.request(j.buyer, "POST", root, request, 200)
	j.suppressedAlert(first["id"].(string))
	declined := j.request(j.owner, "POST", work+first["id"].(string)+"/decline", map[string]any{"version": 1, "detail": "No worker available within the response window"}, 200)
	if declined["dispatch"].(map[string]any)["escalation"] != "DECLINED" {
		t.Fatal("missing escalation", declined)
	}
	opened := j.requestDuringOutage(request)
	id := opened["id"].(string)
	d := opened["dispatch"].(map[string]any)
	if d["cap_minor"] != 180000.0 || d["callout_minor"] != 150000.0 || d["estimated_arrival_at"] != nil || d["respond_by"] == nil {
		t.Fatal("dispatch did not bind published terms", d)
	}
	j.request(j.owner, "POST", work+id+"/assess", map[string]any{"version": 1, "detail": "Assess temporary isolation and repair"}, 200)
	q := domainkit.JobEstimate{Scope: "Temporary repair and follow-up review", Exclusions: "Full replacement", Warranty: "30 days", WarrantyDays: 30, Start: now.Add(30 * time.Minute), Zone: "Africa/Lagos", Duration: 30, Until: now.Add(8 * time.Minute), Lines: []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Repairs", Unit: "job", Quantity: 1, Rate: 31000}, {Kind: "CALL_OUT", Description: "Published callout", Unit: "visit", Quantity: 1, Rate: 150000}}}
	quote := func(status int) map[string]any {
		return j.request(j.owner, "POST", work+id+"/quotes", map[string]any{"version": 2, "estimate": q}, status)
	}
	quote(409)
	q.Lines[0].Rate = 20000
	q.Lines[1].Rate = 149999
	quote(409)
	q.Lines[1].Rate = 150000
	priced := quote(200)
	d = priced["dispatch"].(map[string]any)
	if d["eta_source"] != "PROVIDER_ESTIMATE" || d["estimated_arrival_at"] == nil || d["approved_minor"] != 0.0 {
		t.Fatal("unapproved estimate", d)
	}
	consent := map[string]any{"version": 3, "digest": priced["quotes"].([]any)[0].(map[string]any)["digest"]}
	j.request(j.other, "POST", root+"/"+id+"/accept", consent, 404)
	confirmed := j.request(j.buyer, "POST", root+"/"+id+"/accept", consent, 200)
	if confirmed["dispatch"].(map[string]any)["approved_minor"] != 170000.0 {
		t.Fatal("accepted estimate", confirmed)
	}
	booking := confirmed["booking_id"].(string)
	pause["expected_version"] = 2
	j.request(j.owner, "PUT", dispatch, pause, 200)
	j.request(j.buyer, "POST", root, request, 409)
	j.request(j.owner, "POST", providerPrefix+"/artisan/services/"+j.maintenance+"/slots", map[string]any{"version": 1, "region": "NG-LA", "starts_at": q.Start, "time_zone": "Africa/Lagos"}, 409)
	parent := ids.MustParse(booking)
	follow := domainkit.JobDemand{Service: ids.MustParse(j.followUp), Revision: 1, Region: "NG-LA", Property: "RESIDENTIAL", Description: "Quote a permanent replacement", Access: "Ground floor", Deadline: now.AddDate(0, 0, 7), FollowUp: &parent}
	j.request(j.buyer, "POST", root, follow, 404)
	j.stepUp()
	j.fieldVisit(booking, 1, true)
	j.collectVisit(booking, 15, 25000, 150000, 176750)
	j.request(j.other, "POST", root, follow, 404)
	intake := j.permanentRepairTriage(follow)
	j.request(j.other, "POST", root, intake, 422)
	next := j.request(j.buyer, "POST", root, intake, 200)
	j.request(j.buyer, "POST", root, intake, 409)
	var jobs struct{ Items []domainkit.JobRequest }
	mustStatus(t, j.asUser(j.buyer, "GET", root, nil, ""), 200).data(t, &jobs)
	for _, job := range jobs.Items {
		if job.ID.String() == id {
			v := job.Dispatch
			if v == nil || v.Approved != 175000 || v.Visit != "COMPLETED" || v.Report == "" || v.FollowUp == nil || v.FollowUp.String() != next["id"] || v.ETA != nil {
				t.Fatal("missing intervention record", v)
			}
			return next["id"].(string)
		}
	}
	t.Fatal("missing approved emergency request")
	return ""
}

// scopeQuestions is a request that is talked about before a price, and then
// withdrawn. Contact details do not pass, and a stranger sees nothing.
func (j *plumbingJourney) scopeQuestions() {
	t := j.t
	t.Helper()
	const root = buyerPrefix + "/service-requests"
	preview := buyerPrefix + "/services/" + j.maintenance + "/price-preview?region=NG-LA&property_type=RESIDENTIAL"
	j.request(j.buyer, "GET", preview+"&service_version=2", nil, 409)
	if v := j.request(j.buyer, "GET", preview+"&service_version=1", nil, 200); v["binding"] != false || v["estimate_minor"] != 150000.0 {
		t.Fatal("price preview", v)
	}
	demand := domainkit.JobDemand{Service: ids.MustParse(j.followUp), Revision: 1, Region: "NG-LA", Property: "RESIDENTIAL", Description: "Replace the kitchen union", Access: "Ground floor", Deadline: time.Now().UTC().AddDate(0, 0, 5)}
	id := j.request(j.buyer, "POST", root, j.permanentRepairTriage(demand), 200)["id"].(string)
	path := root + "/" + id
	question := map[string]any{"version": 1, "topic": "MATERIALS", "detail": "Is the union made of brass?"}
	j.request(j.other, "POST", path+"/clarify", question, 404)
	j.request(j.other, "GET", path+"/clarifications", nil, 404)
	j.request(j.buyer, "POST", path+"/clarify", map[string]any{"version": 1, "topic": "MATERIALS", "detail": "Call me on 0803 123 4567"}, 400)
	asked := j.request(j.buyer, "POST", path+"/clarify", question, 200)
	j.request(j.buyer, "POST", path+"/clarify", question, 409)
	j.request(j.owner, "POST", providerPrefix+"/artisan/job-requests/"+id+"/clarify", map[string]any{"version": asked["version"], "topic": "MATERIALS", "detail": "Yes, brass with a new seal", "question_id": asked["id"]}, 200)
	said := j.request(j.buyer, "GET", path+"/clarifications", nil, 200)["items"].([]any)
	if len(said) != 2 || said[0].(map[string]any)["kind"] != "QUESTION" || said[1].(map[string]any)["kind"] != "ANSWER" {
		t.Fatal("clarifications", said)
	}
	stop := map[string]any{"version": said[1].(map[string]any)["version"], "reason": "The union holds after all"}
	j.request(j.other, "POST", path+"/cancel", stop, 404)
	if v := j.request(j.buyer, "POST", path+"/cancel", stop, 200); v["state"] != "CANCELLED" {
		t.Fatal("withdrawn request", v)
	}
	j.request(j.buyer, "POST", path+"/clarify", map[string]any{"version": 4, "topic": "TIMING", "detail": "Can you still come?"}, 409)
}

// Advance only the appointment window in the disposable test database.
// All authorizations, evidence, status changes and money use service routes.
func (j *plumbingJourney) visitWindow(id string, missed bool) {
	t := j.t
	t.Helper()
	db, e := pgx.Connect(t.Context(), j.dbs[platform.ArtisanService])
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close(t.Context())
	tag, e := db.Exec(t.Context(), `UPDATE artisan_service_slots
 SET starts_at=now()-(CASE WHEN $2 THEN interval '2 hours' ELSE interval '1 minute' END),
 ends_at=CASE WHEN $2 THEN now()-interval '1 hour' ELSE ends_at END
 WHERE id=(SELECT slot_id FROM artisan_service_bookings WHERE id=$1)`, id, missed)
	if e != nil || tag.RowsAffected() != 1 {
		t.Fatal("appointment time fixture", tag, e)
	}
}

func (j *plumbingJourney) fieldVisit(id string, v int, urgent bool) {
	t := j.t
	j.visitWindow(id, false)
	const appointments = buyerPrefix + "/service-bookings"
	owner := providerPrefix + "/artisan/bookings/" + id + "/visit/"
	customer := appointments + "/" + id + "/visit/"
	agreed := ""
	inspect := func() domainkit.Visit {
		var list struct{ Items []domainkit.Appointment }
		mustStatus(t, j.asUser(j.buyer, "GET", appointments, nil, ""), 200).data(t, &list)
		for _, a := range list.Items {
			if a.ID.String() == id {
				agreed = a.Digest
				return a.Visit
			}
		}
		t.Fatal("missing appointment", id)
		return domainkit.Visit{}
	}
	evidence := func(kind string) []string {
		return []string{j.workspaceUpload(kind+"-"+id+".png", "SERVICE_"+kind, "", "", id)}
	}
	code := strings.ReplaceAll(ids.New().String(), "-", "")[:16]
	if urgent {
		// The first code was told to the wrong person and is taken back.
		j.request(j.buyer, "POST", customer+"authorize", map[string]any{"version": v, "code": code}, 200)
		j.request(j.other, "POST", customer+"revoke", map[string]any{"version": v + 1}, 404)
		j.request(j.buyer, "POST", customer+"revoke", map[string]any{"version": v + 1}, 200)
		j.request(j.owner, "POST", owner+"check-in", map[string]any{"version": v + 2, "code": code}, 409)
		code = strings.ReplaceAll(ids.New().String(), "-", "")[:16]
		v += 2
	}
	j.request(j.buyer, "POST", customer+"authorize", map[string]any{"version": v, "code": code}, 200)
	j.request(j.owner, "POST", owner+"check-in", map[string]any{"version": v + 1, "code": code}, 200)
	j.request(j.owner, "POST", owner+"start", map[string]any{"version": v + 2, "media_ids": evidence("BEFORE"), "detail": "Checked access and isolated pipe"}, 200)
	v += 3
	detail := "Pressure test complete, no active leaks"
	if urgent {
		j.request(j.owner, "POST", owner+"pause", map[string]any{"version": v, "detail": "Additional coupling required"}, 200)
		extra := map[string]any{"version": v + 1, "addition_minor": 11000, "detail": "Fit temporary coupling", "media_ids": evidence("CHANGE")}
		j.request(j.owner, "POST", owner+"propose-change", extra, 409)
		// The customer raises the limit, sees the price and says no to it.
		inspect()
		limit := map[string]any{"version": v + 1, "digest": agreed, "detail": "More may be needed", "previous_cap_minor": 180000, "cap_minor": 185000, "authorize_cap": true}
		j.request(j.other, "POST", customer+"raise-cap", limit, 404)
		limit["authorize_cap"] = false
		j.request(j.buyer, "POST", customer+"raise-cap", limit, 409)
		limit["authorize_cap"] = true
		if raised := j.request(j.buyer, "POST", customer+"raise-cap", limit, 200); raised["cap_minor"] != 185000.0 {
			t.Fatal("raised limit", raised)
		}
		j.request(j.buyer, "POST", customer+"raise-cap", limit, 409)
		extra["version"] = v + 2
		j.request(j.owner, "POST", owner+"propose-change", extra, 200)
		refused := map[string]any{"version": v + 3, "detail": "Too much for a coupling", "digest": inspect().Changes[0].Digest}
		j.request(j.other, "POST", customer+"decline-change", refused, 404)
		j.request(j.buyer, "POST", customer+"decline-change", refused, 200)
		v += 3
		extra["version"], extra["addition_minor"], extra["media_ids"] = v+1, 5000, evidence("CHANGE")
		j.request(j.owner, "POST", owner+"propose-change", extra, 200)
		changes := slices.DeleteFunc(inspect().Changes, func(c domainkit.PriceChange) bool { return c.State != "PENDING" })
		if len(changes) != 1 || changes[0].Revised != 175000 {
			t.Fatal("proposed emergency charge", changes)
		}
		j.request(j.buyer, "POST", customer+"approve-change", map[string]any{"version": v + 2, "detail": "Approved temporary repair", "digest": changes[0].Digest}, 200)
		extra["version"], extra["addition_minor"], extra["media_ids"] = v+3, 11000, []string{j.workspaceUpload("second-change.png", "SERVICE_CHANGE", "", "", id)}
		j.request(j.owner, "POST", owner+"propose-change", extra, 409)
		j.request(j.owner, "POST", owner+"resume", map[string]any{"version": v + 3, "detail": "Coupling installed"}, 200)
		v += 4
		detail = "Temporary seal installed and tested. Obtain a new quote for permanent replacement."
	}
	j.request(j.owner, "POST", owner+"submit", map[string]any{"version": v, "media_ids": evidence("AFTER"), "detail": detail}, 200)
	digest := inspect().ReportDigest
	if digest == "" {
		t.Fatal("missing completion report")
	}
	if !urgent {
		j.request(j.buyer, "POST", customer+"rework", map[string]any{"version": v + 1, "detail": "Please check the pressure at the upstairs tap", "digest": digest}, 200)
		before := j.workspaceUpload("revisit-before.png", "SERVICE_BEFORE", "", "", id)
		j.request(j.owner, "POST", owner+"start", map[string]any{"version": v + 2, "media_ids": []string{before}, "detail": "Reopened inspection while on site"}, 200)
		after := j.workspaceUpload("revisit-after.png", "SERVICE_AFTER", "", "", id)
		j.request(j.owner, "POST", owner+"submit", map[string]any{"version": v + 3, "media_ids": []string{after}, "detail": "Both pressure readings recorded"}, 200)
		v += 3
		j.request(j.buyer, "POST", customer+"accept", map[string]any{"version": v + 1, "detail": "Stale report not accepted", "digest": digest}, 409)
		current := inspect().ReportDigest
		if current == "" || current == digest {
			t.Fatal("report unchanged after rework")
		}
		digest = current
	}
	j.request(j.buyer, "POST", customer+"accept", map[string]any{"version": v + 1, "detail": "Report reviewed and visit accepted", "digest": digest}, 200)
}

func (j *plumbingJourney) collectVisit(id string, version, labour, callout, total int) {
	t := j.t
	path := providerPrefix + "/artisan/bookings/" + id
	terms := j.request(j.owner, "POST", path+"/earnings", map[string]int{"version": version}, 200)
	if terms["labour_minor"] != float64(labour) || terms["callout_minor"] != float64(callout) {
		t.Fatal("incorrect visit components", terms)
	}
	buyer := buyerPrefix + "/service-bookings/" + id + "/payment"
	review := j.request(j.buyer, "GET", buyer, nil, 200)
	if review["payment_id"] != terms["payment_id"] || review["amount_minor"] != float64(total) {
		t.Fatal("incorrect taxed quote", review)
	}
	consent := map[string]any{"payment_id": review["payment_id"], "amount_minor": review["amount_minor"], "terms_digest": review["terms_digest"], "authorize": true}
	// Only a visit of the maintenance contract is paid by period.
	if labour == 150000 {
		j.walletPeriod(buyer, id, consent)
	}
	fundProviderCharge(t, j.crossEnv, j.buyer, buyer, consent)
	eventually(t, 90*time.Second, "confirmed visit funding", func() bool { return j.request(j.owner, "GET", path+"/payment", nil, 200)["state"] == "FUNDED" })
	if j.request(j.buyer, "POST", buyer+"/release", consent, 200)["state"] != "RELEASED" {
		t.Fatal("visit payment withheld")
	}
}
