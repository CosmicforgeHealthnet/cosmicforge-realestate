package e2e

// Admin financial-policy authoring for the Payment Service across the real
// processes: gateway -> admin-service (maker-checker, TOTP step-up,
// activation/revocation with readback) -> payment-service (sole authority
// that records and enforces policy). Admin identities are bootstrapped by
// role grant at registration (BOOTSTRAP_ROLE_GRANTS) — the only test
// bootstrap; every policy action goes through the Admin API.

import (
	"bytes"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

type policyVersion struct {
	ID               ids.ID  `json:"id"`
	State            string  `json:"state"`
	Version          int64   `json:"version"`
	ApprovalID       *ids.ID `json:"approval_id"`
	ContentDigest    string  `json:"content_digest"`
	LastPaymentError *string `json:"last_payment_error"`
	SupersededBy     *ids.ID `json:"superseded_by"`
}

type paymentPolicyView struct {
	ID                 ids.ID    `json:"policy_id"`
	Key                string    `json:"policy_key"`
	Active             bool      `json:"active"`
	ApprovalRef        string    `json:"approval_ref"`
	EffectiveFrom      time.Time `json:"effective_from"`
	SupersedesPolicyID *ids.ID   `json:"supersedes_policy_id"`
}

// policyAdminSet holds the bootstrapped finance-policy author and approver.
type policyAdminSet struct {
	author, approver string
	approverMFA      *bizUser
}

const adminBase = "/api/v1/admin"

// policyAdmins registers (once) the finance-policy author and approver and
// enrols the approver's TOTP factor through the Admin API.
func (p *crossEnv) policyAdmins() *policyAdminSet {
	p.t.Helper()
	if p.policyOps != nil {
		return p.policyOps
	}
	a := &policyAdminSet{}
	a.author, _ = p.domainUser(platform.DomainAdmin, "policy-author@admin.cross")
	a.approver, _ = p.domainUser(platform.DomainAdmin, "policy-approver@admin.cross")
	a.approverMFA = p.adminMFA(a.approver)
	p.policyOps = a
	return a
}

// adminMFA enrols and confirms an Admin TOTP factor.
func (p *crossEnv) adminMFA(token string) *bizUser {
	p.t.Helper()
	var enrol struct {
		Secret string `json:"secret"`
	}
	mustStatus(p.t, p.as(token, "POST", adminBase+"/mfa/enrol", nil), 201).data(p.t, &enrol)
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(enrol.Secret)
	if err != nil {
		p.t.Fatal(err)
	}
	u := &bizUser{totpSecret: secret}
	mustStatus(p.t, p.as(token, "POST", adminBase+"/mfa/confirm", map[string]any{"code": u.code(p.t)}), 200)
	return u
}

// call performs an Admin API call through the gateway (optional step-up).
func (a *policyAdminSet) call(p *crossEnv, token, method, path string, body any, mfa string) response {
	p.t.Helper()
	return adminRequest(p.t, p.gateway, token, method, path, body, mfa, "e2e-"+ids.New().String())
}

func adminRequest(t *testing.T, gateway, token, method, path string, body any, mfa, key string) response {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, gateway+adminBase+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if method != "GET" {
		req.Header.Set("Idempotency-Key", key)
	}
	if mfa != "" {
		req.Header.Set("X-MFA-Code", mfa)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return response{status: res.StatusCode, body: raw}
}

func hotelPolicyDraft(version string, from time.Time) map[string]any {
	return map[string]any{"policy_key": "HOTEL", "jurisdiction": "NG", "currency": "NGN", "contract_type": "HOTEL_STAY", "product": "ROOM", "version": version,
		"effective_from": from, "cancellation_policy_ref": "FLEXIBLE-24H:v1", "refund_policy_ref": "REFUND:v1", "dispute_policy_ref": "DISPUTE:v1", "adjustment_policy_ref": "ADJUST:v1",
		"release_conditions": []string{"CHECK_IN"}, "evidence_services": []string{string(platform.BusinessOperationsService)}, "schedules": []string{"ONE_TIME"}}
}

// draftAndSubmit creates a draft as the author and submits it; it returns
// the version id and the submitted row version the approver must bind to.
func (a *policyAdminSet) draftAndSubmit(p *crossEnv, body map[string]any) (ids.ID, int64) {
	return draftAndSubmitAs(p, a.author, body)
}

func draftAndSubmitAs(p *crossEnv, token string, body map[string]any) (ids.ID, int64) {
	p.t.Helper()
	var v policyVersion
	mustStatus(p.t, adminRequest(p.t, p.gateway, token, "POST", "/financial-policies", body, "", "e2e-"+ids.New().String()), 201).data(p.t, &v)
	mustStatus(p.t, adminRequest(p.t, p.gateway, token, "POST", "/financial-policies/"+v.ID.String()+"/submit", map[string]any{"version": v.Version}, "", "e2e-"+ids.New().String()), 200).data(p.t, &v)
	if v.State != "PENDING_APPROVAL" {
		p.t.Fatalf("submitted state %s", v.State)
	}
	return v.ID, v.Version
}

// approve previews (validation + content digest) and approves the exact
// version with a fresh step-up code; it returns the Admin approval id.
func (a *policyAdminSet) approve(p *crossEnv, token string, mfa *bizUser, id ids.ID, version int64) string {
	p.t.Helper()
	var pv struct {
		ContentDigest string `json:"content_digest"`
		Validation    struct {
			Valid bool `json:"valid"`
		} `json:"validation"`
	}
	mustStatus(p.t, a.call(p, token, "GET", "/financial-policies/"+id.String()+"/preview", nil, ""), 200).data(p.t, &pv)
	if !pv.Validation.Valid {
		p.t.Fatalf("preview invalid for %s", id)
	}
	var v policyVersion
	mustStatus(p.t, a.call(p, token, "POST", "/financial-policies/"+id.String()+"/approve", map[string]any{"version": version, "content_digest": pv.ContentDigest, "rationale": "Terms match the approved commercial pack"}, mfa.code(p.t)), 200).data(p.t, &v)
	if v.State != "APPROVED" || v.ApprovalID == nil {
		p.t.Fatalf("approval %+v", v)
	}
	return v.ApprovalID.String()
}

// paymentReadback reads the authoritative Payment policy record.
func (p *crossEnv) paymentReadback(id ids.ID) paymentPolicyView {
	p.t.Helper()
	var v paymentPolicyView
	mustStatus(p.t, p.signedCall(platform.BusinessOperationsService, platform.PaymentService, serviceauth.Delegation{}, "GET", "/internal/v1/financial-policies/"+id.String(), nil, ""), 200).data(p.t, &v)
	return v
}

func (a *policyAdminSet) state(p *crossEnv, id ids.ID) policyVersion {
	p.t.Helper()
	var out struct {
		Policy policyVersion `json:"policy"`
	}
	mustStatus(p.t, a.call(p, a.author, "GET", "/financial-policies/"+id.String(), nil, ""), 200).data(p.t, &out)
	return out.Policy
}

// quoteUnder asks Payment to lock a (deliberately incomplete) quote under
// policy as the Business Service would: Payment evaluates the policy gate
// first, so an effective policy yields LOCKED_QUOTE_REQUIRED (422, the
// incomplete quote) while a deactivated one is refused 403
// POLICY_DISABLED_OR_NOT_EFFECTIVE before anything else.
func (p *crossEnv) quoteUnder(policy ids.ID) response {
	p.t.Helper()
	body := map[string]any{"quote_id": ids.New(), "domain": string(platform.DomainBusinessOperations), "policy_id": policy, "currency": "NGN", "jurisdiction": "NG", "schedule": "ONE_TIME"}
	return p.signedCall(platform.BusinessOperationsService, platform.PaymentService, serviceauth.Delegation{}, "POST", "/internal/v1/locked-quotes", body, "e2e-quote-"+ids.New().String())
}

func (p *crossEnv) paymentPolicyCount(product string) int {
	p.t.Helper()
	db, err := sql.Open("pgx", p.dbs[platform.PaymentService])
	if err != nil {
		p.t.Fatal(err)
	}
	defer db.Close()
	var n int
	// Read-only assertion on Payment's own record (no write).
	if err = db.QueryRow(`SELECT count(*) FROM financial_policies WHERE policy_key='HOTEL' AND product=$1`, product).Scan(&n); err != nil {
		p.t.Fatal(err)
	}
	return n
}

// TestAdminFinancialPolicyAuthoringAcrossServices certifies the Admin
// financial-policy workflow against the real Payment Service.
func TestAdminFinancialPolicyAuthoringAcrossServices(t *testing.T) {
	p := startCrossPlatform(t)
	a := p.policyAdmins()
	suite := func(version string, from time.Time) map[string]any {
		b := hotelPolicyDraft(version, from)
		b["product"], b["withdrawal_limit_minor"], b["dual_approval_above_minor"] = "SUITE", 5000000, 1000000
		return b
	}

	t.Run("unauthorized actors are rejected", func(t *testing.T) {
		p.t = t
		nobody, _ := p.domainUser(platform.DomainAdmin, "nobody@admin.cross")
		reviewer, _ := p.domainUser(platform.DomainAdmin, "reviewer@admin.cross")
		for _, tok := range []string{nobody, reviewer} {
			mustStatus(t, a.call(p, tok, "POST", "/financial-policies", suite("x", time.Now()), ""), 403)
			mustStatus(t, a.call(p, tok, "GET", "/financial-policies", nil, ""), 403)
		}
		// Approver-only accounts cannot author.
		mustStatus(t, a.call(p, a.approver, "POST", "/financial-policies", suite("x", time.Now()), ""), 403)
		// Payment refuses policy writes from any service but Admin.
		mustStatus(t, p.signedCall(platform.BusinessOperationsService, platform.PaymentService, serviceauth.Delegation{}, "POST", "/internal/v1/financial-policies",
			map[string]any{"policy_id": ids.New(), "policy_key": "HOTEL", "version": "rogue", "jurisdiction": "NG", "currency": "NGN", "contract_type": "HOTEL_STAY", "product": "SUITE", "effective_from": time.Now().UTC()}, "rogue"), 403)
	})

	var v1, v2 ids.ID
	var v1Version int64
	t.Run("self approval and stale version approval are rejected", func(t *testing.T) {
		p.t = t
		// An account holding both roles still cannot approve its own work.
		both, _ := p.domainUser(platform.DomainAdmin, "policy-approver2@admin.cross")
		bothMFA := p.adminMFA(both)
		own, ownVersion := draftAndSubmitAs(p, both, suite("self-made", time.Now().UTC()))
		r := mustStatus(t, a.call(p, both, "POST", "/financial-policies/"+own.String()+"/approve", map[string]any{"version": ownVersion, "rationale": "Approving my own draft"}, bothMFA.code(t)), 403)
		if !strings.Contains(string(r.body), "maker-checker") {
			t.Fatalf("self approval %s", r.body)
		}
		v1, v1Version = a.draftAndSubmit(p, suite("suite-v1", time.Now().UTC().Add(-time.Hour)))
		r = mustStatus(t, a.call(p, a.approver, "POST", "/financial-policies/"+v1.String()+"/approve", map[string]any{"version": v1Version - 1, "rationale": "Approving an outdated version"}, a.approverMFA.code(t)), 409)
		if !strings.Contains(string(r.body), "VERSION_CONFLICT") {
			t.Fatalf("stale approval %s", r.body)
		}
		mustStatus(t, a.call(p, a.approver, "POST", "/financial-policies/"+v1.String()+"/approve", map[string]any{"version": v1Version, "rationale": "No step-up code supplied"}, ""), 403)
	})

	t.Run("payment down during activation stays pending then reconciles to active", func(t *testing.T) {
		p.t = t
		approval := a.approve(p, a.approver, a.approverMFA, v1, v1Version)
		p.stopAPI(platform.PaymentService)
		var v policyVersion
		mustStatus(t, a.call(p, a.author, "POST", "/financial-policies/"+v1.String()+"/activate", map[string]any{}, ""), 202).data(t, &v)
		if v.State != "ACTIVATION_PENDING_READBACK" {
			t.Fatalf("activation while payment down %+v", v)
		}
		time.Sleep(3 * time.Second) // several worker sweeps while Payment is down
		if st := a.state(p, v1); st.State != "ACTIVATION_PENDING_READBACK" {
			t.Fatalf("success assumed while payment down: %+v", st)
		}
		p.startAPI(platform.PaymentService)
		eventually(t, 60*time.Second, "worker reconciles activation by readback", func() bool { return a.state(p, v1).State == "ACTIVE" })
		if pp := p.paymentReadback(v1); !pp.Active || pp.ApprovalRef != approval {
			t.Fatalf("payment readback %+v", pp)
		}
		// Duplicate activation (new key, other actor) and replay: one effect.
		mustStatus(t, a.call(p, a.approver, "POST", "/financial-policies/"+v1.String()+"/activate", map[string]any{}, ""), 200)
		key := "dup-" + ids.New().String()
		r1 := adminRequest(t, p.gateway, a.author, "POST", "/financial-policies/"+v1.String()+"/activate", map[string]any{}, "", key)
		r2 := adminRequest(t, p.gateway, a.author, "POST", "/financial-policies/"+v1.String()+"/activate", map[string]any{}, "", key)
		if r1.status != 200 || r2.status != 200 || string(r1.body) != string(r2.body) {
			t.Fatalf("replayed activation %d %d", r1.status, r2.status)
		}
		if n := p.paymentPolicyCount("SUITE"); n != 1 {
			t.Fatalf("payment policy records %d", n)
		}
		// Payment enforces the authored policy: the policy gate passes.
		if r := p.quoteUnder(v1); r.status != 422 || !strings.Contains(string(r.body), "LOCKED_QUOTE_REQUIRED") {
			t.Fatalf("quote under active policy %d %s", r.status, r.body)
		}
	})

	t.Run("supersession with concurrent activators", func(t *testing.T) {
		p.t = t
		var version int64
		v2, version = a.draftAndSubmit(p, suite("suite-v2", time.Now().UTC()))
		a.approve(p, a.approver, a.approverMFA, v2, version)
		var wg sync.WaitGroup
		res := make([]response, 2)
		for i, tok := range []string{a.author, a.approver} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res[i] = adminRequest(t, p.gateway, tok, "POST", "/financial-policies/"+v2.String()+"/activate", map[string]any{}, "", "conc-"+ids.New().String())
			}()
		}
		wg.Wait()
		for _, r := range res {
			if r.status != 200 || !strings.Contains(string(r.body), `"state":"ACTIVE"`) {
				t.Fatalf("concurrent activation %d %s", r.status, r.body)
			}
		}
		if st := a.state(p, v1); st.State != "SUPERSEDED" || st.SupersededBy == nil || *st.SupersededBy != v2 {
			t.Fatalf("predecessor %+v", st)
		}
		pp := p.paymentReadback(v2)
		if pp.SupersedesPolicyID == nil || *pp.SupersedesPolicyID != v1 {
			t.Fatalf("payment supersession %+v", pp)
		}
		var d struct {
			PolicyID ids.ID `json:"policy_id"`
		}
		mustStatus(t, p.signedCall(platform.BusinessOperationsService, platform.PaymentService, serviceauth.Delegation{}, "GET", "/internal/v1/financial-policy-deactivations/"+v2.String(), nil, ""), 200).data(t, &d)
		if d.PolicyID != v1 {
			t.Fatalf("deactivation readback %+v", d)
		}
		if n := p.paymentPolicyCount("SUITE"); n != 2 {
			t.Fatalf("payment policy records %d", n)
		}
		var eff struct {
			Managed bool               `json:"managed"`
			Payment *paymentPolicyView `json:"payment_policy"`
		}
		mustStatus(t, a.call(p, a.approver, "GET", "/financial-policies/effective?policy_key=HOTEL&jurisdiction=NG&currency=NGN&contract_type=HOTEL_STAY&product=SUITE", nil, ""), 200).data(t, &eff)
		if !eff.Managed || eff.Payment == nil || eff.Payment.ID != v2 {
			t.Fatalf("effective %+v", eff)
		}
		// Payment refuses operations under the superseded policy.
		if r := p.quoteUnder(v1); r.status != 403 || !strings.Contains(string(r.body), "POLICY_DISABLED_OR_NOT_EFFECTIVE") {
			t.Fatalf("quote under superseded policy %d %s", r.status, r.body)
		}
		if r := p.quoteUnder(v2); r.status != 422 {
			t.Fatalf("quote under replacement policy %d %s", r.status, r.body)
		}
	})

	t.Run("revocation requires approval and step-up and is enforced by payment", func(t *testing.T) {
		p.t = t
		cur := a.state(p, v2)
		var v policyVersion
		mustStatus(t, a.call(p, a.author, "POST", "/financial-policies/"+v2.String()+"/revocation", map[string]any{"version": cur.Version, "reason": "Commercial pack withdrawn by finance"}, ""), 200).data(t, &v)
		if v.State != "REVOCATION_PENDING_APPROVAL" {
			t.Fatalf("revocation request %+v", v)
		}
		mustStatus(t, a.call(p, a.author, "POST", "/financial-policies/"+v2.String()+"/revocation/approve", map[string]any{"version": v.Version, "rationale": "Author cannot approve"}, ""), 403)
		mustStatus(t, a.call(p, a.approver, "POST", "/financial-policies/"+v2.String()+"/revocation/approve", map[string]any{"version": v.Version, "rationale": "Withdrawal confirmed"}, ""), 403)
		mustStatus(t, a.call(p, a.approver, "POST", "/financial-policies/"+v2.String()+"/revocation/approve", map[string]any{"version": v.Version, "rationale": "Withdrawal confirmed by finance"}, a.approverMFA.code(t)), 200).data(t, &v)
		if v.State != "REVOKED" {
			t.Fatalf("revocation %+v", v)
		}
		if r := p.quoteUnder(v2); r.status != 403 || !strings.Contains(string(r.body), "POLICY_DISABLED_OR_NOT_EFFECTIVE") {
			t.Fatalf("quote under revoked policy %d %s", r.status, r.body)
		}
		var eff struct {
			Payment *paymentPolicyView `json:"payment_policy"`
		}
		mustStatus(t, a.call(p, a.approver, "GET", "/financial-policies/effective?policy_key=HOTEL&jurisdiction=NG&currency=NGN&contract_type=HOTEL_STAY&product=SUITE", nil, ""), 200).data(t, &eff)
		if eff.Payment != nil {
			t.Fatalf("revoked policy still effective %+v", eff.Payment)
		}
		var hist struct {
			Items []json.RawMessage `json:"items"`
		}
		mustStatus(t, a.call(p, a.author, "GET", "/financial-policies/"+v2.String()+"/history", nil, ""), 200).data(t, &hist)
		if len(hist.Items) < 7 {
			t.Fatalf("history %d", len(hist.Items))
		}
	})
}
