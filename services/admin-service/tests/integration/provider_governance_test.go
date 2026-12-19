package integration

import (
	"encoding/base32"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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

func TestProviderGovernanceQueuesAndReceipts(t *testing.T) {
	ctx := t.Context()
	var spoof atomic.Bool
	category := ids.New()
	attrs := map[string]any{"role": "ARTISAN", "workspace_id": ids.New().String(), "category_key": "artisan/manpower-property-support/equipment-operators", "legal_verification_id": ids.New().String(), "category_verification_id": ids.New().String()}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.Header.Get("Authorization") != "" {
			data := map[string]any{"category_case_id": category, "case_id": strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/internal/v1/vendor-artisan/admin/roles/"), "/oversight")}
			for k, v := range attrs {
				data[k] = v
			}
			if spoof.Load() {
				data["role"] = "VENDOR"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			return
		}
		if r.Header.Get("Authorization") == "" || r.URL.Path != "/internal/v1/vendor-artisan/admin/decisions" {
			t.Error("wrong audience or path")
		}
		var d domainkit.ProviderDecision
		if e := json.NewDecoder(r.Body).Decode(&d); e != nil {
			t.Error(e)
			return
		}
		if d.Maker == d.Checker || d.Version < 2 || d.Feedback.ValidateV7() != nil || d.Digest != strings.Repeat("a", 64) || r.Header.Get("Idempotency-Key") != "provider-enforce:"+d.Case.String() {
			t.Errorf("unbound decision %+v", d)
		}
		if spoof.Load() {
			d.Feedback = ids.New()
		}
		state := "SUSPENDED"
		if d.Outcome == "OVERTURNED" {
			state = "ACTIVE"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.ProviderEnforcement{Decision: d, State: "APPLIED", CategoryState: state, CategoryVersion: 2}})
	}))
	defer provider.Close()
	var delivered atomic.Bool
	deposit := ids.New()
	order, quote, allocation := ids.New(), ids.New(), ids.New()
	var custom atomic.Int32
	payment := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var d map[string]any
		if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
			t.Error(err)
			return
		}
		if r.URL.Path == "/internal/v1/manufacturing-return-decisions" {
			if r.Header.Get("Authorization") == "" || d["order_id"] != order.String() || d["allocation_id"] != allocation.String() || d["return_id"] != quote.String() || d["agreement_digest"] != strings.Repeat("d", 64) || d["supervisor_id"] == d["reviewer_id"] || d["amount_minor"] != float64(9000) || d["decision"] != "APPROVED" || d["rental"] != nil {
				t.Error("wrong custom decision", d)
			}
			custom.Add(1)
			if spoof.Load() {
				d["allocation_id"] = ids.New().String()
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
			return
		}
		if r.Header.Get("Authorization") == "" || r.URL.Path != "/internal/v1/rental-return-decisions" || d["return_id"] != deposit.String() || d["decision"] != "APPROVED" || d["supervisor_id"] == d["reviewer_id"] || d["amount_minor"] != float64(5000) || d["rental"] != nil {
			t.Error("wrong deposit resolution", d)
		}
		if spoof.Load() {
			d["admin_case_id"] = ids.New().String()
		} else {
			delivered.Store(true)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
	}))
	defer payment.Close()
	sealer, _ := totp.NewSealer("mfa-test", []byte("0123456789abcdef0123456789abcdef"))
	clk := &clock{now: time.Now().UTC()}
	k := domaintest.New(t, platform.AdminService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Now = clk.Now
		client, e := httpx.NewClient(httpx.ClientConfig{BaseURL: provider.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if e != nil {
			t.Fatal(e)
		}
		finance, e := httpx.NewClient(httpx.ClientConfig{BaseURL: payment.URL, Audience: string(platform.PaymentService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if e != nil {
			t.Fatal(e)
		}
		return usecases.NewWith(rt, usecases.Deps{Payment: finance, Sealer: sealer, Subjects: map[platform.Service]*httpx.Client{platform.ArtisanService: client}})
	})
	sup, rev := k.Account("supervisor@admin.test"), k.Account("reviewer@admin.test")
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	base := "/vendor-artisan/complaints"
	expect(k.Actor(rev, "GET", base, "", nil), 403)
	secret, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(expect(k.Actor(sup, "POST", "/mfa/enrol", "", nil), 201)["secret"].(string))
	expect(k.Actor(sup, "POST", "/mfa/confirm", "", map[string]any{"code": clk.code(secret)}), 200)
	step := func(path string, data any) {
		t.Helper()
		expect(k.ActorWithHeaders(sup, "POST", path, ids.New().String(), data, map[string]string{usecases.HeaderMFA: clk.code(secret)}), 200)
	}
	step("/accounts/"+rev.String()+"/roles", map[string]any{"roles": []string{"REVIEWER"}, "reason": "Assign reviewer"})
	decide := func(id, outcome string) {
		t.Helper()
		path := "/cases/" + id
		expect(k.Actor(rev, "POST", path+"/claim", ids.New().String(), map[string]any{}), 200)
		expect(k.Actor(rev, "POST", path+"/propose", ids.New().String(), map[string]any{"outcome": outcome, "rationale": "Reviewed the original evidence."}), 200)
		step(path+"/decide", map[string]any{"rationale": "Confirmed the proposed decision."})
	}
	intake := func(caller platform.Service, path string, b any) domaintest.Response {
		return k.Service(caller, ids.Nil, "POST", path, ids.New().String(), b)
	}
	eligibility := map[string]any{"kind": "PROVIDER_ELIGIBILITY", "source_reference": "provider-category:" + category.String(), "title": "Worker verification", "attributes": attrs}
	review := expect(intake(platform.ArtisanService, "/cases", eligibility), 201)["id"].(string)
	scope := "/vendor-artisan/roles/" + review + "/oversight"
	expect(k.Actor(rev, "GET", scope, "", nil), 200)
	spoof.Store(true)
	expect(k.Actor(rev, "GET", scope, "", nil), 503)
	spoof.Store(false)
	digest := strings.Repeat("a", 64)
	report := map[string]any{"kind": "HIGH_RISK", "source_reference": "feedback:" + ids.New().String(), "title": "Incident testimony", "summary": "Private information", "attributes": map[string]any{"digest": digest, "facts": map[string]any{"role": "ARTISAN", "signal": "INJURY", "source_kind": "BOOKING", "provenance": map[string]any{"severity": "URGENT"}}}}
	id := expect(intake(platform.ArtisanService, "/cases", report), 201)["id"].(string)
	queue := func(path string) map[string]any {
		t.Helper()
		r := k.Actor(rev, "GET", path, "", nil)
		expect(r, 200)
		if len(r.Items()) != 1 || strings.Contains(string(r.Raw), "Private information") {
			t.Fatal(string(r.Raw))
		}
		return r.Items()[0].(map[string]any)
	}
	if q := queue(base + "?role=ARTISAN&reason=INJURY&source_kind=BOOKING"); q["id"] != id || q["severity"] != "URGENT" || q["due_at"] == nil {
		t.Fatal(q)
	}
	other := k.Account("other-reviewer@admin.test")
	step("/accounts/"+other.String()+"/roles", map[string]any{"roles": []string{"REVIEWER"}, "reason": "Assign alternate reviewer"})
	reviewPath := "/cases/" + id
	evidence := ids.New()
	note := map[string]any{"note": "Confidential damage assessment", "evidence_refs": []ids.ID{evidence}}
	private := func(r domaintest.Response, want int) {
		t.Helper()
		expect(r, want)
		for _, secret := range []string{"Private information", "Confidential damage assessment", evidence.String(), digest, "Incident testimony", "Original report", "Original evidence", "New evidence provided"} {
			if strings.Contains(string(r.Raw), secret) {
				t.Fatal("private evidence in queue, refusal or command receipt")
			}
		}
	}
	readCase := func(who ids.ID, status int) {
		t.Helper()
		r := k.Actor(who, "GET", reviewPath, "", nil)
		if status != 200 {
			private(r, status)
			return
		}
		expect(r, status)
		if !strings.Contains(string(r.Raw), "Private information") || !strings.Contains(string(r.Raw), evidence.String()) || !strings.Contains(string(r.Raw), digest) {
			t.Fatal("missing authorized evidence or notes")
		}
	}
	private(k.Actor(rev, "GET", "/cases", "", ""), 200)
	readCase(rev, 403)
	readCase(sup, 403)
	private(k.Actor(other, "POST", reviewPath+"/notes", ids.New().String(), note), 403)
	private(k.Actor(rev, "POST", reviewPath+"/claim", ids.New().String(), map[string]any{}), 200)
	private(k.Actor(other, "POST", reviewPath+"/notes", ids.New().String(), note), 403)
	expect(k.Actor(rev, "POST", reviewPath+"/notes", ids.New().String(), note), 201)
	readCase(other, 403)
	readCase(sup, 403)
	readCase(rev, 200)
	propose := func() {
		t.Helper()
		private(k.Actor(rev, "POST", reviewPath+"/propose", ids.New().String(), map[string]any{"outcome": "RESTRICT", "rationale": "Original report reviewed"}), 200)
	}
	propose()
	readCase(other, 403)
	readCase(sup, 200)
	private(k.Actor(sup, "POST", reviewPath+"/return", ids.New().String(), map[string]any{"reason": "Clarify the timeline"}), 200)
	readCase(sup, 403)
	propose()
	private(k.ActorWithHeaders(sup, "POST", reviewPath+"/decide", ids.New().String(), map[string]any{"rationale": "Original evidence confirmed"}, map[string]string{usecases.HeaderMFA: clk.code(secret)}), 200)
	readCase(sup, 200)
	readCase(other, 403)
	private(k.Actor(rev, "GET", "/cases", "", ""), 200)
	lookup := "/cases/by-source?kind=HIGH_RISK&reference=" + report["source_reference"].(string)
	expect(k.Service(platform.MarketplaceService, ids.Nil, "GET", lookup, "", nil), 404)
	verified := expect(k.Service(platform.ArtisanService, ids.Nil, "GET", lookup, "", nil), 200)
	if verified["id"] != id || verified["state"] != "DECIDED" || verified["attributes"].(map[string]any)["digest"] != digest || verified["summary"] != "Private information" || verified["proposed_by"] != rev.String() || verified["decided_by"] != sup.String() {
		t.Fatal("source decision changed during staff redaction")
	}
	expect(k.Actor(rev, "POST", "/restrictions", ids.New().String(), map[string]any{"case_id": id, "subject_service": "artisan-service", "subject_account_id": ids.New(), "reason": "Wrong scope"}), 403)
	spoof.Store(true)
	if e := k.App.Sweep(ctx); e == nil {
		t.Fatal("substituted receipt accepted")
	}
	if queue(base)["confirmed_at"] != nil {
		t.Fatal("false enforcement")
	}
	spoof.Store(false)
	if _, e := k.RT.Pool.Exec(ctx, "UPDATE admin_provider_enforcement SET next_attempt=now()"); e != nil {
		t.Fatal(e)
	}
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	if q := queue(base); q["enforcement"] != "APPLIED" || q["attempts"] != float64(2) {
		t.Fatal(q)
	}
	appeal := map[string]any{"appellant_reference": "feedback:" + ids.New().String(), "digest": digest, "grounds": "New evidence provided"}
	path := "/cases/" + id + "/appeals"
	expect(intake(platform.MarketplaceService, path, appeal), 403)
	aid := expect(intake(platform.ArtisanService, path, appeal), 201)["id"].(string)
	private(k.Actor(rev, "GET", "/cases/"+aid, "", nil), 403)
	private(k.Actor(rev, "GET", "/cases?kind=APPEAL", "", nil), 200)
	decide(aid, "OVERTURNED")
	private(k.Actor(other, "GET", "/cases/"+aid, "", nil), 403)
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	if q := queue("/vendor-artisan/appeals"); q["category_state"] != "ACTIVE" {
		t.Fatal(q)
	}

	subject := strings.Repeat("c", 64)
	scopeRef := "provider-privacy:" + ids.New().String()
	privacy := map[string]any{"kind": "PRIVACY_REQUEST", "source_reference": scopeRef, "title": "Workspace closure", "attributes": map[string]any{"digest": digest, "subject_ref": subject, "action": "CLOSE", "policy": "PROVIDER_MINIMIZATION_V1"}}
	expect(intake(platform.MarketplaceService, "/cases", privacy), 403)
	attrsPrivacy := privacy["attributes"].(map[string]any)
	attrsPrivacy["action"] = "WITHDRAW"
	expect(intake(platform.ArtisanService, "/cases", privacy), 403)
	attrsPrivacy["action"] = "CLOSE"
	request := expect(intake(platform.ArtisanService, "/cases", privacy), 201)["id"].(string)
	if q := queue("/vendor-artisan/privacy"); q["id"] != request || q["reason"] != "CLOSE" {
		t.Fatal(q)
	}
	decide(request, "APPROVED")
	read := func(caller platform.Service, ref string) domaintest.Response {
		return k.Service(caller, ids.Nil, "GET", "/vendor-artisan/holds?subject_ref="+ref, "", nil)
	}
	expect(read(platform.MarketplaceService, subject), 403)
	held := func(want bool) {
		t.Helper()
		d := expect(read(platform.ArtisanService, subject), 200)
		if d["held"] != want || d["subject_ref"] != subject || d["reason"] != nil {
			t.Fatal(d)
		}
	}
	held(false)
	holds := "/vendor-artisan/privacy/" + request + "/holds"
	hold := expect(k.Actor(rev, "POST", holds, ids.New().String(), map[string]any{"reason": "Outstanding contract review", "policy_ref": "REVIEW_V1", "expires_at": clk.Now().Add(7 * 24 * time.Hour)}), 201)["id"].(string)
	held(true)
	if expect(read(platform.ArtisanService, digest), 200)["held"] != false {
		t.Fatal("hold affected another subject")
	}
	check := "/vendor-artisan/holds/" + hold + "/decide"
	activate := map[string]any{"decision": "ACTIVE", "version": 1, "reason": "Independent contract review"}
	expect(k.Actor(rev, "POST", check, ids.New().String(), activate), 403)
	step(check, activate)
	held(true)
	if q := queue(holds); q["state"] != "ACTIVE" || q["version"] != float64(2) {
		t.Fatal(q)
	}
	step(check, map[string]any{"decision": "LIFTED", "version": 2, "reason": "Independent contract review complete"})
	held(false)
	req := map[string]any{"kind": "FINANCIAL_REMEDY", "source_reference": "rental-deposit:" + deposit.String(), "title": "Inspected deposit", "currency": "NGN", "amount_minor": 5000, "attributes": map[string]any{"digest": digest, "return_id": deposit}}
	inspected := expect(intake(platform.ArtisanService, "/cases", req), 201)["id"].(string)
	decide(inspected, "APPROVED")
	spoof.Store(true)
	if e := k.App.Sweep(ctx); e == nil {
		t.Fatal("mismatched payment case")
	}
	spoof.Store(false)
	if _, e := k.RT.Pool.Exec(ctx, "UPDATE admin_goods_return_delivery SET next_attempt=now() WHERE delivered_at IS NULL"); e != nil {
		t.Fatal(e)
	}
	if e := k.App.Sweep(ctx); e != nil || !delivered.Load() {
		t.Fatal("undelivered", e)
	}
	cabinet := map[string]any{"kind": "FINANCIAL_REMEDY", "source_reference": "manufacturing-return:" + quote.String(), "title": "Inspected cabinet", "currency": "NGN", "amount_minor": 9000, "attributes": map[string]any{"digest": digest, "agreement_digest": strings.Repeat("d", 64), "order_id": order, "quote_id": quote, "allocation_id": allocation}}
	reviewID := expect(intake(platform.ArtisanService, "/cases", cabinet), 201)["id"].(string)
	decide(reviewID, "APPROVED")
	spoof.Store(true)
	if e := k.App.Sweep(ctx); e == nil {
		t.Fatal("mismatched allocation acknowledged")
	}
	spoof.Store(false)
	if _, e := k.RT.Pool.Exec(ctx, "UPDATE admin_goods_return_delivery SET next_attempt=now() WHERE delivered_at IS NULL"); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	if custom.Load() != 2 {
		t.Fatal("expected one retry of the signed decision")
	}
	ref := "vendor-dispute:" + ids.New().String()
	orderCase := map[string]any{"kind": "ORDER_DISPUTE", "source_reference": ref, "title": "Delivery dispute", "attributes": map[string]any{"digest": strings.Repeat("c", 64), "line_id": ids.New(), "order_id": ids.New(), "facts": map[string]any{"role": "VENDOR", "source_kind": "ORDER_LINE", "signal": "DELIVERY", "provenance": map[string]string{"severity": "STANDARD"}}}}
	expect(intake(platform.MarketplaceService, "/cases", orderCase), 403)
	orderCase["amount_minor"] = 1
	expect(intake(platform.ArtisanService, "/cases", orderCase), 400)
	delete(orderCase, "amount_minor")
	orderID := expect(intake(platform.ArtisanService, "/cases", orderCase), 201)["id"].(string)
	if q := queue(base + "?role=VENDOR&reason=DELIVERY&source_kind=ORDER_LINE"); q["id"] != orderID || q["due_at"] == nil || q["kind"] != "ORDER_DISPUTE" {
		t.Fatal(q)
	}
	decide(orderID, "REJECTED")
	readOrder := func(kind, key string) map[string]any {
		return expect(k.Service(platform.ArtisanService, ids.Nil, "GET", "/cases/by-source?kind="+kind+"&reference="+key, "", nil), 200)
	}
	if d := readOrder("ORDER_DISPUTE", ref); d["id"] != orderID || d["outcome"] != "REJECTED" || d["proposed_by"] == d["decided_by"] || d["attributes"].(map[string]any)["digest"] != strings.Repeat("c", 64) {
		t.Fatal(d)
	}
	appealCase := map[string]any{"grounds": "Evidence overlooked at handover", "appellant_reference": ref, "digest": strings.Repeat("d", 64)}
	casePath := "/cases/" + orderID + "/appeals"
	expect(intake(platform.MarketplaceService, casePath, appealCase), 403)
	orderAppeal := expect(intake(platform.ArtisanService, casePath, appealCase), 201)["id"].(string)
	decide(orderAppeal, "OVERTURNED")
	if d := readOrder("APPEAL", "appeal:"+orderID); d["id"] != orderAppeal || d["parent_case_id"] != orderID || d["outcome"] != "OVERTURNED" || d["attributes"].(map[string]any)["appellant_reference"] != ref {
		t.Fatal(d)
	}
	decide(review, "REJECTED")
	challenge := map[string]any{"appellant_reference": "provider-category:" + ids.New().String(), "grounds": "Review counter-evidence supplied", "digest": digest}
	appealPath := "/cases/" + review + "/appeals"
	expect(intake(platform.ArtisanService, appealPath, challenge), 400)
	challenge["appellant_reference"] = eligibility["source_reference"]
	challenged := expect(intake(platform.ArtisanService, appealPath, challenge), 201)
	if challenged["attributes"].(map[string]any)["digest"] != digest {
		t.Fatal("missing appeal digest")
	}
	expect(intake(platform.ArtisanService, appealPath, challenge), 409)
	decide(challenged["id"].(string), "OVERTURNED")
}
