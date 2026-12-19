package integration

import (
	"encoding/base32"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

// paymentDouble is a recording contract double of the Payment Service
// financial-policy API (service-level test only; cross-service E2E uses
// the real Payment Service). It mirrors Payment's idempotency-per-id,
// immutability, atomic supersession and deactivation semantics.
type paymentDouble struct {
	mu            sync.Mutex
	mode          string // "", "down" (503 everything), "apply-then-503", "reject"
	policies      map[string]map[string]any
	deactivations map[string]map[string]any
	inserts       int
	puts          int
}

func newPaymentDouble() *paymentDouble {
	return &paymentDouble{policies: map[string]map[string]any{}, deactivations: map[string]map[string]any{}}
}

func (d *paymentDouble) setMode(m string) { d.mu.Lock(); d.mode = m; d.mu.Unlock() }

func (d *paymentDouble) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	fail := func(status int, code string) {
		reply(status, map[string]any{"error": map[string]any{"code": code, "message": "Financial operation rejected."}})
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		fail(401, "AUTHENTICATION_REQUIRED")
		return
	}
	if d.mode == "down" {
		fail(503, "SERVICE_UNAVAILABLE")
		return
	}
	body := map[string]any{}
	if r.Method == http.MethodPost {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	path := strings.TrimPrefix(r.URL.Path, "/internal/v1")
	switch {
	case r.Method == "GET" && path == "/financial-policy-families":
		reply(200, map[string]any{"data": []map[string]any{
			{"policy_key": "MIXED_GOODS_SERVICES", "release_conditions": []string{"ACCEPTANCE"}, "fee_components": []string{"MATERIALS", "LABOUR", "GOODS"}},
			{"policy_key": "HOTEL", "release_conditions": []string{"RATE_PLAN", "FOLIO", "CHECK_IN", "CHECK_OUT", "EXTRAS", "NO_SHOW"}, "regulated_partner_required": false, "enabled": false},
			{"policy_key": "REGULATED_FINANCE", "release_conditions": []string{"PARTNER_CONTRACT", "PARTNER_APPROVAL"}, "regulated_partner_required": true, "enabled": false},
		}})
	case r.Method == "POST" && path == "/financial-policies":
		d.puts++
		if d.mode == "reject" {
			fail(422, "APPROVED_POLICY_PACK_REQUIRED")
			return
		}
		id := body["policy_id"].(string)
		raw, _ := json.Marshal(body)
		if prev, ok := d.policies[id]; ok {
			pr, _ := json.Marshal(prev)
			if string(pr) != string(raw) {
				fail(409, "POLICY_VERSION_IMMUTABLE")
				return
			}
			reply(200, map[string]any{"data": prev})
			return
		}
		if old, ok := body["supersedes_policy_id"].(string); ok {
			if _, done := d.deactivations[id]; !done {
				d.deactivations[id] = map[string]any{"decision_id": id, "policy_id": old, "effective_at": body["effective_from"], "evidence_ref": "superseded-by:" + id}
			}
		}
		d.policies[id] = body
		d.inserts++
		if d.mode == "apply-then-503" {
			fail(503, "SERVICE_UNAVAILABLE")
			return
		}
		reply(200, map[string]any{"data": body})
	case r.Method == "GET" && strings.HasPrefix(path, "/financial-policies/") && strings.HasSuffix(path, "/revenue"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/financial-policies/"), "/revenue")
		p, ok := d.policies[id]
		if !ok {
			fail(404, "FINANCIAL_RECORD_NOT_FOUND")
			return
		}
		version := p["version"]
		if d.mode == "wrong-version" {
			version = "other"
		}
		item := map[string]any{"legal_entity": "test-only", "allocations": 1, "allocated_gross_minor": 1050, "beneficiary_net_minor": 980, "commission_allocated_minor": 20, "gmv_minor": 1000, "tax_minor": 50}
		items := []any{item}
		if d.mode == "duplicate-entity" {
			items = append(items, item)
		}
		if d.mode == "wrong-gross" {
			item["allocated_gross_minor"] = 1000
		}
		reply(200, map[string]any{"data": map[string]any{"policy_id": id, "policy_key": p["policy_key"], "policy_version": version, "currency": p["currency"], "observed_at": time.Now().UTC(), "items": items}})
	case r.Method == "GET" && strings.HasPrefix(path, "/financial-policies/"):
		p, ok := d.policies[strings.TrimPrefix(path, "/financial-policies/")]
		if !ok {
			fail(404, "FINANCIAL_RECORD_NOT_FOUND")
			return
		}
		reply(200, map[string]any{"data": p})
	case r.Method == "POST" && path == "/financial-policies/resolve":
		var best map[string]any
		now, _ := time.Parse(time.RFC3339Nano, body["effective_at"].(string))
		for id, p := range d.policies {
			if p["policy_key"] != body["policy_key"] || p["jurisdiction"] != body["jurisdiction"] || p["currency"] != body["currency"] || p["contract_type"] != body["contract_type"] || p["product"] != body["product"] {
				continue
			}
			off := false
			for _, x := range d.deactivations {
				if x["policy_id"] == id {
					at, _ := time.Parse(time.RFC3339, x["effective_at"].(string))
					off = off || !at.After(now)
				}
			}
			from, _ := time.Parse(time.RFC3339, p["effective_from"].(string))
			if !off && !from.After(now) && (best == nil || p["effective_from"].(string) > best["effective_from"].(string)) {
				best = p
			}
		}
		if best == nil {
			fail(403, "APPROVED_POLICY_PACK_REQUIRED")
			return
		}
		reply(200, map[string]any{"data": best})
	case r.Method == "POST" && path == "/financial-policy-deactivations":
		id := body["decision_id"].(string)
		if _, ok := d.policies[body["policy_id"].(string)]; !ok {
			fail(404, "FINANCIAL_RECORD_NOT_FOUND")
			return
		}
		if _, ok := d.deactivations[id]; !ok {
			d.deactivations[id] = body
		}
		reply(200, map[string]any{"data": map[string]bool{"recorded": true}})
	case r.Method == "GET" && strings.HasPrefix(path, "/financial-policy-deactivations/"):
		x, ok := d.deactivations[strings.TrimPrefix(path, "/financial-policy-deactivations/")]
		if !ok {
			fail(404, "FINANCIAL_RECORD_NOT_FOUND")
			return
		}
		reply(200, map[string]any{"data": x})
	default:
		fail(404, "NOT_FOUND")
	}
}

func (d *paymentDouble) counts() (int, int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.inserts, d.puts
}

func hotelDraft(version string, from time.Time) map[string]any {
	return map[string]any{"policy_key": "HOTEL", "jurisdiction": "NG", "currency": "NGN", "contract_type": "HOTEL_STAY", "product": "ROOM", "version": version,
		"effective_from": from, "cancellation_policy_ref": "FLEXIBLE-24H:v1", "refund_policy_ref": "REFUND:v1", "dispute_policy_ref": "DISPUTE:v1", "adjustment_policy_ref": "ADJUST:v1",
		"release_conditions": []string{"CHECK_IN"}, "evidence_services": []string{"business-operations-service"}, "schedules": []string{"ONE_TIME"},
		"withdrawal_limit_minor": 5000000, "dual_approval_above_minor": 1000000}
}

func TestFinancialPolicyAuthoringMakerCheckerActivationAndRevocation(t *testing.T) {
	pay := newPaymentDouble()
	ps := httptest.NewServer(pay)
	t.Cleanup(ps.Close)
	sealer, _ := totp.NewSealer("mfa-test", []byte("0123456789abcdef0123456789abcdef"))
	clk := &clock{now: time.Now().UTC()}
	var deps usecases.Deps
	k := domaintest.New(t, platform.AdminService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Now = clk.Now
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: ps.URL, Audience: string(platform.PaymentService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		deps = usecases.Deps{Sealer: sealer, Payment: c}
		return usecases.NewWith(rt, deps)
	})
	sweep := usecases.FinancialPolicySweep(k.RT, deps)
	sup := k.Account("supervisor@admin.test")
	author := k.Account("author@admin.test")
	approver := k.Account("approver@admin.test")
	outsider := k.Account("outsider@admin.test")

	enrol := func(account ids.ID) []byte {
		en := k.Actor(account, "POST", "/mfa/enrol", "", nil)
		if en.Status != 201 {
			t.Fatalf("enrol %d %s", en.Status, en.Raw)
		}
		secret, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(en.Data()["secret"].(string))
		if r := k.Actor(account, "POST", "/mfa/confirm", "", map[string]any{"code": clk.code(secret)}); r.Status != 200 {
			t.Fatalf("confirm %d %s", r.Status, r.Raw)
		}
		return secret
	}
	supSecret := enrol(sup)
	step := func(account ids.ID, path, key string, body any, code string) domaintest.Response {
		return k.ActorWithHeaders(account, "POST", path, key, body, map[string]string{usecases.HeaderMFA: code})
	}
	// The author also holds the approver role, so self-approval is refused
	// by identity (maker-checker), not merely by role.
	grant := func(account ids.ID, roles ...string) {
		if r := step(sup, "/accounts/"+account.String()+"/roles", "grant-"+account.String(), map[string]any{"roles": roles, "reason": "Finance policy duties"}, clk.code(supSecret)); r.Status != 200 {
			t.Fatalf("grant %d %s", r.Status, r.Raw)
		}
	}
	grant(author, usecases.RoleFinancePolicyAuthor, usecases.RoleFinancePolicyApprover)
	grant(approver, usecases.RoleFinancePolicyApprover)
	authorSecret := enrol(author)
	approverSecret := enrol(approver)

	// Unauthorised actors.
	if r := k.Actor(outsider, "GET", "/financial-policies", "", nil); r.Status != 403 {
		t.Fatalf("outsider list %d", r.Status)
	}
	if r := k.Actor(outsider, "POST", "/financial-policies", "x0", hotelDraft("v1", clk.Now().Add(-time.Hour))); r.Status != 403 {
		t.Fatalf("outsider create %d", r.Status)
	}
	if r := k.Actor(approver, "POST", "/financial-policies", "x1", hotelDraft("v1", clk.Now().Add(-time.Hour))); r.Status != 403 {
		t.Fatalf("approver-only create %d", r.Status)
	}

	// Validation against Payment families and threshold sanity.
	bad := hotelDraft("v1", clk.Now().Add(-time.Hour))
	bad["release_conditions"] = []string{"POSSESSION"}
	bad["currency"] = "XXZ"
	bad["dual_approval_above_minor"] = 9000000
	bad["owner_commission_bps"] = 500
	if r := k.Actor(author, "POST", "/financial-policies", "c0", bad); r.Status != 422 || !strings.Contains(string(r.Raw), "CATEGORY_CONDITION_MISMATCH") || !strings.Contains(string(r.Raw), "INVALID_CURRENCY") ||
		!strings.Contains(string(r.Raw), "DUAL_APPROVAL_ABOVE_LIMIT") || !strings.Contains(string(r.Raw), "COMMISSION_CONTRACT_REQUIRED") {
		t.Fatalf("validation %d %s", r.Status, r.Raw)
	}
	reg := hotelDraft("v1", clk.Now())
	reg["policy_key"], reg["release_conditions"] = "REGULATED_FINANCE", []string{"PARTNER_CONTRACT"}
	if r := k.Actor(author, "POST", "/financial-policies", "c0b", reg); r.Status != 422 || !strings.Contains(string(r.Raw), "PARTNER_APPROVAL_REQUIRED") {
		t.Fatalf("regulated %d %s", r.Status, r.Raw)
	}
	// Payment down: scope cannot be validated, nothing is created.
	pay.setMode("down")
	if r := k.Actor(author, "POST", "/financial-policies", "c0c", hotelDraft("v1", clk.Now())); r.Status != 503 {
		t.Fatalf("create while payment down %d %s", r.Status, r.Raw)
	}
	pay.setMode("")

	c := k.Actor(author, "POST", "/financial-policies", "c1", hotelDraft("v1", clk.Now().Add(-time.Hour)))
	if c.Status != 201 || c.Data()["state"] != "DRAFT" {
		t.Fatalf("create %d %s", c.Status, c.Raw)
	}
	v1 := c.Data()["id"].(string)
	if r := k.Actor(author, "POST", "/financial-policies", "c1", hotelDraft("v1", clk.Now().Add(-time.Hour))); r.Status != 201 || r.Data()["id"] != v1 {
		t.Fatalf("idempotent create %d %s", r.Status, r.Raw)
	}
	edit := hotelDraft("v1", clk.Now().Add(-time.Hour))
	edit["withdrawal_limit_minor"] = 2000000
	edit["expected_version"] = 7
	if r := k.Actor(author, "PUT", "/financial-policies/"+v1, "e0", edit); r.Status != 409 {
		t.Fatalf("stale edit %d %s", r.Status, r.Raw)
	}
	edit["expected_version"] = 1
	if r := k.Actor(author, "PUT", "/financial-policies/"+v1, "e1", edit); r.Status != 200 || r.Data()["version"] != 2.0 {
		t.Fatalf("edit %d %s", r.Status, r.Raw)
	}
	pv := k.Actor(approver, "GET", "/financial-policies/"+v1+"/preview", "", nil)
	if pv.Status != 200 || pv.Data()["validation"].(map[string]any)["valid"] != true || pv.Data()["payment_active_policy"] != nil {
		t.Fatalf("preview %d %s", pv.Status, pv.Raw)
	}
	digest := pv.Data()["content_digest"].(string)
	if r := k.Actor(approver, "POST", "/financial-policies/"+v1+"/approve", "a-early", map[string]any{"version": 2, "rationale": "Reviewed terms are correct"}); r.Status != 409 && r.Status != 403 {
		t.Fatalf("approve a draft %d", r.Status)
	}
	if r := k.Actor(author, "POST", "/financial-policies/"+v1+"/submit", "s1", map[string]any{"version": 2}); r.Status != 200 || r.Data()["state"] != "PENDING_APPROVAL" || r.Data()["version"] != 3.0 {
		t.Fatalf("submit %d %s", r.Status, r.Raw)
	}
	edit["expected_version"] = 3
	if r := k.Actor(author, "PUT", "/financial-policies/"+v1, "e2", edit); r.Status != 409 || !strings.Contains(string(r.Raw), "POLICY_VERSION_IMMUTABLE") {
		t.Fatalf("edit after submit %d %s", r.Status, r.Raw)
	}
	approve := map[string]any{"version": 3, "content_digest": digest, "rationale": "Terms match the approved commercial pack"}
	if r := k.Actor(approver, "POST", "/financial-policies/"+v1+"/approve", "a0", approve); r.Status != 403 {
		t.Fatalf("approve without MFA %d %s", r.Status, r.Raw)
	}
	if r := step(author, "/financial-policies/"+v1+"/approve", "a1", approve, clk.code(authorSecret)); r.Status != 403 || !strings.Contains(string(r.Raw), "maker-checker") {
		t.Fatalf("self-approval %d %s", r.Status, r.Raw)
	}
	stale := map[string]any{"version": 2, "content_digest": digest, "rationale": "Terms match the approved commercial pack"}
	if r := step(approver, "/financial-policies/"+v1+"/approve", "a2", stale, clk.code(approverSecret)); r.Status != 409 || !strings.Contains(string(r.Raw), "VERSION_CONFLICT") {
		t.Fatalf("stale approval %d %s", r.Status, r.Raw)
	}
	wrong := map[string]any{"version": 3, "content_digest": strings.Repeat("0", 64), "rationale": "Terms match the approved commercial pack"}
	if r := step(approver, "/financial-policies/"+v1+"/approve", "a3", wrong, clk.code(approverSecret)); r.Status != 409 {
		t.Fatalf("digest mismatch %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(author, "POST", "/financial-policies/"+v1+"/activate", "act0", map[string]any{}); r.Status != 409 {
		t.Fatalf("activate unapproved %d %s", r.Status, r.Raw)
	}
	ap := step(approver, "/financial-policies/"+v1+"/approve", "a4", approve, clk.code(approverSecret))
	if ap.Status != 200 || ap.Data()["state"] != "APPROVED" || ap.Data()["approval_id"] == nil {
		t.Fatalf("approve %d %s", ap.Status, ap.Raw)
	}
	approvalID := ap.Data()["approval_id"].(string)

	// Payment down during activation: fail closed (pending, never ACTIVE).
	pay.setMode("down")
	r := k.Actor(author, "POST", "/financial-policies/"+v1+"/activate", "act1", map[string]any{})
	if r.Status != 202 || r.Data()["state"] != "ACTIVATION_PENDING_READBACK" {
		t.Fatalf("activation while payment down %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(approver, "POST", "/financial-policies/"+v1+"/activate", "act2", map[string]any{}); r.Status != 202 {
		t.Fatalf("second activation while down %d %s", r.Status, r.Raw)
	}
	if err := sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := k.Actor(author, "GET", "/financial-policies/"+v1, "", nil).Data()["policy"].(map[string]any)["state"]; st != "ACTIVATION_PENDING_READBACK" {
		t.Fatalf("sweep assumed success while down: %v", st)
	}
	// Payment recovers but answered 503 after applying: readback decides.
	pay.setMode("apply-then-503")
	if err := sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	pay.setMode("")
	got := k.Actor(author, "GET", "/financial-policies/"+v1, "", nil).Data()
	pol := got["policy"].(map[string]any)
	if pol["state"] != "ACTIVE" || got["payment_policy"].(map[string]any)["approval_ref"] != approvalID {
		t.Fatalf("reconciled %s", k.Actor(author, "GET", "/financial-policies/"+v1, "", nil).Raw)
	}
	if r := k.Actor(approver, "POST", "/financial-policies/"+v1+"/activate", "act3", map[string]any{}); r.Status != 200 || r.Data()["state"] != "ACTIVE" {
		t.Fatalf("duplicate activation %d %s", r.Status, r.Raw)
	}
	if ins, _ := pay.counts(); ins != 1 {
		t.Fatalf("payment effects %d", ins)
	}

	// Supersession with concurrent activators: one Payment effect.
	draft := func(version string, key string) string {
		c := k.Actor(author, "POST", "/financial-policies", key, hotelDraft(version, clk.Now()))
		if c.Status != 201 {
			t.Fatalf("create %d %s", c.Status, c.Raw)
		}
		id := c.Data()["id"].(string)
		if r := k.Actor(author, "POST", "/financial-policies/"+id+"/submit", key+"-s", map[string]any{"version": 1}); r.Status != 200 {
			t.Fatalf("submit %d %s", r.Status, r.Raw)
		}
		return id
	}
	approveAs := func(id string, key string) {
		if r := step(approver, "/financial-policies/"+id+"/approve", key, map[string]any{"version": 2, "rationale": "Replacement terms approved"}, clk.code(approverSecret)); r.Status != 200 {
			t.Fatalf("approve %d %s", r.Status, r.Raw)
		}
	}
	v2 := draft("v2", "c2")
	pv = k.Actor(approver, "GET", "/financial-policies/"+v2+"/preview", "", nil)
	if pv.Data()["payment_active_policy"] == nil || pv.Data()["active_admin_version"] == nil || len(pv.Data()["diff"].([]any)) == 0 {
		t.Fatalf("preview diff vs active %s", pv.Raw)
	}
	approveAs(v2, "a5")
	insBefore, _ := pay.counts()
	var wg sync.WaitGroup
	results := make([]domaintest.Response, 2)
	for i, who := range []ids.ID{author, approver} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = k.Actor(who, "POST", "/financial-policies/"+v2+"/activate", "conc-"+who.String(), map[string]any{})
		}()
	}
	wg.Wait()
	for _, res := range results {
		if res.Status != 200 || res.Data()["state"] != "ACTIVE" {
			t.Fatalf("concurrent activation %d %s", res.Status, res.Raw)
		}
	}
	if ins, _ := pay.counts(); ins != insBefore+1 {
		t.Fatalf("concurrent activation effects %d", ins-insBefore)
	}
	if st := k.Actor(author, "GET", "/financial-policies/"+v1, "", nil).Data()["policy"].(map[string]any); st["state"] != "SUPERSEDED" || st["superseded_by"] != v2 {
		t.Fatalf("predecessor %v", st)
	}
	if pay.deactivations[v2]["policy_id"] != v1 {
		t.Fatalf("supersession not recorded in payment %v", pay.deactivations[v2])
	}
	if e := k.Actor(approver, "GET", "/financial-policies/effective?policy_key=HOTEL&jurisdiction=NG&currency=NGN&contract_type=HOTEL_STAY&product=ROOM", "", nil); e.Data()["managed"] != true || e.Data()["payment_policy"].(map[string]any)["policy_id"] != v2 {
		t.Fatalf("effective readback %s", e.Raw)
	}

	// Rejection and definitive Payment refusal.
	v3 := draft("v3", "c3")
	if r := k.Actor(approver, "POST", "/financial-policies/"+v3+"/reject", "rj", map[string]any{"version": 2, "rationale": "Refund reference is not approved"}); r.Status != 200 || r.Data()["state"] != "REJECTED" {
		t.Fatalf("reject %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(author, "POST", "/financial-policies/"+v3+"/activate", "act-rj", map[string]any{}); r.Status != 409 {
		t.Fatalf("activate rejected %d", r.Status)
	}
	v4 := draft("v4", "c4")
	approveAs(v4, "a6")
	pay.setMode("reject")
	if r := k.Actor(author, "POST", "/financial-policies/"+v4+"/activate", "act4", map[string]any{}); r.Status != 200 || r.Data()["state"] != "ACTIVATION_FAILED" || !strings.Contains(r.Data()["last_payment_error"].(string), "APPROVED_POLICY_PACK_REQUIRED") {
		t.Fatalf("definitive refusal %d %s", r.Status, r.Raw)
	}
	pay.setMode("")
	if st := k.Actor(author, "GET", "/financial-policies/"+v2, "", nil).Data()["policy"].(map[string]any)["state"]; st != "ACTIVE" {
		t.Fatalf("failed replacement touched the live version: %v", st)
	}

	// Revocation under maker-checker with step-up; Payment readback decides.
	rv := k.Actor(author, "POST", "/financial-policies/"+v2+"/revocation", "rv1", map[string]any{"version": 3, "reason": "Commercial pack withdrawn by finance"})
	if rv.Status != 409 {
		t.Fatalf("stale revocation request %d %s", rv.Status, rv.Raw)
	}
	cur := k.Actor(author, "GET", "/financial-policies/"+v2, "", nil).Data()["policy"].(map[string]any)["version"].(float64)
	rv = k.Actor(author, "POST", "/financial-policies/"+v2+"/revocation", "rv2", map[string]any{"version": cur, "reason": "Commercial pack withdrawn by finance"})
	if rv.Status != 200 || rv.Data()["state"] != "REVOCATION_PENDING_APPROVAL" {
		t.Fatalf("revocation request %d %s", rv.Status, rv.Raw)
	}
	rver := rv.Data()["version"]
	if r := step(author, "/financial-policies/"+v2+"/revocation/approve", "rv3", map[string]any{"version": rver, "rationale": "Self approval attempt"}, clk.code(authorSecret)); r.Status != 403 {
		t.Fatalf("self revocation approval %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(approver, "POST", "/financial-policies/"+v2+"/revocation/approve", "rv4", map[string]any{"version": rver, "rationale": "Withdrawal confirmed by finance"}); r.Status != 403 {
		t.Fatalf("revocation without MFA %d %s", r.Status, r.Raw)
	}
	pay.setMode("down")
	r = step(approver, "/financial-policies/"+v2+"/revocation/approve", "rv5", map[string]any{"version": rver, "rationale": "Withdrawal confirmed by finance"}, clk.code(approverSecret))
	if r.Status != 202 || r.Data()["state"] != "REVOCATION_PENDING_READBACK" {
		t.Fatalf("revocation while down %d %s", r.Status, r.Raw)
	}
	pay.setMode("")
	if err := sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if st := k.Actor(author, "GET", "/financial-policies/"+v2, "", nil).Data()["policy"].(map[string]any)["state"]; st != "REVOKED" {
		t.Fatalf("revocation reconciled %v", st)
	}
	if e := k.Actor(approver, "GET", "/financial-policies/effective?policy_key=HOTEL&jurisdiction=NG&currency=NGN&contract_type=HOTEL_STAY&product=ROOM", "", nil); e.Data()["payment_policy"] != nil {
		t.Fatalf("revoked policy still effective %s", e.Raw)
	}

	t.Run("component fees", func(t *testing.T) {
		mixed := hotelDraft("mix-v1", clk.Now().Add(-time.Hour))
		mixed["policy_key"] = "MIXED_GOODS_SERVICES"
		mixed["contract_type"] = "SUPPLY_AND_INSTALL"
		mixed["product"] = "PACKAGE"
		mixed["release_conditions"] = []string{"ACCEPTANCE"}
		fee := map[string]any{"component": "DEPOSIT", "base": "COMPONENT_GROSS", "bearer": "BENEFICIARY", "contract_ref": "fixture-materials", "rate": map[string]any{"bps": 1000, "rounding": "DOWN"}}
		mixed["component_fees"] = []any{fee}
		mixed["component_taxes"] = []any{map[string]any{"component": "MATERIALS", "base": "COMPONENT_GROSS", "bearer": "PAYER", "contract_ref": "test-only-tax", "rate": map[string]any{"bps": 100, "rounding": "DOWN"}}}
		if r := k.Actor(author, "POST", "/financial-policies", "reject-deposit", mixed); r.Status != 422 || !strings.Contains(string(r.Raw), "INVALID_COMPONENT_FEE") {
			t.Fatalf("invalid fee %d %s", r.Status, r.Raw)
		}
		fee["component"] = "GOODS"
		override := map[string]any{"category_key": "artisan/electrical-energy-mechanical-services/solar-backup-power", "rate": map[string]any{"bps": 275, "cap_minor": 12300, "rounding": "UP"}}
		fee["category_rates"] = []any{override}
		if r := k.Actor(author, "POST", "/financial-policies", "reject-category-role", mixed); r.Status != 422 {
			t.Fatalf("cross-role category %s", r.Raw)
		}
		override["category_key"] = "vendor/electrical-energy-lighting-security/solar-renewable-energy"
		fee["category_rates"] = []any{override, override}
		if r := k.Actor(author, "POST", "/financial-policies", "reject-duplicate-category", mixed); r.Status != 422 {
			t.Fatalf("duplicate category %s", r.Raw)
		}
		fee["category_rates"] = []any{override}
		created := k.Actor(author, "POST", "/financial-policies", "mix-create", mixed)
		if created.Status != 201 {
			t.Fatalf("draft %s", created.Raw)
		}
		path := "/financial-policies/" + created.Data()["id"].(string)
		revenue := path + "/revenue"
		if r := k.Actor(author, "GET", revenue, "", nil); r.Status != 409 {
			t.Fatalf("draft revenue %d %s", r.Status, r.Raw)
		}
		if r := k.Actor(outsider, "GET", revenue, "", nil); r.Status != 403 {
			t.Fatalf("unauthorized revenue %d", r.Status)
		}
		preview := k.Actor(approver, "GET", path+"/preview", "", nil)
		if preview.Status != 200 || !strings.Contains(string(preview.Raw), "fixture-materials") || !strings.Contains(string(preview.Raw), "solar-renewable-energy") {
			t.Fatalf("preview %s", preview.Raw)
		}
		if r := k.Actor(author, "POST", path+"/submit", "mix-submit", map[string]any{"version": 1}); r.Status != 200 {
			t.Fatal(string(r.Raw))
		}
		decision := map[string]any{"version": 2, "content_digest": preview.Data()["content_digest"], "rationale": "Reviewed the materials fee contract"}
		if r := step(author, path+"/approve", "mix-self", decision, clk.code(authorSecret)); r.Status != 403 {
			t.Fatalf("self approval %d", r.Status)
		}
		if r := step(approver, path+"/approve", "mix-approve", decision, clk.code(approverSecret)); r.Status != 200 {
			t.Fatal(string(r.Raw))
		}
		if r := k.Actor(author, "POST", path+"/activate", "mix-activate", map[string]any{}); r.Status != 200 || r.Data()["state"] != "ACTIVE" {
			t.Fatalf("activation %d %s", r.Status, r.Raw)
		}
		for _, mode := range []string{"down", "wrong-version", "wrong-gross", "duplicate-entity"} {
			pay.setMode(mode)
			if r := k.Actor(author, "GET", revenue, "", nil); r.Status != 503 {
				t.Fatalf("%s revenue %d %s", mode, r.Status, r.Raw)
			}
		}
		pay.setMode("")
		if r := k.Actor(approver, "GET", revenue, "", nil); r.Status != 200 || r.Data()["policy_version"] != "mix-v1" || !strings.Contains(string(r.Raw), `"commission_allocated_minor":20`) {
			t.Fatalf("policy revenue %d %s", r.Status, r.Raw)
		}
		pay.mu.Lock()
		defer pay.mu.Unlock()
		for _, p := range pay.policies {
			if p["policy_key"] == "MIXED_GOODS_SERVICES" && p["component_fees"] != nil && p["component_taxes"] != nil && p["component_fees"].([]any)[0].(map[string]any)["category_rates"] != nil {
				return
			}
		}
		t.Fatal("missing component fees in Payment readback")
	})
	// History, audit and events; database invariants.
	if h := k.Actor(author, "GET", "/financial-policies/"+v1+"/history", "", nil).Items(); len(h) < 6 {
		t.Fatalf("history %d", len(h))
	}
	var audits, evs int
	_ = k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events WHERE target_type='financial_policy'`).Scan(&audits)
	_ = k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM outbox_events WHERE event_type='admin.financial_policy.updated.v1'`).Scan(&evs)
	if audits < 15 || evs < 12 {
		t.Fatalf("audit %d events %d", audits, evs)
	}
	for _, q := range []string{
		`UPDATE financial_policy_versions SET terms='{}'::jsonb,version=version+1 WHERE id='` + v2 + `'`,
		`UPDATE financial_policy_versions SET approved_by=created_by,version=version+1 WHERE id='` + v4 + `'`,
		`UPDATE financial_policy_versions SET state='ACTIVE',version=version+1 WHERE id='` + v3 + `'`,
		`DELETE FROM financial_policy_history WHERE policy_version_id='` + v1 + `'`,
		`UPDATE financial_policy_approvals SET decision='REJECTED' WHERE policy_version_id='` + v1 + `'`,
		`DELETE FROM financial_policy_versions WHERE id='` + v3 + `'`,
	} {
		if _, err := k.RT.Pool.Exec(t.Context(), q); err == nil {
			t.Fatalf("invariant not enforced: %s", q)
		}
	}
}
