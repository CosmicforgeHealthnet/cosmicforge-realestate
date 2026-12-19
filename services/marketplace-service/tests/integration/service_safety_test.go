package integration

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestEmergencySafetyQuestions(t *testing.T) {
	var forwarded atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1); http.NotFound(w, r) }))
	defer upstream.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: upstream.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer := k.Account("safety@example.test")
	const path = "/service-requests/safety-check"
	ask := func(in map[string]any, step string) map[string]any {
		t.Helper()
		r := k.Actor(buyer, "POST", path, ids.New().String(), in)
		if r.Status != 200 || r.Data()["step"] != step || r.Data()["may_request_assessment"] != (step == "TRADE_ASSESSMENT") || !strings.Contains(r.Data()["guidance"].(string), "public emergency services") {
			t.Fatal(string(r.Raw), step)
		}
		return r.Data()
	}
	questions := map[string]bool{}
	for _, name := range []string{"PIPE_LEAK", "BLOCKED_DRAIN", "FLOOD_DRAINAGE", "ELECTRICAL_FAULT", "POWER_FAILURE", "LOCK_REPAIR", "FIRE_SYSTEM_FAULT"} {
		check := map[string]any{"incident": name}
		ask(check, "CHECK_DANGER")
		check["immediate_danger"] = "YES"
		ask(check, "PUBLIC_EMERGENCY")
		check["immediate_danger"] = "NO"
		q := ask(check, "CHECK_HAZARD")["question"].(string)
		if q == "" || questions[q] {
			t.Fatal("missing hazard prompt", name)
		}
		questions[q] = true
		check["hazard_present"] = "YES"
		ask(check, "HOLD")
		check["hazard_present"] = "NO"
		ask(check, "CHECK_ACCESS")
		check["safe_access"] = "UNKNOWN"
		ask(check, "HOLD")
		check["safe_access"] = "YES"
		ask(check, "TRADE_ASSESSMENT")
	}
	for _, name := range []string{"ACTIVE_FIRE", "SECURITY_THREAT", "TRAPPED_PERSON"} {
		ask(map[string]any{"incident": name, "immediate_danger": "NO", "hazard_present": "NO", "safe_access": "YES"}, "PUBLIC_EMERGENCY")
	}
	if got := k.Actor(buyer, "POST", path, ids.New().String(), map[string]any{"incident": "PIPE_LEAK", "contact": "private"}); got.Status != 400 {
		t.Fatal("unexpected question accepted")
	}
	d := domainkit.JobDemand{Urgent: &domainkit.UrgentRepair{Incident: "PIPE_LEAK", Safe: true, Safety: &domainkit.SafetyAnswers{Danger: "YES", Hazard: "NO", Access: "YES"}}}
	if got := k.Actor(buyer, "POST", "/service-requests", ids.New().String(), d); got.Status != 400 || forwarded.Load() != 0 {
		t.Fatal("unsafe request reached Provider", got.Status)
	}
}
