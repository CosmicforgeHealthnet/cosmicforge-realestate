package service

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (w *world) plan(boss ids.ID, more obj) map[string]any {
	w.T.Helper()
	in := obj{"code": "FIRM_PLUS", "name": "Firm Plus", "description": "More imports for a firm", "audience": "FIRM", "country": "NG", "currency": "NGN", "price_minor": 700000, "tax_note": "VAT is included", "months": 1, "trial_days": 14, "grace_days": 5, "limits": obj{"PORTFOLIO_BATCHES": 2}, "reference": "Board minute 7", "effective_on": w.day(0)}
	for k, v := range more {
		in[k] = v
	}
	r := w.admin(boss, "POST", "/professionals/commercial/plans", in)
	want(w.T, r, 201, "")
	return r.Data()
}

func (w *world) sell(boss ids.ID, p map[string]any) map[string]any {
	w.T.Helper()
	r := w.admin(boss, "POST", "/professionals/commercial/plans/"+p["id"].(string)+"/switch", obj{"version": p["version"], "enabled": true, "reference": "Board minute 8"})
	want(w.T, r, 200, "")
	return r.Data()
}

// PS-J53 and PS-J54.
func TestPS31CommercialPolicyEntitlementsAndAnalytics(t *testing.T) {
	var pay payments
	w := newWorld(t, withPayment(&pay))
	boss := ids.New()
	bank := w.institution("First", 100000000)
	ann := w.signUp("ann")
	ann.qualify("INSPECTOR", "NG")
	bank.agree(ann, ann.offer("BUILDING_INSPECTION", "NG"), 4000000, 50)
	sent := map[string]obj{}
	send := func(key string) (int, string) {
		if sent[key] == nil {
			sent[key] = batch(key, line(key, nil))
		}
		r := bank.ana.do("POST", "/portfolios/"+bank.folder+"/batches", sent[key])
		e, _ := r.Body["error"].(map[string]any)
		code, _ := e["code"].(string)
		return r.Status, code
	}

	// Nothing is limited or sold until an administrator decides it.
	if s, _ := send("FREE-1"); s != 200 {
		t.Fatalf("an unlimited feature was refused: %d", s)
	}
	p := w.plan(boss, nil)
	if n := len(items(bank.head.ok("GET", "/commercial/plans", nil))); n != 0 {
		t.Fatal("a disabled plan is on sale")
	}
	bank.head.stepUp()
	bank.head.refused(404, "PLAN_NOT_FOUND", "POST", "/subscription", obj{"plan_id": p["id"], "version": p["version"]})
	want(t, w.admin(boss, "POST", "/professionals/commercial/gates", obj{"feature": "PORTFOLIO_BATCHES", "gated": true, "free_limit": 1, "reference": "Board minute 9"}), 200, "")
	want(t, w.admin(boss, "POST", "/professionals/commercial/gates", obj{"feature": "REPORTS", "gated": true, "reference": "Board minute 9"}), 400, "")
	if s, code := send("FREE-2"); s != 409 || code != "QUOTA_REACHED" {
		t.Fatalf("limit: %d %s", s, code)
	}
	if s, _ := send("FREE-1"); s != 200 { // a repeated import is not a new use
		t.Fatalf("replay: %d", s)
	}

	p = w.sell(boss, p)
	bank.ana.stepUp()
	bank.ana.refused(403, "PERMISSION_DENIED", "POST", "/subscription", obj{"plan_id": p["id"], "version": p["version"]})
	d := bank.head.ok("POST", "/subscription", obj{"plan_id": p["id"], "version": p["version"]})
	if d["subscription"].(map[string]any)["state"] != "TRIAL" || pay.collected != 0 {
		t.Fatalf("trial %v", d)
	}
	bank.head.refused(409, "ALREADY_SUBSCRIBED", "POST", "/subscription", obj{"plan_id": p["id"], "version": p["version"]})
	if s, _ := send("PLAN-1"); s != 200 {
		t.Fatalf("the plan gives nothing: %d", s)
	}
	if s, code := send("PLAN-2"); s != 409 || code != "QUOTA_REACHED" {
		t.Fatalf("the plan's limit: %d %s", s, code)
	}

	// A bill is approved exactly, paid once and only then extends the plan.
	b := d["open_bill"].(map[string]any)
	path := "/subscription/bills/" + b["id"].(string)
	ann.stepUp()
	ann.refused(404, "BILL_NOT_FOUND", "POST", path+"/pay", obj{"digest": b["digest"]})
	bank.head.refused(409, "TERMS_CHANGED", "POST", path+"/pay", obj{"digest": strings.Repeat("0", 64)})
	x, y := bank.head.ok("POST", path+"/pay", obj{"digest": b["digest"]}), bank.head.ok("POST", path+"/pay", obj{"digest": b["digest"]})
	if x["intent_id"] != y["intent_id"] || pay.collected != 1 {
		t.Fatalf("%d collections", pay.collected)
	}
	q := pay.quotes[b["id"].(string)]
	if q["payer_type"] != "PROFESSIONAL_FIRM" || q["amount_minor"] != 700000.0 || q["components"].([]any)[0].(map[string]any)["beneficiary_authority_id"] != nil {
		t.Fatalf("quote %v", q)
	}
	if s := bank.head.ok("POST", path+"/settle", nil)["state"]; s != "COLLECTING" {
		t.Fatalf("paid before Payment said so: %v", s)
	}
	pay.decides("VERIFIED_SUCCESS")
	w.now += 3 * time.Minute
	w.sweep()
	s := bank.head.ok("GET", "/subscription", nil)["subscription"].(map[string]any)
	if s["state"] != "ACTIVE" || s["plan_id"] != p["id"] {
		t.Fatalf("paid plan %v", s)
	}
	for _, a := range pay.allocations {
		if len(a["lines"].([]any)) != 0 {
			t.Fatalf("a plan fee has a beneficiary: %v", a)
		}
	}

	// New terms reach new orders at once and existing ones after notice.
	want(t, w.admin(boss, "POST", "/professionals/commercial/plans", obj{"code": "FIRM_PLUS", "name": "Firm Plus", "description": "More imports for a firm", "audience": "FIRM", "country": "NG", "currency": "NGN", "price_minor": 900000, "tax_note": "VAT is included", "months": 1, "limits": obj{}, "reference": "Board minute 12", "effective_on": w.day(0), "moves_existing_on": w.day(5)}), 422, "NOTICE_TOO_SHORT")
	w.sell(boss, w.plan(boss, obj{"price_minor": 900000, "limits": obj{"PORTFOLIO_BATCHES": 1}}))
	w.now += 40 * 24 * time.Hour // seven days before the end the renewal is offered
	w.sweep()
	for _, k := range []*person{bank.head, bank.ana, bank.ben} {
		w.session(k)
		k.use(bank.space)
	}
	d = bank.head.ok("GET", "/subscription", nil)
	b = d["open_bill"].(map[string]any)
	if b["amount_minor"] != 700000.0 || pay.collected != 1 {
		t.Fatalf("renewal %v, %d collections", b, pay.collected)
	}

	// Cancelling stops the renewal; the paid time and every record stay.
	s = d["subscription"].(map[string]any)
	s = bank.head.ok("POST", "/subscription/cancel", obj{"version": s["version"], "reason": "Too expensive"})
	if s["state"] != "ACTIVE" || bank.head.ok("GET", "/subscription", nil)["open_bill"] != nil {
		t.Fatalf("cancelled %v", s)
	}
	w.now += 10 * 24 * time.Hour
	w.sweep()
	w.session(bank.head)
	bank.head.use(bank.space)
	w.session(bank.ana)
	bank.ana.use(bank.space)
	d = bank.head.ok("GET", "/subscription", nil)
	if d["subscription"] != nil || pay.collected != 1 {
		t.Fatalf("after the end %v", d)
	}
	if n := len(bank.rows("")); n != 2 {
		t.Fatalf("%d rows remain readable", n)
	}

	// Money that goes back ends the plan. A trial is given once.
	cur := items(bank.head.ok("GET", "/commercial/plans", nil))[0].(map[string]any)
	bank.head.stepUp()
	d = bank.head.ok("POST", "/subscription", obj{"plan_id": cur["id"], "version": cur["version"]})
	b = d["open_bill"].(map[string]any)
	if d["subscription"].(map[string]any)["state"] != "PENDING" || b["amount_minor"] != 900000.0 {
		t.Fatalf("second order %v", d)
	}
	path = "/subscription/bills/" + b["id"].(string)
	bank.head.ok("POST", path+"/pay", obj{"digest": b["digest"]})
	if s := bank.head.ok("POST", path+"/settle", nil)["state"]; s != "PAID" {
		t.Fatalf("bill %v", s)
	}
	pay.mu.Lock()
	pay.returned = 900000
	pay.mu.Unlock()
	w.now += 25 * time.Hour
	w.sweep()
	w.session(bank.head)
	bank.head.use(bank.space)
	if d = bank.head.ok("GET", "/subscription", nil); d["subscription"] != nil {
		t.Fatalf("a refunded plan goes on: %v", d)
	}

	// The commission is Payment's figure or none.
	if r := bank.head.ok("GET", "/commercial/commission?country=NG&currency=NGN", nil); r["available"] != true || r["policy"].(map[string]any)["commission_bps"] != 1000.0 {
		t.Fatalf("commission %v", r)
	}
}

func TestPS31AnalyticsKeepFirmsApart(t *testing.T) {
	w := newWorld(t)
	var all []*person
	for i := range 6 {
		p, _, _ := w.solo("ins"+itoa(i), "INSPECTOR", "BUILDING_INSPECTION")
		all = append(all, p)
	}
	me := all[0]
	o := me.ok("GET", "/analytics/outcomes", nil)
	got := map[string]map[string]any{}
	for _, f := range o["figures"].([]any) {
		m := f.(map[string]any)
		got[m["name"].(string)] = m
	}
	if got["accepted_share"]["value"] != 1.0 || got["accepted_share"]["of"] != 1.0 || got["days_to_deliver"]["value"] != nil || got["corrected_reports"]["of"] != 0.0 {
		t.Fatalf("outcomes include others or invent figures: %v", got)
	}
	ask := "/analytics/benchmarks?service=BUILDING_INSPECTION&region=NG&currency=NGN"
	me.refused(409, "SHARING_REQUIRED", "GET", ask, nil)
	agree := func(p *person, yes bool) {
		p.ok("POST", "/analytics/benchmark-consent", obj{"consent": yes, "statement": "Count my mandates without my name"})
	}
	for _, p := range all[:4] {
		agree(p, true)
	}
	if b := me.ok("GET", ask, nil); b["available"] != false || b["practices"] != 0.0 || len(b["figures"].([]any)) != 0 {
		t.Fatalf("a small group is described: %v", b)
	}
	agree(all[4], true)
	b := me.ok("GET", ask, nil)
	if b["available"] != true || b["figures"].([]any)[0].(map[string]any)["value"] != 5000000.0 {
		t.Fatalf("benchmark %v", b)
	}
	agree(all[4], false)
	if b = me.ok("GET", ask, nil); b["available"] != false {
		t.Fatal("a withdrawn consent still counts")
	}
	r := w.admin(ids.New(), "GET", "/professionals/analytics", nil)
	want(t, r, 200, "")
	if strings.Contains(string(r.Raw), me.id.String()) || r.Data()["accepted"].([]any)[0].(map[string]any)["count"] != 6.0 {
		t.Fatalf("overview %s", r.Raw)
	}
	if n := w.scan(`SELECT used::text FROM usage_totals WHERE feature='BENCHMARKS'`); n != "1" {
		t.Fatalf("%s uses for one question", n)
	}
}
