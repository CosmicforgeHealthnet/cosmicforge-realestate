package integration

import (
	"context"
	"encoding/json"
	"net/url"
	"sync"
	"testing"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/integrations/manager"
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
}

func newPMFake() *pmFake {
	return &pmFake{manager: ids.New(), quotes: map[ids.ID]manager.Quote{}, appts: map[ids.ID]manager.Appointment{}, orgs: map[ids.ID]ids.ID{}}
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
