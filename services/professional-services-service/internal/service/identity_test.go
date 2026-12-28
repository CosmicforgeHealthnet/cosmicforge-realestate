package service

import (
	"encoding/base32"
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
	reg := map[string]any{"email": "ada@pro.test", "password": password, "display_name": "Ada"}
	first := w.public("POST", "/auth/register", reg)
	want(t, first, 201, "")
	if first.Data()["status"] != "PENDING_VERIFICATION" {
		t.Fatalf("status %v", first.Data())
	}
	login := map[string]any{"email": "ADA@pro.test ", "password": password}
	want(t, w.public("POST", "/auth/login", login), 403, "EMAIL_NOT_CONFIRMED")
	id := ids.MustParse(first.Data()["id"].(string))
	want(t, w.Actor(id, "GET", "/me", "", nil), 403, "")
	code := w.code("ada@pro.test")
	verify := map[string]any{"email": "ada@pro.test", "password": password, "code": "000000"}
	if code == "000000" {
		verify["code"] = "000001"
	}
	want(t, w.public("POST", "/auth/verify-email", verify), 422, "INVALID_OR_EXPIRED_CODE")
	want(t, w.public("POST", "/auth/verify-email", map[string]any{"email": "ada@pro.test", "password": "a different password", "code": code}), 422, "INVALID_OR_EXPIRED_CODE")
	verify["code"] = code
	res := w.public("POST", "/auth/verify-email", verify)
	want(t, res, 200, "")
	p := &person{w: w, email: "ada@pro.test"}
	p.adopt(res)
	want(t, w.public("POST", "/auth/verify-email", verify), 422, "INVALID_OR_EXPIRED_CODE")

	// Registering a used address answers exactly like a new one.
	again := w.public("POST", "/auth/register", reg)
	want(t, again, 201, "")
	if again.Data()["id"] == p.id.String() || again.Data()["status"] != "PENDING_VERIFICATION" {
		t.Fatalf("registration reveals an account: %s", again.Raw)
	}
	want(t, w.public("POST", "/auth/password/forgot", map[string]any{"email": "nobody@pro.test"}), 200, "")

	me := p.ok("GET", "/me", nil)
	if me["workspace_kind"] != "PERSONAL" || len(me["workspaces"].([]any)) != 1 || me["mfa_enabled"] != false {
		t.Fatalf("me %v", me)
	}

	// The second factor needs a step-up, and then protects sign-in.
	p.refused(403, "STEP_UP_REQUIRED", "POST", "/auth/mfa/enrol", nil)
	p.refused(401, "INVALID_CREDENTIALS", "POST", "/auth/step-up", map[string]any{"password": "wrong password"})
	codes := p.enrol()
	if len(codes) != 10 {
		t.Fatalf("recovery codes %d", len(codes))
	}
	res = w.public("POST", "/auth/login", login)
	want(t, res, 200, "")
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
	token = w.public("POST", "/auth/login", login).Data()["mfa_token"]
	want(t, w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": token, "code": used}), 422, "INVALID_OR_EXPIRED_CODE")
	res = w.public("POST", "/auth/mfa/verify", map[string]any{"mfa_token": token, "code": codes[0]})
	want(t, res, 200, "")
	third := &person{w: w, email: p.email, secret: p.secret}
	third.adopt(res)
	token = w.public("POST", "/auth/login", login).Data()["mfa_token"]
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
	if n := len(p.ok("GET", "/auth/sessions", nil)["items"].([]any)); n != 2 {
		t.Fatalf("live sessions %d", n)
	}
	want(t, p.do("DELETE", "/auth/sessions/"+third.session.String(), nil), 204, "")
	third.refused(401, "SESSION_REVOKED", "GET", "/me", nil)
	device := p.ok("GET", "/auth/devices", nil)["items"].([]any)[0].(map[string]any)["id"].(string)
	stranger.refused(404, "DEVICE_NOT_FOUND", "DELETE", "/auth/devices/"+device, nil)
	want(t, p.do("DELETE", "/auth/devices/"+device, nil), 204, "")
	p.refused(401, "SESSION_REVOKED", "GET", "/me", nil)
	want(t, w.public("POST", "/auth/refresh", map[string]any{"refresh_token": p.refresh}), 401, "INVALID_REFRESH_TOKEN")

	// Recovery proves the address, ends every session and keeps the factor.
	w.now += 2 * time.Minute
	seen := len(w.mail.Calls())
	want(t, w.public("POST", "/auth/password/forgot", map[string]any{"email": p.email}), 200, "")
	for i := 0; len(w.mail.Calls()) == seen && i < 200; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	reset := map[string]any{"email": p.email, "code": w.code(p.email), "new_password": "another long password"}
	want(t, w.public("POST", "/auth/password/reset", reset), 200, "")
	want(t, w.public("POST", "/auth/password/reset", reset), 422, "INVALID_OR_EXPIRED_CODE")
	want(t, w.public("POST", "/auth/login", login), 401, "INVALID_CREDENTIALS")
	login["password"] = "another long password"
	res = w.public("POST", "/auth/login", login)
	want(t, res, 200, "")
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
	want(t, p.do("POST", "/auth/email/change", map[string]any{"email": "new@pro.test"}), 403, "STEP_UP_REQUIRED")
	p.stepUp()
	p.ok("POST", "/auth/email/change", map[string]any{"email": other.email}) // reveals nothing
	p.refused(422, "INVALID_OR_EXPIRED_CODE", "POST", "/auth/email/confirm", map[string]any{"code": "123456"})
	p.ok("POST", "/auth/email/change", map[string]any{"email": "new@pro.test"})
	if v := p.ok("POST", "/auth/email/confirm", map[string]any{"code": w.code("new@pro.test")}); v["email"] != "new@pro.test" {
		t.Fatalf("email %v", v)
	}
	want(t, w.public("POST", "/auth/login", map[string]any{"email": "bola@pro.test", "password": password}), 401, "INVALID_CREDENTIALS")
	for range 8 {
		want(t, w.public("POST", "/auth/login", map[string]any{"email": "new@pro.test", "password": "not this one"}), 401, "INVALID_CREDENTIALS")
	}
	want(t, w.public("POST", "/auth/login", map[string]any{"email": "new@pro.test", "password": password}), 429, "RATE_LIMITED")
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
