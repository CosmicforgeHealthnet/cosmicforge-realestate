package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Only the disposable provider double accepts the test destination. The
// browser cannot supply an approval, line, recipient or transfer result.
func startManagerTransfer(t *testing.T) *crossEnv {
	t.Helper()
	p := startCrossPlatformWithOwner(t, true)
	p.platformEnv.paystack, p.platformEnv.providerAccount = p.paystack, p.providerAccount
	p.paystack.mu.Lock()
	p.paystack.vendorPayout = &vendorTransferDouble{managerFee: true}
	p.paystack.mu.Unlock()
	for _, env := range []map[string]string{p.apiEnv[platform.PaymentService], p.env[platform.PaymentService]} {
		env["PAYMENT_PROVIDER_CONFIG"] = strings.Replace(env["PAYMENT_PROVIDER_CONFIG"], `"capabilities":["COLLECTION"]`, `"capabilities":["COLLECTION","TRANSFER"],"payout_approved":true,"payout_fee_approved":true,"payout_approval_ref":"disposable-pm-transfer","payout_fee_minor":0`, 1)
	}
	p.startAPI(platform.PaymentService)
	p.restartWorker(platform.PaymentService)
	return p
}

func verifyManagerTransfer(t *testing.T, p *crossEnv, m managedAgreement, fee string, net int64) {
	t.Helper()
	read := func() map[string]any {
		r := firstItem(t, m.pm("GET", "/payouts", nil))
		if r == nil || r["obligation_id"] != fee || r["currency"] != "NGN" || r["amount_minor"] != float64(net) {
			t.Fatal("payout did not match released earnings")
		}
		return r
	}
	request := read()
	if request["state"] != "PENDING_APPROVAL" || request["payout_ref"] != nil {
		t.Fatal("request bypassed approval")
	}
	b := firstItem(t, m.pm("GET", "/payout-beneficiary", nil))
	if b["state"] != "PAYOUT_READY" || b["payout_account_id"] == nil || b["verification_id"] == nil {
		t.Fatal("no verified recipient")
	}
	mustStatus(t, p.asServiceActor(platform.VerificationService, platform.PaymentService, serviceauth.Delegation{}, "POST", "/internal/v1/payout-destination-bindings", map[string]any{
		"binding_id": ids.New(), "payout_account_id": b["payout_account_id"], "provider_account_id": p.providerAccount, "recipient_ref": "RCP_pm_disposable", "evidence_ref": b["verification_id"], "expires_at": time.Now().UTC().Add(20 * time.Minute),
	}), 200)
	reviewer, _ := p.domainUser(platform.DomainAdmin, "reviewer@admin.cross")
	supervisor, supervisorID := p.domainUser(platform.DomainAdmin, "supervisor@admin.cross")
	mfa := p.adminMFA(supervisor)
	var caseID string
	eventually(t, 60*time.Second, "manager fee payout review", func() bool {
		r := firstItem(t, adminRequest(t, p.gateway, reviewer, "GET", "/cases?kind=PAYOUT_APPROVAL&state=OPEN", nil, "", ""))
		if r == nil {
			return false
		}
		if r["source_reference"] != "fee_payout:"+request["id"].(string) || r["amount_minor"] != float64(net) || r["currency"] != "NGN" {
			t.Fatal("wrong review case")
		}
		caseID = r["id"].(string)
		return true
	})
	path := "/cases/" + caseID
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", path+"/claim", map[string]any{}, "", ids.New().String()), 200)
	mustStatus(t, adminRequest(t, p.gateway, reviewer, "POST", path+"/propose", map[string]any{"outcome": "APPROVED", "rationale": "Fee line matches the released allocation"}, "", ids.New().String()), 200)
	if read()["state"] != "PENDING_APPROVAL" {
		t.Fatal("proposal triggered a payout")
	}
	mustStatus(t, adminRequest(t, p.gateway, supervisor, "POST", path+"/decide", map[string]any{"rationale": "Verified destination and available amount"}, mfa.code(t), ids.New().String()), 200)
	var payout string
	eventually(t, 60*time.Second, "signed Payment withdrawal", func() bool {
		r := read()
		if r["state"] == "FAILED" || r["state"] == "REJECTED" {
			t.Fatalf("withdrawal rejected %v", r["reason_code"])
		}
		payout, _ = r["payout_ref"].(string)
		return payout != ""
	})
	actor := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: supervisorID}
	out := dataMap(t, p.asServiceActor(platform.AdminService, platform.PaymentService, actor, "POST", "/internal/v1/withdrawals/"+payout+"/resolve", nil), 200)
	if out["state"] != "CONFIRMED_PAID" || out["line_id"] != request["line_id"] || out["payout_account_id"] != b["payout_account_id"] || out["wallet_id"] != b["wallet_id"] || out["amount_minor"] != float64(net) {
		t.Fatal("wrong resolved Payment record")
	}
	eventually(t, 120*time.Second, "confirmed Payment state at manager", func() bool {
		r := read()
		return r["state"] == "PAID" && r["payout_ref"] == payout && r["id"] == request["id"]
	})
	p.paystack.mu.Lock()
	defer p.paystack.mu.Unlock()
	if d := p.paystack.vendorPayout; !d.paid || d.submissions != 1 || d.amount != net {
		t.Fatal("unexpected recipient transfer count or amount")
	}
}
