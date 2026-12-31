package integration

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func errCode(r domaintest.Response) string {
	e, _ := r.Body["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

func (k *kit) scalar(q string, args ...any) any {
	k.T.Helper()
	var v any
	if err := k.RT.Pool.QueryRow(context.Background(), q, args...).Scan(&v); err != nil {
		k.T.Fatalf("%s: %v", q, err)
	}
	return v
}

func (k *kit) as(token string, account ids.ID, method, path string, body any) domaintest.Response {
	k.T.Helper()
	return k.Kit.ActorWithHeaders(account, method, path, "", body, map[string]string{"Authorization": "Bearer " + token})
}

func tokenOf(t map[string]any) (ids.ID, string) {
	id, _ := ids.Parse(t["account_id"].(string))
	return id, t["access_token"].(string)
}

// TestPasswordlessRegistrationAndEnumerationSafety covers PM-01 registration
// (S04-01..S04-03): account types, activation by code, account.registered,
// and identical responses for registered, unknown and new addresses.
func TestPasswordlessRegistrationAndEnumerationSafety(t *testing.T) {
	k := newKit(t)
	if r := k.Public("POST", "/auth/register", map[string]any{"email": "staff@pm.test", "phone": "+2348030000100", "display_name": "Staff", "account_type": "STAFF"}, nil); r.Status != 400 {
		t.Fatalf("self-registered STAFF must be refused: %d", r.Status)
	}
	if r := k.Public("POST", "/auth/register", map[string]any{"email": "x@pm.test", "phone": "+2348030000101", "display_name": "X", "account_type": "ADMIN"}, nil); r.Status != 400 {
		t.Fatalf("unknown account type: %d", r.Status)
	}
	if r := k.Public("POST", "/auth/login", map[string]any{"email": "a@pm.test", "password": "correct horse battery"}, nil); r.Status != 404 && r.Status != 405 {
		t.Fatalf("password login must not exist: %d", r.Status)
	}

	if r := k.Public("POST", "/auth/register", map[string]any{"email": "a@pm.test", "display_name": "No phone", "account_type": "INDEPENDENT_MANAGER"}, nil); r.Status != 400 {
		t.Fatalf("registration without a phone number: %d", r.Status)
	}

	tok := k.SignUp("Ada@PM.test", identity.TypeCompanyRep)
	id, access := tokenOf(tok)
	me := k.as(access, id, "GET", "/me", nil).Data()
	if me["email"] != "ada@pm.test" || me["status"] != "ACTIVE" || me["account_type"] != "COMPANY_REPRESENTATIVE" || me["onboarding_state"] != "CONTACT_VERIFIED" || me["email_verified_at"] == nil {
		t.Fatalf("me %v", me)
	}
	if roles := me["roles"].([]any); len(roles) != 1 || roles[0] != identity.Role {
		t.Fatalf("roles %v: no privileged role may be self-granted", roles)
	}
	if n := k.scalar(`SELECT count(*) FROM outbox_events WHERE event_type='property_manager.account.registered.v1' AND payload->>'account_type'='COMPANY_REPRESENTATIVE'`); n.(int64) != 1 {
		t.Fatalf("account.registered events %v", n)
	}
	if n := k.scalar(`SELECT count(*) FROM information_schema.columns WHERE column_name='password_hash'`); n.(int64) != 0 {
		t.Fatal("passwordless accounts must not store a password hash")
	}

	// Registered, unknown and fresh addresses look identical to the caller.
	sent := len(k.Mail.Messages("ada@pm.test", ""))
	shape := func(r domaintest.Response) string {
		d := r.Data()
		return strings.Join([]string{d["destination_hint"].(string)[:1], strings.Split(d["destination_hint"].(string), "@")[1]}, "|")
	}
	again := k.Public("POST", "/auth/register", map[string]any{"email": "ada@pm.test", "phone": "+2348030000102", "display_name": "Imposter", "account_type": "INDEPENDENT_MANAGER"}, nil)
	unknown := k.Public("POST", "/auth/otp/request", map[string]any{"email": "nobody@pm.test"}, nil)
	if again.Status != 202 || unknown.Status != 202 || shape(again) != "a|pm.test" || shape(unknown) != "n|pm.test" {
		t.Fatalf("decoys: %d %s / %d %s", again.Status, again.Raw, unknown.Status, unknown.Raw)
	}
	time.Sleep(200 * time.Millisecond) // background sends would have landed
	if n := len(k.Mail.Messages("ada@pm.test", "")); n != sent {
		t.Fatalf("re-registering an existing address must send nothing (%d → %d)", sent, n)
	}
	if n := len(k.Mail.Messages("nobody@pm.test", "")); n != 0 {
		t.Fatal("unknown address must receive nothing")
	}
	if r := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": again.Data()["challenge_id"], "code": "123456"}, nil); r.Status != 400 || errCode(r) != "INVALID_OR_EXPIRED_CODE" {
		t.Fatalf("decoy challenge: %d %s", r.Status, r.Raw)
	}
	if name := k.scalar(`SELECT display_name FROM domain_accounts WHERE email='ada@pm.test'`); name != "Test Manager" {
		t.Fatalf("a decoy registration must not change the account: %v", name)
	}

	// Sign-in by code to the same account.
	req := k.Public("POST", "/auth/otp/request", map[string]any{"email": "ada@pm.test"}, nil)
	code := k.Mail.Code(t, "ada@pm.test", 2)
	login := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": req.Data()["challenge_id"], "code": code}, nil)
	if login.Status != 200 || login.Data()["account_id"] != id.String() || login.Data()["session_id"] == tok["session_id"] {
		t.Fatalf("login %d %s", login.Status, login.Raw)
	}
	if r := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": req.Data()["challenge_id"], "code": code}, nil); r.Status != 400 {
		t.Fatalf("a consumed code must not be replayable: %d", r.Status)
	}
}

// TestCodeLockoutExpiryCooldownAndSupersession covers S04-04.
func TestCodeLockoutExpiryCooldownAndSupersession(t *testing.T) {
	k := newKit(t)
	k.SignUp("bo@pm.test", identity.TypeIndependent)
	request := func() string {
		r := k.Public("POST", "/auth/otp/request", map[string]any{"email": "bo@pm.test"}, nil)
		if r.Status != 202 {
			t.Fatalf("request %d %s", r.Status, r.Raw)
		}
		return r.Data()["challenge_id"].(string)
	}
	verify := func(ch, code string) domaintest.Response {
		return k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": ch, "code": code}, nil)
	}
	ch := request()
	code := k.Mail.Code(t, "bo@pm.test", 2)
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 0; i < 5; i++ {
		if r := verify(ch, wrong); r.Status != 400 {
			t.Fatalf("wrong code %d: %d", i, r.Status)
		}
	}
	if r := verify(ch, code); r.Status != 400 {
		t.Fatalf("a locked challenge must refuse even the right code: %d", r.Status)
	}
	if n := k.scalar(`SELECT count(*) FROM security_events WHERE kind='CODE_LOCKED'`); n.(int64) != 1 {
		t.Fatalf("CODE_LOCKED events %v", n)
	}

	// Resend cooldown: a second request within 60 s answers 202 but sends nothing.
	before := len(k.Mail.Messages("bo@pm.test", identity.TemplateVerificationCode))
	cool := request()
	time.Sleep(200 * time.Millisecond)
	if n := len(k.Mail.Messages("bo@pm.test", identity.TemplateVerificationCode)); n != before {
		t.Fatalf("cooldown must suppress sending (%d → %d)", before, n)
	}
	if r := verify(cool, code); r.Status != 400 {
		t.Fatal("a suppressed (decoy) challenge must not verify")
	}

	// Supersession and expiry: move the clock past the cooldown by ageing rows.
	age := func() {
		if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE otp_challenges SET created_at=created_at-interval '2 minutes'`); err != nil {
			t.Fatal(err)
		}
	}
	age()
	first := request()
	firstCode := k.Mail.Code(t, "bo@pm.test", before+1)
	age()
	second := request()
	secondCode := k.Mail.Code(t, "bo@pm.test", before+2)
	if r := verify(first, firstCode); r.Status != 400 {
		t.Fatal("a superseded code must not verify")
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE otp_challenges SET expires_at=now()-interval '1 second' WHERE id=$1`, second); err != nil {
		t.Fatal(err)
	}
	if r := verify(second, secondCode); r.Status != 400 {
		t.Fatal("an expired code must not verify")
	}
	if n := k.scalar(`SELECT count(*) FROM otp_challenges WHERE code_hash ~ '^[0-9]{6}$'`); n.(int64) != 0 {
		t.Fatal("codes must be stored hashed")
	}
}

// TestSessionsDevicesRefreshReuseAndImmediateRevocation covers S04-06..S04-08.
func TestSessionsDevicesRefreshReuseAndImmediateRevocation(t *testing.T) {
	k := newKit(t)
	t1 := k.SignUp("cy@pm.test", identity.TypeIndependent)
	id, a1 := tokenOf(t1)
	other := k.SignUp("dee@pm.test", identity.TypeIndependent)
	otherID, otherAccess := tokenOf(other)

	if r := k.Kit.Actor(id, "GET", "/me", "", nil); r.Status != 401 {
		t.Fatalf("actor route without the user's own token: %d", r.Status)
	}
	if r := k.as(otherAccess, id, "GET", "/me", nil); r.Status != 401 {
		t.Fatalf("token of another account bound to this actor: %d", r.Status)
	}
	if r := k.as("garbage", id, "GET", "/me", nil); r.Status != 401 {
		t.Fatalf("malformed token: %d", r.Status)
	}
	_ = otherID

	// A second device signs in.
	req := k.Public("POST", "/auth/otp/request", map[string]any{"email": "cy@pm.test"}, map[string]string{"X-Device-ID": "phone-0001-abcd", "X-Device-Name": "Cy's phone", "X-Device-Platform": "android"})
	code := k.Mail.Code(t, "cy@pm.test", 2)
	t2 := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": req.Data()["challenge_id"], "code": code}, map[string]string{"X-Device-ID": "phone-0001-abcd", "X-Device-Name": "Cy's phone", "X-Device-Platform": "android"}).Data()
	_, a2 := tokenOf(t2)
	deadline := time.Now().Add(3 * time.Second)
	for len(k.Mail.Messages("cy@pm.test", identity.TemplateSecurityAlert)) < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(k.Mail.Messages("cy@pm.test", identity.TemplateSecurityAlert)); n != 2 {
		t.Fatalf("new-device alerts %d (first sign-in and the phone)", n)
	}
	sessions := k.as(a1, id, "GET", "/sessions", nil).Items()
	devices := k.as(a1, id, "GET", "/devices", nil).Items()
	current := 0
	for _, d := range devices {
		device := d.(map[string]any)
		if device["current"] == true {
			current++
			if device["name"] == "Cy's phone" {
				t.Fatal("the current device was confused with the second phone")
			}
		}
	}
	if current != 1 {
		t.Fatalf("expected one current device, got %d", current)
	}
	if len(sessions) != 2 || len(devices) != 2 {
		t.Fatalf("sessions %d devices %d", len(sessions), len(devices))
	}
	current = 0
	for _, s := range sessions {
		if s.(map[string]any)["current"] == true {
			current++
		}
	}
	if current != 1 {
		t.Fatal("exactly one session is the current one")
	}

	if _, err := k.RT.Pool.Exec(context.Background(), `INSERT INTO security_events(id,account_id,kind) VALUES($1,$3,'EXAMPLE_A'),($2,$3,'EXAMPLE_B')`, ids.New(), ids.New(), id); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"/sessions", "/devices", "/security-events"} {
		for _, bad := range []string{"?limit=0", "?limit=201", "?cursor=invalid", "?cursor=dupe&cursor=two"} {
			if r := k.as(a1, id, "GET", root+bad, nil); r.Status != 400 {
				t.Fatalf("%s %s: %d", root, bad, r.Status)
			}
		}
		seen := map[string]bool{}
		next := root + "?limit=1"
		for i := 0; i < 32; i++ {
			r := k.as(a1, id, "GET", next, nil)
			if r.Status != 200 || len(r.Items()) != 1 {
				t.Fatalf("missing page %s %d", root, r.Status)
			}
			row := r.Items()[0].(map[string]any)
			key := row["id"].(string)
			if root == "/security-events" && i < 2 && !strings.HasPrefix(row["kind"].(string), "EXAMPLE_") {
				t.Fatal("skipped timestamp tie")
			}
			if seen[key] {
				t.Fatalf("repeat on %s", root)
			}
			seen[key] = true
			if r.Data()["next_cursor"] == nil {
				break
			}
			next = root + "?limit=1&cursor=" + url.QueryEscape(r.Data()["next_cursor"].(string))
		}
		if root != "/security-events" && len(seen) != 2 {
			t.Fatalf("lost records on %s", root)
		}
		if root == "/security-events" && len(seen) != len(k.as(a1, id, "GET", root, nil).Items()) {
			t.Fatal("lost activity")
		}
	}
	// Refresh rotates; reusing the consumed token revokes the session.
	r1 := k.Public("POST", "/auth/refresh", map[string]any{"refresh_token": t2["refresh_token"]}, nil)
	if r1.Status != 200 || r1.Data()["refresh_token"] == t2["refresh_token"] {
		t.Fatalf("refresh %d", r1.Status)
	}
	if r := k.Public("POST", "/auth/refresh", map[string]any{"refresh_token": t2["refresh_token"]}, nil); r.Status != 401 {
		t.Fatalf("reuse must fail: %d", r.Status)
	}
	if r := k.as(r1.Data()["access_token"].(string), id, "GET", "/me", nil); r.Status != 401 || errCode(r) != "SESSION_REVOKED" {
		t.Fatalf("an access token of a reuse-revoked session must be denied immediately: %d %s", r.Status, r.Raw)
	}
	if n := k.scalar(`SELECT count(*) FROM security_events WHERE kind='TOKEN_REUSE_DETECTED' AND account_id=$1`, id); n.(int64) != 1 {
		t.Fatalf("reuse events %v", n)
	}
	_ = a2

	// Device revocation ends its sessions; logout ends the current one.
	phone := ""
	for _, d := range k.as(a1, id, "GET", "/devices", nil).Items() {
		if d.(map[string]any)["platform"] == "ANDROID" {
			phone = d.(map[string]any)["id"].(string)
		}
	}
	if r := k.as(a1, id, "DELETE", "/devices/"+phone, nil); r.Status != 200 {
		t.Fatalf("revoke device %d %s", r.Status, r.Raw)
	}
	if r := k.as(otherAccess, otherID, "DELETE", "/devices/"+phone, nil); r.Status != 404 {
		t.Fatalf("another account's device: %d", r.Status)
	}
	if r := k.as(a1, id, "POST", "/auth/logout", nil); r.Status != 200 {
		t.Fatalf("logout %d", r.Status)
	}
	if r := k.as(a1, id, "GET", "/me", nil); r.Status != 401 {
		t.Fatalf("logged-out session must be denied immediately: %d", r.Status)
	}
	if r := k.Public("POST", "/auth/refresh", map[string]any{"refresh_token": t1["refresh_token"]}, nil); r.Status != 401 {
		t.Fatalf("logged-out session must not refresh: %d", r.Status)
	}
	if k.as(otherAccess, otherID, "GET", "/me", nil).Status != 200 {
		t.Fatal("other accounts are unaffected")
	}
	if r := k.as(otherAccess, otherID, "POST", "/auth/logout-all", nil); r.Status != 200 || k.as(otherAccess, otherID, "GET", "/me", nil).Status != 401 {
		t.Fatal("logout-all")
	}
	if n := k.scalar(`SELECT count(*) FROM security_events`); n.(int64) < 6 {
		t.Fatalf("security log entries %v", n)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE security_events SET kind='X'`); err == nil {
		t.Fatal("security_events must be append-only")
	}
}

// TestStepUpAndEmailChange covers S04-05 and S04-09.
func TestStepUpAndEmailChange(t *testing.T) {
	k := newKit(t)
	t1 := k.SignUp("eve@pm.test", identity.TypeIndependent)
	id, a1 := tokenOf(t1)
	req := k.Public("POST", "/auth/otp/request", map[string]any{"email": "eve@pm.test"}, nil)
	t2 := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": req.Data()["challenge_id"], "code": k.Mail.Code(t, "eve@pm.test", 2)}, nil).Data()
	_, a2 := tokenOf(t2)

	if r := k.as(a1, id, "POST", "/auth/email-change/request", map[string]any{"new_email": "eve2@pm.test"}); r.Status != 403 || errCode(r) != "STEP_UP_REQUIRED" {
		t.Fatalf("email change without step-up: %d %s", r.Status, r.Raw)
	}
	su := k.as(a1, id, "POST", "/auth/step-up/challenge", nil)
	if su.Status != 202 {
		t.Fatalf("step-up challenge %d %s", su.Status, su.Raw)
	}
	code := k.Mail.Code(t, "eve@pm.test", 3)
	if r := k.as(a2, id, "POST", "/auth/step-up/verify", map[string]any{"challenge_id": su.Data()["challenge_id"], "code": code}); r.Status != 400 {
		t.Fatalf("a step-up code is bound to the session that requested it: %d", r.Status)
	}
	if r := k.as(a1, id, "POST", "/auth/step-up/challenge", nil); r.Status != 429 {
		t.Fatalf("authenticated cooldown is reported: %d", r.Status)
	}
	// The cross-session attempt consumed nothing but counted an attempt; request a fresh one.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE otp_challenges SET created_at=created_at-interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	su = k.as(a1, id, "POST", "/auth/step-up/challenge", nil)
	code = k.Mail.Code(t, "eve@pm.test", 4)
	if r := k.as(a1, id, "POST", "/auth/step-up/verify", map[string]any{"challenge_id": su.Data()["challenge_id"], "code": code}); r.Status != 200 {
		t.Fatalf("step-up verify %d %s", r.Status, r.Raw)
	}
	if r := k.as(a1, id, "POST", "/auth/email-change/request", map[string]any{"new_email": "eve@pm.test"}); r.Status != 400 {
		t.Fatalf("same address: %d", r.Status)
	}
	k.SignUp("taken@pm.test", identity.TypeIndependent)
	if r := k.as(a1, id, "POST", "/auth/email-change/request", map[string]any{"new_email": "taken@pm.test"}); r.Status != 409 {
		t.Fatalf("address in use: %d", r.Status)
	}
	ec := k.as(a1, id, "POST", "/auth/email-change/request", map[string]any{"new_email": "eve2@pm.test"})
	if ec.Status != 202 {
		t.Fatalf("email change request %d %s", ec.Status, ec.Raw)
	}
	newCode := k.Mail.Code(t, "eve2@pm.test", 1)
	if r := k.as(a1, id, "POST", "/auth/email-change/confirm", map[string]any{"challenge_id": ec.Data()["challenge_id"], "code": newCode}); r.Status != 200 || r.Data()["email"] != "eve2@pm.test" {
		t.Fatalf("confirm %d %s", r.Status, r.Raw)
	}
	if r := k.as(a2, id, "GET", "/me", nil); r.Status != 401 {
		t.Fatalf("other sessions end on email change: %d", r.Status)
	}
	if r := k.as(a1, id, "GET", "/me", nil); r.Status != 200 || r.Data()["email"] != "eve2@pm.test" {
		t.Fatalf("current session continues: %d", r.Status)
	}
	deadline := time.Now().Add(3 * time.Second)
	for !alerted(k, "eve@pm.test", "changed") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !alerted(k, "eve@pm.test", "changed") {
		t.Fatal("the old address is notified of the change")
	}
	// Sign-in now uses the new address only.
	if r := k.Public("POST", "/auth/otp/request", map[string]any{"email": "eve2@pm.test"}, nil); r.Status != 202 {
		t.Fatal("request on new address")
	}
	if c := k.Mail.Code(t, "eve2@pm.test", 2); c == "" {
		t.Fatal("new address receives sign-in codes")
	}
}

func alerted(k *kit, email, word string) bool {
	for _, m := range k.Mail.Messages(email, identity.TemplateSecurityAlert) {
		if strings.Contains(m.Variables["event"], word) {
			return true
		}
	}
	return false
}

// TestMailOutagePendingChannelAndRedelivery covers S04-11: no fake delivery,
// no tokens without a delivered code, and recovery by the sweep.
func TestMailOutagePendingChannelAndRedelivery(t *testing.T) {
	k := newKit(t)
	k.Mail.SetFail(errors.New("notification-service unavailable"))
	r := k.Public("POST", "/auth/register", map[string]any{"email": "fay@pm.test", "phone": "+2348030000103", "display_name": "Fay", "account_type": "INDEPENDENT_MANAGER"}, nil)
	if r.Status != 202 {
		t.Fatalf("register during outage %d", r.Status)
	}
	ch := r.Data()["challenge_id"].(string)
	deadline := time.Now().Add(3 * time.Second)
	for k.scalar(`SELECT delivery_state FROM otp_challenges WHERE id=$1`, ch) != "PENDING_CHANNEL" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if s := k.scalar(`SELECT delivery_state FROM otp_challenges WHERE id=$1`, ch); s != "PENDING_CHANNEL" {
		t.Fatalf("delivery state %v", s)
	}
	if s := k.scalar(`SELECT status FROM domain_accounts WHERE email='fay@pm.test'`); s != "PENDING_VERIFICATION" {
		t.Fatalf("account must stay unverified: %v", s)
	}
	k.Mail.SetFail(nil)
	if err := k.RT.Pool.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	sweep(t, k)
	code := k.Mail.Code(t, "fay@pm.test", 1)
	if v := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": ch, "code": code}, nil); v.Status != 200 {
		t.Fatalf("verify after redelivery %d %s", v.Status, v.Raw)
	}

	// Without a configured mailer, sign-in is unavailable (never a fake send).
	unconfigured := newKitWithoutMail(t)
	if r := unconfigured.Public("POST", "/auth/otp/request", map[string]any{"email": "g@pm.test"}, nil); r.Status != 503 || errCode(r) != "FEATURE_UNAVAILABLE" {
		t.Fatalf("unconfigured mail: %d %s", r.Status, r.Raw)
	}
}

func sweep(t *testing.T, k *kit) {
	t.Helper()
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE otp_challenges SET created_at=created_at-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	m := identity.New(k.RT, identity.Deps{Mailer: k.Mail})
	if err := m.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// TestPhoneSignIn covers registration with a number, its confirmation and
// signing in with either contact point.
func TestPhoneSignIn(t *testing.T) {
	k := newKit(t)
	email := "ngozi@pm.test"
	number := domaintest.Phone(email)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(context.Background(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// The step-up itself is covered by its own test; codes sent before count
	// as sent some minutes ago.
	stepUp := func(account ids.ID) {
		exec(`UPDATE auth_sessions SET step_up_at=now() WHERE account_id=$1`, account)
		exec(`UPDATE otp_challenges SET created_at=created_at-interval '2 minutes'`)
	}
	id, access := tokenOf(k.SignUp(email, identity.TypeIndependent))
	me := k.as(access, id, "GET", "/me", nil).Data()
	if me["phone"] != number || me["phone_verified_at"] != nil {
		t.Fatalf("me %v", me)
	}
	for _, body := range []map[string]any{{}, {"email": email, "phone": number}, {"phone": "0803 111 2222"}} {
		if r := k.Public("POST", "/auth/otp/request", body, nil); r.Status != 400 {
			t.Fatalf("%v: %d", body, r.Status)
		}
	}
	// An unconfirmed number gets the usual answer and no code.
	r := k.Public("POST", "/auth/otp/request", map[string]any{"phone": number}, nil)
	time.Sleep(200 * time.Millisecond)
	if r.Status != 202 || r.Data()["channel"] != "SMS" || len(k.Mail.Messages(number, "")) != 0 {
		t.Fatalf("unconfirmed number %d %s", r.Status, r.Raw)
	}
	if r := k.as(access, id, "POST", "/auth/phone-change/request", map[string]any{"phone": number}); r.Status != 403 || errCode(r) != "STEP_UP_REQUIRED" {
		t.Fatalf("without step-up %d %s", r.Status, r.Raw)
	}
	stepUp(id)
	r = k.as(access, id, "POST", "/auth/phone-change/request", map[string]any{"phone": number})
	if r.Status != 202 {
		t.Fatalf("request %d %s", r.Status, r.Raw)
	}
	otherID, other := tokenOf(k.SignUp("other@pm.test", identity.TypeIndependent))
	proof := map[string]any{"challenge_id": r.Data()["challenge_id"], "code": k.Mail.Code(t, number, 1)}
	if v := k.as(other, otherID, "POST", "/auth/phone-change/confirm", proof); v.Status != 400 {
		t.Fatalf("another account used the code: %d", v.Status)
	}
	stepUp(id)
	r = k.as(access, id, "POST", "/auth/phone-change/request", map[string]any{"phone": number})
	proof = map[string]any{"challenge_id": r.Data()["challenge_id"], "code": k.Mail.Code(t, number, 2)}
	if v := k.as(access, id, "POST", "/auth/phone-change/confirm", proof); v.Status != 200 {
		t.Fatalf("confirm %d %s", v.Status, v.Raw)
	}
	r = k.Public("POST", "/auth/otp/request", map[string]any{"phone": "+234 (80) " + number[6:]}, nil)
	v := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": r.Data()["challenge_id"], "code": k.Mail.Code(t, number, 3)}, nil)
	if v.Status != 200 || v.Data()["account_id"] != id.String() {
		t.Fatalf("sign in by phone %d %s", v.Status, v.Raw)
	}
	if n := len(k.Mail.Messages(email, identity.TemplateSecurityAlert)); n == 0 {
		t.Fatal("the address was not told about the number")
	}
	// Somebody else may type the number, but cannot confirm it as theirs.
	stepUp(otherID)
	r = k.as(other, otherID, "POST", "/auth/phone-change/request", map[string]any{"phone": number})
	proof = map[string]any{"challenge_id": r.Data()["challenge_id"], "code": k.Mail.Code(t, number, 4)}
	if v := k.as(other, otherID, "POST", "/auth/phone-change/confirm", proof); v.Status != 409 || errCode(v) != "PHONE_IN_USE" {
		t.Fatalf("a used number was confirmed twice: %d %s", v.Status, v.Raw)
	}
}

// TestIPRateLimitAndSuspendedAccounts covers rate limiting by IP and the
// internal status contract.
func TestIPRateLimitAndSuspendedAccounts(t *testing.T) {
	p := identity.DefaultPolicy
	p.IPLimit = 3
	k := newKitWith(t, identity.Deps{Policy: p})
	ip := map[string]string{"X-Forwarded-For": "203.0.113.7"}
	for i := 0; i < 3; i++ {
		if r := k.Public("POST", "/auth/otp/request", map[string]any{"email": "any@pm.test"}, ip); r.Status != 202 {
			t.Fatalf("request %d: %d", i, r.Status)
		}
	}
	if r := k.Public("POST", "/auth/otp/request", map[string]any{"email": "any@pm.test"}, ip); r.Status != 429 {
		t.Fatalf("IP limit: %d", r.Status)
	}
	if r := k.Public("POST", "/auth/otp/request", map[string]any{"email": "any@pm.test"}, map[string]string{"X-Forwarded-For": "203.0.113.8"}); r.Status != 202 {
		t.Fatal("other IPs are unaffected")
	}

	tok := k.SignUp("gus@pm.test", identity.TypeIndependent)
	id, access := tokenOf(tok)
	if r := k.Service(platform.AdminService, ids.Nil, "POST", "/accounts/"+id.String()+"/status", "susp-1", map[string]any{"status": "SUSPENDED", "reason": "Fraud review"}); r.Status != 200 {
		t.Fatalf("suspend %d %s", r.Status, r.Raw)
	}
	if r := k.as(access, id, "GET", "/me", nil); r.Status != 401 && r.Status != 403 {
		t.Fatalf("suspended account must be denied: %d", r.Status)
	}
	before := len(k.Mail.Messages("gus@pm.test", identity.TemplateVerificationCode))
	k.Public("POST", "/auth/otp/request", map[string]any{"email": "gus@pm.test"}, nil)
	time.Sleep(200 * time.Millisecond)
	if len(k.Mail.Messages("gus@pm.test", identity.TemplateVerificationCode)) != before {
		t.Fatal("a suspended account receives no sign-in code")
	}
	k.Public("POST", "/auth/register", map[string]any{"email": "hal@pm.test", "phone": "+2348030000104", "display_name": "Hal", "account_type": "INDEPENDENT_MANAGER"}, nil)
	pending := k.scalar(`SELECT id::text FROM domain_accounts WHERE email='hal@pm.test'`).(string)
	if r := k.Service(platform.AdminService, ids.Nil, "POST", "/accounts/"+pending+"/status", "act-1", map[string]any{"status": "ACTIVE", "reason": "Activate it"}); r.Status != 409 {
		t.Fatalf("an unverified account cannot be activated administratively: %d", r.Status)
	}
}

// TestPopulatedMigrationFrom00003 proves 00003 → 00004 on existing data.
func TestPopulatedMigrationFrom00003(t *testing.T) {
	db := testkit.NewDatabase(t, nil)
	sqlDB, err := migrate.Open(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	upTo3 := fstest.MapFS{}
	entries, _ := fs.ReadDir(migrations.FS, ".")
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "0000") && e.Name() <= "00003_owner_mandates.sql" {
			b, _ := fs.ReadFile(migrations.FS, e.Name())
			upTo3[e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	ctx := context.Background()
	if err = migrate.Up(ctx, sqlDB, upTo3); err != nil {
		t.Fatal(err)
	}
	legacy := ids.New()
	if _, err = sqlDB.ExecContext(ctx, `INSERT INTO domain_accounts(id,email,password_hash,display_name,roles,status) VALUES($1,'legacy@pm.test','$argon2id$legacy','Legacy',ARRAY['PROPERTY_MANAGER'],'ACTIVE')`, legacy); err != nil {
		t.Fatal(err)
	}
	if err = migrate.Up(ctx, sqlDB, migrations.FS); err != nil {
		t.Fatal(err)
	}
	var typ, state string
	if err = sqlDB.QueryRowContext(ctx, `SELECT p.account_type,p.onboarding_state FROM account_profiles p JOIN domain_accounts a ON a.id=p.account_id WHERE a.id=$1 AND a.email='legacy@pm.test' AND a.status='ACTIVE'`, legacy).Scan(&typ, &state); err != nil {
		t.Fatal(err)
	}
	if typ != "INDEPENDENT_MANAGER" || state != "REGISTERED" {
		t.Fatalf("legacy account %s %s", typ, state)
	}
	if _, err = sqlDB.ExecContext(ctx, `INSERT INTO domain_accounts(id,email,display_name,status) VALUES($1,'new@pm.test','New','PENDING_VERIFICATION')`, ids.New()); err != nil {
		t.Fatalf("passwordless pending account: %v", err)
	}

	// Empty → head → down to 00003 → head on a fresh database.
	fresh := testkit.NewDatabase(t, nil)
	db2, err := migrate.Open(fresh.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	for i, step := range []func() error{
		func() error { return migrate.Up(ctx, db2, migrations.FS) },
		func() error { return migrate.DownTo(ctx, db2, migrations.FS, 3) },
		func() error { return migrate.Up(ctx, db2, migrations.FS) },
	} {
		if err := step(); err != nil {
			t.Fatalf("round trip step %d: %v", i, err)
		}
	}
}
