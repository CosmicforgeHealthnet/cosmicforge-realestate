package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestEvidenceIsCheckedWithMedia covers S18-01: every evidence reference is
// checked with media-document-service before PM cites it. Only a READY file
// the acting manager uploaded in the property-manager domain is accepted;
// another party's file, an unknown id and a file still scanning are refused,
// a Media outage refuses rather than accepting unchecked evidence, and an
// offline replay with a bad reference becomes a per-operation receipt, not a
// failed batch.
func TestEvidenceIsCheckedWithMedia(t *testing.T) {
	k, _ := firmKit(t)
	src := newSourceDouble()
	k.Owner.Reply = src.reply
	mgr := k.Account("evidence@pm.test")
	assignment, property := ids.New(), ids.New()
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment,
		assignmentPayload(assignment, property, mgr, "ACTIVE", 1, time.Now().UTC().Add(60*24*time.Hour)))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)
	tk := k.Actor(mgr, "POST", "/field-tasks", "ev-t", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "kind": "GENERAL", "title": "Check the boundary wall", "assignee_id": mgr})
	if tk.Status != 201 {
		t.Fatalf("task %d %s", tk.Status, tk.Raw)
	}
	path := "/field-tasks/" + tk.Data()["id"].(string)
	if r := k.Actor(mgr, "POST", path+"/start", "ev-s", map[string]any{"version": tk.Data()["version"]}); r.Status != 200 {
		t.Fatalf("start %d %s", r.Status, r.Raw)
	}
	evidence := func(key string) domaintest.Response {
		return k.Actor(mgr, "POST", path+"/evidence", key, map[string]any{"media_id": ids.New(), "kind": "PHOTO", "captured_at": time.Now().UTC().Add(-time.Minute)})
	}
	media := func(status string, owner func(domaintest.Call) any, domain string) func(domaintest.Call) (int, any) {
		return func(c domaintest.Call) (int, any) {
			return 200, map[string]any{"media_id": c.Path[len("/internal/v1/media/"):], "owner_domain": domain, "owner_type": "ACCOUNT", "owner_id": owner(c), "status": status}
		}
	}
	self := func(c domaintest.Call) any { return c.Actor }
	someoneElse := func(domaintest.Call) any { return ids.New() }

	cases := []struct {
		name   string
		reply  func(domaintest.Call) (int, any)
		status int
		code   string
	}{
		{"another manager's file", media("READY", someoneElse, "property-manager"), 422, "EVIDENCE_NOT_FOUND"},
		{"the actor's file in another domain", media("READY", self, "individual-owner"), 422, "EVIDENCE_NOT_FOUND"},
		{"a file Media does not show to PM", func(domaintest.Call) (int, any) {
			return 404, map[string]any{"code": "MEDIA_NOT_FOUND", "message": "not found"}
		}, 422, "EVIDENCE_NOT_FOUND"},
		{"a file still scanning", media("SCANNING", self, "property-manager"), 409, "EVIDENCE_NOT_READY"},
		{"a rejected file", media("REJECTED", self, "property-manager"), 409, "EVIDENCE_NOT_READY"},
		{"Media unavailable", func(domaintest.Call) (int, any) { return 503, nil }, 503, ""},
	}
	for i, c := range cases {
		k.Media.Reply = c.reply
		r := evidence("ev-bad-" + string(rune('a'+i)))
		if r.Status != c.status || c.code != "" && errCode(r) != c.code {
			t.Fatalf("%s: %d %s", c.name, r.Status, r.Raw)
		}
	}
	if n := k.scalar(`SELECT count(*) FROM task_evidence`).(int64); n != 0 {
		t.Fatalf("no refused evidence was stored: %d", n)
	}
	calls := k.Media.Calls()
	if last := calls[len(calls)-1]; last.Caller != platform.PropertyManagerService || last.Actor != mgr || last.Method != "GET" {
		t.Fatalf("PM asks Media as itself on behalf of the manager: %+v", last)
	}

	k.Media.Reply = domaintest.MediaOwnedBy(platform.DomainPropertyManager)
	if r := evidence("ev-ok"); r.Status != 201 {
		t.Fatalf("the manager's own READY file: %d %s", r.Status, r.Raw)
	}

	// Offline: the bad reference gets its own receipt; the good one applies.
	bad := ids.New()
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		if c.Path == "/internal/v1/media/"+bad.String() {
			return 200, map[string]any{"media_id": bad, "owner_domain": "property-manager", "owner_id": ids.New(), "status": "READY"}
		}
		return domaintest.MediaOwnedBy(platform.DomainPropertyManager)(c)
	}
	op := func(id string, media ids.ID) map[string]any {
		return map[string]any{"client_op_id": id, "op": "TASK_EVIDENCE", "task_id": tk.Data()["id"], "recorded_at": time.Now().UTC().Add(-10 * time.Second),
			"payload": map[string]any{"media_id": media, "kind": "PHOTO", "captured_at": time.Now().UTC().Add(-20 * time.Second)}}
	}
	r := k.Actor(mgr, "POST", "/offline-sync", "", map[string]any{"device_id": "phone-1", "operations": []map[string]any{op("op-ev-good-1", ids.New()), op("op-ev-bad-01", bad)}})
	if r.Status != 200 {
		t.Fatalf("sync %d %s", r.Status, r.Raw)
	}
	receipts := r.Data()["receipts"].([]any)
	if receipts[0].(map[string]any)["outcome"] != "APPLIED" || receipts[1].(map[string]any)["outcome"] == "APPLIED" {
		t.Fatalf("receipts %v", receipts)
	}
	if n := k.scalar(`SELECT count(*) FROM task_evidence`).(int64); n != 2 {
		t.Fatalf("only checked evidence is stored: %d", n)
	}
}
