package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/integrations/providers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type basisResult struct {
	Status   string `json:"status"`
	Decision *struct {
		DecisionSource  string `json:"decision_source"`
		DecisionBasis   string `json:"decision_basis"`
		SourceConsulted *struct {
			Name        string `json:"name"`
			Reference   string `json:"reference"`
			ConsultedOn string `json:"consulted_on"`
		} `json:"source_consulted"`
	} `json:"decision"`
}

func (h *harness) basis(id ids.ID) basisResult {
	h.t.Helper()
	r := h.do(call{method: "GET", path: "/internal/v1/verifications/" + id.String() + "/result", as: platform.IndividualOwnerService})
	var out basisResult
	r.data(h.t, &out)
	return out
}

// The three kinds of decision never look alike, in the result, in the stored
// case or in the event that other services act on.
func TestDecisionsSayWhatTheyRestOn(t *testing.T) {
	h := newHarness(t)
	event := func(id ids.ID, want string) {
		t.Helper()
		if n := h.count(`SELECT count(*) FROM outbox_events WHERE aggregate_id='` + id.String() + `' AND event_type='verification.verified.v1' AND payload->>'decision_basis'='` + want + `'`); n != 1 {
			t.Fatalf("the event does not say %s", want)
		}
	}

	test := h.createReady(ids.New(), "", nil)
	h.submitAndProcess(test)
	h.dispatch()
	if d := h.basis(test).Decision; d == nil || d.DecisionBasis != "TEST_ADAPTER" || d.DecisionSource != "PROVIDER" {
		t.Fatalf("a test answer looks real: %+v", d)
	}
	event(test, "TEST_ADAPTER")

	checked := h.createReady(ids.New(), "fake-kyc", nil)
	h.submitAndProcess(checked)
	h.dispatch()
	if d := h.basis(checked).Decision; d == nil || d.DecisionBasis != "PROVIDER_CHECK" {
		t.Fatalf("provider: %+v", d)
	}
	event(checked, "PROVIDER_CHECK")

	read := h.createReady(ids.New(), "", map[string]string{"sandbox_outcome": "INCONCLUSIVE"})
	h.submitAndProcess(read)
	h.dispatch()
	if d := h.basis(read).Decision; d != nil {
		t.Fatalf("decided too early: %+v", d)
	}
	admin := adminActor()
	decide := func(source map[string]any) result {
		return h.do(call{method: "POST", path: "/internal/v1/verifications/" + read.String() + "/manual-review/decision", as: platform.AdminService, actor: admin,
			key: ids.New().String(), body: map[string]any{"decision": "VERIFIED", "reason_code": "DOCS_CONFIRMED", "source_consulted": source}})
	}
	for name, bad := range map[string]map[string]any{
		"no reference": {"name": "Lands registry", "reference": " ", "consulted_on": "2026-01-05"},
		"no day":       {"name": "Lands registry", "reference": "LR-1", "consulted_on": "yesterday"},
		"future":       {"name": "Lands registry", "reference": "LR-1", "consulted_on": h.clock.now().AddDate(0, 0, 2).Format(time.DateOnly)},
	} {
		if r := decide(bad); r.status != 400 {
			t.Fatalf("%s: %d %s", name, r.status, r.body)
		}
	}
	if r := decide(map[string]any{"name": "Lands registry", "reference": "LR-1", "consulted_on": "2026-01-05"}); r.status != 200 {
		t.Fatalf("decision: %d %s", r.status, r.body)
	}
	d := h.basis(read).Decision
	if d == nil || d.DecisionSource != "MANUAL_REVIEW" || d.DecisionBasis != "DOCUMENT_REVIEW" || d.SourceConsulted == nil || d.SourceConsulted.Reference != "LR-1" || d.SourceConsulted.ConsultedOn != "2026-01-05" {
		t.Fatalf("a register that a person looked up must stay a document review: %+v", d)
	}
	event(read, "DOCUMENT_REVIEW")

	// The database refuses a person's decision that calls itself something else.
	for _, sql := range []string{
		`UPDATE verification_decisions SET decision_basis='AUTHORITATIVE_SOURCE' WHERE verification_id=$1`,
		`UPDATE verification_decisions SET consulted_reference=NULL WHERE verification_id=$1`,
	} {
		if _, err := h.db.Pool.Exec(context.Background(), sql, read); err == nil {
			t.Fatalf("accepted: %s", sql)
		}
	}
}

// Without a provider every type still works, decided by staff, and the queue
// says that nothing was checked automatically.
func TestStaffDecideWhileNoProviderIsChosen(t *testing.T) {
	reg, err := providers.NewRegistry(providers.PersonName, providers.Person{AllTypes: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range domain.Types() {
		p, err := reg.Select("", kind)
		if err != nil || p.Basis(kind) != domain.BasisDocumentReview {
			t.Fatalf("%s: %v", kind, err)
		}
	}
	h := newHarnessWith(t, providers.PersonName, providers.Person{AllTypes: true})
	id := h.createReady(ids.New(), "", nil)
	h.submitAndProcess(id)
	h.dispatch()
	if s := h.status(id); s != "MANUAL_REVIEW" {
		t.Fatalf("status %s", s)
	}
	if n := h.count(`SELECT count(*) FROM manual_reviews WHERE reason='NO_AUTOMATED_CHECK'`); n != 1 {
		t.Fatal("the queue hides that nothing was checked")
	}
	if n := h.count(`SELECT count(*) FROM verification_decisions`); n != 0 {
		t.Fatal("decided without a person")
	}
}

// A review can move on when the administrator who holds it cannot finish it.
func TestReviewIsTakenOver(t *testing.T) {
	h := newHarness(t)
	id := h.createReady(ids.New(), "", map[string]string{"sandbox_outcome": "INCONCLUSIVE"})
	h.submitAndProcess(id)
	h.dispatch()
	base := "/internal/v1/verifications/" + id.String() + "/manual-review/"
	first, second := adminActor(), adminActor()
	move := func(c call, reason string) result {
		c.method, c.path, c.key, c.body = "POST", base+"reassign", ids.New().String(), map[string]any{"reason": reason}
		return h.do(c)
	}
	if r := move(call{as: platform.AdminService, actor: second}, "nobody has it"); r.status != 409 {
		t.Fatalf("free review: %d", r.status)
	}
	if r := h.do(call{method: "POST", path: base + "assign", as: platform.AdminService, actor: first, key: ids.New().String()}); r.status != 200 {
		t.Fatalf("assign: %d", r.status)
	}
	if r := move(call{as: platform.IndividualOwnerService}, "let me decide"); r.status != 403 {
		t.Fatalf("a domain service took a review: %d", r.status)
	}
	if r := move(call{as: platform.AdminService, actor: second}, " "); r.status != 400 {
		t.Fatalf("no reason: %d", r.status)
	}
	if r := move(call{as: platform.AdminService, actor: second}, "First reviewer is on leave"); r.status != 200 {
		t.Fatalf("take over: %d %s", r.status, r.body)
	}
	decide := call{method: "POST", path: base + "decision", as: platform.AdminService, body: map[string]any{"decision": "REJECTED", "reason_code": "DOCUMENT_UNREADABLE"}}
	decide.actor, decide.key = first, ids.New().String()
	if r := h.do(decide); r.status != 409 {
		t.Fatalf("the first reviewer still decides: %d", r.status)
	}
	decide.actor, decide.key = second, ids.New().String()
	if r := h.do(decide); r.status != 200 {
		t.Fatalf("decision: %d %s", r.status, r.body)
	}
	if n := h.count(`SELECT count(*) FROM audit_events WHERE action='verification.manual_review_reassigned' AND metadata->>'reason'='First reviewer is on leave'`); n != 1 {
		t.Fatal("the take-over is not in the trail")
	}
}
