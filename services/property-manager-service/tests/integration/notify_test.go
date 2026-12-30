package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"net/url"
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

func TestManagerNotificationHistoryPages(t *testing.T) {
	k, _ := firmKit(t)
	mgr, other := k.Account("notice-page@pm.test"), k.Account("notice-second@pm.test")
	insert := func(account ids.ID, n int, stamp time.Time) {
		t.Helper()
		keys := make([]string, n)
		for i := range keys {
			keys[i] = ids.New().String()
		}
		_, err := k.RT.Pool.Exec(context.Background(), `INSERT INTO notification_requests(id,account_id,template_key,variables,reference,state,reason_code,created_at)
  SELECT x::uuid,$1,'manager.report_due','{"report_ref":"private"}',x,CASE WHEN num%2=0 THEN 'FAILED' ELSE 'QUEUED' END,CASE WHEN num%2=0 THEN 'DELIVERY_FAILED' ELSE 'QUIET_HOURS' END,$3
  FROM unnest($2::text[]) WITH ORDINALITY AS a(x,num)`, account, keys, stamp)
		if err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	insert(mgr, 1001, now)
	insert(other, 3, now)
	start := time.Now()
	path := "/notification-status"
	seen := map[string]bool{}
	for page := 0; page <= 10; page++ {
		res := k.Actor(mgr, "GET", path, "", nil)
		if res.Status != 200 {
			t.Fatal(res.Status)
		}
		rows := res.Items()
		if page < 10 && len(rows) != 100 || page == 10 && len(rows) != 1 {
			t.Fatal("unexpected page size", page, len(rows))
		}
		for _, row := range rows {
			r := row.(map[string]any)
			id := r["id"].(string)
			if seen[id] || r["variables"] != nil || r["reference"] != nil || r["account_id"] != nil || (r["state"] == "QUEUED") != (r["next_attempt_at"] != nil) {
				t.Fatal("bad notification projection")
			}
			seen[id] = true
		}
		cursor, _ := res.Data()["next_cursor"].(string)
		if (page < 10) != (cursor != "") {
			t.Fatal("continuation mismatch")
		}
		path = "/notification-status?cursor=" + url.QueryEscape(cursor)
		if page == 0 {
			if len(k.Actor(other, "GET", path, "", nil).Items()) > 3 {
				t.Fatal("cross-account cursor leak")
			}
			insert(mgr, 1, now.Add(time.Minute))
		}
	}
	if len(seen) != 1001 {
		t.Fatal("incomplete notification history")
	}
	t.Log("1001 notifications with concurrent insert", time.Since(start))
	filtered := k.Actor(mgr, "GET", "/notification-status?limit=7&delivery_state=FAILED", "", nil)
	if len(filtered.Items()) != 7 || filtered.Data()["next_cursor"] == nil {
		t.Fatal("expected continuation for failed emails")
	}
	for _, row := range filtered.Items() {
		if row.(map[string]any)["state"] != "FAILED" {
			t.Fatal("wrong state")
		}
	}
	for _, q := range []string{"limit=0", "limit=101", "cursor=bad", "delivery_state=READ", "delivery_state="} {
		if k.Actor(mgr, "GET", "/notification-status?"+q, "", nil).Status != 400 {
			t.Fatal("accepted", q)
		}
	}
}

type delayedManagerMail func(context.Context, identity.Mail) (ids.ID, error)

func (f delayedManagerMail) Send(ctx context.Context, v identity.Mail) (ids.ID, error) {
	return f(ctx, v)
}

func TestManagerNotificationLateFailurePreservesDelivery(t *testing.T) {
	k, _ := firmKit(t)
	ctx := context.Background()
	account := k.Account("notify-late@pm.test")
	id, confirmed := ids.New(), ids.New()
	_, err := k.RT.Pool.Exec(ctx, `INSERT INTO notification_requests(id,account_id,template_key,variables,reference) VALUES($1,$2,'manager.mandate_updated','{}','delivery-interleaving')`, id, account)
	if err != nil {
		t.Fatal(err)
	}
	called := false
	mail := delayedManagerMail(func(ctx context.Context, v identity.Mail) (ids.ID, error) {
		if v.AccountID != account || v.Key != "pm-notify:"+id.String() {
			t.Fatal("unstable delivery key or destination")
		}
		called = true
		// The other worker has already obtained a terminal readback.
		if _, e := k.RT.Pool.Exec(ctx, `UPDATE notification_requests SET updated_at=now(),state='DELIVERED',attempts=1,notification_id=$2 WHERE id=$1`, id, confirmed); e != nil {
			t.Fatal(e)
		}
		var zero ids.ID
		return zero, identity.ErrDefinite
	})
	if err = notify.New(k.RT, mail).Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	rows := k.Actor(account, "GET", "/notification-status", "", nil).Items()
	if !called || len(rows) != 1 {
		t.Fatal("missing delivery")
	}
	row := rows[0].(map[string]any)
	if row["state"] != "DELIVERED" || row["notification_id"] != confirmed.String() || row["reason_code"] != nil {
		t.Fatal("late worker replaced a confirmed delivery")
	}
}
