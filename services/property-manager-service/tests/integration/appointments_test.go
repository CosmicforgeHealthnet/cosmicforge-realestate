package integration

import (
	"context"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/appointments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// publishedManager publishes a verified independent manager with the spec
// marginal NGN price book in NG-LA and capacity 40.
func publishedManager(t *testing.T, k *kit, fake *fakeVerification, email string) (ids.ID, string, string, string) {
	t.Helper()
	return publishedManagerRule(t, k, fake, email, specVolumeRule("MARGINAL"))
}

// publishedManagerRule publishes a verified manager whose price book uses rule.
func publishedManagerRule(t *testing.T, k *kit, fake *fakeVerification, email string, rule map[string]any) (ids.ID, string, string, string) {
	t.Helper()
	mgr := k.Account(email)
	verifyIdentity(t, k, fake, mgr, email, "VERIFIED", time.Now().Add(365*24*time.Hour))
	k.Actor(mgr, "PATCH", "/profile", "p-"+email, map[string]any{"display_name": "Lekki Lettings", "languages": []string{"en"}})
	pkg := k.Actor(mgr, "POST", "/packages", "k-"+email, map[string]any{"key": "LONG_LET", "name": "Long-let", "service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL"}).Data()["id"].(string)
	k.Actor(mgr, "POST", "/packages/"+pkg+"/publish", "kp-"+email, nil)
	k.Actor(mgr, "POST", "/capacity-rules", "c-"+email, map[string]any{"service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL", "region_code": "NG-LA", "max_units": 40})
	book := k.Actor(mgr, "POST", "/price-books", "b-"+email, map[string]any{"package_id": pkg, "region_code": "NG-LA", "rule": rule,
		"addons": []map[string]any{{"key": "MOVE_IN_INSPECTION", "name": "Move-in inspection", "rule": map[string]any{"model": "ONE_OFF", "currency": "NGN", "interval": "ONE_TIME", "unit_amount_minor": 1_500_000}}},
		"tax":    map[string]any{"code": "VAT", "basis_points": 750, "policy_ref": "ng-vat-2026"}}).Data()["id"].(string)
	pub := k.Actor(mgr, "POST", "/price-books/"+book+"/publish", "bp-"+email, nil)
	if pub.Status != 200 {
		t.Fatalf("publish price book %d %s", pub.Status, pub.Raw)
	}
	k.Actor(mgr, "POST", "/service-areas", "a-"+email, map[string]any{"region_code": "NG-LA"})
	prof := k.Actor(mgr, "GET", "/profile", "", nil).Data()
	if r := k.Actor(mgr, "POST", "/profile/publish", "pp-"+email, map[string]any{"consent": true, "version": prof["version"]}); r.Status != 200 {
		t.Fatalf("publish profile %d %s", r.Status, r.Raw)
	}
	return mgr, prof["id"].(string), book, pub.Data()["id"].(string)
}

func units(n int) []ids.ID {
	out := make([]ids.ID, n)
	for i := range out {
		out[i] = ids.New()
	}
	return out
}

func ownerCall(k *kit, owner ids.ID, method, path, key string, body any) domaintest.Response {
	k.T.Helper()
	return k.ServiceAs(platform.IndividualOwnerService, serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: owner}, method, path, key, body)
}

// TestPricedAppointmentAgreementAndSourceBinding covers the PM side of J03
// and J05: a locked quote on the published price (spec example 12 units),
// no substitution, capacity held then confirmed, manager acceptance at the
// quoted price, both-party acceptance of the exact agreement digest, source
// binding to ACTIVE, and party isolation.
func TestPricedAppointmentAgreementAndSourceBinding(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, book, version := publishedManager(t, k, fake, "lekki@pm.test")
	owner, stranger := ids.New(), ids.New()
	property := ids.New()
	scope := func(n int, region string) []map[string]any {
		return []map[string]any{{"property_id": property, "property_category": "RESIDENTIAL", "region_code": region, "unit_ids": units(n)}}
	}
	quote := func(key string, body map[string]any) domaintest.Response {
		base := map[string]any{"profile_id": profile, "price_book_id": book, "billing_start": time.Now().UTC().Format("2006-01-02"), "term_months": 12}
		for kk, v := range body {
			base[kk] = v
		}
		return ownerCall(k, owner, "POST", "/manager-quotes", key, base)
	}
	if r := quote("q-region", map[string]any{"scope": scope(3, "NG-AB")}); r.Status != 422 {
		t.Fatalf("scope outside the price book region: %d %s", r.Status, r.Raw)
	}
	dup := ids.New()
	if r := quote("q-dup", map[string]any{"scope": []map[string]any{{"property_id": property, "property_category": "RESIDENTIAL", "region_code": "NG-LA", "unit_ids": []ids.ID{dup, dup}}}}); r.Status != 400 {
		t.Fatalf("a unit is counted once: %d", r.Status)
	}
	if r := quote("q-stale", map[string]any{"scope": scope(3, "NG-LA"), "expected_price_book_version_id": ids.New()}); r.Status != 409 || errCode(r) != "PRICE_CHANGED" {
		t.Fatalf("no silent substitution: %d %s", r.Status, r.Raw)
	}
	if r := quote("q-big", map[string]any{"scope": scope(41, "NG-LA")}); r.Status != 409 || errCode(r) != "CAPACITY_EXHAUSTED" {
		t.Fatalf("beyond capacity: %d %s", r.Status, r.Raw)
	}
	q := quote("q-1", map[string]any{"scope": scope(12, "NG-LA"), "expected_price_book_version_id": version, "addons": []string{"MOVE_IN_INSPECTION"}})
	if q.Status != 201 {
		t.Fatalf("quote %d %s", q.Status, q.Raw)
	}
	qd := q.Data()
	// 12 units marginal = 248,000; add-on 15,000; VAT 7.5% on 263,000 = 19,725 → 282,725 NGN.
	if qd["gross_minor"].(float64) != 26_300_000 || qd["tax_minor"].(float64) != 1_972_500 || qd["total_minor"].(float64) != 28_272_500 || qd["unit_count"].(float64) != 12 || qd["state"] != "LOCKED" {
		t.Fatalf("quote totals %v", qd)
	}
	if again := quote("q-1", map[string]any{"scope": scope(12, "NG-LA"), "expected_price_book_version_id": version, "addons": []string{"MOVE_IN_INSPECTION"}}); again.Status != 422 && again.Status != 409 {
		t.Fatalf("same idempotency key with a different scope must fail: %d", again.Status)
	}
	qid := qd["id"].(string)
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE fee_quotes SET total_minor=1 WHERE id=$1`, qid); err == nil {
		t.Fatal("quote amounts are immutable")
	}
	if r := ownerCall(k, stranger, "GET", "/manager-quotes/"+qid, "", nil); r.Status != 404 {
		t.Fatalf("another owner's quote: %d", r.Status)
	}
	if r := k.Service(platform.BusinessOperationsService, ids.New(), "GET", "/manager-quotes/"+qid, "", nil); r.Status != 404 {
		t.Fatalf("another source's quote: %d", r.Status)
	}
	// A price change after quoting does not reprice the locked quote.
	k.Actor(mgr, "POST", "/price-books/"+book+"/versions", "bv-new", map[string]any{"rule": map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 9_999_999}})
	k.Actor(mgr, "POST", "/price-books/"+book+"/publish", "bp-new", nil)

	ap := ownerCall(k, owner, "POST", "/manager-appointments", "ap-1", map[string]any{"quote_id": qid})
	if ap.Status != 201 || ap.Data()["state"] != "REQUESTED" || ap.Data()["quote"].(map[string]any)["total_minor"].(float64) != 28_272_500 {
		t.Fatalf("appointment %d %s", ap.Status, ap.Raw)
	}
	apID := ap.Data()["id"].(string)
	if n := k.Actor(mgr, "GET", "/capacity-rules", "", nil).Items()[0].(map[string]any)["units_in_use"].(float64); n != 12 {
		t.Fatalf("capacity held %v", n)
	}
	if r := ownerCall(k, owner, "POST", "/manager-appointments", "ap-2", map[string]any{"quote_id": qid}); r.Status != 409 {
		t.Fatalf("a quote supports one appointment: %d", r.Status)
	}
	other := k.Account("other@pm.test")
	if r := k.Actor(other, "GET", "/appointment-requests/"+apID, "", nil); r.Status != 404 {
		t.Fatalf("another manager: %d", r.Status)
	}
	list := k.Actor(mgr, "GET", "/appointment-requests", "", nil).Items()
	if len(list) != 1 {
		t.Fatalf("manager inbox %v", list)
	}
	acc := k.Actor(mgr, "POST", "/appointment-requests/"+apID+"/accept", "acc-1", map[string]any{"version": list[0].(map[string]any)["version"]})
	if acc.Status != 200 || acc.Data()["state"] != "PENDING_SIGNATURE" || acc.Data()["agreement_id"] == nil {
		t.Fatalf("accept %d %s", acc.Status, acc.Raw)
	}
	agID := acc.Data()["agreement_id"].(string)
	ag := k.Actor(mgr, "GET", "/agreements/"+agID, "", nil).Data()
	digest := ag["digest"].(string)
	terms := ag["terms"].(map[string]any)
	if terms["price"].(map[string]any)["total_minor"].(float64) != 28_272_500 || terms["signature"] == nil {
		t.Fatalf("agreement terms %v", terms["price"])
	}
	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/accept", "oa-bad", map[string]any{"digest": "0000000000000000000000000000000000000000000000000000000000000000"}); r.Status != 409 {
		t.Fatalf("wrong digest: %d", r.Status)
	}
	if r := ownerCall(k, stranger, "POST", "/manager-agreements/"+agID+"/accept", "oa-x", map[string]any{"digest": digest}); r.Status != 404 {
		t.Fatalf("another owner signs: %d", r.Status)
	}
	if r := k.Actor(mgr, "POST", "/agreements/"+agID+"/accept", "ma-1", map[string]any{"digest": digest}); r.Status != 200 || r.Data()["state"] != "PENDING_SIGNATURES" {
		t.Fatalf("manager accepts %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/agreements/"+agID+"/accept", "ma-2", map[string]any{"digest": digest}); r.Status != 409 {
		t.Fatalf("double acceptance: %d", r.Status)
	}
	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/bindings", "b-early", map[string]any{"source_assignment_id": ids.New(), "property_id": property, "permission_version": 1, "status": "ACTIVE"}); r.Status != 409 {
		t.Fatalf("bind before both signatures: %d", r.Status)
	}
	signed := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/accept", "oa-1", map[string]any{"digest": digest})
	if signed.Status != 200 || signed.Data()["state"] != "SIGNED" || signed.Data()["manager_account_id"] != mgr.String() {
		t.Fatalf("owner accepts %d %s", signed.Status, signed.Raw)
	}
	if s := ownerCall(k, owner, "GET", "/manager-appointments/"+apID, "", nil).Data()["state"]; s != "PENDING_AUTHORITY" {
		t.Fatalf("appointment after signatures %v", s)
	}

	// The source creates its canonical assignment, binds it, then publishes it.
	assignment := ids.New()
	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/bindings", "b-out", map[string]any{"source_assignment_id": assignment, "property_id": ids.New(), "permission_version": 1, "status": "ACTIVE"}); r.Status != 422 {
		t.Fatalf("property outside the scope: %d", r.Status)
	}
	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/bindings", "b-0", map[string]any{"source_assignment_id": assignment, "property_id": property, "permission_version": 1, "status": "PROPOSED"}); r.Status != 201 || r.Data()["state"] != "SIGNED" {
		t.Fatalf("a PROPOSED source assignment does not activate: %d %s", r.Status, r.Raw)
	}
	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/bindings", "b-1", map[string]any{"source_assignment_id": assignment, "property_id": property, "permission_version": 1, "status": "ACTIVE"}); r.Status != 201 || r.Data()["state"] != "ACTIVE" {
		t.Fatalf("bind %d %s", r.Status, r.Raw)
	}
	if s := ownerCall(k, owner, "GET", "/manager-appointments/"+apID, "", nil).Data()["state"]; s != "ACTIVE" {
		t.Fatalf("appointment active %v", s)
	}
	for _, path := range []string{"/appointment-requests", "/agreements"} {
		if r := k.Actor(mgr, "GET", path+"?manager_owner_id="+other.String(), "", nil); r.Status != 200 || len(r.Items()) != 0 {
			t.Fatalf("workspace filter %d", r.Status)
		}
		if r := k.Actor(other, "GET", path+"?manager_owner_id="+mgr.String(), "", nil); r.Status != 200 || len(r.Items()) != 0 {
			t.Fatalf("cross manager %d", r.Status)
		}
		for _, bad := range []string{"limit=201", "limit=-1", "cursor=wrong", "manager_owner_id=1", "view=UNKNOWN", "view=ALL&view=ALL"} {
			if r := k.Actor(mgr, "GET", path+"?"+bad, "", nil); r.Status != 400 {
				t.Fatalf("%s %s %d", path, bad, r.Status)
			}
		}
	}
	full := k.Actor(mgr, "GET", "/agreements/"+agID, "", nil)
	filtered := k.Actor(mgr, "GET", "/agreements?view=ACTIVE&limit=1&manager_owner_id="+mgr.String(), "", nil)
	if filtered.Status != 200 || len(filtered.Items()) != 1 || filtered.Data()["next_cursor"] != nil || !reflect.DeepEqual(full.Data(), filtered.Items()[0]) {
		if len(filtered.Items()) == 1 {
			for name, field := range full.Data() {
				if !reflect.DeepEqual(field, filtered.Items()[0].(map[string]any)[name]) {
					t.Errorf("agreement field differs: %s", name)
				}
			}
		}
		t.Fatalf("agreement readback differs: %d", filtered.Status)
	}
	if r := k.Actor(mgr, "GET", "/appointment-requests?view=WITH_AGREEMENT", "", nil); len(r.Items()) != 1 {
		t.Fatal("missing accepted appointment")
	}
	if s := k.scalar(`SELECT state FROM capacity_reservations`); s != "CONFIRMED" {
		t.Fatalf("capacity confirmed %v", s)
	}
	ends := time.Now().UTC().Add(365 * 24 * time.Hour)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, mgr, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	if got := k.scalar(`SELECT agreement_id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment); got != agID {
		t.Fatalf("mandate projection not linked to the agreement: %v", got)
	}
	if n := k.scalar(`SELECT count(*) FROM outbox_events WHERE event_type IN ('property_manager.quote.locked.v1','property_manager.appointment.updated.v1','property_manager.agreement.updated.v1')`).(int64); n < 7 {
		t.Fatalf("events %d", n)
	}

	// The source is authoritative for authority: suspension pauses the
	// agreement and appointment, resumption restores them, and revocation
	// ends both and releases the manager's capacity.
	state := func() (string, string) {
		return k.scalar(`SELECT state FROM management_agreements WHERE id=$1`, agID).(string), k.scalar(`SELECT state FROM appointment_requests WHERE id=$1`, apID).(string)
	}
	for _, step := range []struct {
		typ, status     string
		version         int64
		agreement, appt string
	}{
		{"manager.assignment.updated.v1", "SUSPENDED", 2, "SUSPENDED", "SUSPENDED"},
		{"manager.assignment.updated.v1", "SUSPENDED", 2, "SUSPENDED", "SUSPENDED"}, // duplicate delivery
		{"manager.assignment.updated.v1", "ACTIVE", 3, "ACTIVE", "ACTIVE"},
		{"manager.assignment.revoked.v1", "REVOKED", 4, "TERMINATED", "REVOKED"},
		{"manager.assignment.updated.v1", "ACTIVE", 5, "TERMINATED", "REVOKED"}, // ended is final
	} {
		if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, step.typ, assignment, assignmentPayload(assignment, property, mgr, step.status, step.version, ends))); err != nil {
			t.Fatal(err)
		}
		if g, a := state(); g != step.agreement || a != step.appt {
			t.Fatalf("after source %s v%d: agreement %s appointment %s", step.status, step.version, g, a)
		}
	}
	if s := k.scalar(`SELECT state FROM capacity_reservations`); s != "RELEASED" {
		t.Fatalf("capacity after revocation %v", s)
	}
	if n := k.scalar(`SELECT count(*) FROM appointment_status_history WHERE appointment_id=$1 AND reason LIKE 'SOURCE_ASSIGNMENT_%'`, apID).(int64); n != 3 {
		t.Fatalf("source-driven history %d", n)
	}
	_ = appointments.LinkProjection
}

// TestAppointmentDeclineExpiryAndBusinessSource covers decline, re-quote,
// expiry release of capacity and the Business source with its organisation.
func TestAppointmentDeclineExpiryAndBusinessSource(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, book, _ := publishedManager(t, k, fake, "ikoyi@pm.test")
	org, owner := ids.New(), ids.New()
	body := func(n int) map[string]any {
		return map[string]any{"profile_id": profile, "price_book_id": book, "billing_start": time.Now().UTC().Format("2006-01-02"), "term_months": 6,
			"scope": []map[string]any{{"property_id": ids.New(), "property_category": "RESIDENTIAL", "region_code": "NG-LA", "unit_ids": units(n)}}}
	}
	bq := k.Service(platform.BusinessOperationsService, org, "POST", "/manager-quotes", "bq-1", body(20))
	if bq.Status != 201 || bq.Data()["source"] != "BUSINESS" || bq.Data()["source_party_id"] != org.String() {
		t.Fatalf("business quote %d %s", bq.Status, bq.Raw)
	}
	if r := ownerCall(k, owner, "GET", "/manager-quotes/"+bq.Data()["id"].(string), "", nil); r.Status != 404 {
		t.Fatalf("owner reads a business quote: %d", r.Status)
	}
	bap := k.Service(platform.BusinessOperationsService, org, "POST", "/manager-appointments", "bap-1", map[string]any{"quote_id": bq.Data()["id"]})
	if bap.Status != 201 {
		t.Fatalf("business appointment %d %s", bap.Status, bap.Raw)
	}
	// A second appointment beyond the remaining capacity is refused at request time.
	oq := ownerCall(k, owner, "POST", "/manager-quotes", "oq-1", body(15))
	if oq.Status != 201 {
		t.Fatalf("owner quote %d %s", oq.Status, oq.Raw)
	}
	k.Service(platform.BusinessOperationsService, org, "POST", "/manager-quotes", "bq-2", body(10)) // 20 held + 10 quoted (not held)
	bq3 := k.Service(platform.BusinessOperationsService, org, "POST", "/manager-quotes", "bq-3", body(10))
	k.Service(platform.BusinessOperationsService, org, "POST", "/manager-appointments", "bap-3", map[string]any{"quote_id": bq3.Data()["id"]})
	if r := ownerCall(k, owner, "POST", "/manager-appointments", "oap-1", map[string]any{"quote_id": oq.Data()["id"]}); r.Status != 409 || errCode(r) != "CAPACITY_EXHAUSTED" {
		t.Fatalf("over-capacity appointment: %d %s", r.Status, r.Raw)
	}

	// Decline releases capacity; the owner's request then fits.
	b := bap.Data()
	if r := k.Actor(mgr, "POST", "/appointment-requests/"+b["id"].(string)+"/decline", "dec-1", map[string]any{"version": b["version"], "reason": "Portfolio too far"}); r.Status != 200 || r.Data()["state"] != "DECLINED" {
		t.Fatalf("decline %d %s", r.Status, r.Raw)
	}
	oap := ownerCall(k, owner, "POST", "/manager-appointments", "oap-2", map[string]any{"quote_id": oq.Data()["id"]})
	if oap.Status != 201 {
		t.Fatalf("owner appointment after release %d %s", oap.Status, oap.Raw)
	}
	o := oap.Data()
	if r := k.Actor(mgr, "POST", "/appointment-requests/"+o["id"].(string)+"/request-scope-change", "rq-1", map[string]any{"version": o["version"], "reason": "Two units are commercial"}); r.Status != 200 || r.Data()["state"] != "REQUOTE_REQUIRED" {
		t.Fatalf("requote %d %s", r.Status, r.Raw)
	}
	base := "/appointment-requests?manager_owner_id=" + mgr.String() + "&limit=1"
	next := base
	seen := map[string]bool{}
	for len(seen) < 4 {
		page := k.Actor(mgr, "GET", next, "", nil)
		if page.Status != 200 || len(page.Items()) != 1 {
			t.Fatalf("page %d %s", page.Status, page.Raw)
		}
		id := page.Items()[0].(map[string]any)["id"].(string)
		if seen[id] {
			t.Fatal("duplicate appointment")
		}
		seen[id] = true
		if page.Data()["next_cursor"] == nil {
			break
		}
		next = base + "&cursor=" + url.QueryEscape(page.Data()["next_cursor"].(string))
	}
	if len(seen) != 3 || !seen[b["id"].(string)] || !seen[o["id"].(string)] {
		t.Fatal("missing appointment")
	}
	if r := k.Actor(mgr, "GET", base+"&view=WITH_AGREEMENT", "", nil); len(r.Items()) != 0 {
		t.Fatal("a response is not a signed agreement")
	}
	// Expiry releases capacity and grants nothing.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE appointment_requests SET expires_at=now()-interval '1 second' WHERE state='REQUESTED'`); err != nil {
		t.Fatal(err)
	}
	if err := appointments.New(k.RT).Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := k.scalar(`SELECT count(*) FROM appointment_requests WHERE state='EXPIRED'`).(int64); n != 1 {
		t.Fatalf("expired appointments %d", n)
	}
	if n := k.Actor(mgr, "GET", "/capacity-rules", "", nil).Items()[0].(map[string]any)["units_in_use"].(float64); n != 0 {
		t.Fatalf("all holds released, got %v", n)
	}
	// An expired quote cannot be used.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE fee_quotes SET state='EXPIRED' WHERE state='LOCKED'`); err != nil {
		t.Fatal(err)
	}
	if r := k.Service(platform.BusinessOperationsService, org, "POST", "/manager-appointments", "bap-4", map[string]any{"quote_id": bq3.Data()["id"]}); r.Status != 409 {
		t.Fatalf("appointment on a used quote: %d", r.Status)
	}
}
