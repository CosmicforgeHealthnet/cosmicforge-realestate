package e2e

import (
	"bytes"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// J32 continues on the buyer-accepted, released booking. The installer
// offers covered hardware separately from the original labour warranty.
func exerciseServiceWarranty(t *testing.T, p *crossEnv, provider, buyer, other, booking string) {
	t.Helper()
	t.Log("J32 installed part and evidenced revisit")
	base := platform.VendorArtisanAPIPrefix + "/artisan"
	customer := "/api/v1/marketplace/service-warranties"
	issue := base + "/jobs/" + booking + "/service-warranties"
	post := func(token, path string, body any, status int) map[string]any {
		t.Helper()
		return providerRoute(t, p, token, "POST", path, body, status)
	}
	offer := map[string]any{"scope": "PART", "part": "Wall anchor", "serial": "AX-93", "batch": "LOT-10", "terms": "Anchor and fitting labour", "exclusions": "Impact damage", "days": 365, "response_hours": 24, "transferable": true}
	key := ids.New().String()
	grant := p.checked(p.asUser(provider, "POST", issue, offer, key), 200)
	id := grant["id"].(string)
	if repeated := p.checked(p.asUser(provider, "POST", issue, offer, key), 200); repeated["id"] != id || repeated["state"] != "PROPOSED" {
		t.Fatal("changed warranty identity", repeated)
	}
	post(provider, issue, offer, 409)
	action := customer + "/" + id + "/actions"
	approve := map[string]any{"version": 1, "action": "approve"}
	post(other, action, approve, 409)
	post(buyer, action, approve, 200)
	post(provider, base+"/service-warranties/"+id+"/extend", map[string]any{"version": 2, "ends_at": time.Now().UTC().AddDate(2, 0, 0)}, 200)
	post(buyer, action, approve, 409)
	approve["version"] = 3
	post(buyer, action, approve, 200)
	photo := func(token, name string, seed byte) ids.ID {
		raw := append([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, bytes.Repeat([]byte{seed}, 1024)...)
		return p.upload(token, "IMAGE", name+".jpg", "image/jpeg", raw, nil)
	}
	claim := map[string]any{"action": "submit", "version": 4, "detail": "Anchor pulled out from masonry", "media_id": photo(buyer, "anchor", 0x47)}
	fault := post(buyer, action, claim, 200)["id"].(string)
	post(buyer, action, claim, 409)
	inspection := base + "/claims/" + fault
	post(provider, inspection+"/diagnose", map[string]any{"version": 1, "detail": "Loose anchor sleeve"}, 200)
	proof := photo(provider, "anchor-revisit", 0x48)
	post(provider, inspection+"/revisit", map[string]any{"version": 2, "media_id": proof, "occurred_at": time.Now().UTC(), "detail": "Verified pull-out on site and checked masonry"}, 200)
	post(provider, inspection+"/resolve", map[string]any{"version": 3, "detail": "Fit revised anchor and retest", "remedy": "REWORK"}, 200)
	decision := map[string]any{"action": "accept_claim", "version": 4, "claim_id": fault, "claim_version": 4, "detail": "Rework inspected and accepted"}
	post(other, action, decision, 409)
	post(buyer, action, decision, 200)
	for _, view := range []struct{ token, path string }{{provider, base + "/service-warranties"}, {buyer, customer}} {
		entries := providerRoute(t, p, view.token, "GET", view.path, nil, 200)["items"].([]any)
		if len(entries) != 1 {
			t.Fatal("expected one installed part warranty", len(entries))
		}
		w := entries[0].(map[string]any)
		if w["id"] != id || w["serial"] != "AX-93" || w["booking_id"] != booking || w["state"] != "ACTIVE" {
			t.Fatal("warranty readback", w)
		}
		c := w["claims"].([]any)[0].(map[string]any)
		history := c["history"].([]any)
		if c["id"] != fault || c["state"] != "ACCEPTED" || c["remedy"] != "REWORK" || len(history) != 5 || history[2].(map[string]any)["revisit_at"] == nil {
			t.Fatal("claim timeline", c)
		}
	}
}
