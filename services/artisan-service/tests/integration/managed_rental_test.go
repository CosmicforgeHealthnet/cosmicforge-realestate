package integration

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseManagedRental(t *testing.T, k *domaintest.Kit, owner, equipment ids.ID, start time.Time, photo func() ids.ID, project *atomic.Pointer[domainkit.ProjectSchedule], fund func(domainkit.RentalBacking), advance func()) {
	t.Helper()
	org, command, actor, session := ids.New(), ids.New(), ids.New(), ids.New()
	g := domainkit.ManagedGrant{Command: command, Assignment: command, Property: ids.New(), Actor: actor, Manager: actor, Approval: ids.New(), Action: domainkit.ManagedRental, Digest: strings.Repeat("b", 64),
		RentalAuthority: &domainkit.SupplyRentalAuthority{Principal: org}, Terms: domainkit.ManagedTerms{SourceVersion: 1, Listing: equipment, Revision: 1, Currency: "NGN", Amount: 9040, RentalTax: 40, RentalDeposit: 5000, Deadline: time.Now().UTC().Add(time.Minute), Start: &start, Duration: 1}}
	k.Business.Reply = func(c domaintest.Call) (int, any) {
		if c.Path != domainkit.BusinessPrefix+"/managed-supply/"+command.String() || c.Org != org {
			t.Error("wrong mandate scope")
		}
		return 200, g
	}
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
	const base = "/vendor-artisan/managed-supply"
	dispatch := domainkit.ManagedDispatch{Source: "BUSINESS", Command: command, Organisation: &org}
	var p domainkit.ProjectSchedule
	var progress func(string)
	var completion func(int) map[string]any
	var stale func(bool)
	if project != nil {
		var typ ids.ID
		if e := k.RT.Pool.QueryRow(t.Context(), "SELECT p.category_type_id FROM vendor_equipment e JOIN vendor_products p ON p.id=e.product_id WHERE e.id=$1", equipment).Scan(&typ); e != nil {
			t.Fatal(e)
		}
		a := domainkit.ProjectGrant{ID: ids.New(), Source: platform.DomainBusinessOperations, Property: g.Property, Project: ids.New(), Approval: ids.New(), Contract: ids.New(), Contractor: ids.New(), Inspector: ids.New(), Version: 1, Scope: "Site landscaping equipment", Currency: "NGN", Budget: 9040, State: "APPROVED", Expires: start.AddDate(0, 0, 2)}
		a.Digest = a.ComputeDigest()
		l := domainkit.ProjectLine{ID: ids.New(), Kind: "EQUIPMENT", Specification: "Inspected mower", Type: typ, Quantity: "1", Unit: "DAY", Ceiling: 9040, Equipment: &domainkit.ProjectEquipment{Listing: equipment, Revision: 1, Start: start, Deadline: g.Terms.Deadline, Deposit: 5000, Tax: 40}}
		p = domainkit.ProjectSchedule{Grant: a, Lines: []domainkit.ProjectLine{l}, Version: 1}
		p.Digest = p.ComputeDigest()
		project.Store(&p)
		stale = func(change bool) {
			if !change {
				project.Store(&p)
				return
			}
			changed := p
			changed.Version++
			changed.Digest = changed.ComputeDigest()
			project.Store(&changed)
		}
		g.Terms.ProjectHire = &domainkit.ProjectHireRef{Grant: a.ID, Contract: a.Contract, Line: l.ID, Digest: p.Digest}
		const prefix = "/vendor-artisan/project-supply/"
		path := prefix + "contracts/" + a.Contract.String() + "/"
		progress = func(state string) {
			t.Helper()
			r := k.Service(platform.ProfessionalServicesService, ids.Nil, "GET", path+"progress?digest="+p.Digest, "", nil)
			data := expect(r, 200)
			if data["lines"].([]any)[0].(map[string]any)["state"] != state || strings.Contains(string(r.Raw), org.String()) || strings.Contains(string(r.Raw), owner.String()) {
				t.Fatal("unexpected project hire progress", data)
			}
		}
		completion = func(want int) map[string]any {
			t.Helper()
			return expect(k.Service(platform.ProfessionalServicesService, ids.Nil, "GET", path+"completion?digest="+p.Digest, "", nil), want)
		}
		progress("UNREQUESTED")
		req := domainkit.ProjectRequest{Contract: a.Contract, Line: l.ID, Digest: p.Digest, Listings: []ids.ID{equipment}, Deadline: g.Terms.Deadline}
		expect(k.ServiceAs(platform.ProfessionalServicesService, serviceauth.Delegation{ActorDomain: platform.DomainProfessionalServices, ActorID: a.Contractor}, "POST", prefix+"requests", ids.New().String(), req), 409)
		g.Property = ids.New()
		expect(k.Service(platform.BusinessOperationsService, org, "POST", base, ids.New().String(), dispatch), 409)
		g.Property = a.Property
		stale(true)
		expect(k.Service(platform.BusinessOperationsService, org, "POST", base, ids.New().String(), dispatch), 409)
		stale(false)
	}
	hold := expect(k.Service(platform.BusinessOperationsService, org, "POST", base, ids.New().String(), dispatch), 201)
	id := ids.MustParse(hold["id"].(string))
	status := base + "/" + command.String() + "/status?organisation_id=" + org.String()
	read := func() map[string]any {
		return expect(k.Service(platform.BusinessOperationsService, org, "GET", status, "", nil), 200)
	}
	if read()["state"] != "HELD" {
		t.Fatal("missing rental reservation")
	}
	if project != nil {
		progress("EQUIPMENT_ACTIVE")
		completion(409)
		seal := domainkit.ProjectSeal{Contract: p.Grant.Contract, Revision: p.Version, Digest: p.Digest}
		expect(k.ServiceAs(platform.ProfessionalServicesService, serviceauth.Delegation{ActorDomain: platform.DomainProfessionalServices, ActorID: p.Grant.Contractor}, "POST", "/vendor-artisan/project-supply/seal", ids.New().String(), seal), 409)
	}
	var digest string
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT agreement->>'digest' FROM vendor_rentals WHERE id=$1", id).Scan(&digest); e != nil {
		t.Fatal(e)
	}
	if _, e := k.RT.Pool.Exec(t.Context(), "INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner); e != nil {
		t.Fatal(e)
	}
	vendor := "/vendor/rentals/" + id.String() + "/"
	body := map[string]any{"digest": digest, "version": 1}
	expect(k.Actor(owner, "POST", vendor+"earnings", ids.New().String(), body), 403)
	expect(k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: id}, "POST", "/vendor-artisan/rentals/"+id.String()+"/cancel", ids.New().String(), body), 404)
	post := func(action string, want int) {
		t.Helper()
		expect(k.ActorSession(owner, session, "POST", vendor+action, ids.New().String(), body), want)
	}
	g.Terms.RentalDeposit = 0
	post("earnings", 409)
	g.Terms.RentalDeposit = 5000
	if project != nil {
		stale(true)
		post("earnings", 409)
		stale(false)
	}
	post("earnings", 200)
	current := read()
	raw, _ := json.Marshal(current["invoice"])
	var i domainkit.SupplyInvoice
	if e := json.Unmarshal(raw, &i); e != nil || i.Command != command || i.Order != id || i.Rental == nil || i.Rental.Agreement != digest || i.Amount != 9040 || i.Rental.Deposit != 5000 || i.Tax != 40 || i.Digest != i.ComputeDigest() || current["state"] != "PAYMENT_PENDING" {
		t.Fatal("immutable rental invoice missing", e)
	}
	decision := base + "/" + id.String() + "/decision"
	decide := func(want int) {
		t.Helper()
		expect(k.Service(platform.BusinessOperationsService, org, "POST", decision, ids.New().String(), g.Decision), want)
	}
	g.Decision = &domainkit.SupplyDecision{Action: "CONFIRM_RENTAL", ID: ids.New(), JobDecision: domainkit.JobDecision{Version: 2, Digest: i.Digest}}
	decide(409)
	approval, intent, allocation := ids.New(), ids.New(), ids.New()
	g.RentalAuthority = &domainkit.SupplyRentalAuthority{Principal: org, Approval: &approval, Intent: &intent, Allocation: &allocation, Invoice: i.Digest}
	backing := domainkit.RentalBacking{Source: "business-operations", Consent: "approved:" + approval.String(), Quote: command, State: "VERIFIED_SUCCESS", Business: "property-rental:" + id.String(), Buyer: org, Digest: i.Digest, Agreement: digest, Intent: &intent, Allocation: &allocation, Currency: "NGN", Rent: 4000, Deposit: 5000}
	fund(backing)
	decide(409)
	backing.Protected = true
	backing.Buyer = ids.New()
	fund(backing)
	decide(409)
	backing.Buyer = org
	fund(backing)
	decide(200)
	decide(409)
	g.Decision = nil
	advance()
	body = map[string]any{"version": 3, "digest": digest, "detail": "Equipment and meter checked", "media_id": photo()}
	backing.Consent = "approved:" + ids.New().String()
	fund(backing)
	post("handover", 409)
	backing.Consent = "approved:" + approval.String()
	fund(backing)
	if project != nil {
		stale(true)
		post("handover", 409)
		stale(false)
	}
	post("handover", 200)
	if read()["state"] != "OUT" {
		t.Fatal("handover was not projected")
	}
	body = map[string]any{"version": 4, "digest": digest, "detail": "Unilateral seller return", "usage_minutes": 1}
	post("return", 409)
	g.Decision = &domainkit.SupplyDecision{Action: "RETURN_RENTAL", ID: ids.New(), Usage: 600, JobDecision: domainkit.JobDecision{Version: 4, Digest: i.Digest, Reason: "Equipment returned to supplier"}}
	decide(409)
	g.Decision.Usage = 1
	decide(200)
	if read()["state"] != "RETURNED" {
		t.Fatal("missing return evidence")
	}
	body = map[string]any{"version": 5, "digest": digest, "detail": "Safety inspection complete", "media_id": photo(), "damage_minor": 0, "safe": true}
	post("inspect", 200)
	if read()["state"] != "REFUND_DUE" {
		t.Fatal("deposit claim disappeared before settlement")
	}
	body = map[string]any{"version": 6, "digest": digest}
	if project != nil {
		completion(409)
	}
	post("close", 409)
	backing.Refund, backing.Protected = 5000, false
	fund(backing)
	post("close", 200)
	if read()["state"] != "CLOSED" {
		t.Fatal("verified deposit refund failed to close hire")
	}
	if project != nil {
		progress("DOCUMENTED")
		out := completion(200)
		var result domainkit.ProjectOutcome
		v, _ := json.Marshal(out)
		if e := json.Unmarshal(v, &result); e != nil || !result.Valid(p, time.Now()) || result.Total != 4040 || result.Lines[0].Hire.Refund != 5000 || result.Lines[0].Hire.Usage != 1 || result.Lines[0].Hire.Invoice != i.Digest || result.Lines[0].Hire.Agreement != digest {
			t.Fatal("incomplete project hire receipt", out)
		}
	}

}
