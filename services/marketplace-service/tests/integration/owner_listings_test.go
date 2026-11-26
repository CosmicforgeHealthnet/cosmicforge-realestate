package integration

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func plainMarketplace(rt *domainkit.Runtime) domainkit.App {
	return customer.NewWith(rt, customer.Deps{})
}

func listingEvent(t *testing.T, typ string, listing, property ids.ID, status string, versionNo int, at time.Time) events.Envelope {
	p := map[string]any{"schema_version": 1, "listing_id": listing, "property_id": property, "status": status, "version_no": versionNo, "occurred_at": at}
	if typ == "listing.published.v1" || typ == "listing.updated.v1" {
		p["change_reason"], p["published_at"] = "PUBLISHED", at
		p["snapshot"] = map[string]any{"listing_id": listing, "property_id": property, "version_no": versionNo, "title": "Bright 3-bed flat"}
	} else {
		p["source"], p["listing_version"] = "OWNER", versionNo+3
	}
	return domaintest.Envelope(t, platform.IndividualOwnerService, typ, "listing", listing, p)
}

func reportEvents(t *testing.T, k *domaintest.Kit) []map[string]any {
	t.Helper()
	rows, err := k.RT.Pool.Query(t.Context(), `SELECT payload FROM outbox_events WHERE event_type='marketplace.listing.reported.v1' ORDER BY occurred_at,event_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		_ = json.Unmarshal(raw, &m)
		out = append(out, m)
	}
	return out
}

func TestOwnerListingProjectionAndCustomerReports(t *testing.T) {
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, plainMarketplace)
	h := customer.OwnerHandler(k.RT)
	deliver := func(e events.Envelope) error { return k.Deliver(customer.OwnerConsumer, h, e) }
	cust, other := k.Account("reporter@market.test"), k.Account("other@market.test")
	listing, property := ids.New(), ids.New()
	t0 := time.Now().UTC().Add(-time.Hour)
	published := listingEvent(t, "listing.published.v1", listing, property, "PUBLISHED", 1, t0)
	for range 2 {
		if err := deliver(published); err != nil {
			t.Fatal(err)
		}
	}
	forged := published
	forged.EventID, forged.Producer = ids.New(), string(platform.AdminService)
	if err := deliver(forged); !events.IsPermanent(err) {
		t.Fatalf("forged producer: %v", err)
	}
	path := "/listings/" + listing.String() + "/reports"
	if r := k.Actor(cust, "POST", path, "r-bad", map[string]any{"report_type": "BORING"}); r.Status != 400 {
		t.Fatalf("invalid type %d", r.Status)
	}
	if r := k.Actor(cust, "POST", "/listings/"+ids.New().String()+"/reports", "r-missing", map[string]any{"report_type": "STALE"}); r.Status != 404 {
		t.Fatalf("unknown listing %d", r.Status)
	}
	r1 := k.Actor(cust, "POST", path, "r-1", map[string]any{"report_type": "STALE"})
	replay := k.Actor(cust, "POST", path, "r-1", map[string]any{"report_type": "STALE"})
	dup := k.Actor(cust, "POST", path, "r-2", map[string]any{"report_type": "STALE"})
	if r1.Status != 201 || string(r1.Raw) != string(replay.Raw) || dup.Status != 200 || dup.Data()["duplicate"] != true || dup.Data()["id"] != r1.Data()["id"] {
		t.Fatalf("report %d %s / dup %d %s", r1.Status, r1.Raw, dup.Status, dup.Raw)
	}
	if r := k.Actor(cust, "POST", path, "r-3", map[string]any{"report_type": "MISLEADING"}); r.Status != 201 {
		t.Fatalf("other reason %d", r.Status)
	}
	if r := k.Actor(other, "POST", path, "r-4", map[string]any{"report_type": "STALE"}); r.Status != 201 {
		t.Fatalf("other customer %d", r.Status)
	}
	evs := reportEvents(t, k)
	if len(evs) != 3 || evs[0]["listing_id"] != listing.String() || evs[0]["report_type"] != "STALE" || evs[0]["report_ref"] != r1.Data()["id"] {
		t.Fatalf("report events %v", evs)
	}
	// Paused (newer), then a late published of the same version: stays paused; not reportable.
	if err := deliver(listingEvent(t, "listing.paused.v1", listing, property, "PAUSED", 1, t0.Add(10*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if err := deliver(listingEvent(t, "listing.published.v1", listing, property, "PUBLISHED", 1, t0.Add(5*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(cust, "POST", path, "r-5", map[string]any{"report_type": "UNAVAILABLE"}); r.Status != 409 {
		t.Fatalf("report on paused listing %d %s", r.Status, r.Raw)
	}
	if err := deliver(listingEvent(t, "listing.updated.v1", listing, property, "PUBLISHED", 2, t0.Add(20*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(cust, "POST", path, "r-6", map[string]any{"report_type": "UNAVAILABLE"}); r.Status != 201 {
		t.Fatalf("report after republish %d %s", r.Status, r.Raw)
	}
	if err := deliver(listingEvent(t, "listing.withdrawn.v1", listing, property, "WITHDRAWN", 2, t0.Add(30*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(cust, "POST", path, "r-7", map[string]any{"report_type": "PRICE_MISMATCH"}); r.Status != 409 {
		t.Fatalf("report on withdrawn listing %d", r.Status)
	}
	var title string
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT title FROM owner_listings WHERE listing_id=$1`, listing).Scan(&title); err != nil || title != "Bright 3-bed flat" {
		t.Fatalf("title %q %v", title, err)
	}
}

func TestOwnerListingsOverRealJetStream(t *testing.T) {
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, plainMarketplace)
	b := k.Broker()
	prefix, ctx := k.RT.Cfg.SubjectPrefix, t.Context()
	if err := b.Conn.EnsureStream(ctx, k.RT.StreamConfig()); err != nil {
		t.Fatal(err)
	}
	if err := b.Conn.EnsureStream(ctx, jetstream.StreamConfig{Name: jetstream.StreamName(prefix, "owner"), Subjects: []string{prefix + ".owner.>", prefix + ".listing.>"}}); err != nil {
		t.Fatal(err)
	}
	k.App.Consumers(ctx, b.Conn)
	listing := ids.New()
	e := listingEvent(t, "listing.published.v1", listing, ids.New(), "PUBLISHED", 1, time.Now().UTC())
	b.Publish(t, prefix, e)
	b.Publish(t, prefix, e)
	testkit.Eventually(t, 30*time.Second, func() bool {
		var n int
		_ = k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM owner_listings WHERE listing_id=$1 AND status='PUBLISHED'`, listing).Scan(&n)
		return n == 1
	}, "owner listing never projected")
}
