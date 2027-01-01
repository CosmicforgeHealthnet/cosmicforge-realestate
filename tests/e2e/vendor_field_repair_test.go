package e2e

import (
	"bytes"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type plumbingEmployee struct {
	token, member, shift string
}

func (j *plumbingJourney) staffShift(name, email string) plumbingEmployee {
	t := j.t
	t.Helper()
	var worker plumbingEmployee
	worker.member = j.request(j.owner, "POST", providerPrefix+"/workspaces/"+j.workspace+"/invitations", map[string]any{"email": email, "permissions": []string{"ARTISAN_FIELD"}}, 201)["id"].(string)
	worker.token, _ = j.codeSignUp(providerPrefix, email)
	j.request(worker.token, "POST", providerPrefix+"/invitations/"+worker.member+"/accept", map[string]int{"version": 1}, 200)
	credential := func(kind string) ids.ID {
		raw := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(name+" "+kind+" fixture\n"), 50)...)
		return j.upload(worker.token, "VERIFICATION_DOCUMENT", kind+".pdf", "application/pdf", raw, map[string]any{"document_type": kind, "access_classification": "DOMAIN_RESTRICTED"})
	}
	path := providerPrefix + "/memberships/" + worker.member
	check := j.request(worker.token, "POST", path+"/qualifications", map[string]any{
		"worker_name": name, "category_key": plumbingCategory, "identity_media_id": credential("NATIONAL_ID"), "credential_media_id": credential("PROFESSIONAL_LICENSE"),
	}, 202)
	now := time.Now().UTC()
	shift := map[string]any{"qualification_id": check["id"], "region": "NG-LA", "starts_at": now.Add(-15 * time.Minute), "ends_at": now.Add(8 * time.Hour)}
	eventually(t, 60*time.Second, "verified plumbing qualification", func() bool {
		resp := send(t, "POST", j.gateway+path+"/shifts", worker.token, "", shift, ids.New().String())
		if resp.status == 409 {
			return false
		}
		worker.shift = j.checked(resp, 201)["id"].(string)
		return worker.shift != ""
	})
	j.request(worker.token, "POST", path+"/shifts", shift, 409)
	return worker
}

func (j *plumbingJourney) staffedRepair(request string) {
	t := j.t
	job := providerPrefix + "/artisan/job-requests/" + request
	j.request(j.owner, "POST", job+"/assess", map[string]any{"version": 1, "detail": "Quote permanent pipe repair"}, 200)
	now := time.Now().UTC()
	estimate := domainkit.JobEstimate{Scope: "Replace leaking pipe section", Exclusions: "Full network rerouting", Warranty: "30 days", WarrantyDays: 30, Start: now.Add(5 * time.Hour), Zone: "Africa/Lagos", Duration: 60, Until: now.Add(time.Hour), Lines: []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Replace and test pipe", Unit: "job", Quantity: 1, Rate: 100000}}}
	estimate.Steps = []string{"Replace pipe", "Test pressure"}
	extended := estimate
	extended.Scope = "Replace leaking section and adjacent union"
	extended.Lines = []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Replace and test pipe and union", Unit: "job", Quantity: 1, Rate: 125000}}
	proposal := j.request(j.owner, "POST", job+"/quotes", map[string]any{"version": 2, "estimate": extended, "alternatives": []domainkit.JobEstimate{estimate}}, 200)
	options := proposal["quotes"].([]any)
	if len(options) != 2 || options[1].(map[string]any)["option_number"] != float64(2) {
		t.Fatal("missing comparison group")
	}
	digest := options[1].(map[string]any)["digest"]
	accepted := j.request(j.buyer, "POST", buyerPrefix+"/service-requests/"+request+"/accept", map[string]any{"version": 3, "digest": digest}, 200)
	if accepted["accepted_quote_digest"] != digest {
		t.Fatal("alternative selection did not bind the exact quote")
	}
	id := accepted["booking_id"].(string)
	owner := providerPrefix + "/artisan/bookings/" + id
	field := providerPrefix + "/artisan/jobs/" + id
	visit := owner + "/visit/"
	customer := buyerPrefix + "/service-bookings/" + id + "/visit/"
	first := j.staffShift("Dani Ellis", "first-plumber@example.test")
	lead := j.staffShift("Robin West", "lead-plumber@example.test")
	j.visitWindow(id, false)
	assign := func(version int, worker plumbingEmployee, status int) {
		t.Helper()
		j.request(j.owner, "POST", owner+"/assign-crew", map[string]any{"version": version, "shift_ids": []string{worker.shift}, "reason": "Dispatch verified plumber"}, status)
	}
	assign(1, first, 200)
	replaced, closed := j.memberGrants(id, first, lead)
	oldCode := "ab1234567890cd12"
	j.request(j.buyer, "POST", customer+"authorize", map[string]any{"version": 2, "code": oldCode}, 200)
	j.request(j.owner, "POST", providerPrefix+"/memberships/"+first.member+"/revoke", map[string]any{"version": 2, "reason": "Lead no longer available"}, 200)
	assign(4, first, 409)
	assign(4, lead, 200)
	replaced()
	j.request(first.token, "GET", field+"/field-status", nil, 404)
	j.request(lead.token, "POST", field+"/triage-evidence", map[string]int{"version": 5, "index": 0}, 404)
	for actor, status := range map[string]int{first.token: 404, j.owner: 404, lead.token: 409} {
		j.request(actor, "POST", visit+"check-in", map[string]any{"version": 5, "code": oldCode}, status)
	}
	device := ids.New()
	grant := j.request(lead.token, "POST", field+"/offline-grants", map[string]any{"version": 5, "device_id": device}, 201)
	note := map[string]any{"grant_id": grant["id"], "device_id": device, "operation_id": ids.New(), "version": 5, "kind": "PROGRESS", "observed_at": time.Now().UTC(), "detail": "Supplies unloaded"}
	syncNote := func(status int) map[string]any {
		return j.request(lead.token, "POST", field+"/offline-sync", note, status)
	}
	arrival := j.request(lead.token, "POST", field+"/offline-sync", map[string]any{"grant_id": grant["id"], "device_id": device, "operation_id": ids.New(), "version": 5, "kind": "CHECK_IN", "observed_at": time.Now().UTC()}, 202)
	if arrival["status"] != "PENDING" || arrival["received_at"] == nil {
		t.Fatal("offline arrival acquired authority")
	}
	firstNote := syncNote(201)
	if syncNote(200)["id"] != firstNote["id"] {
		t.Fatal("offline replay duplicated progress")
	}
	note["detail"] = "Conflicting copy"
	syncNote(409)
	code := "ab1234567890cd34"
	j.request(j.buyer, "POST", customer+"authorize", map[string]any{"version": 5, "code": code}, 200)
	note["operation_id"] = ids.New()
	conflict := syncNote(202)
	if conflict["status"] != "CONFLICT" {
		t.Fatal("stale progress was applied", conflict)
	}
	j.request(j.owner, "POST", field+"/offline-review", map[string]any{"record_id": conflict["id"], "decision": "DISMISSED", "reason": "Older supply note already recorded"}, 200)
	j.request(lead.token, "POST", visit+"check-in", map[string]any{"version": 6, "code": code}, 200)
	j.request(lead.token, "POST", visit+"check-in", map[string]any{"version": 7, "code": code}, 409)
	// The arrival reaches the customer, and nobody else.
	const alerts = buyerPrefix + "/service-booking-alerts"
	eventually(t, 60*time.Second, "notice of the arrival", func() bool {
		return strings.Contains(asText(j.request(j.buyer, "GET", alerts, nil, 200)), "CHECKED_IN")
	})
	if s := asText(j.request(j.other, "GET", alerts, nil, 200)); strings.Contains(s, "CHECKED_IN") {
		t.Fatal("somebody else reads the notice", s)
	}
	j.privateRepairEvidence(field, first.token, lead.token)
	matched := false
	for _, row := range j.request(j.owner, "GET", field+"/field-status", nil, 200)["records"].([]any) {
		rec := row.(map[string]any)
		if rec["id"] == arrival["id"] && rec["status"] == "MATCHED" && rec["decided_at"] != nil {
			matched = true
		}
	}
	if !matched {
		t.Fatal("live code did not reconcile the pending arrival")
	}
	stop := j.request(lead.token, "POST", field+"/stop-work", map[string]string{"reason": "Standing water obstructs access"}, 200)
	syncNote(409)
	resolve := map[string]any{"stop_id": stop["id"], "version": 8, "reason": "Site cleared and emergency valve isolated"}
	j.request(lead.token, "POST", field+"/clear-stop", resolve, 409)
	j.request(j.owner, "POST", field+"/clear-stop", resolve, 200)
	syncNote(409)
	actor := *j.providerJourney
	actor.owner = lead.token
	before := actor.workspaceUpload("pipe-before.png", "SERVICE_BEFORE", "", "", id)
	start := map[string]any{"version": 9, "detail": "Check replacement pipe length", "media_ids": []string{before}}
	j.request(lead.token, "POST", visit+"start", start, 409)
	j.request(lead.token, "POST", field+"/safety-check", map[string]any{"version": 9, "ppe_checked": true, "hazards_controlled": true, "permits_checked": true}, 200)
	j.request(lead.token, "POST", visit+"start", start, 200)
	receipt := actor.workspaceUpload("pipe-receipt.png", "SERVICE_DURING", "", "", id)
	work := domainkit.VisitWork{Receipt: true, Steps: []domainkit.WorkStep{{Name: "Replace pipe", Status: "DONE"}, {Name: "Test pressure", Status: "PENDING"}}, Materials: []domainkit.WorkMaterial{{Name: "Pipe", Unit: "metres", Supplied: 3, Used: 2, Remaining: 1}}}
	j.request(lead.token, "POST", field+"/progress", map[string]any{"version": 10, "detail": "Replaced pipe and recorded receipt", "media_ids": []string{receipt}, "work": work}, 200)
	after := actor.workspaceUpload("pipe-after.png", "SERVICE_AFTER", "", "", id)
	submit := map[string]any{"version": 11, "detail": "Pipe replaced and tested", "media_ids": []string{after}, "work": work}
	j.request(lead.token, "POST", visit+"submit", submit, 400)
	work.Steps[1].Status = "DONE"
	work.Receipt = false
	work.Cleanup = "Removed damaged section and fittings"
	work.TestResult = "No leakage on pressure test"
	submit["work"] = work
	j.request(lead.token, "POST", visit+"submit", submit, 200)
	j.reviewEvidence(id, 11)
	j.reviewEvidence(id, 12)
	j.request(j.owner, "POST", owner+"/earnings", map[string]int{"version": 12}, 409)
	var jobs struct{ Items []domainkit.Appointment }
	mustStatus(t, j.asUser(j.buyer, "GET", buyerPrefix+"/service-bookings", nil, ""), 200).data(t, &jobs)
	for _, job := range jobs.Items {
		if job.ID.String() == id && job.Visit.State == "SUBMITTED" && job.Visit.ReportDigest != "" {
			j.request(j.buyer, "POST", customer+"accept", map[string]any{"version": 12, "digest": job.Visit.ReportDigest, "detail": "Permanent pipe repair accepted"}, 200)
			closed()
			mustStatus(t, j.asUser(j.buyer, "GET", buyerPrefix+"/service-bookings", nil, ""), 200).data(t, &jobs)
			var acceptedRecord bool
			for _, updated := range jobs.Items {
				if updated.ID.String() != id {
					continue
				}
				c := updated.Visit.Certificate
				if c != nil && c.Kind == "ARTISAN_WORK_RECORD" && c.ReportDigest == job.Visit.ReportDigest && c.Version == 13 && c.BookingDigest == updated.Digest {
					acceptedRecord = true
				}
			}
			if !acceptedRecord {
				t.Fatal("missing accepted, scoped work record")
			}
			j.collectVisit(id, 13, 100000, 0, 101000)
			j.supportCase(id)
			return
		}
	}
	t.Fatal("missing replacement worker submission")
}
