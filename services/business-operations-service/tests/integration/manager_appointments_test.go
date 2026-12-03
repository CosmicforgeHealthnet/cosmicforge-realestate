package integration

import (
	"context"
	"encoding/json"
	"net/url"
	"sync"
	"testing"
	"time"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/integrations/manager"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/integrations/verification"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// pmFake stands in for property-manager-service at the client boundary (the
// real process runs in tests/e2e). Every quote, appointment and agreement is
// scoped to the organisation carried in the signed delegation.
type pmFake struct {
	mu        sync.Mutex
	manager   ids.ID
	quoteReq  []manager.QuoteRequest
	quotes    map[ids.ID]manager.Quote
	appts     map[ids.ID]manager.Appointment
	agreement manager.Agreement
	orgs      map[ids.ID]ids.ID
	binds     []manager.Binding
	failBind  bool
	// amendments and termination
	amendReq      []manager.AmendmentRequest
	amendments    map[ids.ID]manager.Amendment
	amendAccepted map[ids.ID]map[string]bool
	scope         []manager.ScopeItem
	effective     []ids.ID
	terminated    []string
	// fees: GET responses per sub-path; feeCalls records every fee call
	// ("METHOD sub org").
	fees     map[string]json.RawMessage
	feeCalls []string
	trust    []map[string]any
	// reportCalls records report reads and comments ("METHOD sub property org").
	reportCalls []string
}

func (f *pmFake) Fees(ctx context.Context, method, sub string, _ url.Values, _ any, _ string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.feeCalls = append(f.feeCalls, method+" "+sub+" "+requestcontext.From(ctx).OrganizationID.String())
	if method == "GET" {
		if raw, ok := f.fees[sub]; ok {
			return raw, nil
		}
		return nil, apperrors.NotFound("FEE_NOT_FOUND", "Fee obligation not found.")
	}
	return json.RawMessage(`{"state":"OK"}`), nil
}

func (f *pmFake) Reports(ctx context.Context, method, sub string, q url.Values, body any, _ string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reportCalls = append(f.reportCalls, method+" "+sub+" "+q.Get("property_id")+" "+requestcontext.From(ctx).OrganizationID.String())
	if method == "GET" && sub == "" {
		return json.RawMessage(`[{"id":"r1","state":"SUBMITTED"}]`), nil
	}
	return json.RawMessage(`{"id":"r1","state":"SUBMITTED"}`), nil
}

func (f *pmFake) Trust(_ context.Context, kind string, body any, _ string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trust = append(f.trust, map[string]any{"kind": kind, "body": body})
	return json.RawMessage(`{"id":"` + ids.New().String() + `","state":"OPEN"}`), nil
}

func newPMFake() *pmFake {
	return &pmFake{manager: ids.New(), quotes: map[ids.ID]manager.Quote{}, appts: map[ids.ID]manager.Appointment{}, orgs: map[ids.ID]ids.ID{},
		amendments: map[ids.ID]manager.Amendment{}, amendAccepted: map[ids.ID]map[string]bool{}}
}

func pmOrg(ctx context.Context) ids.ID { return requestcontext.From(ctx).OrganizationID }

func pmRaw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func (f *pmFake) Directory(context.Context, url.Values) (json.RawMessage, error) {
	return pmRaw(map[string]any{"items": []any{map[string]any{"profile_id": ids.New(), "display_name": "Lekki Lettings"}}}), nil
}
func (f *pmFake) Profile(_ context.Context, id ids.ID) (json.RawMessage, error) {
	return pmRaw(map[string]any{"profile_id": id, "display_name": "Lekki Lettings"}), nil
}
func (f *pmFake) CreateQuote(ctx context.Context, in manager.QuoteRequest, _ string) (manager.Quote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quoteReq = append(f.quoteReq, in)
	q := manager.Quote{ID: ids.New(), ProfileID: in.ProfileID, Scope: in.Scope, State: "LOCKED", TotalMinor: 2_500_000, Currency: "NGN"}
	q.Raw = pmRaw(q)
	f.quotes[q.ID], f.orgs[q.ID] = q, pmOrg(ctx)
	return q, nil
}
func (f *pmFake) GetQuote(ctx context.Context, id ids.ID) (manager.Quote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q, ok := f.quotes[id]
	if !ok || f.orgs[id] != pmOrg(ctx) {
		return q, apperrors.NotFound("QUOTE_NOT_FOUND", "Quote not found.")
	}
	return q, nil
}
func (f *pmFake) CreateAppointment(ctx context.Context, quote ids.ID, _ string) (manager.Appointment, error) {
	q, err := f.GetQuote(ctx, quote)
	if err != nil {
		return manager.Appointment{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	a := manager.Appointment{ID: ids.New(), QuoteID: quote, State: "REQUESTED", Quote: &q}
	a.Raw = pmRaw(a)
	f.appts[a.ID], f.orgs[a.ID] = a, pmOrg(ctx)
	return a, nil
}
func (f *pmFake) GetAppointment(ctx context.Context, id ids.ID) (manager.Appointment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.appts[id]
	if !ok || f.orgs[id] != pmOrg(ctx) {
		return a, apperrors.NotFound("APPOINTMENT_NOT_FOUND", "Appointment not found.")
	}
	return a, nil
}
func (f *pmFake) CancelAppointment(ctx context.Context, id ids.ID, _, _ string) (manager.Appointment, error) {
	return f.GetAppointment(ctx, id)
}

// managerSigns simulates the manager accepting the appointment and signing
// the agreement inside property-manager-service.
func (f *pmFake) managerSigns(appointment ids.ID) ids.ID {
	f.mu.Lock()
	defer f.mu.Unlock()
	terms := map[string]any{"service": map[string]any{"name": "Long-let", "service_code": "LONG_LET_MANAGEMENT"}}
	f.agreement = manager.Agreement{ID: ids.New(), AppointmentID: appointment, State: "PENDING_SIGNATURES", StartsOn: "2026-01-01", EndsOn: "2027-12-01",
		Digest: "d1f2e3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2", ManagerAccountID: &f.manager, Terms: pmRaw(terms)}
	f.orgs[f.agreement.ID] = f.orgs[appointment]
	return f.agreement.ID
}
func (f *pmFake) GetAgreement(ctx context.Context, id ids.ID) (manager.Agreement, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.agreement.ID != id || f.orgs[id] != pmOrg(ctx) {
		return manager.Agreement{}, apperrors.NotFound("AGREEMENT_NOT_FOUND", "Agreement not found.")
	}
	g := f.agreement
	g.Raw = pmRaw(g)
	return g, nil
}
func (f *pmFake) AcceptAgreement(ctx context.Context, id ids.ID, digest, _ string) (manager.Agreement, error) {
	g, err := f.GetAgreement(ctx, id)
	if err != nil {
		return g, err
	}
	if digest != g.Digest {
		return g, apperrors.Conflict("AGREEMENT_VERSION_MISMATCH", "digest mismatch")
	}
	f.mu.Lock()
	f.agreement.State = "SIGNED"
	f.mu.Unlock()
	return f.GetAgreement(ctx, id)
}
func (f *pmFake) Bind(ctx context.Context, agreement ids.ID, b manager.Binding, _ string) (manager.Agreement, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failBind {
		return manager.Agreement{}, apperrors.Unavailable("down")
	}
	if f.orgs[agreement] != pmOrg(ctx) {
		return manager.Agreement{}, apperrors.NotFound("AGREEMENT_NOT_FOUND", "Agreement not found.")
	}
	f.binds = append(f.binds, b)
	return f.agreement, nil
}

func (f *pmFake) currentScope() []manager.ScopeItem {
	if f.scope != nil {
		return f.scope
	}
	return f.appts[f.agreement.AppointmentID].Quote.Scope
}
func (f *pmFake) ProposeAmendment(ctx context.Context, agreement ids.ID, in manager.AmendmentRequest, _ string) (manager.Amendment, error) {
	if _, err := f.GetAgreement(ctx, agreement); err != nil {
		return manager.Amendment{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.amendReq = append(f.amendReq, in)
	before, after := map[ids.ID]bool{}, map[ids.ID]bool{}
	for _, it := range f.currentScope() {
		before[it.PropertyID] = true
	}
	x := manager.Amendment{ID: ids.New(), AgreementID: agreement, State: "QUOTED", Digest: "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2", EffectiveOn: in.EffectiveOn,
		AddedPropertyIDs: []ids.ID{}, RemovedPropertyIDs: []ids.ID{}, Quote: &manager.Quote{Scope: in.Scope}}
	for _, it := range in.Scope {
		after[it.PropertyID] = true
		if !before[it.PropertyID] {
			x.AddedPropertyIDs = append(x.AddedPropertyIDs, it.PropertyID)
		}
	}
	for _, it := range f.currentScope() {
		if !after[it.PropertyID] {
			x.RemovedPropertyIDs = append(x.RemovedPropertyIDs, it.PropertyID)
		}
	}
	starts, _ := time.Parse(time.DateOnly, f.agreement.StartsOn)
	x.Terms = pmRaw(map[string]any{"service": map[string]any{"name": "Long-let", "service_code": "LONG_LET_MANAGEMENT"}, "scope": map[string]any{"items": in.Scope},
		"term": map[string]any{"ends_on": starts.AddDate(0, in.TermMonths, 0).Format(time.DateOnly)}})
	f.amendments[x.ID], f.amendAccepted[x.ID] = x, map[string]bool{}
	x.Raw = pmRaw(x)
	return x, nil
}
func (f *pmFake) GetAmendment(ctx context.Context, agreement, amendment ids.ID) (manager.Amendment, error) {
	if _, err := f.GetAgreement(ctx, agreement); err != nil {
		return manager.Amendment{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	x, ok := f.amendments[amendment]
	if !ok || x.AgreementID != agreement {
		return x, apperrors.NotFound("AMENDMENT_NOT_FOUND", "Amendment not found.")
	}
	x.Raw = pmRaw(x)
	return x, nil
}
func (f *pmFake) acceptAmendment(id ids.ID, party string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.amendAccepted[id][party] = true
	if len(f.amendAccepted[id]) == 2 {
		x := f.amendments[id]
		x.State = "PENDING_SOURCE"
		f.amendments[id] = x
	}
}
func (f *pmFake) AcceptAmendment(ctx context.Context, agreement, amendment ids.ID, digest, _ string) (manager.Amendment, error) {
	x, err := f.GetAmendment(ctx, agreement, amendment)
	if err != nil {
		return x, err
	}
	if digest != x.Digest || x.State != "QUOTED" {
		return x, apperrors.Conflict("AGREEMENT_VERSION_MISMATCH", "digest mismatch")
	}
	f.acceptAmendment(amendment, "OWNER")
	return f.GetAmendment(ctx, agreement, amendment)
}
func (f *pmFake) RejectAmendment(ctx context.Context, agreement, amendment ids.ID, _, _ string) (manager.Amendment, error) {
	if _, err := f.GetAmendment(ctx, agreement, amendment); err != nil {
		return manager.Amendment{}, err
	}
	f.mu.Lock()
	x := f.amendments[amendment]
	x.State = "REJECTED"
	f.amendments[amendment] = x
	f.mu.Unlock()
	return f.GetAmendment(ctx, agreement, amendment)
}

// AmendmentEffective reads the bindings back like PM: every added property
// must be bound ACTIVE.
func (f *pmFake) AmendmentEffective(ctx context.Context, agreement, amendment ids.ID, _ string) (manager.Amendment, error) {
	x, err := f.GetAmendment(ctx, agreement, amendment)
	if err != nil {
		return x, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if x.State != "PENDING_SOURCE" {
		return x, apperrors.Conflict("INVALID_TRANSITION", "not pending")
	}
	for _, p := range x.AddedPropertyIDs {
		bound := false
		for _, b := range f.binds {
			bound = bound || b.PropertyID == p && b.Status == "ACTIVE"
		}
		if !bound {
			return x, apperrors.Conflict("AMENDMENT_SOURCE_PENDING", "not yet bound and active: "+p.String())
		}
	}
	x.State = "EFFECTIVE"
	f.amendments[amendment] = x
	f.effective = append(f.effective, amendment)
	f.scope = x.Quote.Scope
	f.agreement.Terms = x.Terms
	return x, nil
}
func (f *pmFake) Terminate(ctx context.Context, agreement ids.ID, reason, _ string) (manager.Agreement, error) {
	g, err := f.GetAgreement(ctx, agreement)
	if err != nil {
		return g, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.agreement.State == "TERMINATED" {
		return g, apperrors.Conflict("INVALID_TRANSITION", "The agreement is TERMINATED.")
	}
	f.agreement.State = "TERMINATED"
	f.terminated = append(f.terminated, reason)
	return f.agreement, nil
}

// TestBusinessManagerDiscoveryQuoteAgreementAndGovernedActivation covers the
// Business side of the PM appointment journey: verified search, the attested
// scope (canonical property and unit ids, category, ISO region in the
// property's jurisdiction), organisation authority on every step, acceptance
// of the exact digest with recent MFA, a PROPOSED manager_assignment naming
// the manager account, the binding retried until recorded, governed
// activation (MFA, evidence, EXTERNAL_MANAGER_ACCESS approval) and the
// re-binding as ACTIVE.
func TestBusinessManagerDiscoveryQuoteAgreementAndGovernedActivation(t *testing.T) {
	a := newAnnexD(t)
	c := a.commercialHarness
	pm := newPMFake()
	c.domain.Managers = pm
	outsider := c.user()
	c.secure(outsider)

	c.must(c.owner, "GET", "/managers/search?region_code=NG-LA", nil, 200)
	quoteBody := businesshttp.ManagerQuoteCommand{ProfileID: ids.New(), PriceBookID: ids.New(), BillingStart: "2026-12-01", TermMonths: 12,
		Properties: []businesshttp.ManagerQuoteProperty{{PropertyID: c.property.ID, PropertyCategory: "HOSPITALITY", RegionCode: "NG-LA"}}}
	bad := quoteBody
	bad.Properties = []businesshttp.ManagerQuoteProperty{{PropertyID: c.property.ID, PropertyCategory: "HOSPITALITY", RegionCode: "Lagos"}}
	c.must(c.owner, "POST", "/manager-quotes", bad, 400)
	if st, _ := c.call(outsider, "POST", "/manager-quotes", quoteBody, nil); st != 403 && st != 404 {
		t.Fatalf("another organisation quotes my property: %d", st)
	}
	quote := commercialData[manager.Quote](t, c.must(c.owner, "POST", "/manager-quotes", quoteBody, 201))
	if len(pm.quoteReq) != 1 {
		t.Fatal("quote not requested")
	}
	sc := pm.quoteReq[0].Scope
	if len(sc) != 1 || sc[0].PropertyID != c.property.ID || sc[0].RegionCode != "NG-LA" || sc[0].PropertyCategory != "HOSPITALITY" || len(sc[0].UnitIDs) != 1 || sc[0].UnitIDs[0] != c.unit.ID {
		t.Fatalf("attested scope %+v", sc)
	}
	c.must(c.owner, "GET", "/manager-quotes/"+quote.ID.String(), nil, 200)
	if st, _ := c.call(outsider, "GET", "/manager-quotes/"+quote.ID.String(), nil, nil); st != 404 {
		t.Fatalf("another organisation reads my quote: %d", st)
	}
	appt := commercialData[manager.Appointment](t, c.must(c.owner, "POST", "/manager-appointments", businesshttp.ManagerAppointmentCommand{QuoteID: quote.ID}, 201))

	agreement := pm.managerSigns(appt.ID)
	c.must(c.owner, "GET", "/manager-agreements/"+agreement.String(), nil, 200)
	c.must(c.owner, "POST", "/manager-agreements/"+agreement.String()+"/accept", businesshttp.ManagerAgreementAccept{Digest: "0000000000000000000000000000000000000000000000000000000000000000"}, 409)
	if n := pmCount(c, `SELECT count(*) FROM manager_assignment_refs WHERE property_id=$1`, c.property.ID); n != 0 {
		t.Fatal("no assignment before both acceptances")
	}
	c.must(c.owner, "POST", "/manager-agreements/"+agreement.String()+"/accept", businesshttp.ManagerAgreementAccept{Digest: pm.agreement.Digest, Capabilities: []string{"pms:write"}}, 403)
	res := commercialData[businesshttp.ManagerAgreementAccepted](t, c.must(c.owner, "POST", "/manager-agreements/"+agreement.String()+"/accept", businesshttp.ManagerAgreementAccept{Digest: pm.agreement.Digest}, 200))
	if len(res.Assignments) != 1 {
		t.Fatalf("assignments %+v", res)
	}
	ref := businesshttp.PartnerReference(platform.PropertyManagerService, pm.manager)
	if n := pmCount(c, `SELECT count(*) FROM manager_assignment_refs WHERE id=$1 AND state='PROPOSED' AND kind='PROPERTY_MANAGER' AND counterparty_reference=$2 AND attributes->>'mandate_reference'=$3 AND attributes->'capabilities' ? 'residential:write' AND NOT attributes->'capabilities' ? 'pms:write'`, res.Assignments[0], ref, agreement.String()); n != 1 {
		t.Fatal("the manager_assignment names the manager account, the agreement and the service's capabilities, and starts PROPOSED")
	}
	if n := pmCount(c, `SELECT count(*) FROM outbox_events WHERE event_type='manager.assignment.updated.v1' AND aggregate_id=$1`, res.Assignments[0]); n != 1 {
		t.Fatalf("assignment events %d", n)
	}

	// Binding is retried until property-manager-service records it.
	pm.failBind = true
	if err := c.domain.ProcessManagerBindings(t.Context(), 10); err != nil {
		t.Fatal(err)
	}
	if n := pmCount(c, `SELECT count(*) FROM manager_agreement_links WHERE bound_state IS NULL AND bind_attempts=1 AND next_attempt_at>now()`); n != 1 {
		t.Fatal("a failed binding stays pending with backoff")
	}
	pm.failBind = false
	if _, err := c.db.Pool.Exec(t.Context(), `UPDATE manager_agreement_links SET next_attempt_at=now()`); err != nil {
		t.Fatal(err)
	}
	if err := c.domain.ProcessManagerBindings(t.Context(), 10); err != nil {
		t.Fatal(err)
	}
	if len(pm.binds) != 1 || pm.binds[0].SourceAssignmentID != res.Assignments[0] || pm.binds[0].PropertyID != c.property.ID || pm.binds[0].Status != "PROPOSED" {
		t.Fatalf("binding %+v", pm.binds)
	}
	// Nothing to re-bind while the state is unchanged.
	if err := c.domain.ProcessManagerBindings(t.Context(), 10); err != nil || len(pm.binds) != 1 {
		t.Fatalf("unchanged state re-bound: %v %d", err, len(pm.binds))
	}

	// Activation stays governed: approval, evidence and recent MFA.
	rec := commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/manager-assignments/"+res.Assignments[0].String(), nil, 200)).Record
	opsMove(c, c.owner, "/manager-assignments", rec, businesshttp.OpsRecordTransition{Action: "ACTIVATE", EvidenceRefs: evidence()}, 403)
	approval := c.approval("EXTERNAL_MANAGER_ACCESS", "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": rec.ID, "action": "ACTIVATE", "version": rec.Version})
	rec = opsMove(c, c.owner, "/manager-assignments", rec, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: evidence()}, 200)
	if rec.State != "ACTIVE" {
		t.Fatal(rec.State)
	}
	if err := c.domain.ProcessManagerBindings(t.Context(), 10); err != nil {
		t.Fatal(err)
	}
	if len(pm.binds) != 2 || pm.binds[1].Status != "ACTIVE" || pm.binds[1].SourceAssignmentID != rec.ID {
		t.Fatalf("activation re-binding %+v", pm.binds)
	}

	// A replayed acceptance creates nothing new.
	if st, _ := c.call(c.owner, "POST", "/manager-agreements/"+agreement.String()+"/accept", businesshttp.ManagerAgreementAccept{Digest: pm.agreement.Digest}, nil); st != 200 && st != 409 {
		t.Fatalf("replayed acceptance %d", st)
	}
	if n := pmCount(c, `SELECT count(*) FROM manager_assignment_refs WHERE property_id=$1`, c.property.ID); n != 1 {
		t.Fatalf("assignments after replay %d", n)
	}
}

// TestBusinessManagerAppointmentsFailClosedWithoutPM keeps the fail-closed rule.
func TestBusinessManagerAppointmentsFailClosedWithoutPM(t *testing.T) {
	c := newCommercialHTTP(t)
	c.must(c.owner, "GET", "/managers/search", nil, 503)
}

func pmCount(c *commercialHarness, query string, args ...any) int {
	c.t.Helper()
	var n int
	if err := c.db.Pool.QueryRow(c.t.Context(), query, args...).Scan(&n); err != nil {
		c.t.Fatal(err)
	}
	return n
}

// TestBusinessManagerAmendmentAddRemoveAndTermination covers the Business
// side of J06 and termination: adding a verified property re-scopes the
// agreement through PM; after both parties accept, the organisation applies
// it (PROPOSED assignment for the added property, governed ACTIVATE, term
// moved on the existing one) and the worker reports it effective only once
// PM reads the new binding back; removing a property revokes its assignment;
// termination revokes the rest at once and is recorded at PM.
func TestBusinessManagerAmendmentAddRemoveAndTermination(t *testing.T) {
	a := newAnnexD(t)
	c := a.commercialHarness
	pm := newPMFake()
	c.domain.Managers = pm
	activate := func(id ids.ID) {
		t.Helper()
		rec := commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/manager-assignments/"+id.String(), nil, 200)).Record
		approval := c.approvalAt("EXTERNAL_MANAGER_ACCESS", "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": rec.ID, "action": "ACTIVATE", "version": rec.Version}, "PROPERTY", *rec.PropertyID)
		if rec = opsMove(c, c.owner, "/manager-assignments", rec, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: evidence()}, 200); rec.State != "ACTIVE" {
			t.Fatal(rec.State)
		}
		if err := c.domain.ProcessManagerBindings(t.Context(), 10); err != nil {
			t.Fatal(err)
		}
	}
	work := func() {
		t.Helper()
		if _, err := c.db.Pool.Exec(t.Context(), `UPDATE manager_agreement_tasks SET next_attempt_at=now() WHERE state='OPEN'`); err != nil {
			t.Fatal(err)
		}
		if err := c.domain.ProcessManagerAgreementTasks(t.Context(), 10); err != nil {
			t.Fatal(err)
		}
	}
	first := businesshttp.ManagerQuoteProperty{PropertyID: c.property.ID, PropertyCategory: "HOSPITALITY", RegionCode: "NG-LA"}
	quote := commercialData[manager.Quote](t, c.must(c.owner, "POST", "/manager-quotes", businesshttp.ManagerQuoteCommand{ProfileID: ids.New(), PriceBookID: ids.New(), BillingStart: "2026-12-01", TermMonths: 12,
		Properties: []businesshttp.ManagerQuoteProperty{first}}, 201))
	appt := commercialData[manager.Appointment](t, c.must(c.owner, "POST", "/manager-appointments", businesshttp.ManagerAppointmentCommand{QuoteID: quote.ID}, 201))
	agreement := pm.managerSigns(appt.ID)
	base := "/manager-agreements/" + agreement.String()
	accepted := commercialData[businesshttp.ManagerAgreementAccepted](t, c.must(c.owner, "POST", base+"/accept", businesshttp.ManagerAgreementAccept{Digest: pm.agreement.Digest}, 200))
	original := accepted.Assignments[0]
	activate(original)
	pm.agreement.State = "ACTIVE"

	// A second active, authority-verified property.
	other := c.inventoryNode(c.owner, "/properties", map[string]any{"branch_id": c.property.BranchID, "code": "MANAGED-ANNEX", "name": "Managed annex", "capacity_code": "MANAGEMENT", "attributes": map[string]any{"classification": "HOTEL"}})
	provider := c.domain.Verification.(*businessVerificationFake)
	proof, err := provider.Create(t.Context(), verification.TypePropertyAuthority, verification.Subject{Type: verification.SubjectProperty, Domain: string(platform.DomainBusinessOperations), ID: other.ID}, "annex-authority", "annex-authority")
	if err != nil {
		t.Fatal(err)
	}
	expiry := time.Now().Add(time.Hour)
	provider.set(proof.VerificationID, "VERIFIED", &expiry)
	c.must(c.owner, "POST", "/inventory-nodes/"+other.ID.String()+"/verification", map[string]any{"version": other.Version, "verification_id": proof.VerificationID}, 200)
	other = c.activateNode(other)
	second := businesshttp.ManagerQuoteProperty{PropertyID: other.ID, PropertyCategory: "HOSPITALITY", RegionCode: "NG-LA"}
	today := time.Now().UTC().Format(time.DateOnly)

	c.must(c.owner, "POST", base+"/amend", businesshttp.ManagerAmendmentCommand{Properties: []businesshttp.ManagerQuoteProperty{first, second}, TermMonths: 24, EffectiveOn: today, Reason: "x"}, 400)
	add := commercialData[manager.Amendment](t, c.must(c.owner, "POST", base+"/amend", businesshttp.ManagerAmendmentCommand{Properties: []businesshttp.ManagerQuoteProperty{first, second}, TermMonths: 24, EffectiveOn: today, Reason: "Add the annex"}, 201))
	if len(pm.amendReq) != 1 || len(pm.amendReq[0].Scope) != 2 || len(add.AddedPropertyIDs) != 1 || add.AddedPropertyIDs[0] != other.ID {
		t.Fatalf("attested amendment %+v %+v", pm.amendReq, add)
	}
	path := base + "/amendments/" + add.ID.String()
	c.must(c.owner, "GET", path, nil, 200)
	res := commercialData[businesshttp.ManagerAmendmentApplied](t, c.must(c.owner, "POST", path+"/accept", businesshttp.ManagerAmendmentAccept{Digest: add.Digest}, 200))
	if len(res.Created) != 0 {
		t.Fatal("nothing changes before the manager accepts")
	}
	work()
	pm.acceptAmendment(add.ID, "MANAGER")
	work()
	if len(pm.effective) != 0 || pmCount(c, `SELECT count(*) FROM manager_agreement_tasks WHERE state='OPEN' AND applied_at IS NULL`) != 1 {
		t.Fatal("the organisation applies an accepted amendment itself")
	}
	applied := commercialData[businesshttp.ManagerAmendmentApplied](t, c.must(c.owner, "POST", path+"/apply", businesshttp.ManagerAmendmentApply{}, 200))
	if len(applied.Created) != 1 || len(applied.Revoked) != 0 {
		t.Fatalf("applied %+v", applied)
	}
	if n := pmCount(c, `SELECT count(*) FROM manager_assignment_refs WHERE id=$1 AND property_id=$2 AND state='PROPOSED' AND attributes->>'pm_agreement_digest'=$3`, applied.Created[0], other.ID, add.Digest); n != 1 {
		t.Fatal("the added property gets a PROPOSED assignment under the amended version")
	}
	if n := pmCount(c, `SELECT count(*) FROM manager_assignment_refs WHERE id=$1 AND ends_at::date='2028-01-01'`, original); n != 1 {
		t.Fatal("the existing assignment follows the amended term")
	}
	if err := c.domain.ProcessManagerBindings(t.Context(), 10); err != nil {
		t.Fatal(err)
	}
	work()
	if len(pm.effective) != 0 || pmCount(c, `SELECT count(*) FROM manager_agreement_tasks WHERE state='OPEN' AND last_error LIKE '%AMENDMENT_SOURCE_PENDING%'`) != 1 {
		t.Fatal("not effective until the added assignment is activated and bound")
	}
	activate(applied.Created[0])
	work()
	if len(pm.effective) != 1 || pmCount(c, `SELECT count(*) FROM manager_agreement_tasks WHERE state='DONE' AND outcome='EFFECTIVE'`) != 1 {
		t.Fatalf("effective after readback: %v", pm.effective)
	}

	// Removing the first property revokes its assignment when the
	// organisation's acceptance completes the pair.
	drop := commercialData[manager.Amendment](t, c.must(c.owner, "POST", base+"/amend", businesshttp.ManagerAmendmentCommand{Properties: []businesshttp.ManagerQuoteProperty{second}, TermMonths: 24, EffectiveOn: today, Reason: "Hotel sold"}, 201))
	pm.acceptAmendment(drop.ID, "MANAGER")
	removed := commercialData[businesshttp.ManagerAmendmentApplied](t, c.must(c.owner, "POST", base+"/amendments/"+drop.ID.String()+"/accept", businesshttp.ManagerAmendmentAccept{Digest: drop.Digest}, 200))
	if len(removed.Revoked) != 1 || removed.Revoked[0] != original || pmCount(c, `SELECT count(*) FROM manager_assignment_refs WHERE id=$1 AND state='REVOKED'`, original) != 1 {
		t.Fatalf("removal %+v", removed)
	}
	work()
	if len(pm.effective) != 2 {
		t.Fatalf("removal effective %v", pm.effective)
	}

	// Termination: access ends here at once; PM records it via the worker.
	ended := commercialData[businesshttp.ManagerAgreementTerminated](t, c.must(c.owner, "POST", base+"/terminate", businesshttp.ManagerAgreementReason{Reason: "Portfolio handed to in-house team"}, 200))
	if len(ended.Revoked) != 1 || ended.Revoked[0] != applied.Created[0] || ended.PMTermination != "PENDING" {
		t.Fatalf("termination %+v", ended)
	}
	if n := pmCount(c, `SELECT count(*) FROM manager_assignment_refs WHERE id=$1 AND state='REVOKED'`, applied.Created[0]); n != 1 {
		t.Fatal("revoked at once")
	}
	work()
	if len(pm.terminated) != 1 || pmCount(c, `SELECT count(*) FROM manager_agreement_tasks WHERE kind='TERMINATION' AND state='DONE' AND outcome='TERMINATED'`) != 1 {
		t.Fatalf("PM termination %v", pm.terminated)
	}
}
