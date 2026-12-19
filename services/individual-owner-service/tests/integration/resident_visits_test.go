package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestResidentVisitAuthority(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	p := h.createProperty(o, "39 Supervised Court")
	h.verifyProperty(o, p.ID)
	makeUnit := func(name string) ids.ID {
		r := h.post(o, "/properties/"+p.ID.String()+"/units", map[string]any{"unit_type": "UNIT", "label": name, "bedrooms": 1})
		h.expect(r, 201, "")
		var v usecases.UnitView
		r.data(t, &v)
		return v.ID
	}
	flat, room := makeUnit("Apartment"), makeUnit("Guest Suite")
	tenant, guest := customer(), customer()
	tpl := h.agreementTemplate("RESIDENTIAL_LEASE")
	now := h.clock.now()
	r := h.post(o, "/agreements", map[string]any{"property_id": p.ID, "unit_id": flat, "agreement_kind": "RESIDENTIAL_LEASE", "template_id": tpl, "terms": map[string]any{"start_date": day(now, -1), "term_months": 12, "currency": "NGN", "rent_minor": 1000, "frequency": "MONTHLY", "due_day": 1, "rent_collection": "OFF_PLATFORM", "deposit_handling": "NONE"}, "tenant": map[string]any{"display_name": "Apartment Tenant", "customer_ref_id": tenant.ActorID}})
	h.expect(r, 201, "")
	var a usecases.AgreementView
	r.data(t, &a)
	a = h.signOffline(o, tenant, h.prepareDraft(o, a, tpl, nil))
	h.post(o, "/agreements/"+a.ID.String()+"/activate", nil).data(t, &a)
	if a.TenancyID == nil {
		t.Fatal("missing active lease")
	}
	lease := *a.TenancyID
	read := func(as platform.Service, who *serviceauth.Delegation, id ids.ID, role string, want int, filter ...string) domainkit.ResidentAuthority {
		t.Helper()
		r := h.do(call{method: "GET", path: internal + "/resident-visits/" + id.String() + "/authority?relationship=" + role + strings.Join(filter, ""), as: as, delegate: who})
		h.expect(r, want, "")
		var out domainkit.ResidentAuthority
		if want == 200 {
			r.data(t, &out)
			if out.Actor != who.ActorID || out.Occupancy != id || out.Relationship != role || out.Version < 1 || !out.Start.Before(out.Until) || strings.Contains(string(r.body), p.ID.String()) || strings.Contains(string(r.body), "Apartment Tenant") {
				t.Fatal("incorrect resident authority", out)
			}
		}
		return out
	}
	const caller = platform.ArtisanService
	read(caller, tenant, lease, "TENANT", 404)
	h.expect(h.post(o, "/tenancies/"+lease.String()+"/move-in", nil), 200, "")
	photos := h.photos(o, p.ID, 5)
	r = h.post(o, "/listings", map[string]any{"property_id": p.ID, "unit_id": room, "transaction_type": "SHORT_LET", "title": "Guest apartment",
		"description": "Quiet garden apartment with a private entrance, reliable internet and backup power.",
		"details":     map[string]any{"max_guests": 4, "min_nights": 1, "check_in_time": "14:00", "check_out_time": "11:00"}, "media": selection(photos)})
	h.expect(r, 201, "")
	var l usecases.ListingView
	r.data(t, &l)
	path := "/listings/" + l.ID.String()
	h.expect(h.write(o, "PUT", path+"/pricing", 0, shortletPricing), 200, "")
	h.expect(h.post(o, path+"/publish", nil), 200, "")
	h.expect(h.write(o, "PUT", path+"/shortlet/settings", 0, shortletSettings("OFF_PLATFORM", true, false)), 200, "")
	b := h.requestBooking(guest, bookingBody(h.listing(o, l.ID), dayN(now, 2), dayN(now, 4), "Visitor"))
	read(caller, guest, b.ID, "GUEST", 404)
	h.clock.advance(2 * 24 * time.Hour)
	h.relogin(o)
	h.checkIn(o, b.ID)
	supply := func(unit *ids.ID) domainkit.SupplyOrder {
		t.Helper()
		revision := h.count("SELECT version FROM ownership_records WHERE property_id=$1 AND is_primary", p.ID)
		in := domainkit.SupplyInput{Action: domainkit.ManagedService, Property: p.ID, Terms: domainkit.ManagedTerms{SourceVersion: int64(revision), UnitID: unit, Listing: ids.New(), Revision: 1, Currency: "NGN", Deadline: h.clock.now().Add(time.Hour), Amount: 9800, Scope: "Repair a leaking fitting", PropertyType: "RESIDENTIAL", Region: "NG-LA"}}
		r := h.post(o, "/supply/orders", in)
		h.expect(r, 201, "")
		var pending domainkit.SupplyOrder
		r.data(t, &pending)
		h.expect(h.post(o, "/supply/orders/"+pending.ID.String()+"/authorize", domainkit.SupplyReview{Version: 1, Action: "AUTHORIZE", Digest: pending.Digest}), 200, "")
		// This harness advances the application clock independently of the
		// PostgreSQL default clock. Keep each command inside the intended window.
		if _, e := h.db.Pool.Exec(t.Context(), "UPDATE property_supply_orders SET created_at=$2 WHERE id=$1", pending.ID, h.clock.now()); e != nil {
			t.Fatal(e)
		}
		return pending
	}
	h.secure(o)
	home, stay := supply(&flat), supply(&room)
	supply(nil)
	h.clock.advance(time.Minute)
	read(caller, tenant, b.ID, "GUEST", 404)
	read(caller, guest, lease, "TENANT", 404)
	read(platform.MarketplaceService, tenant, lease, "TENANT", 403)
	read(caller, artisan(), lease, "TENANT", 403)
	for _, pair := range []struct {
		got  domainkit.ResidentAuthority
		want domainkit.SupplyOrder
	}{
		{read(caller, tenant, lease, "TENANT", 200), home}, {read(caller, guest, b.ID, "GUEST", 200), stay},
	} {
		if len(pair.got.Orders) != 1 || pair.got.Orders[0].Command != pair.want.ID || pair.got.Orders[0].Digest != pair.want.Digest {
			t.Fatal("wrong unit scope", pair.got)
		}
	}

	newer := supply(&flat)
	h.clock.advance(time.Minute)
	selected := read(caller, tenant, lease, "TENANT", 200, "&command_id="+home.ID.String())
	if len(selected.Orders) != 1 || selected.Orders[0].Command != home.ID {
		t.Fatal("exact command filter failed")
	}
	if len(read(caller, tenant, lease, "TENANT", 200, "&command_id="+stay.ID.String()).Orders) != 0 {
		t.Fatal("foreign command returned")
	}
	page := read(caller, tenant, lease, "TENANT", 200, "&before="+newer.ID.String())
	if len(page.Orders) != 1 || page.Orders[0].Command != home.ID || page.Before != nil {
		t.Fatal("incorrect resident cursor")
	}
	read(caller, tenant, lease, "TENANT", 404, "&command_id="+home.ID.String()+"&before="+newer.ID.String())
	// A recorded checkout and a termination notice cut off access to new
	// visits. Earlier visit references remain available for complaints.
	r = h.admin("POST", "/admin/notice-templates", map[string]any{"code": "NG_QUIT", "country": "NG", "notice_type": "TERMINATION", "title": "Notice to quit", "min_notice_days": 30})
	h.expect(r, 201, "")
	var template usecases.NoticeTemplateView
	r.data(t, &template)
	r = h.post(o, "/tenancies/"+lease.String()+"/notices", map[string]any{"notice_type": "TERMINATION", "template_id": template.ID, "summary": "Notice to quit", "delivery_channel": "PLATFORM", "requested_effective_date": day(h.clock.now(), 32)})
	h.expect(r, 201, "")
	var notice usecases.NoticeView
	r.data(t, &notice)
	h.expect(h.post(o, "/notices/"+notice.ID.String()+"/issue", nil), 200, "")
	h.clock.advance(2 * 24 * time.Hour)
	h.relogin(o)
	current := h.booking(o, b.ID)
	h.expect(h.write(o, "PATCH", "/shortlet/bookings/"+b.ID.String(), current.Version, map[string]any{"action": "CHECK_OUT"}), 200, "")
	h.clock.advance(35 * 24 * time.Hour)
	h.relogin(o)
	h.secure(o)
	afterStay, afterLease := supply(&room), supply(&flat)
	h.clock.advance(time.Minute)
	for _, scope := range []struct {
		actor           *serviceauth.Delegation
		occupancy       ids.ID
		role            string
		previous, later domainkit.SupplyOrder
	}{
		{guest, b.ID, "GUEST", stay, afterStay}, {tenant, lease, "TENANT", home, afterLease},
	} {
		old := read(caller, scope.actor, scope.occupancy, scope.role, 200, "&command_id="+scope.previous.ID.String())
		if len(old.Orders) != 1 || old.Orders[0].Command != scope.previous.ID || !old.Until.Before(h.clock.now().Add(-24*time.Hour)) {
			t.Fatal("missing bounded history", scope.role)
		}
		if len(read(caller, scope.actor, scope.occupancy, scope.role, 200, "&command_id="+scope.later.ID.String()).Orders) != 0 {
			t.Fatal("visit disclosed after departure", scope.role)
		}
	}
}
