package integration

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/delegation"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func assignmentPayload(assignment, property, manager ids.ID, status string, version int64, ends time.Time) map[string]any {
	return map[string]any{"schema_version": 1, "assignment_id": assignment, "property_id": property, "manager_domain": "property-manager", "manager_ref_id": manager,
		"role_type": "MAINTENANCE_ONLY", "status": status, "previous_status": "", "capabilities": []string{"maintenance.request", "property.view"}, "spend_limit_minor": 5000000,
		"emergency_limit_minor": 1000000, "currency": "NGN", "emergency_rule": "NOTIFY_OWNER", "permission_version": 1, "starts_at": time.Now().UTC().Add(-time.Minute),
		"ends_at": ends, "report_schedule": "MONTHLY", "reason_code": nil, "assignment_version": version, "occurred_at": time.Now().UTC()}
}

func ownerEvent(t *testing.T, typ string, id ids.ID, payload map[string]any) events.Envelope {
	return domaintest.Envelope(t, platform.IndividualOwnerService, typ, "manager_assignment", id, payload)
}

func outboxPayloads(t *testing.T, k *domaintest.Kit, typ string) []map[string]any {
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

func TestOwnerMandateProjectionResponseActivityAndRevocation(t *testing.T) {
	k := domaintest.New(t, platform.PropertyManagerService, migrations.FS, app.New)
	h := delegation.OwnerHandler(k.RT)
	deliver := func(e events.Envelope) error { return k.Deliver(delegation.OwnerConsumer, h, e) }
	mgr, other := k.Account("owner-mgr@pm.test"), k.Account("owner-other@pm.test")
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(90 * 24 * time.Hour)
	created := ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, mgr, "PROPOSED", 1, ends))
	for range 2 { // redelivery of the same event id has one effect
		if err := deliver(created); err != nil {
			t.Fatal(err)
		}
	}
	// Rejected deliveries never project anything.
	forged := created
	forged.EventID, forged.Producer = ids.New(), string(platform.ArtisanService)
	if err := deliver(forged); !events.IsPermanent(err) {
		t.Fatalf("forged producer: %v", err)
	}
	unknown := ownerEvent(t, "manager.assignment.created.v1", ids.New(), assignmentPayload(ids.New(), property, ids.New(), "PROPOSED", 1, ends))
	if err := deliver(unknown); !events.IsPermanent(err) {
		t.Fatalf("unknown manager account: %v", err)
	}
	business := assignmentPayload(ids.New(), property, mgr, "PROPOSED", 1, ends)
	business["manager_domain"] = "business-operations"
	if err := deliver(ownerEvent(t, "manager.assignment.created.v1", ids.New(), business)); err != nil {
		t.Fatalf("business manager assignment is ignored: %v", err)
	}
	bad := assignmentPayload(ids.New(), property, mgr, "BOGUS", 1, ends)
	if err := deliver(ownerEvent(t, "manager.assignment.created.v1", ids.New(), bad)); !events.IsPermanent(err) {
		t.Fatalf("invalid status: %v", err)
	}
	var n int
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM owner_mandates`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("projected %d %v", n, err)
	}
	items := k.Actor(mgr, "GET", "/owner-mandates", "", nil).Items()
	if len(items) != 1 || len(k.Actor(other, "GET", "/owner-mandates", "", nil).Items()) != 0 {
		t.Fatalf("owner mandates %v", items)
	}
	m := items[0].(map[string]any)
	mid := m["id"].(string)
	if m["owner_status"] != "PROPOSED" || m["can_respond"] != true || m["can_record_activity"] != false {
		t.Fatalf("mandate %v", m)
	}
	version := int64(m["version"].(float64))
	act := map[string]any{"activity_type": "INSPECTION_COMPLETED", "summary": "Quarterly inspection", "ref_type": "inspection", "ref_id": ids.New()}
	if r := k.Actor(mgr, "POST", "/owner-mandates/"+mid+"/activities", "act-early", act); r.Status != 409 {
		t.Fatalf("activity before acceptance %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(other, "POST", "/owner-mandates/"+mid+"/accept", "acc-other", map[string]any{"version": version}); r.Status != 404 {
		t.Fatalf("other manager accept %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/owner-mandates/"+mid+"/accept", "acc-stale", map[string]any{"version": version + 5}); r.Status != 409 {
		t.Fatalf("stale version %d %s", r.Status, r.Raw)
	}
	first := k.Actor(mgr, "POST", "/owner-mandates/"+mid+"/accept", "acc-1", map[string]any{"version": version})
	again := k.Actor(mgr, "POST", "/owner-mandates/"+mid+"/accept", "acc-1", map[string]any{"version": version})
	if first.Status != 200 || first.Data()["response"] != "ACCEPT" || string(first.Raw) != string(again.Raw) {
		t.Fatalf("accept %d %s / %s", first.Status, first.Raw, again.Raw)
	}
	if r := k.Actor(mgr, "POST", "/owner-mandates/"+mid+"/decline", "dec-1", map[string]any{"version": version + 1}); r.Status != 409 {
		t.Fatalf("second response %d %s", r.Status, r.Raw)
	}
	resp := outboxPayloads(t, k, "manager.mandate.responded.v1")
	if len(resp) != 1 || resp[0]["assignment_id"] != assignment.String() || resp[0]["manager_ref_id"] != mgr.String() || resp[0]["decision"] != "ACCEPT" {
		t.Fatalf("responded events %v", resp)
	}
	// The owner applies the response and publishes ACTIVE; a late PROPOSED
	// (out of order) changes nothing.
	if err := deliver(ownerEvent(t, "manager.assignment.updated.v1", assignment, assignmentPayload(assignment, property, mgr, "ACTIVE", 3, ends))); err != nil {
		t.Fatal(err)
	}
	if err := deliver(ownerEvent(t, "manager.assignment.updated.v1", assignment, assignmentPayload(assignment, property, mgr, "ACCEPTED", 2, ends))); err != nil {
		t.Fatal(err)
	}
	got := k.Actor(mgr, "GET", "/owner-mandates/"+mid, "", nil).Data()["mandate"].(map[string]any)
	if got["owner_status"] != "ACTIVE" || got["owner_version"].(float64) != 3 || got["can_record_activity"] != true {
		t.Fatalf("after owner activation %v", got)
	}
	if r := k.Actor(mgr, "POST", "/owner-mandates/"+mid+"/activities", "act-bad", map[string]any{"activity_type": "lower", "summary": "x"}); r.Status != 400 {
		t.Fatalf("invalid activity %d", r.Status)
	}
	a1 := k.Actor(mgr, "POST", "/owner-mandates/"+mid+"/activities", "act-1", act)
	a2 := k.Actor(mgr, "POST", "/owner-mandates/"+mid+"/activities", "act-1", act)
	if a1.Status != 201 || string(a1.Raw) != string(a2.Raw) {
		t.Fatalf("activity %d %s / %s", a1.Status, a1.Raw, a2.Raw)
	}
	acts := outboxPayloads(t, k, "manager.activity.recorded.v1")
	if len(acts) != 1 || acts[0]["activity_type"] != "INSPECTION_COMPLETED" || acts[0]["manager_ref_id"] != mgr.String() || acts[0]["ref_type"] != "inspection" {
		t.Fatalf("activity events %v", acts)
	}
	// Owner revocation immediately blocks further activity.
	revoked := assignmentPayload(assignment, property, mgr, "REVOKED", 4, ends)
	revoked["reason_code"] = "OWNER_DECISION"
	if err := deliver(ownerEvent(t, "manager.assignment.revoked.v1", assignment, revoked)); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(mgr, "POST", "/owner-mandates/"+mid+"/activities", "act-2", act); r.Status != 409 {
		t.Fatalf("activity after revocation %d %s", r.Status, r.Raw)
	}
	detail := k.Actor(mgr, "GET", "/owner-mandates/"+mid, "", nil).Data()
	if detail["mandate"].(map[string]any)["owner_status"] != "REVOKED" || len(detail["activities"].([]any)) != 1 {
		t.Fatalf("after revocation %v", detail)
	}
	// A response is final, even by direct SQL.
	if _, err := k.RT.Pool.Exec(t.Context(), `UPDATE owner_mandates SET response='DECLINE' WHERE id=$1`, mid); err == nil {
		t.Fatal("response rewritten by direct SQL")
	}
	// A mandate whose term ended cannot be accepted, whatever the owner status says.
	expired, past := ids.New(), time.Now().UTC().Add(-time.Minute)
	if err := deliver(ownerEvent(t, "manager.assignment.created.v1", expired, assignmentPayload(expired, property, mgr, "PROPOSED", 1, past))); err != nil {
		t.Fatal(err)
	}
	var eid string
	var ev int64
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT id::text,version FROM owner_mandates WHERE owner_assignment_id=$1`, expired).Scan(&eid, &ev); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(mgr, "POST", "/owner-mandates/"+eid+"/decline", "dec-exp", map[string]any{"version": ev}); r.Status != 409 {
		t.Fatalf("respond after term %d %s", r.Status, r.Raw)
	}
}

// TestOwnerMandatesOverRealJetStream runs the worker consumer against an
// embedded JetStream broker: the owner owns its stream (created here as the
// owner worker would), this service's own stream carries the extra
// manager.mandate/manager.activity families without overlapping it, the
// consumer waits for the owner stream, rejects a forged producer, applies a
// duplicate publish once and resumes after a broker restart.
func TestOwnerMandatesOverRealJetStream(t *testing.T) {
	k := domaintest.New(t, platform.PropertyManagerService, migrations.FS, app.New)
	b := k.Broker()
	prefix := k.RT.Cfg.SubjectPrefix
	ctx := t.Context()
	if err := b.Conn.EnsureStream(ctx, k.RT.StreamConfig()); err != nil {
		t.Fatal(err)
	}
	mgr := k.Account("live-mgr@pm.test")
	// Consumer starts before the owner stream exists and retries.
	k.App.Consumers(ctx, b.Conn)
	time.Sleep(500 * time.Millisecond)
	if err := b.Conn.EnsureStream(ctx, jetstream.StreamConfig{Name: jetstream.StreamName(prefix, "owner"),
		Subjects: []string{prefix + ".owner.>", prefix + ".manager.assignment.>", prefix + ".maintenance.request.>", prefix + ".listing.>"}}); err != nil {
		t.Fatalf("owner stream overlaps the property-manager stream: %v", err)
	}
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(30 * 24 * time.Hour)
	created := ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, mgr, "PROPOSED", 1, ends))
	forged := ownerEvent(t, "manager.assignment.updated.v1", assignment, assignmentPayload(assignment, property, mgr, "REVOKED", 9, ends))
	forged.Producer = string(platform.MarketplaceService)
	b.Publish(t, prefix, forged)
	b.Publish(t, prefix, created)
	b.Publish(t, prefix, created)
	count := func(q string, args ...any) int {
		var n int
		if err := k.RT.Pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	testkit.Eventually(t, 30*time.Second, func() bool {
		return count(`SELECT count(*) FROM processed_events WHERE consumer=$1`, delegation.OwnerConsumer) == 1
	}, "owner assignment never consumed")
	if s := k.Actor(mgr, "GET", "/owner-mandates", "", nil).Items()[0].(map[string]any)["owner_status"]; s != "PROPOSED" {
		t.Fatalf("forged producer applied: %v", s)
	}
	// Broker outage: events published after the restart are applied once.
	b.Server.Shutdown()
	time.Sleep(300 * time.Millisecond)
	b.Server.Restart()
	active := ownerEvent(t, "manager.assignment.updated.v1", assignment, assignmentPayload(assignment, property, mgr, "ACTIVE", 2, ends))
	testkit.Eventually(t, 30*time.Second, func() bool {
		_, err := b.Conn.Publish(ctx, events.Subject(prefix, active.EventType), active)
		return err == nil
	}, "publish after restart")
	b.Publish(t, prefix, active)
	testkit.Eventually(t, 60*time.Second, func() bool {
		return count(`SELECT count(*) FROM owner_mandates WHERE owner_status='ACTIVE'`) == 1
	}, "update after broker restart never applied")
	if n := count(`SELECT count(*) FROM processed_events WHERE consumer=$1`, delegation.OwnerConsumer); n != 2 {
		t.Fatalf("processed %d, want 2", n)
	}
	// The manager's response is published on the property-manager stream.
	mid := k.Actor(mgr, "GET", "/owner-mandates", "", nil).Items()[0].(map[string]any)["id"].(string)
	if r := k.Actor(mgr, "POST", "/owner-mandates/"+mid+"/activities", "live-act", map[string]any{"activity_type": "KEYS_COLLECTED", "summary": "Collected keys"}); r.Status != 201 {
		t.Fatalf("activity %d %s", r.Status, r.Raw)
	}
	go func() { _ = k.RT.Relay(ctx, b.Conn) }()
	testkit.Eventually(t, 30*time.Second, func() bool {
		st, err := b.Conn.JetStream().Stream(ctx, jetstream.StreamName(prefix, "property_manager"))
		if err != nil {
			return false
		}
		_, err = st.GetLastMsgForSubject(ctx, prefix+".manager.activity.recorded.v1")
		return err == nil
	}, "manager.activity.recorded.v1 never reached the property-manager stream")
}
