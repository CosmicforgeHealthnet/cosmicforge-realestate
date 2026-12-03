package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/reports"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/workers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestReportDueReminderAndRetention covers S23-03: the SLA scheduler
// reminds the mandate's manager once about a draft report due within a day
// (not about one due later, nor a submitted one), and retention purges
// expired idempotency records, long-expired sign-in codes, old
// deduplication marks and settled notifications' variables while keeping
// recent ones.
func TestReportDueReminderAndRetention(t *testing.T) {
	k := newKit(t)
	ctx := context.Background()
	mgr := k.Account("sla@pm.test")
	assignment, property := ids.New(), ids.New()
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, mgr, "ACTIVE", 1, time.Now().UTC().Add(120*24*time.Hour)))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	report := func(state string, due time.Duration) ids.ID {
		id := ids.New()
		if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO manager_reports(id,mandate_source,mandate_id,manager_owner_type,manager_owner_id,property_id,source_party_id,kind,window_start,window_end,currency,source_version,freshness,state,content,content_digest,due_at,author_id)
			VALUES($1,'OWNER',$2,'ACCOUNT',$3,$4,$5,'MONTHLY',now()-interval '30 days',now(),'NGN',1,'FRESH',$6,'{}',NULL,now()+$7::interval,$3)`, id, mandate, mgr, property, ids.New(), state, due.String()); err != nil {
			t.Fatal(err)
		}
		return id
	}
	soon, later := report("DRAFT", 6*time.Hour), report("DRAFT", 72*time.Hour)
	report("SUBMITTED", 2*time.Hour)
	m := reports.New(k.RT)
	for i := 0; i < 2; i++ {
		if err := m.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := k.scalar(`SELECT count(*) FROM notification_requests WHERE account_id=$1 AND template_key='manager.report_due'`, mgr).(int64); n != 1 {
		t.Fatalf("one reminder: %d", n)
	}
	if n := k.scalar(`SELECT count(*) FROM notification_requests WHERE reference=$1 AND variables ? 'due_at'`, "report_due:"+soon.String()).(int64); n != 1 {
		t.Fatal("the reminder is for the report due within a day")
	}
	if n := k.scalar(`SELECT count(*) FROM notification_requests WHERE reference=$1`, "report_due:"+later.String()).(int64); n != 0 {
		t.Fatal("no reminder three days ahead")
	}

	// Retention.
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE notification_requests SET state='SENT',updated_at=now()-interval '100 days' WHERE account_id=$1`, mgr)
	recent := ids.New()
	exec(`INSERT INTO notification_requests(id,account_id,template_key,variables,reference,state) VALUES($1,$2,'manager.report_due','{"report_ref":"r"}','retention-recent','SENT')`, recent, mgr)
	exec(`INSERT INTO processed_events(consumer,event_id,event_type,processed_at) VALUES('retention-test',$1,'x',now()-interval '120 days'),('retention-test',$2,'x',now())`, ids.New(), ids.New())
	exec(`INSERT INTO email_otp_challenges(id,account_id,purpose,email,code_hash,expires_at,created_at) VALUES($1,$2,'LOGIN','sla@pm.test','x',now()-interval '40 days',now()-interval '40 days'),($3,$2,'LOGIN','sla@pm.test','y',now()+interval '5 minutes',now())`, ids.New(), mgr, ids.New())
	exec(`UPDATE idempotency_records SET expires_at=now()-interval '1 hour' WHERE id IN (SELECT id FROM idempotency_records LIMIT 1)`)
	if err := workers.NewRetention(k.RT).Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if n := k.scalar(`SELECT count(*) FROM processed_events WHERE consumer='retention-test'`).(int64); n != 1 {
		t.Fatalf("old deduplication marks purged, recent kept: %d", n)
	}
	if n := k.scalar(`SELECT count(*) FROM email_otp_challenges WHERE account_id=$1 AND code_hash IN ('x','y')`, mgr).(int64); n != 1 {
		t.Fatalf("long-expired codes purged, live kept: %d", n)
	}
	if n := k.scalar(`SELECT count(*) FROM idempotency_records WHERE expires_at < now()`).(int64); n != 0 {
		t.Fatalf("expired idempotency records purged: %d", n)
	}
	if n := k.scalar(`SELECT count(*) FROM notification_requests WHERE account_id=$1 AND variables<>'{}'::jsonb`, mgr).(int64); n != 1 {
		t.Fatalf("settled notification variables cleared, recent kept: %d", n)
	}
}
