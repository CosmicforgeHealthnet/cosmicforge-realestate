package integration

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity/identitytest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// directoryDouble stands in for a provider service's signed search.
type directoryDouble struct {
	mu    sync.Mutex
	items []map[string]any
	paths []string
}

func (d *directoryDouble) Do(_ context.Context, req httpx.Request, out any) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.paths = append(d.paths, req.Path+"?"+req.Query.Encode())
	raw, _ := json.Marshal(map[string]any{"data": map[string]any{"items": d.items}})
	return json.Unmarshal(raw, out)
}

// TestProviderDiscoveryMatchingAndQuoteComparison covers S11-03, S11-05 and
// S12-04 in PM: searches go to the provider services for a live mandate
// only; matching ranks artisans with explained, deterministic factors and
// never commits anything; the source's quotes are compared per currency
// (cheapest, longest warranty, earliest start) without converting or
// inventing a labour/material breakdown, and a request of another property
// is not shown.
func TestProviderDiscoveryMatchingAndQuoteComparison(t *testing.T) {
	artisans := &directoryDouble{items: []map[string]any{
		{"account_id": "01a00000-0000-7000-8000-000000000001", "verified": true, "email": "never-forward@example.test", "display_name": "Lagos Plumbing", "trades": []string{"PLUMBING"}, "regions": []string{"NG-LA"}, "skills": []string{"pipe-fitting"},
			"availability": "AVAILABLE", "callout_fee_minor": 1500000, "fee_currency": "NGN", "completed_jobs": 12, "rework_jobs": 1},
		{"account_id": "01a00000-0000-7000-8000-000000000002", "verified": true, "email": "never-forward@example.test", "display_name": "Nationwide Fixers", "trades": []string{"PLUMBING", "ELECTRICAL"}, "regions": []string{"NG"},
			"availability": "LIMITED", "callout_fee_minor": 900000, "fee_currency": "NGN", "completed_jobs": 0, "rework_jobs": 0},
		{"account_id": "01a00000-0000-7000-8000-000000000003", "verified": true, "email": "never-forward@example.test", "display_name": "Sparks Only", "trades": []string{"ELECTRICAL"}, "regions": []string{"NG-LA"}, "availability": "AVAILABLE"},
	}}
	professionals := &directoryDouble{items: []map[string]any{{"account_id": ids.New().String(), "profession": "SURVEYOR", "display_name": "Ade Surveys", "verified": true}}}
	mail := &identitytest.Capture{}
	k := build(t, app.Deps{Artisans: artisans, Professionals: professionals, Identity: identity.Deps{Mailer: mail}}, mail, nil)
	mgr := k.Account("ola@pm.test")
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, mgr, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	q := "mandate_source=OWNER&mandate_id=" + mandate

	r := k.Actor(mgr, "GET", "/artisans?"+q+"&trade=PLUMBING&region=NG-LA", "", nil)
	if r.Status != 200 || len(r.Data()["items"].([]any)) != 2 || strings.Contains(string(r.Raw), "never-forward") || !strings.Contains(artisans.paths[0], "trade=PLUMBING") {
		t.Fatalf("artisan search %d %s %v", r.Status, r.Raw, artisans.paths)
	}
	if r := k.Actor(mgr, "GET", "/professionals?"+q, "", nil); r.Status != 403 || len(professionals.paths) != 0 {
		t.Fatal("professional search without the capability must stop before upstream")
	}
	second, other := ids.New(), ids.New()
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		return 200, map[string]any{"assignment_id": second, "state": "ACTIVE", "allowed": true, "expires_at": ends, "permission_version": 1}
	}
	payload := assignmentPayload(second, other, mgr, "ACTIVE", 1, ends)
	payload["capabilities"] = []string{"property.view", "professionals.appoint"}
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", second, payload)); err != nil {
		t.Fatal(err)
	}
	allowed := "mandate_source=OWNER&mandate_id=" + k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, second).(string)
	if r := k.Actor(mgr, "GET", "/professionals?"+allowed+"&profession=SURVEYOR", "", nil); r.Status != 200 || len(r.Data()["items"].([]any)) != 1 {
		t.Fatalf("professional search %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(k.Account("stranger@pm.test"), "GET", "/artisans?"+q, "", nil); r.Status != 403 && r.Status != 404 {
		t.Fatalf("another manager's mandate: %d", r.Status)
	}

	m := k.Actor(mgr, "POST", "/provider-matches", "", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "trade": "PLUMBING", "region": "NG-LA", "skill": "pipe-fitting", "budget_minor": 1000000, "currency": "NGN"})
	if m.Status != 200 || m.Data()["auto_commit"] != false || m.Data()["method"] != "DETERMINISTIC" {
		t.Fatalf("match %d %s", m.Status, m.Raw)
	}
	if !strings.Contains(artisans.paths[len(artisans.paths)-1], "region=NG-LA") {
		t.Fatal("regional providers excluded from matching")
	}
	for _, bad := range []string{"NG-!", "N", "ng-la"} {
		if r := k.Actor(mgr, "POST", "/provider-matches", "", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "trade": "PLUMBING", "region": bad}); r.Status != 400 {
			t.Fatalf("invalid region returned %d", r.Status)
		}
	}
	sug := m.Data()["suggestions"].([]any)
	if len(sug) != 2 || sug[0].(map[string]any)["display_name"] != "Lagos Plumbing" || len(sug[0].(map[string]any)["factors"].([]any)) < 5 {
		t.Fatalf("ranked, explained, trade-filtered suggestions %v", sug)
	}
	again := k.Actor(mgr, "POST", "/provider-matches", "", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "trade": "PLUMBING", "region": "NG-LA", "skill": "pipe-fitting", "budget_minor": 1000000, "currency": "NGN"})
	if string(mustRaw(again.Data()["suggestions"])) != string(mustRaw(m.Data()["suggestions"])) {
		t.Fatal("deterministic ranking is reproducible")
	}
	if n := k.scalar(`SELECT count(*) FROM delegated_commands`).(int64); n != 0 {
		t.Fatal("a suggestion never sends a command")
	}

	request, provider := ids.New(), ids.New()
	soon, later, past := time.Now().UTC().Add(48*time.Hour).Format(time.RFC3339), time.Now().UTC().Add(96*time.Hour).Format(time.RFC3339), time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	valid := time.Now().UTC().Add(7 * 24 * time.Hour).Format(time.RFC3339)
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		if !strings.HasSuffix(c.Path, "/managed/maintenance/"+request.String()) {
			return 404, map[string]any{"code": "NOT_FOUND", "message": "nope"}
		}
		return 200, map[string]any{"property_id": property, "quotes": []map[string]any{
			{"id": "q1", "source": "ARTISAN_SERVICE", "provider_ref": provider, "scope": "Replace valve", "provider_display_name": "Lagos Plumbing", "status": "SUBMITTED", "amount_minor": 4500000, "currency": "NGN", "warranty_days": 90, "earliest_start_at": later, "valid_until": valid},
			{"id": "q2", "provider_display_name": "Nationwide Fixers", "status": "SUBMITTED", "amount_minor": 3900000, "currency": "NGN", "warranty_days": 30, "earliest_start_at": soon, "valid_until": valid},
			{"id": "q3", "provider_display_name": "Expired", "status": "SUBMITTED", "amount_minor": 100, "currency": "NGN", "valid_until": past},
			{"id": "q4", "provider_display_name": "Dollar quote", "status": "SUBMITTED", "amount_minor": 30000, "currency": "USD", "valid_until": valid}}}
	}
	c := k.Actor(mgr, "GET", "/maintenance-quotes?"+q+"&request_id="+request.String(), "", nil)
	if c.Status != 200 {
		t.Fatalf("comparison %d %s", c.Status, c.Raw)
	}
	flags := map[string][]any{}
	for _, x := range c.Data()["quotes"].([]any) {
		row := x.(map[string]any)
		flags[row["id"].(string)] = row["flags"].([]any)
		if row["id"] == "q1" && (row["scope"] != "Replace valve" || row["source"] != "ARTISAN_SERVICE" || row["provider_ref"] != provider.String()) {
			t.Fatal("missing source terms")
		}
		if row["labour_material_breakdown"] != "NOT_PROVIDED_BY_SOURCE" {
			t.Fatalf("no invented breakdown %v", row)
		}
	}
	has := func(id, flag string) bool {
		for _, f := range flags[id] {
			if f == flag {
				return true
			}
		}
		return false
	}
	if !has("q2", "CHEAPEST") || !has("q2", "EARLIEST_START") || !has("q1", "LONGEST_WARRANTY") || len(flags["q3"]) != 0 || !has("q4", "CHEAPEST") {
		t.Fatalf("per-currency flags, expired excluded %v", flags)
	}
	k.Owner.Reply = func(c domaintest.Call) (int, any) {
		return 200, map[string]any{"property_id": ids.New(), "quotes": []any{}}
	}
	if r := k.Actor(mgr, "GET", "/maintenance-quotes?"+q+"&request_id="+request.String(), "", nil); r.Status != 404 {
		t.Fatalf("a request of another property: %d", r.Status)
	}
}

func mustRaw(v any) []byte { b, _ := json.Marshal(v); return b }
