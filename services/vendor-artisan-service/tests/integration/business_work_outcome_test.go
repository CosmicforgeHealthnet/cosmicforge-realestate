package integration

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestBusinessWorkOutcomeBeforeCreation(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	actor := k.Account("business-outcomes@provider.test")
	k.Media.Reply = assignmentFile
	other := k.Account("business-unrelated@provider.test")
	org, property, work, assignment, quote := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	ctx := t.Context()
	change := func(domain string, id ids.ID, action, state string, version int64) domainkit.BusinessEvent {
		return domainkit.BusinessEvent{OrganisationID: org, TargetID: id, PropertyID: &property, Operation: action, State: state, Version: version,
			Snapshot: domainkit.BusinessDetail{Domain: domain, ScopeID: property, ParentID: &work, Title: "Pump service", CounterpartyReference: k.RT.PartnerReference(actor)}}
	}
	envelope := func(v domainkit.BusinessEvent) events.Envelope {
		kind := "maintenance.assignment.updated.v1"
		if v.Snapshot.Domain == "vendor_quote" {
			kind = "maintenance.quote.updated.v1"
		}
		return domaintest.Envelope(t, platform.BusinessOperationsService, kind, v.Snapshot.Domain, v.TargetID, v)
	}
	handler := usecases.BusinessHandler(k.RT)
	deliver := func(event events.Envelope) error {
		return k.Deliver(usecases.Consumer, func(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
			var payload domainkit.BusinessEvent
			if err := e.DecodePayload(&payload); err != nil {
				return err
			}
			return handler(ctx, tx, e, payload)
		}, event)
	}
	unprocessed := func(event events.Envelope, permanent bool) {
		t.Helper()
		err := deliver(event)
		if err == nil || events.IsPermanent(err) != permanent {
			t.Fatalf("expected refusal (permanent=%t), got %v", permanent, err)
		}
		var exists bool
		if err = k.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM processed_events WHERE consumer=$1 AND event_id=$2)`, usecases.Consumer, event.EventID).Scan(&exists); err != nil || exists {
			t.Fatalf("inbox consumed rejected event: %v", err)
		}
	}
	apply := func(event events.Envelope) {
		t.Helper()
		for range 2 {
			if err := deliver(event); err != nil {
				t.Fatal(err)
			}
		}
	}
	cancel := envelope(change("provider_assignment", assignment, "CANCEL", "CANCELLED", 2))
	withdraw := envelope(change("vendor_quote", quote, "WITHDRAW", "WITHDRAWN", 2))
	unprocessed(cancel, false)
	unprocessed(withdraw, false)

	// The real consumer must retry a missing projection without exhausting
	// the delivery or needing any repair to its inbox.
	b := k.Broker()
	prefix := k.RT.Cfg.SubjectPrefix
	stream := jetstream.StreamName(prefix, "business_operations")
	if err := b.Conn.EnsureStream(ctx, jetstream.StreamConfig{Name: stream, Subjects: []string{prefix + ".business.>"}}); err != nil {
		t.Fatal(err)
	}
	if err := k.App.Consumers(ctx, b.Conn); err != nil {
		t.Fatal(err)
	}
	send := func(e events.Envelope) {
		if _, err := b.Conn.Publish(ctx, events.Subject(prefix, "business."+e.EventType), e); err != nil {
			t.Fatal(err)
		}
	}
	send(cancel)
	send(withdraw)
	testkit.Eventually(t, 8*time.Second, func() bool {
		c, err := b.Conn.JetStream().Consumer(ctx, stream, usecases.Consumer)
		if err != nil {
			return false
		}
		info, err := c.Info(ctx)
		return err == nil && info.NumAckPending == 2 && info.NumRedelivered > 0
	}, "outcomes did not remain unacknowledged for retry")
	send(envelope(change("provider_assignment", assignment, "CREATED", "REQUESTED", 1)))
	send(envelope(change("vendor_quote", quote, "CREATED", "REQUESTED", 1)))
	testkit.Eventually(t, 15*time.Second, func() bool {
		var complete bool
		err := k.RT.Pool.QueryRow(ctx, `SELECT
            EXISTS(SELECT FROM work_requests WHERE business_assignment_id=$1 AND state='CANCELLED' AND business_version=2)
            AND EXISTS(SELECT FROM quote_requests WHERE business_quote_id=$2 AND state='WITHDRAWN')
            AND (SELECT count(*) FROM processed_events WHERE consumer=$3)=4
            AND NOT EXISTS(SELECT FROM provider_event_failures)`, assignment, quote, usecases.Consumer).Scan(&complete)
		if err != nil || !complete {
			return false
		}
		c, err := b.Conn.JetStream().Consumer(ctx, stream, usecases.Consumer)
		if err != nil {
			return false
		}
		info, err := c.Info(ctx)
		return err == nil && info.NumPending == 0 && info.NumAckPending == 0
	}, "missing terminal state or remaining backlog")
	apply(cancel)
	apply(withdraw)

	assignment = ids.New()
	apply(envelope(change("provider_assignment", assignment, "CREATED", "REQUESTED", 1)))
	apply(envelope(change("provider_assignment", assignment, "RECORD_ARRIVAL", "ON_SITE", 3)))
	apply(envelope(change("provider_assignment", assignment, "CANCEL", "CANCELLED", 2)))
	bad := change("provider_assignment", assignment, "CANCEL", "CANCELLED", 3)
	for _, edit := range []func(*domainkit.BusinessEvent){
		func(e *domainkit.BusinessEvent) { e.OrganisationID = ids.New() },
		func(e *domainkit.BusinessEvent) { p := ids.New(); e.PropertyID = &p; e.Snapshot.ScopeID = p },
		func(e *domainkit.BusinessEvent) { e.PropertyID = nil },
		func(e *domainkit.BusinessEvent) { e.Snapshot.ParentID = nil },
		func(e *domainkit.BusinessEvent) { w := ids.New(); e.Snapshot.ParentID = &w },
		func(e *domainkit.BusinessEvent) { e.Snapshot.CounterpartyReference = k.RT.PartnerReference(other) },
		func(e *domainkit.BusinessEvent) { e.Operation = "RECORD_ACCEPTANCE" },
		func(e *domainkit.BusinessEvent) { e.Version = 4 },
	} {
		v := bad
		edit(&v)
		unprocessed(envelope(v), true)
	}
	mismatch := envelope(bad)
	mismatch.AggregateID = ids.New()
	unprocessed(mismatch, true)
	var unchanged bool
	if err := k.RT.Pool.QueryRow(ctx, `SELECT state='OFFERED' AND business_state='ON_SITE' AND business_version=3 FROM work_requests WHERE business_assignment_id=$1`, assignment).Scan(&unchanged); err != nil || !unchanged {
		t.Fatalf("stale or foreign cancellation mutated newer work: %v", err)
	}

	// Approval or rejection can overtake the signed RECORD_QUOTE response.
	// The event cannot authorize a price or substitute for submission.
	for _, outcome := range []struct{ action, state string }{{"ACCEPT", "ACCEPTED"}, {"REJECT", "REJECTED"}} {
		id := ids.New()
		apply(envelope(change("vendor_quote", id, "CREATED", "REQUESTED", 1)))
		var local ids.ID
		if err := k.RT.Pool.QueryRow(ctx, "SELECT id FROM quote_requests WHERE business_quote_id=$1", id).Scan(&local); err != nil {
			t.Fatal(err)
		}
		amount, currency := int64(15000), "NGN"
		external := "artisan-quote:" + local.String()
		v := change("vendor_quote", id, outcome.action, outcome.state, 3)
		v.Snapshot.AmountMinor, v.Snapshot.Currency, v.Snapshot.ExternalReference = &amount, &currency, external
		decision := envelope(v)
		unprocessed(decision, false)
		evidence := ids.New()
		k.Business.Reply = func(c domaintest.Call) (int, any) {
			return 200, map[string]any{"domain": "vendor_quote", "record": map[string]any{"id": id, "property_id": property, "parent_id": work, "state": "RECEIVED", "version": 2,
				"counterparty_reference": k.RT.PartnerReference(actor), "external_reference": external, "last_action": "RECORD_QUOTE", "amount_minor": amount, "currency": currency, "evidence_refs": []ids.ID{evidence},
				"attributes": map[string]any{"reported_by_service": platform.ArtisanService, "reported_by_account": actor}}}
		}
		r := k.Actor(actor, "POST", "/quote-requests/"+local.String()+"/submit", ids.New().String(), map[string]any{"amount_minor": amount, "currency": currency, "evidence_refs": []ids.ID{evidence}})
		if r.Status != 200 {
			t.Fatalf("signed quote submission: %d", r.Status)
		}
		wrong := v
		wrong.Snapshot.AmountMinor = nil
		unprocessed(envelope(wrong), true)
		wrong = v
		wrong.OrganisationID = ids.New()
		unprocessed(envelope(wrong), true)
		apply(decision)
		var ok bool
		if err := k.RT.Pool.QueryRow(ctx, `SELECT state=$2 AND amount_minor=$3 AND (SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND payload->>'state'=$2)=1 FROM quote_requests WHERE id=$1`, local, outcome.state, amount).Scan(&ok); err != nil || !ok {
			t.Fatalf("incorrect quote outcome or publication: %v", err)
		}
	}
}
