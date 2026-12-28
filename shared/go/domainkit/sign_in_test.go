package domainkit_test

import (
	"fmt"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const marketplace = "/api/v1/marketplace"

// auth posts to an account route and returns the status and data or error.
func (k *Kit) auth(path string, body map[string]any) (int, map[string]any) {
	k.t.Helper()
	status, out := k.call(ids.Nil, "", "POST", marketplace+"/auth/"+path, "", body)
	if data, ok := out["data"].(map[string]any); ok {
		return status, data
	}
	failure, _ := out["error"].(map[string]any)
	return status, failure
}

func (k *Kit) want(status, expected int, data map[string]any) map[string]any {
	k.t.Helper()
	if status != expected {
		k.t.Fatalf("got %d want %d: %v", status, expected, data)
	}
	return data
}

// later moves every earlier code request out of the cooldown and window.
func (k *Kit) later() {
	k.t.Helper()
	if _, err := k.RT.Pool.Exec(k.t.Context(), `UPDATE sign_in_codes SET created_at=created_at-interval '16 minutes'`); err != nil {
		k.t.Fatal(err)
	}
}

func (k *Kit) signUp(email, phone string) map[string]any {
	k.t.Helper()
	status, c := k.auth("register", map[string]any{"email": email, "phone": phone, "display_name": "Person"})
	k.want(status, 202, c)
	status, s := k.auth("otp/verify", map[string]any{"challenge_id": c["challenge_id"], "code": k.code(email)})
	return k.want(status, 200, s)
}

func (k *Kit) as(session map[string]any, path string, body map[string]any) (int, map[string]any) {
	k.t.Helper()
	k.session = ids.MustParse(session["session_id"].(string))
	status, out := k.call(ids.MustParse(session["account_id"].(string)), platform.DomainMarketplace, "POST", marketplace+"/auth/"+path, "", body)
	if data, ok := out["data"].(map[string]any); ok {
		return status, data
	}
	failure, _ := out["error"].(map[string]any)
	return status, failure
}

func newAccounts(t *testing.T) *Kit {
	return newKit(t, platform.MarketplaceService, func(chi.Router) {})
}

func TestRegistrationNeedsEmailPhoneAndACode(t *testing.T) {
	k := newAccounts(t)
	for name, body := range map[string]map[string]any{
		"no phone":      {"email": "a@x.test", "display_name": "Person"},
		"no email":      {"phone": "+2348012345678", "display_name": "Person"},
		"local number":  {"email": "a@x.test", "phone": "08012345678", "display_name": "Person"},
		"with password": {"email": "a@x.test", "phone": "+2348012345678", "display_name": "Person", "password": "correct horse battery"},
	} {
		if status, out := k.auth("register", body); status != 400 {
			t.Errorf("%s: %d %v", name, status, out)
		}
	}
	status, c := k.auth("register", map[string]any{"email": "a@x.test", "phone": "+2348012345678", "display_name": "Person"})
	k.want(status, 202, c)
	var n int
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM domain_accounts`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("an unconfirmed address reserved an account: %d %v", n, err)
	}
	code := k.code("a@x.test")
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM sign_in_codes c WHERE to_jsonb(c)::text LIKE '%'||$1||'%'`, "\""+code+"\"").Scan(&n); err != nil || n != 0 {
		t.Fatalf("the code is stored: %d %v", n, err)
	}
	// Twelve uses of the same code yield one session and one account.
	var wg sync.WaitGroup
	statuses := make([]int, 12)
	for i := range statuses {
		wg.Go(func() {
			statuses[i], _ = k.auth("otp/verify", map[string]any{"challenge_id": c["challenge_id"], "code": code})
		})
	}
	wg.Wait()
	good := 0
	for _, s := range statuses {
		if s == 200 {
			good++
		} else if s != 400 {
			t.Fatalf("unexpected %d", s)
		}
	}
	var sessions int
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM domain_accounts WHERE email_verified_at IS NOT NULL AND phone='+2348012345678' AND phone_verified_at IS NULL),(SELECT count(*) FROM auth_sessions)`).Scan(&n, &sessions); err != nil || good != 1 || n != 1 || sessions != 1 {
		t.Fatalf("good %d accounts %d sessions %d %v", good, n, sessions, err)
	}
}

func TestSignInAnswersAlikeForEveryAddress(t *testing.T) {
	k := newAccounts(t)
	k.signUp("known@x.test", "+2348011111111")
	gone := k.signUp("suspended@x.test", "+2348022222222")
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE domain_accounts SET status='SUSPENDED' WHERE id=$1`, gone["account_id"]); err != nil {
		t.Fatal(err)
	}
	k.later()
	before := len(k.mail("suspended@x.test"))
	shape := ""
	for _, body := range []map[string]any{{"email": "known@x.test"}, {"email": "unknown@x.test"}, {"email": "suspended@x.test"}} {
		status, c := k.auth("login", body)
		k.want(status, 202, c)
		keys := fmt.Sprint(len(c), c["channel"], c["resend_after_seconds"])
		if shape == "" {
			shape = keys
		}
		if keys != shape {
			t.Fatalf("%v answers differently: %s %s", body, keys, shape)
		}
		// Registering again right away is answered alike too.
		if status, c = k.auth("register", map[string]any{"email": body["email"], "phone": "+2348033333333", "display_name": "Person"}); status != 429 {
			t.Fatalf("%v register after login %d %v", body, status, c)
		}
	}
	if len(k.mail("unknown@x.test")) != 0 || len(k.mail("suspended@x.test")) != before {
		t.Fatal("a code was sent for an unknown or suspended account")
	}
	k.later()
	// Registering a known address signs in to the account it has.
	status, c := k.auth("register", map[string]any{"email": "known@x.test", "phone": "+2348099999999", "display_name": "Somebody Else"})
	k.want(status, 202, c)
	status, s := k.auth("otp/verify", map[string]any{"challenge_id": c["challenge_id"], "code": k.code("known@x.test")})
	k.want(status, 200, s)
	var name, phone string
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT display_name,phone FROM domain_accounts WHERE id=$1`, s["account_id"]).Scan(&name, &phone); err != nil || name != "Person" || phone != "+2348011111111" {
		t.Fatalf("registration changed an existing account: %s %s %v", name, phone, err)
	}
}

func TestPhoneSignsInOnlyOnceConfirmed(t *testing.T) {
	k := newAccounts(t)
	const phone = "+2348044444444"
	me := k.signUp("phone@x.test", phone)
	status, c := k.auth("login", map[string]any{"phone": phone})
	k.want(status, 202, c)
	if len(k.mail(phone)) != 0 {
		t.Fatal("a typed number was used before it was confirmed")
	}
	k.later()
	status, c = k.as(me, "contact", map[string]any{"phone": phone})
	k.want(status, 202, c)
	proof := map[string]any{"challenge_id": c["challenge_id"], "code": k.code(phone)}
	if sent := k.mail(phone); sent[0].Channel != "SMS" {
		t.Fatalf("channel %s", sent[0].Channel)
	}
	// A contact code is not a sign-in code, and only its own session uses it.
	if status, _ = k.auth("otp/verify", proof); status != 400 {
		t.Fatalf("contact code signed in: %d", status)
	}
	other := k.signUp("other@x.test", phone)
	if status, _ = k.as(other, "contact/verify", proof); status != 400 {
		t.Fatalf("foreign session confirmed the number: %d", status)
	}
	status, out := k.as(me, "contact/verify", proof)
	k.want(status, 204, out)
	if alert := k.mail("phone@x.test"); alert[len(alert)-1].Template != "account.security_alert" {
		t.Fatal("the owner was not told")
	}
	k.later()
	status, c = k.auth("login", map[string]any{"phone": phone})
	k.want(status, 202, c)
	status, s := k.auth("otp/verify", map[string]any{"challenge_id": c["challenge_id"], "code": k.code(phone)})
	if k.want(status, 200, s); s["account_id"] != me["account_id"] {
		t.Fatal("the number signed in to another account")
	}
	// A number confirmed elsewhere cannot be taken, and the answer hides it.
	k.later()
	sent := len(k.mail(phone))
	status, c = k.as(other, "contact", map[string]any{"phone": phone})
	k.want(status, 202, c)
	if len(k.mail(phone)) != sent {
		t.Fatal("a taken number received a code")
	}
}

func TestCodesAreLimitedAndExpire(t *testing.T) {
	k := newAccounts(t)
	const email = "limits@x.test"
	me := k.signUp(email, "+2348055555555")
	k.later()
	login := func() (int, map[string]any) { return k.auth("login", map[string]any{"email": email}) }
	status, first := login()
	k.want(status, 202, first)
	if status, again := login(); status != 202 || again["challenge_id"] != first["challenge_id"] {
		t.Fatalf("a repeated request replaced the code on its way: %d %v", status, again)
	}
	code := k.code(email)
	for range 5 {
		if status, _ = k.auth("otp/verify", map[string]any{"challenge_id": first["challenge_id"], "code": "wrong!"}); status != 400 {
			t.Fatalf("wrong code %d", status)
		}
	}
	if status, _ = k.auth("otp/verify", map[string]any{"challenge_id": first["challenge_id"], "code": code}); status != 400 {
		t.Fatalf("a locked code worked: %d", status)
	}
	age := func(interval string) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE sign_in_codes SET created_at=created_at-$1::interval,expires_at=expires_at-$1::interval WHERE created_at>now()-interval '15 minutes'`, interval); err != nil {
			t.Fatal(err)
		}
	}
	age("2 minutes")
	status, second := login()
	k.want(status, 202, second)
	age("61 seconds")
	status, third := login()
	k.want(status, 202, third)
	if status, _ = k.auth("otp/verify", map[string]any{"challenge_id": second["challenge_id"], "code": k.mail(email)[2].Variables["code"]}); status != 400 {
		t.Fatalf("a replaced code worked: %d", status)
	}
	sent := len(k.mail(email))
	age("61 seconds")
	if status, _ = login(); status != 202 || len(k.mail(email)) != sent {
		t.Fatalf("a fourth message inside the window: %d", status)
	}
	age("9 minutes")
	if status, _ = k.auth("otp/verify", map[string]any{"challenge_id": third["challenge_id"], "code": k.code(email)}); status != 400 {
		t.Fatalf("an expired code worked: %d", status)
	}
	// One session cannot make the platform write to many numbers.
	for i := range 4 {
		want := 202
		if i == 3 {
			want = 429
		}
		if status, out := k.as(me, "contact", map[string]any{"phone": fmt.Sprintf("+23480666666%02d", i)}); status != want {
			t.Fatalf("number %d: %d %v", i, status, out)
		}
	}
	// Changing contact details needs a sign-in from moments ago.
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE auth_sessions SET created_at=now()-interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	k.later()
	if status, out := k.as(me, "contact", map[string]any{"email": "new@x.test"}); status != 403 || out["code"] != "RECENT_SIGN_IN_REQUIRED" {
		t.Fatalf("old session %d %v", status, out)
	}
}

func TestEmailChangeEndsOtherSessions(t *testing.T) {
	k := newAccounts(t)
	me := k.signUp("old@x.test", "+2348077777777")
	k.later()
	status, c := k.auth("login", map[string]any{"email": "old@x.test"})
	k.want(status, 202, c)
	status, elsewhere := k.auth("otp/verify", map[string]any{"challenge_id": c["challenge_id"], "code": k.code("old@x.test")})
	k.want(status, 200, elsewhere)
	status, c = k.as(me, "contact", map[string]any{"email": "new@x.test"})
	k.want(status, 202, c)
	status, out := k.as(me, "contact/verify", map[string]any{"challenge_id": c["challenge_id"], "code": k.code("new@x.test")})
	k.want(status, 204, out)
	if status, _ = k.auth("refresh", map[string]any{"refresh_token": elsewhere["refresh_token"]}); status != 401 {
		t.Fatalf("another session survived: %d", status)
	}
	if status, _ = k.auth("refresh", map[string]any{"refresh_token": me["refresh_token"]}); status != 200 {
		t.Fatalf("the own session ended: %d", status)
	}
	alert := k.mail("old@x.test")
	if alert[len(alert)-1].Template != "account.security_alert" {
		t.Fatal("the previous address was not told")
	}
	k.later()
	if status, _ = k.auth("login", map[string]any{"email": "old@x.test"}); status != 202 || len(k.mail("old@x.test")) != len(alert) {
		t.Fatalf("the previous address still signs in: %d", status)
	}
}

func TestSignInIsUnavailableWithoutDelivery(t *testing.T) {
	k := newAccounts(t)
	k.RT.Accounts.Codes = nil
	if status, out := k.auth("login", map[string]any{"email": "a@x.test"}); status != 503 {
		t.Fatalf("%d %v", status, out)
	}
}
