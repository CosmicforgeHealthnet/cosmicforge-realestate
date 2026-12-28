package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/enterprise"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// institution is an admitted organisation with one portfolio: the head may
// do everything, ana requests and ben approves.
type institution struct {
	w              *world
	head, ana, ben *person
	space, folder  string
}

func (w *world) institution(name string, budget int64) *institution {
	w.T.Helper()
	i := &institution{w: w, head: w.signUp(name + "-head"), ana: w.signUp(name + "-ana"), ben: w.signUp(name + "-ben")}
	_, i.space = i.head.firm(name + " Capital")
	i.head.join(i.ana, i.space, "PRACTICE_LEAD")
	i.head.join(i.ben, i.space, "PRACTICE_LEAD", core.RoleFinanceAppr)
	i.head.stepUp()
	open := obj{"name": "Homes", "currency": "NGN", "budget_minor": budget, "sla_days": 30}
	i.head.refused(403, "INSTITUTION_NOT_APPROVED", "POST", "/portfolios", open)
	a := i.head.ok("POST", "/institution", obj{"kind": "LENDER", "purpose": "Inspections of homes that secure our loans"})
	want(w.T, w.admin(ids.New(), "POST", "/professionals/institutions/"+a["id"].(string)+"/decision", obj{"version": a["version"], "outcome": "APPROVED", "reason": "Licence and representatives were checked", "decision_reference": "ADM-1"}), 200, "")
	i.folder = i.head.ok("POST", "/portfolios", open)["id"].(string)
	i.head.ok("POST", "/portfolios/"+i.folder+"/access", obj{"account_id": i.ana.id, "role": "REQUESTER"})
	i.head.ok("POST", "/portfolios/"+i.folder+"/access", obj{"account_id": i.ben.id, "role": "APPROVER"})
	return i
}

// agree signs a standing agreement with p for inspections in Nigeria.
func (i *institution) agree(p *person, offering string, price int, open int) string {
	i.w.T.Helper()
	i.head.stepUp()
	a := i.head.ok("POST", "/standing-agreements", obj{"offering_id": offering, "title": "Inspections for our loans", "currency": "NGN", "reliance": "Only the institution may rely on the report.", "terms": "Either side may end this with notice.", "max_open": open, "starts_on": i.w.day(0), "ends_on": i.w.day(300),
		"prices": []any{obj{"service": "BUILDING_INSPECTION", "regions": []string{"NG"}, "amount_minor": price, "expenses_minor": 100000, "days": 10, "deliverables": []string{"Signed inspection report"}}}})
	p.stepUp()
	path := "/standing-agreements/" + a["id"].(string) + "/answer"
	p.refused(409, "TERMS_CHANGED", "POST", path, obj{"digest": strings.Repeat("0", 64), "accept": true})
	if s := p.ok("POST", path, obj{"digest": a["digest"], "accept": true})["state"]; s != "ACTIVE" {
		i.w.T.Fatalf("agreement %v", s)
	}
	return a["id"].(string)
}

func line(key string, more obj) obj {
	m := obj{"row_key": key, "service": "BUILDING_INSPECTION", "jurisdiction": "NG-LA", "property_ref": ids.New(), "property_label": "House " + key, "purpose": "Security for a home loan", "scope": "Structure, services and visible defects.", "party_role": "LENDER", "authority_reference": "Consent of the owner 12/" + key}
	for k, v := range more {
		m[k] = v
	}
	return m
}

func batch(key string, rows ...any) obj {
	return obj{"batch_key": key, "name": "Batch " + key, "rows": rows}
}

func (i *institution) rows(query string) map[string]map[string]any {
	i.w.T.Helper()
	out := map[string]map[string]any{}
	for _, x := range items(i.ana.ok("GET", "/portfolios/"+i.folder+"/rows?limit=100"+query, nil)) {
		out[x.(map[string]any)["row_key"].(string)] = x.(map[string]any)
	}
	return out
}

func (p *person) takes(mandate string) {
	p.w.T.Helper()
	p.clearFor(p.w, nil, mandate)
	p.stepUp()
	p.ok("POST", "/mandates/"+mandate+"/accept", obj{"terms_digest": p.w.scan(`SELECT terms_digest FROM mandates WHERE id=$1`, mandate)})
}

// receiver is an institution's https endpoint.
type receiver struct {
	mu     sync.Mutex
	fail   int
	honest bool
	seen   []http.Header
	bodies []string
	*httptest.Server
}

func newReceiver(t *testing.T) *receiver {
	r := &receiver{honest: true}
	r.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		defer r.mu.Unlock()
		var v map[string]any
		_ = json.Unmarshal(b, &v)
		if v["type"] == "webhook.verification" {
			if r.honest {
				_, _ = fmt.Fprint(w, v["challenge"])
			}
			return
		}
		r.seen, r.bodies = append(r.seen, req.Header.Clone()), append(r.bodies, string(b))
		if r.fail > 0 {
			r.fail--
			w.WriteHeader(503)
		}
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) env(_ *world, env map[string]string) {
	env["APP_ENV"], env["PROFESSIONAL_WEBHOOK_SECRET_KEY"] = "test", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("w", 32)))
	env["PROFESSIONAL_WEBHOOK_TEST_CA"] = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: r.Certificate().Raw}))
}

func (r *receiver) url() string {
	return strings.Replace(r.URL, "127.0.0.1", "example.com", 1) + "/hook"
}

func (r *receiver) got() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.bodies) }

func (w *world) callbacks() {
	w.T.Helper()
	if err := enterprise.New(w.RT.Cfg.Loader).Deliver(core.NewSystem(context.Background(), core.NewEnv(w.RT), nil)); err != nil {
		w.T.Fatal(err)
	}
}

func signedWith(secret string, h http.Header, body string) bool {
	k := hmac.New(sha256.New, []byte(secret))
	k.Write([]byte(h.Get("CF-Webhook-Id") + "." + h.Get("CF-Webhook-Timestamp") + "." + body))
	return strings.Contains(h.Get("CF-Webhook-Signature"), "v1="+hex.EncodeToString(k.Sum(nil)))
}

// PS-J51: import, allocation, refusal, delivery, statement and export.
func TestPS30InstitutionalBatchAndIsolation(t *testing.T) {
	var pay payments
	w := newWorld(t, withPayment(&pay))
	bank := w.institution("First", 100000000)
	ann, bob := w.signUp("ann"), w.signUp("bob")
	ann.qualify("INSPECTOR", "NG")
	bob.qualify("INSPECTOR", "NG")
	bank.agree(ann, ann.offer("BUILDING_INSPECTION", "NG"), 4000000, 2)
	second := bank.agree(bob, bob.offer("BUILDING_INSPECTION", "NG"), 5000000, 50)

	home := ids.New()
	in := batch("LOANS-1", line("A", obj{"property_ref": home}), line("B", nil), line("C", nil),
		line("D", obj{"service": ""}), line("E", obj{"property_ref": home}), line("A", nil), line("F", obj{"service": "LAND_SURVEY"}), line("G", obj{"deadline": w.day(3)}), line("H", obj{"property_ref": "x"}))
	path := "/portfolios/" + bank.folder + "/batches"
	dry := batch("LOANS-1", in["rows"].([]any)...)
	dry["dry_run"] = true
	p := bank.ana.ok("POST", path, dry)
	if b := p["batch"].(map[string]any); b["state"] != "DRY_RUN" || b["rows_valid"] != 3.0 || b["rows_invalid"] != 6.0 || w.scan(`SELECT count(*)::text FROM batches`) != "0" {
		t.Fatalf("dry run %v", b)
	}
	codes := ""
	for _, r := range p["invalid"].([]any) {
		m := r.(map[string]any)
		codes += fmt.Sprintf("%v=%v ", m["row_key"], m["errors"].([]any)[0].(map[string]any)["code"])
	}
	if codes != "D=REQUIRED E=DUPLICATE_WORK A=DUPLICATE_ROW F=NO_AGREED_PRICE G=DEADLINE_UNREACHABLE H=INVALID_REFERENCE " {
		t.Fatalf("row errors %s", codes)
	}
	first := bank.ana.ok("POST", path, in)
	again := bank.ana.ok("POST", path, in)
	b := first["batch"].(map[string]any)
	if again["existing"] != true || again["batch"].(map[string]any)["id"] != b["id"] || w.scan(`SELECT count(*)::text FROM batch_rows`) != "9" {
		t.Fatalf("a repeated import made another batch: %v", again["batch"])
	}
	bank.ana.refused(409, "BATCH_KEY_REUSED", "POST", path, batch("LOANS-1", line("Z", nil)))

	// Another institution and a colleague without access learn nothing.
	rival, odd := w.institution("Rival", 1000000), w.signUp("odd")
	bank.head.join(odd, bank.space, "PRACTICE_LEAD")
	start := "/batches/" + b["id"].(string) + "/approve"
	yes := obj{"digest": b["digest"], "accept_partial": true}
	for _, x := range []*person{rival.head, odd} {
		x.stepUp()
		x.refused(404, "PORTFOLIO_NOT_FOUND", "GET", "/portfolios/"+bank.folder, nil)
		x.refused(404, "PORTFOLIO_NOT_FOUND", "GET", "/portfolios/"+bank.folder+"/rows", nil)
		x.refused(404, "PORTFOLIO_NOT_FOUND", "POST", path, in)
		x.refused(404, "BATCH_NOT_FOUND", "POST", start, yes)
	}
	bank.ana.stepUp()
	bank.ana.refused(403, "PORTFOLIO_ROLE_REQUIRED", "POST", start, yes)
	bank.ben.stepUp()
	bank.ben.refused(409, "PARTIAL_BATCH", "POST", start, obj{"digest": b["digest"]})
	bank.ben.ok("POST", start, yes)
	if n := w.scan(`SELECT committed_minor::text FROM portfolios WHERE id=$1`, bank.folder); n != "15300000" {
		t.Fatalf("committed %s", n)
	}
	w.sweep()
	w.sweep()
	rows := bank.rows("&state=ASSIGNED")
	if len(rows) != 3 || w.scan(`SELECT count(*)::text FROM mandates`) != "3" {
		t.Fatalf("assigned %v", rows)
	}
	byAnn := 0
	for _, r := range rows {
		if r["lead_id"] == ann.id.String() {
			byAnn++
		}
	}
	if byAnn != 2 { // least busy first, then the lower price, within the agreed limit
		t.Fatalf("ann has %d", byAnn)
	}

	// Ann refuses one: it goes to Bob, never back to Ann.
	var refused, kept string
	for k, r := range rows {
		if r["lead_id"] == ann.id.String() {
			if refused == "" {
				refused = k
			} else {
				kept = k
			}
		}
	}
	m := rows[refused]["mandate_id"].(string)
	bob.refused(404, "MANDATE_NOT_FOUND", "POST", "/mandates/"+m+"/refuse", obj{"reason": "Not mine"})
	ann.ok("POST", "/mandates/"+m+"/refuse", obj{"reason": "I know the borrower"})
	w.sweep()
	w.sweep()
	if r := bank.rows("")[refused]; r["state"] != "ASSIGNED" || r["lead_id"] != bob.id.String() || r["price_minor"] != 5100000.0 {
		t.Fatalf("refused row %v", r)
	}

	// Work, evidence and delivery.
	m = rows[kept]["mandate_id"].(string)
	ann.takes(m)
	w.sweep()
	i := ann.ok("POST", "/mandates/"+m+"/invoices", obj{"lines": []any{obj{"description": "Inspection", "component": "REPORT", "amount_minor": 4000000}}})["id"].(string)
	ann.ok("POST", "/invoices/"+i+"/issue", nil)
	ann.enrol()
	bank.head.refused(409, "NOTHING_TO_EXPORT", "POST", "/portfolios/"+bank.folder+"/exports", obj{"days": 30})
	ann.issue(m, "GENERAL_REPORT", "BUILDING_INSPECTION", nil)
	w.sweep()
	d := bank.ana.ok("GET", "/portfolios/"+bank.folder, nil)
	if d["delivered"] != 1.0 || d["delivered_on_time"] != 1.0 || d["overdue"] != 0.0 || len(d["providers"].([]any)) != 2 {
		t.Fatalf("dashboard %v", d)
	}

	// One statement, one approval for each charge, no payment.
	s := bank.ana.ok("POST", "/portfolios/"+bank.folder+"/statements", nil)
	if s["total_minor"] != 4000000.0 || s["lines"].([]any)[0].(map[string]any)["row_key"] != kept {
		t.Fatalf("statement %v", s)
	}
	bank.ana.refused(409, "NOTHING_TO_APPROVE", "POST", "/portfolios/"+bank.folder+"/statements", nil)
	bank.ben.stepUp()
	bank.ben.refused(409, "STATEMENT_CHANGED", "POST", "/portfolio-statements/"+s["id"].(string)+"/approve", obj{"digest": strings.Repeat("0", 64)})
	bank.ben.ok("POST", "/portfolio-statements/"+s["id"].(string)+"/approve", obj{"digest": s["digest"]})
	if x := charge(ann.ok("GET", "/invoices/"+i, nil), 0); x["state"] != "APPROVED" || pay.collected != 0 {
		t.Fatalf("charge %v, %d payments", x["state"], pay.collected)
	}
	ann.earner()
	bank.ben.stepUp()
	bank.ben.ok("POST", "/commissions/charges/"+s["lines"].([]any)[0].(map[string]any)["charge_id"].(string)+"/pay", nil)
	if pay.collected != 1 {
		t.Fatalf("%d payments", pay.collected)
	}

	// The export names only delivered work, is signed and can be revoked.
	bank.head.stepUp()
	e := bank.head.ok("POST", "/portfolios/"+bank.folder+"/exports", obj{"days": 30})
	if !strings.Contains(e["content"].(string), `"row_key":"`+kept+`"`) || strings.Contains(e["content"].(string), `"row_key":"`+refused+`"`) || e["signature"] == "" {
		t.Fatalf("export %v", e)
	}
	bank.ana.ok("GET", "/portfolio-exports/"+e["id"].(string), nil)
	rival.head.refused(404, "EXPORT_NOT_FOUND", "GET", "/portfolio-exports/"+e["id"].(string), nil)
	bank.ben.ok("POST", "/portfolio-exports/"+e["id"].(string)+"/revoke", obj{"reason": "Sent to the wrong office"})
	bank.ana.refused(409, "EXPORT_ENDED", "GET", "/portfolio-exports/"+e["id"].(string), nil)

	// A person may choose, but only within the rules.
	next := bank.ana.ok("POST", path, batch("LOANS-2", line("M", nil)))["batch"].(map[string]any)
	bank.ben.ok("POST", "/batches/"+next["id"].(string)+"/approve", obj{"digest": next["digest"]})
	row := bank.rows("&batch_id=" + next["id"].(string))["M"]["id"].(string)
	bank.ben.refused(409, "NOBODY_AVAILABLE", "POST", "/batch-rows/"+row+"/assign", obj{"agreement_id": second, "lead_id": ann.id, "reason": "She knows the area"})
	if r := bank.ben.ok("POST", "/batch-rows/"+row+"/assign", obj{"agreement_id": second, "lead_id": bob.id, "reason": "He knows the area"}); r["state"] != "ASSIGNED" {
		t.Fatalf("chosen %v", r)
	}

	// A suspended institution stops at once, also for queued rows.
	last := bank.ana.ok("POST", path, batch("LOANS-3", line("Q", nil)))["batch"].(map[string]any)
	bank.ben.ok("POST", "/batches/"+last["id"].(string)+"/approve", obj{"digest": last["digest"]})
	inst := bank.head.ok("GET", "/institution", nil)
	want(t, w.admin(ids.New(), "POST", "/professionals/institutions/"+inst["id"].(string)+"/decision", obj{"version": inst["version"], "outcome": "SUSPENDED", "reason": "The licence is under review", "decision_reference": "ADM-2"}), 200, "")
	w.sweep()
	if s := w.scan(`SELECT state FROM batch_rows WHERE row_key='Q'`); s != "QUEUED" {
		t.Fatalf("a suspended institution's row is %s", s)
	}
	bank.ana.refused(403, "INSTITUTION_NOT_APPROVED", "GET", "/portfolios/"+bank.folder, nil)
}

// PS-J52: credentials, rate, rotation, callbacks, replay and revocation.
func TestPS30ClientAPIAndWebhooks(t *testing.T) {
	r := newReceiver(t)
	w := newWorld(t, r.env)
	bank := w.institution("First", 100000000)
	ann := w.signUp("ann")
	ann.qualify("INSPECTOR", "NG")
	bank.agree(ann, ann.offer("BUILDING_INSPECTION", "NG"), 4000000, 50)
	bank.head.stepUp()
	closed := bank.head.ok("POST", "/portfolios", obj{"name": "Offices", "currency": "NGN", "budget_minor": 1000, "sla_days": 30})["id"].(string)

	n := 0
	api := func(key, method, path string, body any) domaintest.Response {
		n++
		return w.ActorWithHeaders(ids.Nil, method, "/partner/v1"+path, fmt.Sprintf("api-key-%04d", n), body, map[string]string{enterprise.Header: key})
	}
	k := bank.head.ok("POST", "/institution/api-clients", obj{"name": "Loan system", "portfolio_ids": []string{bank.folder}, "scopes": []string{"batch.submit", "portfolio.read"}, "per_minute": 12, "per_day": 1000, "days": 90})
	old := k["key"].(string)
	if raw, _ := json.Marshal(bank.head.ok("GET", "/institution/api-clients", nil)); strings.Contains(string(raw), old[37:]) || strings.Contains(string(raw), "hash") {
		t.Fatal("the secret can be read again")
	}
	hook := obj{"url": r.url(), "portfolio_ids": []string{bank.folder}, "kinds": []string{"row.assigned", "batch.finished"}}
	for _, u := range []string{"http://example.com/x", "https://127.0.0.1/x", "https://169.254.169.254/latest", "https://localhost/x", "https://10.0.0.8/x"} {
		bank.head.refused(422, "UNSAFE_ADDRESS", "POST", "/institution/webhooks", obj{"url": u, "portfolio_ids": hook["portfolio_ids"], "kinds": hook["kinds"]})
	}
	h := bank.head.ok("POST", "/institution/webhooks", hook)
	at := "/institution/webhooks/" + h["id"].(string)
	r.honest = false
	bank.head.refused(422, "CALLBACK_NOT_VERIFIED", "POST", at+"/verify", nil)
	r.honest = true
	bank.head.ok("POST", at+"/verify", nil)

	want(t, api("", "GET", "/portfolios/"+bank.folder+"/rows", nil), 401, "INVALID_CREDENTIAL")
	want(t, api(old+"x", "GET", "/portfolios/"+bank.folder+"/rows", nil), 401, "INVALID_CREDENTIAL")
	want(t, api(old, "GET", "/portfolios/"+closed+"/rows", nil), 404, "PORTFOLIO_NOT_FOUND")
	want(t, api(old, "GET", "/exports/"+ids.New().String(), nil), 403, "SCOPE_REQUIRED")
	send := batch("API-1", line("A", nil), line("B", obj{"scope": ""}))
	want(t, api(old, "POST", "/portfolios/"+closed+"/batches", send), 404, "PORTFOLIO_NOT_FOUND")
	b := api(old, "POST", "/portfolios/"+bank.folder+"/batches", send)
	want(t, b, 200, "")
	same := api(old, "POST", "/portfolios/"+bank.folder+"/batches", send).Data()
	if same["existing"] != true || same["batch_id"] != b.Data()["batch_id"] || same["rows_invalid"] != 1.0 {
		t.Fatalf("repeated %v", same)
	}
	w.sweep()
	if w.scan(`SELECT count(*)::text FROM mandates`) != "0" {
		t.Fatal("a credential started work on its own")
	}
	bank.ben.stepUp()
	bank.ben.ok("POST", "/batches/"+same["batch_id"].(string)+"/approve", obj{"digest": same["digest"], "accept_partial": true})
	w.sweep()

	// The callback fails once, comes again, is signed and can be replayed.
	r.fail = 1
	w.callbacks()
	w.callbacks()
	if r.got() != 1 {
		t.Fatalf("%d callbacks before the pause", r.got())
	}
	w.now += 2 * time.Minute
	w.callbacks()
	if r.got() != 2 || r.bodies[0] != r.bodies[1] || !signedWith(h["secret"].(string), r.seen[1], r.bodies[1]) || strings.Contains(r.bodies[1], "4000000") {
		t.Fatalf("callback %v %v", r.seen, r.bodies)
	}
	d := items(bank.head.ok("GET", at+"/deliveries", nil))[0].(map[string]any)
	if d["state"] != "DELIVERED" || d["attempts"] != 2.0 {
		t.Fatalf("delivery %v", d)
	}
	bank.head.stepUp()
	turned := bank.head.ok("POST", at+"/rotate", nil)["secret"].(string)
	bank.head.ok("POST", "/institution/webhook-deliveries/"+d["id"].(string)+"/replay", nil)
	w.callbacks()
	if r.got() != 3 || r.bodies[2] != r.bodies[1] || !signedWith(h["secret"].(string), r.seen[2], r.bodies[2]) || !signedWith(turned, r.seen[2], r.bodies[2]) || r.seen[2].Get("CF-Webhook-Id") == r.seen[1].Get("CF-Webhook-Id") {
		t.Fatal("replay is not recognisable or not signed with both secrets")
	}

	// Rotation overlaps for a day; the rate limit is per minute.
	next := bank.head.ok("POST", "/institution/api-clients/"+k["id"].(string)+"/rotate", nil)["key"].(string)
	for _, x := range []string{old, next} {
		list := api(x, "GET", "/portfolios/"+bank.folder+"/rows?state=ASSIGNED", nil)
		want(t, list, 200, "")
		if len(items(list.Data())) != 1 || strings.Contains(string(list.Raw), "lead_id") || strings.Contains(string(list.Raw), "price") {
			t.Fatalf("rows %s", list.Raw)
		}
	}
	w.now += 25 * time.Hour
	want(t, api(old, "GET", "/batches/"+same["batch_id"].(string), nil), 401, "INVALID_CREDENTIAL")
	limited := 0
	for range 14 {
		if api(next, "GET", "/batches/"+same["batch_id"].(string), nil).Status == 429 {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("no rate limit")
	}

	// Revocation stops the credential, its queue and its new batches.
	w.now += 2 * time.Minute
	for _, x := range []*person{bank.head, bank.ben, bank.ana} {
		w.session(x)
		x.use(bank.space)
	}
	later := api(next, "POST", "/portfolios/"+bank.folder+"/batches", batch("API-2", line("C", nil))).Data()
	bank.ben.stepUp()
	bank.ben.ok("POST", "/batches/"+later["batch_id"].(string)+"/approve", obj{"digest": later["digest"]})
	bank.head.ok("POST", "/institution/api-clients/"+k["id"].(string)+"/revoke", obj{"reason": "The laptop was stolen"})
	want(t, api(next, "POST", "/portfolios/"+bank.folder+"/batches", batch("API-3", line("D", nil))), 401, "INVALID_CREDENTIAL")
	w.sweep()
	if s := w.scan(`SELECT state FROM batch_rows WHERE row_key='C'`); s != "QUEUED" {
		t.Fatalf("a revoked credential's row is %s", s)
	}
	bank.ana.ok("POST", "/batches/"+later["batch_id"].(string)+"/adopt", obj{"reason": "The content was checked against our files"})
	w.sweep()
	if s := w.scan(`SELECT state FROM batch_rows WHERE row_key='C'`); s != "ASSIGNED" {
		t.Fatalf("adopted row is %s", s)
	}
	bank.head.ok("POST", at+"/revoke", obj{"reason": "Replaced"})
	w.now += 3 * time.Minute
	before := r.got()
	w.callbacks()
	if r.got() != before || w.scan(`SELECT count(*)::text FROM webhook_deliveries WHERE state='PENDING'`) != "0" {
		t.Fatal("a revoked address was called")
	}
}
