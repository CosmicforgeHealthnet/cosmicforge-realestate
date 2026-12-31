package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func signedCharge(who, project, works ids.ID, in map[string]any, bill domainkit.ProjectPayable) domainkit.ProjectCharge {
	c := domainkit.ProjectCharge{Source: platform.DomainMarketplace, Project: project, Property: ids.New(), Grant: works, Contract: ids.New(), Sponsor: who, Actor: who, Payable: bill, ScheduleDigest: digest64("c")}
	raw, _ := json.Marshal(in)
	_ = json.Unmarshal(raw, &c)
	c.Digest = ""
	c.Approval = c.ID
	c.Digest = c.ComputeDigest()
	return c
}

func digest64(v string) (out string) {
	for range 64 {
		out += v
	}
	return out
}

// Property Operations decides about projects and proves that in its tests.
// Marketplace adds who is asked, what a payment costs, that binding steps need
// a fresh proof of the person, and that approved money is a decision of its own.
func TestMarketProjectsBindTheCustomer(t *testing.T) {
	m := newMarket(t)
	ada, ben, cyn := m.named("ada.builds@example.test"), m.named("ben.watches@example.test"), m.named("cyn.asks@example.test")
	d := newDesk(m)
	id, works := ids.New(), ids.New()
	view := func(who ids.ID) map[string]any {
		v := map[string]any{"id": id, "title": "Six flats", "state": "ACTIVE", "role": "CUSTOMER", "money": map[string]any{"currency": "NGN", "budget_minor": 1000000, "committed_minor": 500000},
			"works": []any{map[string]any{"id": works, "contract_id": ids.New(), "state": "PENDING", "version": 1, "digest": digest64("a")}}, "milestones": []any{map[string]any{"id": ids.New(), "state": "PLANNED"}, map[string]any{"id": ids.New(), "state": "REPORTED"}}}
		if who == ben {
			v["role"], v["money"] = "REPRESENTATIVE", nil
		}
		return v
	}
	bill := domainkit.ProjectPayable{Kind: domainkit.ProjectTrade, Line: ids.New(), Request: ids.New(), Reference: ids.New(), Workspace: ids.New(), Seller: ids.New(), Category: "artisan/building/masonry", Amount: 100_000, Currency: "NGN", EvidenceDigest: digest64("a")}
	var last domaintest.Call
	var charge *domainkit.ProjectCharge
	base := desk + "/projects/" + id.String()
	m.reply = func(c domaintest.Call) (int, any) {
		if c.Method == "POST" {
			last = c
		}
		contract := base + "/works/" + works.String()
		switch {
		case c.Actor != ada && c.Actor != ben:
			return 404, nil
		case c.Path == contract+"/payables":
			return 200, map[string]any{"items": []any{bill}}
		case c.Path == contract+"/charges/preview":
			return 200, map[string]any{"approval_digest": digest64("d")}
		case c.Path == contract+"/charges" && c.Method == "POST":
			x := signedCharge(ada, id, works, c.Body, bill)
			charge = &x
			return 201, x
		case c.Path == contract+"/charges":
			items := []any{}
			if charge != nil {
				items = append(items, map[string]any{"charge": charge, "authorized_at": time.Now()})
			}
			return 200, map[string]any{"items": items}
		case charge != nil && c.Path == contract+"/charges/"+charge.ID.String():
			return 200, charge
		case c.Path == base || c.Method == "POST":
			return 200, view(c.Actor)
		}
		return d.answer(c)
	}
	var paid []domaintest.Call
	rate := func(component, bearer string, bps int) map[string]any {
		return map[string]any{"component": component, "bearer": bearer, "base": "COMPONENT_GROSS", "rate": map[string]any{"bps": bps, "rounding": "HALF_UP"}}
	}
	policy := ids.New()
	m.pay = func(c domaintest.Call) (int, any) {
		paid = append(paid, c)
		switch c.Path {
		case "/internal/v1/wallets/ensure":
			return 200, map[string]any{"wallet_id": ids.New(), "domain": "marketplace", "currency": "NGN", "state": "ACTIVE", "legal_entity": "cosmicforge-ng", "identity_id": ids.New()}
		case "/internal/v1/financial-policies/resolve":
			return 200, map[string]any{"policy_id": policy, "version": "trade-1", "policy_key": c.Body["policy_key"], "currency": "NGN", "jurisdiction": "NG", "contract_type": c.Body["contract_type"], "product": c.Body["product"], "active": true, "effective_from": time.Now().Add(-time.Hour), "schedules": []string{"ONE_TIME"},
				"component_taxes": []any{rate("MILESTONE", "PAYER", 750)}, "component_fees": []any{rate("MILESTONE", "BENEFICIARY", 500)}}
		}
		return 404, nil
	}

	path := "/projects/" + id.String()
	m.get(cyn, path, 404)
	if n := len(m.get(ada, path+"/inspections", 200).Items()); n != 1 {
		t.Fatalf("%d stages to inspect", n)
	}
	if b := m.get(ada, path+"/budget", 200).Data(); b["committed_minor"].(float64) != 500000 || b["paid_minor"].(float64) != 0 {
		t.Fatalf("budget %v", b)
	}
	m.get(ben, path+"/budget", 403)
	plan := map[string]any{"title": "Six flats", "kind": "NEW_BUILD", "budget_minor": 1000000, "starts_on": "2027-01-01", "ends_on": "2027-12-01", "brief": map[string]any{"purpose": "Homes to let"}}
	m.do(ada, "POST", "/projects", plan, 201)
	if last.Path != desk+"/projects" || last.Actor != ada {
		t.Fatalf("opened %+v", last)
	}
	plan["version"] = 1
	m.do(ada, "PATCH", path+"/brief", plan, 200)
	plan["kind"] = "CASTLE"
	m.do(ada, "PATCH", path+"/brief", plan, 400)

	// Only somebody who joined a group of the customer can look after the site.
	person := map[string]any{"group_id": ids.New(), "member_id": ids.New(), "name": "Ben", "permissions": []string{"EVIDENCE"}, "days": 30}
	m.do(ada, "POST", path+"/people", person, 404)
	group := obj(m.do(ada, "POST", "/groups", map[string]any{"kind": "FAMILY", "name": "Family"}, 201).Data()["circle"])["id"].(string)
	invite := m.do(ada, "POST", "/groups/"+group+"/invitations", map[string]any{"name": "Ben", "role": "REPRESENTATIVE", "permissions": []string{"VIEW"}}, 201).Data()
	person["group_id"], person["member_id"] = group, obj(m.get(ada, "/groups/"+group, 200).Data()["members"].([]any)[1])["id"]
	m.do(ada, "POST", path+"/people", person, 400)
	m.do(ben, "POST", "/group-invitations/answer", map[string]any{"token": invite["token"], "accept": true}, 200)
	m.do(ada, "POST", path+"/people", person, 200)
	if last.Body["customer_id"] != ben.String() || last.Body["member_id"] != nil {
		t.Fatalf("invited %+v", last)
	}

	// Contracts, handovers and payments need a proof of the person.
	proven := func() ids.ID {
		var s ids.ID
		if err := m.RT.Pool.QueryRow(t.Context(), `UPDATE auth_sessions SET step_up_at=now() WHERE account_id=$1 AND id=(SELECT id FROM auth_sessions WHERE account_id=$1 AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 1) RETURNING id`, ada).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}()
	seal := map[string]any{"version": 1, "digest": digest64("a")}
	terms := m.do(ada, "POST", path+"/charges/terms", map[string]any{"works_id": works, "reference_id": bill.Reference, "phase": "INSTALLMENT", "amount_minor": 50_000}, 200).Data()
	if terms["amount_minor"].(float64) != 50_000 || terms["tax_minor"].(float64) != 3_488 || terms["fee_minor"].(float64) != 2_326 {
		t.Fatalf("terms %v", terms)
	}
	m.do(ada, "POST", path+"/charges/terms", map[string]any{"works_id": works, "reference_id": bill.Reference, "phase": "INSTALLMENT", "amount_minor": 100_001}, 400)
	before := last
	for to, body := range map[string]any{"/works/" + works.String() + "/approve": seal, "/works/" + works.String() + "/quantities": seal, "/handover": map[string]any{"works_id": works, "version": 1, "digest": digest64("a")}, "/complete": map[string]any{"version": 1, "units": []any{}}, "/charges": terms} {
		if r := m.do(ada, "POST", path+to, body, 403); !strings.Contains(string(r.Raw), "STEP_UP_REQUIRED") {
			t.Fatalf("%s: %s", to, r.Raw)
		}
	}
	if last.Path != before.Path {
		t.Fatal("an unproven decision was passed on")
	}
	ask := func(want int, to string, body any) domaintest.Response {
		t.Helper()
		r := m.ActorSession(ada, proven, "POST", path+to, ids.New().String(), body)
		if r.Status != want {
			t.Fatalf("%s returned %d %s", to, r.Status, r.Raw)
		}
		return r
	}
	ask(200, "/works/"+works.String()+"/approve", seal)
	other := map[string]any{}
	for k, v := range terms {
		other[k] = v
	}
	other["tax_minor"] = 1
	ask(409, "/charges", other)
	if r := ask(201, "/charges", terms); r.Data()["state"] != "APPROVED" {
		t.Fatalf("charge %s", r.Raw)
	}
	if last.Body["payer_wallet_id"] == nil || last.Body["mode"] != domainkit.ProjectInApp || last.Body["approval_digest"] != digest64("d") {
		t.Fatalf("approval %+v", last.Body)
	}
	for _, c := range paid {
		if c.Path != "/internal/v1/wallets/ensure" && c.Path != "/internal/v1/financial-policies/resolve" && c.Method == "POST" {
			t.Fatalf("an approval moved money: %s", c.Path)
		}
	}
	if x := m.get(ada, path+"/charges/"+charge.ID.String()+"?works_id="+works.String(), 200).Data(); x["state"] != "APPROVED" || x["payment"] != nil {
		t.Fatalf("payment %v", x)
	}
	m.pay = nil
	if b := m.get(ada, path+"/budget", 200).Data(); b["paid_minor"] != nil {
		t.Fatalf("an unknown amount is shown as %v", b["paid_minor"])
	}

	// Professionals may be hired for the customer's own project only.
	hire := map[string]any{"project_ref": id, "party_role": "BUYER"}
	if r := m.Actor(ben, "POST", "/professional-services/client/tenders", ids.New().String(), hire); r.Status != 403 {
		t.Fatalf("a representative hires: %d %s", r.Status, r.Raw)
	}
	if r := m.Actor(cyn, "POST", "/professional-services/client/tenders", ids.New().String(), hire); r.Status != 404 {
		t.Fatalf("a stranger hires: %d %s", r.Status, r.Raw)
	}
	if len(m.experts.Calls()) != 0 {
		t.Fatal("a refused claim was passed on")
	}
	if r := m.Actor(ada, "POST", "/professional-services/client/tenders", ids.New().String(), hire); r.Status != 200 || len(m.experts.Calls()) != 1 {
		t.Fatalf("the customer cannot hire: %d %s", r.Status, r.Raw)
	}
}
