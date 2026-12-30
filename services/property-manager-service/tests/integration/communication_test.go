package integration

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestCommunicationContextsFailClosedAndEndWithTheMandate covers S16-01: a
// manager opens a CF Meet context on a live mandate; it stays
// PENDING_EXTERNAL with no join link until CF Meet is activated (fail
// closed); participants are granted once and revoked explicitly; another
// manager cannot see it; when the source revokes the mandate the context
// closes and every participant loses access.
func TestCommunicationContextsFailClosedAndEndWithTheMandate(t *testing.T) {
	k, _ := firmKit(t)
	mgr := k.Account("comms@pm.test")
	assignment, property := ids.New(), ids.New()
	ends := time.Now().UTC().Add(60 * 24 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, mgr, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)

	c := k.Actor(mgr, "POST", "/communication-contexts", "cc-1", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "purpose": "MAINTENANCE", "title": "Leaking roof", "subject_ref": "maintenance:123"})
	if c.Status != 201 || c.Data()["state"] != "PENDING_EXTERNAL" || c.Data()["join_available"] != false || c.Data()["join_reason"] != "CF_MEET_NOT_ACTIVATED" ||
		len(c.Data()["participants"].([]any)) != 1 {
		t.Fatalf("context %d %s", c.Status, c.Raw)
	}
	cid := c.Data()["id"].(string)
	owner := ids.New()
	grant := map[string]any{"participant_domain": "individual-owner", "participant_ref": owner, "role": "OWNER"}
	if r := k.Actor(mgr, "POST", "/communication-contexts/"+cid+"/participants", "cp-invalid-pair", map[string]any{"participant_domain": "artisan", "participant_ref": ids.New(), "role": "OWNER"}); r.Status != 400 {
		t.Fatalf("mismatched participant role %s", r.Raw)
	}
	g := k.Actor(mgr, "POST", "/communication-contexts/"+cid+"/participants", "cp-1", grant)
	if g.Status != 201 {
		t.Fatalf("grant %d %s", g.Status, g.Raw)
	}
	if r := k.Actor(mgr, "POST", "/communication-contexts/"+cid+"/participants", "cp-2", grant); r.Status != 409 || errCode(r) != "ALREADY_PARTICIPANT" {
		t.Fatalf("duplicate grant %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/communication-contexts/"+cid+"/participants", "cp-3", map[string]any{"participant_domain": "somewhere", "participant_ref": ids.New(), "role": "OWNER"}); r.Status != 400 {
		t.Fatalf("unknown domain %d", r.Status)
	}
	if r := k.Actor(k.Account("other@pm.test"), "GET", "/communication-contexts/"+cid, "", nil); r.Status != 404 {
		t.Fatalf("another manager read the context: %d", r.Status)
	}
	var ownerParticipant string
	for _, p := range g.Data()["participants"].([]any) {
		if pm := p.(map[string]any); pm["participant_ref"] == owner.String() {
			ownerParticipant = pm["id"].(string)
		}
	}
	if r := k.Actor(mgr, "POST", "/communication-contexts/"+cid+"/participants/"+ownerParticipant+"/revoke", "cr-1", map[string]any{"reason": "Owner asked to leave"}); r.Status != 200 {
		t.Fatalf("revoke %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/communication-contexts/"+cid+"/participants/"+ownerParticipant+"/revoke", "cr-2", map[string]any{}); r.Status != 404 {
		t.Fatalf("revoke twice %d", r.Status)
	}
	k.Actor(mgr, "POST", "/communication-contexts/"+cid+"/participants", "cp-4", grant)
	if l := k.Actor(mgr, "GET", "/communication-contexts?mandate_source=OWNER&mandate_id="+mandate, "", nil).Items(); len(l) != 1 {
		t.Fatalf("list %v", l)
	}

	path := "/communication-contexts?mandate_source=OWNER&mandate_id=" + mandate
	if r := k.Actor(mgr, "GET", "/communication-contexts?mandate_source=BUSINESS&mandate_id="+mandate, "", nil); r.Status != 404 {
		t.Fatalf("cross source %d", r.Status)
	}
	for _, invalid := range []string{"&cursor=broken", "&limit=0", "&limit=201", "&limit=2&limit=3"} {
		if r := k.Actor(mgr, "GET", path+invalid, "", nil); r.Status != 400 {
			t.Fatalf("invalid %s %d", invalid, r.Status)
		}
	}
	refs := make([]string, 200)
	for i := range refs {
		refs[i] = ids.New().String()
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `INSERT INTO communication_contexts (id,mandate_source,mandate_id,property_id,purpose,title,created_by)
 SELECT ref::uuid,'OWNER',$1,$2,'GENERAL','Site visit',$3 FROM unnest($4::text[]) ref`, mandate, property, mgr, refs); err != nil {
		t.Fatal(err)
	}
	first := k.Actor(mgr, "GET", path, "", nil)
	if len(first.Items()) != 200 || first.Data()["next_cursor"] == nil {
		t.Fatal("missing continuation")
	}
	seen := map[string]bool{}
	for _, v := range first.Items() {
		seen[v.(map[string]any)["id"].(string)] = true
	}
	last := k.Actor(mgr, "GET", path+"&cursor="+url.QueryEscape(first.Data()["next_cursor"].(string)), "", nil)
	if len(seen) != 200 || seen[cid] || len(last.Items()) != 1 || last.Data()["next_cursor"] != nil {
		t.Fatal("missing or repeated rows")
	}
	item := last.Items()[0].(map[string]any)
	if item["id"] != cid || len(item["participants"].([]any)) != 3 {
		t.Fatal("missing participants")
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET updated_at=now()-interval '5 days',last_verified_at=null WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{path, "/communication-contexts/" + cid} {
		if r := k.Actor(mgr, "GET", route, "", nil); r.Status != 409 || errCode(r) != "MANDATE_STALE" {
			t.Fatalf("stale read %d", r.Status)
		}
	}
	if r := k.Actor(mgr, "POST", "/communication-contexts/"+cid+"/participants", "stale-grant", grant); r.Status != 409 || errCode(r) != "MANDATE_STALE" {
		t.Fatalf("stale grant %d", r.Status)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE owner_mandates SET updated_at=now() WHERE id=$1`, mandate); err != nil {
		t.Fatal(err)
	}

	// The source revokes the mandate: the context closes and access ends.
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.revoked.v1", assignment, assignmentPayload(assignment, property, mgr, "REVOKED", 2, ends))); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(mgr, "GET", path, "", nil); r.Status != 403 {
		t.Fatalf("revoked list %d", r.Status)
	}
	if r := k.Actor(mgr, "GET", "/communication-contexts/"+cid, "", nil); r.Status != 404 {
		t.Fatalf("revoked detail %d", r.Status)
	}
	if s := k.scalar(`SELECT state FROM communication_contexts WHERE id=$1`, cid); s != "CLOSED" {
		t.Fatalf("context after revocation %v", s)
	}
	if n := k.scalar(`SELECT count(*) FROM context_participants WHERE context_id=$1 AND revoked_at IS NULL`, cid).(int64); n != 0 {
		t.Fatalf("participants still active after revocation: %d", n)
	}
	if r := k.Actor(mgr, "POST", "/communication-contexts", "cc-2", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate, "purpose": "GENERAL", "title": "After revocation"}); r.Status != 403 {
		t.Fatalf("a context on a revoked mandate: %d %s", r.Status, r.Raw)
	}
}
