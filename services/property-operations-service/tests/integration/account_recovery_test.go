package integration

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Somebody who lost the address and the second factor gets the one identity
// back. The company, its membership and the workspaces stay as they were.
func TestAccountRecoveryKeepsTheIdentity(t *testing.T) {
	f, _ := canonicalFixture(t)
	p := &person{email: "fola@fixture.invalid", phone: "+2348030000077"}
	me := f.join(p)
	company := f.must(201, me, "POST", "/companies", map[string]any{"name": "Fola Homes"}).data["organisation_id"].(string)
	f.must(200, me, "GET", "/account", nil)
	unfinished := f.prove("/auth/login", map[string]any{"email": p.email})
	if unfinished.data["status"] != "MFA_REQUIRED" {
		t.Fatalf("no second factor: %s", unfinished.raw)
	}

	r := domaintest.NewRecoveryOf(t, f.rt.Recovery, platform.IndividualOwnerService, testkit.SigningKey(t, "OWNER-service"), &domaintest.Codes{}, func(path string, body any) domaintest.Response {
		c := f.call(nobody, "POST", path, body)
		out := domaintest.Response{Status: c.status, Raw: []byte(c.raw)}
		_ = json.Unmarshal(out.Raw, &out.Body)
		return out
	})
	r.Complete(p.email, "fola.new@fixture.invalid")

	f.must(401, me, "GET", "/account", nil)
	if n := f.count(`SELECT count(*) FROM po_business.business_sessions s JOIN po_business.business_accounts a ON a.id=s.account_id WHERE a.email='fola.new@fixture.invalid' AND s.revoked_at IS NULL`); n != 0 {
		t.Fatalf("%d company sessions survived", n)
	}
	mfa := map[string]any{"mfa_token": unfinished.data["mfa_token"], "method": "RECOVERY_CODE", "code": p.code()}
	if c := f.call(nobody, "POST", "/auth/mfa/verify", mfa); c.status < 400 {
		t.Fatalf("an unfinished sign-in ended: %s", c.raw)
	}
	had := f.inbox.count(p.email)
	f.must(202, nobody, "POST", "/auth/login", map[string]any{"email": p.email})

	// The person sets up a new second factor before anything opens.
	q := &person{email: "fola.new@fixture.invalid"}
	setup, _ := f.factor(q, f.prove("/auth/login", map[string]any{"email": q.email}))
	again := f.actorOf(f.must(200, nobody, "POST", "/auth/setup/complete", map[string]any{"setup_token": setup}))
	if again.ActorID != me.ActorID {
		t.Fatal("recovery made another identity")
	}
	if f.inbox.count(p.email) != had {
		t.Fatal("the replaced address still receives codes")
	}
	if c := f.must(200, again, "GET", "/workspaces/origins", nil); !strings.Contains(c.raw, "Fola Homes") {
		t.Fatalf("company missing: %s", c.raw)
	}
	f.must(200, again, "POST", "/auth/origin-access", map[string]any{"origin": "BUSINESS", "organisation_id": company})
	if n := f.count(`SELECT count(*) FROM po_owner.audit_events WHERE action IN ('owner.account.recovered','account.recovery_approved') AND target_id=(SELECT source_account_id FROM property_operations.account_origins WHERE account_id=$1 AND origin='OWNER')`, me.ActorID); n != 2 {
		t.Fatalf("%d audit entries", n)
	}
}

// A person whose access platform administration restricted recovers the
// contact, and the restriction stays.
func TestAccountRecoveryKeepsARestriction(t *testing.T) {
	f, _ := canonicalFixture(t)
	p := &person{email: "gozie@fixture.invalid", phone: "+2348030000078"}
	me := f.join(p)
	f.exec(`UPDATE po_owner.owner_accounts SET status='RESTRICTED',status_reason='TEST' WHERE account_id=(SELECT source_account_id FROM property_operations.account_origins WHERE account_id=$1 AND origin='OWNER')`, me.ActorID)
	r := domaintest.NewRecoveryOf(t, f.rt.Recovery, platform.IndividualOwnerService, testkit.SigningKey(t, "OWNER-service"), &domaintest.Codes{}, func(path string, body any) domaintest.Response {
		c := f.call(nobody, "POST", path, body)
		out := domaintest.Response{Status: c.status, Raw: []byte(c.raw)}
		_ = json.Unmarshal(out.Raw, &out.Body)
		return out
	})
	r.Complete(p.email, "gozie.new@fixture.invalid")
	if n := f.count(`SELECT count(*) FROM po_owner.owner_accounts WHERE account_id=(SELECT source_account_id FROM property_operations.account_origins WHERE account_id=$1 AND origin='OWNER') AND status='RESTRICTED' AND email='gozie.new@fixture.invalid' AND NOT mfa_enabled`, me.ActorID); n != 1 {
		t.Fatal("the restriction did not survive")
	}
}
