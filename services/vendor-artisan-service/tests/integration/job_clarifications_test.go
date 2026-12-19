package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseServiceClarifications(t *testing.T, k *domaintest.Kit, owner ids.ID, workspace string, input domainkit.BuyerDemand) {
	t.Helper()
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("clarification expected %d got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	client := func(actor ids.ID, method, tail string, body any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, method, "/vendor-artisan/job-requests"+tail, ids.New().String(), body)
	}
	input.Budget = 37200
	input.Access = "Private entrance at the rear"
	request := expect(client(input.Buyer, "POST", "", input), 200)["id"].(string)
	root := "/artisan/job-requests/" + request
	provider := func(action string, body any) domaintest.Response {
		return k.Actor(owner, "POST", root+"/"+action, ids.New().String(), body)
	}
	inbox := func(filters string) domaintest.Response {
		return k.Actor(owner, "GET", "/artisan/job-requests?workspace_id="+workspace+filters, "", nil)
	}
	expect(inbox("&min_budget_minor=9&max_budget_minor=3"), 400)
	expect(inbox("&urgent=yes"), 400)
	expect(inbox("&deadline_before=now"), 400)
	filtered := inbox("&service_id=" + input.Service.String() + "&min_budget_minor=37200&max_budget_minor=37200&urgent=false&region=NG-LA&property_type=RESIDENTIAL")
	expect(filtered, 200)
	if len(filtered.Items()) != 1 || !strings.Contains(string(filtered.Raw), request) || strings.Contains(string(filtered.Raw), input.Access) {
		t.Fatal("private or incomplete filtered inbox")
	}
	if strings.Contains(string(inbox("&urgent=true").Raw), request) {
		t.Fatal("ordinary request appeared in urgent inbox")
	}
	version := func(n int) map[string]int { return map[string]int{"version": n} }
	expect(k.Actor(k.Account("other-clarification@example.test"), "POST", root+"/interest", ids.New().String(), version(1)), 404)
	expect(provider("interest", version(1)), 200)
	expect(provider("interest", version(2)), 409)
	expect(provider("accept-invitation", version(2)), 200)
	expect(provider("accept-invitation", version(3)), 409)
	var notices bool
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*)=3 AND count(*) FILTER(WHERE payload->>'state'='OPEN')=1
 AND count(*) FILTER(WHERE payload->>'state'='INTEREST')=1
 AND count(*) FILTER(WHERE payload->>'state'='INVITATION_ACCEPTED')=1
 AND bool_and(payload - 'id' - 'version' - 'state'='{}'::jsonb)
 FROM outbox_events WHERE aggregate_id=$1 AND event_type='artisan.invitation.changed.v1'`, request).Scan(&notices); err != nil || !notices {
		t.Fatal("invitation outbox", err)
	}
	ask := domainkit.JobClarification{Version: 3, Topic: "MATERIALS", Detail: "Send details to private@example.test"}
	expect(provider("clarify", ask), 400)
	ask.Detail = "Will the owner supply the mortar?"
	key := ids.New().String()
	question := func() map[string]any { return expect(k.Actor(owner, "POST", root+"/clarify", key, ask), 200) }
	id := ids.MustParse(question()["id"].(string))
	if question()["id"] != id.String() {
		t.Fatal("duplicate question")
	}
	answer := domainkit.JobClarification{Version: 4, Topic: ask.Topic, Question: &id, Detail: "Owner provides mortar"}
	expect(provider("clarify", answer), 409)
	path := "/" + request + "/clarify"
	expect(client(ids.New(), "POST", path, answer), 404)
	answer.Topic = "TIMING"
	expect(client(input.Buyer, "POST", path, answer), 409)
	answer.Topic = ask.Topic
	if r := expect(client(input.Buyer, "POST", path, answer), 200); r["kind"] != "ANSWER" || r["version"] != 5.0 {
		t.Fatal(r)
	}
	answer.Version = 5
	expect(client(input.Buyer, "POST", path, answer), 409)
	history := "/" + request + "/clarifications"
	expect(client(ids.New(), "GET", history, nil), 404)
	for _, r := range []domaintest.Response{k.Actor(owner, "GET", root+"/clarifications", "", nil), client(input.Buyer, "GET", history, nil)} {
		expect(r, 200)
		if len(r.Items()) != 4 || strings.Contains(string(r.Raw), input.Access) || strings.Contains(string(r.Raw), owner.String()) || !strings.Contains(string(r.Raw), answer.Detail) {
			t.Fatal("private clarification history mismatch", string(r.Raw))
		}
	}
	decision := domainkit.BuyerJobDecision{Buyer: input.Buyer, JobDecision: domainkit.JobDecision{Version: 5, Reason: "Schedule changed"}}
	expect(client(input.Buyer, "POST", "/"+request+"/cancel", decision), 200)
	ask.Version = 6
	expect(provider("clarify", ask), 409)
}
