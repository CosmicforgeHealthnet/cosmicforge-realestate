package integration

import (
	"bytes"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/originfixture"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// PS-25 and PS-J18, owner half: a policy asks for proof, missing or
// withdrawn proof keeps or takes the listing down, and a transfer ends the
// access that the former owner gave.
func TestPS25PublicationProofAndPassportAccess(t *testing.T) {
	h := newHarness(t)
	o, l := h.liveListing("12 Passport Close")
	originfixture.Canonical(t, h.db)
	pro := originfixture.NewProfessionals(t, h.app.Cfg.Identity.Signer)
	h.app.Service.Projects = pro.Client
	home := passport.Property{Source: platform.DomainIndividualOwner, ID: l.PropertyID}
	base := "/properties/" + l.PropertyID.String() + "/passport"
	publish := "/listings/" + l.ID.String() + "/publish"
	sweep := func(status string) {
		t.Helper()
		if err := h.app.Service.RunListingProof(t.Context(), 50); err != nil {
			t.Fatal(err)
		}
		if got := h.listing(o, l.ID); got.Status != status {
			t.Fatalf("listing is %s, want %s", got.Status, status)
		}
	}

	// Without a policy nothing changes for the listing.
	sweep("PUBLISHED")
	policy := originfixture.Policy(t, h.db.Pool, passport.Policy{Source: string(home.Source), Category: l.TransactionType, Requirements: []passport.Requirement{{Code: "TITLE_SEARCH", AnyOf: []string{"TITLE_REPORT"}, MaxAgeDays: 365}}}, h.clock.now())
	sweep("PAUSED")
	h.expect(h.post(o, publish, nil), 422, "LISTING_NOT_PUBLISHABLE")

	// Professional Services down: unknown is not proof.
	pro.Down = true
	if r := h.post(o, publish, nil); r.status < 500 {
		t.Fatalf("published without a reading: %d %s", r.status, r.body)
	}
	pro.Down = false

	id := pro.Offer(home, "TITLE_REPORT", h.clock.now().Add(-time.Hour))
	pro.Offer(passport.Property{Source: home.Source, ID: ids.New()}, "TITLE_REPORT", h.clock.now())
	offers := h.get(o, base+"/offers")
	h.expect(offers, 200, "")
	if n := bytes.Count(offers.body, []byte(`"report_id"`)); n != 1 {
		t.Fatalf("%d offers: %s", n, offers.body)
	}
	stranger := h.register(true)
	h.expect(h.get(stranger, base), 404, "")
	accept := map[string]any{"version": 1, "action": "ACCEPT", "visibility": "PUBLIC", "reason": "Search matches our deed"}
	h.expect(h.post(stranger, base+"/components/"+id.String()+"/decide", accept), 404, "")
	h.expect(h.post(o, base+"/components/"+id.String()+"/decide", accept), 200, "")
	h.expect(h.post(o, publish, nil), 200, "")
	var eligible int
	if err := h.db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM property_operations.passport_decisions WHERE listing_id=$1 AND policy_id=$2 AND eligible AND jsonb_array_length(components)=1`, l.ID, policy.ID).Scan(&eligible); err != nil || eligible != 1 {
		t.Fatalf("decisions %d %v", eligible, err)
	}

	// The public view names no one and nothing private; the owner sees all.
	for audience, private := range map[string]bool{"PUBLIC": false, "BUYER": true, "OWNER": true} {
		v, err := passport.Read(t.Context(), h.db.Pool, home, audience, h.clock.now())
		if err != nil || len(v.Components) != 1 || !v.Components[0].Verified {
			t.Fatalf("%s view %+v %v", audience, v, err)
		}
		c := v.Components[0]
		if (c.Issuer != "" && c.Title != "" && c.ManifestDigest != "" && bytes.Contains(v.Sections, []byte("verified_at"))) != private || !private && (c.Issuer+c.Title+c.ManifestDigest != "" || !c.ReportID.IsZero()) {
			t.Fatalf("%s view shows %+v %s", audience, c, v.Sections)
		}
	}

	// A new blocking finding reaches the listing and its public event.
	originfixture.Deliver(t, h.db.Pool, pro.Change(id, func(c *passport.Component) { c.Standing = "BLOCKING" }))
	sweep("PAUSED")
	var paused int
	if err := h.db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM outbox_events WHERE event_type='listing.paused.v1' AND payload::text LIKE '%PROOF_REQUIRED%'`).Scan(&paused); err != nil || paused != 2 {
		t.Fatalf("paused events %d %v", paused, err)
	}
	h.expect(h.post(o, publish, nil), 422, "LISTING_NOT_PUBLISHABLE")
	// A second good report does not hide the finding.
	other := pro.Offer(home, "TITLE_REPORT", h.clock.now())
	h.expect(h.post(o, base+"/components/"+other.String()+"/decide", accept), 200, "")
	h.expect(h.post(o, publish, nil), 422, "LISTING_NOT_PUBLISHABLE")
	originfixture.Deliver(t, h.db.Pool, pro.Change(id, func(c *passport.Component) { c.Standing = "SUPERSEDED" }))
	h.expect(h.post(o, publish, nil), 200, "")
	sweep("PUBLISHED")
	// An older event changes nothing.
	late := pro.Change(other, func(c *passport.Component) { c.Standing = "WITHDRAWN" })
	pro.Change(other, func(c *passport.Component) { c.Standing = "CURRENT" })
	if err := passport.Sync(t.Context(), h.db.Pool, pro.Client, home); err != nil {
		t.Fatal(err)
	}
	originfixture.Deliver(t, h.db.Pool, late)
	sweep("PUBLISHED")

	// Limited access ends by revocation and by transfer.
	grant := func() passport.Grant {
		t.Helper()
		r := h.post(o, base+"/grants", map[string]any{"grantee_domain": "marketplace", "grantee_id": ids.New(), "purpose": "Due diligence before an offer", "expires_at": h.clock.now().Add(48 * time.Hour)})
		h.expect(r, 201, "")
		var g passport.Grant
		r.data(t, &g)
		return g
	}
	h.expect(h.post(o, base+"/grants", map[string]any{"grantee_domain": "marketplace", "grantee_id": ids.New(), "purpose": "Far too long", "expires_at": h.clock.now().AddDate(1, 0, 0)}), 400, "")
	first := grant()
	grant()
	h.expect(h.post(o, base+"/grants/"+first.ID.String()+"/revoke", nil), 200, "")
	buyer := h.register(true)
	h.secure(o)
	h.verifyIdentity(buyer)
	_, a := h.login(o, o.device)
	o.apply(a)
	r := h.post(o, "/properties/"+l.PropertyID.String()+"/ownership-transfer", map[string]any{"case_type": "TRANSFER", "to_email": buyer.email, "reason": "Sale completed off-platform"})
	h.expect(r, 201, "")
	var tv struct {
		ID ids.ID `json:"id"`
	}
	r.data(t, &tv)
	h.completeTransfer(t, o, stranger, buyer, l.PropertyID.String(), tv.ID)
	h.expect(h.get(o, base), 404, "")
	list := h.get(buyer, base+"/grants")
	h.expect(list, 200, "")
	if !bytes.Contains(list.body, []byte("PROPERTY_TRANSFERRED")) || bytes.Contains(list.body, []byte(`"ended_at":null`)) {
		t.Fatalf("grants of the former owner: %s", list.body)
	}
	h.expect(h.get(buyer, base), 200, "")
}
