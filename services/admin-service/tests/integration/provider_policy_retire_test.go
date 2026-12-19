package integration

import (
	"encoding/base32"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestCategoryRetirementRequiresApprovedForwardRevision(t *testing.T) {
	var calls atomic.Int32
	var spoof atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Authorization") == "" {
			t.Error("unsigned taxonomy command")
		}
		if r.URL.Path == "/internal/v1/vendor-artisan/taxonomy/validate" {
			w.WriteHeader(204)
			return
		}
		var cmd domainkit.ProviderPolicyCommand
		if e := json.NewDecoder(r.Body).Decode(&cmd); e != nil {
			t.Error(e)
			return
		}
		if r.URL.Path != "/internal/v1/vendor-artisan/taxonomy/commands" || r.Header.Get("Idempotency-Key") != "provider-policy:"+cmd.ID.String() || cmd.Checker == cmd.Maker || !cmd.Policy.Retired || cmd.Policy.Version != 2 {
			t.Error("unapproved retirement")
		}
		calls.Add(1)
		if spoof.Load() {
			cmd.Policy.Version++
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": cmd})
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
	secret, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(expect(k.Actor(sup, "POST", "/mfa/enrol", "", nil), 201)["secret"].(string))
	expect(k.Actor(sup, "POST", "/mfa/confirm", "", map[string]any{"code": clk.code(secret)}), 200)
	step := func(path string, data any) {
		t.Helper()
		expect(k.ActorWithHeaders(sup, "POST", path, ids.New().String(), data, map[string]string{usecases.HeaderMFA: clk.code(secret)}), 200)
	}
	step("/accounts/"+rev.String()+"/roles", map[string]any{"roles": []string{"REVIEWER"}, "reason": "Assign reviewer"})

	const path = "/vendor-artisan/categories/"
	p := domainkit.ProviderPolicy{TypeID: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Role: "VENDOR", Version: 1, SchemaVersion: 1, EffectiveAt: clk.Now().UTC(), Modes: []string{"READY_STOCK"}, Conditions: []string{"NEW"}, RequiredProofs: []string{"LEGAL", "CATEGORY"}}
	draft := func() (string, map[string]any) {
		t.Helper()
		d := expect(k.Actor(rev, "POST", path+"drafts", ids.New().String(), p), 201)
		base := path + d["id"].(string)
		expect(k.Actor(rev, "POST", base+"/submit", ids.New().String(), map[string]any{"digest": d["digest"]}), 200)
		return base, map[string]any{"digest": d["digest"], "rationale": "Confirm safety policy revision"}
	}
	first, decision := draft()
	step(first+"/approve", decision)
	expect(k.Actor(sup, "POST", first+"/retire", ids.New().String(), nil), 409)
	p.Retired = true
	p.Version = 2
	p.Modes, p.Conditions, p.RequiredProofs = nil, nil, nil
	rejected, decision := draft()
	step(rejected+"/reject", decision)
	expect(k.Actor(sup, "POST", rejected+"/retire", ids.New().String(), nil), 409)
	next, decision := draft()
	expect(k.Actor(sup, "POST", next+"/retire", ids.New().String(), nil), 409)
	expect(k.Actor(rev, "POST", next+"/approve", ids.New().String(), decision), 403)
	step(next+"/approve", decision)
	expect(k.Actor(rev, "POST", next+"/retire", ids.New().String(), nil), 403)
	if calls.Load() != 0 {
		t.Fatal("unreviewed command dispatched")
	}
	spoof.Store(true)
	expect(k.Actor(sup, "POST", next+"/retire", ids.New().String(), nil), 409)
	if expect(k.Actor(sup, "GET", next, "", nil), 200)["state"] != "APPROVED" {
		t.Fatal("mismatched receipt applied")
	}
	spoof.Store(false)
	for range 2 {
		if expect(k.Actor(sup, "POST", next+"/retire", ids.New().String(), nil), 200)["state"] != "PUBLISHED" {
			t.Fatal("retirement missing")
		}
	}
	var decisions int
	if err := k.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM outbox_events WHERE event_type='admin.taxonomy.decision.v1'").Scan(&decisions); err != nil || decisions != 1 {
		t.Fatalf("expected one confirmed retirement, got %d: %v", decisions, err)
	}
	if calls.Load() != 2 {
		t.Fatal("retirement replay dispatched")
	}
}
