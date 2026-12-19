package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
	"time"
)

// The caller runs the normal sweeper twice before checking these events.
func prepareSlotExpiry(t *testing.T, k *domaintest.Kit, owner, service, confirmed ids.ID) func() {
	t.Helper()
	post := func(path, key string, body any, want int) domaintest.Response {
		t.Helper()
		r := k.Actor(owner, "POST", path, key, body)
		if r.Status != want {
			t.Fatalf("%s wanted %d got %d %s", path, want, r.Status, r.Raw)
		}
		return r
	}
	add := func(after time.Duration) ids.ID {
		t.Helper()
		path := "/artisan/services/" + service.String() + "/slots"
		key := ids.New().String()
		body := map[string]any{"version": 1, "region": "NG-LA", "starts_at": time.Now().UTC().Add(after), "time_zone": "Africa/Lagos"}
		id := post(path, key, body, 201).Data()["id"].(string)
		if post(path, key, body, 201).Data()["id"] != id {
			t.Fatal("calendar replay")
		}
		return ids.MustParse(id)
	}
	withdrawn := add(4 * time.Hour)
	expiring := add(6 * time.Hour)
	path := "/artisan/slots/" + withdrawn.String() + "/close"
	key := ids.New().String()
	for range 2 {
		post(path, key, nil, 200)
	}
	post(path, ids.New().String(), nil, 409)
	if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE artisan_service_slots SET starts_at=now()-interval '6 hours',ends_at=now()-interval '5 hours' WHERE id=$1", expiring); e != nil {
		t.Fatal(e)
	}
	return func() {
		t.Helper()
		for id, state := range map[ids.ID]string{withdrawn: "CLOSED", expiring: "EXPIRED", confirmed: ""} {
			var listed, final int
			var closed bool
			if e := k.RT.Pool.QueryRow(t.Context(), `SELECT t.closed_at IS NOT NULL,
 count(*) FILTER(WHERE e.payload->>'state'='LISTED' AND e.payload->>'version'='1'),
 count(*) FILTER(WHERE e.payload->>'state'=$2 AND e.payload->>'version'='2')
 FROM artisan_service_slots t JOIN outbox_events e ON e.aggregate_id=t.id AND e.event_type='artisan.slot.changed.v1'
 WHERE t.id=$1 AND e.payload->>'service_id'=t.service_id::text AND NOT (e.payload ?| ARRAY['worker_id','buyer_ref','schedule'])
 GROUP BY t.closed_at`, id, state).Scan(&closed, &listed, &final); e != nil || listed != 1 || closed != (state != "") || closed && final != 1 || !closed && final != 0 {
				t.Fatalf("calendar %s listed=%d terminal=%d closed=%v: %v", state, listed, final, closed, e)
			}
		}
	}
}
