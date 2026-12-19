package integration

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func maintenancePayload(request, property ids.ID, status string, version int64, job, provider *ids.ID) map[string]any {
	return map[string]any{"schema_version": 1, "request_id": request, "property_id": property, "unit_id": nil, "category": "PLUMBING", "priority": "HIGH",
		"title": "Leaking kitchen pipe", "description": "Water under the sink", "status": status, "sourcing": "PLATFORM", "city": "Lagos", "state_region": "Lagos",
		"country_code": "NG", "job_id": job, "selected_quote_id": nil, "provider_ref": provider, "warranty_of_request_id": nil, "request_version": version,
		"occurred_at": time.Now().UTC()}
}

func ownerMaintenance(t *testing.T, typ string, id ids.ID, p map[string]any) events.Envelope {
	return domaintest.Envelope(t, platform.IndividualOwnerService, typ, "maintenance_request", id, p)
}

func outbox(t *testing.T, k *domaintest.Kit, typ string) []map[string]any {
	t.Helper()
	rows, err := k.RT.Pool.Query(t.Context(), `SELECT payload FROM outbox_events WHERE event_type=$1 ORDER BY occurred_at,event_id`, typ)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		_ = json.Unmarshal(raw, &m)
		out = append(out, m)
	}
	return out
}

func TestOwnerWorkOpenQuotingAssignmentAndJobEvents(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	h := usecases.OwnerHandler(k.RT)
	deliver := func(e events.Envelope) error { return k.Deliver(usecases.OwnerConsumer, h, e) }
	ade, bola := k.Account("ade@owner-work.test"), k.Account("bola@owner-work.test")
	request, property := ids.New(), ids.New()
	created := ownerMaintenance(t, "maintenance.request.created.v1", request, maintenancePayload(request, property, "QUOTING", 3, nil, nil))
	for range 2 {
		if err := deliver(created); err != nil {
			t.Fatal(err)
		}
	}
	forged := created
	forged.EventID, forged.Producer = ids.New(), string(platform.BusinessOperationsService)
	if err := deliver(forged); !events.IsPermanent(err) {
		t.Fatalf("forged producer: %v", err)
	}
	if err := deliver(ownerMaintenance(t, "maintenance.request.created.v1", ids.New(), map[string]any{"request_id": ids.New()})); !events.IsPermanent(err) {
		t.Fatalf("invalid payload: %v", err)
	}
	// Open to every artisan.
	for _, a := range []ids.ID{ade, bola} {
		items := k.Actor(a, "GET", "/owner-work-requests", "", nil).Items()
		if len(items) != 1 || items[0].(map[string]any)["accepting_quotes"] != true {
			t.Fatalf("open request for %s: %v", a, items)
		}
	}
	wid := k.Actor(ade, "GET", "/owner-work-requests", "", nil).Items()[0].(map[string]any)["id"].(string)
	quote := map[string]any{"scope": "Replace trap and seal", "amount_minor": 1500000, "currency": "NGN", "warranty_days": 90, "valid_until": time.Now().UTC().Add(72 * time.Hour)}
	if r := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/quotes", "q-bad", map[string]any{"scope": "x", "amount_minor": 0, "currency": "NGN"}); r.Status != 400 {
		t.Fatalf("invalid quote %d", r.Status)
	}
	q1 := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/quotes", "q-ade", quote)
	q2 := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/quotes", "q-ade", quote)
	if q1.Status != 201 || string(q1.Raw) != string(q2.Raw) {
		t.Fatalf("quote %d %s / %s", q1.Status, q1.Raw, q2.Raw)
	}
	if r := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/quotes", "q-ade-2", quote); r.Status != 409 {
		t.Fatalf("second quote %d", r.Status)
	}
	if r := k.Actor(bola, "POST", "/owner-work-requests/"+wid+"/quotes", "q-bola", quote); r.Status != 201 {
		t.Fatalf("bola quote %d %s", r.Status, r.Raw)
	}
	qs := outbox(t, k, "artisan.quote.submitted.v1")
	if len(qs) != 2 || qs[0]["request_id"] != request.String() || qs[0]["provider_ref"] != ade.String() || qs[0]["external_quote_ref"] != q1.Data()["id"] ||
		qs[0]["provider_display_name"] != "Test ade" || qs[0]["currency"] != "NGN" || qs[0]["warranty_days"].(float64) != 90 {
		t.Fatalf("quote events %v", qs)
	}
	if r := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/job-events", "j-early", map[string]any{"event_type": "ATTENDED"}); r.Status != 403 {
		t.Fatalf("job event before assignment %d", r.Status)
	}
	// The owner assigns the job to Ade; a stale update arriving later changes nothing.
	job := ids.New()
	if err := deliver(ownerMaintenance(t, "maintenance.request.updated.v1", request, maintenancePayload(request, property, "ASSIGNED", 6, &job, &ade))); err != nil {
		t.Fatal(err)
	}
	if err := deliver(ownerMaintenance(t, "maintenance.request.updated.v1", request, maintenancePayload(request, property, "APPROVAL_PENDING", 4, nil, nil))); err != nil {
		t.Fatal(err)
	}
	mine := k.Actor(ade, "GET", "/owner-work-requests/"+wid, "", nil).Data()["work_request"].(map[string]any)
	theirs := k.Actor(bola, "GET", "/owner-work-requests/"+wid, "", nil).Data()["work_request"].(map[string]any)
	if mine["status"] != "ASSIGNED" || mine["assigned_to_me"] != true || mine["job_id"] != job.String() || theirs["assigned_elsewhere"] != true || theirs["job_id"] != nil {
		t.Fatalf("assignment views %v / %v", mine, theirs)
	}
	if r := k.Actor(bola, "POST", "/owner-work-requests/"+wid+"/job-events", "j-bola", map[string]any{"event_type": "ATTENDED"}); r.Status != 403 {
		t.Fatalf("other artisan job event %d", r.Status)
	}
	if r := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/job-events", "j-done", map[string]any{"event_type": "COMPLETION_SUBMITTED"}); r.Status != 412 {
		t.Fatalf("completion without evidence %d", r.Status)
	}
	if r := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/job-events", "j-inv", map[string]any{"event_type": "INVOICE"}); r.Status != 400 {
		t.Fatalf("invoice without amount %d", r.Status)
	}
	e1 := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/job-events", "j-1", map[string]any{"event_type": "ATTENDED", "note": "On site"})
	e2 := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/job-events", "j-2", map[string]any{"event_type": "PROGRESS"})
	if e1.Status != 201 || e2.Status != 201 || e1.Data()["event_id"] == e2.Data()["event_id"] {
		t.Fatalf("job events %d %s / %d %s", e1.Status, e1.Raw, e2.Status, e2.Raw)
	}
	js := outbox(t, k, "artisan.job.event_recorded.v1")
	if len(js) != 2 || js[0]["job_id"] != job.String() || js[0]["provider_ref"] != ade.String() || js[0]["event_type"] != "ATTENDED" || js[0]["event_id"] != e1.Data()["event_id"] || js[0]["note"] != "On site" {
		t.Fatalf("job event payloads %v", js)
	}
	// Completion photos: only the artisan's own scanned files, each shared
	// with individual-owner-service at Media so the owner can check it.
	foreign := ids.New()
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		if c.Method == "GET" && strings.HasSuffix(c.Path, "/"+foreign.String()) {
			return 200, map[string]any{"media_id": foreign, "owner_domain": "artisan", "owner_id": ids.New(), "status": "READY", "access_classification": "PRIVATE"}
		}
		return domaintest.MediaOwnedBy(platform.DomainArtisan)(c)
	}
	if r := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/job-events", "j-foreign", map[string]any{"event_type": "COMPLETION_SUBMITTED", "evidence_media_ids": []ids.ID{foreign}}); r.Status != 422 {
		t.Fatalf("another artisan's photo cited: %d %s", r.Status, r.Raw)
	}
	photo := ids.New()
	if r := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/job-events", "j-photo", map[string]any{"event_type": "COMPLETION_SUBMITTED", "evidence_media_ids": []ids.ID{photo}}); r.Status != 201 {
		t.Fatalf("completion with the artisan's photo: %d %s", r.Status, r.Raw)
	}
	shared := false
	for _, c := range k.Media.Calls() {
		if c.Method == "PUT" && c.Path == "/internal/v1/media/"+photo.String()+"/access-policy" {
			grants, _ := c.Body["grants"].([]any)
			shared = len(grants) == 1 && grants[0].(map[string]any)["service"] == "individual-owner-service"
		}
		if c.Method == "PUT" && strings.Contains(c.Path, foreign.String()) {
			t.Fatal("a refused photo was shared")
		}
	}
	if !shared {
		t.Fatalf("the photo was not shared with the owner service: %+v", k.Media.Calls())
	}
	// The owner cancels: no more job events.
	if err := deliver(ownerMaintenance(t, "maintenance.request.updated.v1", request, maintenancePayload(request, property, "CANCELLED", 8, &job, &ade))); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(ade, "POST", "/owner-work-requests/"+wid+"/job-events", "j-3", map[string]any{"event_type": "PROGRESS"}); r.Status != 409 {
		t.Fatalf("job event after cancellation %d %s", r.Status, r.Raw)
	}
	// A request assigned to someone else is never offered to quote.
	other := ids.New()
	if err := deliver(ownerMaintenance(t, "maintenance.request.created.v1", other, maintenancePayload(other, property, "QUOTING", 2, nil, &bola))); err != nil {
		t.Fatal(err)
	}
	if n := len(k.Actor(ade, "GET", "/owner-work-requests?status=QUOTING", "", nil).Items()); n != 0 {
		t.Fatalf("warranty claim routed to bola visible to ade: %d", n)
	}
}

func TestOwnerWorkOverRealJetStream(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New)
	b := k.Broker()
	prefix, ctx := k.RT.Cfg.SubjectPrefix, t.Context()
	if err := b.Conn.EnsureStream(ctx, k.RT.StreamConfig()); err != nil {
		t.Fatal(err)
	}
	if err := b.Conn.EnsureStream(ctx, jetstream.StreamConfig{Name: jetstream.StreamName(prefix, "owner"), Subjects: []string{prefix + ".owner.>", prefix + ".maintenance.request.>"}}); err != nil {
		t.Fatal(err)
	}
	k.App.Consumers(ctx, b.Conn)
	request := ids.New()
	e := ownerMaintenance(t, "maintenance.request.created.v1", request, maintenancePayload(request, ids.New(), "QUOTING", 3, nil, nil))
	b.Publish(t, prefix, e)
	b.Publish(t, prefix, e)
	testkit.Eventually(t, 30*time.Second, func() bool {
		var n int
		_ = k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM owner_work_requests WHERE owner_request_id=$1`, request).Scan(&n)
		return n == 1
	}, "owner maintenance request never projected")
	var n int
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM processed_events WHERE consumer=$1`, usecases.OwnerConsumer).Scan(&n); err != nil || n != 1 {
		t.Fatalf("processed %d %v", n, err)
	}
}
