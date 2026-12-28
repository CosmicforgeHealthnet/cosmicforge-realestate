package e2e

import (
	"encoding/base32"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// One person in Property Operations: a single registration, one-time codes and
// one second factor for their own and every company workspace. The earlier
// personal and company APIs are reached with short access tokens from it.

// personAt registers a person with an email address and a phone number, proves
// the address and sets up their second factor.
func (p *crossEnv) personAt(email, name string) *bizUser {
	p.t.Helper()
	u := &bizUser{email: email}
	sent := p.canonical("", "POST", "/auth/register", fields{"email": email, "phone": testPhone(email), "display_name": name}, http.StatusAccepted)
	in := p.canonical("", "POST", "/auth/otp/verify", fields{"challenge_id": sent["challenge_id"], "code": p.capturedCode(email)}, 200)
	if in["status"] != "SETUP_REQUIRED" || in["tokens"] != nil {
		p.t.Fatalf("a person without a second factor got a session: %v", in["status"])
	}
	setup := in["setup_token"]
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(p.canonical("", "POST", "/auth/setup/mfa/start", fields{"setup_token": setup}, 201)["secret"].(string))
	if err != nil {
		p.t.Fatal(err)
	}
	u.totpSecret = secret
	p.canonical("", "POST", "/auth/setup/mfa/confirm", fields{"setup_token": setup, "code": u.code(p.t)}, 200)
	u.signedIn(p, p.canonical("", "POST", "/auth/setup/complete", fields{"setup_token": setup}, 200))
	return u
}

func (u *bizUser) signedIn(p *crossEnv, in fields) {
	p.t.Helper()
	if in["status"] != "AUTHENTICATED" {
		p.t.Fatalf("sign-in ended with %v", in["status"])
	}
	tokens := in["tokens"].(fields)
	u.session, u.refresh = tokens["access_token"].(string), tokens["refresh_token"].(string)
	u.sessionAt, u.mfaAt = time.Now(), time.Now()
}

// signIn proves one contact with a code, then the second factor.
func (u *bizUser) signIn(p *crossEnv, contact fields) {
	p.t.Helper()
	to, _ := contact["email"].(string)
	if to == "" {
		to = contact["phone"].(string)
	}
	old := p.lastCode(to)
	sent := p.canonical("", "POST", "/auth/login", contact, http.StatusAccepted)
	in := p.canonical("", "POST", "/auth/otp/verify", fields{"challenge_id": sent["challenge_id"], "code": p.freshCode(to, old)}, 200)
	if in["status"] != "MFA_REQUIRED" {
		p.t.Fatalf("sign-in without the second factor: %v", in["status"])
	}
	u.signedIn(p, p.canonical("", "POST", "/auth/mfa/verify", fields{"mfa_token": in["mfa_token"], "method": "TOTP", "code": u.code(p.t)}, 200))
}

// current keeps the canonical session token valid during long journeys.
func (u *bizUser) current(p *crossEnv) string {
	p.t.Helper()
	if time.Since(u.sessionAt) > 8*time.Minute {
		out := p.canonical("", "POST", "/auth/refresh", fields{"refresh_token": u.refresh}, 200)
		u.session, u.refresh, u.sessionAt = out["access_token"].(string), out["refresh_token"].(string), time.Now()
	}
	return u.session
}

// origin opens the earlier personal API, or the company one for organisation.
func (u *bizUser) origin(p *crossEnv, organisation ids.ID) string {
	p.t.Helper()
	body := fields{"origin": "OWNER"}
	if !organisation.IsZero() {
		body = fields{"origin": "BUSINESS", "organisation_id": organisation}
	}
	out := p.canonical(u.current(p), "POST", "/auth/origin-access", body, 200)
	if out["refresh_token"] != nil || !strings.Contains(out["access_token"].(string), ".") {
		p.t.Fatal("unexpected origin access")
	}
	return out["access_token"].(string)
}

// ownerRegister registers through the earlier personal API, which has the same
// passwordless identity, and returns the verified session.
func (p *platformEnv) ownerRegister(email, name string) (access, refresh string, account ids.ID) {
	p.t.Helper()
	r := send(p.t, "POST", p.gateway+"/api/v1/owner/auth/register", "", "", map[string]any{"email": email, "phone": testPhone(email), "display_name": name}, "")
	if r.status != http.StatusAccepted {
		p.t.Fatalf("register: %d %s", r.status, r.body)
	}
	in := p.ownerCode(r, p.capturedCode(email))
	tokens := in["tokens"].(map[string]any)
	return tokens["access_token"].(string), tokens["refresh_token"].(string), ids.MustParse(in["account"].(map[string]any)["account_id"].(string))
}

// ownerCode answers the challenge in sent.
func (p *platformEnv) ownerCode(sent response, code string) map[string]any {
	p.t.Helper()
	challenge := p.checked(sent, http.StatusAccepted)["challenge_id"]
	return p.checked(send(p.t, "POST", p.gateway+"/api/v1/owner/auth/otp/verify", "", "", map[string]any{"challenge_id": challenge, "code": code}, ""), 200)
}

func (p *platformEnv) ownerSignIn(email string) map[string]any {
	p.t.Helper()
	old := p.capturedCode(email)
	sent := send(p.t, "POST", p.gateway+"/api/v1/owner/auth/login", "", "", map[string]any{"email": email}, "")
	return p.ownerCode(sent, p.freshCode(email, old))
}

// lastCode is the latest code delivered to destination, or nothing yet.
func (p *platformEnv) lastCode(destination string) string {
	if p.smtp != nil {
		if c := p.smtp.latestMatch(destination, codePattern); c != nil {
			return c[1]
		}
		return ""
	}
	return p.scanCode(destination)
}
