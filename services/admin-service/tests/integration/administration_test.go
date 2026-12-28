package integration

import (
	"encoding/base32"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/centraladmin"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

// asked is one request a service received from administration.
type asked struct {
	Service, Method, Path, Key string
	Body                       map[string]any
}

// services is a recording double of every service (this package only; the
// real services are driven in tests/e2e).
type services struct {
	mu     sync.Mutex
	calls  []asked
	answer func(asked) (int, any)
}

func (s *services) last(t *testing.T) asked {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.calls) == 0 {
		t.Fatal("no service was asked")
	}
	return s.calls[len(s.calls)-1]
}

func (s *services) count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.calls) }

type office struct {
	*domaintest.Kit
	clk     *clock
	double  *services
	secrets map[ids.ID][]byte
}

func newOffice(t *testing.T, central ...*centraladmin.Config) *office {
	o := &office{clk: &clock{now: time.Now().UTC()}, double: &services{}, secrets: map[ids.ID][]byte{}}
	sealer, _ := totp.NewSealer("mfa-test", []byte("0123456789abcdef0123456789abcdef"))
	o.Kit = domaintest.New(t, platform.AdminService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Now = o.clk.Now
		clients := map[platform.Service]*httpx.Client{}
		for _, name := range append(slices.Clone(catalogue.Services), platform.IndividualOwnerService, platform.BusinessOperationsService) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				a := asked{Service: string(name), Method: r.Method, Path: r.URL.Path, Key: r.Header.Get("Idempotency-Key")}
				_ = json.Unmarshal(raw, &a.Body)
				o.double.mu.Lock()
				o.double.calls = append(o.double.calls, a)
				answer := o.double.answer
				o.double.mu.Unlock()
				status, body := 200, any(map[string]any{"data": map[string]any{"ok": true}})
				if answer != nil {
					status, body = answer(a)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_ = json.NewEncoder(w).Encode(body)
			}))
			t.Cleanup(srv.Close)
			c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: string(name), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
			if err != nil {
				t.Fatal(err)
			}
			clients[name] = c
		}
		deps := usecases.Deps{Sealer: sealer, Services: clients}
		if len(central) > 0 {
			deps.Central = central[0]
		}
		return usecases.NewWith(rt, deps)
	})
	return o
}

// person is a member of staff with a second factor.
func (o *office) person(email string, roles ...string) ids.ID {
	o.T.Helper()
	id := o.Account(email)
	if len(roles) > 0 {
		if _, err := o.RT.Pool.Exec(o.T.Context(), "UPDATE domain_accounts SET roles=$2 WHERE id=$1", id, roles); err != nil {
			o.T.Fatal(err)
		}
	}
	o.enrol(id)
	return id
}

func (o *office) enrol(id ids.ID) {
	o.T.Helper()
	r := o.Actor(id, "POST", "/mfa/enrol", "", nil)
	if r.Status != 201 {
		o.T.Fatalf("enrol %d %s", r.Status, r.Raw)
	}
	o.secrets[id], _ = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(r.Data()["secret"].(string))
	if r = o.Actor(id, "POST", "/mfa/confirm", "", map[string]any{"code": o.clk.code(o.secrets[id])}); r.Status != 200 {
		o.T.Fatalf("confirm %d %s", r.Status, r.Raw)
	}
}

// do sends a command with a fresh code and expects status.
func (o *office) do(who ids.ID, method, path string, body any, status int) domaintest.Response {
	o.T.Helper()
	r := o.ActorWithHeaders(who, method, path, ids.New().String(), body, map[string]string{usecases.HeaderMFA: o.clk.code(o.secrets[who])})
	if r.Status != status {
		o.T.Fatalf("%s %s: %d, want %d: %s", method, path, r.Status, status, r.Raw)
	}
	return r
}

func (o *office) see(who ids.ID, path string, status int) domaintest.Response {
	o.T.Helper()
	r := o.Actor(who, "GET", path, "", nil)
	if r.Status != status {
		o.T.Fatalf("GET %s: %d, want %d: %s", path, r.Status, status, r.Raw)
	}
	return r
}

func filled(path string) string {
	for strings.Contains(path, "{") {
		before, rest, _ := strings.Cut(path, "{")
		name, after, _ := strings.Cut(rest, "}")
		value := ids.New().String()
		if name == "template_key" {
			value = "activity.generic_update"
		}
		path = before + value + after
	}
	return path
}

func (o *office) trail(actor ids.ID, action string) (n int) {
	o.T.Helper()
	if err := o.RT.Pool.QueryRow(o.T.Context(), "SELECT count(*) FROM audit_events WHERE actor_id=$1 AND action=$2", actor, action).Scan(&n); err != nil {
		o.T.Fatal(err)
	}
	return n
}

// Every operation works for a person who holds its permission, is refused to
// everybody else before any service is asked, and is recorded.
func TestEveryAdministrativeOperation(t *testing.T) {
	o := newOffice(t)
	all := o.person("everything@admin.test", "PLATFORM_ADMIN")
	nothing := o.person("nothing@admin.test")
	fresh := o.person("supervisor@admin.test") // SUPERVISOR by configuration

	acted, viewed := 0, 0
	for _, c := range catalogue.All {
		path := filled(c.Path)
		body := map[string]any{"reason": "Checked by the test", "reference": "case-1"}
		if c.TwoPeople {
			body = map[string]any{"reason": "Checked by the test", "operation": map[string]any{"amount_minor": 1}}
		}
		before := o.double.count()
		if c.Kind == catalogue.Read {
			o.see(nothing, path, 403)
			o.see(fresh, path, 403)
		} else {
			o.do(nothing, c.Method, path, body, 403)
			o.do(fresh, c.Method, path, body, 403)
			if r := o.Actor(all, c.Method, path, ids.New().String(), body); r.Status != 403 {
				t.Fatalf("%s without a second factor: %d %s", c.ID, r.Status, r.Raw)
			}
		}
		if o.double.count() != before {
			t.Fatalf("%s: a service was asked although the person was refused", c.ID)
		}
		switch {
		case c.Kind == catalogue.Read:
			o.see(all, path, 200)
			viewed++
		case c.TwoPeople:
			o.do(all, c.Method, path, body, 202)
			if o.double.count() != before {
				t.Fatalf("%s ran without a second person", c.ID)
			}
			continue
		default:
			o.do(all, c.Method, path, body, 200)
			acted++
		}
		a := o.double.last(t)
		if a.Service != string(c.Service) || a.Method != c.Method || strings.Contains(a.Path, "{") || c.Kind == catalogue.Act && a.Key == "" {
			t.Fatalf("%s asked %+v", c.ID, a)
		}
	}
	for _, v := range catalogue.Views {
		base := "/records/" + string(v.Service) + "/" + v.Name
		for _, path := range []string{base, base + "/summary", base + "/" + ids.New().String()} {
			o.see(nothing, path, 403)
			o.see(fresh, path, 403)
			o.see(all, path, 200)
			if a := o.double.last(t); a.Service != string(v.Service) || !strings.HasPrefix(a.Path, "/internal/v1/oversight/"+v.Name) {
				t.Fatalf("%s asked %+v", path, a)
			}
		}
		viewed += 2
	}
	for _, c := range catalogue.Own {
		if c.Kind == catalogue.Read {
			o.see(nothing, filled(c.Path), 403)
		} else {
			o.do(nothing, c.Method, filled(c.Path), map[string]any{"reason": "Not allowed at all"}, 403)
		}
	}
	if n := o.trail(all, "administration.acted"); n != acted {
		t.Fatalf("%d of %d actions are recorded", n, acted)
	}
	if n := o.trail(all, "records.viewed"); n != viewed {
		t.Fatalf("%d of %d views are recorded", n, viewed)
	}
	if n := o.trail(nothing, "administration.acted") + o.trail(nothing, "records.viewed"); n != 0 {
		t.Fatal("a refused person left a record of success", n)
	}
	o.see(all, "/records/payment-service/secrets", 404)
	o.see(all, "/records/admin-service/accounts", 404)

	// Reports and health say what is missing instead of hiding it.
	r := o.see(all, "/reports/payments", 200).Data()
	if r["complete"] != true || len(r["lists"].([]any)) < 10 {
		t.Fatalf("report %v", r)
	}
	o.see(nothing, "/reports/payments", 403)
	o.see(all, "/reports/unknown", 404)
	o.double.mu.Lock()
	o.double.answer = func(a asked) (int, any) {
		if a.Service == "payment-service" {
			return 503, map[string]any{}
		}
		return 200, map[string]any{"data": map[string]any{}}
	}
	o.double.mu.Unlock()
	if r = o.see(all, "/reports/payments", 200).Data(); r["complete"] != false {
		t.Fatalf("a missing service is hidden: %v", r)
	}
	if r = o.see(all, "/platform/health", 200).Data(); r["ready"] != false {
		t.Fatalf("health %v", r)
	}
	if items := o.see(all, "/audit-events?action=administration.acted&actor_id="+all.String(), 200).Items(); len(items) == 0 {
		t.Fatal("the history cannot be searched")
	}
}

// What the owner of a record refuses stays refused, and a retried action
// reaches it under the same key.
func TestAnActionKeepsTheOwnersAnswer(t *testing.T) {
	o := newOffice(t)
	who := o.person("fraud@admin.test", "FRAUD_ANALYST")
	path := "/companies/" + ids.New().String() + "/decisions"
	body := map[string]any{"decision": "SUSPEND", "reason": "Reported for fraud", "reference": "investigation-1"}
	o.double.answer = func(asked) (int, any) {
		return 409, map[string]any{"error": map[string]any{"code": "ALREADY_SUSPENDED", "message": "The company is suspended."}}
	}
	if r := o.do(who, "POST", path, body, 409); !strings.Contains(string(r.Raw), "ALREADY_SUSPENDED") {
		t.Fatalf("%s", r.Raw)
	}
	if o.trail(who, "administration.acted") != 0 {
		t.Fatal("a refused action is recorded as done")
	}
	o.double.answer = func(asked) (int, any) { return 503, map[string]any{} }
	key := ids.New().String()
	send := func() domaintest.Response {
		return o.ActorWithHeaders(who, "POST", path, key, body, map[string]string{usecases.HeaderMFA: o.clk.code(o.secrets[who])})
	}
	if r := send(); r.Status != 503 {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	first := o.double.last(t).Key
	o.double.answer = nil
	if r := send(); r.Status != 200 || o.double.last(t).Key != first {
		t.Fatalf("%d %s, key %s then %s", r.Status, r.Raw, first, o.double.last(t).Key)
	}
	n := o.double.count()
	if r := send(); r.Status != 200 || o.double.count() != n {
		t.Fatalf("a finished action ran again: %d %s", r.Status, r.Raw)
	}
}

// Staff: roles, single permissions, suspension, a lost factor, and the limits
// of the person who manages them.
func TestStaffAdministration(t *testing.T) {
	o := newOffice(t)
	sup := o.person("supervisor@admin.test")
	boss := o.person("boss@admin.test", "PLATFORM_ADMIN")
	agent := o.person("agent@admin.test")
	at := func(id ids.ID, rest string) string { return "/staff/" + id.String() + rest }
	why := map[string]any{"reason": "Joined the support team"}
	grant := func(roles ...string) map[string]any {
		return map[string]any{"roles": roles, "reason": "Joined the support team"}
	}

	// A supervisor keeps the power it had and gains none.
	o.do(sup, "POST", "/accounts/"+agent.String()+"/roles", grant("REVIEWER"), 200)
	o.do(sup, "POST", "/accounts/"+agent.String()+"/roles", grant("REVIEWER", "SUPPORT"), 403)
	o.do(sup, "POST", "/accounts/"+agent.String()+"/roles", grant("OWNER_OF_EVERYTHING"), 400)
	o.do(sup, "POST", "/accounts/"+sup.String()+"/roles", grant("PLATFORM_ADMIN"), 403)
	o.do(sup, "POST", "/accounts/"+boss.String()+"/roles", grant(), 403)
	o.do(sup, "POST", at(agent, "/permissions"), map[string]any{"permission": "payments.read", "effect": "ALLOW", "reason": "Covers for a colleague"}, 403)

	o.do(boss, "POST", "/accounts/"+agent.String()+"/roles", grant("SUPPORT"), 200)
	owners := "/records/property-operations-service/owners"
	money := "/records/payment-service/refunds"
	o.see(agent, owners, 200)
	o.see(agent, money, 403)

	// One permission more, for a while; one less.
	until := o.clk.Now().Add(time.Hour)
	o.do(boss, "POST", at(agent, "/permissions"), map[string]any{"permission": "payments.read", "effect": "ALLOW", "reason": "Covers for a colleague", "expires_at": until}, 200)
	o.do(boss, "POST", at(agent, "/permissions"), map[string]any{"permission": "owners.read", "effect": "DENY", "reason": "Conflict of interest"}, 200)
	o.do(boss, "POST", at(agent, "/permissions"), map[string]any{"permission": "made.up", "effect": "ALLOW", "reason": "Does not exist"}, 400)
	o.see(agent, money, 200)
	o.see(agent, owners, 403)
	o.clk.mu.Lock()
	o.clk.now = until.Add(time.Minute)
	o.clk.mu.Unlock()
	o.see(agent, money, 403)
	o.see(agent, owners, 403)
	o.do(boss, "POST", at(agent, "/permissions"), map[string]any{"permission": "owners.read", "effect": "CLEAR", "reason": "Conflict is resolved"}, 200)
	o.see(agent, owners, 200)
	if r := o.see(agent, "/permissions", 200).Data(); !slices.Contains(r["permissions"].([]any), any("owners.read")) || r["second_factor"] != true {
		t.Fatalf("own permissions %v", r)
	}
	o.see(agent, "/staff", 403)
	if r := o.see(boss, at(agent, ""), 200).Data(); len(r["permission_history"].([]any)) != 3 {
		t.Fatalf("history %v", r)
	}

	// Suspension works at once, from a supervisor too, but only somebody with
	// those permissions brings them back.
	o.do(sup, "POST", at(agent, "/suspend"), why, 200)
	o.see(agent, owners, 403)
	if r := o.Actor(agent, "GET", "/permissions", "", nil); r.Status != 403 {
		t.Fatalf("suspended staff still works: %d", r.Status)
	}
	o.do(sup, "POST", at(agent, "/suspend"), why, 409)
	o.do(sup, "POST", at(agent, "/reinstate"), why, 403)
	o.do(boss, "POST", at(agent, "/reinstate"), why, 200)
	o.see(agent, owners, 200)
	o.do(boss, "POST", at(boss, "/suspend"), why, 403)

	// A lost second factor is removed, and nothing that needs one works
	// until a new one is enrolled.
	o.do(sup, "POST", at(agent, "/second-factor/reset"), why, 403)
	o.do(boss, "POST", at(agent, "/second-factor/reset"), why, 200)
	retry := "/notifications/deliveries/" + ids.New().String() + "/retry"
	if r := o.ActorWithHeaders(agent, "POST", retry, ids.New().String(), why, map[string]string{usecases.HeaderMFA: o.clk.code(o.secrets[agent])}); r.Status != 403 || !strings.Contains(string(r.Raw), "MFA_REQUIRED") {
		t.Fatalf("%d %s", r.Status, r.Raw)
	}
	o.enrol(agent)
	o.do(agent, "POST", retry, why, 200)
	o.do(sup, "POST", at(agent, "/sign-out"), why, 200)
	o.do(boss, "POST", at(ids.New(), "/suspend"), why, 404)

	if o.trail(boss, "staff.permission_set") != 3 || o.trail(sup, "staff.status_changed") != 1 || o.trail(boss, "staff.second_factor_reset") != 1 {
		t.Fatal("changes to staff are not all recorded")
	}
	if _, err := o.RT.Pool.Exec(t.Context(), "DELETE FROM staff_permissions"); err == nil {
		t.Fatal("the history of permissions can be erased")
	}
}

// A money operation runs once, only after another person approved exactly
// what was proposed, and Payment is told who they were.
func TestMoneyNeedsASecondPerson(t *testing.T) {
	o := newOffice(t)
	one := o.person("one@admin.test", "FINANCE_OPERATOR")
	two := o.person("two@admin.test", "FINANCE_OPERATOR")
	three := o.person("three@admin.test", "FINANCE_OPERATOR")
	support := o.person("support@admin.test", "SUPPORT")
	refund := map[string]any{"line_id": ids.New().String(), "case_id": ids.New().String(), "amount_minor": 900719925474099312, "authority_ref": "case-7"}
	propose := func(path string, more map[string]any) map[string]any {
		t.Helper()
		in := map[string]any{"reason": "Agreed with the customer", "operation": refund}
		for k, v := range more {
			in[k] = v
		}
		method := "POST"
		if strings.HasSuffix(path, "/state") {
			method = "PUT"
		}
		return o.do(one, method, path, in, 202).Data()
	}
	at := func(m map[string]any, rest string) string { return "/money-operations/" + m["id"].(string) + rest }
	o.do(one, "POST", "/payments/refunds", map[string]any{"reason": "Agreed with the customer", "operation": map[string]any{"approvers": []string{"a", "b"}}}, 400)

	m := propose("/payments/refunds", nil)
	yes := map[string]any{"digest": m["digest"]}
	o.do(one, "POST", at(m, "/approve"), yes, 403)     // the proposer
	o.do(support, "POST", at(m, "/approve"), yes, 403) // no permission
	o.do(two, "POST", at(m, "/approve"), map[string]any{"digest": strings.Repeat("0", 64)}, 409)
	if o.double.count() != 0 {
		t.Fatal("Payment was asked before the approval")
	}
	// The answer is lost: the operation stays approved and is asked again
	// under the same key.
	o.double.answer = func(asked) (int, any) { return 503, map[string]any{} }
	o.do(two, "POST", at(m, "/approve"), yes, 503)
	key := o.double.last(t).Key
	o.double.answer = nil
	done := o.do(two, "POST", at(m, "/approve"), yes, 200).Data()
	a := o.double.last(t)
	if done["state"] != "DONE" || a.Key != key || a.Path != "/internal/v1/refunds" || !slices.Equal(a.Body["approvers"].([]any), []any{one.String(), two.String()}) || a.Body["amount_minor"] != 900719925474099312.0 {
		t.Fatalf("%v asked %+v", done, a)
	}
	n := o.double.count()
	o.do(three, "POST", at(m, "/approve"), yes, 409)
	o.do(three, "POST", at(m, "/reject"), map[string]any{"note": "Too late to say no"}, 409)
	if o.double.count() != n {
		t.Fatal("a finished operation ran again")
	}

	// Rejected, refused by Payment, and withdrawn authority.
	m = propose("/payments/reversals", nil)
	o.do(two, "POST", at(m, "/reject"), map[string]any{"note": "Wrong collection"}, 200)
	o.do(three, "POST", at(m, "/approve"), map[string]any{"digest": m["digest"]}, 409)
	m = propose("/payments/wallets/"+ids.New().String()+"/state", nil)
	o.double.answer = func(asked) (int, any) {
		return 422, map[string]any{"error": map[string]any{"code": "WALLET_POLICY", "message": "No."}}
	}
	if r := o.do(two, "POST", at(m, "/approve"), map[string]any{"digest": m["digest"]}, 200).Data(); r["state"] != "REFUSED" || r["result"].(map[string]any)["code"] != "WALLET_POLICY" || o.double.last(t).Method != "PUT" {
		t.Fatalf("%v", r)
	}
	o.double.answer = nil

	// Two approvers besides the one who asks.
	m = propose("/payments/cases/overrides", nil)
	if r := o.do(two, "POST", at(m, "/approve"), map[string]any{"digest": m["digest"]}, 200).Data(); r["state"] != "PROPOSED" {
		t.Fatalf("one approval was enough: %v", r)
	}
	n = o.double.count()
	o.do(two, "POST", at(m, "/approve"), map[string]any{"digest": m["digest"]}, 200) // twice the same person
	if o.double.count() != n {
		t.Fatal("one person counted twice")
	}
	o.do(three, "POST", at(m, "/approve"), map[string]any{"digest": m["digest"]}, 200)
	if a = o.double.last(t); a.Body["actor_ref"] != one.String() || !slices.Equal(a.Body["approvers"].([]any), []any{two.String(), three.String()}) {
		t.Fatalf("%+v", a)
	}

	m = propose("/payments/refunds", nil)
	if _, err := o.RT.Pool.Exec(t.Context(), "UPDATE domain_accounts SET status='SUSPENDED' WHERE id=$1", one); err != nil {
		t.Fatal(err)
	}
	if r := o.do(two, "POST", at(m, "/approve"), map[string]any{"digest": m["digest"]}, 409); !strings.Contains(string(r.Raw), "PROPOSER_NOT_AUTHORISED") {
		t.Fatalf("%s", r.Raw)
	}
	// The database keeps both rules by itself.
	if _, err := o.RT.Pool.Exec(t.Context(), "INSERT INTO money_operation_approvals(operation_id,approver_id,digest,totp_step) VALUES($1,$2,$3,1)", m["id"], one, m["digest"]); err == nil {
		t.Fatal("the database lets the proposer approve")
	}
	if _, err := o.RT.Pool.Exec(t.Context(), "UPDATE money_operations SET state='APPROVED',version=version+1 WHERE id=$1", m["id"]); err == nil {
		t.Fatal("the database lets an operation run without approval")
	}
	if o.trail(one, "money.proposed") != 5 || o.trail(two, "money.signed") != 4 {
		t.Fatal("proposals and approvals are not all recorded", o.trail(one, "money.proposed"), o.trail(two, "money.signed"))
	}
}

// An investigation gathers notes, evidence and actions and ends once.
func TestInvestigations(t *testing.T) {
	o := newOffice(t)
	who := o.person("fraud@admin.test", "FRAUD_ANALYST")
	auditor := o.person("auditor@admin.test", "COMPLIANCE_AUDITOR")
	subject := ids.New()
	in := map[string]any{"subject_service": "marketplace-service", "subject_type": "account", "subject_id": subject, "title": "Several failed cards", "severity": "HIGH", "note": "Eleven cards in one hour"}
	o.do(auditor, "POST", "/investigations", in, 403)
	bad := map[string]any{"subject_service": "nobody", "subject_type": "account", "subject_id": subject, "title": "Several failed cards", "severity": "HIGH", "note": "Eleven cards in one hour"}
	o.do(who, "POST", "/investigations", bad, 400)
	x := o.do(who, "POST", "/investigations", in, 201).Data()["investigation"].(map[string]any)
	at := "/investigations/" + x["id"].(string)
	o.do(who, "POST", at+"/entries", map[string]any{"kind": "EVIDENCE", "note": "Provider report", "evidence_ids": []ids.ID{ids.New()}}, 200)
	o.do(who, "POST", at+"/entries", map[string]any{"kind": "CONCLUDED", "note": "Not this way"}, 400)
	o.do(who, "POST", "/marketplace/accounts/"+subject.String()+"/decisions", map[string]any{"decision": "SUSPEND", "reason": "Several failed cards", "reference": "investigation:" + x["id"].(string)}, 200)
	o.do(who, "POST", at+"/entries", map[string]any{"kind": "ACTION", "note": "Account suspended"}, 200)
	if r := o.Actor(who, "POST", at+"/conclusion", ids.New().String(), map[string]any{"outcome": "CONFIRMED", "note": "Stolen cards"}); r.Status != 403 {
		t.Fatalf("concluded without a second factor: %d", r.Status)
	}
	o.do(who, "POST", at+"/conclusion", map[string]any{"outcome": "CONFIRMED", "note": "Stolen cards"}, 200)
	o.do(who, "POST", at+"/entries", map[string]any{"kind": "NOTE", "note": "One more thing"}, 409)
	if r := o.see(auditor, at, 200).Data(); len(r["entries"].([]any)) != 4 {
		t.Fatalf("%v", r)
	}
	if items := o.see(auditor, "/investigations?subject_id="+subject.String(), 200).Items(); len(items) != 1 {
		t.Fatal(items)
	}
	if _, err := o.RT.Pool.Exec(t.Context(), "UPDATE investigation_entries SET note='changed'"); err == nil {
		t.Fatal("the history can be changed")
	}
}
