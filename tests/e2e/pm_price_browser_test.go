package e2e

import (
	"os"
	"testing"
	"time"
)

// Publish the second price without replacing the service or changing the
// term. Only the owner signs through the counterpart gateway.
func TestPropertyManagerPriceBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "price-browser.mjs" {
		t.Skip("different browser scenario")
	}
	p := startOwnerPlatformOpts(t, map[string]string{pmCanonicalFixture: "1"}, true, true, true)
	p.managerFeePolicy(t)
	m := p.activeManagedAgreement(t, "reprice", map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 5000000})
	email := dataMap(t, m.pm("GET", "/me", nil), 200)["email"].(string)
	path := "/agreements/" + m.agreementID
	agreement := func() map[string]any { return dataMap(t, m.pm("GET", path, nil), 200) }
	original := agreement()
	runWithCounterparties(t, p, email, freeAddr(t), "price-browser.mjs", []counterparty{
		{"published", func() string {
			if g := agreement(); g["digest"] != original["digest"] || g["open_amendment_id"] != nil {
				t.Fatal("publication changed signed agreement")
			}
			return time.Now().UTC().Format("2006-01-02")
		}},
		{"reject", func() string {
			if g := agreement(); g["digest"] != original["digest"] || g["open_amendment_id"] != nil {
				t.Fatal("rejection changed the agreement")
			}
			if amendment := firstItem(t, m.pm("GET", path+"/amendments", nil)); amendment == nil || amendment["state"] != "REJECTED" {
				t.Fatal("missing rejected proposal")
			}
			return ""
		}},
		{"sign", func() string {
			g := agreement()
			if g["digest"] != original["digest"] || g["open_amendment_id"] == nil {
				t.Fatal("missing open amendment or premature effect")
			}
			route := "/amendments/" + g["open_amendment_id"].(string)
			amendment := func() map[string]any { return dataMap(t, m.pm("GET", path+route, nil), 200) }
			proposal := amendment()
			changes := proposal["changes"].([]any)
			a := proposal["acceptances"].([]any)
			if len(changes) != 1 || changes[0] != "PRICE" || proposal["requested_by_party"] != "MANAGER" || len(a) != 1 || a[0].(map[string]any)["party"] != "MANAGER" || a[0].(map[string]any)["digest"] != proposal["digest"] {
				t.Fatal("wrong amendment or signature")
			}
			pr := proposal["proration"].(map[string]any)
			if pr["credit_minor"] != float64(5000000) || pr["charge_minor"] != float64(5200000) || pr["adjustment_minor"] != float64(200000) {
				t.Fatal("unexpected price adjustment")
			}
			accept := "/manager-agreements/" + m.agreementID + route + "/accept"
			if r := m.owner("POST", accept, map[string]any{"digest": original["digest"]}); r.status < 400 {
				t.Fatal("original signature applied to new terms")
			}
			dataMap(t, m.owner("POST", accept, map[string]any{"digest": proposal["digest"]}), 200)
			eventually(t, 90*time.Second, "effective price amendment", func() bool { return amendment()["state"] == "EFFECTIVE" })
			latest := agreement()
			if latest["digest"] != proposal["digest"] || latest["state"] != "ACTIVE" || latest["ends_on"] != original["ends_on"] || latest["terms"].(map[string]any)["price"].(map[string]any)["total_minor"] != float64(5200000) {
				t.Fatal("new price was not effective with original term")
			}
			return ""
		}},
		{"extra", func() string {
			g := agreement()
			var found int
			for _, row := range dataMap(t, m.pm("GET", "/fees", nil), 200)["items"].([]any) {
				ob := row.(map[string]any)
				if ob["charge_type"] != "ADDITIONAL_SERVICE" {
					continue
				}
				found++
				if ob["agreement_id"] != m.agreementID || ob["agreement_version_id"] != g["current_version_id"] || ob["amount_minor"] != float64(250050) || ob["currency"] != "NGN" || ob["state"] != "AWAITING_APPROVAL" {
					t.Fatal("unapproved service fee diverged")
				}
			}
			if found != 1 {
				t.Fatalf("expected one additional fee, got %d", found)
			}
			return ""
		}},
		{"retire", func() string {
			g := agreement()
			if g["state"] != "ACTIVE" || g["version_number"] != float64(3) || g["terms"].(map[string]any)["price"].(map[string]any)["total_minor"] != float64(5200000) {
				t.Fatal("retiring published charges changed signed terms")
			}
			if pkg := firstItem(t, m.pm("GET", "/packages", nil)); pkg == nil || pkg["state"] != "RETIRED" {
				t.Fatal("package was not retired")
			}
			return ""
		}},
		{"notice", func() string {
			g := agreement()
			if g["state"] != "ACTIVE" || g["termination_requested_by"] != "MANAGER" || g["termination_effective_on"] != time.Now().UTC().AddDate(0, 0, 30).Format("2006-01-02") {
				t.Fatal("notice should leave access subject to the source during the notice period")
			}
			return g["termination_effective_on"].(string)
		}},
	})
}
