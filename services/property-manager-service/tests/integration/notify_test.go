package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/notify"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestManagerNotificationsFollowPreferences covers S16-02: a change to the
// manager's mandate at its source queues one notification (a redelivered
// event does not queue another); the worker sends it through
// notification-service to the manager's address; with email turned off in
// the manager's preferences the next one is suppressed with a reason and not
// sent; inside the manager's quiet hours it is deferred; the manager reads
// the delivery state back.
func TestManagerNotificationsFollowPreferences(t *testing.T) {
	k, _ := firmKit(t)
	ctx := context.Background()
	email := "notify@pm.test"
	mgr := k.Account(email)
	sweep := func() {
		t.Helper()
		if err := notify.New(k.RT, k.Mail).Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	deliver := func(typ, status string, version int64) {
		t.Helper()
		if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, typ, assignment, assignmentPayload(assignment, property, mgr, status, version, ends))); err != nil {
			t.Fatal(err)
		}
	}
	state := func(ref string) string {
		var s string
		_ = k.RT.Pool.QueryRow(ctx, `SELECT state||':'||coalesce(reason_code,'') FROM notification_requests WHERE reference=$1`, ref).Scan(&s)
		return s
	}
	ref := func(v int) string { return "owner-mandate:" + assignment.String() + ":" + string(rune('0'+v)) }

	deliver("manager.assignment.created.v1", "ACTIVE", 1)
	deliver("manager.assignment.created.v1", "ACTIVE", 1) // redelivered
	if n := k.scalar(`SELECT count(*) FROM notification_requests WHERE account_id=$1`, mgr).(int64); n != 1 {
		t.Fatalf("one notification per change, got %d", n)
	}
	sweep()
	if msgs := k.Mail.Messages(email, notify.TemplateMandateUpdated); len(msgs) != 1 || msgs[0].Variables["status"] != "ACTIVE" || msgs[0].Variables["property_ref"] != property.String() {
		t.Fatalf("mandate notification %+v", msgs)
	}
	if s := state(ref(1)); s != "SENT:" {
		t.Fatalf("after sending: %s", s)
	}

	// Email turned off: suppressed with a reason, nothing sent.
	if r := k.Actor(mgr, "PUT", "/preferences", "np-1", map[string]any{"locale": "en-NG", "timezone": "Africa/Lagos", "channels": []string{"IN_APP"}, "version": 0}); r.Status != 200 {
		t.Fatalf("preferences %d %s", r.Status, r.Raw)
	}
	deliver("manager.assignment.updated.v1", "SUSPENDED", 2)
	sweep()
	if s := state(ref(2)); s != "SUPPRESSED:CHANNEL_DISABLED" {
		t.Fatalf("with email off: %s", s)
	}
	if n := len(k.Mail.Messages(email, notify.TemplateMandateUpdated)); n != 1 {
		t.Fatalf("a suppressed notification was sent: %d", n)
	}

	// Quiet hours covering now (in the manager's timezone): deferred.
	now := time.Now().In(time.FixedZone("WAT", 3600))
	start, end := now.Add(-time.Hour).Format("15:04"), now.Add(2*time.Hour).Format("15:04")
	if r := k.Actor(mgr, "PUT", "/preferences", "np-2", map[string]any{"locale": "en-NG", "timezone": "Africa/Lagos", "channels": []string{"EMAIL"},
		"quiet_hours": map[string]any{"start": start, "end": end}, "version": 1}); r.Status != 200 {
		t.Fatalf("quiet hours %d %s", r.Status, r.Raw)
	}
	deliver("manager.assignment.updated.v1", "ACTIVE", 3)
	sweep()
	if s := state(ref(3)); s != "QUEUED:QUIET_HOURS" {
		t.Fatalf("inside quiet hours: %s", s)
	}

	items := k.Actor(mgr, "GET", "/notification-status", "", nil).Items()
	if len(items) != 3 {
		t.Fatalf("notification status %v", items)
	}
	if r := k.Actor(k.Account("other-notify@pm.test"), "GET", "/notification-status", "", nil).Items(); len(r) != 0 {
		t.Fatalf("another manager sees these notifications: %v", r)
	}
}
