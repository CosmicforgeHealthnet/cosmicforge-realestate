package service

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// payments is a recording double of Payment. It holds no money and only
// answers what a test sets; the real service is exercised in tests/e2e.
type payments struct {
	returned    int // what a locked quote got back
	mu          sync.Mutex
	rec         *domaintest.FakeBusiness
	wallets     map[string]string
	authorities map[string]map[string]any
	allocations map[string]map[string]any
	refunds     map[string]map[string]any
	payouts     map[string]map[string]any
	down        bool
	withdrawals int
	quotes      map[string]map[string]any // by quote id
	intents     map[string]string         // quote to intent
	collection  string                    // state of every collection
	collected   int                       // payment intents made
}

func withPayment(p *payments) func(*world, map[string]string) {
	return func(w *world, env map[string]string) {
		*p = payments{wallets: map[string]string{}, authorities: map[string]map[string]any{}, allocations: map[string]map[string]any{}, refunds: map[string]map[string]any{}, payouts: map[string]map[string]any{}, quotes: map[string]map[string]any{}, intents: map[string]string{}, collection: "INITIALIZED"}
		p.rec, env["PAYMENT_SERVICE_URL"] = w.NewRecorder(platform.PaymentService, p.reply)
	}
}

func (p *payments) reply(c domaintest.Call) (int, any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down {
		return 503, nil
	}
	parts := strings.Split(strings.TrimPrefix(c.Path, "/internal/v1/"), "/")
	last := parts[len(parts)-1]
	fake := func(m map[string]map[string]any) (int, any) {
		if v := m[last]; v != nil {
			return 200, v
		}
		return 404, nil
	}
	switch {
	case parts[0] == "wallets":
		k := c.Body["account_id"].(string) + c.Body["currency"].(string)
		if p.wallets[k] == "" {
			p.wallets[k] = ids.New().String()
		}
		return 200, map[string]any{"wallet_id": p.wallets[k], "identity_id": c.Body["account_id"], "role": c.Body["role"], "currency": c.Body["currency"], "state": "ACTIVE"}
	case parts[0] == "beneficiary-authorities":
		id := c.Body["authority_id"].(string)
		if old := p.authorities[id]; old != nil && old["expires_at"] != c.Body["expires_at"] {
			return 409, nil
		}
		p.authorities[id] = c.Body
		return 200, c.Body
	case parts[0] == "financial-policies":
		return 200, map[string]any{"policy_id": ids.New(), "version": "v1", "schedules": []string{"ONE_TIME"}, "owner_commission_bps": 1000}
	case parts[0] == "locked-quotes" && len(parts) == 1:
		id := c.Body["quote_id"].(string)
		if p.quotes[id] == nil {
			p.quotes[id] = c.Body
		}
		return 200, p.quotes[id]
	case parts[0] == "locked-quotes":
		q := p.quotes[parts[1]]
		if q == nil {
			return 404, nil
		}
		out := map[string]any{"quote": q, "intent_id": p.intents[parts[1]], "collection_state": p.collection, "funding_confirmed": p.collection == "VERIFIED_SUCCESS", "refunded_minor": p.returned, "allocations": []any{}}
		for _, a := range p.allocations {
			if a["quote_id"] == parts[1] {
				out["allocations"] = []any{map[string]any{"allocation_id": a["allocation_id"], "quote_id": parts[1], "version": 1}}
			}
		}
		return 200, out
	case parts[0] == "payment-intents":
		id := c.Body["locked_quote_id"].(string)
		if p.intents[id] == "" {
			p.intents[id], p.collected = ids.New().String(), p.collected+1
		}
		return 200, map[string]any{"intent_id": p.intents[id], "wallet_id": c.Body["wallet_id"], "amount_minor": c.Body["amount_minor"], "currency": c.Body["currency"], "state": "INITIALIZED", "checkout_url": "https://payment.test/checkout/" + p.intents[id]}
	case parts[0] == "allocations" && len(parts) == 1:
		for quote, intent := range p.intents {
			if intent == c.Body["intent_id"] {
				a := map[string]any{"allocation_id": ids.New().String(), "intent_id": intent, "quote_id": quote, "currency": p.quotes[quote]["currency"], "lines": []any{}}
				for _, l := range c.Body["lines"].([]any) {
					l := l.(map[string]any)
					l["line_id"], l["state"] = ids.New().String(), "PROTECTED"
					a["lines"] = append(a["lines"].([]any), l)
				}
				p.allocations[a["allocation_id"].(string)] = a
				return 200, a
			}
		}
		return 404, nil
	case parts[0] == "allocations":
		return fake(p.allocations)
	case parts[0] == "refunds":
		return fake(p.refunds)
	case parts[0] == "withdrawals" && len(parts) == 2:
		return fake(p.payouts)
	case parts[0] == "withdrawals":
		p.withdrawals++
		v := map[string]any{"payout_id": ids.New().String(), "line_id": c.Body["line_id"], "wallet_id": c.Body["wallet_id"], "amount_minor": c.Body["amount_minor"], "state": "SUBMITTED"}
		p.payouts[v["payout_id"].(string)] = v
		return 200, v
	}
	return 404, nil
}

// pays plays the payer's service after Payment confirmed the collection.
func (p *payments) pays(charge string, amount, net int64) (intent, allocation string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	intent, allocation = ids.New().String(), ids.New().String()
	p.allocations[allocation] = map[string]any{"allocation_id": allocation, "intent_id": intent, "quote_id": charge, "currency": "NGN", "lines": []any{map[string]any{"line_id": ids.New().String(), "authority_id": charge, "component_ref": "work", "kind": "BENEFICIARY", "amount_minor": net, "state": "PROTECTED"}}}
	return intent, allocation
}

func (p *payments) line(allocation string) map[string]any {
	return p.allocations[allocation]["lines"].([]any)[0].(map[string]any)
}

func (p *payments) set(allocation string, kv map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, v := range kv {
		p.line(allocation)[k] = v
	}
}

// identity gives p a verified personal identity and an earnings wallet.
func (p *person) payee(more map[string]any) map[string]any {
	p.w.T.Helper()
	m := map[string]any{"currency": "NGN"}
	for k, v := range more {
		m[k] = v
	}
	p.stepUp()
	return p.ok("POST", "/finance/payees", m)
}

func soon(w *world, days int) string { return w.RT.Now().AddDate(0, 0, days).Format(time.DateOnly) }

func charge(d map[string]any, n int) map[string]any { return d["charges"].([]any)[n].(map[string]any) }

func approve(x map[string]any, yes bool) map[string]any {
	return map[string]any{"digest": x["digest"], "approve": yes, "reason": "As agreed"}
}

// PS-J38, PS-J39 and PS-J40: agreed fees become charges; each needs its own consent,
// each is collected once, and only Payment says that money arrived.
func TestPS16FinancialLifecycleAndIsolation(t *testing.T) {
	var pay payments
	w := newWorld(t, withPayment(&pay))
	law, buyer, mandate := w.solo("fees", "LAWYER", "CONVEYANCING")
	law.stepUp()
	law.ok("POST", "/finance/taxes", map[string]any{"code": "VAT", "label": "Value added tax", "registration_number": "TIN-1234", "rate_bps": 750, "effective_on": soon(w, -30)})

	line := func(n int64) map[string]any {
		return map[string]any{"lines": []any{map[string]any{"description": "Conveyancing work", "component": "MILESTONE", "amount_minor": n}}, "tax_code": "VAT"}
	}
	law.refused(409, "NOT_AGREED", "POST", "/mandates/"+mandate+"/invoices", line(5000001))
	in := line(5000000)
	in["instalments"] = []any{map[string]any{"label": "Deposit", "amount_minor": 1000000, "due_on": soon(w, 1)}, map[string]any{"label": "Balance", "amount_minor": 3999999, "due_on": soon(w, 30)}}
	law.refused(422, "INSTALMENTS_MISMATCH", "POST", "/mandates/"+mandate+"/invoices", in)
	in["instalments"].([]any)[1].(map[string]any)["amount_minor"] = 4000000
	// A line without tax says so; the applications read the field on every line.
	delete(in, "tax_code")
	draft := law.ok("POST", "/mandates/"+mandate+"/invoices", in)
	if code, there := draft["lines"].([]any)[0].(map[string]any)["tax_code"]; !there || code != "" {
		t.Fatalf("untaxed line %v", draft["lines"])
	}
	in["tax_code"] = "VAT"
	id := draft["id"].(string)
	in["version"] = draft["version"]
	law.ok("PUT", "/invoices/"+id, in)
	buyer.refused(404, "INVOICE_NOT_FOUND", "GET", "/invoices/"+id, nil)
	d := law.ok("POST", "/invoices/"+id+"/issue", nil)
	if d["number"] != "INV-000001" || d["tax_minor"].(float64) != 348837 || d["total_minor"].(float64) != 5000000 {
		t.Fatalf("invoice %v", d)
	}
	law.refused(409, "INVOICE_ISSUED", "PUT", "/invoices/"+id, in)
	law.refused(409, "NOT_AGREED", "POST", "/mandates/"+mandate+"/invoices", line(1))

	// Another client and another professional learn nothing.
	stranger, other := w.customer(platform.MarketplaceService), w.signUp("nosy")
	stranger.refused(404, "INVOICE_NOT_FOUND", "GET", "/invoices/"+id, nil)
	other.refused(404, "INVOICE_NOT_FOUND", "GET", "/invoices/"+id, nil)
	first, second := charge(d, 0), charge(d, 1)
	path := "/charges/" + first["id"].(string)
	stranger.refused(404, "CHARGE_NOT_FOUND", "POST", path+"/answer", approve(first, true))
	stranger.refused(404, "CHARGE_NOT_FOUND", "GET", path, nil)
	if x := buyer.ok("GET", path, nil); x["digest"] != first["digest"] || x["state"] != "PROPOSED" {
		t.Fatalf("charge %v", x)
	}
	buyer.refused(409, "CHARGE_NOT_COLLECTING", "GET", path+"/collection", nil)
	buyer.refused(409, "CHARGE_NOT_APPROVED", "POST", path+"/payment-terms", nil)
	buyer.refused(409, "TERMS_CHANGED", "POST", path+"/answer", approve(second, true))
	buyer.ok("POST", path+"/answer", approve(first, true))
	buyer.refused(409, "PAYEE_NOT_READY", "POST", path+"/payment-terms", nil)

	// Personal earnings need a verified identity, not only a licence.
	if s := law.payee(nil)["state"]; s != "REGISTERED" {
		t.Fatalf("payee without identity: %v", s)
	}
	law.stepUp()
	law.ok("POST", "/finance/identity", map[string]any{"media_id": ids.New()})
	w.decide("VERIFIED", 300*24*time.Hour)
	if s := law.payee(nil)["state"]; s != "VERIFIED" {
		t.Fatalf("payee: %v", s)
	}
	pay.down = true
	buyer.refused(503, "", "POST", path+"/payment-terms", nil)
	pay.down = false
	w.now += 2 * time.Minute
	terms := buyer.ok("POST", path+"/payment-terms", nil)
	again := buyer.ok("POST", path+"/payment-terms", nil)
	if terms["charge_id"] != first["id"] || terms["amount_minor"].(float64) != 1000000 || again["expires_at"] != terms["expires_at"] || len(pay.authorities) != 1 {
		t.Fatalf("terms %v %v", terms, again)
	}
	// PS-J58: 25 retries at once still mean one authority and one charge.
	many := counts{}
	together(25, func(int) { many.add(buyer.do("POST", path+"/payment-terms", nil).Status) })
	if n := w.scan(`SELECT count(*)::text FROM charges WHERE id=$1 AND state='COLLECTING'`, first["id"]); n != "1" || many.of(200) != 25 || len(pay.authorities) != 1 {
		t.Fatalf("%s charges, %d authorities, answers %v", n, len(pay.authorities), many.m)
	}
	w.session(law)
	intent, allocation := pay.pays(first["id"].(string), 1000000, 950000)
	report := func(outcome string, alloc any) map[string]any {
		return map[string]any{"intent_id": intent, "allocation_id": alloc, "outcome": outcome}
	}
	if s := buyer.ok("POST", path+"/payment", report("UNKNOWN", nil))["state"]; s != "UNKNOWN" {
		t.Fatalf("unknown result: %v", s)
	}
	// The payer's service finds what it still has to finish; no other one does.
	open := func(u *customer) []any { return u.ok("GET", "/collections", nil)["items"].([]any) }
	if own := open(buyer); len(own) != 1 || own[0].(map[string]any)["charge_id"] != first["id"] || own[0].(map[string]any)["intent_id"] != intent || own[0].(map[string]any)["party_id"] != buyer.id.String() {
		t.Fatalf("collections %v", own)
	}
	if n := len(open(w.customer(platform.IndividualOwnerService))); n != 0 {
		t.Fatalf("%d foreign collections", n)
	}
	stranger.refused(404, "CHARGE_NOT_FOUND", "GET", path+"/collection", nil)
	if k := buyer.ok("GET", path+"/collection", nil); k["amount_minor"].(float64) != 1000000 || k["state"] != "UNKNOWN" {
		t.Fatalf("collection %v", k)
	}
	buyer.refused(422, "ALLOCATION_REQUIRED", "POST", path+"/payment", report("ALLOCATED", nil))
	_, foreign := pay.pays(second["id"].(string), 4000000, 4000000)
	buyer.refused(409, "PAYMENT_MISMATCH", "POST", path+"/payment", report("ALLOCATED", foreign))
	paid := buyer.ok("POST", path+"/payment", report("ALLOCATED", allocation))
	buyer.ok("POST", path+"/payment", report("ALLOCATED", allocation))
	if paid["state"] != "PAID" || paid["net_minor"].(float64) != 950000 || law.ok("GET", "/invoices/"+id, nil)["state"] != "PARTIALLY_PAID" {
		t.Fatalf("paid %v", paid)
	}

	if n := len(open(buyer)); n != 0 {
		t.Fatalf("%d collections after the payment", n)
	}

	// The second charge was never approved: paying the first moved nothing else.
	s := law.ok("GET", "/finance/statement", nil)["items"].([]any)[0].(map[string]any)
	if s["collected_minor"].(float64) != 1000000 || s["platform_fee_minor"].(float64) != 50000 || s["outstanding_minor"].(float64) != 4000000 {
		t.Fatalf("statement %v", s)
	}

	// Paid elsewhere: evidence, then the client's own confirmation.
	p2 := "/charges/" + second["id"].(string)
	ext := map[string]any{"amount_minor": 3999999, "currency": "NGN", "method": "BANK_TRANSFER", "reference": "TRF-77", "paid_on": soon(w, 0), "media_id": ids.New()}
	law.refused(422, "AMOUNT_MISMATCH", "POST", p2+"/external-payments", ext)
	ext["amount_minor"] = 4000000
	k := law.ok("POST", p2+"/external-payments", ext)
	law.refused(403, "CLIENT_CONFIRMS", "POST", "/external-payments/"+k["id"].(string)+"/decide", map[string]any{"version": 1, "approve": true})
	stranger.refused(404, "EXTERNAL_PAYMENT_NOT_FOUND", "POST", "/external-payments/"+k["id"].(string)+"/confirm", map[string]any{"version": 1, "approve": true})
	buyer.ok("POST", p2+"/answer", approve(second, true))
	buyer.refused(409, "EXTERNAL_PAYMENT_RECORDED", "POST", p2+"/payment-terms", nil) // no double collection
	buyer.ok("POST", "/external-payments/"+k["id"].(string)+"/confirm", map[string]any{"version": 1, "approve": true})
	if v := law.ok("GET", "/invoices/"+id, nil); v["state"] != "PAID" {
		t.Fatalf("invoice %v", v["state"])
	}
	buyer.refused(409, "CHARGE_NOT_APPROVED", "POST", p2+"/payment-terms", nil)

	// Payout: only what Payment released, and never while disputed.
	law.payee(map[string]any{"beneficiary_ref": "RCP_1", "country": "NG"})
	ask := map[string]any{"charge_id": first["id"], "amount_minor": 900000}
	law.refused(409, "NOT_RELEASED", "POST", "/payouts", ask)
	pay.set(allocation, map[string]any{"released_minor": 950000, "state": "RELEASED"})
	buyer.ok("POST", path+"/dispute", map[string]any{"open": true, "reason": "The deed has the wrong name."})
	law.refused(409, "CHARGE_DISPUTED", "POST", "/payouts", ask)
	buyer.ok("POST", path+"/dispute", map[string]any{"open": false, "reason": "It was corrected."})
	out := law.ok("POST", "/payouts", ask)
	law.refused(409, "DUPLICATE", "POST", "/payouts", ask)
	pack := w.Service(platform.AdminService, ids.Nil, "GET", "/professionals/payouts/"+out["id"].(string), "", nil).Data()
	if pack["branch_project_ref"] != "professional-charge:"+first["id"].(string) || pack["work_mandate_ref"] != mandate {
		t.Fatalf("package %v", pack)
	}
	law.refused(409, "WITHDRAWAL_APPROVAL_PENDING", "POST", "/payouts/"+out["id"].(string)+"/submit", obj{})
	approval := map[string]any{"approval_id": ids.New()}
	verdict := obj{"approval_id": approval["approval_id"], "approve": true, "reason": "The facts match Payment"}
	if n := len(w.admin(ids.New(), "GET", "/professionals/payouts", nil).Data()["items"].([]any)); n != 1 {
		t.Fatalf("%d payouts wait for approval", n)
	}
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/payouts/"+out["id"].(string)+"/approval", "ap-1", verdict), 403, "ADMIN_ACTOR_REQUIRED")
	want(t, w.admin(ids.New(), "POST", "/professionals/payouts/"+out["id"].(string)+"/approval", verdict), 200, "")
	sent := law.ok("POST", "/payouts/"+out["id"].(string)+"/submit", obj{})
	law.refused(409, "PAYOUT_NOT_READY", "POST", "/payouts/"+out["id"].(string)+"/submit", approval)
	if sent["state"] != "SUBMITTED" || pay.withdrawals != 1 {
		t.Fatalf("payout %v, %d withdrawals", sent, pay.withdrawals)
	}
	pay.payouts[sent["payout_id"].(string)]["state"] = "CONFIRMED_PAID"
	pay.set(allocation, map[string]any{"paid_minor": 900000})
	w.now += 2 * time.Hour
	w.sweep()
	w.session(law)
	if v := law.ok("GET", "/payouts", nil)["items"].([]any)[0].(map[string]any); v["state"] != "PAID" {
		t.Fatalf("payout %v", v)
	}

	// Credit and refund: the note is ours, the refund is Payment's.
	cn := law.ok("POST", "/invoices/"+id+"/credit-notes", map[string]any{"charge_id": first["id"], "amount_minor": 50000, "reason": "Search fee not used"})
	if v := law.ok("POST", "/credit-notes/"+cn["id"].(string)+"/issue", nil); v["refund_needed"] != true || v["number"] != "CN-000001" {
		t.Fatalf("credit %v", v)
	}
	refund := ids.New().String()
	pay.refunds[refund] = map[string]any{"refund_id": refund, "line_id": ids.New(), "amount_minor": 50000, "currency": "NGN", "state": "CONFIRMED_REFUNDED"}
	admin := func(st int, code string) {
		t.Helper()
		want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals"+path+"/refunds", "refund-"+ids.New().String(), map[string]any{"refund_id": refund}), st, code)
	}
	admin(409, "PAYMENT_MISMATCH")
	pay.refunds[refund]["line_id"] = pay.line(allocation)["line_id"]
	admin(200, "")
	if v := charge(law.ok("GET", "/invoices/"+id, nil), 0); v["refunded_minor"].(float64) != 50000 {
		t.Fatalf("refund %v", v)
	}
	pay.set(allocation, map[string]any{"state": "REVIEW_REQUIRED"})
	if v := buyer.ok("POST", path+"/payment", report("REVERSED", allocation)); v["state"] != "REVERSED" {
		t.Fatalf("reversal %v", v)
	}
	for _, c := range pay.rec.Calls() {
		if strings.Contains(c.Path, "payment-intents") || strings.Contains(c.Path, "locked-quotes") {
			t.Fatalf("Professional Services must not collect: %s", c.Path)
		}
	}
}

// PS-J26: one account in two firms, time to invoice, second persons,
// leave, exports, and a leaver without access.
func TestPS21FirmCRMERPAndIsolation(t *testing.T) {
	var pay payments
	w := newWorld(t, withPayment(&pay))
	lead, mate, buyer, mandate := w.firmMandate("CONVEYANCING", "LAWYER")
	firm := lead.workspace("Sound Practice Ltd")
	lead.ok("POST", "/rates", map[string]any{"rate_minor": 600000, "currency": "NGN", "effective_on": w.day(-10)})
	lead.ok("POST", "/rates", map[string]any{"account_id": mate.id, "rate_minor": 400000, "currency": "NGN", "effective_on": w.day(-5)})
	mate.refused(403, "", "POST", "/rates", map[string]any{"rate_minor": 1, "currency": "NGN", "effective_on": w.day(0)})
	time90 := map[string]any{"kind": "TIME", "mandate_id": mandate, "done_on": w.day(0), "description": "Reviewed the title", "category": "REVIEW", "minutes": 100, "billable": true, "currency": "NGN"}
	mate.refused(404, "MANDATE_NOT_FOUND", "POST", "/work-entries", time90) // not on the team
	task := map[string]any{"mandate_id": mandate, "title": "Read the title", "assignee_id": mate.id}
	lead.refused(409, "NOT_ON_MANDATE", "POST", "/tasks", task)
	mate.clearFor(w, buyer, mandate)
	lead.ok("POST", "/mandates/"+mandate+"/members", map[string]any{"account_id": mate.id, "role": "MEMBER", "discipline": "CONVEYANCING"})
	task["client_ref"] = ids.New()
	one, two := lead.ok("POST", "/tasks", task)["id"], lead.ok("POST", "/tasks", task)["id"]
	if one != two || len(items(mate.ok("GET", "/tasks", nil))) != 1 {
		t.Fatal("a task sent twice was stored twice")
	}
	e := mate.ok("POST", "/work-entries", time90)
	if e["rate_minor"].(float64) != 400000 || e["amount_minor"].(float64) != 666667 {
		t.Fatalf("priced %v", e)
	}
	eid := "/work-entries/" + e["id"].(string)
	lead.refused(409, "INVALID_STATE_TRANSITION", "POST", eid+"/decide", map[string]any{"version": 1, "approve": true})
	mate.ok("POST", eid+"/submit", nil)
	mate.refused(409, "ENTRY_FIXED", "PUT", eid, time90)
	mate.refused(403, "", "POST", eid+"/decide", map[string]any{"version": 2, "approve": true})
	lead.ok("POST", eid+"/decide", map[string]any{"version": 2, "approve": true})

	// A correction replaces an approved entry; both stay on record.
	fix := map[string]any{}
	for k, v := range time90 {
		fix[k] = v
	}
	fix["minutes"], fix["corrects_id"] = 60, e["id"]
	c := mate.ok("POST", "/work-entries", fix)["id"].(string)
	mate.ok("POST", "/work-entries/"+c+"/submit", nil)
	lead.ok("POST", "/work-entries/"+c+"/decide", map[string]any{"version": 2, "approve": true})
	if s := w.scan(`SELECT state FROM work_entries WHERE id=$1`, e["id"]); s != "CORRECTED" {
		t.Fatalf("old entry is %s", s)
	}

	// The proprietor's own expense needs another approver, and the cap holds.
	taxi := map[string]any{"kind": "EXPENSE", "mandate_id": mandate, "done_on": w.day(0), "description": "Registry search fee", "category": "SEARCH_FEES", "amount_minor": 90000, "billable": true, "currency": "NGN"}
	lead.refused(422, "RECEIPT_REQUIRED", "POST", "/work-entries", taxi)
	taxi["media_id"] = ids.New()
	x := lead.ok("POST", "/work-entries", taxi)["id"].(string)
	lead.ok("POST", "/work-entries/"+x+"/submit", nil)
	lead.refused(403, "SECOND_PERSON_REQUIRED", "POST", "/work-entries/"+x+"/decide", map[string]any{"version": 2, "approve": true})
	money, clerk := w.signUp("money"), w.signUp("clerk")
	lead.join(money, firm, "FINANCE_APPROVER")
	lead.join(clerk, firm, "FINANCE_MAKER")
	money.ok("POST", "/work-entries/"+x+"/decide", map[string]any{"version": 2, "approve": true})
	taxi["amount_minor"] = 20000
	y := lead.ok("POST", "/work-entries", taxi)["id"].(string)
	lead.ok("POST", "/work-entries/"+y+"/submit", nil)
	money.refused(409, "EXPENSE_CAP_EXCEEDED", "POST", "/work-entries/"+y+"/decide", map[string]any{"version": 2, "approve": true})

	// Approved work is invoiced once, and approval of time paid nobody.
	money.refused(403, "", "POST", "/mandates/"+mandate+"/invoices", map[string]any{"entry_ids": []any{c, x}})
	draft := clerk.ok("POST", "/mandates/"+mandate+"/invoices", map[string]any{"entry_ids": []any{c, x}, "due_days": 14})
	clerk.refused(409, "ENTRY_NOT_BILLABLE", "POST", "/mandates/"+mandate+"/invoices", map[string]any{"entry_ids": []any{c}})
	clerk.ok("POST", "/invoices/"+draft["id"].(string)+"/void", map[string]any{"reason": "Wrong due date"})
	inv := clerk.ok("POST", "/mandates/"+mandate+"/invoices", map[string]any{"entry_ids": []any{c, x}, "due_days": 14})["id"].(string)
	d := clerk.ok("POST", "/invoices/"+inv+"/issue", nil)
	if d["total_minor"].(float64) != 490000 || charge(d, 0)["state"] != "PROPOSED" {
		t.Fatalf("invoice %v", d)
	}
	mate.refused(409, "NOT_CORRECTABLE", "POST", "/work-entries", func() map[string]any { fix["corrects_id"] = c; return fix }())
	first := charge(d, 0)
	path := "/charges/" + first["id"].(string)
	buyer.ok("POST", path+"/answer", approve(first, true))

	// What is due soon is a projection, never income; a won lead counts once.
	won := lead.ok("POST", "/leads", obj{"title": "Second title search", "source": "REFERRAL"})
	stage := "/leads/" + won["id"].(string) + "/state"
	lead.refused(409, "INVALID_STATE_TRANSITION", "POST", stage, obj{"state": "WON"}) // nothing was proposed
	lead.ok("POST", stage, obj{"state": "PROPOSED"})
	lead.ok("POST", stage, obj{"state": "WON"})
	figures := func(from, to int) map[string]any {
		return lead.ok("GET", "/analytics/practice?from="+w.day(from)+"&to="+w.day(to), nil)
	}
	if v := figures(-30, 1); v["leads_opened"] != 1.0 || v["leads_won"] != 1.0 || v["money"].([]any)[0].(map[string]any)["expected_soon_minor"] != 490000.0 || v["money"].([]any)[0].(map[string]any)["collected_minor"] != 0.0 {
		t.Fatalf("projection %v", v)
	}
	mate.refused(403, "", "GET", "/analytics/practice?from="+w.day(-30)+"&to="+w.day(1), nil)
	// Age the debt day by day: each group starts the day after its limit.
	due := w.scan("SELECT due_on::text FROM charges WHERE id=$1", first["id"])
	for _, x := range []struct {
		days                 int
		late, late30, late90 float64
	}{{0, 0, 0, 0}, {1, 490000, 0, 0}, {30, 490000, 0, 0}, {31, 490000, 490000, 0}, {90, 490000, 490000, 0}, {91, 490000, 490000, 490000}} {
		w.exec("UPDATE charges SET due_on=$2::date,version=version+1 WHERE id=$1", first["id"], w.day(-x.days))
		m := figures(-30, 1)["money"].([]any)[0].(map[string]any)
		if m["overdue_minor"] != x.late || m["overdue_over_30_minor"] != x.late30 || m["overdue_over_90_minor"] != x.late90 || m["outstanding_minor"] != 490000.0 {
			t.Fatalf("debt due %d days ago: %v", x.days, m)
		}
	}
	w.exec("UPDATE charges SET due_on=$2::date,version=version+1 WHERE id=$1", first["id"], due)

	// Earnings of the firm go to the firm's wallet; payouts need two people.
	lead.payee(map[string]any{"beneficiary_ref": "RCP_9", "country": "NG"})
	buyer.ok("POST", path+"/payment-terms", nil)
	if a := pay.authorities[first["id"].(string)]; a["role"] != "PROFESSIONAL_FIRM" || strings.Contains(a["legal_party_ref"].(string), lead.id.String()) {
		t.Fatalf("authority %v", a)
	}
	intent, allocation := pay.pays(first["id"].(string), 490000, 490000)
	pay.set(allocation, map[string]any{"released_minor": 490000, "state": "RELEASED"})
	buyer.ok("POST", path+"/payment", map[string]any{"intent_id": intent, "allocation_id": allocation, "outcome": "ALLOCATED"})
	lead.stepUp()
	out := lead.ok("POST", "/payouts", map[string]any{"charge_id": first["id"], "amount_minor": 490000})
	po := "/payouts/" + out["id"].(string)
	lead.refused(403, "SECOND_PERSON_REQUIRED", "POST", po+"/decide", map[string]any{"version": 1, "approve": true})
	lead.refused(409, "PAYOUT_NOT_READY", "POST", po+"/submit", map[string]any{"approval_id": ids.New()})
	money.stepUp()
	money.ok("POST", po+"/decide", map[string]any{"version": 1, "approve": true})
	if n := w.Service(platform.AdminService, ids.Nil, "GET", "/professionals"+po, "", nil).Data()["approvers"].([]any); len(n) != 2 {
		t.Fatalf("approvers %v", n)
	}

	// Leave needs somebody else and then blocks the calendar.
	l := mate.ok("POST", "/leave", map[string]any{"kind": "ANNUAL", "starts_on": w.day(20), "ends_on": w.day(24)})
	mate.refused(409, "LEAVE_OVERLAPS", "POST", "/leave", map[string]any{"kind": "ANNUAL", "starts_on": w.day(24), "ends_on": w.day(25)})
	lead.ok("POST", "/leave/"+l["id"].(string)+"/decide", map[string]any{"version": 1, "approve": true})
	mate.refused(409, "SLOT_UNAVAILABLE", "POST", "/bookings", map[string]any{"kind": "INTERNAL", "mode": "REMOTE", "title": "Team call", "local_start": w.day(21) + "T10:00", "timezone": "Africa/Lagos", "minutes": 60})

	// Figures and the accounting export come from the same records.
	f := lead.ok("GET", "/analytics/practice?from="+w.day(-30)+"&to="+w.day(1), nil)
	m := f["money"].([]any)[0].(map[string]any)
	if m["invoiced_minor"].(float64) != 490000 || m["collected_minor"].(float64) != 490000 || len(f["people"].([]any)) != 4 {
		t.Fatalf("figures %v", f)
	}
	if m["expected_soon_minor"] != 0.0 {
		t.Fatalf("paid money is still expected: %v", m)
	}
	if m["expense_minor"] != 90000.0 || m["overhead_minor"] != 0.0 || m["margin_estimate_minor"] != 400000.0 {
		t.Fatalf("margin before overhead: %v", m)
	}
	// Rent belongs to no mandate; it lowers the margin once it is approved.
	rent := lead.ok("POST", "/work-entries", obj{"kind": "EXPENSE", "done_on": w.day(0), "description": "Office rent", "category": "RENT", "amount_minor": 150000, "currency": "NGN", "media_id": ids.New()})["id"].(string)
	lead.ok("POST", "/work-entries/"+rent+"/submit", nil)
	if m := figures(-30, 1)["money"].([]any)[0].(map[string]any); m["overhead_minor"] != 0.0 {
		t.Fatalf("an unapproved cost counts: %v", m)
	}
	money.ok("POST", "/work-entries/"+rent+"/decide", obj{"version": 2, "approve": true})
	if m := figures(-30, 1)["money"].([]any)[0].(map[string]any); m["expense_minor"] != 240000.0 || m["overhead_minor"] != 150000.0 || m["margin_estimate_minor"] != 250000.0 {
		t.Fatalf("margin after overhead: %v", m)
	}
	// Utilisation: a corrected entry counts once, and five days of leave
	// take five days off the 40 weekly hours.
	usage := func(from, to int) string {
		for _, x := range figures(from, to)["people"].([]any) {
			if x := x.(map[string]any); x["account_id"] == mate.id.String() {
				return fmt.Sprint(x["capacity_minutes"], x["worked_minutes"], x["billable_minutes"], x["open_tasks"], x["active_mandates"])
			}
		}
		return ""
	}
	if a, b := usage(-6, 0), usage(18, 24); a != "2400 60 60 1 1" || b != "686 0 0 1 1" {
		t.Fatalf("utilisation %q, during leave %q", a, b)
	}
	span := map[string]any{"from": w.day(-1), "to": w.day(1)}
	lead.refused(422, "ACCOUNT_CODE_MISSING", "POST", "/accounting/exports", span)
	lead.ok("PUT", "/accounting/codes", map[string]any{"codes": map[string]string{"FEES": "4000", "RECHARGED_EXPENSES": "4100", "SEARCH_FEES": "6100", "RENT": "6200"}})
	ex := lead.ok("POST", "/accounting/exports", span)
	if again := lead.ok("POST", "/accounting/exports", span); again["id"] != ex["id"] || len(ex["content"].([]any)) != 4 {
		t.Fatalf("export %v", ex)
	}
	lead.ok("POST", "/accounting/exports/"+ex["id"].(string)+"/result", map[string]any{"accepted": false, "detail": "Period closed"})

	// The same person's own practice and a second firm share nothing.
	mate.use(mate.workspace(""))
	if n := len(items(mate.ok("GET", "/work-entries", nil))); n != 0 {
		t.Fatalf("%d firm entries in the personal workspace", n)
	}
	mate.refused(404, "INVOICE_NOT_FOUND", "GET", "/invoices/"+inv, nil)
	mate.firm("Second Firm Ltd")
	client := map[string]any{"kind": "INDIVIDUAL", "name": "Same Person", "email": "same@client.test", "country": "NG", "consent_basis": "CLIENT_REQUEST", "consent_at": w.RT.Now()}
	a := mate.do("POST", "/clients", client)
	b := lead.do("POST", "/clients", client)
	if a.Status != b.Status || a.Status != 201 || a.Data()["id"] == b.Data()["id"] {
		t.Fatalf("clients %s %s", a.Raw, b.Raw)
	}
	lead.refused(404, "CLIENT_NOT_FOUND", "GET", "/clients/"+a.Data()["id"].(string), nil)

	// A clerk who leaves loses access at once.
	for _, v := range items(lead.ok("GET", "/firm/members", nil)) {
		if v := v.(map[string]any); v["account_id"] == clerk.id.String() {
			lead.ok("POST", "/firm/members/"+v["id"].(string)+"/remove", map[string]any{"reason": "Left the firm"})
		}
	}
	clerk.refused(403, "", "GET", "/invoices/"+inv, nil)
}

// decides plays the payer at Payment's checkout: every collection ends so.
func (p *payments) decides(state string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.collection = state
}

// earner makes p ready to receive personal earnings.
func (p *person) earner() {
	p.w.T.Helper()
	p.stepUp()
	p.ok("POST", "/finance/identity", obj{"media_id": ids.New()})
	p.w.decide("VERIFIED", 300*24*time.Hour)
	if s := p.payee(nil)["state"]; s != "VERIFIED" {
		p.w.T.Fatalf("payee: %v", s)
	}
}

// A firm that commissions another practice pays with its own wallet and only
// for the charge it approved; a lost answer never collects twice. (PS-J38, PS-J39)
func TestPS16FirmPaysAnotherPractice(t *testing.T) {
	var pay payments
	w := newWorld(t, withPayment(&pay))
	in := w.signUp("inspector")
	in.qualify("INSPECTOR", "NG")
	off := in.offer("BUILDING_INSPECTION", "NG")
	head := w.signUp("head")
	head.firm("Lagos Housing Partners")
	d := work("BUILDING_INSPECTION", "NG-LA", "DEVELOPER", obj{"offering_id": off, "requester_name": "Lagos Housing Partners", "origin_type": "PORTFOLIO", "origin_id": ids.New()})
	r := head.ok("POST", "/commissions/requests", d)["id"].(string)
	in.clear(r)
	q := in.quote(r, 5000000, nil)
	m := head.ok("POST", "/commissions/quotes/"+q["id"].(string)+"/accept", acceptance(q))
	in.stepUp()
	in.ok("POST", "/mandates/"+m["id"].(string)+"/accept", obj{"terms_digest": m["terms_digest"]})
	i := in.ok("POST", "/mandates/"+m["id"].(string)+"/invoices", obj{"lines": []any{obj{"description": "Agreed work", "component": "MILESTONE", "amount_minor": 5000000}}})["id"].(string)
	x := charge(in.ok("POST", "/invoices/"+i+"/issue", nil), 0)
	path := "/commissions/charges/" + x["id"].(string)
	head.stepUp()
	head.refused(409, "CHARGE_NOT_APPROVED", "POST", path+"/pay", nil)
	head.ok("POST", path+"/answer", approve(x, true))
	in.earner()
	head.stepUp()
	other := w.signUp("other")
	other.firm("Another firm")
	other.stepUp()
	other.refused(404, "CHARGE_NOT_FOUND", "POST", path+"/pay", nil)
	a, b := head.ok("POST", path+"/pay", nil), head.ok("POST", path+"/pay", nil)
	if a["intent_id"] != b["intent_id"] || pay.collected != 1 || a["checkout_url"] == "" {
		t.Fatalf("collection %v %v %d", a, b, pay.collected)
	}
	if v := pay.quotes[x["id"].(string)]; v["payer_type"] != "PROFESSIONAL_FIRM" || v["domain"] != "professional-services" {
		t.Fatalf("payer %v", v)
	}
	if s := head.ok("POST", path+"/settle", nil)["state"]; s != "COLLECTING" {
		t.Fatalf("paid before Payment confirmed it: %v", s)
	}
	pay.decides("VERIFIED_SUCCESS")
	w.now += 5 * time.Minute
	w.sweep() // the payer closed the app
	if v := in.ok("GET", "/invoices/"+i, nil); v["state"] != "PAID" || charge(v, 0)["net_minor"] != 4500000.0 {
		t.Fatalf("invoice %v", v)
	}
	if len(pay.allocations) != 1 || head.ok("POST", path+"/settle", nil)["state"] != "PAID" {
		t.Fatalf("%d allocations", len(pay.allocations))
	}
}
