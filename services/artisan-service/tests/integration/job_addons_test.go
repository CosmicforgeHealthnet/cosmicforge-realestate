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

func exerciseServiceAddons(t *testing.T, k *domaintest.Kit, owner, buyer, service ids.ID) {
	t.Helper()
	now := time.Now().UTC()
	request := domainkit.BuyerDemand{Buyer: buyer, JobDemand: domainkit.JobDemand{Service: service, Revision: 1, Region: "NG-LA", Property: "RESIDENTIAL", Description: "Repair steps", Access: "Private entrance", Deadline: now.Add(22 * time.Hour)}}
	customer := func(actor ids.ID, tail, key string, input any, want int) map[string]any {
		t.Helper()
		r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, "POST", "/vendor-artisan/job-requests"+tail, key, input)
		if r.Status != want {
			t.Fatalf("customer %s wanted %d got %d %s", tail, want, r.Status, r.Raw)
		}
		if want != 200 {
			return nil
		}
		return r.Data()
	}
	job := customer(buyer, "", ids.New().String(), request, 200)["id"].(string)
	root := "/artisan/job-requests/" + job
	act := func(tail string, input any, want int) domaintest.Response {
		t.Helper()
		r := k.Actor(owner, "POST", root+"/"+tail, ids.New().String(), input)
		if r.Status != want || strings.Contains(string(r.Raw), request.Access) {
			t.Fatalf("seller %s wanted %d got %d %s", tail, want, r.Status, r.Raw)
		}
		return r
	}
	act("assess", map[string]any{"version": 1, "detail": "Ready to quote"}, 200)
	base := domainkit.JobEstimate{Scope: "Repair steps", Warranty: "Covered for thirty days", WarrantyDays: 30, Exclusions: "Painting", Start: now.Add(12 * time.Hour), Zone: "Africa/Lagos", Duration: 45, Until: now.Add(time.Hour), Steps: []string{"Repoint steps"}, Lines: []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Repoint damaged steps", Unit: "hours", Quantity: 1, Rate: 10000}}}
	extras := []map[string]any{
		{"name": "Apply sealant", "additional_minutes": 10, "lines": []domainkit.QuoteItem{{Kind: "MATERIAL", Description: "Sealant", Quantity: 2, Unit: "litre", Rate: 1000, Brand: "Example", Grade: "X3"}}},
		{"name": "Polish rail", "additional_minutes": 15, "lines": []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Polish rail", Quantity: 1, Unit: "item", Rate: 3000}}},
	}
	issue := func(options any, want int) domaintest.Response {
		return act("quotes", map[string]any{"version": 2, "estimate": base, "add_ons": options}, want)
	}
	issue([]any{extras[0], extras[0]}, 400)
	issue([]any{extras[0], extras[1], extras[1]}, 400)
	issue([]any{map[string]any{"name": "Additional collection", "lines": []domainkit.QuoteItem{{Kind: "CALL_OUT", Description: "A second callout", Unit: "each", Rate: 100, Quantity: 1}}}}, 400)
	act("quotes", map[string]any{"version": 2, "estimate": base, "add_ons": extras, "alternatives": []domainkit.JobEstimate{base}}, 400)
	var result struct{ Data domainkit.JobRequest }
	if e := json.Unmarshal(issue(extras, 200).Raw, &result); e != nil || len(result.Data.Quotes) != 4 {
		t.Fatal("missing add-on options", e)
	}
	for i, want := range []int64{10000, 12000, 13000, 15000} {
		q := result.Data.Quotes[i]
		if _, ok := result.Data.CurrentOption(q.Digest); !ok || q.Total != want || q.Duration != []int{45, 55, 60, 70}[i] || len(q.Addons) != []int{0, 1, 1, 2}[i] {
			t.Fatal("wrong signed option", q)
		}
	}
	chosen := result.Data.Quotes[3]
	accept := domainkit.BuyerJobDecision{Buyer: buyer, JobDecision: domainkit.JobDecision{Version: 3, Digest: strings.Repeat("a", 64)}}
	path := "/" + job + "/accept"
	customer(buyer, path, ids.New().String(), accept, 404)
	accept.Digest = chosen.Digest
	customer(ids.New(), path, ids.New().String(), accept, 404)
	key := ids.New().String()
	first := customer(buyer, path, key, accept, 200)
	if customer(buyer, path, key, accept, 200)["booking_id"] != first["booking_id"] || first["accepted_quote_digest"] != chosen.Digest {
		t.Fatal("crossed selection")
	}
	accept.Digest = result.Data.Quotes[0].Digest
	customer(buyer, path, ids.New().String(), accept, 404)
	var record domainkit.BookingTerms
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT snapshot FROM artisan_service_bookings WHERE id=$1", first["booking_id"]).Scan(&record); e != nil || record.Quote == nil || record.Quote.Digest != chosen.Digest || record.Quote.Total != 15000 || len(record.Quote.Lines) != 3 || len(record.Quote.Steps) != 3 || record.Slot.End.Sub(record.Slot.Start) != 70*time.Minute {
		t.Fatal("wrong approved work and charge", e)
	}

	// A later conflict blocks even an otherwise valid approved combination.
	job = customer(buyer, "", ids.New().String(), request, 200)["id"].(string)
	root = "/artisan/job-requests/" + job
	base.Start = now.Add(17 * time.Hour)
	act("assess", map[string]any{"version": 1, "detail": "Second visit"}, 200)
	if e := json.Unmarshal(issue(extras, 200).Raw, &result); e != nil || len(result.Data.Quotes) != 4 {
		t.Fatal("missing second offer", e)
	}
	d := domainkit.ConflictDeclaration{Kind: "SERVICE_REQUEST", Resource: ids.MustParse(job), Version: 3, Relationship: "FAMILY"}
	declareInterest(t, k, owner, d, 201)
	d.Relationship = "NONE"
	declareInterest(t, k, owner, d, 409)
	accept.Digest = result.Data.Quotes[3].Digest
	declined := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/job-requests/"+job+"/accept", ids.New().String(), accept)
	if declined.Status != 409 || !strings.Contains(string(declined.Raw), "CONFLICT_OF_INTEREST") {
		t.Fatal("conflicted appointment", declined.Status, string(declined.Raw))
	}
	var pending bool
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT state='QUOTED' AND booking_id IS NULL FROM artisan_job_requests WHERE id=$1", job).Scan(&pending); e != nil || !pending {
		t.Fatal("conflicted appointment changed", e)
	}
}
