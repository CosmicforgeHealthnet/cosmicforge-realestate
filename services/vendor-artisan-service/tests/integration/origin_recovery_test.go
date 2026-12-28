package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	relay "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Exercise both original subjects on the same broker store before and after a
// database restore. A stream sequence is not a request or assignment version.
func TestProviderOriginRecoveryAcrossRestore(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	k := domaintest.New(t, platform.ArtisanService, artisanV4(t), usecases.New)
	actor := ids.New()
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO domain_accounts(id,email,password_hash,display_name,roles) VALUES($1,'restore-worker@provider.test','$argon2id$legacy','Test restore-worker',ARRAY['ARTISAN'])`, actor); err != nil {
		t.Fatal(err)
	}
	b := k.Broker()
	prefix := k.RT.Cfg.SubjectPrefix
	ownerStream := jetstream.StreamName(prefix, "owner")
	businessStream := jetstream.StreamName(prefix, "business_operations")
	for _, sc := range []jetstream.StreamConfig{
		k.RT.StreamConfig(),
		{Name: ownerStream, Subjects: []string{prefix + ".maintenance.request.>"}, DuplicateWindow: 250 * time.Millisecond},
		{Name: businessStream, Subjects: []string{prefix + ".business.>"}, DuplicateWindow: 250 * time.Millisecond},
	} {
		if err := b.Conn.EnsureStream(ctx, sc); err != nil {
			t.Fatal(err)
		}
	}
	start := func(app domainkit.App) func() {
		c, err := jetstream.Connect(jetstream.Config{URL: b.Server.URL, Name: "artisan-service-worker", Logger: k.RT.Log})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(c.JetStream().Conn().Close)
		run, stop := context.WithCancel(ctx)
		if err = app.Consumers(run, c); err != nil {
			stop()
			c.Close()
			t.Fatal(err)
		}
		return func() {
			stop()
			c.Close()
			testkit.Eventually(t, 10*time.Second, c.JetStream().Conn().IsClosed, "worker did not drain")
		}
	}
	positions := func(acked, pending uint64) {
		t.Helper()
		for stream, durable := range map[string]string{ownerStream: usecases.OwnerConsumer, businessStream: usecases.Consumer} {
			testkit.Eventually(t, 15*time.Second, func() bool {
				c, err := b.Conn.JetStream().Consumer(ctx, stream, durable)
				if err != nil {
					return false
				}
				info, err := c.Info(ctx)
				return err == nil && info.AckFloor.Stream == acked && info.AckFloor.Consumer == acked &&
					info.Delivered.Stream == acked && info.NumAckPending == 0 && info.NumPending == pending && info.NumRedelivered == 0
			}, "%s had wrong durable offsets or pending count", durable)
		}
	}
	id, personal, company, workOrder, org, job := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	initial := ownerMaintenance(t, "maintenance.request.created.v1", id, maintenancePayload(id, personal, "QUOTING", 3, nil, nil))
	corporate := func(operation, state string, version int64) events.Envelope {
		v := domainkit.BusinessEvent{OrganisationID: org, TargetID: id, PropertyID: &company, Operation: operation, State: state, Version: version,
			Snapshot: domainkit.BusinessDetail{Domain: "provider_assignment", ParentID: &workOrder, Title: "Boiler service", CounterpartyReference: k.RT.PartnerReference(actor)}}
		return domaintest.Envelope(t, platform.BusinessOperationsService, "maintenance.assignment.updated.v1", "provider_assignment", id, v)
	}
	offered := corporate("CREATED", "REQUESTED", 1)
	publish := func(sequence uint64, personalEvent, companyEvent events.Envelope) {
		t.Helper()
		for stream, e := range map[string]events.Envelope{ownerStream: personalEvent, businessStream: companyEvent} {
			subject := events.Subject(prefix, e.EventType)
			if stream == businessStream {
				subject = events.Subject(prefix, "business."+e.EventType)
			}
			// A replay must get a new stream position. A broker-side duplicate
			// would never reach the worker and cannot prove inbox idempotency.
			testkit.Eventually(t, 5*time.Second, func() bool {
				ack, err := b.Conn.Publish(ctx, subject, e)
				if err != nil {
					t.Fatal(err)
				}
				if ack.Duplicate {
					return false
				}
				if ack.Stream != stream || ack.Sequence != sequence {
					t.Fatalf("unexpected position on %s: %d", stream, ack.Sequence)
				}
				return true
			}, "event failed to reach the durable after the deduplication window")
		}
	}
	stop := start(k.App)
	publish(1, initial, offered)
	positions(1, 0)
	stop()

	// Compare the entire original projection, inbox and pending publication.
	const snapshot = `SELECT jsonb_build_array(to_jsonb(o),to_jsonb(w),(SELECT jsonb_agg(to_jsonb(p) ORDER BY event_id) FROM outbox_events p),
        (SELECT jsonb_agg(to_jsonb(i) ORDER BY consumer) FROM processed_events i))::text,e.event_id
        FROM owner_work_requests o JOIN work_requests w ON o.owner_request_id=w.business_assignment_id
        JOIN outbox_events e ON e.aggregate_id=w.id AND e.event_type='artisan.work_request.updated.v1'
        WHERE o.owner_request_id=$1 AND e.published_at IS NULL AND e.dead_at IS NULL`
	var before, after string
	var pending, restored ids.ID
	if err := k.RT.Pool.QueryRow(ctx, snapshot, id).Scan(&before, &pending); err != nil {
		t.Fatal(err)
	}
	var original map[string]string
	if err := k.RT.Pool.QueryRow(ctx, `SELECT jsonb_object_agg(event_id,event_type) FROM outbox_events WHERE published_at IS NULL AND dead_at IS NULL`).Scan(&original); err != nil || len(original) != 1 || original[pending.String()] != "artisan.work_request.updated.v1" {
		t.Fatalf("incorrect original publication set: %v", err)
	}
	latest := ownerMaintenance(t, "maintenance.request.updated.v1", id, maintenancePayload(id, personal, "ASSIGNED", 6, &job, &actor))
	cancelled := corporate("CANCEL", "CANCELLED", 3)
	publish(2, latest, cancelled)
	positions(1, 1)
	target := restoreProviderDatabase(t, ctx, k)
	db, err := migrate.Open(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = migrate.Up(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	head, err := migrate.Version(ctx, db, migrations.FS)
	if err != nil || head < 208 {
		t.Fatalf("invalid restored head %d: %v", head, err)
	}
	cfg := *k.RT.Cfg
	cfg.DatabaseURL = security.NewSecret(target.URL)
	rt, err := domainkit.Open(ctx, &cfg, k.RT.Log)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if err = rt.Pool.QueryRow(ctx, snapshot, id).Scan(&after, &restored); err != nil || before != after || restored != pending {
		t.Fatalf("projection, inbox or pending event changed across restore: %v", err)
	}

	b.Server.Restart()
	testkit.Eventually(t, 10*time.Second, func() bool { return b.Conn.Ready(ctx) == nil }, "broker did not reconnect")
	positions(1, 1)
	late := ownerMaintenance(t, "maintenance.request.updated.v1", id, maintenancePayload(id, personal, "APPROVAL_PENDING", 4, nil, nil))
	accepted := corporate("RECORD_ACCEPTANCE", "ACCEPTED", 2)
	publish(3, late, accepted)
	publish(4, initial, offered)
	publish(5, latest, cancelled)
	positions(1, 4)
	stop = start(usecases.New(rt))
	positions(5, 0)
	stop()
	var valid bool
	err = rt.Pool.QueryRow(ctx, `SELECT
        (SELECT count(*) FROM processed_events)=6 AND
        (SELECT count(*) FROM processed_events WHERE consumer=$1 AND event_id IN ($2,$3,$4))=3 AND
        (SELECT count(*) FROM processed_events WHERE consumer=$5 AND event_id IN ($6,$7,$8))=3 AND
        (SELECT count(*) FROM owner_work_requests)=1 AND (SELECT count(*) FROM work_requests)=1 AND
        EXISTS(SELECT FROM owner_work_requests WHERE owner_request_id=$9 AND property_id=$10 AND owner_version=6 AND status='ASSIGNED' AND job_id=$11 AND provider_ref=$12) AND
        EXISTS(SELECT FROM work_requests WHERE business_assignment_id=$9 AND property_id=$13 AND business_version=3 AND state='CANCELLED' AND business_state='CANCELLED' AND artisan_account_id=$12 AND organisation_id=$14 AND work_order_id=$15) AND
        NOT EXISTS(SELECT FROM provider_event_failures)`,
		usecases.OwnerConsumer, initial.EventID, latest.EventID, late.EventID,
		usecases.Consumer, offered.EventID, cancelled.EventID, accepted.EventID,
		id, personal, job, actor, company, org, workOrder).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("restored origins diverged after reordered and duplicate delivery: %v", err)
	}
	worker, err := relay.NewWorker(rt.Outbox, b.Conn, relay.WorkerConfig{Owner: "recovered-worker", Logger: rt.Log})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{len(original), 0} {
		if n, err := worker.RunOnce(ctx); err != nil || n != want {
			t.Fatalf("relay published %d, expected %d: %v", n, want, err)
		}
	}
	err = rt.Pool.QueryRow(ctx, `SELECT count(*)=$1 AND bool_and(published_at IS NOT NULL AND dead_at IS NULL AND lease_owner IS NULL) FROM outbox_events`, len(original)).Scan(&valid)
	if err != nil || !valid {
		t.Fatalf("unexpected replay or remaining outbox: %v", err)
	}
	stream, err := b.Conn.JetStream().Stream(ctx, rt.StreamConfig().Name)
	if err != nil {
		t.Fatal(err)
	}
	info, err := stream.Info(ctx)
	if err != nil || info.State.Msgs != uint64(len(original)) {
		t.Fatalf("wrong broker publication count: %v", err)
	}
	for seq := uint64(1); seq <= info.State.Msgs; seq++ {
		message, err := stream.GetMsg(ctx, seq)
		if err != nil {
			t.Fatal(err)
		}
		envelope, err := events.Unmarshal(message.Data)
		if err != nil || original[envelope.EventID.String()] != envelope.EventType || envelope.Producer != string(platform.ArtisanService) {
			t.Fatalf("duplicate or unknown restored publication: %v", err)
		}
		delete(original, envelope.EventID.String())
	}
	if len(original) != 0 {
		t.Fatal("original pending event missing")
	}
	t.Logf("restored v4 to v%d, Owner and Business each resumed at 1 and acknowledged 5, six unique receipts, three original pending events delivered, no backlog or dead events", head)
}
