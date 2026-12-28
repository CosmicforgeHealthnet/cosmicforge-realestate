package integration

import (
	"testing"
	"time"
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
