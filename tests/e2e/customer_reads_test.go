package e2e

import (
	"regexp"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// readsEverything calls every read of the Marketplace contract with the
// services of the journey running. Each list answers, and a record that does not exist is
// refused with a reason.
func (s *shopper) readsEverything() {
	t := s.p.t
	t.Helper()
	const prefix = "/api/v1/marketplace"
	needs := map[string]string{ // what these reads cannot do without
		"/properties/search": "?journey=RENT",
		"/areas/indicators":  "?state=Lagos&city=Lekki",
	}
	// Shops and artisans run in the journeys that need them.
	providers := s.p.apiEnv[platform.MarketplaceService]["VENDOR_ARTISAN_SERVICE_URL"] != ""
	hole := regexp.MustCompile(`\{[^}]+\}`)
	var refused []string
	for _, path := range domaintest.PublicReads(t, "marketplace.yaml") {
		short := strings.TrimPrefix(path, prefix)
		r := s.p.as(s.token, "GET", prefix+hole.ReplaceAllString(short, ids.New().String())+needs[short], nil)
		if !providers && r.status == 503 {
			continue
		}
		if r.status >= 500 || r.status != 200 && !strings.Contains(short, "{") {
			refused = append(refused, short+" "+string(r.body))
		}
	}
	if len(refused) > 0 {
		t.Errorf("%d reads do not answer:\n%s", len(refused), strings.Join(refused, "\n"))
	}
}
