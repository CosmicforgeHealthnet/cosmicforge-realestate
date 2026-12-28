package service

import (
	"encoding/base32"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func base32Decode(s string) ([]byte, error) {
	return base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.TrimRight(s, "="))
}

// PS-J01: from an empty database, one professional account over its life.
func TestPS02NativeAuthLifecycle(t *testing.T) {
	w := newWorld(t)
	reg := map[string]any{"email": "ada@pro.test", "phone": "+234 803 111 2222", "display_name": "Ada", "timezone": "Africa/Accra"}
	for _, missing := range []string{"email", "phone"} {
		part := maps.Clone(reg)
		delete(part, missing)
		want(t, w.public("POST", "/auth/register", part), 400, "")
	}
	withPassword := maps.Clone(reg)
	withPassword["password"] = "correct horse battery"
	want(t, w.public("POST", "/auth/register", withPassword), 400, "")
	first := w.public("POST", "/auth/register", reg)
	want(t, first, 202, "")
	code := w.code("ada@pro.test")
	wrong := "000000"
	if code == wrong {
		wrong = "000001"
	}
	want(t, w.answer(first, wrong), 400, "INVALID_OR_EXPIRED_CODE")
	res := w.answer(first, code)
	want(t, res, 200, "")
	p := &person{w: w, email: "ada@pro.test"}
	p.adopt(res)
	want(t, w.answer(first, code), 400, "INVALID_OR_EXPIRED_CODE")

	// A used, an unknown and a new address get the same answer, and only an
	// address that belongs to an account gets a code to sign in.
	w.rested(p)
	again := w.public("POST", "/auth/register", reg)
	want(t, again, 202, "")
	unknown := w.public("POST", "/auth/login", map[string]any{"email": "nobody@pro.test"})
	want(t, unknown, 202, "")
	for _, k := range []string{"challenge_id", "channel", "expires_at", "resend_after_seconds"} {
		if again.Data()[k] == nil || unknown.Data()[k] == nil || len(again.Data()) != len(unknown.Data()) {
			t.Fatalf("answers reveal an account: %s %s", again.Raw, unknown.Raw)
		}
	}
	if w.code("nobody@pro.test") != "" {
		t.Fatal("a code went to an unknown address")
	}
	if got := w.answer(again, w.code(p.email)).Data()["account_id"]; got != p.id.String() {
		t.Fatalf("registering again opened %v", got)
	}

	me := p.ok("GET", "/me", nil)
	if me["workspace_kind"] != "PERSONAL" || len(me["workspaces"].([]any)) != 1 || me["mfa_enabled"] != false || me["timezone"] != "Africa/Accra" || me["phone"] != "+2348031112222" || me["phone_confirmed"] != false {
		t.Fatalf("me %v", me)
	}

	// The second factor needs a step-up, and then protects sign-in.
	p.refused(403, "STEP_UP_REQUIRED", "POST", "/auth/mfa/enrol", nil)
	p.refused(400, "INVALID_OR_EXPIRED_CODE", "POST", "/auth/step-up", map[string]any{"challenge_id": ids.New(), "code": "123456"})
	codes := p.enrol()
	if len(codes) != 10 {
		t.Fatalf("recovery codes %d", len(codes))
	}
	res = w.signIn(p)
	if res.Data()["mfa_required"] != true || res.Data()["access_token"] != nil {
		t.Fatalf("login without second factor: %s", res.Raw)
	}
	token := res.Data()["mfa_token"]
	want(t, w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": token, "code": "123"}), 422, "INVALID_OR_EXPIRED_CODE")
	used := p.totp()
	res = w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": token, "code": used})
	want(t, res, 200, "")
	second := &person{w: w, email: p.email, secret: p.secret, step: p.step}
	second.adopt(res)
	// Neither the code nor the token works twice.
	token = w.signIn(p).Data()["mfa_token"]
	want(t, w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": token, "code": used}), 422, "INVALID_OR_EXPIRED_CODE")
	res = w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": token, "code": codes[0]})
	want(t, res, 200, "")
	third := &person{w: w, email: p.email, secret: p.secret}
	third.adopt(res)
	token = w.signIn(p).Data()["mfa_token"]
	want(t, w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": token, "code": codes[0]}), 422, "INVALID_OR_EXPIRED_CODE")

	// Rotation: replaying a consumed refresh token ends that session only.
	old := second.refresh
	res = w.public("POST", "/auth/refresh", map[string]any{"refresh_token": old})
	want(t, res, 200, "")
	second.adopt(res)
	want(t, w.public("POST", "/auth/refresh", map[string]any{"refresh_token": old}), 401, "INVALID_REFRESH_TOKEN")
	want(t, w.public("POST", "/auth/refresh", map[string]any{"refresh_token": second.refresh}), 401, "INVALID_REFRESH_TOKEN")
	second.refused(401, "SESSION_REVOKED", "GET", "/me", nil)
	second.refused(401, "SESSION_REVOKED", "GET", "/appointments", nil)
	p.ok("GET", "/me", nil)

	// One session, then one device, can be revoked; strangers cannot.
	stranger := w.signUp("eve")
	stranger.refused(404, "SESSION_NOT_FOUND", "DELETE", "/auth/sessions/"+p.session.String(), nil)
	if n := len(p.ok("GET", "/auth/sessions", nil)["items"].([]any)); n != 3 { // the first, the repeated registration and the recovery code
		t.Fatalf("live sessions %d", n)
	}
	want(t, p.do("DELETE", "/auth/sessions/"+third.session.String(), nil), 204, "")
	third.refused(401, "SESSION_REVOKED", "GET", "/me", nil)
	device := p.ok("GET", "/auth/devices", nil)["items"].([]any)[0].(map[string]any)["id"].(string)
	stranger.refused(404, "DEVICE_NOT_FOUND", "DELETE", "/auth/devices/"+device, nil)
	want(t, p.do("DELETE", "/auth/devices/"+device, nil), 204, "")
	p.refused(401, "SESSION_REVOKED", "GET", "/me", nil)
	want(t, w.public("POST", "/auth/refresh", map[string]any{"refresh_token": p.refresh}), 401, "INVALID_REFRESH_TOKEN")

	// Signing in after losing every session needs the address and the factor;
	// there is nothing to reset.
	for _, gone := range []string{"/auth/password/forgot", "/auth/password/reset", "/auth/password/change", "/auth/verify-email"} {
		if res := p.do("POST", gone, map[string]any{"email": p.email}); res.Status != 404 && res.Status != 401 {
			t.Fatalf("%s still answers %d", gone, res.Status)
		}
	}
	res = w.signIn(p)
	if res.Data()["mfa_required"] != true {
		t.Fatalf("recovery skipped the second factor: %s", res.Raw)
	}
	res = w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": res.Data()["mfa_token"], "code": p.totp()})
	want(t, res, 200, "")
	p.adopt(res)

	// An oversight decision restricts at once; a suspension ends access.
	restrict := map[string]any{"scope": "ACCOUNT", "target_id": p.id, "effect": "NO_NEW_WORK", "reason_code": "UNDER_INVESTIGATION", "reason": "Pending review", "decision_reference": "admin-case-1", "decision_version": 1}
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/restrictions", "restrict-01", restrict), 201, "")
	if s := p.ok("GET", "/me", nil)["status"]; s != "RESTRICTED" {
		t.Fatalf("status %v", s)
	}
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/accounts/"+p.id.String()+"/status", "suspend-01", map[string]any{"status": "SUSPENDED", "reason": "Decided case"}), 200, "")
	want(t, p.do("GET", "/me", nil), 403, "")
	want(t, w.public("POST", "/auth/refresh", map[string]any{"refresh_token": p.refresh}), 401, "INVALID_REFRESH_TOKEN")

	// Logging out ends every session of the account.
	want(t, stranger.do("POST", "/auth/logout", nil), 204, "")
	stranger.refused(401, "SESSION_REVOKED", "GET", "/me", nil)
}

func TestPS02ThrottlingAndEmailChange(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("bola")
	other := w.signUp("other")
	mate := w.session2(p)
	want(t, p.do("POST", "/auth/contact", map[string]any{"email": "new@pro.test"}), 403, "STEP_UP_REQUIRED")
	p.stepUp()
	// A taken address is answered like a free one, but nothing is sent to it.
	w.rested(other)
	taken := p.ok("POST", "/auth/contact", map[string]any{"email": other.email})
	if len(w.Codes.Sent(other.email)) != 1 {
		t.Fatal("a code went to another account")
	}
	p.refused(400, "INVALID_OR_EXPIRED_CODE", "POST", "/auth/contact/verify", map[string]any{"challenge_id": taken["challenge_id"], "code": "123456"})
	free := p.ok("POST", "/auth/contact", map[string]any{"email": "new@pro.test"})
	proof := map[string]any{"challenge_id": free["challenge_id"], "code": w.code("new@pro.test")}
	other.refused(400, "INVALID_OR_EXPIRED_CODE", "POST", "/auth/contact/verify", proof)
	if v := p.ok("POST", "/auth/contact/verify", proof); v["email"] != "new@pro.test" {
		t.Fatalf("email %v", v)
	}
	mate.refused(401, "SESSION_REVOKED", "GET", "/me", nil)
	w.rested(p)
	want(t, w.public("POST", "/auth/login", map[string]any{"email": "bola@pro.test"}), 202, "")
	if n := len(w.Codes.Sent("bola@pro.test")); n != 4 { // sign-up, second session, step-up, the notice of the change
		t.Fatalf("%d messages to the previous address", n)
	}
	p.email = "new@pro.test"

	// The phone number signs in only once it is confirmed.
	number := phoneOf("bola@pro.test")
	want(t, w.public("POST", "/auth/login", map[string]any{"phone": number}), 202, "")
	if w.code(number) != "" {
		t.Fatal("an unconfirmed number received a code")
	}
	w.rested(&person{email: number})
	if _, err := w.RT.Pool.Exec(t.Context(), `DELETE FROM sign_in_codes WHERE session_id=$1`, p.session); err != nil {
		t.Fatal(err)
	}
	id := p.ok("POST", "/auth/contact", map[string]any{"phone": number})["challenge_id"]
	if v := p.ok("POST", "/auth/contact/verify", map[string]any{"challenge_id": id, "code": w.code(number)}); v["phone"] != number || v["phone_confirmed"] != true {
		t.Fatalf("phone %v", v)
	}
	w.rested(&person{email: number})
	res := w.public("POST", "/auth/login", map[string]any{"phone": number})
	want(t, res, 202, "")
	if got := w.answer(res, w.code(number)).Data()["account_id"]; res.Data()["channel"] != "SMS" || got != p.id.String() {
		t.Fatalf("the number opened %v", got)
	}

	// Five wrong answers close a code; three codes in a while close the address.
	w.rested(p)
	res = w.public("POST", "/auth/login", map[string]any{"email": p.email})
	want(t, res, 202, "")
	right := w.code(p.email)
	bad := "111111"
	if right == bad {
		bad = "222222"
	}
	for range 5 {
		want(t, w.answer(res, bad), 400, "INVALID_OR_EXPIRED_CODE")
	}
	want(t, w.answer(res, right), 400, "INVALID_OR_EXPIRED_CODE")
	for range 2 {
		w.now += 61 * time.Second
		want(t, w.public("POST", "/auth/login", map[string]any{"email": p.email}), 202, "")
	}
	w.now += 61 * time.Second
	sent := len(w.Codes.Sent(p.email))
	w.public("POST", "/auth/login", map[string]any{"email": p.email})
	w.code(p.email)
	if n := len(w.Codes.Sent(p.email)); n != sent {
		t.Fatalf("a fourth code was sent (%d, %d)", n, sent)
	}
	kinds := string(p.do("GET", "/auth/security-events", nil).Raw)
	for _, k := range []string{"SIGNED_IN_NEW_DEVICE", "EMAIL_CONFIRMED", "EMAIL_CHANGED", "STEP_UP", "SIGN_IN_FAILED"} {
		if !strings.Contains(kinds, k) {
			t.Errorf("no %s security event", k)
		}
	}
	if strings.Contains(string(p.do("GET", "/me", nil).Raw), "password") {
		t.Error("the account view mentions a password")
	}
}

// PS-J55 (service part): tokens, audiences and actor domains are not interchangeable.
func TestPSSECActorAndServiceBoundary(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("sec")
	// A service token is not an actor token, and an actor of another domain
	// with the same id is a stranger here.
	want(t, w.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{}, "POST", "/professionals/restrictions", "nope-0001", map[string]any{}), 403, "")
	want(t, w.ServiceAs(platform.AdminService, serviceauth.Delegation{}, "GET", "/professionals/credential-conflicts", "", nil), 200, "")
	want(t, w.ActorSession(p.id, ids.New(), "GET", "/me", "", nil), 401, "SESSION_REVOKED")
	q := w.signUp("sec2")
	want(t, w.ActorSession(q.id, p.session, "GET", "/me", "", nil), 401, "SESSION_REVOKED")
	want(t, w.ActorWithHeaders(p.id, "GET", "/me", "", nil, map[string]string{"X-Workspace-ID": "x", "X-Actor-ID": q.id.String()}), 200, "")
	if got := w.ActorWithHeaders(p.id, "GET", "/me", "", nil, map[string]string{"X-Actor-ID": q.id.String()}).Data()["id"]; got != p.id.String() {
		t.Fatalf("a header changed the actor to %v", got)
	}
}
