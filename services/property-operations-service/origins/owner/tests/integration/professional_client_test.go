package integration

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/originfixture"
	ohttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// PS-INT-01 and PS-INT-05, owner half: an owner works with professionals in
// their own session, and only a fresh second factor binds or pays.
func TestOwnerWorksWithProfessionals(t *testing.T) {
	h := newHarness(t)
	work := originfixture.NewWork(t, h.app.Cfg.Identity.Signer)
	h.app.Service.Projects, h.app.Service.SupplyPayments, h.app.Service.SupplyEntity = work.Client, work.Client, "cosmicforge-ng"
	o := h.register(true)
	const base = "/api/v1/owner/professional-services"
	h.secure(o) // the account has a second factor
	sessions := h.srv
	stepUp := func() {
		t.Helper()
		work := h.srv
		h.srv = sessions
		h.secure(o)
		h.srv = work
	}
	h.srv = httptest.NewServer(ohttp.NewProfessionalRouter(ohttp.Config{Service: h.app.Service, Verifier: h.app.Cfg.Identity.Verifier, Logger: h.app.Log}, base))
	t.Cleanup(h.srv.Close)
	do := func(token, method, path string, body any) result {
		return h.do(call{method: method, path: base + path, token: token, body: body, key: "k-" + ids.New().String()})
	}
	h.expect(do(o.access, "GET", "/offerings", nil), 200, "")
	h.expect(do("", "GET", "/reports", nil), 401, "")
	h.expect(h.do(call{method: "GET", path: base + "/reports", token: o.access, noGateway: true}), 401, "")
	h.expect(h.do(call{method: "GET", path: base + "/reports", token: o.access, actorDomain: platform.DomainIndividualOwner, actorID: ids.New()}), 401, "")
	h.expect(do(o.access, "GET", "/reports", nil), 200, "")
	h.expect(do(o.access, "POST", "/requests", map[string]any{"service": "TITLE_SEARCH"}), 200, "")
	got := work.Calls("/professionals/requests")
	if len(got) != 1 || got[0].Caller != string(platform.IndividualOwnerService) || got[0].Domain != string(platform.DomainIndividualOwner) || got[0].Actor != tokenSubject(o.access).String() || got[0].Org != "" {
		t.Fatalf("request %+v", got)
	}
	answer, pay := "/charges/"+work.Charge.String()+"/answer", "/charges/"+work.Charge.String()+"/pay"
	yes := map[string]any{"digest": work.Digest, "approve": true}
	h.clock.advance(6 * time.Minute) // the sign-in no longer counts as fresh
	h.expect(do(o.access, "POST", answer, yes), 403, "STEP_UP_REQUIRED")
	h.expect(do(o.access, "POST", pay, nil), 403, "STEP_UP_REQUIRED")
	if len(work.Calls("/charges/")) != 0 {
		t.Fatal("a step without a second factor was sent")
	}
	stepUp()
	h.expect(do(o.access, "POST", answer, yes), 200, "")
	h.expect(do(o.access, "POST", pay, nil), 409, "")
	wallet := work.Calls("/wallets/ensure")
	if len(wallet) != 1 || wallet[0].Body["role"] != "OWNER" || wallet[0].Body["account_id"] != tokenSubject(o.access).String() || wallet[0].Body["registration_ref"] != "owner-registration:"+tokenSubject(o.access).String() {
		t.Fatalf("wallet %+v", wallet)
	}
	originfixture.SameRoutes(t, h.srv.Config.Handler, "/api/v1/owner/professional-services")
}
