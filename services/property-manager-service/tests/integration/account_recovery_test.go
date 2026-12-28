package integration

import (
	"context"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
)

func TestManagerAccountRecovery(t *testing.T) {
	k := newKit(t)
	account := k.Account("tola@recover.test")
	if r := k.Public("POST", "/auth/otp/request", map[string]any{"email": "tola@recover.test"}, nil); r.Status != 202 {
		t.Fatalf("code %d %s", r.Status, r.Raw)
	}
	domaintest.NewRecovery(k.Kit).Complete("tola@recover.test", "tola.new@recover.test")
	var email string
	var open, live, told int
	if err := k.RT.Pool.QueryRow(context.Background(), `SELECT email,(SELECT count(*) FROM otp_challenges WHERE account_id=a.id AND consumed_at IS NULL AND superseded_at IS NULL),
 (SELECT count(*) FROM auth_sessions WHERE account_id=a.id AND revoked_at IS NULL),(SELECT count(*) FROM security_events WHERE account_id=a.id AND kind='ACCOUNT_RECOVERED')
 FROM domain_accounts a WHERE id=$1`, account).Scan(&email, &open, &live, &told); err != nil || email != "tola.new@recover.test" || open != 0 || live != 0 || told != 1 {
		t.Fatalf("%s: %d open codes, %d sessions, %d entries, %v", email, open, live, told, err)
	}
	if r := k.Actor(account, "GET", "/me", "", nil); r.Status != 401 {
		t.Fatalf("an earlier session still works: %d %s", r.Status, r.Raw)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `DELETE FROM otp_challenges`); err != nil { // as if time had passed
		t.Fatal(err)
	}
	n := k.Public("POST", "/auth/otp/request", map[string]any{"email": "tola.new@recover.test"}, nil)
	code := k.Mail.Code(t, "tola.new@recover.test", 1)
	if r := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": n.Data()["challenge_id"], "code": code}, nil); r.Status != 200 || r.Data()["account_id"] != account.String() {
		t.Fatalf("sign in after recovery: %d %s", r.Status, r.Raw)
	}
}
