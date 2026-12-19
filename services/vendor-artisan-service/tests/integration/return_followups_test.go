package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
)

func escalateReturn(t *testing.T, k *domaintest.Kit, owner ids.ID, path, id string) {
	t.Helper()
	ctx := t.Context()
	data := func() map[string]any {
		t.Helper()
		r := k.Actor(owner, "GET", path, "", nil)
		if r.Status != 200 {
			t.Fatal(string(r.Raw))
		}
		return r.Data()
	}
	if d := data(); d["escalated_at"] != nil || d["followup_due_at"] == nil {
		t.Fatal("missing initial return follow-up", d)
	}
	if _, e := k.RT.Pool.Exec(ctx, "UPDATE vendor_return_followups SET due_at=now()-interval '1 minute' WHERE return_id=$1", id); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	if d := data(); d["escalated_at"] == nil || d["version"] != 1.0 || d["state"] != "REQUESTED" {
		t.Fatal("reminder changed return state", d)
	}
	var n int
	if e := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM outbox_events WHERE event_type='artisan.return.overdue.v1' AND payload->>'id'=$1", id).Scan(&n); e != nil || n != 1 {
		t.Fatal("wrong number of reminder events", n, e)
	}
}
