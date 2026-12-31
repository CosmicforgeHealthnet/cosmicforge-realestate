package e2e

import (
	"os"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Synthetic accounts and an isolated notification receiver only. No
// credentials or provider replies are included in browser diagnostics.
func TestPropertyManagerAccountBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "account-browser.mjs" {
		t.Skip("different browser scenario")
	}
	addr := freeAddr(t)
	p := startCrossPlatformWithDelivery(t, true, "http://"+addr, true)
	email, next := "pm.devices@manager.cross", "pm.updated@manager.cross"
	phone := testPhone(next)
	old, id := p.domainUser(platform.DomainPropertyManager, email)
	var last, replacement string
	runWithCounterparties(t, p.platformEnv, email, addr, "account-browser.mjs", []counterparty{
		{"revoked", func() string {
			if p.as(old, "GET", "/api/v1/property-manager/me", nil).status != 401 {
				t.Fatal("the previous session survived revocation")
			}
			last = p.lastCode(email)
			return id.String()
		}},
		{"security", func() string { return p.freshCode(email, last) }},
		{"phone", func() string { return p.capturedCode(phone) }},
		{"email", func() string { replacement = p.capturedCode(next); return replacement }},
		{"signin", func() string { replacement = p.freshCode(next, replacement); return replacement }},
		{"closure", func() string { return p.freshCode(next, replacement) }},
	}, "PM_TEST_NEXT="+next, "PM_TEST_PHONE="+phone)
}
