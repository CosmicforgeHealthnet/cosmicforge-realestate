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
}
