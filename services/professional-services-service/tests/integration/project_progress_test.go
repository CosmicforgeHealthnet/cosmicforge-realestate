package integration

import (
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func exerciseProjectProgress(t *testing.T, k *domaintest.Kit, p domainkit.ProjectSchedule, source *atomic.Value) {
	t.Helper()
	g := p.Grant
	var phase, calls atomic.Int32
	k.Provider.Reply = func(c domaintest.Call) (int, any) {
		if c.Caller != platform.ProfessionalServicesService || c.Method != "GET" || c.Path != "/internal/v1/vendor-artisan/project-supply/contracts/"+g.Contract.String()+"/progress" || c.Query != "digest="+p.Digest {
			t.Error("incorrect progress read")
		}
		calls.Add(1)
		data := domainkit.ProjectProgress{Contract: g.Contract, Digest: p.Digest, Revision: p.Version, Lines: []domainkit.ProjectLineProgress{{Line: p.Lines[0].ID, State: "DOCUMENTED", Orders: 2, Received: 2}, {Line: p.Lines[1].ID, State: "TRADE_ACTIVE"}}}
		switch phase.Load() {
		case 0:
			return 503, nil
		case 1:
			data.Lines[0].Line = ids.New()
		case 2:
			data.Lines[0].State = "DISCREPANCY"
		case 4:
			data.Lines[1].State = "DOCUMENTED"
		}
		return 200, map[string]any{"contract_id": data.Contract, "digest": data.Digest, "boq_version": data.Revision, "lines": data.Lines, "bid": "private-bid", "customer": "private-customer"}
	}
	ctx := t.Context()
	sweep := func(force bool, want string, version int) {
		t.Helper()
		if force {
			if _, e := k.RT.Pool.Exec(ctx, "UPDATE professional_supply_observations SET next_at=now() WHERE contract_id=$1", g.Contract); e != nil {
				t.Fatal(e)
			}
		}
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
		var state string
		var seen, history, published int
		var bounded bool
		if e := k.RT.Pool.QueryRow(ctx, `SELECT state,version,next_at>now() AND next_at<=now()+interval '60 minutes',
   (SELECT count(*) FROM professional_progress_history h WHERE h.observation_id=q.id),
   (SELECT count(*) FROM outbox_events WHERE aggregate_id=q.id AND event_type='professional.project_progress.changed.v1')
   FROM professional_supply_observations q WHERE contract_id=$1 AND revision=$2`, g.Contract, p.Version).Scan(&state, &seen, &bounded, &history, &published); e != nil || state != want || seen != version || history != version || published != version || !bounded {
			t.Fatalf("progress %s v%d history %d events %d bounded %v %v", state, seen, history, published, bounded, e)
		}
	}
	sweep(false, "UNAVAILABLE", 1)
	count := calls.Load()
	sweep(false, "UNAVAILABLE", 1)
	if calls.Load() != count {
		t.Fatal("retry bypassed backoff")
	}
	phase.Store(1)
	sweep(true, "REVIEW", 2)
	phase.Store(2)
	sweep(true, "REVIEW", 3)
	phase.Store(3)
	sweep(true, "IN_PROGRESS", 4)
	sweep(true, "IN_PROGRESS", 4)
	for _, actor := range []ids.ID{g.Contractor, g.Inspector} {
		r := k.Actor(actor, "GET", "/project-contracts", "", nil)
		if r.Status != 200 || !strings.Contains(string(r.Raw), "TRADE_ACTIVE") || strings.Contains(string(r.Raw), "private-") {
			t.Fatal("unsafe or missing progress", r.Status)
		}
	}
	if r := k.Actor(k.Account("other-project@example.test"), "GET", "/project-contracts", "", nil); r.Status != 200 || len(r.Items()) != 0 {
		t.Fatal("foreign project disclosure", r.Status)
	}
	count = calls.Load()
	revoked := g
	revoked.State = "REVOKED"
	source.Store(revoked)
	sweep(true, "AUTHORITY_CHANGED", 5)
	if calls.Load() != count {
		t.Fatal("contacted supplier after source revoked grant")
	}
	source.Store(g)
	phase.Store(4)
	sweep(true, "DOCUMENTED", 6)
	// A stale record
	// exposes only a timestamp and state until the next successful refresh.
	if _, e := k.RT.Pool.Exec(ctx, "UPDATE professional_supply_observations SET observed_at=now()-interval '10 minutes' WHERE contract_id=$1", g.Contract); e != nil {
		t.Fatal(e)
	}
	if r := k.Actor(g.Contractor, "GET", "/project-contracts", "", nil); r.Status != 200 || strings.Contains(string(r.Raw), `"received":2`) || !strings.Contains(string(r.Raw), `"stale":true`) {
		t.Fatal("stale progress was exposed")
	}
	sweep(true, "DOCUMENTED", 6)
}
