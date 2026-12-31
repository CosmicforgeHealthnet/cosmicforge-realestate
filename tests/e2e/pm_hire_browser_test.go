package e2e

import (
	"os"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestPropertyManagerHireBrowserRealProcess(t *testing.T)    { exerciseHireBrowser(t, false) }
func TestPropertyManagerReleaseBrowserRealProcess(t *testing.T) { exerciseHireBrowser(t, true) }
func exerciseHireBrowser(t *testing.T, release bool) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "hire-browser.mjs" {
		t.Skip("different browser scenario")
	}
	j := startProviderTestForSources(t, true, []string{"VENDOR", "ARTISAN"}, "VENDOR_RENTAL")
	p := j.crossEnv
	_, ruleID := j.publishRental()
	j.verifyRentalCover()
	j.activateRentalPolicy()
	product := j.publishMower(ruleID, "MOWER-SELF", false)
	seller := providerPrefix + "/vendor"
	depot := j.request(j.owner, "POST", seller+"/warehouses", map[string]any{"workspace_id": j.workspace, "name": "Garden depot", "region": "NG-LA", "address": "Warehouse A"}, 201)["id"].(string)
	registration := map[string]any{"product_id": product, "product_version": 1, "warehouse_id": depot, "serial": "MOWER-21", "rate_unit": "HOUR", "rate_minor": 6000, "minimum_units": 1, "maximum_units": 3, "deposit_minor": 4000, "currency": "NGN", "collection_terms": "Return to original depot"}
	equipment := j.request(j.owner, "POST", seller+"/equipment", registration, 201)["id"].(string)
	j.request(j.owner, "POST", seller+"/equipment", registration, 409)
	j.request(j.owner, "POST", seller+"/equipment/"+equipment+"/inspections", map[string]any{"version": 1, "media_id": j.rentalMedia("safety.png", "IMAGE"), "safe": true, "ends_at": time.Now().UTC().AddDate(0, 0, 9), "detail": "Checked guard, battery and cutting blade"}, 200)

	b := supplyBusinessProperty(t, p)
	m := newSupplyManager(t, p, b, "equipment@manager.cross", 10060, true)
	pm := m.supplyRequest(t)
	var terms domainkit.ManagedTerms
	var approval ids.ID
	type decision struct {
		ID      ids.ID
		Action  string
		Payload domainkit.ManagedTerms
		Mandate ids.ID `json:"mandate_id"`
		Source  string `json:"mandate_source"`
		Amount  int64  `json:"amount_minor"`
	}
	review := func() string {
		list := dataOf[struct{ Items []decision }](t, pm("GET", "/approval-requests?mandate_id="+m.mandate.String()+"&mandate_source=BUSINESS", nil, 200))
		if len(list.Items) != 1 {
			t.Fatal("expected one rental proposal")
		}
		a := list.Items[0]
		approval = a.ID
		terms = a.Payload
		if a.Mandate != m.mandate || a.Source != "BUSINESS" || a.Action != domainkit.ManagedRental || a.Amount != 10060 || terms.Amount != 10060 || terms.Currency != "NGN" || terms.SourceVersion != m.assignment.Version || terms.Listing.String() != equipment || terms.Revision != 1 || terms.RentalTax != 60 || terms.RentalDeposit != 4000 || terms.Duration != 1 || terms.Start == nil || !terms.Start.After(terms.Deadline) || !terms.Deadline.After(time.Now()) {
			t.Fatal("incorrect hire terms")
		}
		b.stepUp(b.owner)
		b.must(b.owner, "POST", "/manager-approval-requests/"+approval.String()+"/decision", map[string]any{"decision": "APPROVE", "version": 1}, 200)
		eventually(t, 30*time.Second, "single-use equipment approval", func() bool {
			return dataOf[struct{ State string }](t, pm("GET", "/approval-requests/"+approval.String(), nil, 200)).State == "APPROVED"
		})
		return ""
	}
	cancel := func() string {
		type order struct {
			Source struct {
				ID       ids.ID
				Digest   string
				State    string
				Approval ids.ID `json:"approval_request_id"`
				Property ids.ID `json:"property_id"`
			} `json:"source_command"`
			Provider domainkit.ManagedResult
		}
		list := dataOf[struct{ Items []order }](t, pm("GET", "/rentals?mandate_id="+m.mandate.String()+"&mandate_source=BUSINESS", nil, 200))
		if len(list.Items) != 1 {
			t.Fatal("expected one hire")
		}
		row := list.Items[0]
		if row.Source.State != "COMMITTED" || row.Source.Approval != approval || row.Source.Property != b.property || row.Provider.State != "HELD" || row.Provider.Command != row.Source.ID {
			t.Fatal("wrong hire command or property")
		}
		if release {
			list := dataOf[struct{ Items []decision }](t, pm("GET", "/approval-requests?mandate_id="+m.mandate.String()+"&mandate_source=BUSINESS", nil, 200))
			if len(list.Items) != 2 {
				t.Fatal("release requires its own approval")
			}
			a := list.Items[0]
			if a.ID == approval {
				a = list.Items[1]
			}
			d := a.Payload
			if a.Action != domainkit.ManagedReturn || a.Mandate != m.mandate || a.Source != "BUSINESS" || a.Amount != 0 || d.Original == nil || *d.Original != row.Source.ID || d.Currency != "NGN" || d.Amount != 0 || d.SourceVersion != m.assignment.Version || d.Revision != row.Provider.Version || d.Listing != terms.Listing || d.Claim != "" || d.Delivery != "" || d.Scope != "Site access postponed" || !d.Deadline.After(time.Now()) {
				t.Fatal("release not bound to the current reservation")
			}
			b.stepUp(b.owner)
			b.must(b.owner, "POST", "/manager-approval-requests/"+a.ID.String()+"/decision", map[string]any{"decision": "APPROVE", "version": 1}, 200)
			eventually(t, 30*time.Second, "release decision", func() bool {
				return dataOf[struct{ State string }](t, pm("GET", "/approval-requests/"+a.ID.String(), nil, 200)).State == "APPROVED"
			})
			return ""
		}
		if j.checkUnpaidHire(t, b, row.Source.ID, row.Source.Digest, terms, false) != row.Provider.ID {
			t.Fatal("wrong cancellation")
		}
		return ""
	}
	mode := "principal"
	if release {
		mode = "manager"
	}
	runWithCounterparties(t, p.platformEnv, m.email, freeAddr(t), "hire-browser.mjs", []counterparty{{"approve", review}, {"cancel", cancel}}, "PM_TEST_PROPERTY="+b.property.String(), "PM_TEST_MODE="+mode)
}
