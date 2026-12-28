package integration

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestProviderEmailAccessCreatesOrReusesIdentity(t *testing.T) {
	codes := make(chan string, 5)
	var failNext atomic.Bool
	var capturedKey atomic.Value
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
		capturedKey.Store(r.Header.Get("Idempotency-Key"))
		codes <- message.Variables["code"]
		if failNext.Swap(false) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer mailer.Close()
	t.Setenv("NOTIFICATION_SERVICE_URL", mailer.URL)
	t.Setenv("VENDOR_ARTISAN_OTP_KEY", base64.RawURLEncoding.EncodeToString(security.RandomBytes(32)))
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Loader = config.New()
		t.Setenv("ARTISAN_LEGACY_SELF_REGISTRATION", "false")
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
	// An unknown address gets the usual answer and no message.
	challenge := request(newEmail)
	if request(newEmail) != challenge {
		t.Fatal("request retry replaced the active challenge during cooldown")
	}
	if err := k.App.Sweep(t.Context()); err != nil || len(codes) != 0 {
		t.Fatalf("a code went to an address without an account: %v", err)
	}
	registered := k.Actor(ids.Nil, http.MethodPost, "/auth/register", "", map[string]string{"email": newEmail, "phone": domaintest.Phone(newEmail), "display_name": "New Provider"})
	if registered.Status != http.StatusAccepted {
		t.Fatalf("register %d %s", registered.Status, registered.Raw)
	}
	challenge = registered.Data()["challenge_id"].(string)
	var before int
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM domain_accounts WHERE email=$1`, newEmail).Scan(&before); err != nil || before != 0 {
		t.Fatalf("an unverified address reserved an account: %v", err)
	}
	code := k.Code(newEmail)
	input := map[string]string{"challenge_id": challenge, "code": code}
	var created domaintest.Response
	rejected := 0
	for _, r := range concurrentRequests(t, "otp", 12, func(_ int) domaintest.Response {
		return k.Actor(ids.Nil, http.MethodPost, "/auth/otp/verify", "", input)
	}) {
		switch r.Status {
		case 200:
			created = r
		case 400:
			rejected++
		default:
			t.Fatalf("unexpected email verification status %d", r.Status)
		}
	}
	if rejected != 11 || created.Status != 200 {
		t.Fatal("the challenge did not yield exactly one session")
	}
	var accounts, sessionCount int
	if err := k.RT.Pool.QueryRow(t.Context(), "SELECT count(DISTINCT a.id),count(s.id) FROM domain_accounts a LEFT JOIN auth_sessions s ON s.account_id=a.id WHERE a.email=$1", newEmail).Scan(&accounts, &sessionCount); err != nil || accounts != 1 || sessionCount != 1 {
		t.Fatalf("concurrent registration created %d accounts and %d sessions: %v", accounts, sessionCount, err)
	}
	call("verify", input, http.StatusBadRequest)
	newID, _ := created.Data()["account_id"].(string)
	var roles []string
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT roles FROM domain_accounts WHERE id=$1 AND email_verified_at IS NOT NULL`, newID).Scan(&roles); err != nil || len(roles) != 0 {
		t.Fatalf("new account verification or role isolation failed: %v", err)
	}
	if r := k.Actor(ids.Nil, http.MethodPost, "/auth/login", "", map[string]string{"email": newEmail, "password": "dummy-password-for-timing-only"}); r.Status != http.StatusBadRequest {
		t.Fatalf("a password was accepted as input: %d", r.Status)
	}
	for _, email := range []string{"attempts@example.test", "retry@example.test", "expired@example.test"} {
		k.Account(email)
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
	retry := request("retry@example.test")
	failNext.Store(true)
	failed := deliver()
	firstKey := capturedKey.Load()
	if err := k.App.Sweep(ctx); err != nil || len(codes) != 0 {
		t.Fatalf("retried before deadline: %v", err)
	}
	exec("UPDATE provider_email_challenges SET next_delivery_at=now() WHERE id=$1", retry)
	if deliver() != failed || firstKey != capturedKey.Load() {
		t.Fatal("delivery retry changed the challenge or dispatch key")
	}
	var good bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT delivery_attempts=2 AND accepted_at IS NOT NULL AND length(code_digest)=64 AND code_digest<>$2 FROM provider_email_challenges WHERE id=$1`, retry, failed).Scan(&good); err != nil || !good {
		t.Fatalf("delivery or digest mismatch: %v", err)
	}
	call("verify", map[string]string{"challenge_id": retry, "code": failed}, 200)
	exec("UPDATE provider_email_challenges SET created_at=now()-interval '26 hours',expires_at=now()-interval '25 hours' WHERE id=$1", retry)
	if err := k.App.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if err := k.RT.Pool.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM provider_email_challenges WHERE id=$1) AND NOT EXISTS(SELECT FROM outbox_events WHERE payload ?| ARRAY['code','otp','code_digest','password','access_token','refresh_token'])`, retry).Scan(&good); err != nil || !good {
		t.Fatalf("expired challenge retained or credential fields in outbox: %v", err)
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
		if e := k.RT.Pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM auth_sessions WHERE account_id=a.id AND revoked_at IS NULL) FROM domain_accounts a WHERE a.email=$1 AND a.id=$2 AND email_verified_at IS NOT NULL", nextEmail, legacy).Scan(&n); e != nil || n != want {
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
	var current ids.ID
	if e := k.RT.Pool.QueryRow(ctx, "SELECT id FROM auth_sessions WHERE account_id=$1 AND revoked_at IS NULL", legacy).Scan(&current); e != nil {
		t.Fatal(e)
	}
	target := ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at) VALUES($1,$2,now(),now(),now()+interval '1 hour')", target, legacy)
	endpoint := "/auth/sessions/" + target.String()
	if res := k.Actor(ids.MustParse(newID), "DELETE", endpoint, "", nil); res.Status != 404 {
		t.Fatalf("foreign session %d", res.Status)
	}
	for range 2 {
		if res := k.ActorSession(legacy, current, "DELETE", endpoint, "", nil); res.Status != 204 {
			t.Fatalf("revoke %d", res.Status)
		}
	}
	check(1)
	act(current, "logout-all", nil, 204)
	check(0)
	var one, all, unscoped int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE payload->>'scope'='ONE'),count(*) FILTER(WHERE payload->>'scope'='ALL'),
     count(*) FILTER(WHERE payload-'count'-'scope'<>'{}'::jsonb OR payload->>'count'<>'1')
     FROM outbox_events WHERE event_type='artisan.session.revoked.v1' AND aggregate_id=$1`, legacy).Scan(&one, &all, &unscoped); err != nil || one != 1 || all != 1 || unscoped != 0 {
		t.Fatalf("unexpected session audit events: %d %d %d %v", one, all, unscoped, err)
	}
}
