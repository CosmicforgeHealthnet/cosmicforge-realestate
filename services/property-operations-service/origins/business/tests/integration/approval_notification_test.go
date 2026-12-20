package integration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/approvals"
	businessEvents "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/events"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/notification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

type approvalDeliveryRecorder struct {
	down     bool
	attempts []ids.ID
}

func (s *approvalDeliveryRecorder) Send(_ context.Context, r notification.SendRequest, _ string) (notification.Accepted, error) {
	s.attempts = append(s.attempts, r.Recipient.ID)
	if s.down {
		return notification.Accepted{}, errors.New("temporary notification outage")
	}
	return notification.Accepted{NotificationID: ids.New()}, nil
}

// Exercise encrypted production jobs through the actual worker. Only the
// Notification transport is replaced, to control the moment of retry.
func TestApprovalNoticeRechecksCurrentAuthority(t *testing.T) {
	ctx := t.Context()
	h := newBusinessHTTP(t, nil)
	owner, decider, observer := h.user(), h.user(), h.user()
	h.secure(owner)
	member := h.join(decider, owner, []string{"approvals:decide", "staff:approve"})
	h.join(observer, owner, []string{"staff:approve"})
	action := approvals.ActionStaffRoleChange
	policy := map[string]any{"action": action, "risk": "HIGH", "scope_kind": "COMPANY", "levels": []map[string]any{{"capability": "staff:approve", "count": 1, "require_mfa": true}}}
	if status, _ := h.call(owner, "POST", "/approval-policies", policy, nil); status != 201 {
		t.Fatalf("policy HTTP %d", status)
	}
	var role ids.ID
	if err := h.db.Pool.QueryRow(ctx, `SELECT role_id FROM staff_memberships WHERE id=$1`, member).Scan(&role); err != nil {
		t.Fatal(err)
	}
	request := map[string]any{"action": action, "risk": "HIGH", "scope_kind": "COMPANY", "operation": map[string]any{"staff_id": member, "role_id": role, "version": 1}, "reason": "Review independent role reassignment"}
	status, raw := h.call(owner, "POST", "/approvals", request, nil)
	if status != 201 {
		t.Fatalf("request HTTP %d", status)
	}
	id := commercialData[struct {
		Approval approvals.View `json:"approval"`
	}](t, raw).Approval.ID
	rows, err := h.db.Pool.Query(ctx, `SELECT event_id,event_type,producer,aggregate_type,aggregate_id,payload,occurred_at FROM outbox_events WHERE event_type=$1`, businessEvents.NotificationRequested)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	jobs := map[ids.ID]events.Envelope{}
	for rows.Next() {
		var ev events.Envelope
		var payload []byte
		if err := rows.Scan(&ev.EventID, &ev.EventType, &ev.Producer, &ev.AggregateType, &ev.AggregateID, &payload, &ev.OccurredAt); err != nil {
			t.Fatal(err)
		}
		ev.Payload = payload
		r, err := businessEvents.OpenNotification(h.service.Sealer, ev)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(r.CallerReference, "business-approval:"+id.String()+":") {
			if _, exists := jobs[r.Recipient.ID]; exists {
				t.Fatal("duplicate approval dispatch")
			}
			jobs[r.Recipient.ID] = ev
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("expected three approval candidates, got %d", len(jobs))
	}
	recorder := new(approvalDeliveryRecorder)
	worker := workers.Notifications{Pool: h.db.Pool, Sealer: h.service.Sealer, Sender: recorder}
	handle := func(ev events.Envelope) {
		t.Helper()
		if err := worker.Handle(ctx, events.Delivery{Envelope: ev}); err != nil {
			t.Fatal(err)
		}
	}
	requester := jobs[owner.registered.AccountID]
	t.Run("JetStream_duplicate_requester_dispatch", func(t *testing.T) {
		verifyApprovalRedelivery(t, h, &worker, requester)
	})
	handle(requester)
	handle(requester)
	// The observer has the policy capability but cannot make decisions.
	handle(jobs[observer.registered.AccountID])
	if len(recorder.attempts) != 1 || recorder.attempts[0] != owner.registered.AccountID {
		t.Fatal("requester or independent decision scope violated")
	}
	prompt := jobs[decider.registered.AccountID]
	// Before the version reference was added, only an exact sealed template
	// and unchanged request/membership could establish the destination.
	legacy, err := businessEvents.OpenNotification(h.service.Sealer, prompt)
	if err != nil {
		t.Fatal(err)
	}
	legacy.CallerReference = ""
	legacyAllowed := func(r notification.SendRequest, want bool) {
		t.Helper()
		tx, err := h.db.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		allowed, err := businesshttp.ApprovalNoticeAllowed(ctx, tx, r, prompt.OccurredAt)
		if err != nil || allowed != want {
			t.Fatalf("legacy authorization = %v, want %v: %v", allowed, want, err)
		}
	}
	legacyAllowed(legacy, true)
	wrong := legacy
	wrong.Destinations.Email = owner.email
	legacyAllowed(wrong, false)
	wrong = legacy
	wrong.Variables = map[string]string{"title": "Approval required", "message": legacy.Variables["message"] + " extra"}
	legacyAllowed(wrong, false)
	wrong = legacy
	wrong.CallerReference = "business-approval:" + id.String() + ":" + member.String() + ":2:1"
	legacyAllowed(wrong, false)
	recorder.down = true
	if err := worker.Handle(ctx, events.Delivery{Envelope: prompt}); err == nil || len(recorder.attempts) != 2 || recorder.attempts[1] != decider.registered.AccountID {
		t.Fatal("authorized prompt did not reach the failing transport")
	}
	if _, err := h.db.Pool.Exec(ctx, `UPDATE staff_memberships SET status='SUSPENDED',version=version+1,updated_at=now() WHERE id=$1`, member); err != nil {
		t.Fatal(err)
	}
	recorder.down = false
	legacyAllowed(legacy, false)
	handle(prompt)
	handle(prompt)
	var suppressed int
	if err := h.db.Pool.QueryRow(ctx, `SELECT count(*) FROM security_events WHERE event_type='APPROVAL_NOTIFICATION_SUPPRESSED'`).Scan(&suppressed); err != nil || suppressed != 2 || len(recorder.attempts) != 2 {
		t.Fatal("revoked recipient was retried or suppression audit was not idempotent")
	}
}

// Publish the original sealed outbox event. First prove JetStream's own
// duplicate handling. Then publish its exact bytes again without transport
// deduplication to exercise the Business inbox on an actual second delivery.
func verifyApprovalRedelivery(t *testing.T, h *businessHarness, worker *workers.Notifications, ev events.Envelope) {
	t.Helper()
	ctx := t.Context()
	broker := testkit.StartNATS(t)
	conn, err := jetstream.Connect(jetstream.Config{URL: broker.URL, Name: "business-approval-redelivery"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	const prefix = "realestate"
	stream := businessEvents.StreamConfig(prefix)
	if err := conn.EnsureStream(ctx, stream); err != nil {
		t.Fatal(err)
	}
	subject := events.Subject(prefix, businessEvents.NotificationRequested)
	done := make(chan error, 2)
	consumer, err := conn.Consume(ctx, jetstream.ConsumerConfig{Stream: stream.Name, Durable: workers.NotificationConsumer, FilterSubjects: []string{subject}, AckWait: 10 * time.Second, MaxDeliver: 2, OnFailure: worker.Quarantine}, func(ctx context.Context, d events.Delivery) error {
		err := worker.Handle(ctx, d)
		select {
		case done <- err:
		case <-ctx.Done():
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	defer consumer.Stop()
	completed := func() {
		t.Helper()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(12 * time.Second):
			t.Fatal("worker did not finish consuming the approval notification")
		}
	}
	ack, err := conn.Publish(ctx, subject, ev)
	if err != nil || ack.Duplicate {
		t.Fatalf("first approval publish failed: %v", err)
	}
	completed()
	dup, err := conn.Publish(ctx, subject, ev)
	if err != nil || !dup.Duplicate || dup.Sequence != ack.Sequence {
		t.Fatalf("broker did not deduplicate the original message ID: %v", err)
	}
	raw, err := ev.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	redelivered, err := conn.JetStream().Publish(ctx, subject, raw)
	if err != nil || redelivered.Duplicate || redelivered.Sequence <= ack.Sequence {
		t.Fatalf("forced redelivery was not a new stream entry: %v", err)
	}
	completed()
	var processed, accepted int
	err = h.db.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM processed_events WHERE consumer=$1 AND event_id=$2),
    (SELECT count(*) FROM notification_acceptances WHERE event_id=$2 AND job_id=$3)`, workers.NotificationConsumer, ev.EventID, ev.AggregateID).Scan(&processed, &accepted)
	if err != nil || processed != 1 || accepted != 1 {
		t.Fatalf("redelivery ledger: processed %d accepted %d: %v", processed, accepted, err)
	}
}
