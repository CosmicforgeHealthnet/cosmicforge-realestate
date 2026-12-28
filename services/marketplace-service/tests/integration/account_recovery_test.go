package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func recoveryKit(t *testing.T) *domaintest.Recovery {
	return domaintest.NewRecovery(domaintest.New(t, platform.MarketplaceService, migrations.FS, customer.New))
}

func TestAccountRecovery(t *testing.T) {
	r := recoveryKit(t)
	session := r.Session("ada@recover.test").Data()
	account := session["account_id"].(string)
	r.Complete("ada@recover.test", "ada.new@recover.test")

	if res := r.ActorSession(ids.MustParse(account), ids.MustParse(session["session_id"].(string)), "GET", "/me", "", nil); res.Status != 401 {
		t.Fatalf("an access token outlived its session: %d %s", res.Status, res.Raw)
	}
	// Every earlier session ended and only the new address signs in.
	if res := r.Actor(ids.Nil, "POST", "/auth/refresh", "", map[string]any{"refresh_token": session["refresh_token"]}); res.Status != 401 {
		t.Fatalf("an earlier session survived: %d %s", res.Status, res.Raw)
	}
	r.Actor(ids.Nil, "POST", "/auth/login", "", map[string]any{"email": "ada@recover.test"})
	before := len(r.Codes.Sent("ada@recover.test"))
	r.RT.Accounts.Drain()
	if len(r.Codes.Sent("ada@recover.test")) != before {
		t.Fatal("the replaced address still receives codes")
	}
	res := r.Actor(ids.Nil, "POST", "/auth/login", "", map[string]any{"email": "ada.new@recover.test"})
	res = r.Actor(ids.Nil, "POST", "/auth/otp/verify", "", map[string]any{"challenge_id": res.Data()["challenge_id"], "code": r.Code("ada.new@recover.test")})
	if res.Status != 200 || res.Data()["account_id"] != account {
		t.Fatalf("sign in after recovery: %d %s", res.Status, res.Raw)
	}
	for _, c := range r.Verification.Calls() {
		if strings.HasSuffix(c.Path, "/verifications") && c.Body["verification_type"] != "ACCOUNT_RECOVERY" {
			t.Fatalf("the case must not count as an identity verification: %v", c.Body)
		}
	}
	var trail int
	if err := r.RT.Pool.QueryRow(context.Background(), `SELECT count(*) FROM audit_events WHERE target_id=$1 AND action IN ('account.recovery_requested','account.recovery_approved','account.recovered')`, account).Scan(&trail); err != nil || trail != 3 {
		t.Fatalf("audit history: %d %v", trail, err)
	}
}

// An applicant cannot learn whether an account exists: every answer is the
// same until the request is declined like any other.
func TestAccountRecoveryRevealsNothing(t *testing.T) {
	r := recoveryKit(t)
	token := r.Open("nobody@recover.test", "stranger@recover.test")
	r.Submit(token)
	r.Set("VERIFIED", "READY")
	r.Sweep(0)
	r.Sweep(2 * time.Hour)
	if s := r.Status(token); s != "IN_REVIEW" {
		t.Fatalf("status %s", s)
	}
	if n := len(r.Verification.Calls()); n != 0 {
		t.Fatalf("%d calls to verification without an account", n)
	}
	r.Sweep(96 * time.Hour)
	if s := r.Status(token); s != "REFUSED" {
		t.Fatalf("status %s", s)
	}
	r.Sweep(time.Hour)
	deleted := 0
	for _, c := range r.Media.Calls() {
		if strings.HasSuffix(c.Path, "/deletion") {
			deleted++
		}
	}
	if deleted != 2 {
		t.Fatalf("%d of 2 files were deleted", deleted)
	}
}

func TestAccountRecoveryIsGuarded(t *testing.T) {
	r := recoveryKit(t)
	r.Session("bola@recover.test")
	r.Session("other@recover.test")
	refused := func(path string, body map[string]any, status int, code string) {
		t.Helper()
		if res := r.Actor(ids.Nil, "POST", path, "", body); res.Status != status || !strings.Contains(string(res.Raw), code) {
			t.Fatalf("%s: %d %s, want %d %s", path, res.Status, res.Raw, status, code)
		}
	}
	mail := func(a string) map[string]any { return map[string]any{"email": a} }
	start := map[string]any{"account": mail("bola@recover.test"), "contact": mail("x@recover.test")}
	challenge := r.Actor(ids.Nil, "POST", domainkit.RecoveryPath, "", start).Data()["challenge_id"]
	refused(domainkit.RecoveryPath, start, 429, "CODE_RECENTLY_SENT")
	r.RT.Recovery.Drain()
	code := r.Code("x@recover.test")
	bad := "000000"
	if code == bad {
		bad = "000001"
	}
	for range 5 {
		refused(domainkit.RecoveryVerifyPath, map[string]any{"challenge_id": challenge, "code": bad}, 400, "INVALID_OR_EXPIRED_CODE")
	}
	refused(domainkit.RecoveryVerifyPath, map[string]any{"challenge_id": challenge, "code": code}, 400, "INVALID_OR_EXPIRED_CODE")

	// A contact of somebody else's account cannot become this one's.
	challenge = r.Actor(ids.Nil, "POST", domainkit.RecoveryPath, "", map[string]any{"account": mail("bola@recover.test"), "contact": mail("other@recover.test")}).Data()["challenge_id"]
	r.RT.Recovery.Drain()
	refused(domainkit.RecoveryVerifyPath, map[string]any{"challenge_id": challenge, "code": r.Code("other@recover.test")}, 409, "CONTACT_IN_USE")

	forged := strings.Repeat("A", 43)
	for _, path := range []string{domainkit.RecoverySubmitPath, domainkit.RecoveryStatusPath, domainkit.RecoveryCancelPath} {
		body := map[string]any{"recovery_token": forged}
		if path == domainkit.RecoverySubmitPath {
			body["full_name"] = "Bola Person"
		}
		refused(path, body, 401, "INVALID_RECOVERY")
	}
	token := r.Open("bola@recover.test", "bola.new@recover.test")
	hand := map[string]any{"recovery_token": token, "full_name": "Bola Person"}
	refused(domainkit.RecoverySubmitPath, hand, 422, "EVIDENCE_REQUIRED")
	r.Set("MANUAL_REVIEW", "SCANNING")
	r.Evidence(token)
	refused(domainkit.RecoverySubmitPath, hand, 409, "EVIDENCE_NOT_READY")
	refused(domainkit.RecoveryUploadedPath, map[string]any{"recovery_token": token, "media_id": ids.New()}, 404, "EVIDENCE_NOT_FOUND")
	r.Set("MANUAL_REVIEW", "READY")
	r.Submit(token)
	refused(domainkit.RecoverySubmitPath, hand, 401, "INVALID_RECOVERY")

	// The person who still has the old address stops it, also after approval.
	r.Sweep(0)
	r.Set("VERIFIED", "READY")
	first := r.CancelCode("bola@recover.test")
	r.Sweep(2 * time.Minute)
	stop := r.CancelCode("bola@recover.test")
	if stop == "" || stop == first {
		t.Fatal("approval sends a new code to stop it")
	}
	refused(domainkit.RecoveryCancelPath, map[string]any{"cancel_code": first}, 401, "INVALID_RECOVERY")
	if res := r.Actor(ids.Nil, "POST", domainkit.RecoveryCancelPath, "", map[string]any{"cancel_code": strings.ToLower(stop)}); res.Status != 204 {
		t.Fatalf("cancel: %d %s", res.Status, res.Raw)
	}
	r.Sweep(domainkit.DefaultRecoveryWait + time.Hour)
	if s := r.Status(token); s != "CANCELLED" {
		t.Fatalf("a stopped recovery is %s", s)
	}
	var email string
	if err := r.RT.Pool.QueryRow(context.Background(), `SELECT email FROM domain_accounts WHERE email='bola@recover.test'`).Scan(&email); err != nil {
		t.Fatal("a stopped recovery changed the account", err)
	}
}

func TestAccountRecoveryIsRefused(t *testing.T) {
	r := recoveryKit(t)
	r.Account("chi@recover.test")
	token := r.Open("chi@recover.test", "chi.one@recover.test")
	r.Submit(token)
	r.Sweep(0)
	// A second request for the same person waits for the first decision.
	second := r.Open("chi@recover.test", "chi.two@recover.test")
	r.Submit(second)
	r.Sweep(time.Minute)
	if s := r.Status(second); s != "IN_REVIEW" {
		t.Fatalf("second: %s", s)
	}
	r.Set("REJECTED", "READY")
	r.Sweep(2 * time.Minute)
	if s := r.Status(token); s != "REFUSED" {
		t.Fatalf("a rejected check: %s", s)
	}

	// An account suspended while the approval waits is not given back.
	r2 := recoveryKit(t)
	account := r2.Account("dayo@recover.test")
	token = r2.Open("dayo@recover.test", "+2348011112222")
	r2.Submit(token)
	r2.Sweep(0)
	r2.Set("VERIFIED", "READY")
	r2.Sweep(2 * time.Minute)
	if _, err := r2.RT.Pool.Exec(context.Background(), `UPDATE domain_accounts SET status='SUSPENDED' WHERE id=$1`, account); err != nil {
		t.Fatal(err)
	}
	r2.Sweep(domainkit.DefaultRecoveryWait + time.Minute)
	if s := r2.Status(token); s != "REFUSED" {
		t.Fatalf("a suspended account: %s", s)
	}
	var phone bool
	if err := r2.RT.Pool.QueryRow(context.Background(), `SELECT phone_verified_at IS NOT NULL FROM domain_accounts WHERE id=$1`, account).Scan(&phone); err != nil || phone {
		t.Fatalf("the contact changed: %v %v", phone, err)
	}
}
