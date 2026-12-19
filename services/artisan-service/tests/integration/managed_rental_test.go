package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func exerciseManagedRental(t *testing.T, k *domaintest.Kit, owner, equipment ids.ID, start time.Time, photo func() ids.ID, fund func(domainkit.RentalBacking), advance func()) {
	t.Helper()
	org, command, actor, session := ids.New(), ids.New(), ids.New(), ids.New()
	g := domainkit.ManagedGrant{Command: command, Assignment: command, Property: ids.New(), Actor: actor, Manager: actor, Approval: ids.New(), Action: domainkit.ManagedRental, Digest: strings.Repeat("b", 64),
		RentalAuthority: &domainkit.SupplyRentalAuthority{Principal: org}, Terms: domainkit.ManagedTerms{SourceVersion: 1, Listing: equipment, Revision: 1, Currency: "NGN", Amount: 9040, RentalTax: 40, RentalDeposit: 5000, Deadline: time.Now().UTC().Add(time.Minute), Start: &start, Duration: 1}}
	k.Business.Reply = func(c domaintest.Call) (int, any) {
		if c.Path != domainkit.BusinessPrefix+"/managed-supply/"+command.String() || c.Org != org {
			t.Error("wrong mandate scope")
		}
		return 200, g
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		if want >= 400 {
			return nil
		}
		return r.Data()
	}
	const base = "/vendor-artisan/managed-supply"
	dispatch := domainkit.ManagedDispatch{Source: "BUSINESS", Command: command, Organisation: &org}
	hold := expect(k.Service(platform.BusinessOperationsService, org, "POST", base, ids.New().String(), dispatch), 201)
	id := ids.MustParse(hold["id"].(string))
	status := base + "/" + command.String() + "/status?organisation_id=" + org.String()
	read := func() map[string]any {
		return expect(k.Service(platform.BusinessOperationsService, org, "GET", status, "", nil), 200)
	}
	if read()["state"] != "HELD" {
		t.Fatal("missing rental reservation")
	}
	var digest string
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT agreement->>'digest' FROM vendor_rentals WHERE id=$1", id).Scan(&digest); e != nil {
		t.Fatal(e)
	}
	if _, e := k.RT.Pool.Exec(t.Context(), "INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner); e != nil {
		t.Fatal(e)
	}
	vendor := "/vendor/rentals/" + id.String() + "/"
	body := map[string]any{"digest": digest, "version": 1}
	expect(k.Actor(owner, "POST", vendor+"earnings", ids.New().String(), body), 403)
	expect(k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: id}, "POST", "/vendor-artisan/rentals/"+id.String()+"/cancel", ids.New().String(), body), 404)
	post := func(action string, want int) {
		t.Helper()
		expect(k.ActorSession(owner, session, "POST", vendor+action, ids.New().String(), body), want)
	}
	g.Terms.RentalDeposit = 0
	post("earnings", 409)
	g.Terms.RentalDeposit = 5000
	post("earnings", 200)
	current := read()
	raw, _ := json.Marshal(current["invoice"])
	var i domainkit.SupplyInvoice
	if e := json.Unmarshal(raw, &i); e != nil || i.Command != command || i.Order != id || i.Rental == nil || i.Rental.Agreement != digest || i.Amount != 9040 || i.Rental.Deposit != 5000 || i.Tax != 40 || i.Digest != i.ComputeDigest() || current["state"] != "PAYMENT_PENDING" {
		t.Fatal("immutable rental invoice missing", e)
	}
	decision := base + "/" + id.String() + "/decision"
	decide := func(want int) {
		t.Helper()
		expect(k.Service(platform.BusinessOperationsService, org, "POST", decision, ids.New().String(), g.Decision), want)
	}
	g.Decision = &domainkit.SupplyDecision{Action: "CONFIRM_RENTAL", ID: ids.New(), JobDecision: domainkit.JobDecision{Version: 2, Digest: i.Digest}}
	decide(409)
	approval, intent, allocation := ids.New(), ids.New(), ids.New()
	g.RentalAuthority = &domainkit.SupplyRentalAuthority{Principal: org, Approval: &approval, Intent: &intent, Allocation: &allocation, Invoice: i.Digest}
	backing := domainkit.RentalBacking{Source: "business-operations", Consent: "approved:" + approval.String(), Quote: command, State: "VERIFIED_SUCCESS", Business: "property-rental:" + id.String(), Buyer: org, Digest: i.Digest, Agreement: digest, Intent: &intent, Allocation: &allocation, Currency: "NGN", Rent: 4000, Deposit: 5000}
	fund(backing)
	decide(409)
	backing.Protected = true
	backing.Buyer = ids.New()
	fund(backing)
	decide(409)
	backing.Buyer = org
	fund(backing)
	decide(200)
	decide(409)
	g.Decision = nil
	advance()
	body = map[string]any{"version": 3, "digest": digest, "detail": "Equipment and meter checked", "media_id": photo()}
	backing.Consent = "approved:" + ids.New().String()
	fund(backing)
	post("handover", 409)
	backing.Consent = "approved:" + approval.String()
	fund(backing)
	post("handover", 200)
	if read()["state"] != "OUT" {
		t.Fatal("handover was not projected")
	}
	body = map[string]any{"version": 4, "digest": digest, "detail": "Unilateral seller return", "usage_minutes": 1}
	post("return", 409)
	g.Decision = &domainkit.SupplyDecision{Action: "RETURN_RENTAL", ID: ids.New(), Usage: 600, JobDecision: domainkit.JobDecision{Version: 4, Digest: i.Digest, Reason: "Equipment returned to supplier"}}
	decide(409)
	g.Decision.Usage = 1
	decide(200)
	if read()["state"] != "RETURNED" {
		t.Fatal("missing return evidence")
	}
	body = map[string]any{"version": 5, "digest": digest, "detail": "Safety inspection complete", "media_id": photo(), "damage_minor": 0, "safe": true}
	post("inspect", 200)
	if read()["state"] != "REFUND_DUE" {
		t.Fatal("deposit claim disappeared before settlement")
	}
	body = map[string]any{"version": 6, "digest": digest}
	post("close", 409)
	backing.Refund, backing.Protected = 5000, false
	fund(backing)
	post("close", 200)
	if read()["state"] != "CLOSED" {
		t.Fatal("verified deposit refund failed to close hire")
	}
}
