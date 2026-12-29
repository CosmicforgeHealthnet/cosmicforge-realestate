package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func totp(secret []byte, at time.Time, offset int64) string {
	return credentials.TOTP{}.Code(secret, credentials.Step(at)+offset)
}

func TestTOTPEnrolmentMFALoginRecoveryAndStepUp(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	// Enrolment requires fresh step-up: the sign-in counts for 5 minutes.
	h.clock.advance(6 * time.Minute)
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/me/mfa/totp/setup", token: o.access}), 403, "STEP_UP_REQUIRED")
	r := h.do(call{method: "POST", path: "/api/v1/owner/auth/step-up/challenge", token: o.access, body: map[string]any{"method": "EMAIL"}})
	h.expect(r, 202, "")
	var again usecases.ChallengeView
	r.data(t, &again)
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/auth/step-up", token: o.access,
		body: map[string]any{"method": "EMAIL", "challenge_id": again.ChallengeID, "code": "wrong"}}), 422, "INVALID_VERIFICATION_CODE")
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/auth/step-up", token: o.access,
		body: map[string]any{"method": "PASSWORD", "code": "anything"}}), 400, "INVALID_REQUEST")
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/me/mfa/totp/setup", token: o.access}), 403, "STEP_UP_REQUIRED")
	h.stepUp(o)
	r = h.do(call{method: "POST", path: "/api/v1/owner/me/mfa/totp/setup", token: o.access})
	h.expect(r, 201, "")
	var setup usecases.TOTPSetupView
	r.data(t, &setup)
	if !strings.HasPrefix(setup.OTPAuthURI, "otpauth://totp/") || setup.Secret == "" {
		t.Fatalf("%+v", setup)
	}
	secret := h.totpSecret(o)
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/me/mfa/totp/confirm", token: o.access, body: map[string]any{"code": "123456"}}), 422, "INVALID_VERIFICATION_CODE")
	r = h.do(call{method: "POST", path: "/api/v1/owner/me/mfa/totp/confirm", token: o.access, body: map[string]any{"code": totp(secret, h.clock.now(), 0)}})
	h.expect(r, 200, "")
	var rc usecases.RecoveryCodesView
	r.data(t, &rc)
	if len(rc.RecoveryCodes) != 10 {
		t.Fatalf("recovery codes %d", len(rc.RecoveryCodes))
	}
	if h.count(`SELECT count(*) FROM mfa_recovery_codes WHERE account_id=$1 AND code_hash LIKE '%-%'`, o.id) != 0 {
		t.Fatal("recovery codes must be hashed")
	}

	// Signing in with a code now requires a second factor.
	r, a := h.login(o, o.device)
	h.expect(r, 200, "")
	if a.Status != "MFA_REQUIRED" || a.Tokens != nil || len(a.MFA.Methods) < 2 {
		t.Fatalf("%+v", a)
	}
	verify := func(tok, method, code string) result {
		return h.do(call{method: "POST", path: "/api/v1/owner/auth/mfa/verify", headers: map[string]string{"X-Device-ID": o.device},
			body: map[string]any{"mfa_token": tok, "method": method, "code": code}})
	}
	h.expect(verify(a.MFA.MFAToken, "TOTP", "000000"), 401, "INVALID_CREDENTIALS")
	h.expect(verify(a.MFA.MFAToken[:40]+"x.bad", "TOTP", "000000"), 422, "INVALID_MFA_TOKEN")
	// TOTP codes are single-use: the confirmation step already used step 0.
	h.expect(verify(a.MFA.MFAToken, "TOTP", totp(secret, h.clock.now(), 0)), 401, "INVALID_CREDENTIALS")
	h.clock.advance(30 * time.Second)
	r = verify(a.MFA.MFAToken, "TOTP", totp(secret, h.clock.now(), 0))
	h.expect(r, 200, "")
	var done authResult
	r.data(t, &done)
	if done.Status != "AUTHENTICATED" || done.Tokens == nil {
		t.Fatalf("%+v", done)
	}
	if h.count(`SELECT count(*) FROM auth_sessions WHERE id=$1 AND mfa_method='TOTP'`, done.Tokens.SessionID) != 1 {
		t.Fatal("session must record the MFA method")
	}
	// The MFA token is single-use.
	h.expect(verify(a.MFA.MFAToken, "TOTP", totp(secret, h.clock.now(), 1)), 422, "INVALID_MFA_TOKEN")

	// Recovery codes work once.
	_, b := h.login(o, o.device)
	h.expect(verify(b.MFA.MFAToken, "RECOVERY_CODE", strings.ToUpper(rc.RecoveryCodes[0])), 200, "")
	_, c := h.login(o, o.device)
	h.expect(verify(c.MFA.MFAToken, "RECOVERY_CODE", rc.RecoveryCodes[0]), 401, "INVALID_CREDENTIALS")

	// The address that signed the person in is no second factor. A confirmed
	// phone number is, through notification-service.
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/auth/mfa/send", body: map[string]any{"mfa_token": c.MFA.MFAToken, "method": "EMAIL"}}), 422, "MFA_METHOD_UNAVAILABLE")
	if _, err := h.db.Pool.Exec(t.Context(), `UPDATE owner_accounts SET phone_verified_at=$2 WHERE account_id=$1`, o.id, h.clock.now()); err != nil {
		t.Fatal(err)
	}
	_, c = h.login(o, o.device)
	r = h.do(call{method: "POST", path: "/api/v1/owner/auth/mfa/send", body: map[string]any{"mfa_token": c.MFA.MFAToken, "method": "SMS"}})
	h.expect(r, 202, "")
	h.expect(verify(c.MFA.MFAToken, "SMS", h.notify.lastCode(t, o.phone)), 200, "")
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/auth/mfa/send", body: map[string]any{"mfa_token": c.MFA.MFAToken, "method": "SMS"}}), 422, "INVALID_MFA_TOKEN")

	// MFA challenge attempts are bounded.
	_, d := h.login(o, o.device)
	for i := 0; i < 5; i++ {
		verify(d.MFA.MFAToken, "TOTP", "999999")
	}
	h.clock.advance(16 * time.Minute) // let the lockout from failures lapse
	h.clock.advance(30 * time.Second)
	h.expect(verify(d.MFA.MFAToken, "TOTP", totp(secret, h.clock.now(), 0)), 422, "INVALID_MFA_TOKEN")

	// With MFA enabled the sign-in address is not a valid step-up; TOTP is.
	_, e := h.login(o, o.device)
	r = verify(e.MFA.MFAToken, "RECOVERY_CODE", rc.RecoveryCodes[1])
	var sess authResult
	r.data(t, &sess)
	h.clock.advance(6 * time.Minute)
	tok := sess.Tokens.AccessToken
	h.expect(h.do(call{method: "DELETE", path: "/api/v1/owner/me/mfa/totp", token: tok}), 403, "STEP_UP_REQUIRED")
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/auth/step-up/challenge", token: tok, body: map[string]any{"method": "EMAIL"}}), 422, "STEP_UP_METHOD_UNAVAILABLE")
	r = h.do(call{method: "POST", path: "/api/v1/owner/auth/step-up", token: tok, body: map[string]any{"method": "TOTP", "code": totp(secret, h.clock.now(), 0)}})
	h.expect(r, 200, "")
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/me/mfa/recovery-codes", token: tok}), 200, "")
	if h.count(`SELECT count(*) FROM mfa_recovery_codes WHERE account_id=$1 AND used_at IS NULL AND invalidated_at IS NULL`, o.id) != 10 {
		t.Fatal("regeneration must replace codes")
	}
	h.expect(h.do(call{method: "DELETE", path: "/api/v1/owner/me/mfa/totp", token: tok}), 204, "")
	r, f := h.login(o, o.device)
	if f.Status != "AUTHENTICATED" {
		t.Fatalf("MFA should be off: %s", r.body)
	}
	if n := h.count(`SELECT count(*) FROM notification_dispatches WHERE account_id=$1`, o.id); n < 3 {
		t.Fatalf("security alerts queued: %d", n)
	}
}

// Nothing accepts, changes or resets a password, and asking for a sign-in code
// never tells whether an account exists.
func TestSignInCodesReplacePasswordsWithoutEnumeration(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	old := map[string]any{"email": o.email, "password": "correct horse battery", "current_password": "correct horse battery", "new_password": "brand new password"}
	for _, path := range []string{"/auth/password/forgot", "/auth/password/reset", "/auth/forgot-password", "/auth/reset-password", "/me/password"} {
		h.expect(h.do(call{method: "POST", path: "/api/v1/owner" + path, token: o.access, body: old}), 410, "PASSWORDS_NOT_USED")
	}
	r, _ := h.auth("login", o.device, map[string]any{"email": o.email, "password": "correct horse battery"})
	h.expect(r, 400, "INVALID_JSON")
	h.expect(h.do(call{method: "GET", path: "/api/v1/owner/me", token: o.access}), 200, "")

	unknown, _ := h.auth("otp/request", o.device, map[string]any{"email": "ghost@example.com"})
	known, _ := h.auth("otp/request", o.device, map[string]any{"email": o.email})
	h.expect(unknown, 202, "")
	h.expect(known, 202, "")
	var ku, kk usecases.ChallengeView
	unknown.data(t, &ku)
	known.data(t, &kk)
	if ku.Channel != kk.Channel || ku.DeliveryStatus != kk.DeliveryStatus || (ku.DestinationHint == "") != (kk.DestinationHint == "") {
		t.Fatalf("responses differ: %+v vs %+v", ku, kk)
	}
	h.app.Service.Wait() // background delivery
	code := h.notify.lastCode(t, o.email)
	verify := func(id ids.ID, code string) result {
		r, _ := h.auth("otp/verify", o.device, map[string]any{"challenge_id": id, "code": code})
		return r
	}
	h.expect(verify(ku.ChallengeID, code), 422, "INVALID_VERIFICATION_CODE")
	h.expect(verify(kk.ChallengeID, "wrong"), 422, "INVALID_VERIFICATION_CODE")
	h.expect(verify(kk.ChallengeID, code), 200, "")
	h.expect(verify(kk.ChallengeID, code), 422, "INVALID_VERIFICATION_CODE")
	r, _ = h.auth("otp/request", o.device, map[string]any{"email": o.email, "phone": "+2348000000000"})
	h.expect(r, 400, "INVALID_REQUEST")
}

// A sign-in that waits while the account's address changes must not succeed with
// the code sent to the earlier address.
func TestSignInCodeCannotOutliveItsAddress(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	r, _ := h.auth("login", o.device, map[string]any{"email": o.email})
	h.expect(r, 202, "")
	var ch usecases.ChallengeView
	r.data(t, &ch)
	h.app.Service.Wait()
	code := h.notify.lastCode(t, o.email)
	sessions := h.count(`SELECT count(*) FROM auth_sessions WHERE account_id=$1`, o.id)
	tx, err := h.db.Pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), `SELECT account_id FROM owner_accounts WHERE account_id=$1 FOR UPDATE`, o.id); err != nil {
		t.Fatal(err)
	}
	done := make(chan result, 1)
	go func() {
		r, _ := h.auth("otp/verify", o.device, map[string]any{"challenge_id": ch.ChallengeID, "code": code})
		done <- r
	}()
	testkit.Eventually(t, 5*time.Second, func() bool {
		return h.count(`SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`) > 0
	}, "sign-in reaches the account lock")
	if _, err := tx.Exec(t.Context(), `UPDATE owner_accounts SET email='moved@example.com' WHERE account_id=$1`, o.id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		h.expect(r, 422, "INVALID_VERIFICATION_CODE")
	case <-time.After(5 * time.Second):
		t.Fatal("the waiting sign-in did not finish")
	}
	if h.count(`SELECT count(*) FROM auth_sessions WHERE account_id=$1`, o.id) != sessions {
		t.Fatal("the earlier address signed in")
	}
}

// People who had a password keep their account, contacts, sessions and history,
// and sign in with a code to the same account.
func TestPasswordlessMigrationKeepsEveryAccount(t *testing.T) {
	h := newHarness(t)
	migrator, err := migrate.Open(h.db.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer migrator.Close()
	if err := migrate.DownTo(t.Context(), migrator, migrations.FS, 41); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := h.db.Pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	now := h.clock.now()
	o := &owner{id: ids.New(), email: "earlier@example.com", device: "device-earlier-1"}
	exec(`INSERT INTO owner_accounts(account_id,status,email,email_verified_at,display_name,password_hash,password_changed_at,status_changed_at,created_at,updated_at)
		VALUES($1,'ACTIVE',$2,$3,'Earlier Owner','$argon2id$v=19$earlier',$3,$3,$3,$3)`, o.id, o.email, now)
	exec(`INSERT INTO account_status_history(history_id,account_id,to_status,reason_code,actor_type,account_version,occurred_at) VALUES($1,$2,'ACTIVE','REGISTERED','USER',1,$3)`, ids.New(), o.id, now)
	session, reset := ids.New(), ids.New()
	exec(`INSERT INTO auth_sessions(id,account_id,created_at,expires_at,last_refreshed_at,auth_method,authenticated_at) VALUES($1,$2,$3,$4,$3,'PASSWORD',$3)`, session, o.id, now, now.Add(time.Hour))
	exec(`INSERT INTO auth_challenges(challenge_id,account_id,purpose,channel,destination,secret_hash,max_attempts,delivery_status,created_at,expires_at) VALUES($1,$2,'PASSWORD_RESET','EMAIL',$3,repeat('a',64),5,'ACCEPTED',$4,$5)`, reset, o.id, o.email, now, now.Add(time.Hour))
	if err := migrate.Up(t.Context(), migrator, migrations.FS); err != nil {
		t.Fatal(err)
	}
	r, a := h.login(o, o.device)
	h.expect(r, 200, "")
	if a.Status != "AUTHENTICATED" || a.Account.AccountID != o.id || a.Account.DisplayName != "Earlier Owner" {
		t.Fatalf("signed in to something else: %s", r.body)
	}
	for sql, want := range map[string]int{
		`SELECT count(*) FROM auth_sessions WHERE account_id=$1 AND auth_method='PASSWORD' AND revoked_at IS NULL`:             1,
		`SELECT count(*) FROM account_status_history WHERE account_id=$1`:                                                      1,
		`SELECT count(*) FROM auth_challenges WHERE account_id=$1 AND purpose='PASSWORD_RESET' AND invalidated_at IS NOT NULL`: 1,
	} {
		if n := h.count(sql, o.id); n != want {
			t.Errorf("%d rows, want %d: %s", n, want, sql)
		}
	}
	if h.count(`SELECT count(*) FROM information_schema.columns WHERE table_schema='po_owner' AND column_name LIKE 'password%'`) != 0 {
		t.Fatal("password material remains")
	}
	// The change is not reversed under accounts that no longer have a password.
	if err := migrate.DownTo(t.Context(), migrator, migrations.FS, 41); err == nil {
		t.Fatal("accounts were returned to a schema that needs passwords")
	}
}

func TestCodeAttemptsAreBounded(t *testing.T) {
	h := newHarness(t)
	o := h.register(false)
	r := h.do(call{method: "POST", path: "/api/v1/owner/me/email/verification", token: o.access})
	var ch usecases.ChallengeView
	r.data(t, &ch)
	for i := 0; i < 5; i++ {
		h.do(call{method: "POST", path: "/api/v1/owner/me/email/verification/confirm", token: o.access, body: map[string]any{"challenge_id": ch.ChallengeID, "code": "000000"}})
	}
	code := h.notify.lastCode(t, o.email)
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/me/email/verification/confirm", token: o.access,
		body: map[string]any{"challenge_id": ch.ChallengeID, "code": code}}), 422, "INVALID_VERIFICATION_CODE")
	// Expiry.
	r = h.do(call{method: "POST", path: "/api/v1/owner/me/email/verification", token: o.access})
	r.data(t, &ch)
	code = h.notify.lastCode(t, o.email)
	h.clock.advance(11 * time.Minute)
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/me/email/verification/confirm", token: o.access,
		body: map[string]any{"challenge_id": ch.ChallengeID, "code": code}}), 422, "INVALID_VERIFICATION_CODE")
}

func TestPhoneVerificationAndOTPLogin(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	phone := "+2348031234567"
	r := h.do(call{method: "POST", path: "/api/v1/owner/me/phone/verification", token: o.access, body: map[string]any{"phone": phone}})
	h.expect(r, 202, "")
	var ch usecases.ChallengeView
	r.data(t, &ch)
	if ch.Channel != "SMS" || !strings.HasSuffix(ch.DestinationHint, "4567") || strings.Contains(ch.DestinationHint, "803") {
		t.Fatalf("%+v", ch)
	}
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/me/phone/verification/confirm", token: o.access,
		body: map[string]any{"challenge_id": ch.ChallengeID, "code": h.notify.lastCode(t, phone)}}), 200, "")
	// A second account cannot claim the same verified phone.
	p := h.register(true)
	r = h.do(call{method: "POST", path: "/api/v1/owner/me/phone/verification", token: p.access, body: map[string]any{"phone": phone}})
	r.data(t, &ch)
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/me/phone/verification/confirm", token: p.access,
		body: map[string]any{"challenge_id": ch.ChallengeID, "code": h.notify.lastCode(t, phone)}}), 409, "PHONE_ALREADY_REGISTERED")

	// OTP sign-in; unknown numbers get an indistinguishable response.
	ghost := h.do(call{method: "POST", path: "/api/v1/owner/auth/otp/request", body: map[string]any{"phone": "+2348099999999"}})
	h.expect(ghost, 202, "")
	r = h.do(call{method: "POST", path: "/api/v1/owner/auth/otp/request", body: map[string]any{"phone": phone}})
	h.expect(r, 202, "")
	r.data(t, &ch)
	h.app.Service.Wait()
	var g usecases.ChallengeView
	ghost.data(t, &g)
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/auth/otp/verify", body: map[string]any{"challenge_id": g.ChallengeID, "code": "123456"}}), 422, "INVALID_VERIFICATION_CODE")
	r = h.do(call{method: "POST", path: "/api/v1/owner/auth/otp/verify", headers: map[string]string{"X-Device-ID": o.device},
		body: map[string]any{"challenge_id": ch.ChallengeID, "code": h.notify.lastCode(t, phone)}})
	h.expect(r, 200, "")
	var a authResult
	r.data(t, &a)
	if a.Status != "AUTHENTICATED" || h.count(`SELECT count(*) FROM auth_sessions WHERE id=$1 AND auth_method='PHONE_OTP'`, a.Tokens.SessionID) != 1 {
		t.Fatalf("%s", r.body)
	}
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/auth/otp/request", body: map[string]any{"phone": "0803"}}), 400, "INVALID_REQUEST")
}

func TestNotificationOutageIsReportedNotFaked(t *testing.T) {
	h := newHarness(t)
	o := h.register(false)
	h.notify.set("down")
	r := h.do(call{method: "POST", path: "/api/v1/owner/me/email/verification", token: o.access})
	h.expect(r, 503, "NOTIFICATION_UNAVAILABLE")
	if h.count(`SELECT count(*) FROM auth_challenges WHERE account_id=$1 AND delivery_status='UNKNOWN'`, o.id) != 1 {
		t.Fatal("unknown outcome must be recorded")
	}
	h.notify.set("reject")
	h.expect(h.do(call{method: "POST", path: "/api/v1/owner/me/email/verification", token: o.access}), 503, "NOTIFICATION_UNAVAILABLE")
	if h.count(`SELECT count(*) FROM auth_challenges WHERE account_id=$1 AND delivery_status='FAILED'`, o.id) != 1 {
		t.Fatal("definite failure must be recorded")
	}
	// Definitely rejected alerts are dead-lettered, not retried forever.
	h.notify.set("")
	h.login(o, o.device)
	h.login(o, "other-device-123")
	h.notify.set("reject")
	if err := h.app.WorkerRunner(nil, "w").Once(t.Context()); err != nil {
		t.Fatal(err)
	}
	if h.count(`SELECT count(*) FROM notification_dispatches WHERE account_id=$1 AND status='DEAD'`, o.id) != 1 {
		t.Fatal("rejected alert must be dead-lettered")
	}
	st, _ := h.app.Service.DispatchQueueStats(t.Context())
	if st.Dead != 1 {
		t.Fatalf("%+v", st)
	}
}
