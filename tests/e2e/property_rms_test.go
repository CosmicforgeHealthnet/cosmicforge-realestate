package e2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// POJ-13 uses an independent, verified hotel and the local Marketplace.
// A controlled calendar with zero committed bookings is historical test data.
// All inventory, pricing, approval and quote changes go through the Gateway.
func exerciseHotelRMS(t *testing.T, p *crossEnv, hotelPolicy ids.ID) {
	t.Helper()
	p.t = t
	b := onboardBusinessAs(t, p, "Ikeja Garden Hotel", "RC5793216", "rms:approve")
	b.supplyBusiness()
	// Reuse only the platform-wide HOTEL policy when scenario 1 ran.
	// The new company still approves its own reservations and publication.
	b.paymentPolicy = hotelPolicy
	b.distribute()
	const market = "/api/v1/marketplace"
	eventually(t, 60*time.Second, "Independent RMS hotel published", func() bool {
		detail := p.as("", "GET", market+"/listings/"+b.connection.String(), nil)
		return detail.status == 200 && strings.Contains(string(detail.body), b.dateFrom)
	})
	customer, _ := p.domainUser(platform.DomainMarketplace, "guest@rms.cross")
	type obj = map[string]any
	arrival, err := time.Parse(time.DateOnly, b.dateFrom)
	if err != nil {
		t.Fatal(err)
	}
	const historyDays = 21
	from := arrival.AddDate(0, 0, 1).Format(time.DateOnly)
	versions := map[string]int64{}
	for n := 1; n <= historyDays; n++ {
		versions[arrival.AddDate(0, 0, -n).Format(time.DateOnly)] = 0
	}
	b.must(b.owner, "PUT", "/inventory", obj{
		"pool_id": b.pool, "capacity": 1, "date_from": arrival.AddDate(0, 0, -historyDays).Format(time.DateOnly),
		"date_to": b.dateFrom, "expected_versions": versions, "reason": "Record historical capacity for three observed weeks",
	}, 200)
	const original, adjusted = 2_500_000, 2_375_000
	before := rmsMarketplaceQuote(t, b, customer, from, original)
	type ref struct {
		ID ids.ID `json:"id"`
	}
	snapshot := dataOf[ref](t, b.must(b.owner, "POST", "/revenue/demand-snapshots", obj{
		"property_id": b.property, "pool_id": b.pool, "date_from": from, "date_to": b.dateTo, "history_days": historyDays,
	}, 201))
	forecast := dataOf[struct {
		ID     ids.ID `json:"id"`
		Source ids.ID `json:"source_snapshot_id"`
		Status string `json:"status"`
		Result struct {
			Coverage int `json:"history_coverage_bps"`
		} `json:"result"`
	}](t, b.must(b.owner, "POST", "/revenue/forecasts", obj{
		"snapshot_id": snapshot.ID, "configuration": obj{"history_days": historyDays, "minimum_comparable_days": 3, "minimum_history_coverage_bps": 10000},
	}, 201))
	if forecast.Source != snapshot.ID || forecast.Status != "BASELINE_READY" || forecast.Result.Coverage != 10000 {
		t.Fatalf("historical demand was not observed on every date: %+v", forecast)
	}

	// Zero occupancy against a 75% target yields a 7.5% proposed reduction,
	// constrained to 5% by the approved daily limit. No explicit override.
	now := time.Now().UTC().Truncate(time.Second)
	policy := obj{
		"property_id": b.property, "pool_id": b.pool, "rate_plan_id": b.rate, "state": "ACTIVE", "expected_version": 0,
		"reason": "Recommend bounded changes from observed demand",
		"definition": obj{
			"mode": "RECOMMEND_ONLY", "currency": "NGN", "floor_minor": 2_000_000, "ceiling_minor": 3_000_000,
			"max_daily_change_bps": 500, "max_cumulative_change_bps": 1000, "cumulative_days": 7,
			"approval_threshold_bps": 100, "target_occupancy_bps": 7500, "feedback_gain_bps": 1000,
			"minimum_history_coverage_bps": 10000, "max_source_age_seconds": 3600, "recommendation_ttl_seconds": 3600,
			"blackout_dates": []string{}, "channels": []string{}, "mandatory_inputs": []string{"physical_calendar", "canonical_confirmed_nights"},
			"effective_at": now.Add(-time.Minute), "expires_at": now.Add(time.Hour),
		},
	}
	policy["approval_id"] = b.propertyApproval("COMMERCIAL_RMS_POLICY", "rms:approve", "", nil, "", obj{"command": withoutApproval(policy)})
	active := dataOf[ref](t, b.must(b.owner, "POST", "/revenue/policies", policy, 201))
	type recommendation struct {
		ID      ids.ID   `json:"id"`
		Version int64    `json:"version"`
		State   string   `json:"state"`
		Target  int64    `json:"target_plan_version"`
		Digest  string   `json:"change_digest"`
		Applied []ids.ID `json:"applied_versions"`
	}
	const recPath = "/revenue/recommendations"
	draft := dataOf[recommendation](t, b.must(b.owner, "POST", recPath, obj{
		"forecast_id": forecast.ID, "policy_id": active.ID, "reason": "Review nightly rate against three matching weekdays",
	}, 201))
	if draft.State != "DRAFT" || draft.Target != before.PlanVersion || draft.Digest == "" {
		t.Fatalf("unexpected RMS source: %+v", draft)
	}
	path := recPath + "/" + draft.ID.String()
	decide := func(body obj, status int) response {
		t.Helper()
		return b.must(b.owner, "POST", path+"/decision", body, status)
	}
	decide(obj{"version": draft.Version, "action": "APPLY", "reason": "Application before independent approval"}, 409)
	submitted := dataOf[recommendation](t, decide(obj{"version": draft.Version, "action": "SUBMIT", "reason": "Submit proposed nightly adjustment"}, 200))
	// The exposure is the underlying approved rate plan ceiling.
	ceiling := int64(5_000_000)
	approval := b.propertyApproval("COMMERCIAL_RMS_RATE_CHANGE", "rates:approve", "", &ceiling, "NGN", obj{
		"recommendation_id": draft.ID, "change_digest": draft.Digest, "policy_id": active.ID,
		"forecast_id": forecast.ID, "target_plan_version": draft.Target, "rollback": false,
	})
	approved := dataOf[recommendation](t, decide(obj{"version": submitted.Version, "action": "APPROVE", "approval_id": approval, "reason": "Approve this exact rate change"}, 200))
	if approved.State != "APPROVED" || approved.Digest != draft.Digest {
		t.Fatalf("RMS approval mismatch: %+v", approved)
	}
	apply := obj{"action": "APPLY", "version": approved.Version, "reason": "Apply independently approved nightly rate"}
	key := "e2e-" + ids.New().String()
	b.stepUp(b.owner)
	var written ids.ID
	for range 2 {
		resp := send(t, "POST", p.gateway+"/api/v1/business"+path+"/decision", b.owner.access, "", apply, key)
		applied := dataOf[recommendation](t, mustStatus(t, resp, 200))
		if applied.ID != draft.ID || applied.State != "APPLIED" || applied.Version != approved.Version+1 ||
			len(applied.Applied) != 1 || applied.Applied[0].IsZero() || (!written.IsZero() && written != applied.Applied[0]) {
			t.Fatalf("application or replay changed the retained rate: %+v", applied)
		}
		written = applied.Applied[0]
	}
	stale := decide(apply, 409)
	var refusal struct{ Error struct{ Code string } }
	if json.Unmarshal(stale.body, &refusal) != nil || refusal.Error.Code != "RMS_RECOMMENDATION_VERSION" {
		t.Fatalf("stale application: %s", stale.body)
	}
	current := dataOf[recommendation](t, b.must(b.owner, "GET", path, nil, 200))
	if current.State != "APPLIED" || current.Digest != draft.Digest || current.Version != approved.Version+1 ||
		len(current.Applied) != 1 || current.Applied[0] != written {
		t.Fatalf("lost applied rate: %+v", current)
	}
	after := rmsMarketplaceQuote(t, b, customer, from, adjusted)
	if after.PlanVersion != before.PlanVersion+1 || after.Nights[0].Rate != written || written == before.Nights[0].Rate || after.ID == before.ID {
		t.Fatalf("new quote did not use the single approved rate version: before %+v after %+v", before, after)
	}
}

type rmsQuote struct {
	ID          ids.ID `json:"quote_id"`
	Plan        ids.ID `json:"rate_plan_id"`
	PlanVersion int64  `json:"rate_plan_version"`
	Amount      int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	Nights      []struct {
		Day    string `json:"day"`
		Rate   ids.ID `json:"rate_version_id"`
		Amount int64  `json:"amount_minor"`
	} `json:"nights"`
}

// Read the signed channel's exact quote from Business. Neither request holds
// inventory or commits a reservation.
func rmsMarketplaceQuote(t *testing.T, b *bizEnv, customer, from string, amount int64) rmsQuote {
	t.Helper()
	r := b.p.as(customer, "POST", "/api/v1/marketplace/quotes", map[string]any{
		"listing_id": b.connection, "date_from": from, "date_to": b.dateTo, "adults": 2,
	})
	checkout := dataOf[struct {
		State    string `json:"state"`
		Amount   int64  `json:"amount_minor"`
		Currency string `json:"currency"`
		Quote    ids.ID `json:"business_quote_id"`
		Product  ids.ID `json:"product_id"`
	}](t, mustStatus(t, r, 201))
	if checkout.State != "QUOTED" || checkout.Amount != amount || checkout.Currency != "NGN" || checkout.Quote.IsZero() || checkout.Product != b.product {
		t.Fatalf("Marketplace quote for hotel product: %+v, want %d", checkout, amount)
	}
	got := dataOf[struct {
		Quote rmsQuote `json:"quote"`
	}](t, b.must(b.owner, "GET", "/rate-quotes/"+checkout.Quote.String(), nil, 200)).Quote
	if got.ID != checkout.Quote || got.Plan != b.rate || got.PlanVersion < 1 || got.Amount != amount || got.Currency != "NGN" ||
		len(got.Nights) != 1 || got.Nights[0].Day != from || got.Nights[0].Rate.IsZero() || got.Nights[0].Amount != amount {
		t.Fatalf("Business quote for Marketplace: %+v", got)
	}
	return got
}
