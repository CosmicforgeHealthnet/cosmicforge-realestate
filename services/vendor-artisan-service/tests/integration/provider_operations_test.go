package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Walk the runtime registrations, including future routes. A public account
// endpoint still requires a genuine gateway credential at the service boundary.
func TestProviderRouteAuthenticationBoundary(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	app := k.App
	alias := app.ActorAlias
	app.ActorAlias = ""
	routes := k.RT.Handler(app).(chi.Routes)
	parameter := regexp.MustCompile(`[{][^}]+[}]`)
	gateway, internal := 0, 0
	deny := func(method, path string) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		req.Header.Set("X-Workspace-ID", ids.New().String())
		req.Header.Set("X-Actor-ID", ids.New().String())
		req.Header.Set("X-Organisation-ID", ids.New().String())
		w := httptest.NewRecorder()
		k.Server.Config.Handler.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s accepted unsigned headers, status %d", method, path, w.Code)
		}
	}
	prefix := "/api/v1/" + string(platform.DomainArtisan)
	err := chi.Walk(routes, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		concrete := parameter.ReplaceAllString(path, ids.New().String())
		switch {
		case strings.HasPrefix(path, prefix+"/"):
			gateway++
			deny(method, concrete)
			deny(method, alias+strings.TrimPrefix(concrete, prefix))
		case strings.HasPrefix(path, "/internal/v1/"):
			internal++
			deny(method, concrete)
			// An authenticated peer outside the service allow-list cannot bypass
			// the outer role check, even on an endpoint requiring no JSON body.
			wrong := k.Service(platform.ArtisanService, ids.Nil, method, strings.TrimPrefix(concrete, "/internal/v1"), ids.New().String(), nil)
			if wrong.Status != http.StatusForbidden {
				t.Errorf("%s %s wrong service received %d", method, path, wrong.Status)
			}
		}
		return nil
	})
	if err != nil || gateway == 0 || internal == 0 || alias != platform.VendorArtisanAPIPrefix {
		t.Fatal(gateway, internal, alias, err)
	}
	t.Logf("checked %d gateway operations on each prefix and %d internal operations", gateway, internal)
}

func TestProviderDeliveryAtomicityAndLineage(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	ctx := t.Context()
	aggregate, shipment, root := ids.New(), ids.New(), ids.New()
	parent := domaintest.Envelope(t, platform.PaymentService, "finance.payment.collected.v1", "payment_intent", ids.New(), map[string]any{})
	parent.Metadata = map[string]string{"correlation_id": root.String()}
	fail := errors.New("forced interruption before commit")
	interrupt := true
	apply := func(ctx context.Context, tx pgx.Tx, _ events.Envelope) error {
		e, err := k.RT.Event(ctx, "artisan.transport.changed.v1", "transport_job", aggregate, map[string]any{"id": aggregate, "shipment_id": shipment, "version": 7, "state": "QUOTED"})
		if err != nil {
			return err
		}
		if err = k.RT.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{TargetID: aggregate, TargetType: "transport_job", Action: "transport.quoted"}, Events: []events.Envelope{e}}); err != nil {
			return err
		}
		if interrupt {
			return fail
		}
		return nil
	}
	const durable = "test-provider-transport"
	counts := func(n int) {
		t.Helper()
		var auditCount, outbox, processed, position int
		err := k.RT.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM audit_events WHERE target_id=$1),
   (SELECT count(*) FROM outbox_events WHERE aggregate_id=$1),
   (SELECT count(*) FROM processed_events WHERE consumer=$2),
   coalesce((SELECT position FROM provider_event_sequences WHERE aggregate_type='transport_job' AND aggregate_id=$1),0)`, aggregate, durable).Scan(&auditCount, &outbox, &processed, &position)
		if err != nil || auditCount != n || outbox != n || processed != n || position != n {
			t.Fatal("atomic delivery", auditCount, outbox, processed, position, err)
		}
	}
	if err := k.Deliver(durable, apply, parent); !errors.Is(err, fail) {
		t.Fatal(err)
	}
	counts(0)
	interrupt = false
	for i := 1; i <= 2; i++ {
		if i == 2 {
			parent.EventID = ids.New()
		}
		for range 2 {
			if err := k.Deliver(durable, apply, parent); err != nil {
				t.Fatal(err)
			}
		}
		counts(i)
		var matches int
		err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND (metadata->>'aggregate_version')::int=$2
   AND (metadata->>'causation_id')::uuid=$3 AND (metadata->>'correlation_id')::uuid=$4 AND payload->>'version'='7'`, aggregate, i, parent.EventID, root).Scan(&matches)
		if err != nil || matches != 1 {
			t.Fatal("publication position must not overwrite entity version", i, matches, err)
		}
	}
}

// Each test filter includes its stream's naming convention, independent of
// the application registration. The operations checker verifies exact parity.
var providerSubscribedTypes = map[string][]string{
	"business_operations": {"maintenance.assignment.updated.v1", "maintenance.quote.updated.v1"},
	"owner":               {"maintenance.request.created.v1", "maintenance.request.updated.v1"},
	"admin":               {"admin.financial_policy.updated.v1"},
	"verification":        {"verification.verified.v1", "verification.rejected.v1", "verification.expired.v1"},
	"media":               {"media.scanning.v1", "media.ready.v1", "media.rejected.v1", "media.deleted.v1"},
	"finance":             {"finance.allocation_created.v1", "finance.allocation_released.v1", "finance.case_decided.v1", "finance.case_opened.v1", "finance.financial_reversed.v1", "finance.payment.collected.v1", "finance.payout_confirmed.v1", "finance.payout_failed.v1", "finance.payout_initiated.v1", "finance.payout_resolution_required.v1", "finance.refund_reserved.v1", "finance.refund_state_changed.v1", "finance.wallet_spent.v1"},
}

func TestProviderConsumerQuarantine(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	b := k.Broker()
	ctx := t.Context()
	prefix := k.RT.Cfg.SubjectPrefix
	type event struct{ subject, kind string }
	var messages []event
	for area, types := range providerSubscribedTypes {
		config := jetstream.StreamConfig{Name: jetstream.StreamName(prefix, area)}
		for _, typ := range types {
			name := typ
			if area == "business_operations" {
				name = "business." + typ
			}
			subject := events.Subject(prefix, name)
			config.Subjects = append(config.Subjects, subject)
			messages = append(messages, event{subject, typ})
		}
		if err := b.Conn.EnsureStream(ctx, config); err != nil {
			t.Fatal(err)
		}
	}
	if err := k.App.Consumers(ctx, b.Conn); err != nil {
		t.Fatal(err)
	}
	for _, m := range messages {
		e := domaintest.Envelope(t, platform.ArtisanService, m.kind, "fixture", ids.New(), map[string]any{"private": "not-for-review"})
		if _, err := b.Conn.Publish(ctx, m.subject, e); err != nil {
			t.Fatal(err)
		}
	}
	// Correct publisher on the wrong subject. Even when the handler supports
	// both types, the discrepancy must fail before marking delivery processed.
	original := ids.New()
	mismatch := domaintest.Envelope(t, platform.PaymentService, "finance.payment.collected.v1", "payment_intent", original, map[string]any{"intent_id": original})
	if _, err := b.Conn.Publish(ctx, events.Subject(prefix, "finance.refund_reserved.v1"), mismatch); err != nil {
		t.Fatal(err)
	}
	var count, unsafe int
	testkit.Eventually(t, 25*time.Second, func() bool {
		err := k.RT.Pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE event_id IS NULL OR stream_sequence<1 OR failure_class<>'PERMANENT' OR to_jsonb(f)::text LIKE '%not-for-review%') FROM provider_event_failures f`).Scan(&count, &unsafe)
		return err == nil && count == len(messages)+1
	}, "quarantine did not retain every rejected delivery")
	var processed int
	if err := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM processed_events").Scan(&processed); err != nil || processed != 0 || unsafe != 0 {
		t.Fatal("untrusted delivery escaped quarantine", processed, unsafe, err)
	}
	t.Logf("quarantined foreign publications on %d subjects and one mismatched subject", len(messages))
}

func TestProviderExpiryBatchSkipsLockedCredential(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	ctx := t.Context()
	accounts, profiles, checks := make([]ids.ID, 102), make([]ids.ID, 102), make([]ids.ID, 102)
	for i := range accounts {
		accounts[i], profiles[i], checks[i] = ids.New(), ids.New(), ids.New()
	}
	_, err := k.RT.Pool.Exec(ctx, `WITH inserted AS (
 INSERT INTO domain_accounts(id,email,display_name,password_hash)
 SELECT a,a::text||'@batch.test','Synthetic','inert' FROM unnest($1::uuid[]) a RETURNING id)
 INSERT INTO artisan_profiles(account_id,id,display_name,trades,state,verification_id,verified_at,expires_at)
 SELECT a,profile,'Synthetic',ARRAY['PLUMBING'],'VERIFIED',proof,now()-interval '2 days',now()-interval '1 day'
 FROM unnest($1::uuid[],$2::uuid[],$3::uuid[]) AS v(a,profile,proof) JOIN inserted ON inserted.id=v.a`, accounts, profiles, checks)
	if err != nil {
		t.Fatal(err)
	}
	hold, err := k.RT.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(ctx)
	if _, err = hold.Exec(ctx, `SELECT 1 FROM artisan_profiles ORDER BY expires_at,id LIMIT 1 FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	run := func(expected int) {
		t.Helper()
		batch, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := k.App.Sweep(batch); err != nil {
			t.Fatal(err)
		}
		var count int
		if e := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM artisan_profiles WHERE state='EXPIRED' AND version=2`).Scan(&count); e != nil || count != expected {
			t.Fatal("expiry count", count, e)
		}
	}
	run(100)
	run(101)
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	run(102)
	run(102)
	var steps int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM provider_sweep_observations WHERE attempts=4 AND failures=0`).Scan(&steps); err != nil || steps < 50 {
		t.Fatal("missing sweep observations", steps, err)
	}
	var recorded, notified int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM audit_events WHERE action='artisan.credential_expired'),
	(SELECT count(*) FROM outbox_events WHERE event_type='artisan.credential.updated.v1' AND payload->>'state'='EXPIRED')`).Scan(&recorded, &notified); err != nil || recorded != 102 || notified != recorded {
		t.Fatal("missing or duplicate expiration evidence", recorded, notified, err)
	}
	t.Logf("completed %d sweep operations four times, including held credential recovery", steps)
}

func TestProviderCommandReceiptIsolation(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	ctx := t.Context()
	const key = "private-caller-key"
	const literalName = "O'Brien & Sons (100%_trade)"
	body := map[string]any{"email": "ledger@example.test", "password": "test-only-mutation", "display_name": literalName}
	command := func() domaintest.Response { return k.Actor(ids.Nil, "POST", "/auth/register", key, body) }
	if _, err := k.RT.Pool.Exec(ctx, `ALTER TABLE outbox_events ADD CONSTRAINT simulate_write_failure CHECK(event_type<>'artisan.command.committed.v1')`); err != nil {
		t.Fatal(err)
	}
	if status := command().Status; status < 500 {
		t.Fatalf("expected receipt write failure, status %d", status)
	}
	counts := func(want int) {
		t.Helper()
		var accounts, audits, receipts, commands int
		if e := k.RT.Pool.QueryRow(ctx, `SELECT
 (SELECT count(*) FROM domain_accounts WHERE email='ledger@example.test'),
 (SELECT count(*) FROM audit_events WHERE action='provider.command_committed'),
 (SELECT count(*) FROM outbox_events WHERE event_type='artisan.command.committed.v1'),
 (SELECT count(*) FROM idempotency_records WHERE status='COMPLETED')`).Scan(&accounts, &audits, &receipts, &commands); e != nil || accounts != want || audits != want || receipts != want || commands != want {
			t.Fatal("commit disagreement", accounts, audits, receipts, commands, e)
		}
	}
	counts(0)
	if _, err := k.RT.Pool.Exec(ctx, `ALTER TABLE outbox_events DROP CONSTRAINT simulate_write_failure`); err != nil {
		t.Fatal(err)
	}
	created := command()
	if created.Status != 201 {
		t.Fatal("original key retry", created.Status)
	}
	account, err := ids.ParseV7(created.Data()["id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := k.RT.Pool.QueryRow(ctx, `SELECT display_name FROM domain_accounts WHERE id=$1`, account).Scan(&stored); err != nil || stored != literalName {
		t.Fatal("quoted name and wildcard characters must remain literal values", err)
	}
	if again := command(); again.Status != 201 || again.Data()["id"] != account.String() {
		t.Fatal("registration replay changed")
	}
	body["display_name"] = "Changed"
	if response := command(); response.Status != 409 {
		t.Fatal("mutated replay", response.Status)
	}
	if r := k.Actor(account, "GET", "/me", "ignored-read-key", nil); r.Status != 200 {
		t.Fatal("read", r.Status)
	}
	counts(1)
	var ok bool
	err = k.RT.Pool.QueryRow(ctx, `SELECT payload=jsonb_build_object('method','POST','command_id',i.id,'status_code',201)
 AND (o.metadata->>'aggregate_version')='1' AND a.target_id=i.id
 AND NOT (coalesce(o.metadata,'{}')||coalesce(a.metadata,'{}'))::text LIKE '%private-caller-key%'
 FROM outbox_events o JOIN audit_events a ON a.target_id=o.aggregate_id
 JOIN idempotency_records i ON i.id=o.aggregate_id
 WHERE o.event_type='artisan.command.committed.v1' AND a.action='provider.command_committed'`).Scan(&ok)
	if err != nil || !ok {
		t.Fatal("unsafe or unrelated receipt", err)
	}
}
