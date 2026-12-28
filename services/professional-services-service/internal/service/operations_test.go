package service

import (
	"context"
	"errors"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/operations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestPS32OperationsShowAndRetry(t *testing.T) {
	w := newWorld(t)
	w.signUp("ann")
	ran := 0
	tasks := []operations.Task{{Name: "bad", Run: func(context.Context) error { return errors.New("secret detail") }}, {Name: "good", Run: func(context.Context) error { ran++; return nil }}}
	for range 3 {
		if operations.Run(t.Context(), w.RT.Pool, tasks) == nil {
			t.Fatal("a failure was hidden")
		}
	}
	if ran != 3 {
		t.Fatal("a failed task stopped the next")
	}
	w.sweep()
	r := w.admin(ids.New(), "GET", "/professionals/operations", nil)
	want(t, r, 200, "")
	got := map[string]float64{}
	for _, o := range r.Data()["observations"].([]any) {
		v := o.(map[string]any)
		got[v["kind"].(string)+"/"+v["state"].(string)] = v["value"].(float64)
	}
	if got["failing/CONSECUTIVE_3"] != 1 || got["outbox/PENDING"] == 0 || r.Data()["migration"] != 23.0 || len(r.Data()["tasks"].([]any)) < 20 {
		t.Fatalf("status %s", r.Raw)
	}
	want(t, w.Service(platform.MarketplaceService, ids.Nil, "GET", "/professionals/operations", "", nil), 403, "")

	// A dead event is tried again only by a named administrator.
	id := w.scan(`UPDATE outbox_events SET dead_at=now(),attempts=9 WHERE event_id=(SELECT event_id FROM outbox_events LIMIT 1) RETURNING event_id::text`)
	r = w.admin(ids.New(), "GET", "/professionals/operations/stuck", nil)
	if l := r.Data()["events"].([]any); len(l) != 1 || l[0].(map[string]any)["id"] != id {
		t.Fatalf("stuck %s", r.Raw)
	}
	again := obj{"queue": "EVENT", "id": id, "reason": "The broker is back"}
	want(t, w.Service(platform.AdminService, ids.Nil, "POST", "/professionals/operations/retry", "k-1", again), 403, "ADMIN_ACTOR_REQUIRED")
	want(t, w.admin(ids.New(), "POST", "/professionals/operations/retry", again), 200, "")
	want(t, w.admin(ids.New(), "POST", "/professionals/operations/retry", again), 409, "NOTHING_TO_RETRY")
	if n := w.scan(`SELECT count(*)::text FROM outbox_events WHERE dead_at IS NOT NULL OR attempts>0`); n != "0" {
		t.Fatal("the event is still dead")
	}
}
