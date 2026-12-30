package e2e

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"os"
	"testing"
)

func TestPropertyManagerRecoveryBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "recovery-browser.mjs" {
		t.Skip("different browser scenario")
	}
	addr := freeAddr(t)
	p := startCrossPlatformWithStorage(t, true, "http://"+addr)
	r := &recovery{domain: platform.DomainPropertyManager, lost: "ada@manager.cross", next: "ada.replaced@manager.cross"}
	old, id := p.domainUser(r.domain, r.lost)
	r.account = id.String()
	decide := p.recoveryReviewer(t)
	runWithCounterparties(t, p.platformEnv, r.next, addr, "recovery-browser.mjs", []counterparty{
		{"review", func() string {
			if p.as(old, "GET", "/api/v1/property-manager/me", nil).status != 200 {
				t.Fatal("starting recovery denied active session")
			}
			decide(r, "VERIFIED")
			return ""
		}},
		{"completed", func() string {
			if p.as(old, "GET", "/api/v1/property-manager/me", nil).status != 401 {
				t.Fatal("old session survived completed recovery")
			}
			return r.account
		}},
	}, "PM_TEST_PREVIOUS="+r.lost)
}
