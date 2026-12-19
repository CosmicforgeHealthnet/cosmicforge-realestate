package integration

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type testAdvisor struct {
	mode     string
	calls    int
	requests []usecases.AdvisoryRequest
	revoke   func()
}

func (a *testAdvisor) Rank(_ context.Context, q usecases.AdvisoryRequest) (usecases.AdvisoryResponse, error) {
	a.calls++
	a.requests = append(a.requests, q)
	r := usecases.AdvisoryResponse{Digest: q.Digest, Model: "fixture-1"}
	for k := range q.Counts {
		r.Priority = append(r.Priority, k)
	}
	slices.Sort(r.Priority)
	switch a.mode {
	case "outage":
		return r, errors.New("advisory unavailable")
	case "unsafe":
		r.Priority[0] = "APPROVE_PAYMENT"
	case "mismatch":
		r.Digest = "other"
	case "revoke":
		a.revoke()
	}
	return r, nil
}

func TestAdvisoryFallback(t *testing.T) { exerciseDashboard(t, &testAdvisor{}) }

func exerciseRanking(t *testing.T, k *domaintest.Kit, owner, employee ids.ID, workspace string, baseline map[string]any, a *testAdvisor) {
	t.Helper()
	post := func(actor ids.ID, path, key string, body any, status int) map[string]any {
		t.Helper()
		r := k.Actor(actor, "POST", path, key, body)
		if r.Status != status {
			t.Fatalf("%s expected %d got %d: %s", path, status, r.Status, r.Raw)
		}
		return r.Data()
	}
	const route = "/analytics/recommendations"
	filter := map[string]any{"workspace_id": workspace, "view": "VENDOR", "ai_ranking_consent": true}
	consent := func(v int, b bool) {
		post(owner, "/privacy/preferences", ids.New().String(), map[string]any{"version": v, "optional_consent": b, "accessible_format": "STANDARD"}, 200)
	}
	post(owner, route, ids.New().String(), filter, 403)
	consent(1, true)
	post(employee, route, ids.New().String(), filter, 403)
	if a == nil {
		if r := post(owner, route, ids.New().String(), filter, 200); r["ranking_status"] != "DISABLED" || r["engine"] != "DETERMINISTIC" {
			t.Fatal(r)
		}
		consent(2, false)
		return
	}
	if a.calls != 0 {
		t.Fatal("unexpected adapter request")
	}
	var issuedKey string
	for i, x := range []struct{ mode, status string }{{"outage", "UNAVAILABLE"}, {"unsafe", "REJECTED"}, {"mismatch", "REJECTED"}, {"rank", "RANKED"}} {
		a.mode = x.mode
		key := ids.New().String()
		issuedKey = key
		r := post(owner, route, key, filter, 200)
		replay := post(owner, route, key, filter, 200)
		if a.calls != i+1 || replay["id"] != r["id"] || r["ranking_status"] != x.status || r["advisory_only"] != true || !reflect.DeepEqual(r["items"], baseline["items"]) {
			t.Fatal("advisory changed deterministic evidence", r)
		}
		q := a.requests[i]
		data, _ := json.Marshal(q)
		if strings.Contains(string(data), workspace) || strings.Contains(string(data), owner.String()) || len(q.Digest) != 64 || q.Version == "" || len(q.Counts) == 0 {
			t.Fatal("unscoped advisory request", q)
		}
		if x.status == "RANKED" {
			if len(r["priority"].([]any)) != len(q.Counts) || r["ranking_model"] != "fixture-1" {
				t.Fatal(r)
			}
		} else if r["ranking_model"] != nil || len(r["priority"].([]any)) > 0 {
			t.Fatal("unapproved result exposed", r)
		}
	}
	a.mode = "revoke"
	a.revoke = func() { consent(2, false) }
	post(owner, route, ids.New().String(), filter, 403)
	post(owner, route, ids.New().String(), filter, 403)
	post(owner, route, issuedKey, filter, 403)
	var records int
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM provider_advisory_receipts WHERE consent_version=2").Scan(&records); e != nil || records != 4 || a.calls != 5 {
		t.Fatal("consent changed mid-flight", e, records, a.calls)
	}
}
