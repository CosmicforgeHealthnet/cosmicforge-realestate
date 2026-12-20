package e2e

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const artisanCanonicalFixture = "CF_E2E_ARTISAN_CANONICAL_OWNER"

// Opt in the two personal maintenance journeys only. The standalone
// harness continues to sign against the original Owner audience.
func maintenanceSourceFixture() map[string]string {
	if !consolidatePropertyOperations() {
		return nil
	}
	return map[string]string{pmCanonicalFixture: "1", artisanCanonicalFixture: "1"}
}

// POJ-20/41. The first manager's mandate has been revoked. A different
// manager will lose authority while an accepted command is awaiting source
// readback. Neither event may erase the repair or detach its warranty.
func (p *platformEnv) checkMaintenanceContinuity(t *testing.T, m managedListing, alias personalAlias, artisan, other, work string, original map[string]any) func(map[string]any) {
	t.Helper()
	rid := original["id"].(string)
	asset := original["asset_id"].(string)
	job := original["job"].(map[string]any)
	warranty := original["warranty"].(map[string]any)
	source := m.propertyID.String()
	const canonical = "/api/v1/property-operations/personal/properties/"
	denied := mustStatus(t, p.asUser(alias.access, "GET", canonical+source+"/assets", nil, ""), 404)
	if denied.header.Get("X-Canonical-Property-ID") != "" || strings.Contains(string(denied.body), asset) {
		t.Fatal("original property identifier exposed an asset on the canonical route")
	}
	var eventID string
	checkProperty := func(token, prefix, binding string) {
		t.Helper()
		read := func(path string) []map[string]any {
			t.Helper()
			r := mustStatus(t, p.asUser(token, "GET", prefix+path, nil, ""), 200)
			if r.header.Get("X-Canonical-Property-ID") != binding {
				t.Fatal("property alias changed on a maintenance read")
			}
			return dataOf[[]map[string]any](t, r)
		}
		assets := read("/assets")
		if len(assets) != 1 || assets[0]["id"] != asset || assets[0]["property_id"] != source || assets[0]["serial_number"] != "J32-HX-301" {
			t.Fatal("equipment lost its original property or serial number", assets)
		}
		found := 0
		for _, event := range read("/history?limit=100") {
			if event["event_type"] != "MAINTENANCE_COMPLETED" || event["ref_type"] != "maintenance_request" || event["ref_id"] != rid {
				continue
			}
			id, _ := event["id"].(string)
			if id == "" || (eventID != "" && eventID != id) {
				t.Fatal("original completion history changed", event)
			}
			eventID = id
			found++
		}
		if found != 1 {
			t.Fatalf("got %d completion events for one accepted repair", found)
		}
	}
	path := "/api/v1/owner/maintenance/" + rid
	provider := providerAssetPath(work)
	legacy := strings.Replace(provider, platform.VendorArtisanAPIPrefix, "/api/v1/artisan", 1)
	var warrantyRef, digest string
	check := func(state, claim string) {
		t.Helper()
		checkProperty(m.tok, "/api/v1/owner/properties/"+source, "")
		checkProperty(alias.access, canonical+alias.property.String(), alias.property.String())
		history := func(token, url string) {
			t.Helper()
			h := dataOf[domainkit.AssetHistory](t, mustStatus(t, p.asUser(token, "GET", url, nil, ""), 200))
			if h.AssetID.String() != asset || h.RequestID.String() != rid || h.JobID.String() != job["id"] || h.State != "ACCEPTED" ||
				h.WarrantyRef == "" || h.WarrantyState != state || h.CoverageThrough != warranty["ends_on"] || h.ClaimState != claim ||
				h.RecordDigest == "" || len(h.History) != 1 || h.History[0].Report.Digest() != h.RecordDigest {
				t.Fatal("service report or original warranty lost", h)
			}
			if warrantyRef != "" && (warrantyRef != h.WarrantyRef || digest != h.RecordDigest) {
				t.Fatal("warranty or repair evidence changed across aliases")
			}
			warrantyRef, digest = h.WarrantyRef, h.RecordDigest
		}
		history(m.tok, path+"/asset-service")
		for _, url := range []string{provider, legacy} {
			history(artisan, url)
			mustStatus(t, p.asUser(other, "GET", url, nil, ""), 404)
		}
	}
	check("ACTIVE", "")
	p.expireAcceptedCommand(t, m)
	check("ACTIVE", "")
	return func(linked map[string]any) {
		t.Helper()
		if linked["asset_id"] != asset || linked["property_id"] != source || linked["id"] == rid || linked["id"] == nil {
			t.Fatal("warranty claim not attached to the original equipment", linked)
		}
		current := dataMap(t, p.asUser(m.tok, "GET", path, nil, ""), 200)
		accepted := current["job"].(map[string]any)
		w := current["warranty"].(map[string]any)
		if current["id"] != rid || current["status"] != "COMPLETED" || accepted["id"] != job["id"] || accepted["quote_id"] != job["quote_id"] ||
			accepted["provider_ref"] != job["provider_ref"] || accepted["rework_count"] != 1.0 || w["claim_request_id"] != linked["id"] ||
			w["status"] != "CLAIMED" || w["starts_on"] != warranty["starts_on"] || w["ends_on"] != warranty["ends_on"] {
			t.Fatal("warranty claim rewrote the original acceptance", current)
		}
		check("CLAIMED", linked["status"].(string))
		t.Log("POJ-20/41: personal property alias, completed rework and warranty history survived revocation, source expiry and restart")
	}
}
