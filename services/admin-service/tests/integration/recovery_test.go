package integration

import (
	"encoding/base32"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

func TestProviderReplayGovernance(t *testing.T) {
	ctx := t.Context()
	dead := time.Now().UTC().Truncate(time.Microsecond)
	event := ids.New()
	var accepted atomic.Pointer[domainkit.ReplayDecision]
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned command")
		}
		w.Header().Set("Content-Type", "application/json")
		send := func(o any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": o}) }
		switch {
		case r.Method == "POST" && r.URL.Path == "/internal/v1/vendor-artisan/reconciliation/"+event.String()+"/replay":
			var d domainkit.ReplayDecision
			if json.NewDecoder(r.Body).Decode(&d) != nil || !d.Valid() || !d.Failure.Equal(dead) || d.Event != event || r.Header.Get("Idempotency-Key") != "requeue:"+d.Command.String() || !accepted.CompareAndSwap(nil, &d) {
				t.Error("unsafe or duplicate replay")
			}
			w.WriteHeader(503)
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/internal/v1/vendor-artisan/commands/"):
			d := accepted.Load()
			if d == nil || !strings.HasSuffix(r.URL.Path, d.Command.String()) {
				t.Error("wrong receipt")
				return
			}
			send(domainkit.ReplayReceipt{Decision: *d, State: "REQUEUED"})
		case r.Method == "GET" && r.URL.Path == "/internal/v1/vendor-artisan/reconciliation/"+event.String():
			send(domainkit.OutboxObservation{Event: event, Type: "artisan.transport.changed.v1", State: "DEAD", Failure: &dead, Attempts: 10})
		default:
			t.Error("unknown request")
		}
	}))
	defer provider.Close()
	sealer, _ := totp.NewSealer("mfa-test", []byte("0123456789abcdef0123456789abcdef"))
	clk := &clock{now: time.Now().UTC()}
	k := domaintest.New(t, platform.AdminService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Now = clk.Now
		client, e := httpx.NewClient(httpx.ClientConfig{BaseURL: provider.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if e != nil {
			t.Fatal(e)
		}
		return usecases.NewWith(rt, usecases.Deps{Sealer: sealer, Subjects: map[platform.Service]*httpx.Client{platform.ArtisanService: client}})
	})
	sup, rev := k.Account("supervisor@admin.test"), k.Account("reviewer@admin.test")
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	base := "/vendor-artisan/complaints"
	expect(k.Actor(rev, "GET", base, "", nil), 403)
	secret, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(expect(k.Actor(sup, "POST", "/mfa/enrol", "", nil), 201)["secret"].(string))
	expect(k.Actor(sup, "POST", "/mfa/confirm", "", map[string]any{"code": clk.code(secret)}), 200)
	step := func(path string, data any) {
		t.Helper()
		expect(k.ActorWithHeaders(sup, "POST", path, ids.New().String(), data, map[string]string{usecases.HeaderMFA: clk.code(secret)}), 200)
	}
	step("/accounts/"+rev.String()+"/roles", map[string]any{"roles": []string{"REVIEWER"}, "reason": "Assign reviewer"})

	path := "/vendor-artisan/reconciliation/" + event.String()
	expect(k.Actor(rev, "GET", path, "", nil), 200)
	in := map[string]any{"reason_code": "ACL_RESTORED", "dead_at": dead}
	expect(k.Actor(sup, "POST", path+"/propose", ids.New().String(), in), 403)
	command := expect(k.Actor(rev, "POST", path+"/propose", ids.New().String(), in), 201)["id"].(string)
	expect(k.Actor(rev, "POST", path+"/propose", ids.New().String(), in), 409)
	approve := "/vendor-artisan/commands/" + command + "/decide"
	decision := map[string]any{"approve": true}
	expect(k.Actor(rev, "POST", approve, ids.New().String(), decision), 403)
	if r := k.Actor(sup, "POST", approve, ids.New().String(), decision); r.Status < 400 {
		t.Fatal("step-up missing")
	}
	step(approve, decision)
	if e := k.App.Sweep(ctx); e == nil {
		t.Fatal("unknown delivery should be retained")
	}
	if _, err := k.RT.Pool.Exec(ctx, "UPDATE admin_provider_replays SET next_attempt=now() WHERE id=$1", command); err != nil {
		t.Fatal(err)
	}
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	history := expect(k.Actor(sup, "GET", path, "", nil), 200)["commands"].([]any)
	if len(history) != 1 || history[0].(map[string]any)["state"] != "CONFIRMED" {
		t.Fatal(history)
	}
}
