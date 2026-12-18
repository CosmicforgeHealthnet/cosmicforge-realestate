package e2e

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Inspect each authority separately. The test only reads committed data.
// The service that receives an expiry must consume the producer's exact ID.
func (j *providerJourney) proofOutage(proof string, expire func()) {
	t := j.t
	t.Helper()
	producer := j.observeProviderDB(platform.VerificationService)
	consumer := j.observeProviderDB(platform.ArtisanService)
	j.killWorker(platform.ArtisanService)
	j.nats.Shutdown()
	expire()
	var event ids.ID
	var unconfirmed bool
	if err := producer.QueryRow(t.Context(), `SELECT event_id,published_at IS NULL AND dead_at IS NULL FROM outbox_events
 WHERE event_type='verification.expired.v1' AND aggregate_id=$1`, proof).Scan(&event, &unconfirmed); err != nil || !unconfirmed {
		t.Fatalf("unpublished expiry was not retained during the broker outage: %v", err)
	}
	applied := func() int {
		var n int
		if err := consumer.QueryRow(t.Context(), `SELECT count(*) FROM processed_events p JOIN provider_evidence_signals s ON s.event_id=p.event_id
 WHERE p.consumer='artisan-service-verification' AND p.event_type='verification.expired.v1' AND p.event_id=$1
 AND s.source_kind='verification' AND s.source_id=$2 AND s.status='EXPIRED'`, event, proof).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if applied() != 0 {
		t.Fatal("expiry applied before delivery")
	}
	j.nats.Restart()
	eventually(t, 90*time.Second, "original Verification outbox event delivered after restart", func() bool {
		var published bool
		if err := producer.QueryRow(t.Context(), "SELECT published_at IS NOT NULL AND dead_at IS NULL FROM outbox_events WHERE event_id=$1", event).Scan(&published); err != nil {
			t.Fatal(err)
		}
		return published
	})
	if applied() != 0 {
		t.Fatal("stopped Provider worker applied an expiry")
	}
	j.restartWorker(platform.ArtisanService)
	eventually(t, 90*time.Second, "durable Provider consumer caught up", func() bool { return applied() == 1 })
	j.restartWorker(platform.ArtisanService)
	expire()
	var rows int
	if err := producer.QueryRow(t.Context(), "SELECT count(*) FROM outbox_events WHERE event_type='verification.expired.v1' AND aggregate_id=$1", proof).Scan(&rows); err != nil || rows != 1 || applied() != 1 {
		t.Fatalf("duplicate expiry evidence after replay: %d %v", rows, err)
	}
	t.Log("J42 recovered the committed expiry after broker outage, worker crash and identical Admin retry")
}

func (j *providerJourney) observeProviderDB(s platform.Service) *pgx.Conn {
	t := j.t
	t.Helper()
	db, err := pgx.Connect(t.Context(), j.dbs[s])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	return db
}

// Report a producer-specific queue count on failure. Never log the payload,
// actor, database URL or transport error, which may contain private details.
func (j *providerJourney) checkProviderDelivery() {
	t := j.t
	t.Helper()
	for _, s := range []platform.Service{platform.VerificationService, platform.MediaDocumentService, platform.ArtisanService, platform.AdminService, platform.NotificationService} {
		db := j.observeProviderDB(s)
		var total, pending, dead int
		eventually(t, 60*time.Second, "drain "+string(s)+" outbox", func() bool {
			if err := db.QueryRow(t.Context(), `SELECT count(*),count(*) FILTER(WHERE published_at IS NULL),count(*) FILTER(WHERE dead_at IS NOT NULL) FROM outbox_events`).Scan(&total, &pending, &dead); err != nil {
				t.Fatal(err)
			}
			if dead > 0 {
				t.Fatalf("%s has %d dead outbox entries", s, dead)
			}
			return pending == 0
		})
		t.Logf("outbox service=%s total=%d pending=%d dead=%d", s, total, pending, dead)
	}
}
