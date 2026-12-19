package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestBoundedOutboxReplay(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	id := ids.New()
	ctx := t.Context()
	e, err := k.RT.Event(ctx, "artisan.transport.changed.v1", "transport_job", id, map[string]any{"id": id, "shipment_id": ids.New(), "version": 1, "state": "QUOTED"})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := k.RT.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err = k.RT.Outbox.Add(ctx, tx, e); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var failure time.Time
	var before string
	err = k.RT.Pool.QueryRow(ctx, `UPDATE outbox_events SET attempts=12,dead_at=now(),last_error='private details' WHERE event_id=$1 RETURNING dead_at,payload::text`, e.EventID).Scan(&failure, &before)
	if err != nil {
		t.Fatal(err)
	}
	base := "/vendor-artisan/reconciliation/" + e.EventID.String()
	call := func(method, path, key string, body any, status int) domaintest.Response {
		t.Helper()
		r := k.Service(platform.AdminService, ids.Nil, method, path, key, body)
		if r.Status != status {
			t.Fatalf("%s received %d want %d %s", path, r.Status, status, r.Raw)
		}
		return r
	}
	if r := k.Service(platform.MarketplaceService, ids.Nil, "GET", base, "", nil); r.Status != 403 {
		t.Fatalf("foreign service %d", r.Status)
	}
	obs := call("GET", base, "", nil, 200)
	if obs.Data()["state"] != "DEAD" || strings.Contains(string(obs.Raw), "private details") || strings.Contains(string(obs.Raw), id.String()) {
		t.Fatal("unsafe observation")
	}
	d := domainkit.ReplayDecision{Command: ids.New(), Event: e.EventID, Failure: failure, Attempts: 12, Reason: "ACL_RESTORED", Maker: ids.New()}
	d.Checker = d.Maker
	call("POST", base+"/replay", ids.New().String(), d, 400)
	d.Checker = ids.New()
	d.Attempts++
	call("POST", base+"/replay", ids.New().String(), d, 409)
	d.Attempts--
	key := ids.New().String()
	for range 2 {
		call("POST", base+"/replay", key, d, 200)
	}
	got := call("GET", "/vendor-artisan/commands/"+d.Command.String(), "", nil, 200)
	var receipt struct{ Data domainkit.ReplayReceipt }
	if json.Unmarshal(got.Raw, &receipt) != nil || receipt.Data.State != "REQUEUED" || receipt.Data.Decision.Command != d.Command {
		t.Fatal("missing receipt")
	}
	d.Command = ids.New()
	call("POST", base+"/replay", ids.New().String(), d, 409)
	if call("GET", base, "", nil, 200).Data()["state"] != "PENDING" {
		t.Fatal("missing replay")
	}
	var after string
	var count int
	err = k.RT.Pool.QueryRow(ctx, `SELECT payload::text,(SELECT count(*) FROM provider_replay_receipts) FROM outbox_events WHERE event_id=$1 AND dead_at IS NULL AND published_at IS NULL AND attempts=0`, e.EventID).Scan(&after, &count)
	if err != nil || before != after || count != 1 {
		t.Fatalf("payload or receipt changed %v %d", err, count)
	}
}
