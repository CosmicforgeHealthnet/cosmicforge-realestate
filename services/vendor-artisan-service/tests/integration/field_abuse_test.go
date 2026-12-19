package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestIndependentFieldAbuseReports(t *testing.T) {
	ctx := t.Context()
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	buyer := ids.New()
	booking := seedRentalOperator(t, k, buyer, time.Now().UTC().Add(-time.Hour), map[string]map[string]any{})
	var owner, worker ids.ID
	if err = k.RT.Pool.QueryRow(ctx, "SELECT invited_by,account_id FROM provider_staff").Scan(&owner, &worker); err != nil {
		t.Fatal(err)
	}
	report := domainkit.IncidentReport{Source: "BOOKING", SourceID: booking, Reason: "ABUSE", Detail: "Threatening conduct on arrival"}
	customer := func(actor ids.ID, method string, input any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, method, "/vendor-artisan/complaints", ids.New().String(), input)
	}
	post := func(actor ids.ID) domaintest.Response {
		return k.Actor(actor, "POST", "/complaints", ids.New().String(), report)
	}
	check := func(r domaintest.Response, status int) map[string]any {
		t.Helper()
		if r.Status != status {
			t.Fatalf("expected %d, received %d: %s", status, r.Status, r.Raw)
		}
		return r.Data()
	}
	check(customer(ids.New(), "POST", report), 404)
	check(post(k.Account("other-crew@example.test")), 404)
	first := check(customer(buyer, "POST", report), 202)["id"]
	report.Detail = "Abusive behaviour toward crew"
	second := check(post(worker), 202)["id"]
	check(post(worker), 409)
	if first == nil || second == nil || first == second {
		t.Fatal("missing independent abuse reports")
	}
	verify := func(r domaintest.Response, id any) {
		t.Helper()
		check(r, 200)
		if len(r.Items()) != 1 {
			t.Fatal("expected one private case")
		}
		item := r.Items()[0].(map[string]any)
		if item["severity"] != "URGENT" || item["id"] != id || item["reason"] != "ABUSE" {
			t.Fatal("wrong case or severity")
		}
	}
	verify(customer(buyer, "GET", nil), first)
	verify(k.Actor(worker, "GET", "/complaints", "", nil), second)
	superior := k.Actor(owner, "GET", "/complaints", "", nil)
	check(superior, 200)
	if len(superior.Items()) != 0 {
		t.Fatal("shared complaints disclosed to supervisor")
	}
	report.Reason = "FRAUD"
	report.Detail = "Payment redirection request"
	check(customer(buyer, "POST", report), 202)
	if _, err = k.RT.Pool.Exec(ctx, "UPDATE provider_staff SET state='REVOKED',ended_at=now(),version=version+1 WHERE account_id=$1", worker); err != nil {
		t.Fatal(err)
	}
	check(post(worker), 404)
	verify(k.Actor(worker, "GET", "/complaints", "", nil), second)
}
