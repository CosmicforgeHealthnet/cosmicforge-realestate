package integration

import (
	"context"
	"encoding/json"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/integrations/manager"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/usecases"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// fakeManagers stands in for property-manager-service at the client
// boundary (the real process runs in tests/e2e). It records what the owner
// service attests and keeps quotes, appointments and agreements per owner.
type fakeManagers struct {
	mu        sync.Mutex
	manager   ids.ID
	quotes    map[ids.ID]manager.Quote
	quoteReq  []manager.QuoteRequest
	appts     map[ids.ID]manager.Appointment
	agreement manager.Agreement
	owners    map[ids.ID]ids.ID // quote/appointment/agreement id -> owner actor
	binds     []manager.Binding
	trust     []map[string]any
	failBind  bool
	// amendments
	amendReq      []manager.AmendmentRequest
	amendments    map[ids.ID]manager.Amendment
	amendAccepted map[ids.ID]map[string]bool
	effective     []ids.ID
	terminated    []string
	failTerminate bool
}

func newFakeManagers() *fakeManagers {
	return &fakeManagers{manager: ids.New(), quotes: map[ids.ID]manager.Quote{}, appts: map[ids.ID]manager.Appointment{}, owners: map[ids.ID]ids.ID{},
		amendments: map[ids.ID]manager.Amendment{}, amendAccepted: map[ids.ID]map[string]bool{}}
}

func actorOf(ctx context.Context) ids.ID { a, _ := requestcontext.ActorFrom(ctx); return a.ID }

func raw(v any) json.RawMessage { b, _ := json.Marshal(v); return b }

func (f *fakeManagers) Directory(context.Context, url.Values) (json.RawMessage, error) {
	return raw(map[string]any{"items": []any{map[string]any{"profile_id": ids.New(), "display_name": "Lekki Lettings"}}}), nil
}
func (f *fakeManagers) Profile(_ context.Context, id ids.ID) (json.RawMessage, error) {
	return raw(map[string]any{"profile_id": id, "display_name": "Lekki Lettings"}), nil
}
func (f *fakeManagers) CreateQuote(ctx context.Context, in manager.QuoteRequest, _ string) (manager.Quote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quoteReq = append(f.quoteReq, in)
	q := manager.Quote{ID: ids.New(), ProfileID: in.ProfileID, Scope: in.Scope, State: "LOCKED", TotalMinor: 2_500_000, Currency: "NGN"}
	q.Raw = raw(q)
	f.quotes[q.ID], f.owners[q.ID] = q, actorOf(ctx)
	return q, nil
}
func (f *fakeManagers) GetQuote(ctx context.Context, id ids.ID) (manager.Quote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q, ok := f.quotes[id]
	if !ok || f.owners[id] != actorOf(ctx) {
		return q, apperrors.NotFound("QUOTE_NOT_FOUND", "Quote not found.")
	}
	return q, nil
}
func (f *fakeManagers) CreateAppointment(ctx context.Context, quote ids.ID, _ string) (manager.Appointment, error) {
	q, err := f.GetQuote(ctx, quote)
	if err != nil {
		return manager.Appointment{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	a := manager.Appointment{ID: ids.New(), QuoteID: quote, State: "REQUESTED", Quote: &q}
	a.Raw = raw(a)
	f.appts[a.ID], f.owners[a.ID] = a, actorOf(ctx)
	return a, nil
}
func (f *fakeManagers) GetAppointment(ctx context.Context, id ids.ID) (manager.Appointment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.appts[id]
	if !ok || f.owners[id] != actorOf(ctx) {
		return a, apperrors.NotFound("APPOINTMENT_NOT_FOUND", "Appointment not found.")
	}
	return a, nil
}
func (f *fakeManagers) CancelAppointment(ctx context.Context, id ids.ID, _, _ string) (manager.Appointment, error) {
	return f.GetAppointment(ctx, id)
}

// managerSigns simulates the manager accepting the appointment and the
// agreement inside property-manager-service.
func (f *fakeManagers) managerSigns(appointment ids.ID) ids.ID {
	f.mu.Lock()
	defer f.mu.Unlock()
	terms := map[string]any{"service": map[string]any{"name": "Long-let", "service_code": "LONG_LET_MANAGEMENT"}, "price": map[string]any{"currency": "NGN"}}
	f.agreement = manager.Agreement{ID: ids.New(), AppointmentID: appointment, State: "PENDING_SIGNATURES", StartsOn: "2026-01-01", EndsOn: "2027-01-01",
		Digest: "d1f2e3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d5e6f7a8b9c0d1e2", ManagerAccountID: &f.manager, Terms: raw(terms)}
	f.owners[f.agreement.ID] = f.owners[appointment]
	return f.agreement.ID
}
func (f *fakeManagers) GetAgreement(ctx context.Context, id ids.ID) (manager.Agreement, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.agreement.ID != id || f.owners[id] != actorOf(ctx) {
		return manager.Agreement{}, apperrors.NotFound("AGREEMENT_NOT_FOUND", "Agreement not found.")
	}
	g := f.agreement
	g.Raw = raw(g)
	return g, nil
}
func (f *fakeManagers) AcceptAgreement(ctx context.Context, id ids.ID, digest, _ string) (manager.Agreement, error) {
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
func (f *fakeManagers) Bind(ctx context.Context, agreement ids.ID, b manager.Binding, _ string) (manager.Agreement, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failBind {
		return manager.Agreement{}, apperrors.Unavailable("down")
	}
	if f.owners[agreement] != actorOf(ctx) {
		return manager.Agreement{}, apperrors.NotFound("AGREEMENT_NOT_FOUND", "Agreement not found.")
	}
	f.binds = append(f.binds, b)
	return f.agreement, nil
}

func (f *fakeManagers) ProposeAmendment(ctx context.Context, agreement ids.ID, in manager.AmendmentRequest, _ string) (manager.Amendment, error) {
	if _, err := f.GetAgreement(ctx, agreement); err != nil {
		return manager.Amendment{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.amendReq = append(f.amendReq, in)
	starts, _ := time.Parse("2006-01-02", f.agreement.StartsOn)
	terms := map[string]any{"term": map[string]any{"starts_on": f.agreement.StartsOn, "ends_on": starts.AddDate(0, in.TermMonths, 0).Format("2006-01-02"), "months": in.TermMonths}}
	x := manager.Amendment{ID: ids.New(), AgreementID: agreement, State: "QUOTED", Digest: "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2", Changes: []string{"TERM"},
		EffectiveOn: in.EffectiveOn, Terms: raw(terms)}
	f.amendments[x.ID], f.amendAccepted[x.ID] = x, map[string]bool{}
	x.Raw = raw(x)
	return x, nil
}
func (f *fakeManagers) GetAmendment(ctx context.Context, agreement, amendment ids.ID) (manager.Amendment, error) {
	if _, err := f.GetAgreement(ctx, agreement); err != nil {
		return manager.Amendment{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	x, ok := f.amendments[amendment]
	if !ok || x.AgreementID != agreement {
		return x, apperrors.NotFound("AMENDMENT_NOT_FOUND", "Amendment not found.")
	}
	x.Raw = raw(x)
	return x, nil
}

// acceptAmendment records a party's acceptance (both = PENDING_SOURCE).
func (f *fakeManagers) acceptAmendment(id ids.ID, party string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.amendAccepted[id][party] = true
	if len(f.amendAccepted[id]) == 2 {
		x := f.amendments[id]
		x.State = "PENDING_SOURCE"
		f.amendments[id] = x
	}
}
func (f *fakeManagers) AcceptAmendment(ctx context.Context, agreement, amendment ids.ID, digest, _ string) (manager.Amendment, error) {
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
func (f *fakeManagers) RejectAmendment(ctx context.Context, agreement, amendment ids.ID, _, _ string) (manager.Amendment, error) {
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
func (f *fakeManagers) AmendmentEffective(ctx context.Context, agreement, amendment ids.ID, _ string) (manager.Amendment, error) {
	x, err := f.GetAmendment(ctx, agreement, amendment)
	if err != nil {
		return x, err
	}
	if x.State != "PENDING_SOURCE" {
		return x, apperrors.Conflict("INVALID_TRANSITION", "not pending")
	}
	f.mu.Lock()
	x.State = "EFFECTIVE"
	f.amendments[amendment] = x
	f.effective = append(f.effective, amendment)
	f.mu.Unlock()
	return f.GetAmendment(ctx, agreement, amendment)
}
func (f *fakeManagers) Fees(context.Context, string, string, url.Values, any, string) (json.RawMessage, error) {
	return nil, apperrors.Unavailable("manager fees are not faked here")
}

func (f *fakeManagers) Trust(_ context.Context, kind string, body any, _ string) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trust = append(f.trust, map[string]any{"kind": kind, "body": body})
	return json.RawMessage(`{"id":"` + ids.New().String() + `","state":"OPEN"}`), nil
}

func (f *fakeManagers) ListReports(context.Context, ids.ID) (json.RawMessage, error) {
	return json.RawMessage(`{"items":[]}`), nil
}

func (f *fakeManagers) GetReport(context.Context, ids.ID) (json.RawMessage, error) {
	return nil, apperrors.NotFound("REPORT_NOT_FOUND", "Report not found.")
}

func (f *fakeManagers) ReportDocument(context.Context, ids.ID) (json.RawMessage, error) {
	return nil, apperrors.NotFound("REPORT_NOT_FOUND", "Report not found.")
}

func (f *fakeManagers) CommentReport(context.Context, ids.ID, map[string]any, string) (json.RawMessage, error) {
	return nil, apperrors.NotFound("REPORT_NOT_FOUND", "Report not found.")
}

func (f *fakeManagers) Terminate(ctx context.Context, agreement ids.ID, reason, _ string) (manager.Agreement, error) {
	g, err := f.GetAgreement(ctx, agreement)
	if err != nil {
		return g, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case f.failTerminate:
		return g, apperrors.Unavailable("down")
	case f.agreement.State == "TERMINATED":
		return g, apperrors.Conflict("INVALID_TRANSITION", "The agreement is TERMINATED.")
	}
	f.agreement.State = "TERMINATED"
	f.terminated = append(f.terminated, reason)
	return f.agreement, nil
}

// TestManagerDiscoveryQuoteAppointmentAgreementAndAssignment covers the
// owner side of J03: verified search, attested scope (canonical unit,
// category, ISO region), owner authority on every step, acceptance of the
// exact digest, the canonical assignment created from the signed agreement
// and the binding retried until recorded.
func TestManagerDiscoveryQuoteAppointmentAgreementAndAssignment(t *testing.T) {
	pm := newFakeManagers()
	h := newHarness(t, func(h *harness) { h.managers = pm })
	o, other := h.register(true), h.register(true)
	p := h.createProperty(o, "12 Admiralty Way")

	if r := h.get(o, "/managers/search?region_code=NG-LA"); r.status != 200 {
		h.t.Fatalf("search %d %s", r.status, r.body)
	}
	q := h.post(o, "/manager-quotes", map[string]any{"profile_id": ids.New(), "price_book_id": ids.New(), "property_id": p.ID,
		"billing_start": "2026-12-01", "term_months": 12})
	h.expect(q, 201, "")
	if len(pm.quoteReq) != 1 {
		t.Fatal("quote not requested")
	}
	sc := pm.quoteReq[0].Scope
	if len(sc) != 1 || sc[0].PropertyID != p.ID || sc[0].RegionCode != "NG-LA" || sc[0].PropertyCategory != "RESIDENTIAL" || len(sc[0].UnitIDs) != 1 || sc[0].UnitIDs[0] != p.ID {
		t.Fatalf("attested scope %+v", sc)
	}
	var quote struct {
		ID ids.ID `json:"id"`
	}
	q.data(t, &quote)
	if r := h.post(other, "/manager-quotes", map[string]any{"profile_id": ids.New(), "price_book_id": ids.New(), "property_id": p.ID,
		"billing_start": "2026-12-01", "term_months": 12}); r.status != 403 && r.status != 404 {
		t.Fatalf("another owner quotes my property: %d", r.status)
	}
	if r := h.get(other, "/manager-quotes/"+quote.ID.String()); r.status != 404 {
		t.Fatalf("another owner reads my quote: %d", r.status)
	}
	ap := h.post(o, "/manager-appointments", map[string]any{"quote_id": quote.ID})
	h.expect(ap, 201, "")
	var appt struct {
		ID ids.ID `json:"id"`
	}
	ap.data(t, &appt)

	agreement := pm.managerSigns(appt.ID)
	if r := h.post(o, "/manager-agreements/"+agreement.String()+"/accept", map[string]any{"digest": "0000000000000000000000000000000000000000000000000000000000000000"}); r.status != 409 {
		t.Fatalf("wrong digest: %d %s", r.status, r.body)
	}
	if n := h.count(`SELECT count(*) FROM manager_assignments WHERE property_id=$1`, p.ID); n != 0 {
		t.Fatal("no assignment before both acceptances")
	}
	acc := h.post(o, "/manager-agreements/"+agreement.String()+"/accept", map[string]any{"digest": pm.agreement.Digest})
	h.expect(acc, 200, "")
	var res struct {
		Assignments []ids.ID `json:"assignment_ids"`
	}
	acc.data(t, &res)
	if len(res.Assignments) != 1 {
		t.Fatalf("assignments %s", acc.body)
	}
	if s := h.count(`SELECT count(*) FROM manager_assignments WHERE id=$1 AND manager_domain='property-manager' AND manager_ref_id=$2 AND status='ACTIVE'`, res.Assignments[0], pm.manager); s != 1 {
		t.Fatal("the canonical assignment names the manager account and is active once started")
	}
	if n := h.count(`SELECT count(*) FROM outbox_events WHERE event_type='manager.assignment.created.v1' AND aggregate_id=$1`, res.Assignments[0]); n != 1 {
		t.Fatalf("created.v1 events %d", n)
	}
	// Binding back to property-manager-service is retried until recorded.
	pm.failBind = true
	if err := h.app.Service.BindManagerAgreements(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if n := h.count(`SELECT count(*) FROM manager_agreement_links WHERE bind_state='PENDING' AND bind_attempts=1`); n != 1 {
		t.Fatal("a failed binding stays pending")
	}
	pm.failBind = false
	if err := h.app.Service.BindManagerAgreements(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	if len(pm.binds) != 1 || pm.binds[0].SourceAssignmentID != res.Assignments[0] || pm.binds[0].PropertyID != p.ID || pm.binds[0].Status != "ACTIVE" {
		t.Fatalf("binding %+v", pm.binds)
	}
	if n := h.count(`SELECT count(*) FROM manager_agreement_links WHERE bind_state='BOUND'`); n != 1 {
		t.Fatal("binding recorded")
	}
	// A replayed acceptance creates nothing new.
	again := h.post(o, "/manager-agreements/"+agreement.String()+"/accept", map[string]any{"digest": pm.agreement.Digest})
	if again.status != 200 && again.status != 409 {
		t.Fatalf("replayed acceptance %d", again.status)
	}
	if n := h.count(`SELECT count(*) FROM manager_assignments WHERE property_id=$1`, p.ID); n != 1 {
		t.Fatalf("assignments after replay %d", n)
	}
}

// TestManagerAppointmentsUnavailableWithoutPM keeps the fail-closed rule.
func TestManagerAppointmentsUnavailableWithoutPM(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	if r := h.get(o, "/managers/search"); r.status != 503 {
		t.Fatalf("search without property-manager-service: %d", r.status)
	}
}

// appointedManager runs quote, appointment, signatures and binding for p and
// returns the agreement and the owner's assignment.
func appointedManager(t *testing.T, h *harness, pm *fakeManagers, o *owner, p ids.ID) (ids.ID, ids.ID) {
	t.Helper()
	q := h.post(o, "/manager-quotes", map[string]any{"profile_id": ids.New(), "price_book_id": ids.New(), "property_id": p, "billing_start": "2026-12-01", "term_months": 12})
	h.expect(q, 201, "")
	var quote, appt struct {
		ID ids.ID `json:"id"`
	}
	q.data(t, &quote)
	ap := h.post(o, "/manager-appointments", map[string]any{"quote_id": quote.ID})
	h.expect(ap, 201, "")
	ap.data(t, &appt)
	agreement := pm.managerSigns(appt.ID)
	acc := h.post(o, "/manager-agreements/"+agreement.String()+"/accept", map[string]any{"digest": pm.agreement.Digest})
	h.expect(acc, 200, "")
	var res struct {
		Assignments []ids.ID `json:"assignment_ids"`
	}
	acc.data(t, &res)
	if err := h.app.Service.BindManagerAgreements(context.Background(), 10); err != nil {
		t.Fatal(err)
	}
	return agreement, res.Assignments[0]
}

// TestManagerAgreementAmendmentAndTermination covers the owner side of J06
// and of termination: the owner service attests the amended scope, the
// owner explicitly accepts the exact version, the accepted change is applied
// to the canonical assignment and reported (retried until both parties
// accepted), and termination revokes the assignment at once and records the
// termination at PM, retried until recorded.
func TestManagerAgreementAmendmentAndTermination(t *testing.T) {
	pm := newFakeManagers()
	h := newHarness(t, func(h *harness) { h.managers = pm })
	o, other := h.register(true), h.register(true)
	p := h.createProperty(o, "3 Bourdillon Road")
	agreement, assignment := appointedManager(t, h, pm, o, p.ID)
	base := "/manager-agreements/" + agreement.String()
	today := time.Now().UTC().Format("2006-01-02")

	if r := h.post(other, base+"/amend", map[string]any{"term_months": 18, "effective_on": today, "reason": "Longer term"}); r.status != 404 && r.status != 403 {
		t.Fatalf("another owner amends: %d", r.status)
	}
	am := h.post(o, base+"/amend", map[string]any{"term_months": 18, "effective_on": today, "reason": "Longer term"})
	h.expect(am, 201, "")
	if len(pm.amendReq) != 1 || len(pm.amendReq[0].Scope) != 1 || pm.amendReq[0].Scope[0].PropertyID != p.ID || pm.amendReq[0].Scope[0].RegionCode != "NG-LA" || pm.amendReq[0].TermMonths != 18 {
		t.Fatalf("attested amendment %+v", pm.amendReq)
	}
	var x struct {
		ID     ids.ID `json:"id"`
		Digest string `json:"digest"`
	}
	am.data(t, &x)
	path := base + "/amendments/" + x.ID.String()
	if r := h.get(o, path); r.status != 200 {
		t.Fatalf("amendment readback %d", r.status)
	}
	if r := h.post(o, path+"/accept", map[string]any{"digest": "0000000000000000000000000000000000000000000000000000000000000000"}); r.status != 409 {
		t.Fatalf("wrong digest: %d", r.status)
	}
	h.expect(h.post(o, path+"/accept", map[string]any{"digest": x.Digest}), 200, "")
	work := func() {
		t.Helper()
		if _, err := h.app.Pool.Exec(context.Background(), `UPDATE manager_agreement_tasks SET next_attempt_at=now() WHERE state='OPEN'`); err != nil {
			t.Fatal(err)
		}
		if err := h.app.Service.ProcessManagerAgreementTasks(context.Background(), 10); err != nil {
			t.Fatal(err)
		}
	}
	work()
	if n := h.count(`SELECT count(*) FROM manager_agreement_tasks WHERE kind='AMENDMENT' AND state='OPEN' AND attempts=1`); n != 1 || len(pm.effective) != 0 {
		t.Fatal("nothing is applied before the manager accepts")
	}
	pm.acceptAmendment(x.ID, "MANAGER")
	work()
	if len(pm.effective) != 1 || pm.effective[0] != x.ID {
		t.Fatalf("effective reported %v", pm.effective)
	}
	if n := h.count(`SELECT count(*) FROM manager_agreement_tasks WHERE kind='AMENDMENT' AND state='DONE' AND outcome='EFFECTIVE'`); n != 1 {
		t.Fatal("amendment task done")
	}
	if n := h.count(`SELECT count(*) FROM manager_assignments WHERE id=$1 AND ends_at::date='2027-07-01'`, assignment); n != 1 {
		t.Fatal("the assignment follows the amended term (agreement start + 18 months)")
	}
	if n := h.count(`SELECT count(*) FROM outbox_events WHERE event_type='manager.assignment.updated.v1' AND aggregate_id=$1`, assignment); n < 1 {
		t.Fatal("updated.v1 for the amended assignment")
	}

	// Termination: access ends here at once; PM is told until it records it.
	pm.failTerminate = true
	tr := h.post(o, base+"/terminate", map[string]any{"reason": "Selling the property"})
	h.expect(tr, 200, "")
	var ended struct {
		Revoked []ids.ID `json:"revoked_assignment_ids"`
		PM      string   `json:"pm_termination"`
	}
	tr.data(t, &ended)
	if len(ended.Revoked) != 1 || ended.Revoked[0] != assignment || ended.PM != "PENDING" {
		t.Fatalf("termination %s", tr.body)
	}
	if n := h.count(`SELECT count(*) FROM manager_assignments WHERE id=$1 AND status='REVOKED'`, assignment); n != 1 {
		t.Fatal("assignment revoked at once")
	}
	if n := h.count(`SELECT count(*) FROM outbox_events WHERE event_type='manager.assignment.revoked.v1' AND aggregate_id=$1`, assignment); n != 1 {
		t.Fatal("revoked.v1 published")
	}
	work()
	if n := h.count(`SELECT count(*) FROM manager_agreement_tasks WHERE kind='TERMINATION' AND state='OPEN' AND attempts=1`); n != 1 {
		t.Fatal("termination retried while PM is down")
	}
	pm.failTerminate = false
	work()
	if len(pm.terminated) != 1 || pm.terminated[0] != "Selling the property" {
		t.Fatalf("PM termination %v", pm.terminated)
	}
	if n := h.count(`SELECT count(*) FROM manager_agreement_tasks WHERE kind='TERMINATION' AND state='DONE' AND outcome='TERMINATED'`); n != 1 {
		t.Fatal("termination task done")
	}
	if r := h.post(o, base+"/terminate", map[string]any{"reason": "Again"}); r.status != 200 {
		t.Fatalf("repeated termination is harmless: %d %s", r.status, r.body)
	}
}

// TestManagerReportsThroughTheOwnerApp: the owner reads the reports its
// manager submitted on its property in the owner app; another owner is
// refused before property-manager-service is asked.
func TestManagerReportsThroughTheOwnerApp(t *testing.T) {
	h := newHarness(t, func(h *harness) { h.managers = newFakeManagers() })
	o := h.register(true)
	p := h.createProperty(o, "12 Report Close")
	h.expect(h.get(o, "/properties/"+p.ID.String()+"/manager-reports"), 200, "")
	h.expect(h.get(o, "/properties/"+p.ID.String()+"/manager-reports/"+ids.New().String()), 404, "")
	other := h.register(true)
	if r := h.get(other, "/properties/"+p.ID.String()+"/manager-reports"); r.status != 403 && r.status != 404 {
		t.Fatalf("another owner read the reports: %d %s", r.status, r.body)
	}
}

// TestOwnerRatesAndComplainsAboutTheManager covers the owner app half of
// S14-04/05: the owner rates and complains about the manager of an accepted
// assignment through property-manager-service (which keeps the rating and
// raises the complaint in admin-service); a proposal the manager never
// accepted is not a relationship; another owner cannot use the assignment.
func TestOwnerRatesAndComplainsAboutTheManager(t *testing.T) {
	pm := newFakeManagers()
	h := newHarness(t, func(h *harness) { h.managers = pm })
	o := h.register(true)
	p := h.createProperty(o, "14 Rating Road")
	mgr := &serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: ids.New()}
	r := h.post(o, "/manager-proposals", map[string]any{"property_id": p.ID, "manager_domain": "property-manager", "manager_ref_id": mgr.ActorID, "manager_display_name": "Rated Managers",
		"role_type": "INSPECTION_ONLY", "fee_type": "NONE"})
	h.expect(r, 201, "")
	var pr usecases.ProposalView
	r.data(t, &pr)
	now := h.clock.now()
	r = h.post(o, "/manager-assignments", map[string]any{"proposal_id": pr.ID, "starts_at": now, "ends_at": now.Add(30 * 24 * time.Hour), "spend_limit_minor": 0, "emergency_limit_minor": 0, "currency": "NGN"})
	h.expect(r, 201, "")
	var as usecases.AssignmentView
	r.data(t, &as)
	rating := map[string]any{"score": 4, "comment": "Responsive"}
	if as.Status == "PROPOSED" {
		h.expect(h.post(o, "/manager-assignments/"+as.ID.String()+"/rating", rating), 422, "NO_VERIFIED_RELATIONSHIP")
	}
	h.expect(h.do(call{method: "POST", path: "/internal/v1/owner/manager-assignments/" + as.ID.String() + "/respond", as: platform.PropertyManagerService, delegate: mgr, key: key(), body: map[string]any{"decision": "ACCEPT"}}), 200, "")
	h.expect(h.post(o, "/manager-assignments/"+as.ID.String()+"/rating", map[string]any{"score": 9}), 400, "")
	h.expect(h.post(o, "/manager-assignments/"+as.ID.String()+"/rating", rating), 201, "")
	h.expect(h.post(o, "/manager-assignments/"+as.ID.String()+"/complaints", map[string]any{"category": "CONDUCT", "description": "Missed two inspections without notice"}), 201, "")
	other := h.register(true)
	if r := h.post(other, "/manager-assignments/"+as.ID.String()+"/complaints", map[string]any{"category": "CONDUCT", "description": "Not my assignment at all"}); r.status < 400 {
		t.Fatalf("another owner complained through the assignment: %d", r.status)
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if len(pm.trust) != 2 || pm.trust[0]["kind"] != "ratings" || pm.trust[1]["kind"] != "complaints" {
		t.Fatalf("relayed to PM: %v", pm.trust)
	}
}
