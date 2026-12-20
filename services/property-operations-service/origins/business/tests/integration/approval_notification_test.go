package integration

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/approvals"
	businessEvents "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/notification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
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
	handle(requester)
	handle(requester)
	// The observer has the policy capability but cannot make decisions.
	handle(jobs[observer.registered.AccountID])
	if len(recorder.attempts) != 1 || recorder.attempts[0] != owner.registered.AccountID {
		t.Fatal("requester or independent decision scope violated")
	}
	prompt := jobs[decider.registered.AccountID]
	recorder.down = true
	if err := worker.Handle(ctx, events.Delivery{Envelope: prompt}); err == nil || len(recorder.attempts) != 2 || recorder.attempts[1] != decider.registered.AccountID {
		t.Fatal("authorized prompt did not reach the failing transport")
	}
	if _, err := h.db.Pool.Exec(ctx, `UPDATE staff_memberships SET status='SUSPENDED',version=version+1,updated_at=now() WHERE id=$1`, member); err != nil {
		t.Fatal(err)
	}
	recorder.down = false
	handle(prompt)
	handle(prompt)
	var suppressed int
	if err := h.db.Pool.QueryRow(ctx, `SELECT count(*) FROM security_events WHERE event_type='APPROVAL_NOTIFICATION_SUPPRESSED'`).Scan(&suppressed); err != nil || suppressed != 2 || len(recorder.attempts) != 2 {
		t.Fatal("revoked recipient was retried or suppression audit was not idempotent")
	}
}
