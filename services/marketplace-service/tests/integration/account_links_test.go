package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func signedIn(k *domaintest.Kit, email string) domainkit.LinkActor {
	d := k.Session(email).Data()
	return domainkit.LinkActor{Account: ids.MustParse(d["account_id"].(string)), Session: ids.MustParse(d["session_id"].(string))}
}

func TestCustomerAccountLinks(t *testing.T) {
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, customer.New)
	domaintest.AccountLinks(k, signedIn(k, "ada@links.test"), "ada@links.test", domaintest.Phone("ada@links.test"))
}

// A session that began a while ago confirms the person with a code instead of
// signing in again.
func TestStepUpConfirmsAnOlderSession(t *testing.T) {
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, customer.New)
	who, email := signedIn(k, "bisi@links.test"), "bisi@links.test"
	k.RT.Links.Registry = k.RT.Media // any route will do: it is refused before
	ask := func() string {
		r := k.ActorSession(who.Account, who.Session, "POST", "/link-requests/contact-codes", "", map[string]any{"email": "else@links.test"})
		e, _ := r.Body["error"].(map[string]any)
		code, _ := e["code"].(string)
		return code
	}
	k.RT.Links.Codes = k.Codes
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE auth_sessions SET created_at=created_at-interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE sign_in_codes SET created_at=created_at-interval '1 hour',expires_at=expires_at-interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	if got := ask(); got != "STEP_UP_REQUIRED" {
		t.Fatalf("an old session: %q", got)
	}
	c := k.ActorSession(who.Account, who.Session, "POST", "/auth/step-up/challenge", "", nil)
	if c.Status != 202 {
		t.Fatalf("challenge: %d %s", c.Status, c.Raw)
	}
	body := map[string]any{"challenge_id": c.Data()["challenge_id"], "code": k.Code(email)}
	thief := signedIn(k, "thief@links.test")
	if r := k.ActorSession(thief.Account, thief.Session, "POST", "/auth/step-up", "", body); r.Status != 400 {
		t.Fatalf("another account used the code: %d", r.Status)
	}
	if c = k.ActorSession(who.Account, who.Session, "POST", "/auth/step-up", "", body); c.Status != 204 {
		t.Fatalf("step-up: %d %s", c.Status, c.Raw)
	}
	if got := ask(); got != "" {
		t.Fatalf("after the step-up: %q", got)
	}
}
