package e2e

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// This option is consumed only by the owner test harness, never by a service.
const pmCanonicalFixture = "CF_E2E_PM_CANONICAL_OWNER"

// TestPMJ22EventResilienceAndWorkerRestartRealProcess certifies J22 for the
// Owner -> property-manager event path with real processes and one JetStream
// broker: a duplicate redelivery of the owner's assignment event has one
// effect; a forged producer and a stale (older version) event never change
// the mandate; poison bytes on the subject do not block the consumer; a
// revocation published while the PM worker is restarting is applied after
// it comes back (durable consumer, exactly-once effect). A manager command
// sent while the owner API is down is recorded as unknown and read back and
// settled once after recovery; an owner change committed while the broker is
// down reaches PM after the broker returns.
func TestPMJ22EventResilienceAndWorkerRestartRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, map[string]string{pmCanonicalFixture: "1"}, true, true)
	m := p.managedListing(t, "j22", []string{"property.view", "maintenance.request"})
	ctx := context.Background()
	const consumer = "property-manager-service-owner-mandates"
	pmCount := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := p.pmDB.Pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	ownerStatus := func() string {
		var s string
		if err := p.pmDB.Pool.QueryRow(ctx, `SELECT owner_status FROM owner_mandates WHERE id=$1`, m.mandateID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	nc, err := nats.Connect(p.nats.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, _ := jetstream.New(nc)
	last := func(subject string) map[string]any {
		st, err := js.Stream(ctx, "REALESTATE_OWNER")
		if err != nil {
			t.Fatal(err)
		}
		msg, err := st.GetLastMsgForSubject(ctx, subject)
		if err != nil {
			t.Fatalf("%s: %v", subject, err)
		}
		var env map[string]any
		if err := json.Unmarshal(msg.Data, &env); err != nil {
			t.Fatal(err)
		}
		return env
	}
	publish := func(subject string, v any) {
		raw, ok := v.([]byte)
		if !ok {
			raw, _ = json.Marshal(v)
		}
		if err := nc.Publish(subject, raw); err != nil {
			t.Fatal(err)
		}
		_ = nc.Flush()
	}
	clone := func(env map[string]any) (map[string]any, map[string]any) {
		c, pl := map[string]any{}, map[string]any{}
		for k, v := range env {
			c[k] = v
		}
		for k, v := range env["payload"].(map[string]any) {
			pl[k] = v
		}
		c["event_id"], c["payload"] = ids.New().String(), pl
		return c, pl
	}

	subject := "realestate.manager.assignment.created.v1"
	created := last(subject)
	eventID := created["event_id"].(string)
	if n := pmCount(`SELECT count(*) FROM processed_events WHERE consumer=$1 AND event_id=$2`, consumer, eventID); n != 1 {
		t.Fatalf("the original event processed %d times", n)
	}
	before := pmCount(`SELECT version FROM owner_mandates WHERE id=$1`, m.mandateID)

	// Duplicate redelivery, forged producer, stale version and poison bytes.
	publish(subject, created)
	forged, fp := clone(created)
	forged["producer"], fp["status"] = string(platform.MarketplaceService), "REVOKED"
	publish("realestate.manager.assignment.revoked.v1", forged)
	stale, sp := clone(created)
	sp["status"], sp["assignment_version"] = "SUSPENDED", 0
	publish("realestate.manager.assignment.updated.v1", stale)
	publish("realestate.manager.assignment.updated.v1", []byte("{not json"))
	time.Sleep(5 * time.Second)
	if n := pmCount(`SELECT count(*) FROM processed_events WHERE consumer=$1 AND event_id=$2`, consumer, eventID); n != 1 {
		t.Fatalf("the duplicate had another effect: processed %d times", n)
	}
	if n := pmCount(`SELECT count(*) FROM processed_events WHERE event_id=$1`, forged["event_id"]); n != 0 {
		t.Fatal("a forged producer's event was applied")
	}
	if s := ownerStatus(); s != "ACTIVE" {
		t.Fatalf("forged or stale events changed the mandate: %s", s)
	}
	if v := pmCount(`SELECT version FROM owner_mandates WHERE id=$1`, m.mandateID); v != before {
		t.Fatalf("the mandate version moved from %d to %d", before, v)
	}

	// Source outage: the owner API is down when the manager commands; PM
	// records an unknown outcome (never a guessed one) and, once the owner is
	// back, reads it back by command id and settles it exactly once.
	ownerAPI := string(processService(platform.IndividualOwnerService)) + " api"
	p.killProcess(ownerAPI)
	pending := p.pmCommand(t, m, "MAINTENANCE_CREATE", map[string]any{"title": "Leaking kitchen tap", "description": "Reported during the owner outage", "category": "PLUMBING", "priority": "LOW"}, "")
	if pending["state"] != "UNKNOWN_PENDING_READBACK" || pending["reason_code"] != "SOURCE_UNAVAILABLE" {
		t.Fatalf("a command during the source outage: %v", pending)
	}
	p.restartProcess(ownerAPI, p.workerAddr(ownerAPI))
	cmdState := func() string {
		var s string
		if err := p.pmDB.Pool.QueryRow(ctx, `SELECT state FROM delegated_commands WHERE id=$1`, pending["id"]).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	testkit.Eventually(t, 90*time.Second, func() bool { return cmdState() == "COMMITTED" }, "the command was not read back after the source recovered")
	if n := pmCount(`SELECT count(*) FROM delegated_commands WHERE id=$1 AND result IS NOT NULL`, pending["id"]); n != 1 {
		t.Fatal("the committed command carries the source result")
	}
	var maint int
	if err := p.ownerDB.Pool.QueryRow(ctx, `SELECT count(*) FROM maintenance_requests WHERE title='Leaking kitchen tap'`).Scan(&maint); err != nil {
		t.Fatal(err)
	}
	if maint != 1 {
		t.Fatalf("the owner applied the command %d times", maint)
	}

	// Broker outage: the owner keeps committing (transactional outbox) while
	// JetStream is down; PM applies the change once the broker returns.
	p.nats.Shutdown()
	dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-assignments/"+m.assignmentID+"/suspend", map[string]any{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
	time.Sleep(3 * time.Second)
	if s := ownerStatus(); s != "ACTIVE" {
		t.Fatalf("PM changed without a broker: %s", s)
	}
	p.nats.Restart()
	testkit.Eventually(t, 90*time.Second, func() bool { return ownerStatus() == "SUSPENDED" }, "the suspension was not delivered after the broker recovered")
	dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-assignments/"+m.assignmentID+"/resume", map[string]any{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
	testkit.Eventually(t, 60*time.Second, func() bool { return ownerStatus() == "ACTIVE" }, "the resumption was not delivered")

	// The owner revokes while the PM worker restarts; the durable consumer catches up.
	worker := "property-manager-service worker"
	dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-assignments/"+m.assignmentID+"/revoke", map[string]any{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
	p.restartProcess(worker, p.workerAddr(worker))
	testkit.Eventually(t, 60*time.Second, func() bool { return ownerStatus() == "REVOKED" }, "the revocation was lost across the worker restart")
	if n := pmCount(`SELECT count(*) FROM processed_events WHERE consumer=$1 AND event_type='manager.assignment.revoked.v1'`, consumer); n != 1 {
		t.Fatalf("the revocation processed %d times", n)
	}
	// After the restart, the consumer still works and PM refuses locally.
	if r := p.pmCommand(t, m, "MAINTENANCE_CREATE", map[string]any{"title": "After revocation", "description": "x", "category": "PLUMBING", "priority": "LOW"}, ""); r["local_denial"] != true {
		t.Fatalf("a revoked mandate acted: %v", r)
	}
	// An expiration also emits manager.assignment.revoked.v1. Keep the
	// original single-revocation assertion above independent of this case.
	p.expireAcceptedCommand(t, m)
}
