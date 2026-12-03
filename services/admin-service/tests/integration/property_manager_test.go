package integration

import (
	"encoding/base32"
	"net/http/httptest"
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

// TestPropertyManagerCasesDecidedAndEnforced: property-manager-service
// raises complaints, fee disputes and payout approvals (no other service
// may); a reviewer proposes and a distinct supervisor decides with TOTP; the
// decision is applied in property-manager-service (and, for a payout, the
// withdrawal approval is first recorded at payment-service with both
// approvers and the step-up reference) before it is committed.
func TestPropertyManagerCasesDecidedAndEnforced(t *testing.T) {
	pm, pay := &accountOwner{}, &accountOwner{}
	pmSrv, paySrv := httptest.NewServer(pm), httptest.NewServer(pay)
	t.Cleanup(pmSrv.Close)
	t.Cleanup(paySrv.Close)
	sealer, _ := totp.NewSealer("mfa-test", []byte("0123456789abcdef0123456789abcdef"))
	clk := &clock{now: time.Now().UTC()}
	pmURL := pmSrv.URL
	k := domaintest.New(t, platform.AdminService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Now = clk.Now
		client := func(url string, aud platform.Service) *httpx.Client {
			c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(aud), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
			if err != nil {
				t.Fatal(err)
			}
			return c
		}
		return usecases.NewWith(rt, usecases.Deps{Sealer: sealer, Payment: client(paySrv.URL, platform.PaymentService),
			Subjects: map[platform.Service]*httpx.Client{platform.PropertyManagerService: client(pmURL, platform.PropertyManagerService)}})
	})
	sup, rev := k.Account("supervisor@admin.test"), k.Account("reviewer@admin.test")
	en := k.Actor(sup, "POST", "/mfa/enrol", "", nil)
	secret, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(en.Data()["secret"].(string))
	k.Actor(sup, "POST", "/mfa/confirm", "", map[string]any{"code": clk.code(secret)})
	stepUp := func(path, key string, body any) domaintest.Response {
		return k.ActorWithHeaders(sup, "POST", path, key, body, map[string]string{usecases.HeaderMFA: clk.code(secret)})
	}
	if r := stepUp("/accounts/"+rev.String()+"/roles", "g1", map[string]any{"roles": []string{"REVIEWER"}, "reason": "Onboard reviewer"}); r.Status != 200 {
		t.Fatalf("grant %d %s", r.Status, r.Raw)
	}
	intake := func(caller platform.Service, body map[string]any) domaintest.Response {
		return k.Service(caller, ids.Nil, "POST", "/cases", ids.New().String(), body)
	}
	decide := func(cid, outcome string) domaintest.Response {
		t.Helper()
		if r := k.Actor(rev, "POST", "/cases/"+cid+"/claim", ids.New().String(), map[string]any{}); r.Status != 200 {
			t.Fatalf("claim %d %s", r.Status, r.Raw)
		}
		if r := k.Actor(rev, "POST", "/cases/"+cid+"/propose", ids.New().String(), map[string]any{"outcome": outcome, "rationale": "Evidence reviewed for " + outcome}); r.Status != 200 {
			t.Fatalf("propose %d %s", r.Status, r.Raw)
		}
		return stepUp("/cases/"+cid+"/decide", ids.New().String(), map[string]any{"rationale": "Decision recorded: " + outcome})
	}
	manager := ids.New()

	// Only property-manager-service raises Property Manager cases.
	complaint := ids.New()
	body := map[string]any{"kind": "MANAGER_COMPLAINT", "source_reference": "manager_complaint:" + complaint.String(), "title": "Complaint about a manager",
		"summary": "Missed inspections", "subject_service": "property-manager-service", "subject_account_id": manager}
	if r := intake(platform.ArtisanService, body); r.Status != 403 {
		t.Fatalf("another service raised a PM case: %d %s", r.Status, r.Raw)
	}
	c := intake(platform.PropertyManagerService, body)
	if c.Status != 201 {
		t.Fatalf("intake %d %s", c.Status, c.Raw)
	}
	if d := decide(c.Data()["id"].(string), "UPHELD_RESTRICT"); d.Status != 200 || d.Data()["state"] != "DECIDED" {
		t.Fatalf("complaint decision %d %s", d.Status, d.Raw)
	}
	if l := pm.last(); l["path"] != "/internal/v1/admin/manager-complaints/"+complaint.String()+"/decision" || l["decision"] != "UPHELD" || l["restrict"] != true || l["authorized"] != true {
		t.Fatalf("PM complaint decision call %v", l)
	}

	// A payout approval: payment-service records the approval with both
	// approvers, then PM is told.
	payout, line, wallet, account := ids.New(), ids.New(), ids.New(), ids.New()
	p := intake(platform.PropertyManagerService, map[string]any{"kind": "PAYOUT_APPROVAL", "source_reference": "fee_payout:" + payout.String(), "title": "Manager payout approval",
		"amount_minor": 4500000, "currency": "NGN", "subject_service": "property-manager-service", "subject_account_id": manager,
		"attributes": map[string]any{"line_id": line, "wallet_id": wallet, "payout_account_id": account}})
	if p.Status != 201 {
		t.Fatalf("payout intake %d %s", p.Status, p.Raw)
	}
	pid := p.Data()["id"].(string)
	if d := decide(pid, "APPROVED"); d.Status != 200 {
		t.Fatalf("payout decision %d %s", d.Status, d.Raw)
	}
	ap := pay.last()
	approvers, _ := ap["approvers"].([]any)
	if ap["path"] != "/internal/v1/withdrawal-approvals" || ap["approval_id"] != pid || ap["line_id"] != line.String() || ap["amount_minor"] != 4500000.0 || len(approvers) != 2 || approvers[0] != rev.String() || approvers[1] != sup.String() {
		t.Fatalf("payment approval %v", ap)
	}
	if l := pm.last(); l["path"] != "/internal/v1/fee-payouts/"+payout.String()+"/decision" || l["decision"] != "APPROVE" || l["approval_id"] != pid {
		t.Fatalf("PM payout decision %v", l)
	}

	// A fee dispute waived; the waiver is applied in PM.
	fee := ids.New()
	f := intake(platform.PropertyManagerService, map[string]any{"kind": "FEE_DISPUTE", "source_reference": "fee_obligation:" + fee.String(), "title": "Manager fee disputed",
		"amount_minor": 5000000, "currency": "NGN"})
	if d := decide(f.Data()["id"].(string), "WAIVE"); d.Status != 200 {
		t.Fatalf("fee decision %d %s", d.Status, d.Raw)
	}
	if l := pm.last(); l["path"] != "/internal/v1/fee-obligations/"+fee.String()+"/remedy" || l["action"] != "WAIVE" {
		t.Fatalf("PM remedy %v", l)
	}

	// A manager's erasure request approved; PM applies it.
	request := ids.New()
	pr := intake(platform.PropertyManagerService, map[string]any{"kind": "PRIVACY_REQUEST", "source_reference": "privacy_request:" + request.String(), "title": "Manager privacy request: erasure",
		"subject_service": "property-manager-service", "subject_account_id": manager, "attributes": map[string]any{"kind": "ERASURE"}})
	if pr.Status != 201 {
		t.Fatalf("privacy intake %d %s", pr.Status, pr.Raw)
	}
	if d := decide(pr.Data()["id"].(string), "APPROVED"); d.Status != 200 {
		t.Fatalf("privacy decision %d %s", d.Status, d.Raw)
	}
	if l := pm.last(); l["path"] != "/internal/v1/admin/privacy-requests/"+request.String()+"/decision" || l["decision"] != "APPROVED" {
		t.Fatalf("PM privacy decision %v", l)
	}
}
