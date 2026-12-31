package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/appointments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type scopedProperty struct {
	id    ids.ID
	units []ids.ID
}

func (p scopedProperty) item() map[string]any {
	return map[string]any{"property_id": p.id, "property_category": "RESIDENTIAL", "region_code": "NG-LA", "unit_ids": p.units}
}

func scopeOf(ps ...scopedProperty) []map[string]any {
	out := []map[string]any{}
	for _, p := range ps {
		out = append(out, p.item())
	}
	return out
}

// activeAgreement runs quote → appointment → acceptance → both signatures →
// source bindings for the properties and returns the agreement, appointment
// and the source assignment per property.
func activeAgreement(t *testing.T, k *kit, mgr, owner ids.ID, profile, book, tag string, ps ...scopedProperty) (string, string, map[ids.ID]ids.ID) {
	t.Helper()
	q := ownerCall(k, owner, "POST", "/manager-quotes", "q-"+tag, map[string]any{"profile_id": profile, "price_book_id": book,
		"billing_start": time.Now().UTC().Format("2006-01-02"), "term_months": 12, "scope": scopeOf(ps...)})
	if q.Status != 201 {
		t.Fatalf("quote %d %s", q.Status, q.Raw)
	}
	ap := ownerCall(k, owner, "POST", "/manager-appointments", "ap-"+tag, map[string]any{"quote_id": q.Data()["id"]})
	if ap.Status != 201 {
		t.Fatalf("appointment %d %s", ap.Status, ap.Raw)
	}
	apID := ap.Data()["id"].(string)
	acc := k.Actor(mgr, "POST", "/appointment-requests/"+apID+"/accept", "acc-"+tag, map[string]any{"version": ap.Data()["version"]})
	if acc.Status != 200 {
		t.Fatalf("accept %d %s", acc.Status, acc.Raw)
	}
	agID := acc.Data()["agreement_id"].(string)
	digest := k.Actor(mgr, "GET", "/agreements/"+agID, "", nil).Data()["digest"]
	k.Actor(mgr, "POST", "/agreements/"+agID+"/accept", "ma-"+tag, map[string]any{"digest": digest})
	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/accept", "oa-"+tag, map[string]any{"digest": digest}); r.Status != 200 {
		t.Fatalf("owner accepts %d %s", r.Status, r.Raw)
	}
	assignments := map[ids.ID]ids.ID{}
	for i, p := range ps {
		assignments[p.id] = ids.New()
		r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/bindings", "b-"+tag+string(rune('a'+i)), map[string]any{"source_assignment_id": assignments[p.id], "property_id": p.id, "permission_version": 1, "status": "ACTIVE"})
		if r.Status != 201 {
			t.Fatalf("bind %d %s", r.Status, r.Raw)
		}
	}
	if s := k.scalar(`SELECT state FROM management_agreements WHERE id=$1`, agID); s != "ACTIVE" {
		t.Fatalf("agreement %v", s)
	}
	return agID, apID, assignments
}

func unitsInUse(t *testing.T, k *kit, mgr ids.ID) float64 {
	t.Helper()
	return k.Actor(mgr, "GET", "/capacity-rules", "", nil).Items()[0].(map[string]any)["units_in_use"].(float64)
}

// TestAgreementAmendmentsJ06 covers the PM side of J06: adding a property
// re-prices on an amendment quote with disclosed proration; both parties
// accept the exact version; extra capacity is held; the version becomes
// current only after the source binds the new property; a manager-proposed
// removal becomes effective only once the source has ended the removed
// assignment; then a manager's notice of termination ends the agreement at
// the end of the notice period and opens the handover.
func TestAgreementAmendmentsJ06(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, book, _ := publishedManager(t, k, fake, "amend@pm.test")
	owner := ids.New()
	p1, p2, p3 := scopedProperty{ids.New(), units(4)}, scopedProperty{ids.New(), units(2)}, scopedProperty{ids.New(), units(3)}
	agID, apID, assignments := activeAgreement(t, k, mgr, owner, profile, book, "j06", p1, p2)
	if n := unitsInUse(t, k, mgr); n != 6 {
		t.Fatalf("capacity %v", n)
	}
	today := time.Now().UTC().Format("2006-01-02")
	amend := func(key string, body map[string]any) domaintest.Response {
		base := map[string]any{"term_months": 12, "effective_on": today, "reason": "Adding the annex flats"}
		for kk, v := range body {
			base[kk] = v
		}
		return ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/amendments", key, base)
	}
	if r := amend("am-same", map[string]any{"scope": scopeOf(p1, p2)}); r.Status != 422 || errCode(r) != "NO_CHANGE" {
		t.Fatalf("no change: %d %s", r.Status, r.Raw)
	}
	if r := amend("am-past", map[string]any{"scope": scopeOf(p1, p2, p3), "effective_on": "2020-01-01"}); r.Status != 400 {
		t.Fatalf("effective date in the past: %d %s", r.Status, r.Raw)
	}
	if r := ownerCall(k, ids.New(), "POST", "/manager-agreements/"+agID+"/amendments", "am-x", map[string]any{"scope": scopeOf(p1, p2, p3), "term_months": 12, "effective_on": today, "reason": "Not mine"}); r.Status != 404 {
		t.Fatalf("another owner amends: %d", r.Status)
	}
	base := k.Actor(mgr, "GET", "/agreements/"+agID, "", nil).Data()
	am := amend("am-1", map[string]any{"scope": scopeOf(p1, p2, p3)})
	if am.Status != 201 {
		t.Fatalf("amendment %d %s", am.Status, am.Raw)
	}
	x := am.Data()
	pr := x["proration"].(map[string]any)
	if x["state"] != "QUOTED" || x["requested_by_party"] != "OWNER" || x["changes"].([]any)[0] != "SCOPE" || x["added_property_ids"].([]any)[0] != p3.id.String() ||
		x["quote"].(map[string]any)["unit_count"].(float64) != 9 || pr["adjustment_minor"].(float64) != pr["charge_minor"].(float64)-pr["credit_minor"].(float64) {
		t.Fatalf("amendment %v", x)
	}
	if pr["incoming"].(map[string]any)["total_minor"].(float64) <= pr["outgoing"].(map[string]any)["total_minor"].(float64) {
		t.Fatalf("more units cost more: %v", pr)
	}
	amID, digest := x["id"].(string), x["digest"].(string)
	if digest == base["digest"] {
		t.Fatal("the proposed version has its own digest")
	}
	if r := k.Actor(mgr, "GET", "/agreements/"+agID, "", nil).Data(); r["open_amendment_id"] != amID || r["digest"] != base["digest"] {
		t.Fatalf("the agreement keeps its version until effective: %v", r["digest"])
	}
	if r := amend("am-2", map[string]any{"scope": scopeOf(p1, p3)}); r.Status != 409 || errCode(r) != "AMENDMENT_IN_PROGRESS" {
		t.Fatalf("one amendment at a time: %d %s", r.Status, r.Raw)
	}
	a3 := ids.New()
	bind3 := func(key string) domaintest.Response {
		return ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/bindings", key, map[string]any{"source_assignment_id": a3, "property_id": p3.id, "permission_version": 1, "status": "ACTIVE"})
	}
	if r := bind3("b3-early"); r.Status != 422 {
		t.Fatalf("the added property is bound only after both parties accept: %d", r.Status)
	}
	path := "/agreements/" + agID + "/amendments/" + amID
	if r := ownerCall(k, owner, "POST", "/manager-agreements"+path[len("/agreements"):]+"/accept", "oaa-bad", map[string]any{"digest": base["digest"]}); r.Status != 409 {
		t.Fatalf("accepting the old version: %d", r.Status)
	}
	if r := ownerCall(k, owner, "POST", "/manager-agreements"+path[len("/agreements"):]+"/accept", "oaa-1", map[string]any{"digest": digest}); r.Status != 200 || r.Data()["state"] != "QUOTED" {
		t.Fatalf("owner accepts the amendment %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", path+"/accept", "maa-1", map[string]any{"digest": digest}); r.Status != 200 || r.Data()["state"] != "PENDING_SOURCE" {
		t.Fatalf("manager accepts the amendment %d %s", r.Status, r.Raw)
	}
	if n := unitsInUse(t, k, mgr); n != 9 {
		t.Fatalf("extra capacity held: %v", n)
	}
	effective := func(key string) domaintest.Response {
		return ownerCall(k, owner, "POST", "/manager-agreements"+path[len("/agreements"):]+"/effective", key, nil)
	}
	if r := effective("eff-early"); r.Status != 409 || errCode(r) != "AMENDMENT_SOURCE_PENDING" {
		t.Fatalf("effective before the source binds: %d %s", r.Status, r.Raw)
	}
	if r := bind3("b3"); r.Status != 201 || r.Data()["state"] != "ACTIVE" {
		t.Fatalf("bind the added property %d %s", r.Status, r.Raw)
	}
	if r := effective("eff-1"); r.Status != 200 || r.Data()["state"] != "EFFECTIVE" || r.Data()["effective_at"] == nil {
		t.Fatalf("effective %d %s", r.Status, r.Raw)
	}
	g := k.Actor(mgr, "GET", "/agreements/"+agID, "", nil).Data()
	if g["digest"] != digest || g["version_number"].(float64) != 2 || g["open_amendment_id"] != nil {
		t.Fatalf("the amended version is current: %v %v", g["digest"], g["version_number"])
	}
	if n := unitsInUse(t, k, mgr); n != 9 {
		t.Fatalf("capacity after amendment: %v", n)
	}
	if n := k.scalar(`SELECT count(*) FROM capacity_reservations WHERE state='CONFIRMED'`).(int64); n != 1 {
		t.Fatalf("one confirmed reservation for the agreement, got %d", n)
	}
	if n := k.scalar(`SELECT count(*) FROM amendment_status_history WHERE amendment_id=$1`, amID).(int64); n != 5 {
		t.Fatalf("history DRAFT, QUOTED, ACCEPTED_BY_PARTIES, PENDING_SOURCE, EFFECTIVE: %d", n)
	}

	// The manager proposes dropping p2; the owner rejects it, then a second
	// request is accepted by both and waits for the source to end p2.
	req := func(key, reason string) domaintest.Response {
		return k.Actor(mgr, "POST", "/agreements/"+agID+"/amendment-request", key, map[string]any{"remove_property_ids": []ids.ID{p2.id}, "effective_on": today, "reason": reason})
	}
	if r := k.Actor(mgr, "POST", "/agreements/"+agID+"/amendment-request", "mr-add", map[string]any{"remove_property_ids": []ids.ID{ids.New()}, "effective_on": today, "reason": "Unknown"}); r.Status != 422 {
		t.Fatalf("removing a property outside the agreement: %d", r.Status)
	}
	m1 := req("mr-1", "Second block is out of my area")
	if m1.Status != 201 || m1.Data()["requested_by_party"] != "MANAGER" || m1.Data()["removed_property_ids"].([]any)[0] != p2.id.String() {
		t.Fatalf("manager amendment %d %s", m1.Status, m1.Raw)
	}
	m1Path := "/manager-agreements/" + agID + "/amendments/" + m1.Data()["id"].(string)
	if r := ownerCall(k, owner, "POST", m1Path+"/reject", "rej-1", map[string]any{"reason": "Keep both blocks"}); r.Status != 200 || r.Data()["state"] != "REJECTED" {
		t.Fatalf("owner rejects %d %s", r.Status, r.Raw)
	}
	m2 := req("mr-2", "Second block sold")
	m2ID, m2Digest := m2.Data()["id"].(string), m2.Data()["digest"].(string)
	m2Path := "/manager-agreements/" + agID + "/amendments/" + m2ID
	k.Actor(mgr, "POST", "/agreements/"+agID+"/amendments/"+m2ID+"/accept", "maa-2", map[string]any{"digest": m2Digest})
	if r := ownerCall(k, owner, "POST", m2Path+"/accept", "oaa-2", map[string]any{"digest": m2Digest}); r.Status != 200 || r.Data()["state"] != "PENDING_SOURCE" {
		t.Fatalf("both accept the removal %d %s", r.Status, r.Raw)
	}
	if r := ownerCall(k, owner, "POST", m2Path+"/effective", "eff-2a", nil); r.Status != 409 || errCode(r) != "AMENDMENT_SOURCE_PENDING" {
		t.Fatalf("the removed property is still assigned: %d %s", r.Status, r.Raw)
	}
	ends := time.Now().UTC().Add(365 * 24 * time.Hour)
	a2 := assignments[p2.id]
	for _, ev := range []struct {
		typ, status string
		version     int64
	}{{"manager.assignment.created.v1", "ACTIVE", 1}, {"manager.assignment.revoked.v1", "REVOKED", 2}} {
		if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, ev.typ, a2, assignmentPayload(a2, p2.id, mgr, ev.status, ev.version, ends))); err != nil {
			t.Fatal(err)
		}
	}
	if s := k.scalar(`SELECT state FROM management_agreements WHERE id=$1`, agID); s != "ACTIVE" {
		t.Fatalf("ending one property keeps the agreement active: %v", s)
	}
	if r := ownerCall(k, owner, "POST", m2Path+"/effective", "eff-2", nil); r.Status != 200 || r.Data()["state"] != "EFFECTIVE" {
		t.Fatalf("removal effective %d %s", r.Status, r.Raw)
	}
	if n := unitsInUse(t, k, mgr); n != 7 {
		t.Fatalf("capacity after removal: %v", n)
	}

	// Manager notice: the agreement runs to the end of the notice period.
	history := k.Actor(mgr, "GET", "/agreements/"+agID+"/versions", "", nil)
	statuses := map[string]int{}
	for _, v := range history.Items() {
		statuses[v.(map[string]any)["status"].(string)]++
	}
	if history.Status != 200 || len(history.Items()) != 4 || statuses["CURRENT"] != 1 || statuses["REJECTED"] != 1 || statuses["SUPERSEDED"] != 2 {
		t.Fatalf("agreement history %d %v", history.Status, statuses)
	}
	term := k.Actor(mgr, "POST", "/agreements/"+agID+"/terminate", "mt-1", map[string]any{"reason": "Retiring from management"})
	notice := time.Now().UTC().AddDate(0, 0, 30).Format("2006-01-02")
	if term.Status != 200 || term.Data()["state"] != "ACTIVE" || term.Data()["termination_effective_on"] != notice || term.Data()["termination_requested_by"] != "MANAGER" {
		t.Fatalf("notice %d %s", term.Status, term.Raw)
	}
	if r := k.Actor(mgr, "POST", "/agreements/"+agID+"/terminate", "mt-2", map[string]any{"reason": "Again"}); r.Status != 409 {
		t.Fatalf("notice twice: %d", r.Status)
	}
	if r := amend("am-after-notice", map[string]any{"scope": scopeOf(p1)}); r.Status != 409 || errCode(r) != "TERMINATION_NOTICE_GIVEN" {
		t.Fatalf("no amendment after notice: %d %s", r.Status, r.Raw)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE management_agreements SET termination_effective_on=current_date WHERE id=$1`, agID); err != nil {
		t.Fatal(err)
	}
	if err := appointments.New(k.RT).Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	g = ownerCall(k, owner, "GET", "/manager-agreements/"+agID, "", nil).Data()
	if g["state"] != "TERMINATED" || g["terminated_at"] == nil || g["handover_case_id"] == nil {
		t.Fatalf("terminated at the end of notice: %v", g)
	}
	if s := k.scalar(`SELECT state FROM appointment_requests WHERE id=$1`, apID); s != "TERMINATED" {
		t.Fatalf("appointment %v", s)
	}
	if n := unitsInUse(t, k, mgr); n != 0 {
		t.Fatalf("capacity released at termination: %v", n)
	}
	if s := k.scalar(`SELECT opened_by||':'||state FROM handover_cases WHERE agreement_id=$1`, agID); s != "MANAGER:OPEN" {
		t.Fatalf("handover %v", s)
	}
	for _, typ := range []string{"property_manager.amendment.updated.v1", "property_manager.handover.opened.v1"} {
		if n := k.scalar(`SELECT count(*) FROM outbox_events WHERE event_type=$1`, typ).(int64); n == 0 {
			t.Fatalf("no %s event", typ)
		}
	}
}

// TestSourceTerminationCancelsOpenAmendment: the source ends the agreement
// at once; an amendment in flight is cancelled and its capacity hold
// released; an amendment whose time ran out expires with its hold.
func TestSourceTerminationCancelsOpenAmendment(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, book, _ := publishedManager(t, k, fake, "end@pm.test")
	owner := ids.New()
	p1, p2 := scopedProperty{ids.New(), units(2)}, scopedProperty{ids.New(), units(5)}
	agID, apID, _ := activeAgreement(t, k, mgr, owner, profile, book, "end", p1)
	today := time.Now().UTC().Format("2006-01-02")
	propose := func(key string) (string, string) {
		r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/amendments", key, map[string]any{"scope": scopeOf(p1, p2), "term_months": 12, "effective_on": today, "reason": "Second building"})
		if r.Status != 201 {
			t.Fatalf("amendment %d %s", r.Status, r.Raw)
		}
		return r.Data()["id"].(string), r.Data()["digest"].(string)
	}
	accept := func(id, digest, key string) {
		k.Actor(mgr, "POST", "/agreements/"+agID+"/amendments/"+id+"/accept", "m"+key, map[string]any{"digest": digest})
		if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/amendments/"+id+"/accept", "o"+key, map[string]any{"digest": digest}); r.Data()["state"] != "PENDING_SOURCE" {
			t.Fatalf("accepted %d %s", r.Status, r.Raw)
		}
	}
	first, d1 := propose("am-1")
	accept(first, d1, "a-1")
	if n := unitsInUse(t, k, mgr); n != 7 {
		t.Fatalf("held %v", n)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE agreement_amendments SET expires_at=now()-interval '1 second' WHERE id=$1`, first); err != nil {
		t.Fatal(err)
	}
	if err := appointments.New(k.RT).Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := k.scalar(`SELECT state FROM agreement_amendments WHERE id=$1`, first); s != "EXPIRED" {
		t.Fatalf("lapsed amendment %v", s)
	}
	if n := unitsInUse(t, k, mgr); n != 2 {
		t.Fatalf("hold released on expiry: %v", n)
	}
	second, d2 := propose("am-2")
	accept(second, d2, "a-2")
	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/terminate", "t-short", map[string]any{"reason": "x"}); r.Status != 400 {
		t.Fatalf("a reason is required: %d", r.Status)
	}
	if r := ownerCall(k, ids.New(), "POST", "/manager-agreements/"+agID+"/terminate", "t-x", map[string]any{"reason": "Not my agreement"}); r.Status != 404 {
		t.Fatalf("another owner terminates: %d", r.Status)
	}
	tr := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/terminate", "t-1", map[string]any{"reason": "Selling the property"})
	if tr.Status != 200 || tr.Data()["state"] != "TERMINATED" || tr.Data()["termination_requested_by"] != "OWNER" || tr.Data()["handover_case_id"] == nil {
		t.Fatalf("source termination %d %s", tr.Status, tr.Raw)
	}
	if s := k.scalar(`SELECT state||':'||coalesce(state_reason,'') FROM agreement_amendments WHERE id=$1`, second); s != "CANCELLED:AGREEMENT_ENDED" {
		t.Fatalf("open amendment %v", s)
	}
	if s := k.scalar(`SELECT state FROM appointment_requests WHERE id=$1`, apID); s != "TERMINATED" {
		t.Fatalf("appointment %v", s)
	}
	if n := unitsInUse(t, k, mgr); n != 0 {
		t.Fatalf("all capacity released: %v", n)
	}
	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/terminate", "t-2", map[string]any{"reason": "Again please"}); r.Status != 409 {
		t.Fatalf("terminated is final: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/agreements/"+agID+"/amendment-request", "mr-x", map[string]any{"term_months": 6, "effective_on": today, "reason": "Shorter"}); r.Status != 409 {
		t.Fatalf("no amendment of an ended agreement: %d", r.Status)
	}
}

func TestPriceOnlyAmendment(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, book, _ := publishedManager(t, k, fake, "revise@pm.test")
	agID, _, _ := activeAgreement(t, k, mgr, ids.New(), profile, book, "reprice", scopedProperty{ids.New(), units(2)})
	path := "/agreements/" + agID
	before := k.Actor(mgr, "GET", path, "", nil).Data()
	propose := func(key string) domaintest.Response {
		return k.Actor(mgr, "POST", path+"/amendment-request", key, map[string]any{"effective_on": time.Now().UTC().Format("2006-01-02"), "reason": "Use published price"})
	}
	if first := k.Actor(mgr, "GET", path+"/versions", "", nil); first.Status != 200 || len(first.Items()) != 1 || first.Items()[0].(map[string]any)["status"] != "CURRENT" {
		t.Fatalf("initial version %d", first.Status)
	}
	revise := k.Actor(mgr, "POST", "/price-books/"+book+"/versions", "new-rule", map[string]any{"rule": map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 9_000_000}})
	if revise.Status != 201 {
		t.Fatalf("revision %d %s", revise.Status, revise.Raw)
	}
	if r := propose("draft"); r.Status != 422 || errCode(r) != "NO_CHANGE" {
		t.Fatal("draft price affected agreement", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/price-books/"+book+"/publish", "new-publication", nil); r.Status != 200 {
		t.Fatal("publication", r.Status)
	}
	r := propose("published")
	if r.Status != 201 {
		t.Fatalf("proposal %d %s", r.Status, r.Raw)
	}
	x := r.Data()
	changes := x["changes"].([]any)
	if len(changes) != 1 || changes[0] != "PRICE" || x["state"] != "QUOTED" || x["digest"] == before["digest"] || x["quote"].(map[string]any)["total_minor"] != float64(18_000_000) {
		t.Fatal("incorrect price revision", changes, x["state"], x["quote"].(map[string]any)["total_minor"])
	}
	if k.Actor(mgr, "GET", path, "", nil).Data()["digest"] != before["digest"] {
		t.Fatal("proposal changed active terms")
	}
	history := k.Actor(mgr, "GET", path+"/versions", "", nil)
	if history.Status != 200 || len(history.Items()) != 2 || history.Items()[0].(map[string]any)["status"] != "CURRENT" || history.Items()[1].(map[string]any)["status"] != "QUOTED" {
		t.Fatalf("price proposal version history %d", history.Status)
	}
}
