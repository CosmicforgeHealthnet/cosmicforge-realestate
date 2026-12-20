package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestBusinessProjectAuthority(t *testing.T) { exerciseBusinessProject(t, false) }
func TestBusinessProjectHandover(t *testing.T)  { exerciseBusinessProject(t, true) }
func exerciseBusinessProject(t *testing.T, complete bool, linked ...bool) {
	c, _ := newS15(t)
	now := time.Now().UTC()
	type reference struct {
		ID ids.ID `json:"id"`
	}
	cc := commercialData[reference](t, c.must(c.owner, "POST", "/cost-centres", businesshttp.CostCentreCreate{PropertyID: &c.property.ID, Code: "WORKS", Name: "Building works", Reason: "Approved construction"}, 201))
	period := commercialData[reference](t, c.must(c.owner, "POST", "/fiscal-periods", businesshttp.FiscalPeriodCreate{Code: "WORKS", StartsOn: now.AddDate(0, 0, -1).Format(time.DateOnly), EndsOn: now.AddDate(0, 1, 0).Format(time.DateOnly), Reason: "Works period"}, 201))
	total := int64(100000)
	budget := commercialData[businesshttp.Budget](t, c.must(c.owner, "POST", "/budgets", businesshttp.BudgetCreate{CostCentreID: cc.ID, FiscalPeriodID: period.ID, Currency: "NGN", Lines: []businesshttp.BudgetLine{{LineNo: 1, Category: "CAPEX", AmountMinor: total, ApprovalThresholdMinor: 10000}}, Reason: "Project works"}, 201))
	activation := c.companyApproval("COMMERCIAL_BUDGET_ACTIVATION", "finance:approve", &total, "NGN", map[string]any{"budget_id": budget.ID, "budget_version": 1})
	c.must(c.owner, "POST", "/budgets/"+budget.ID.String()+"/activate", businesshttp.FinanceApprovalCommand{Version: budget.Version, ApprovalID: activation, Reason: "Approved capital budget"}, 200)

	proposal := businesshttp.ProjectAuthorityProposal{Property: c.property.ID, Budget: budget.ID, Line: 1, Contractor: ids.New(), Inspector: ids.New(), Amount: 70000, Currency: "NGN", Scope: "Refurbish garage", Expires: now.Add(48 * time.Hour)}
	if complete {
		appointment, design, otherReport := ids.New(), ids.New(), ids.New()
		if _, e := c.domain.Auth.Service.Pool.Exec(t.Context(), `INSERT INTO professional_appointments(id,organisation_id,scope_kind,scope_id,property_id,kind,state,title,counterparty_reference,created_by_service,evidence_refs)
 SELECT $1,organisation_id,'PROPERTY',id,id,'ARCHITECT','COMPLETED','Garage design','architect:project','professional-services-service',jsonb_build_array($2::uuid) FROM properties WHERE id=$3`, appointment, design, c.property.ID); e != nil {
			t.Fatal(e)
		}
		proposal.DesignAppointment = &appointment
		c.must(c.owner, "POST", "/project-authorizations", proposal, 400)
		proposal.DesignReport = &otherReport
		c.must(c.owner, "POST", "/project-authorizations", proposal, 409)
		proposal.DesignReport = &design
	}
	pending := commercialData[domainkit.ProjectGrant](t, c.must(c.owner, "POST", "/project-authorizations", proposal, 201))
	path := "/project-authorizations/" + pending.ID.String()
	signed := func(signer *serviceauth.Signer, suffix string, want int) []byte {
		t.Helper()
		token, e := signer.TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{})
		if e != nil {
			t.Fatal(e)
		}
		status, raw := c.rootGet("/internal/v1/business-supply"+path+suffix, map[string]string{"Authorization": "Bearer " + token})
		if status != want {
			t.Fatalf("internal %s got %d want %d %s", suffix, status, want, raw)
		}
		return raw
	}
	professional := c.supplySigner(platform.ProfessionalServicesService)
	signed(c.supplySigner(platform.ArtisanService), "", 403)
	signed(professional, "", 409)
	decision := businesshttp.ProjectAuthorityDecision{Version: pending.Version, Digest: pending.Digest, Reason: "Independent works approval"}
	c.must(c.owner, "POST", path+"/approve", decision, 403)
	approve := func(action, digest string) ids.ID {
		return c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &proposal.Amount, "NGN", map[string]any{"project_authorization_id": pending.ID, "digest": digest, "budget_id": budget.ID, "budget_line_no": 1, "decision": action})
	}
	decision.Approval = approve("approve", pending.Digest)
	c.must(c.owner, "POST", path+"/approve", decision, 200)
	c.must(c.owner, "POST", path+"/approve", decision, 409)
	grant := commercialData[domainkit.ProjectGrant](t, signed(professional, "", 200))
	if !grant.Valid(now) || grant.Approval != decision.Approval || grant.Project != pending.Project || grant.Source != platform.DomainBusinessOperations {
		t.Fatalf("incorrect source grant %+v", grant)
	}
	overspend := businesshttp.ExpenseRequestCreate{BudgetID: budget.ID, BudgetLineNo: 1, Description: "Replace garage doors", CounterpartyReference: "vendor:doors", AmountMinor: 40000, Reason: "Routine spend"}
	c.must(c.owner, "POST", "/expense-requests", overspend, 409)
	c.must(c.owner, "POST", "/project-authorizations", proposal, 409)

	schedule := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: []domainkit.ProjectLine{{ID: ids.New(), Type: ids.New(), Kind: "MATERIAL", Unit: "BAG", Quantity: "10", Ceiling: 70000, Specification: "Cement"}}}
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
			link := domainkit.VisitLink{URL: "https://media.example.test/inspection", Expires: time.Now().Add(time.Minute)}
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
	c.domain.Projects, err = httpx.NewClient(httpx.ClientConfig{BaseURL: review.URL, Tokens: c.supplySigner(platform.BusinessOperationsService), Audience: string(platform.ProfessionalServicesService)})
	if err != nil {
		t.Fatal(err)
	}
	c.domain.Suppliers, err = httpx.NewClient(httpx.ClientConfig{BaseURL: review.URL, Tokens: c.supplySigner(platform.BusinessOperationsService), Audience: string(platform.ArtisanService)})
	if err != nil {
		t.Fatal(err)
	}
	suffix := "/schedule?digest=" + schedule.Digest
	signed(professional, suffix, 409)
	c.must(c.owner, "GET", path+"/schedule", nil, 200)
	decision.Version = schedule.Version
	c.must(c.owner, "POST", path+"/schedule", decision, 409)
	decision.Digest = schedule.Digest
	decision.Approval = approve("schedule", schedule.Digest)
	c.must(c.owner, "POST", path+"/schedule", decision, 200)
	signed(professional, suffix, 200)
	signed(professional, "/schedule?digest=bad", 409)
	if complete {
		final := path + "/handover"
		evidence := final + "/evidence"
		wrong := photo
		wrong.Booking = ids.New()
		c.must(c.owner, "POST", evidence, wrong, 404)
		c.must(c.owner, "POST", evidence, photo, 200)
		forged.Store(true)
		c.must(c.owner, "GET", final, nil, 409)
		forged.Store(false)
		unbalanced.Store(true)
		c.must(c.owner, "GET", final, nil, 409)
		unbalanced.Store(false)
		c.must(c.owner, "GET", final, nil, 200)
		decision.Version, decision.Digest, decision.Approval = report.Version, report.Digest, ids.Nil
		c.must(c.owner, "POST", final, decision, 403)
		decision.Approval = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &outcome.Total, "NGN", map[string]any{"project_authorization_id": pending.ID, "digest": report.Digest, "budget_id": budget.ID, "budget_line_no": 1, "decision": "handover"})
		if len(linked) > 0 && linked[0] {
			exerciseMilestone(c, final, grant, budget.ID, outcome.Total, decision)
			return
		}
		c.must(c.owner, "POST", final, decision, 200)
		c.must(c.owner, "POST", evidence, photo, 404)
		c.must(c.owner, "POST", final, decision, 409)
		signed(professional, suffix, 409)
		c.must(c.owner, "POST", path+"/revoke", businesshttp.ProjectAuthorityDecision{Version: grant.Version, Digest: grant.Digest, Reason: "Already accepted"}, 409)
		c.must(c.owner, "POST", "/expense-requests", overspend, 409)
		result := commercialData[domainkit.ProjectReceipt](t, c.must(c.owner, "GET", final, nil, 200))
		if result.Acceptance == nil || result.Handover.Digest != report.Digest || result.AcceptedAt == nil || len(result.Handover.Outcome.Lines) != 2 || result.Handover.Outcome.Lines[1].Workmanship == nil || *result.Handover.Outcome.Lines[1].Workmanship != *outcome.Lines[1].Workmanship {
			t.Fatal(result)
		}
		signed(c.supplySigner(platform.ArtisanService), "/defect-authority", 403)
		a := commercialData[domainkit.DefectAuthority](t, signed(professional, "/defect-authority", 200))
		if a.Handover != report.Digest || a.Acceptance != *result.Acceptance || a.Organization == "" {
			t.Fatal("unbound authority")
		}
		defectProof.Store(a)
		defects := final + "/defects"
		in := domainkit.ProjectDefectInput{Reference: ids.New(), Acceptance: a.Acceptance, Handover: a.Handover, Issue: "Water enters through kitchen roof flashing"}
		c.must(c.owner, "POST", defects, in, 200)
		c.must(c.owner, "GET", defects, nil, 200)
		forged.Store(true)
		c.must(c.owner, "GET", defects, nil, 409)
		forged.Store(false)
		signed(professional, suffix, 409)
		assertBusinessAftercare(t, c, final+"/aftercare", result)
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
	decision.Version, decision.Digest, decision.Approval = changed.Version, changed.Digest, approve("schedule", changed.Digest)
	c.must(c.owner, "POST", path+"/schedule", decision, 409)
	changed.Lines = append([]domainkit.ProjectLine(nil), changed.Lines...)
	changed.Lines[0].Quantity = schedule.Lines[0].Quantity
	changed.Digest = changed.ComputeDigest()
	liveSchedule.Store(changed)
	decision.Digest = changed.Digest
	c.must(c.owner, "POST", path+"/schedule", decision, 403)
	signed(professional, "/schedule?digest="+changed.Digest, 409)
	decision.Approval = approve("schedule", changed.Digest)
	c.must(c.owner, "POST", path+"/schedule", decision, 200)
	signed(professional, suffix, 409)
	suffix = "/schedule?digest=" + changed.Digest
	signed(professional, suffix, 200)
	var version int64
	if e := c.db.Pool.QueryRow(t.Context(), "SELECT version FROM inventory_nodes WHERE id=$1", c.property.ID).Scan(&version); e != nil {
		t.Fatal(e)
	}
	line := changed.Lines[2]
	eq := line.Equipment
	ref := domainkit.ProjectHireRef{Grant: grant.ID, Contract: grant.Contract, Line: line.ID, Digest: schedule.Digest}
	terms := domainkit.ManagedTerms{SourceVersion: version, Listing: eq.Listing, Revision: eq.Revision, Amount: line.Ceiling, Currency: "NGN", Deadline: eq.Deadline, Start: &eq.Start, Duration: 1, RentalTax: eq.Tax, RentalDeposit: eq.Deposit, ProjectHire: &ref}
	request := businesshttp.BusinessSupplyRequest{Budget: budget.ID, Line: 1, Property: c.property.ID, Action: domainkit.ManagedRental, Terms: terms}
	c.must(c.owner, "POST", "/supply/purchase-requests", request, 409)
	ref.Digest = changed.Digest
	request.Terms.RentalTax++
	c.must(c.owner, "POST", "/supply/purchase-requests", request, 409)
	request.Terms = terms
	order := commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "POST", "/supply/purchase-requests", request, 201))
	c.must(c.owner, "POST", "/supply/purchase-requests", request, 409)
	approval := businesshttp.BusinessSupplyReview{Version: 1, Action: "AUTHORIZE", Digest: order.Digest}
	confirm := "/supply/orders/" + order.ID.String() + "/approve"
	c.must(c.owner, "POST", confirm, approval, 403)
	approval.Approval = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &terms.Amount, "NGN", map[string]any{"supply_order_id": order.ID, "digest": order.Digest, "decision": "AUTHORIZE", "version": 1})
	c.must(c.owner, "POST", confirm, approval, 200)
	balance := overspend
	balance.AmountMinor = total - proposal.Amount
	c.must(c.owner, "POST", "/expense-requests", balance, 201)
	var historical int
	if e := c.db.Pool.QueryRow(t.Context(), "SELECT count(*) FROM business_project_schedule_history WHERE grant_id=$1 AND schedule->>'digest'=$2 AND replaced_by=$3", grant.ID, schedule.Digest, changed.Digest).Scan(&historical); e != nil || historical != 1 {
		t.Fatal("missing history", e)
	}
	c.must(c.owner, "POST", path+"/revoke", businesshttp.ProjectAuthorityDecision{Version: grant.Version, Digest: grant.Digest, Reason: "Withdrawn authority"}, 200)
	signed(professional, "", 409)
	signed(professional, suffix, 409)
	c.must(c.owner, "POST", "/expense-requests", overspend, 409)
}
