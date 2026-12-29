package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
)

// Confirming availability brings a stale listing back only while the owner's
// identity is still verified. Publishing by hand asks for the same.
func TestOwnerStaleListingNeedsIdentityToReturn(t *testing.T) {
	h := newHarness(t)
	o, l := h.liveListing("14 Return Road")
	h.clock.advance(17 * 24 * time.Hour)
	if _, paused, err := h.app.Service.RunFreshness(t.Context(), 50); err != nil || paused != 1 {
		t.Fatalf("pause %d %v", paused, err)
	}
	_, a := h.login(o, o.device)
	o.apply(a)
	path := "/listings/" + l.ID.String()
	identity := func(expires time.Time) {
		t.Helper()
		if _, err := h.db.Pool.Exec(t.Context(), `UPDATE verification_links SET expires_at=$2 WHERE account_id=$1 AND verification_type='IDENTITY'`, o.id, expires); err != nil {
			t.Fatal(err)
		}
	}
	identity(h.clock.now().Add(-time.Hour))
	h.expect(h.post(o, path+"/confirm-availability", nil), 200, "")
	if got := h.listing(o, l.ID); got.Status != "PAUSED" || got.Availability.LastConfirmedAt == nil {
		t.Fatalf("listing without a current identity: %s, confirmed %v", got.Status, got.Availability.LastConfirmedAt)
	}
	h.expect(h.post(o, path+"/publish", nil), 422, "IDENTITY_VERIFICATION_REQUIRED")
	identity(h.clock.now().Add(24 * time.Hour))
	h.expect(h.post(o, path+"/confirm-availability", nil), 200, "")
	if got := h.listing(o, l.ID); got.Status != "PUBLISHED" {
		t.Fatalf("listing after renewal is %s", got.Status)
	}
}

// A home whose owner changes what was proven leaves the market at once and
// stays away until it is proven again.
func TestOwnerListingLeavesWithItsProof(t *testing.T) {
	h := newHarness(t)
	for name, change := range map[string]func(o *owner, path string){
		"address": func(o *owner, path string) {
			var view usecases.PropertyView
			h.get(o, path).data(t, &view)
			h.expect(h.write(o, "PATCH", path, view.Version, map[string]any{"address": map[string]any{"line1": "77 Elsewhere Road", "city": "Lagos", "state_region": "Lagos", "country_code": "NG"}}), 200, "")
		},
		"co-owner": func(o *owner, path string) {
			co := h.register(true)
			h.secure(o)
			h.expect(h.post(o, path+"/co-owners", map[string]any{"party_role": "CO_OWNER", "email": co.email, "display_name": "Co Owner", "share_bps": 4000}), 201, "")
		},
	} {
		t.Run(name, func(t *testing.T) {
			o, l := h.liveListing("15 " + name + " Road")
			change(o, "/properties/"+l.PropertyID.String())
			got := h.listing(o, l.ID)
			if got.Status != "PAUSED" || got.PauseReason == nil || *got.PauseReason != "AUTHORITY_REVERIFICATION_REQUIRED" {
				t.Fatalf("%s, reason %v", got.Status, got.PauseReason)
			}
			h.expect(h.post(o, "/listings/"+l.ID.String()+"/publish", nil), 422, "PROPERTY_AUTHORITY_UNVERIFIED")
			h.validateEvents(l.ID)
		})
	}
}
