package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func providerAssetPath(work string) string {
	return platform.VendorArtisanAPIPrefix + "/artisan/assets/" + work + "/service-history"
}

// Exercise the same signed Provider contract against both source authorities.
// The request ID authorizes the read. An asset ID by itself confers no access.
func exerciseAssignedAsset(t *testing.T, p *platformEnv, artisan, work, request, asset string, source func() response) {
	t.Helper()
	t.Log("J32 assignment-scoped history, part and next service")
	get := func(path string) response { return p.asUser(artisan, "GET", path, nil, "") }
	mustStatus(t, get(providerAssetPath(asset)), 404)
	read := get(providerAssetPath(work))
	mustStatus(t, read, 200)
	current := dataOf[domainkit.AssetHistory](t, read)
	if current.AssetID.String() != asset || current.RequestID.String() != request || current.Serial != "J32-HX-301" || current.Model != "HX-4" || current.WarrantyRef == "" || len(current.History) != 0 {
		t.Fatal("missing source asset or warranty", current)
	}
	due := time.Now().UTC().Truncate(time.Second).AddDate(0, 6, 0)
	report := domainkit.AssetServiceReport{AssetID: current.AssetID, Version: current.Version, Fault: "Leaking joint", Service: "Replaced seal and pressure tested", Checklist: "No leaks after isolation and restart", Part: "Seal", Serial: "SEAL-123", Recommendation: "Check seal and pressure", EstimatedMinor: 5000, NextDue: &due}
	post := func(status int) response {
		t.Helper()
		r := p.asUser(artisan, "POST", platform.VendorArtisanAPIPrefix+"/artisan/jobs/"+work+"/asset-record", report, ids.New().String())
		mustStatus(t, r, status)
		return r
	}
	check := func(r response) {
		t.Helper()
		mustStatus(t, r, 200)
		h := dataOf[domainkit.AssetHistory](t, r)
		if h.JobID != current.JobID || h.AssetID != current.AssetID || h.RecordDigest != report.Digest() || len(h.History) != 1 || h.History[0].Report.Digest() != report.Digest() {
			t.Fatal("changed service history", h)
		}
	}
	check(post(200))
	check(post(200))
	report.Serial = "SEAL-456"
	post(409)
	report.Serial = "SEAL-123"
	check(source())
	check(get(providerAssetPath(work)))
}
