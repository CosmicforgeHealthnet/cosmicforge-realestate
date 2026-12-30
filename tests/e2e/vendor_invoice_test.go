package e2e

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func issueProviderInvoice(t *testing.T, p *crossEnv, owner, workspace, source, ref string, amount int) string {
	t.Helper()
	root := platform.VendorArtisanAPIPrefix + "/finance/invoices"
	body := map[string]any{"workspace_id": workspace, "source": source, "source_id": ref, "due_at": time.Now().UTC().Add(time.Hour)}
	draft := providerRoute(t, p, owner, "POST", root, body, 201)
	providerRoute(t, p, owner, "POST", root, body, 409)
	path := root + "/" + draft["id"].(string)
	providerRoute(t, p, owner, "POST", path+"/issue", map[string]int{"version": 1, "amount_minor": amount - 1}, 409)
	issue := map[string]int{"version": 1, "amount_minor": amount}
	key := ids.New().String()
	for range 2 {
		if data := p.checked(p.asUser(owner, "POST", path+"/issue", issue, key), 200); data["state"] != "ISSUED" || data["version"] != 2.0 {
			t.Fatal("unstable issue", data)
		}
	}
	return path
}

func checkOutstandingInvoice(t *testing.T, p *crossEnv, owner, workspace, path, order string, amount float64) {
	t.Helper()
	invoice := strings.TrimPrefix(path, platform.VendorArtisanAPIPrefix+"/finance/invoices/")
	list := providerRoute(t, p, owner, "GET", platform.VendorArtisanAPIPrefix+"/vendor/customers?workspace_id="+workspace+"&source=INVOICE", nil, 200)
	for _, row := range list["items"].([]any) {
		v := row.(map[string]any)
		if v["invoice_id"] != invoice {
			continue
		}
		if amount == 0 || v["source"] != "INVOICE" || v["transaction_type"] != "MANUFACTURING" || v["transaction_id"] != order || v["outstanding_minor"] != amount || v["buyer_ref"] != nil || v["payment_ref"] != nil || v["issuer"] != nil {
			t.Fatal("incorrect or unsafe outstanding invoice")
		}
		return
	}
	if amount != 0 {
		t.Fatal("missing outstanding manufacturing invoice")
	}
}

func checkProviderInvoice(t *testing.T, p *crossEnv, owner, path, state string, verified, cash, due float64) map[string]any {
	t.Helper()
	v := providerRoute(t, p, owner, "GET", path, nil, 200)
	if v["state"] != state || v["currency"] != "NGN" || v["verified_minor"] != verified || v["cash_minor"] != cash || v["outstanding_minor"] != due {
		t.Fatal("commercial source mismatch", v)
	}
	return v
}

func exerciseCashInvoice(t *testing.T, p *crossEnv, owner, cashier, workspace, warehouse, receipt string) {
	t.Helper()
	path := issueProviderInvoice(t, p, owner, workspace, "POS", receipt, 850000)
	providerRoute(t, p, cashier, "GET", path, nil, 404)
	checkProviderInvoice(t, p, owner, path, "CASH_RECORDED", 0, 850000, 0)
	finance := platform.VendorArtisanAPIPrefix + "/finance/"
	cost := map[string]any{"workspace_id": workspace, "invoice_id": strings.TrimPrefix(path, finance+"invoices/"), "warehouse_id": warehouse, "role": "VENDOR", "category": "DELIVERY", "reference": "POS-COST-01", "detail": "Local handling", "amount_minor": 500, "currency": "USD", "occurred_at": time.Now().UTC()}
	providerRoute(t, p, owner, "POST", finance+"expenses", cost, 400)
	cost["currency"] = "NGN"
	providerRoute(t, p, owner, "POST", finance+"expenses", cost, 201)
	providerRoute(t, p, owner, "POST", finance+"expenses", cost, 409)
	report := func(role string) []any {
		return providerRoute(t, p, owner, "GET", finance+"statements?workspace_id="+workspace+"&warehouse_id="+warehouse+"&role="+role, nil, 200)["items"].([]any)
	}
	if len(report("ARTISAN")) != 0 {
		t.Fatal("cash exposed to service report")
	}
	for _, v := range report("VENDOR") {
		row := v.(map[string]any)
		if row["source"] == "POS" && row["verified_minor"] == 858500.0 && row["refunds_minor"] == 858500.0 && row["cash_recorded_minor"] == 850000.0 && row["credits_minor"] == 858500.0 && row["allocated_expenses_minor"] == 500.0 {
			return
		}
	}
	t.Fatal("missing register cash, electronic collection, credit, refund or expense")
}

// Enabled only in TestVendorArtisanPublicRouteCompatibility. All calls are
// serialized by the enclosing Paystack double's mutex.
type vendorTransferDouble struct {
	managerFee  bool
	reference   string
	submissions int
	amount      int64
	paid        bool
}

func (d *vendorTransferDouble) serve(r *http.Request, merchant int64, reply func(any)) bool {
	recipient, expected := "RCP_vendor_test", int64(149940)
	if d.managerFee {
		recipient, expected = "RCP_pm_disposable", 4500000
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/transferrecipient/"+recipient:
		reply(map[string]any{"recipient_code": recipient, "integration": merchant, "domain": "test", "currency": "NGN", "active": true})
	case r.Method == "POST" && r.URL.Path == "/transfer":
		var in struct {
			Reference, Recipient, Currency, Source string
			Amount                                 int64
		}
		d.submissions++
		if json.NewDecoder(r.Body).Decode(&in) != nil || in.Recipient != recipient || in.Currency != "NGN" || in.Source != "balance" || in.Amount != expected || !strings.HasPrefix(in.Reference, "cfp-") {
			return false
		}
		d.reference, d.amount = in.Reference, in.Amount
		reply(map[string]any{"reference": d.reference})
	case r.Method == "GET" && d.reference != "" && r.URL.Path == "/transfer/verify/"+d.reference:
		d.paid = true
		reply(map[string]any{"reference": d.reference, "amount": d.amount, "domain": "test", "integration": merchant, "fee_charged": 0, "currency": "NGN", "status": "success", "recipient": map[string]any{"recipient_code": recipient, "integration": merchant, "domain": "test"}})
	default:
		return false
	}
	return true
}

func exerciseServiceInvoice(t *testing.T, p *crossEnv, owner, weak, workspace, booking, proof, walletPath string, wallet map[string]any) {
	t.Helper()
	path := issueProviderInvoice(t, p, owner, workspace, "SERVICE", booking, 154530)
	doc := checkProviderInvoice(t, p, owner, path, "COLLECTED", 154530, 0, 0)
	if doc["tax_minor"] != 1530.0 || doc["fee_minor"] != 3060.0 || doc["payment_ref"] != wallet["authority_id"] {
		t.Fatal("wrong locked fee or visit payment", doc)
	}
	if proof == "" {
		t.Fatal("missing company verification")
	}
	line := wallet["lines"].([]any)[0].(map[string]any)["line_id"]
	admin, verification := platform.AdminService, platform.VerificationService
	control := func(caller platform.Service, path string, b any, status int) map[string]any {
		t.Helper()
		d := serviceauth.Delegation{}
		if caller == admin {
			d = serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
		}
		r := p.signedCall(caller, platform.PaymentService, d, "POST", "/internal/v1/"+path, b, ids.New().String())
		if status != 200 {
			mustStatus(t, r, status)
			return nil
		}
		return p.checked(r, status)
	}
	now := time.Now().UTC()
	bankRequest := map[string]any{"wallet_id": wallet["wallet_id"], "beneficiary_ref": "test-company-bank", "verification_ref": ids.New(), "jurisdiction": "NG", "expires_at": now.Add(time.Hour)}
	control(verification, "payout-account-references", bankRequest, 403)
	bankRequest["verification_ref"] = proof
	bank := control(verification, "payout-account-references", bankRequest, 200)["payout_account_id"]
	control(verification, "payout-destination-bindings", map[string]any{"binding_id": ids.New(), "payout_account_id": bank, "provider_account_id": p.providerAccount, "recipient_ref": "RCP_vendor_test", "evidence_ref": proof, "expires_at": now.Add(45 * time.Minute)}, 200)
	approval := ids.New()
	body := map[string]any{"approval_id": approval, "wallet_id": wallet["wallet_id"], "line_id": line, "payout_account_id": bank, "amount_minor": 149940, "step_up_ref": "company-session", "risk_ref": "test-risk", "approvers": []string{"finance-a", "finance-b"}, "expires_at": now.Add(30 * time.Minute)}
	control(admin, "withdrawal-approvals", body, 403)
	body["approval_chain_ref"], body["branch_project_ref"] = "approved-company-chain", "booking:"+booking
	control(admin, "withdrawal-approvals", body, 200)
	request := map[string]any{"workspace_id": workspace, "authority_id": wallet["authority_id"], "approval_id": approval, "payout_account_id": bank, "amount_minor": 149940, "line_id": ids.New()}
	payout := platform.VendorArtisanAPIPrefix + "/finance/payout-requests"
	providerRoute(t, p, weak, "POST", payout, request, 403)
	providerRoute(t, p, owner, "POST", payout, request, 409)
	request["line_id"] = line
	key := ids.New().String()
	var id string
	for range 2 {
		result := p.checked(p.asUser(owner, "POST", payout, request, key), 200)
		current := result["payout_id"].(string)
		if id != "" && current != id || result["amount_minor"] != 149940.0 || result["recipient_ref"] != nil {
			t.Fatal("payout replay", result)
		}
		id = current
	}
	control(admin, "withdrawals/"+id+"/resolve", nil, 200)
	final := providerRoute(t, p, owner, "GET", walletPath, nil, 200)
	payouts := final["payouts"].([]any)
	if len(payouts) != 1 || payouts[0].(map[string]any)["state"] != "CONFIRMED_PAID" || final["lines"].([]any)[0].(map[string]any)["paid_minor"] != 149940.0 {
		t.Fatal("recipient payment not confirmed", final)
	}
	p.paystack.mu.Lock()
	defer p.paystack.mu.Unlock()
	if d := p.paystack.vendorPayout; !d.paid || d.submissions != 1 || d.amount != 149940 {
		t.Fatal("wrong transfer count", d)
	}
	t.Log("Company service invoice reconciled with one confirmed test transfer")
}
