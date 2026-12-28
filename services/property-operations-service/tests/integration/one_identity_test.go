package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Somebody whose only account was a company sign-in gets one identity at their
// first code, and decides about the earlier sign-in themselves.
func TestOneIdentityAdoptsAnEarlierCompanySignIn(t *testing.T) {
	f, _ := canonicalFixture(t)

	decide := func(p *person) (setup string, account ids.ID) {
		t.Helper()
		account = f.earlierCompany(p)
		earlier := p.codes
		p.codes = nil
		if n := f.count("SELECT count(*) FROM po_owner.owner_accounts WHERE email=$1", p.email); n != 0 {
			t.Fatal("identity existed already")
		}
		setup, next := f.factor(p, f.prove("/auth/login", map[string]any{"email": p.email}))
		if steps := next.data["required"].([]any); len(steps) != 1 || steps[0] != "COMPANY_IDENTITY" {
			t.Fatalf("no decision asked for: %s", next.raw)
		}
		p.codes = append(p.codes[:len(p.codes):len(p.codes)], earlier...)
		// Set-up cannot end before the person has decided.
		if r := f.must(200, nobody, "POST", "/auth/setup/complete", map[string]any{"setup_token": setup}); r.data["status"] != "SETUP_REQUIRED" {
			t.Fatalf("set-up ended without a decision: %s", r.raw)
		}
		return setup, account
	}

	bo := &person{email: "bo@company.invalid"}
	setup, account := decide(bo)
	members := f.count("SELECT count(*) FROM po_business.staff_memberships WHERE account_id=$1", account)
	start := f.must(200, nobody, "POST", "/auth/setup/company/start", map[string]any{"setup_token": setup})
	if start.data["status"] != "MFA_REQUIRED" {
		t.Fatalf("the earlier second factor was not asked for: %s", start.raw)
	}
	attach := map[string]any{"setup_token": setup, "decision": "ATTACH", "mfa_token": start.data["mfa_token"], "method": "RECOVERY_CODE", "code": "wrong-code"}
	if r := f.call(nobody, "POST", "/auth/setup/company", attach); r.status < 400 {
		t.Fatalf("attached with a wrong second factor: %s", r.raw)
	}
	f.must(400, nobody, "POST", "/auth/setup/company", map[string]any{"setup_token": setup, "decision": "SOMETHING"})
	attach["code"] = "earlier0"
	f.must(200, nobody, "POST", "/auth/setup/company", attach)
	me := f.actorOf(f.must(200, nobody, "POST", "/auth/setup/complete", map[string]any{"setup_token": setup}))
	if f.count("SELECT count(*) FROM po_business.staff_memberships WHERE account_id=$1", account) != members || members == 0 {
		t.Fatal("company memberships changed")
	}
	if n := f.count("SELECT count(*) FROM property_operations.account_origins WHERE account_id=$1 AND source_account_id=$2 AND state='LINKED'", me.ActorID, account); n != 1 {
		t.Fatal("the earlier company account is not attached")
	}
	if r := f.must(200, me, "GET", "/workspaces/origins", nil); !strings.Contains(r.raw, "Earlier Homes") {
		t.Fatalf("company missing: %s", r.raw)
	}

	// Keeping it separate leaves the company account exactly as it was, and
	// the question is not asked again.
	cy := &person{email: "cy@company.invalid"}
	setup, account = decide(cy)
	f.must(200, nobody, "POST", "/auth/setup/company", map[string]any{"setup_token": setup, "decision": "KEEP_SEPARATE"})
	other := f.actorOf(f.must(200, nobody, "POST", "/auth/setup/complete", map[string]any{"setup_token": setup}))
	if f.count("SELECT count(*) FROM po_business.business_mfa_methods WHERE account_id=$1 AND status='ACTIVE'", account) != 1 ||
		f.count("SELECT count(*) FROM property_operations.account_origins WHERE source_account_id=$1 AND state='LINKED'", account) != 0 {
		t.Fatal("a separate company account was changed")
	}
	if r := f.must(200, other, "GET", "/workspaces/origins", nil); strings.Contains(r.raw, "Earlier Homes") {
		t.Fatalf("a separate company is visible: %s", r.raw)
	}
	f.actorOf(f.signIn(cy))
}

func TestOneIdentityCreatesCompaniesAndChangesContacts(t *testing.T) {
	f, _ := canonicalFixture(t)
	dee := &person{email: "dee@fixture.invalid", phone: "+2348030000011"}
	eve := &person{email: "eve@fixture.invalid", phone: "+2348030000012"}
	me, stranger := f.join(dee), f.join(eve)

	company := func(actor serviceauth.Delegation, name string) string {
		t.Helper()
		return f.must(201, actor, "POST", "/companies", map[string]any{"name": name}).data["organisation_id"].(string)
	}
	f.must(401, nobody, "POST", "/companies", map[string]any{"name": "Nobody Ltd"})
	first, second := company(me, "Dee Homes"), company(me, "Dee Hotels")
	theirs := company(stranger, "Eve Estates")
	if n := f.count("SELECT count(*) FROM po_business.business_accounts WHERE person_id=$1", me.ActorID); n != 1 {
		t.Fatalf("%d company accounts for one person", n)
	}

	// The earlier APIs open from the same session, and only for the person's
	// own companies.
	f.must(200, me, "POST", "/auth/origin-access", map[string]any{"origin": "OWNER"})
	for _, org := range []string{first, second} {
		if r := f.must(200, me, "POST", "/auth/origin-access", map[string]any{"origin": "BUSINESS", "organisation_id": org}); r.data["access_token"] == "" {
			t.Fatalf("no access: %s", r.raw)
		}
	}
	if r := f.call(me, "POST", "/auth/origin-access", map[string]any{"origin": "BUSINESS", "organisation_id": theirs}); r.status != 403 && r.status != 404 {
		t.Fatalf("another person's company opened: %d %s", r.status, r.raw)
	}
	f.must(400, me, "POST", "/auth/origin-access", map[string]any{"origin": "BUSINESS"})

	// A phone number signs in once it is proven.
	confirm := func(kind, to string, in map[string]any) {
		t.Helper()
		had := f.inbox.count(to)
		r := f.must(202, me, "POST", "/auth/"+kind+"/start", in)
		f.must(200, me, "POST", "/auth/"+kind+"/confirm", map[string]any{"challenge_id": r.data["challenge_id"], "code": f.code(to, had)})
	}
	f.must(202, nobody, "POST", "/auth/login", map[string]any{"phone": dee.phone})
	if f.inbox.count(dee.phone) != 0 {
		t.Fatal("an unproven phone number received a sign-in code")
	}
	confirm("phone", dee.phone, map[string]any{"phone": dee.phone})
	f.actorOf(f.secondFactor(dee, f.prove("/auth/login", map[string]any{"phone": dee.phone})))

	// Changing the address needs a recent second factor, moves company notices
	// too, and ends sign-in with the old address.
	f.exec("UPDATE po_owner.auth_sessions SET authenticated_at=now()-interval '20 minutes',step_up_at=NULL,step_up_method=NULL WHERE revoked_at IS NULL")
	if r := f.must(403, me, "POST", "/auth/email/start", map[string]any{"email": "dee@new.invalid"}); r.code != "STEP_UP_REQUIRED" {
		t.Fatal(r.raw)
	}
	f.must(200, me, "POST", "/auth/step-up", map[string]any{"method": "RECOVERY_CODE", "code": dee.code()})
	old := dee.email
	dee.email = "dee@new.invalid"
	confirm("email", dee.email, map[string]any{"email": dee.email})
	if n := f.count("SELECT count(*) FROM po_business.business_accounts WHERE person_id=$1 AND email=$2", me.ActorID, dee.email); n != 1 {
		t.Fatal("company notices still go to the old address")
	}
	had := f.inbox.count(old)
	f.must(202, nobody, "POST", "/auth/login", map[string]any{"email": old})
	if f.inbox.count(old) != had {
		t.Fatal("the old address still receives sign-in codes")
	}
	f.actorOf(f.signIn(dee))

	// A code works once, and a wrong one is counted.
	had = f.inbox.count(eve.email)
	r := f.must(202, nobody, "POST", "/auth/login", map[string]any{"email": eve.email})
	code := f.code(eve.email, had)
	use := map[string]any{"challenge_id": r.data["challenge_id"], "code": code}
	f.must(200, nobody, "POST", "/auth/otp/verify", use)
	f.must(422, nobody, "POST", "/auth/otp/verify", use)
	had = f.inbox.count(eve.email)
	r = f.must(202, nobody, "POST", "/auth/login", map[string]any{"email": eve.email})
	code = f.code(eve.email, had)
	for range 10 {
		if r := f.call(nobody, "POST", "/auth/otp/verify", map[string]any{"challenge_id": r.data["challenge_id"], "code": "000000"}); r.status == 200 {
			t.Fatal("a wrong code signed in")
		}
	}
	if r := f.call(nobody, "POST", "/auth/otp/verify", map[string]any{"challenge_id": r.data["challenge_id"], "code": code}); r.status == 200 {
		t.Fatal("the code still works after too many wrong attempts")
	}
}
