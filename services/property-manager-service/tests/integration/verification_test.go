package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// fakeVerification is a stateful stand-in for verification-service at the
// HTTP boundary (test double; the real process runs in tests/e2e). It keeps
// the case state machine and idempotent creates, and lets the test decide.
type fakeVerification struct {
	mu       sync.Mutex
	cases    map[ids.ID]map[string]any
	byKey    map[string]ids.ID
	evidence map[ids.ID][]string
	calls    []string
	down     bool
}

func newFakeVerification(t *testing.T) (*fakeVerification, *httptest.Server) {
	f := &fakeVerification{cases: map[ids.ID]map[string]any{}, byKey: map[string]ids.ID{}, evidence: map[ids.ID][]string{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeVerification) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	write := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": v})
	}
	if f.down {
		w.WriteHeader(503)
		_, _ = w.Write([]byte(`{"error":{"code":"UNAVAILABLE","message":"down"}}`))
		return
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		w.WriteHeader(401)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/internal/v1/verifications"), "/")
	if len(parts) == 1 && r.Method == http.MethodPost {
		if id, ok := f.byKey[r.Header.Get("Idempotency-Key")]; ok {
			write(201, f.cases[id])
			return
		}
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		id := ids.New()
		ref, _ := in["caller_reference"].(string)
		c := map[string]any{"verification_id": id, "verification_type": in["verification_type"], "status": "DRAFT", "caller_reference": ref, "subject": in["subject"]}
		f.cases[id], f.byKey[r.Header.Get("Idempotency-Key")] = c, id
		write(201, c)
		return
	}
	id, err := ids.Parse(parts[1])
	c, ok := f.cases[id]
	if err != nil || !ok {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":{"code":"VERIFICATION_NOT_FOUND","message":"not found"}}`))
		return
	}
	switch {
	case len(parts) == 2 && r.Method == http.MethodGet:
		write(200, c)
	case len(parts) == 3 && parts[2] == "evidence":
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.evidence[id] = append(f.evidence[id], in["evidence_type"].(string))
		write(201, map[string]any{"evidence_id": ids.New(), "media_id": in["media_id"], "evidence_type": in["evidence_type"]})
	case len(parts) == 3 && parts[2] == "submit":
		if c["status"] == "DRAFT" {
			c["status"] = "SUBMITTED"
		}
		write(200, c)
	case len(parts) == 3 && parts[2] == "process":
		if c["status"] == "SUBMITTED" {
			c["status"] = "PROCESSING"
		}
		write(200, c)
	default:
		w.WriteHeader(404)
	}
}

func (f *fakeVerification) decide(id string, status string, expires *time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	vid, _ := ids.Parse(id)
	f.cases[vid]["status"] = status
	if expires != nil {
		f.cases[vid]["expires_at"] = expires.UTC().Format(time.RFC3339Nano)
	}
}

func verificationClient(t *testing.T, k *kit, url string) *httpx.Client {
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.VerificationService), Tokens: k.RT.Cfg.Identity.Signer, Timeout: 5 * time.Second, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestVerificationCasesReferenceOnlyAndOnboarding covers S04-12/S04-13:
// identity, licence and insurance cases are opened at verification-service
// for the manager's own account, only typed references and read-back status
// are kept, onboarding follows the identity decision, expiry is observed and
// another manager cannot see or act on the case.
func TestVerificationCasesReferenceOnlyAndOnboarding(t *testing.T) {
	fake, srv := newFakeVerification(t)
	k := newKitWithVerification(t, func(rt *domainkit.Runtime) verification.Client {
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: string(platform.VerificationService), Tokens: rt.Cfg.Identity.Signer, Timeout: 5 * time.Second, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return c
	})
	mgr, other := k.Account("vera@pm.test"), k.Account("otto@pm.test")

	if r := k.Actor(mgr, "POST", "/verification-cases", "v-bad", map[string]any{"verification_type": "INSURANCE_COVER", "reference": "insurance:lower"}); r.Status != 400 {
		t.Fatalf("malformed insurance reference: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/verification-cases", "v-bad2", map[string]any{"verification_type": "BUSINESS"}); r.Status != 400 {
		t.Fatalf("type not offered to managers here: %d", r.Status)
	}
	create := k.Actor(mgr, "POST", "/verification-cases", "v-id-1", map[string]any{"verification_type": "IDENTITY"})
	again := k.Actor(mgr, "POST", "/verification-cases", "v-id-1", map[string]any{"verification_type": "IDENTITY"})
	if create.Status != 201 || again.Data()["id"] != create.Data()["id"] {
		t.Fatalf("create %d %s / replay %s", create.Status, create.Raw, again.Raw)
	}
	ref := create.Data()
	id := ref["id"].(string)
	creates := 0
	for _, c := range fake.calls {
		if c == "POST /internal/v1/verifications" {
			creates++
		}
	}
	if n := creates; n != 1 {
		t.Fatalf("idempotent create must reach verification-service once, got %d (%v)", n, fake.calls)
	}
	var subject map[string]any
	for _, c := range fake.cases {
		subject = c["subject"].(map[string]any)
	}
	if subject["subject_domain"] != "property-manager" || subject["subject_id"] != mgr.String() || subject["subject_type"] != "USER" {
		t.Fatalf("subject must be the signed-in manager: %v", subject)
	}
	if r := k.Actor(other, "GET", "/verification-cases/"+id, "", nil); r.Status != 404 {
		t.Fatalf("another manager's case: %d", r.Status)
	}
	if r := k.Actor(other, "POST", "/verification-cases/"+id+"/evidence", "ev-x", map[string]any{"media_id": ids.New(), "evidence_type": "ID_DOCUMENT_FRONT"}); r.Status != 404 {
		t.Fatalf("another manager's evidence: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/verification-cases/"+id+"/evidence", "ev-1", map[string]any{"media_id": ids.New(), "evidence_type": "ID_DOCUMENT_FRONT"}); r.Status != 201 {
		t.Fatalf("evidence %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/verification-cases/"+id+"/submit", "sub-stale", map[string]any{"version": 99}); r.Status != 409 {
		t.Fatalf("stale version: %d", r.Status)
	}
	sub := k.Actor(mgr, "POST", "/verification-cases/"+id+"/submit", "sub-1", map[string]any{"version": ref["version"]})
	if sub.Status != 200 || sub.Data()["status"] != "PROCESSING" {
		t.Fatalf("submit %d %s", sub.Status, sub.Raw)
	}
	if r := k.Actor(mgr, "POST", "/verification-cases/"+id+"/evidence", "ev-2", map[string]any{"media_id": ids.New(), "evidence_type": "SELFIE"}); r.Status != 409 {
		t.Fatalf("evidence after submission: %d", r.Status)
	}
	me := k.Actor(mgr, "GET", "/me", "", nil).Data()
	if me["onboarding_state"] != "VERIFICATION_PENDING" {
		t.Fatalf("onboarding after submit %v", me["onboarding_state"])
	}

	// verification-service decides; the manager's read refreshes the reference.
	expires := time.Now().Add(365 * 24 * time.Hour)
	fake.decide(ref["verification_id"].(string), "VERIFIED", &expires)
	got := k.Actor(mgr, "GET", "/verification-cases/"+id, "", nil).Data()
	if got["status"] != "VERIFIED" || got["expires_at"] == nil {
		t.Fatalf("read-back %v", got)
	}
	if s := k.Actor(mgr, "GET", "/me", "", nil).Data()["onboarding_state"]; s != "VERIFIED" {
		t.Fatalf("onboarding after verified %v", s)
	}
	if n := k.scalar(`SELECT count(*) FROM outbox_events WHERE event_type='property_manager.verification.changed.v1'`).(int64); n < 3 {
		t.Fatalf("verification.changed events %d", n)
	}

	// Expiry observed by the worker sweep restricts onboarding again.
	past := time.Now().Add(-time.Hour)
	fake.decide(ref["verification_id"].(string), "EXPIRED", &past)
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE verification_refs SET last_synced_at=now()-interval '5 minutes'`); err != nil {
		t.Fatal(err)
	}
	if err := verification.New(k.RT, verificationClient(t, k, srv.URL)).Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := k.scalar(`SELECT status FROM verification_refs WHERE id=$1`, id); s != "EXPIRED" {
		t.Fatalf("expired ref %v", s)
	}
	if s := k.Actor(mgr, "GET", "/me", "", nil).Data()["onboarding_state"]; s != "CONTACT_VERIFIED" {
		t.Fatalf("an expired identity removes VERIFIED onboarding: %v", s)
	}

	// Licence and insurance references; one open case per type and reference.
	if r := k.Actor(mgr, "POST", "/verification-cases", "lic-1", map[string]any{"verification_type": "PROFESSIONAL_CREDENTIAL", "reference": "licence:ESVARBON"}); r.Status != 201 {
		t.Fatalf("licence %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/verification-cases", "ins-1", map[string]any{"verification_type": "INSURANCE_COVER", "reference": "insurance:PROFESSIONAL_INDEMNITY"}); r.Status != 201 {
		t.Fatalf("insurance %d %s", r.Status, r.Raw)
	}
	if n := len(k.Actor(mgr, "GET", "/verification-cases", "", nil).Items()); n != 3 {
		t.Fatalf("manager's references %d", n)
	}
	if n := len(k.Actor(other, "GET", "/verification-cases", "", nil).Items()); n != 0 {
		t.Fatalf("isolation: %d", n)
	}

	// Outage: nothing is fabricated.
	fake.mu.Lock()
	fake.down = true
	fake.mu.Unlock()
	if r := k.Actor(mgr, "POST", "/verification-cases", "ins-2", map[string]any{"verification_type": "INSURANCE_COVER", "reference": "insurance:PUBLIC_LIABILITY"}); r.Status != 503 {
		t.Fatalf("outage must not create a reference: %d %s", r.Status, r.Raw)
	}
	if n := k.scalar(`SELECT count(*) FROM verification_refs WHERE reference='insurance:PUBLIC_LIABILITY'`).(int64); n != 0 {
		t.Fatal("no reference without a verification-service case")
	}

	// Not configured: unavailable, never simulated.
	none := newKit(t)
	m := none.Account("nobody@pm.test")
	if r := none.Actor(m, "POST", "/verification-cases", "n-1", map[string]any{"verification_type": "IDENTITY"}); r.Status != 503 {
		t.Fatalf("unconfigured verification: %d", r.Status)
	}
}
