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

func TestPropertyManagerServiceBrowserRealProcess(t *testing.T)  { exerciseSupplyBrowser(t, false) }
func TestPropertyManagerPurchaseBrowserRealProcess(t *testing.T) { exerciseSupplyBrowser(t, true) }
func exerciseSupplyBrowser(t *testing.T, goods bool) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "hire-browser.mjs" {
		t.Skip("different browser scenario")
	}
	var j *providerJourney
	mode, action, amount := "service", domainkit.ManagedService, int64(150000)
	var listing, sku string
	if goods {
		mode, action, amount = "purchase", domainkit.ManagedPurchase, 101000
		j = startProviderTestForSources(t, true, []string{"VENDOR", "ARTISAN"}, "VENDOR_GOODS", "ARTISAN_SERVICE")
		v := j.solarCompany("DAWN", j.solarRules("VENDOR"), j.solarRules("ARTISAN"))
		listing, sku = v.product, v.sku
	} else {
		j = startProviderTestForSources(t, true, []string{"ARTISAN"}, "ARTISAN_SERVICE", "ARTISAN_RECURRING")
		provider := plumbingJourney{providerJourney: j}
		provider.registerTrade()
		listing = provider.followUp
	}
	p := j.crossEnv
	b := supplyBusinessProperty(t, p)
	m := newSupplyManager(t, p, b, mode+"@manager.cross", amount, false)
	pm := m.supplyRequest(t)
	var approval ids.ID
	review := func() string {
		list := dataOf[struct {
			Items []struct {
				ID      ids.ID
				Action  string
				Payload domainkit.ManagedTerms
				Mandate ids.ID `json:"mandate_id"`
				Source  string `json:"mandate_source"`
				Amount  int64  `json:"amount_minor"`
			}
		}](t, pm("GET", "/approval-requests?mandate_id="+m.mandate.String()+"&mandate_source=BUSINESS", nil, 200))
		if len(list.Items) != 1 {
			t.Fatal("expected one proposal")
		}
		a := list.Items[0]
		terms := a.Payload
		if a.Mandate != m.mandate || a.Source != "BUSINESS" || a.Action != action || a.Amount != amount || terms.Amount != amount || terms.Currency != "NGN" || terms.Listing.String() != listing || terms.SourceVersion != m.assignment.Version || terms.Revision != 1 || !terms.Deadline.After(time.Now()) {
			t.Fatal("incorrect listing, version or amount")
		}
		if goods {
			if terms.Variant == nil || terms.Variant.String() != sku || terms.Unit != "PIECE" || terms.Quantity != "1" || terms.Tax != 1000 {
				t.Fatal("incorrect purchase details")
			}
		} else if terms.Region != "NG-LA" || terms.PropertyType != "RESIDENTIAL" || terms.Scope != "Repair damaged pipe on site" {
			t.Fatal("incorrect service approval terms")
		}
		approval = a.ID
		b.stepUp(b.owner)
		b.must(b.owner, "POST", "/manager-approval-requests/"+approval.String()+"/decision", map[string]any{"decision": "APPROVE", "version": 1}, 200)
		eventually(t, 30*time.Second, "supply approval", func() bool {
			return dataOf[struct{ State string }](t, pm("GET", "/approval-requests/"+approval.String(), nil, 200)).State == "APPROVED"
		})
		return ""
	}
	book := func() string {
		list := dataOf[struct {
			Items []struct {
				Source struct {
					ID       ids.ID
					State    string
					Approval ids.ID `json:"approval_request_id"`
					Property ids.ID `json:"property_id"`
				} `json:"source_command"`
				Provider domainkit.ManagedResult
			}
		}](t, pm("GET", "/orders?mandate_id="+m.mandate.String()+"&mandate_source=BUSINESS", nil, 200))
		if len(list.Items) != 1 {
			t.Fatal("expected one supply command")
		}
		row := list.Items[0]
		if row.Source.State != "COMMITTED" || row.Source.Approval != approval || row.Source.Property != b.property || row.Provider.Command != row.Source.ID || row.Provider.ID.IsZero() {
			t.Fatal("incorrect supply command binding")
		}

		if goods {
			if row.Provider.State != "RESERVED" {
				t.Fatal("expected stock reservation")
			}
			j.request(j.owner, "POST", providerPrefix+"/vendor/managed-supply/"+row.Provider.ID.String()+"/dispatch", map[string]any{"version": row.Provider.Version, "quantity": "1", "reference": "REPAIR-234"}, 200)
			return ""
		}
		job := providerPrefix + "/artisan/job-requests/" + row.Provider.ID.String()
		j.request(j.owner, "POST", job+"/assess", map[string]any{"version": 1, "detail": "Reviewed the leaking section of pipe"}, 200)
		estimate := domainkit.JobEstimate{Scope: "Repair damaged pipe on site", Exclusions: "Structural work", Warranty: "30 days", WarrantyDays: 30, Start: time.Now().UTC().Add(5 * time.Hour), Duration: 60, Zone: "Africa/Lagos", Until: time.Now().UTC().Add(30 * time.Minute), Lines: []domainkit.QuoteItem{{Kind: "LABOUR", Description: "Repair leaking pipe", Unit: "hours", Quantity: 1, Rate: 100000}}}
		j.request(j.owner, "POST", job+"/quotes", map[string]any{"version": 2, "estimate": estimate}, 200)
		b.stepUp(b.owner)
		b.stepUp(b.approver)
		path := "/supply/orders/" + row.Source.ID.String()
		reconcile := func(state string) domainkit.SupplyOrder {
			t.Helper()
			var ord domainkit.SupplyOrder
			eventually(t, 35*time.Second, "read "+state+" order", func() bool {
				ord = dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "GET", path, nil, 200))
				if ord.State != state {
					r := b.call(b.owner, "POST", path+"/reconcile", map[string]any{"version": ord.Version})
					if r.status == 409 {
						return false
					}
					ord = dataOf[domainkit.SupplyOrder](t, mustStatus(t, r, 200))
				}
				return ord.State == state && ord.Provider != nil && ord.Provider.ID == row.Provider.ID
			})
			return ord
		}
		ord := reconcile("QUOTED")
		if ord.Provider.Quote == nil || ord.Provider.Quote.Total != 100000 {
			t.Fatal("missing or incorrect service quote")
		}
		q := ord.Provider.Quote
		decision := map[string]any{"version": ord.Version, "action": "ACCEPT_QUOTE", "digest": q.Digest}
		b.must(b.owner, "POST", path+"/approve", decision, 403)
		op := map[string]any{"supply_order_id": row.Source.ID, "digest": q.Digest, "decision": "ACCEPT_QUOTE", "version": ord.Version}
		amount := int64(q.Total)
		decision["approval_id"] = b.approval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", "", &amount, "NGN", op, "COMPANY", b.owner.org)
		b.must(b.owner, "POST", path+"/approve", decision, 200)
		if reconcile("ACCEPTED").Provider.Booking == nil {
			t.Fatal("missing booking")
		}
		return ""
	}
	runWithCounterparties(t, p.platformEnv, m.email, freeAddr(t), "hire-browser.mjs", []counterparty{{"approve", review}, {"book", book}}, "PM_TEST_PROPERTY="+b.property.String(), "PM_TEST_MODE="+mode)
}
