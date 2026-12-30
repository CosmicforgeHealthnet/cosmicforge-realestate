package e2e

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestPMJ10BusinessMaintenanceArtisanRealProcess certifies J10 on a Business
// mandate with real processes (gateway, Business, property-manager, artisan,
// media, verification, notification): the manager requests quotes on the
// organisation's work order by delegated command, recommends the vendor
// quote (advice only), cannot approve it (reserved to the organisation,
// which approves under its own policy), assigns the job, the real
// artisan-service receives the organisation's assignment and completes it
// with photo evidence, the manager completes the work order with its own
// Media-checked photo (shared with Business) and the organisation verifies
// it; a revoked mandate can no longer act.
func TestPMJ10BusinessMaintenanceArtisanRealProcess(t *testing.T) {
	p := startCrossPlatform(t)
	b := onboardBusiness(t, p)
	b.supplyBusiness()
	m := delegateToManager(t, p, b, "j10b@manager.cross", []string{"maintenance:write"})
	artisan, artisanID := p.domainUser(platform.DomainArtisan, "j10b@artisan.cross")
	doc := func(name string) []ids.ID {
		return []ids.ID{p.upload(b.owner.access, "DOCUMENT", name+".pdf", "application/pdf", pdf(name), map[string]any{"document_type": "MAINTENANCE_REPORT"})}
	}
	state := func(id ids.ID) string { return b.opsGet("/work-orders/" + id.String()).State }

	// Business owns the service interval and creates a single draft occurrence.
	// The manager may request quotes but still cannot authorize expenditure.
	asset := dataOf[bizNode](t, b.must(b.owner, "POST", "/assets", map[string]any{"parent_id": b.property, "code": "HEATER-J32", "name": "Water heater", "attributes": map[string]any{"serial": "J32-HX-301", "model": "HX-4"}}, 201))
	t.Log("J31 Business preventive plan and delegated approval boundary")
	plan := b.opsCreate(b.owner, "/preventive-maintenance", map[string]any{"scope_id": b.property, "subject_id": asset.ID, "kind": "SERVICE", "title": "Water heater maintenance", "starts_at": time.Now().UTC().Add(-time.Hour), "attributes": map[string]any{"interval_days": 30}})
	type preventiveDetails struct {
		Record struct {
			Version    int64 `json:"version"`
			Attributes struct {
				Next string `json:"next_due_on"`
				Work string `json:"last_work_order_id"`
			} `json:"attributes"`
		} `json:"record"`
	}
	readPlan := func() preventiveDetails {
		return dataOf[preventiveDetails](t, b.must(b.owner, "GET", "/preventive-maintenance/"+plan.ID.String(), nil, 200))
	}
	p.restartWorker(platform.BusinessOperationsService)
	var generated preventiveDetails
	eventually(t, 90*time.Second, "Business generated draft work order", func() bool {
		generated = readPlan()
		return generated.Record.Attributes.Work != ""
	})
	wo := b.opsGet("/work-orders/" + generated.Record.Attributes.Work)
	if wo.State != "DRAFT" || generated.Record.Version != 2 || generated.Record.Attributes.Next == "" {
		t.Fatal("unapproved preventive work", generated, wo)
	}
	p.restartWorker(platform.BusinessOperationsService)
	m.committed(t, "MAINTENANCE_QUOTE_REQUEST", map[string]any{"request_id": wo.ID.String()}, "")
	if s := state(wo.ID); s != "QUOTE_REQUESTED" {
		t.Fatalf("quotes requested: %s", s)
	}

	t.Log("J27 signed trade estimate on the Business work order")
	qp := "/work-orders/" + wo.ID.String() + "/quotes"
	partner := "artisan-service:account:" + artisanID.String()
	quote := b.opsCreate(b.owner, qp, map[string]any{"kind": "FIXED_PRICE", "title": "Heater replacement", "counterparty_reference": partner, "reason": "Request trade quote"})
	var quoteRef string
	eventually(t, 60*time.Second, "Business quote projected to the assigned Artisan", func() bool {
		var list struct {
			Items []struct {
				ID     string `json:"id"`
				Source string `json:"business_quote_id"`
				Order  string `json:"work_order_id"`
			} `json:"items"`
		}
		mustStatus(t, p.as(artisan, "GET", "/api/v1/artisan/quote-requests", nil), 200).data(t, &list)
		for _, it := range list.Items {
			if it.Source == quote.ID.String() && it.Order == wo.ID.String() {
				quoteRef = it.ID
				return true
			}
		}
		return false
	})
	submit := func(refs []ids.ID, want int) {
		t.Helper()
		mustStatus(t, p.as(artisan, "POST", "/api/v1/artisan/quote-requests/"+quoteRef+"/submit", map[string]any{"amount_minor": 85000, "currency": "NGN", "evidence_refs": refs}), want)
	}
	submit(doc("foreign estimate"), 422)
	offer := p.upload(artisan, "DOCUMENT", "heater-offer.pdf", "application/pdf", pdf("Heater and labour estimate"), map[string]any{"document_type": "MAINTENANCE_REPORT"})
	submit([]ids.ID{offer}, 200)
	submit([]ids.ID{offer}, 409)
	quote = b.opsGet(qp + "/" + quote.ID.String())
	if quote.State != "RECEIVED" {
		t.Fatal("missing submitted quote", quote)
	}
	quotePath := "/api/v1/property-manager/maintenance-quotes?mandate_source=BUSINESS&mandate_id=" + m.mandate.String() + "&request_id="
	compare := func(work ids.ID) []any {
		data := dataMap(t, p.asUser(m.tok, "GET", quotePath+work.String(), nil, ""), 200)
		if data["request_id"] != work.String() || data["mandate_id"] != m.mandate.String() {
			t.Fatal("mismatched quote comparison")
		}
		return data["quotes"].([]any)
	}
	quotes := compare(wo.ID)
	if len(quotes) != 1 || len(compare(ids.New())) != 0 {
		t.Fatal("work order quote scope")
	}
	quoted := quotes[0].(map[string]any)
	if quoted["id"] != quote.ID.String() || quoted["currency"] != "NGN" || quoted["amount_minor"] != float64(85000) || quoted["status"] != "RECEIVED" {
		t.Fatal("Business estimate missing from live comparison")
	}
	m.committed(t, "MAINTENANCE_QUOTE_RECOMMEND", map[string]any{"request_id": wo.ID.String(), "quote_id": quote.ID.String(), "note": "Best warranty"}, "")
	if r := b.call(b.owner, "GET", "/work-orders/"+wo.ID.String(), nil); !strings.Contains(string(r.body), "manager_recommendation") {
		t.Fatalf("the recommendation is recorded on the work order: %s", r.body)
	}
	if st, rc := m.command(t, "MAINTENANCE_APPROVE", map[string]any{"request_id": wo.ID.String()}, ""); st == 201 && rc.State == "COMMITTED" {
		t.Fatal("a manager approved the organisation's spend")
	}
	b.opsMove(b.approver, qp, quote, map[string]any{"action": "ACCEPT"})
	cur := b.opsGet("/work-orders/" + wo.ID.String())
	cur = b.opsMove(b.owner, "/work-orders", cur, map[string]any{"action": "RECORD_QUOTE", "amount_minor": 85000, "currency": "NGN", "external_reference": "artisan-quote:" + quoteRef, "evidence_refs": doc("accepted quote")})
	amount := int64(85000)
	approval := b.approval("COMMERCIAL_WORK_ORDER", "maintenance:approve", "", &amount, "NGN", map[string]any{"domain": "work_order", "record_id": cur.ID, "action": "APPROVE", "version": cur.Version}, "PROPERTY", b.property)
	b.must(b.owner, "POST", "/work-orders/"+cur.ID.String()+"/approve", map[string]any{"version": cur.Version, "approval_id": approval, "reason": "Approve the recommended quote"}, 200)

	// The manager assigns; the organisation's assignment reaches the real
	// artisan-service, which completes the job with evidence.
	m.committed(t, "MAINTENANCE_ASSIGN", map[string]any{"request_id": wo.ID.String(), "provider_id": artisanID.String()}, "")
	cur = b.opsGet("/work-orders/" + wo.ID.String())
	pa := b.opsCreate(b.owner, "/work-orders/"+wo.ID.String()+"/provider-assignments", map[string]any{"kind": "ARTISAN", "title": "Water heater replacement",
		"counterparty_reference": "artisan-service:account:" + artisanID.String(), "attributes": map[string]any{"scope_of_work": "Replace the water heater"}, "reason": "Assign artisan"})
	var work string
	eventually(t, 60*time.Second, "artisan work request projected from Business", func() bool {
		var list struct {
			Items []struct {
				ID                   string `json:"id"`
				BusinessAssignmentID string `json:"business_assignment_id"`
			} `json:"items"`
		}
		p.as(artisan, "GET", "/api/v1/artisan/work-requests", nil).data(t, &list)
		for _, it := range list.Items {
			if it.BusinessAssignmentID == pa.ID.String() {
				work = it.ID
			}
		}
		return work != ""
	})
	path := "/api/v1/artisan/work-requests/" + work
	jpeg := func(seed byte) []byte {
		return append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{seed}, 1024)...)
	}
	mustStatus(t, p.as(artisan, "POST", path+"/accept", map[string]any{}), 200)
	mustStatus(t, p.as(artisan, "POST", path+"/evidence", map[string]any{"stage": "BEFORE", "media_reference": p.upload(b.owner.access, "IMAGE", "private.jpg", "image/jpeg", jpeg(0x30), nil)}), 422)
	mustStatus(t, p.as(artisan, "POST", path+"/evidence", map[string]any{"stage": "BEFORE", "media_reference": p.upload(artisan, "IMAGE", "before.jpg", "image/jpeg", jpeg(0x31), nil)}), 201)
	mustStatus(t, p.as(artisan, "POST", path+"/arrive", map[string]any{}), 200)
	mustStatus(t, p.as(artisan, "POST", path+"/evidence", map[string]any{"stage": "AFTER", "media_reference": p.upload(artisan, "IMAGE", "after.jpg", "image/jpeg", jpeg(0x32), nil)}), 201)
	loseAssignmentReply(t, p, artisan, path, pa.ID)
	if got := b.opsGet("/work-orders/" + wo.ID.String() + "/provider-assignments/" + pa.ID.String()); got.State != "COMPLETED" {
		t.Fatalf("Business holds the completed assignment: %+v", got)
	}

	// The manager completes the work order with its own photo (checked at
	// Media, shared with Business); the organisation verifies.
	b.opsMove(b.owner, "/work-orders", cur, map[string]any{"action": "START"})
	ownersDoc := doc("owner report")[0]
	if st, rc := m.command(t, "MAINTENANCE_COMPLETE", map[string]any{"request_id": wo.ID.String(), "evidence_refs": []string{ownersDoc.String()}}, ""); st == 201 && rc.State == "COMMITTED" {
		t.Fatal("the organisation's document was cited as the manager's evidence")
	}
	photo := p.upload(m.tok, "IMAGE", "heater.jpg", "image/jpeg", jpeg(0x33), nil)
	m.committed(t, "MAINTENANCE_COMPLETE", map[string]any{"request_id": wo.ID.String(), "evidence_refs": []string{photo.String()}}, "")
	if s := state(wo.ID); s != "COMPLETED" {
		t.Fatalf("work order completed by the manager: %s", s)
	}
	t.Log("J27 correction stays under the original assignment and price")
	orderPath := "/work-orders/" + wo.ID.String()
	assignments := orderPath + "/provider-assignments"
	rework := b.opsMove(b.owner, "/work-orders", b.opsGet(orderPath), map[string]any{"action": "REWORK", "reason": "Water leaks at the inlet joint", "evidence_refs": doc("failed joint inspection")})
	if rework.State != "REWORK" {
		t.Fatal(rework)
	}
	correctionBody := map[string]any{"kind": "ARTISAN", "title": "Refit inlet joint", "counterparty_reference": "artisan-service:account:" + ids.New().String(), "attributes": map[string]any{"rework_of": pa.ID.String(), "scope_of_work": "Replace inlet washer at the agreed price"}, "reason": "Correct a leak after inspection"}
	b.must(b.owner, "POST", assignments, correctionBody, 409)
	correctionBody["counterparty_reference"] = partner
	correction := b.opsCreate(b.owner, assignments, correctionBody)
	var redo string
	eventually(t, 60*time.Second, "correction linked to the exact completed provider assignment", func() bool {
		var list struct {
			Items []struct {
				ID       string `json:"id"`
				Source   string `json:"business_assignment_id"`
				Kind     string `json:"kind"`
				Original string `json:"rework_of"`
			} `json:"items"`
		}
		mustStatus(t, p.as(artisan, "GET", "/api/v1/artisan/work-requests", nil), 200).data(t, &list)
		for _, it := range list.Items {
			if it.Source == correction.ID.String() {
				if it.Kind != "REWORK" || it.Original != work || it.ID == work {
					t.Fatal("misbound correction", it)
				}
				redo = "/api/v1/artisan/work-requests/" + it.ID
				return true
			}
		}
		return false
	})
	cur = b.opsMove(b.owner, "/work-orders", rework, map[string]any{"action": "START"})
	b.must(b.owner, "POST", orderPath+"/transitions", map[string]any{"action": "COMPLETE", "version": cur.Version, "reason": "Closing before rework", "evidence_refs": doc("premature completion")}, 409)
	mustStatus(t, p.as(artisan, "POST", redo+"/accept", map[string]any{}), 200)
	mustStatus(t, p.as(artisan, "POST", redo+"/evidence", map[string]any{"stage": "BEFORE", "media_reference": p.upload(artisan, "IMAGE", "inlet-before.jpg", "image/jpeg", jpeg(0x34), nil)}), 201)
	mustStatus(t, p.as(artisan, "POST", redo+"/arrive", map[string]any{}), 200)
	mustStatus(t, p.as(artisan, "POST", redo+"/complete", map[string]any{"warranty_days": 0}), 400)
	mustStatus(t, p.as(artisan, "POST", redo+"/evidence", map[string]any{"stage": "AFTER", "media_reference": p.upload(artisan, "IMAGE", "inlet-after.jpg", "image/jpeg", jpeg(0x35), nil)}), 201)
	mustStatus(t, p.as(artisan, "POST", redo+"/complete", map[string]any{"warranty_days": 0}), 200)
	if b.opsGet(assignments+"/"+correction.ID.String()).State != "COMPLETED" || b.opsGet(assignments+"/"+pa.ID.String()).State != "COMPLETED" {
		t.Fatal("correction overwrote prior history")
	}
	b.opsMove(b.owner, "/work-orders", cur, map[string]any{"action": "COMPLETE", "evidence_refs": doc("owner confirms corrected inlet")})
	done := b.opsMove(b.approver, "/work-orders", b.opsGet("/work-orders/"+wo.ID.String()), map[string]any{"action": "VERIFY", "evidence_refs": doc("verification")})
	if done.State != "VERIFIED" {
		t.Fatalf("organisation verifies: %+v", done)
	}
	if r := p.as(artisan, "GET", "/api/v1/artisan/warranties", nil); !strings.Contains(string(r.body), `"ACTIVE"`) {
		t.Fatalf("warranty %s", r.body)
	}

	// Only the disposable provider double accepts MAINTENANCE here.
	p.stopAPI(platform.PaymentService)
	for _, env := range []map[string]string{p.apiEnv[platform.PaymentService], p.env[platform.PaymentService]} {
		env["PAYMENT_PROVIDER_CONFIG"] = strings.Replace(env["PAYMENT_PROVIDER_CONFIG"], `"MANAGER_FEE"`, `"MANAGER_FEE","MAINTENANCE"`, 1)
		env["PAYMENT_PROVIDER_CONFIG"] = originalInstrumentRefundConfig(p.paystack, env["PAYMENT_PROVIDER_CONFIG"], "test-only-maintenance")
	}
	p.startAPI(platform.PaymentService)
	p.restartWorker(platform.PaymentService)
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	policy := ids.New()
	p.checked(p.asServiceActor(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/financial-policies", map[string]any{
		"policy_id": policy, "policy_key": "MAINTENANCE", "version": "test-business-maintenance-v1", "jurisdiction": "NG", "currency": "NGN",
		"contract_type": "MAINTENANCE_JOB", "product": "PROPERTY_MAINTENANCE", "effective_from": time.Now().UTC().Add(-time.Hour), "active": true,
		"approval_ref": "test-maintenance-policy", "cancellation_policy_ref": "test-cancellation", "refund_policy_ref": "test-refund",
		"dispute_policy_ref": "test-dispute", "adjustment_policy_ref": "test-adjustment", "release_conditions": []string{"ACCEPTANCE"},
		"evidence_services": []string{string(platform.BusinessOperationsService)}, "schedules": []string{"ONE_TIME"},
		"withdrawal_limit_minor": 1000000000, "dual_approval_above_minor": 100000000,
	}), 200)
	paymentPath := platform.VendorArtisanAPIPrefix + "/work-requests/" + work + "/payment"
	readback := func() map[string]any {
		resp := p.as(artisan, "GET", paymentPath, nil)
		mustStatus(t, resp, 200)
		return dataOf[map[string]any](t, resp)
	}
	if view := readback(); view["funding_confirmed"] != false || view["work_order_id"] != wo.ID.String() {
		t.Fatalf("unpaid assignment %+v", view)
	}
	base := "/provider-assignments/" + pa.ID.String()
	b.stepUp(b.owner)
	b.must(b.owner, "POST", "/provider-assignments/"+correction.ID.String()+"/payment-approval", map[string]any{"work_order_version": done.Version, "policy_id": policy, "reason": "Reject duplicate collection against rework"}, 409)
	approved := dataOf[map[string]any](t, b.must(b.owner, "POST", base+"/payment-approval", map[string]any{"work_order_version": done.Version, "policy_id": policy, "reason": "Pay verified repair"}, 201))
	b.stepUp(b.owner)
	payment := dataOf[map[string]any](t, b.must(b.owner, "POST", base+"/checkout", map[string]any{"quote_id": approved["quote_id"], "email": "finance@example.test"}, 200))
	checkout, _ := payment["checkout_url"].(string)
	reference, ok := strings.CutPrefix(checkout, "https://checkout.paystack.test/")
	if !ok || !p.paystack.pay(reference, "success") {
		t.Fatalf("checkout %+v", payment)
	}
	if r := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", reference); r.status >= 300 {
		t.Fatalf("webhook %d %s", r.status, r.body)
	}
	eventually(t, 45*time.Second, "Business collection verified", func() bool { return readback()["collection_state"] == "VERIFIED_SUCCESS" })
	p.checked(p.asServiceActor(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/transaction-funding", map[string]any{
		"intent_id": payment["intent_id"], "settlement_ref": p.paystack.settle(reference), "cash_evidence_ref": "test-business-maintenance-bank", "approvers": []string{"test-finance-a", "test-finance-b"},
	}), 200)
	eventually(t, 45*time.Second, "Assigned provider sees settled Business collection", func() bool {
		view := readback()
		return view["assignment_id"] == pa.ID.String() && view["funding_confirmed"] == true && view["settlement_state"] == "SETTLED"
	})

	payer := serviceauth.Delegation{ActorDomain: platform.DomainBusinessOperations, ActorID: b.owner.account, OrganizationID: b.owner.org}
	exerciseMaintenanceRefund(t, p.platformEnv, platform.BusinessOperationsService, payer, policy, artisanID, payment["intent_id"].(string), "maintenance_assignment:"+pa.ID.String(), int64(approved["amount_minor"].(float64)), "", "", readback)()
	exerciseAssignedAsset(t, p.platformEnv, artisan, work, wo.ID.String(), asset.ID.String(), func() response { return b.must(b.owner, "GET", base+"/asset-service", nil, 200) })
	assigned := p.checked(p.as(artisan, "GET", providerAssetPath(work), nil), 200)
	contract, ok := assigned["preventive_plan"].(map[string]any)
	if !ok || contract["id"] != plan.ID.String() || contract["state"] != "ACTIVE" || contract["next_due_on"] != generated.Record.Attributes.Next || readPlan() != generated {
		t.Fatal("restart or technician recommendation changed the source schedule", contract, generated)
	}
	plan.Version = generated.Record.Version
	b.opsMove(b.owner, "/preventive-maintenance", plan, map[string]any{"action": "PAUSE"})
	paused := p.checked(p.as(artisan, "GET", providerAssetPath(work), nil), 200)
	if projection, ok := paused["preventive_plan"].(map[string]any); !ok || projection["state"] != "PAUSED" || projection["next_due_on"] != nil {
		t.Fatal("stale plan after suspension", projection)
	}
	now := time.Now().UTC()
	warranty := b.opsCreate(b.owner, "/warranties", map[string]any{"scope_id": b.property, "subject_id": asset.ID, "kind": "WORKMANSHIP", "title": "Heater installation", "counterparty_reference": "artisan-service:account:" + artisanID.String(), "starts_at": now.Add(-time.Hour), "ends_at": now.AddDate(0, 3, 0), "attributes": map[string]any{"work_order_id": wo.ID.String()}})
	warranty = b.opsMove(b.owner, "/warranties", warranty, map[string]any{"action": "CLAIM", "evidence_refs": doc("leak after fitting"), "external_reference": "heater-claim"})
	checkWarranty := func(expected, action string) {
		t.Helper()
		history := p.checked(p.as(artisan, "GET", providerAssetPath(work), nil), 200)
		if history["warranty_state"] != expected || history["claim_state"] != action {
			t.Fatal("warranty readback", history)
		}
	}
	checkWarranty("CLAIMED", "CLAIM")
	b.opsMove(b.owner, "/warranties", warranty, map[string]any{"action": "RECORD_CLAIM_OUTCOME", "evidence_refs": doc("pressure test after revisit")})
	checkWarranty("ACTIVE", "RECORD_CLAIM_OUTCOME")

	// Revoked, the manager can no longer act on the organisation's work.
	cur2 := b.opsGet("/manager-assignments/" + m.assignment.ID.String())
	b.must(b.owner, "POST", "/manager-assignments/"+m.assignment.ID.String()+"/revoke", map[string]any{"version": cur2.Version, "reason": "Mandate ended"}, 200)
	wo2 := b.opsCreate(b.owner, "/work-orders", map[string]any{"scope_id": b.property, "subject_id": b.unit, "kind": "REPAIR", "title": "Another repair", "reason": "Guest report"})
	if st, rc := m.command(t, "MAINTENANCE_QUOTE_REQUEST", map[string]any{"request_id": wo2.ID.String()}, ""); st == 201 && rc.State == "COMMITTED" {
		t.Fatal("a revoked manager acted")
	}
}

// Simulate a gateway timeout after Business already committed. No local
// fixture supplies a successful assignment or alters either database.
func loseAssignmentReply(t *testing.T, p *crossEnv, actor, path string, assignment ids.ID) {
	t.Helper()
	business := p.internal[platform.BusinessOperationsService]
	upstream, err := url.Parse(business)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	var lost, readBack atomic.Int32
	target := "/partner-records/provider_assignment/" + assignment.String()
	proxy.ModifyResponse = func(res *http.Response) error {
		req := res.Request
		if res.StatusCode == http.StatusOK && req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, target) {
			readBack.Add(1)
		}
		if res.StatusCode == http.StatusOK && req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, target+"/transitions") {
			lost.Add(1)
			_ = res.Body.Close()
			res.StatusCode = http.StatusGatewayTimeout
			res.Status = "504 Gateway Timeout"
			res.Header = make(http.Header)
			res.Body = http.NoBody
			res.ContentLength = 0
		}
		return nil
	}
	server := httptest.NewServer(proxy)
	defer server.Close()
	// The fault applies to the Business method only. In consolidated mode
	// all source clients still share the same loopback upstream.
	redirect := func(env map[string]string, endpoint string) {
		env["BUSINESS_OPERATIONS_SERVICE_URL"] = endpoint
		if consolidatePropertyOperations() {
			env["INDIVIDUAL_OWNER_SERVICE_URL"] = endpoint
			env["PROPERTY_OPERATIONS_SERVICE_URL"] = endpoint
		}
	}
	p.killWorker(platform.ArtisanService)
	redirect(p.apiEnv[platform.ArtisanService], server.URL)
	p.startAPI(platform.ArtisanService)
	mustStatus(t, p.as(actor, "POST", path+"/complete", map[string]any{"warranty_days": 90}), 503)
	if lost.Load() == 0 {
		t.Fatal("expected a committed Business transition behind the timeout")
	}
	local := func() string {
		var result struct {
			Work struct {
				State string `json:"state"`
			} `json:"work_request"`
		}
		mustStatus(t, p.as(actor, "GET", path, nil), 200).data(t, &result)
		return result.Work.State
	}
	if local() != "ON_SITE" {
		t.Fatal("Provider advanced without confirmed assignment")
	}
	if strings.Contains(string(p.as(actor, "GET", "/api/v1/artisan/warranties", nil).body), "ACTIVE") {
		t.Fatal("warranty began without Business confirmation")
	}
	redirect(p.apiEnv[platform.ArtisanService], business)
	p.startAPI(platform.ArtisanService)
	redirect(p.env[platform.ArtisanService], server.URL)
	p.restartWorker(platform.ArtisanService)
	eventually(t, 75*time.Second, "signed Business readback after Provider restart", func() bool { return local() == "COMPLETED" && readBack.Load() > 0 })
	redirect(p.env[platform.ArtisanService], business)
	p.restartWorker(platform.ArtisanService)
	mustStatus(t, p.as(actor, "POST", path+"/complete", map[string]any{"warranty_days": 90}), 409)
	t.Log("J27 Business completion recovered by signed readback across restart")
}
