package integration

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestManualMailboxReview(t *testing.T) {
	var calls, phase atomic.Int32
	var first atomic.Value
	receipt := ids.New()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/v1/notifications" {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var in map[string]any
		if e := json.NewDecoder(r.Body).Decode(&in); e != nil {
			t.Error(e)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		raw, _ := json.Marshal(in)
		key := r.Header.Get("Idempotency-Key")
		if r.URL.Path != "/internal/v1/cases" || r.Header.Get("Authorization") == "" || !strings.HasPrefix(key, "mailbox-review:") || in["source_reference"] != key || in["kind"] != "HIGH_RISK" || strings.Contains(string(raw), "@") || in["challenge_id"] != nil || in["code"] != nil {
			t.Error("wrong recovery case request")
		}
		n := calls.Add(1)
		if n == 1 {
			first.Store(key)
		}
		if first.Load() != key {
			t.Error("recovery idempotency key drift")
		}
		if phase.Load() == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		in["id"] = receipt
		in["source_service"] = platform.ArtisanService
		if phase.Load() == 2 {
			in["subject_account_id"] = ids.New()
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": in})
	}))
	defer server.Close()
	t.Setenv("NOTIFICATION_SERVICE_URL", server.URL)
	t.Setenv("ADMIN_SERVICE_URL", server.URL)
	t.Setenv("VENDOR_ARTISAN_OTP_KEY", base64.RawURLEncoding.EncodeToString(security.RandomBytes(32)))
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Cfg.Loader = config.New()
		return usecases.New(rt)
	})
	const email = "lost-mailbox@example.test"
	user := k.Account(email)
	ask := func(addr string, assist bool) any {
		t.Helper()
		r := k.Actor(ids.Nil, http.MethodPost, "/auth/recovery", "", map[string]any{"email": addr, "request_review": assist})
		if r.Status != http.StatusAccepted || len(r.Data()) != 2 || r.Data()["resend_after_seconds"] == nil || r.Data()["challenge_id"] == nil {
			t.Fatal("unexpected recovery response", r.Status)
		}
		return r.Data()["challenge_id"]
	}
	ask("unknown@example.test", true)
	challenge := ask(email, false)
	for range 2 {
		if ask(email, true) != challenge {
			t.Fatal("cooldown changed")
		}
	}
	// Fail every internal HTTP attempt during the outage. Subsequent
	// sweeps first see a mismatched receipt and then a matching one.
	for i := 1; i <= 4; i++ {
		phase.Store(int32(i))
		before := calls.Load()
		if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE provider_mailbox_reviews SET next_attempt=now() WHERE state='PENDING'"); e != nil {
			t.Fatal(e)
		}
		if e := k.App.Sweep(t.Context()); e != nil {
			t.Fatal(e)
		}
		if n := calls.Load() - before; (i == 1 && n < 1) || (i == 2 || i == 3) && n != 1 || i == 4 && n != 0 {
			t.Fatalf("sweep %d made %d attempts", i, n)
		}
		var ok bool
		if e := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*)=1 AND bool_and(account_id=$1 AND
   CASE WHEN $2 THEN state='REFERRED' AND admin_case=$3 ELSE state='PENDING' AND admin_case IS NULL END)
   AND EXISTS(SELECT FROM domain_accounts WHERE id=$1 AND email=$4 AND status='ACTIVE')
   AND (SELECT count(*) FROM auth_sessions WHERE account_id=$1)=1
   FROM provider_mailbox_reviews`, user, i >= 3, receipt, email).Scan(&ok); e != nil || !ok {
			t.Fatal("case binding or login state changed", i, e)
		}
	}

}
