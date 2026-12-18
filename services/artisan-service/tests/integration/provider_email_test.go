package integration

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestProviderEmailAccessCreatesOrReusesIdentity(t *testing.T) {
	codes := make(chan string, 5)
	mailer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var message struct {
			Template  string            `json:"template_key"`
			Variables map[string]string `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&message); err != nil || r.URL.Path != "/internal/v1/notifications" ||
			r.Header.Get("Authorization") == "" || r.Header.Get("Idempotency-Key") == "" ||
			message.Template != "account.verification_code" || len(message.Variables["code"]) != 6 {
			t.Error("invalid signed email notification request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		codes <- message.Variables["code"]
		w.WriteHeader(http.StatusAccepted)
	}))
	defer mailer.Close()
	t.Setenv("NOTIFICATION_SERVICE_URL", mailer.URL)
	t.Setenv("VENDOR_ARTISAN_OTP_KEY", base64.RawURLEncoding.EncodeToString(security.RandomBytes(32)))
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Loader = config.New()
		return usecases.New(rt)
	})
	call := func(path string, body any, want int) domaintest.Response {
		t.Helper()
		r := k.Actor(ids.Nil, http.MethodPost, "/auth/otp/"+path, "", body)
		if r.Status != want {
			t.Fatalf("%s returned %d, want %d", path, r.Status, want)
		}
		return r
	}
	request := func(email string) string {
		t.Helper()
		r := call("request", map[string]string{"email": email, "purpose": "ACCESS"}, http.StatusAccepted)
		id, _ := r.Data()["challenge_id"].(string)
		if id == "" {
			t.Fatal("challenge ID missing")
		}
		return id
	}
	deliver := func() string {
		t.Helper()
		if err := k.App.Sweep(t.Context()); err != nil {
			t.Fatal(err)
		}
		select {
		case code := <-codes:
			return code
		default:
			t.Fatal("verification email was not requested")
			return ""
		}
	}
	const newEmail = "new-provider@example.test"
	challenge := request(newEmail)
	if request(newEmail) != challenge {
		t.Fatal("request retry replaced the active challenge during cooldown")
	}
	var before int
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM domain_accounts WHERE email=$1`, newEmail).Scan(&before); err != nil || before != 0 {
		t.Fatalf("an unverified address reserved an account: %v", err)
	}
	code := deliver()
	input := map[string]string{"challenge_id": challenge, "code": code}
	created := call("verify", input, http.StatusOK)
	call("verify", input, http.StatusBadRequest)
	newID, _ := created.Data()["account_id"].(string)
	var roles []string
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT roles FROM domain_accounts WHERE id=$1 AND email_verified_at IS NOT NULL`, newID).Scan(&roles); err != nil || len(roles) != 0 {
		t.Fatalf("new account verification or role isolation failed: %v", err)
	}
	if r := k.Actor(ids.Nil, http.MethodPost, "/auth/login", "", map[string]string{"email": newEmail, "password": "dummy-password-for-timing-only"}); r.Status != http.StatusUnauthorized {
		t.Fatalf("passwordless account accepted password login: %d", r.Status)
	}

	const legacyEmail = "existing-artisan@example.test"
	legacy := k.Account(legacyEmail)
	challenge = request(legacyEmail)
	code = deliver()
	loggedIn := call("verify", map[string]string{"challenge_id": challenge, "code": code}, http.StatusOK)
	if loggedIn.Data()["account_id"] != legacy.String() {
		t.Fatal("email sign-in replaced the legacy account")
	}

	challenge = request("attempts@example.test")
	code = deliver()
	for range 5 {
		call("verify", map[string]string{"challenge_id": challenge, "code": "wrong!"}, http.StatusBadRequest)
	}
	call("verify", map[string]string{"challenge_id": challenge, "code": code}, http.StatusBadRequest)

	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	expired := request("expired@example.test")
	expiredCode := deliver()
	exec("UPDATE provider_email_challenges SET created_at=now()-interval '12 minutes', expires_at=now()-interval '2 minutes' WHERE id=$1", expired)
	call("verify", map[string]string{"challenge_id": expired, "code": expiredCode}, 400)

	session, second := ids.New(), ids.New()
	for _, id := range []ids.ID{session, second} {
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at) VALUES($1,$2,now(),now(),now()+interval '1 hour')", id, legacy)
	}
	act := func(sid ids.ID, path string, body any, want int) domaintest.Response {
		t.Helper()
		actor := legacy
		if sid.IsZero() {
			actor = ids.Nil
		}
		r := k.ActorSession(actor, sid, "POST", "/auth/"+path, "", body)
		if r.Status != want {
			t.Fatalf("%s got %d want %d", path, r.Status, want)
		}
		return r
	}
	const nextEmail = "changed-address@example.test"
	destination := map[string]string{"email": nextEmail}
	act(session, "email-change", destination, 403)
	step := act(session, "step-up/request", nil, 202).Data()["challenge_id"].(string)
	act(session, "step-up/verify", map[string]string{"challenge_id": step, "code": deliver()}, 200)
	req := act(session, "email-change", destination, 202)
	replacement := req.Data()["challenge_id"].(string)
	if replacement != act(session, "email-change", destination, 202).Data()["challenge_id"] {
		t.Fatal("mailbox retry changed challenge")
	}
	proof := map[string]string{"challenge_id": replacement, "code": deliver()}
	call("verify", proof, 400)
	act(second, "email-change/verify", proof, 400)
	act(ids.Nil, "recovery/verify", proof, 400)
	act(session, "email-change/verify", proof, 204)
	act(session, "email-change/verify", proof, 401)
	check := func(want int) {
		t.Helper()
		var n int
		if e := k.RT.Pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM auth_sessions WHERE account_id=a.id AND revoked_at IS NULL) FROM domain_accounts a WHERE a.email=$1 AND a.id=$2 AND password_hash='' AND email_verified_at IS NOT NULL", nextEmail, legacy).Scan(&n); e != nil || n != want {
			t.Fatalf("session count %d want %d %v", n, want, e)
		}
	}
	check(0)
	unknown := act(ids.Nil, "recovery", map[string]string{"email": "unknown@example.test"}, 202)
	act(ids.Nil, "recovery/verify", map[string]any{"challenge_id": unknown.Data()["challenge_id"], "code": "000000"}, 400)
	recovery := act(ids.Nil, "recovery", destination, 202)
	if len(unknown.Data()) != len(recovery.Data()) {
		t.Fatal("account enumeration")
	}
	recoverCode := map[string]any{"challenge_id": recovery.Data()["challenge_id"], "code": deliver()}
	if act(ids.Nil, "recovery/verify", recoverCode, 200).Data()["account_id"] != legacy.String() {
		t.Fatal("recovery changed account")
	}
	act(ids.Nil, "recovery/verify", recoverCode, 400)
	check(1)
}
