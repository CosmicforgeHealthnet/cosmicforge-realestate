package integration

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func exerciseWorkforceExpiry(t *testing.T, k *domaintest.Kit, job, workspace string, owner, other ids.ID, shifts []ids.ID) {
	t.Helper()
	ctx := t.Context()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	verify := func(query string, args ...any) {
		t.Helper()
		var ok bool
		if e := k.RT.Pool.QueryRow(ctx, query, args...).Scan(&ok); e != nil || !ok {
			t.Fatal("workforce alert invariant", e)
		}
	}
	sweep := func() {
		t.Helper()
		for range 2 {
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
		}
	}
	// Fast forward the isolated first shift to the last hour. Its next
	// occurrence must keep the original schedule and crew.
	exec(`UPDATE artisan_service_slots SET starts_at=now()-interval '3 hours 30 minutes',ends_at=now()+interval '30 minutes'
 WHERE id=(SELECT slot_id FROM artisan_service_bookings WHERE id=$1)`, job)
	exec(`UPDATE artisan_worker_shifts SET starts_at=now()-interval '4 hours',ends_at=now()+interval '45 minutes'
 WHERE id=ANY($1::uuid[])`, shifts)
	exec(`UPDATE artisan_worker_shifts SET eligible_until=now()+interval '3 days' WHERE id=$1`, shifts[0])
	sweep()
	verify(`SELECT count(*)=3 AND count(*) FILTER(WHERE kind='SHIFT_ENDING')=2
 AND count(*) FILTER(WHERE kind='QUALIFICATION_EXPIRING')=1 AND bool_and(n.recipient_id=$1 AND n.state='PENDING')
 FROM artisan_workforce_alerts wa JOIN provider_activity_notices n USING(event_id)`, owner)
	path := "/artisan/workforce/alerts?workspace_id=" + workspace
	if r := k.Actor(other, "GET", path, "", nil); r.Status != 404 {
		t.Fatalf("cross-workspace risk read %d %s", r.Status, r.Raw)
	}
	// A signed adverse signal makes one impending-shift reminder stale.
	exec(`INSERT INTO provider_evidence_signals(source_kind,source_id,event_id,status,precedence,observed_at)
 SELECT 'verification',q.trade_case,$1,'REJECTED',3,now() FROM artisan_worker_checks q
 JOIN artisan_worker_shifts sh ON sh.qualification_id=q.id WHERE sh.id=$2`, ids.New(), shifts[1])
	sweep()
	r := k.Actor(owner, "GET", path, "", nil)
	if r.Status != 200 || len(r.Items()) != 3 || !strings.Contains(string(r.Raw), "QUALIFICATION_LOST") || strings.Contains(string(r.Raw), "trade_case") || strings.Contains(string(r.Raw), "identity_media") {
		t.Fatalf("stale or private risk data %s", r.Raw)
	}
	verify(`SELECT count(*)=4 AND bool_and(ev.event_type='artisan.workforce_alert.changed.v1' AND
 ev.payload=jsonb_build_object('id',wa.id,'kind',wa.kind)) FROM artisan_workforce_alerts wa JOIN outbox_events ev USING(event_id)`)
	verify(`SELECT count(*)=1 FROM outbox_events WHERE aggregate_id=$1 AND event_type='artisan.crew.changed.v1' AND payload->>'action'='REPLACED'`, job)
	exec(`UPDATE provider_activity_notices n SET next_attempt=now()+interval '1 hour' WHERE state='PENDING' AND NOT EXISTS(
 SELECT FROM artisan_workforce_alerts wa JOIN artisan_crew_assignments ca ON ca.id=wa.assignment_id
 WHERE wa.event_id=n.event_id AND wa.kind='SHIFT_ENDING' AND ca.shift_id=$1)`, shifts[1])
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("stale reminder reached transport", r.URL.Path)
		w.WriteHeader(403)
	}))
	defer blocked.Close()
	t.Setenv("NOTIFICATION_SERVICE_URL", blocked.URL)
	k.RT.Cfg.Loader = config.New()
	if err := usecases.New(k.RT).Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	verify(`SELECT count(*)=1 FROM provider_activity_notices n JOIN artisan_workforce_alerts wa USING(event_id)
 WHERE wa.kind='SHIFT_ENDING' AND n.state='INACTIVE' AND n.notification_id IS NULL`)
}
