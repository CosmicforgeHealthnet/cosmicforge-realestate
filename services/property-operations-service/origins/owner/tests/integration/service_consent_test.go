package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestOwnerServiceConsentAndAmendment(t *testing.T) {
	h := newHarness(t)
	o, co := h.register(true), h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	p := h.createProperty(o, "10 Mandate Lane")
	invite := h.post(o, "/properties/"+p.ID.String()+"/co-owners", map[string]any{"party_role": "CO_OWNER", "email": co.email, "display_name": "Second owner", "share_bps": 4000})
	h.expect(invite, 201, "")
	var party struct{ ID ids.ID }
	invite.data(t, &party)
	h.expect(h.post(co, "/co-owner-invitations/"+party.ID.String()+"/accept", nil), 200, "")
	h.verifyProperty(o, p.ID)
	revision := h.count("SELECT version FROM ownership_records WHERE property_id=$1 AND is_primary", p.ID)
	in := domainkit.SupplyInput{Action: domainkit.ManagedService, Property: p.ID, Terms: domainkit.ManagedTerms{SourceVersion: int64(revision), Listing: ids.New(), Revision: 1, Currency: "NGN", Deadline: h.clock.now().Add(time.Hour), Amount: 9800, Scope: "Repair garden wall", PropertyType: "RESIDENTIAL", Region: "NG-LA"}}
	submit := func() domainkit.SupplyOrder {
		t.Helper()
		r := h.post(o, "/supply/orders", in)
		h.expect(r, 201, "")
		var v domainkit.SupplyOrder
		r.data(t, &v)
		return v
	}
	act := func(v domainkit.SupplyOrder, digest string) result {
		return h.post(o, "/supply/orders/"+v.ID.String()+"/authorize", domainkit.SupplyReview{Version: 1, Action: "AUTHORIZE", Digest: digest})
	}
	consent := func(v domainkit.SupplyOrder) {
		t.Helper()
		var rows []struct{ ID ids.ID }
		h.get(co, "/consents").data(t, &rows)
		if len(rows) != 1 {
			t.Fatal(rows)
		}
		h.expect(h.get(co, "/supply/orders/"+v.ID.String()), 200, "")
		h.expect(h.post(co, "/consents/"+rows[0].ID.String()+"/decision", map[string]any{"decision": "APPROVED"}), 200, "")
	}
	first := submit()
	h.expect(act(first, first.Digest), 403, "")
	consent(first)
	in.Terms.Amount += 200
	in.Terms.Scope = "Repair garden wall and gate"
	revised := submit()
	if first.Digest == revised.Digest || first.ID == revised.ID {
		t.Fatal("changed service terms reused a consent target")
	}
	h.expect(act(revised, revised.Digest), 403, "")
	signed := func() result {
		return h.do(call{method: "GET", path: internal + "/managed-supply/" + revised.ID.String(), as: platform.ArtisanService})
	}
	h.expect(signed(), 404, "")
	consent(revised)
	h.expect(act(revised, first.Digest), 409, "")
	h.expect(act(revised, revised.Digest), 200, "")
	h.expect(act(revised, revised.Digest), 409, "")
	r := signed()
	h.expect(r, 200, "")
	var g domainkit.ManagedGrant
	r.data(t, &g)
	if g.Digest != revised.Digest || g.Terms.Amount != in.Terms.Amount || g.Terms.Scope != in.Terms.Scope {
		t.Fatal("wrong consent digest or terms")
	}
}
