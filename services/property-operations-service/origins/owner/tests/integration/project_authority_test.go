package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestOwnerProjectAuthority(t *testing.T) { exerciseOwnerProject(t, false) }
func TestOwnerProjectHandover(t *testing.T)  { exerciseOwnerProject(t, true) }
func exerciseOwnerProject(t *testing.T, complete bool) {
	h := newHarness(t)
	o := h.register(true)
	other := h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	category, kind := "RESIDENTIAL", "APARTMENT"
	if complete {
		category, kind = "LAND", "RESIDENTIAL_PLOT"
	}
	p := h.propertyOf(o, "3 Project Court", category, kind)
	h.verifyProperty(o, p.ID)
	body := map[string]any{"property_id": p.ID, "contractor_account_id": ids.New(), "inspector_account_id": ids.New(), "scope": "Install irrigation and drainage", "currency": "NGN", "budget_minor": 100000, "expires_at": h.clock.now().Add(48 * time.Hour)}
	if complete {
		appointment, design, otherReport := ids.New(), ids.New(), ids.New()
		if _, e := h.db.Pool.Exec(t.Context(), `INSERT INTO professional_appointments(id,owner_account_id,property_id,purpose,scope,professional_ref,professional_label,status,currency,report_signed,report_media_id,created_at,updated_at)
 VALUES($1,$2,$3,'OTHER','Drainage design',$4,'Site architect','ACCEPTED','NGN',true,$5,now(),now())`, appointment, o.id, p.ID, ids.New(), design); e != nil {
			t.Fatal(e)
		}
		body["design_appointment_id"] = appointment
		h.expect(h.post(o, "/project-authorizations", body), 400, "")
		body["design_report_id"] = otherReport
		h.expect(h.post(o, "/project-authorizations", body), 409, "")
		body["design_report_id"] = design
	}
	r := h.post(o, "/project-authorizations", body)
	h.expect(r, 201, "")
	var pending domainkit.ProjectGrant
	r.data(t, &pending)
	path := "/project-authorizations/" + pending.ID.String()
	signed := func(svc platform.Service, suffix string) result {
		return h.do(call{method: "GET", path: internal + path + suffix, as: svc})
	}
	h.expect(h.get(other, path), 404, "")
	h.expect(signed(platform.ArtisanService, ""), 403, "")
	h.expect(signed(platform.ProfessionalServicesService, ""), 409, "")
	decision := map[string]any{"version": pending.Version, "digest": pending.Digest}
	r = h.post(o, path+"/approve", decision)
	h.expect(r, 200, "")
	h.expect(h.post(o, path+"/approve", decision), 409, "")
	var grant domainkit.ProjectGrant
	r = signed(platform.ProfessionalServicesService, "")
	h.expect(r, 200, "")
	r.data(t, &grant)
	if !grant.Valid(h.clock.now()) || grant.Property != p.ID || grant.Project != pending.Project || h.count("SELECT count(*) FROM owner_project_commitments WHERE grant_id=$1", grant.ID) != 1 {
		t.Fatal("grant or commitment")
	}
	schedule := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: []domainkit.ProjectLine{{ID: ids.New(), Type: ids.New(), Kind: "MATERIAL", Unit: "BAG", Quantity: "10", Ceiling: 100000, Specification: "Cement"}}}
	schedule.Lines[0].Ceiling = 60000
	schedule.Lines[0].InvoiceRequired = true
	schedule.Lines = append(schedule.Lines, domainkit.ProjectLine{ID: ids.New(), Type: ids.New(), Kind: "TRADE", Unit: "HOUR", Quantity: "1", Ceiling: 10000, Specification: "One hour drainage repair"})
	if complete && (grant.DesignAppointment == nil || grant.DesignDigest == "") {
		t.Fatal("missing approved design")
	}
	if !complete {
		schedule.Lines[0].Ceiling = 50000
		schedule.Lines = append(schedule.Lines, domainkit.ProjectLine{ID: ids.New(), Type: ids.New(), Kind: "EQUIPMENT", Specification: "Generator for drainage tests", Quantity: "1", Unit: "HOUR", Ceiling: 10000,
			Equipment: &domainkit.ProjectEquipment{Listing: ids.New(), Revision: 1, Deposit: 2500, Tax: 100, Start: grant.Expires.Add(-36 * time.Hour), Deadline: grant.Expires.Add(-40 * time.Hour)}})
	}
	schedule.Digest = schedule.ComputeDigest()
	var liveSchedule atomic.Value
	liveSchedule.Store(schedule)
	booking := ids.New()
	photo := domainkit.ProjectPhoto{Request: ids.New(), Booking: booking, Digest: strings.Repeat("b", 64), Phase: "AFTER"}
	outcome := domainkit.ProjectOutcome{Grant: grant.ID, Contract: grant.Contract, Schedule: schedule.Digest, DesignDigest: grant.DesignDigest, Currency: grant.Currency, Total: 65000, Lines: []domainkit.ProjectLineOutcome{
		{Line: schedule.Lines[0].ID, Request: ids.New(), Amount: 55000, Evidence: strings.Repeat("a", 64), Orders: 2, Consumed: "9", Waste: "1", Loss: "0", Returned: "0"},
		{Line: schedule.Lines[1].ID, Request: photo.Request, Booking: &booking, Evidence: photo.Digest, Amount: 10000},
	}}
	for _, qty := range []string{"4", "6"} {
		amount := int64(22000)
		if qty == "6" {
			amount = 33000
		}
		outcome.Lines[0].Invoices = append(outcome.Lines[0].Invoices, domainkit.ProjectInvoiceMatch{Invoice: ids.New(), Order: ids.New(), Amount: amount, Quantity: qty, Digest: strings.Repeat("c", 64), Receipt: strings.Repeat("d", 64)})
	}
	if complete {
		start := grant.Expires.Add(-48 * time.Hour)
		outcome.Lines[1].Workmanship = &domainkit.ProjectWorkmanship{ID: ids.New(), Booking: booking, Terms: "Workmanship for 30 days", Start: start, End: start.Add(30 * 24 * time.Hour)}
	}
	outcome.Digest = outcome.ComputeDigest()
	report := domainkit.ProjectHandover{ID: ids.New(), Version: 6, State: "APPROVED", Contractor: grant.Contractor, Inspector: &grant.Inspector, Finding: "Nine bags consumed, one damaged", Summary: "Works complete", Outcome: outcome}
	report.Digest = report.ComputeDigest()
	var forged, unbalanced atomic.Bool
	var defectProof, defectReport atomic.Value
	review := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/v1/professionals/project-contracts/"+grant.Contract.String()+"/defects" && r.Header.Get("Authorization") != "" {
			a := defectProof.Load().(domainkit.DefectAuthority)
			if r.Method == "POST" {
				var in domainkit.ProjectDefectInput
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil || !in.Matches(a) || r.Header.Get("Idempotency-Key") == "" {
					t.Error("unbound project defect command")
				}
				defectReport.Store(in)
			}
			if forged.Load() {
				a.Acceptance = ids.New()
			}
			d := domainkit.ProjectDefect{Report: defectReport.Load().(domainkit.ProjectDefectInput), State: "REPORTED", Version: 1}
			d.Digest = d.ComputeDigest(a)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.ProjectDefects{Scope: a, Items: []domainkit.ProjectDefect{d}}})
			return
		}
		if r.Method == "POST" && r.URL.Path == "/internal/v1/vendor-artisan/project-supply/evidence" {
			var input domainkit.ProjectPhotoScope
			if e := json.NewDecoder(r.Body).Decode(&input); e != nil || input.Grant == nil || *input.Grant != grant.ID || input.Photo != photo || r.Header.Get("Authorization") == "" {
				t.Error("unbound source evidence request")
			}
			link := domainkit.VisitLink{URL: "https://media.example.test/inspection", Expires: h.clock.now().Add(time.Minute)}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"photo": input.Photo, "link": link}})
			return
		}
		if r.Method == "GET" && r.URL.Path == "/internal/v1/professionals/project-contracts/"+grant.Contract.String()+"/handover" && r.Header.Get("Authorization") != "" {
			v := report
			if unbalanced.Load() {
				v.Outcome.Lines = append([]domainkit.ProjectLineOutcome(nil), v.Outcome.Lines...)
				v.Outcome.Lines[0].Invoices = append([]domainkit.ProjectInvoiceMatch(nil), v.Outcome.Lines[0].Invoices...)
				v.Outcome.Lines[0].Invoices[0].Amount++
				v.Outcome.Digest = v.Outcome.ComputeDigest()
				v.Digest = v.ComputeDigest()
			}
			if forged.Load() {
				v.Inspector = &grant.Contractor
				v.Digest = v.ComputeDigest()
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": v})
			return
		}
		if r.Method != "GET" || r.URL.Path != "/internal/v1/professionals/project-contracts/"+grant.Contract.String()+"/schedule" || r.Header.Get("Authorization") == "" {
			t.Error("wrong signed review path")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": liveSchedule.Load()})
	}))
	defer review.Close()
	var err error
	h.app.Service.Projects, err = httpx.NewClient(httpx.ClientConfig{BaseURL: review.URL, Tokens: h.app.Cfg.Identity.Signer, Audience: string(platform.ProfessionalServicesService)})
	if err != nil {
		t.Fatal(err)
	}
	h.app.Service.Suppliers, err = httpx.NewClient(httpx.ClientConfig{BaseURL: review.URL, Tokens: h.app.Cfg.Identity.Signer, Audience: string(platform.ArtisanService)})
	if err != nil {
		t.Fatal(err)
	}
	suffix := "/schedule?digest=" + schedule.Digest
	h.expect(signed(platform.ProfessionalServicesService, suffix), 409, "")
	h.expect(h.get(o, path+"/schedule"), 200, "")
	h.expect(h.post(o, path+"/schedule", map[string]any{"version": 1, "digest": grant.Digest}), 409, "")
	h.expect(h.post(o, path+"/schedule", map[string]any{"version": 1, "digest": schedule.Digest}), 200, "")
	h.expect(signed(platform.ProfessionalServicesService, suffix), 200, "")
	h.expect(signed(platform.ProfessionalServicesService, "/schedule?digest=bad"), 409, "")
	if complete {
		final := path + "/handover"
		evidence := final + "/evidence"
		wrong := photo
		wrong.Booking = ids.New()
		h.expect(h.post(other, evidence, photo), 404, "")
		h.expect(h.post(o, evidence, wrong), 404, "")
		h.expect(h.post(o, evidence, photo), 200, "")
		forged.Store(true)
		h.expect(h.get(o, final), 409, "")
		forged.Store(false)
		unbalanced.Store(true)
		h.expect(h.get(o, final), 409, "")
		unbalanced.Store(false)
		h.expect(h.get(other, final), 404, "")
		h.expect(h.get(o, final), 200, "")
		input := map[string]any{"version": report.Version, "digest": schedule.Digest}
		h.expect(h.post(o, final, input), 409, "")
		input["digest"] = report.Digest
		h.expect(h.post(o, final, input), 200, "")
		h.expect(h.post(o, evidence, photo), 404, "")
		h.expect(h.post(o, final, input), 409, "")
		h.expect(h.post(other, path+"/revoke", map[string]any{"version": grant.Version, "digest": grant.Digest, "reason": "Foreign grant"}), 404, "")
		h.expect(signed(platform.ProfessionalServicesService, suffix), 409, "")
		h.expect(h.post(o, path+"/revoke", map[string]any{"version": grant.Version, "digest": grant.Digest, "reason": "Already accepted"}), 409, "")
		r := h.get(o, final)
		h.expect(r, 200, "")
		var result domainkit.ProjectReceipt
		r.data(t, &result)
		if result.Acceptance == nil || result.Handover.Digest != report.Digest || result.AcceptedAt == nil || len(result.Handover.Outcome.Lines) != 2 || result.Handover.Outcome.Lines[1].Workmanship == nil || *result.Handover.Outcome.Lines[1].Workmanship != *outcome.Lines[1].Workmanship {
			t.Fatal(result)
		}
		h.expect(signed(platform.ArtisanService, "/defect-authority"), 403, "")
		r = signed(platform.ProfessionalServicesService, "/defect-authority")
		h.expect(r, 200, "")
		var a domainkit.DefectAuthority
		r.data(t, &a)
		if a.Handover != report.Digest || a.Acceptance != *result.Acceptance || a.Organization != "" {
			t.Fatal("unbound authority")
		}
		defectProof.Store(a)
		defects := final + "/defects"
		in := domainkit.ProjectDefectInput{Reference: ids.New(), Acceptance: a.Acceptance, Handover: a.Handover, Issue: "Water enters through kitchen roof flashing"}
		h.expect(h.post(other, defects, in), 404, "")
		h.expect(h.post(o, defects, in), 200, "")
		h.expect(h.get(o, defects), 200, "")
		forged.Store(true)
		h.expect(h.get(o, defects), 409, "")
		forged.Store(false)
		h.expect(signed(platform.ProfessionalServicesService, suffix), 409, "")
		assertOwnerAftercare(t, h, o, other, p.ID, final+"/aftercare", result)
		return
	}
	changed := schedule
	changed.Version++
	changed.Lines = append([]domainkit.ProjectLine(nil), schedule.Lines...)
	changed.Variation = &domainkit.ProjectVariation{Previous: schedule.Digest, Reason: "Replace discontinued grade before invitation"}
	changed.Lines[0].Specification = "Substitute sealed cement grade 42.5"
	changed.Lines[0].Quantity = "999"
	changed.Digest = changed.ComputeDigest()
	liveSchedule.Store(changed)
	h.expect(h.post(o, path+"/schedule", map[string]any{"version": changed.Version, "digest": changed.Digest}), 409, "")
	changed.Lines = append([]domainkit.ProjectLine(nil), changed.Lines...)
	changed.Lines[0].Quantity = schedule.Lines[0].Quantity
	changed.Digest = changed.ComputeDigest()
	liveSchedule.Store(changed)
	h.expect(signed(platform.ProfessionalServicesService, "/schedule?digest="+changed.Digest), 409, "")
	h.expect(h.post(o, path+"/schedule", map[string]any{"version": changed.Version, "digest": changed.Digest}), 200, "")
	h.expect(signed(platform.ProfessionalServicesService, suffix), 409, "")
	suffix = "/schedule?digest=" + changed.Digest
	h.expect(signed(platform.ProfessionalServicesService, suffix), 200, "")
	version := int64(h.count("SELECT version FROM ownership_records WHERE property_id=$1 AND is_primary", p.ID))
	line := changed.Lines[2]
	eq := line.Equipment
	ref := domainkit.ProjectHireRef{Grant: grant.ID, Contract: grant.Contract, Line: line.ID, Digest: schedule.Digest}
	terms := domainkit.ManagedTerms{SourceVersion: version, Listing: eq.Listing, Revision: eq.Revision, Amount: line.Ceiling, Currency: "NGN", Deadline: eq.Deadline, Start: &eq.Start, Duration: 1, RentalTax: eq.Tax, RentalDeposit: eq.Deposit, ProjectHire: &ref}
	request := domainkit.SupplyInput{Property: p.ID, Action: domainkit.ManagedRental, Terms: terms}
	h.expect(h.post(o, "/supply/orders", request), 409, "")
	ref.Digest = changed.Digest
	request.Terms.Duration++
	h.expect(h.post(o, "/supply/orders", request), 409, "")
	request.Terms = terms
	hire := h.post(o, "/supply/orders", request)
	h.expect(hire, 201, "")
	var order domainkit.SupplyOrder
	hire.data(t, &order)
	h.expect(h.post(o, "/supply/orders", request), 409, "")
	h.expect(h.post(o, "/supply/orders/"+order.ID.String()+"/authorize", domainkit.SupplyReview{Version: 1, Action: "AUTHORIZE", Digest: order.Digest}), 200, "")
	readHire := func() result {
		return h.do(call{method: "GET", path: internal + "/managed-supply/" + order.ID.String(), as: platform.ArtisanService})
	}
	h.expect(readHire(), 200, "")
	if h.count("SELECT count(*) FROM owner_project_schedule_history WHERE grant_id=$1 AND schedule->>'digest'=$2 AND replaced_by=$3", grant.ID, schedule.Digest, changed.Digest) != 1 {
		t.Fatal("missing history")
	}
	h.expect(h.post(o, path+"/revoke", map[string]any{"version": grant.Version, "digest": grant.Digest, "reason": "Scope withdrawn"}), 200, "")
	h.expect(readHire(), 409, "")
	h.expect(signed(platform.ProfessionalServicesService, ""), 409, "")
	h.expect(signed(platform.ProfessionalServicesService, suffix), 409, "")
}
