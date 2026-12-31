package integration

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestEveryReadSurvivesMissingServices calls each public read as somebody who
// just registered, while the other services are away. A read may say that a
// service is unavailable; it never fails without a reason. The customer
// journeys make the same calls with every service running.
func TestEveryReadSurvivesMissingServices(t *testing.T) {
	m := newMarket(t)
	who := m.Account("new.customer@example.com")
	hole := regexp.MustCompile(`\{[^}]+\}`)
	reads := domaintest.PublicReads(t, "marketplace.yaml")
	for _, path := range reads {
		r := m.Actor(who, "GET", hole.ReplaceAllString(strings.TrimPrefix(path, "/api/v1/marketplace"), ids.New().String()), "", nil)
		if r.Status >= 500 && r.Status != http.StatusServiceUnavailable {
			t.Errorf("GET %s: %d %s", path, r.Status, r.Raw)
		}
	}
	if len(reads) < 190 {
		t.Fatalf("only %d reads were tried", len(reads))
	}
}
