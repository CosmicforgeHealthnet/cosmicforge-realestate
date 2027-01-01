package e2e

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestPropertyManagerSaleBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "sale-browser.mjs" {
		t.Skip("different browser scenario")
	}
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListingOf(t, "pmrecommend", "SALE", []string{"property.view", "offers.manage"}, 0)
	tok := m.tok
	mustStatus(t, p.ifMatch(tok, "PUT", "/api/v1/owner/properties/"+m.propertyID.String()+"/land-terms", 0, map[string]any{
		"permitted_uses": []string{"HORTICULTURE", "STORAGE"}, "lease_type": "GROUND_LEASE", "max_lease_years": 25, "restoration_required": true, "restoration_terms": "Remove temporary sheds at expiry", "sublease_allowed": false, "access_rights": "North road only", "development_obligations": []map[string]any{{"description": "Install perimeter drainage", "deadline_months": 12}},
	}), 200)
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }
	title := p.upload(t, tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("certificate of occupancy "))
	buyer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}

	offer := p.checked(p.actor(platform.MarketplaceService, buyer, "POST", "/sale-offers", map[string]any{"listing_id": m.listingID, "buyer_display_name": "TEST buyer",
		"amount_minor": 9000000000, "currency": "NGN", "financing": "CASH", "proof_of_funds_ref": "TEST source proof only"}), 201)
	var sales []map[string]any
	p.asUser(tok, "GET", "/api/v1/owner/transactions/sales?property_id="+m.propertyID.String(), nil, "").data(t, &sales)
	if len(sales) != 1 {
		t.Fatalf("sales %v", sales)
	}
	saleID := idOf(sales[0])
	sp := "/transactions/sales/" + saleID

	verify := func(status string, want int) {
		var sales []map[string]any
		p.asUser(tok, "GET", "/api/v1/owner/transactions/sales?property_id="+m.propertyID.String(), nil, "").data(t, &sales)
		if len(sales) != 1 || sales[0]["id"] != saleID || sales[0]["status"] != status {
			t.Fatal("owner sale changed unexpectedly", status)
		}
		var commands struct {
			Items []map[string]any `json:"items"`
		}
		p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/delegated-commands?mandate_id="+m.mandateID+"&mandate_source=OWNER", nil, "").data(t, &commands)
		if len(commands.Items) != want {
			t.Fatal("unexpected command count", len(commands.Items))
		}
		for _, c := range commands.Items {
			r, ok := c["result"].(map[string]any)
			if c["state"] != "COMMITTED" || !ok || r["state"] != "RECOMMENDATION_RECORDED" || r["owner_action_required"] != true || r["sale_id"] != saleID {
				t.Fatal("expected only a recorded recommendation")
			}
		}
	}
	review := func(action string) string {
		var pending map[string]any
		testkit.Eventually(t, 30*time.Second, func() bool {
			var list []map[string]any
			p.asUser(m.tok, "GET", "/api/v1/owner/manager-approval-requests?property_id="+m.propertyID.String(), nil, "").data(t, &list)
			for _, a := range list {
				if a["action"] == action && a["state"] == "PENDING" {
					pending = a
				}
			}
			return pending != nil
		}, "owner approval missing for %s", action)
		terms := pending["payload"].(map[string]any)

		if terms["sale_id"] != saleID || terms["intent"] != "RECOMMENDATION" {
			t.Fatal("unexpected authority request")
		}
		if action == "SALE_OFFER" && (terms["decision"] != "ACCEPT" || terms["offer_id"] != idOf(offer) || terms["amount_minor"] != float64(9000000000) || terms["currency"] != "NGN") {
			t.Fatal("unbound offer terms")
		}
		if action == "SALE_HANDOVER" && terms["to"] != "COMPLETED" {
			t.Fatal("unexpected handover terms")
		}
		id := idOf(pending)
		p.checked(p.asUser(m.tok, "POST", "/api/v1/owner/manager-approval-requests/"+id+"/decision", map[string]any{"decision": "APPROVE", "version": pending["version"]}, ids.New().String()), 200)
		testkit.Eventually(t, 30*time.Second, func() bool {
			return dataMap(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/approval-requests/"+id, nil, ""), 200)["state"] == "APPROVED"
		}, "missing approval readback")
		return ""
	}

	accept := func() string {
		verify("OFFERING", 1)
		p.ownerCommand(tok, sp+"/offers/"+idOf(offer)+"/decision", map[string]any{"decision": "ACCEPT", "settlement": "OFF_PLATFORM"})
		return ""
	}
	diligence := func() string {
		verify("OFFER_ACCEPTED", 2)
		p.ownerCommand(tok, sp+"/advance", map[string]any{"to": "DUE_DILIGENCE"})
		// The owner's data room: purpose- and time-bound access for this buyer only.
		p.ownerCommand(tok, sp+"/data-room", nil)
		p.ownerCommand(tok, sp+"/data-room/documents", map[string]any{"media_id": title, "category": "TITLE", "title": "TEST title reference"})
		room := p.ownerCommand(tok, sp+"/data-room/grants", map[string]any{"grantee_domain": "marketplace", "grantee_ref_id": buyer.ActorID, "grantee_label": "TEST buyer",
			"purpose": "sale.due_diligence", "categories": []string{"TITLE"}, "expires_in_days": 1})
		doc := idOf(room["documents"].([]any)[0].(map[string]any))
		download := "/data-rooms/" + idOf(room) + "/documents/" + doc + "/download-url"
		p.checked(p.actor(platform.MarketplaceService, buyer, "POST", download, nil), 200)
		if r := p.actor(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}, "POST", download, nil); r.status != 404 {
			t.Fatalf("an unrelated buyer read the title: %d", r.status)
		}
		p.ownerCommand(tok, sp+"/data-room/grants/"+idOf(room["grants"].([]any)[0].(map[string]any))+"/revoke", nil)
		if r := p.actor(platform.MarketplaceService, buyer, "POST", download, nil); r.status != 404 {
			t.Fatalf("a revoked grant kept access: %d", r.status)
		}

		p.ownerCommand(tok, sp+"/advance", map[string]any{"to": "CONTRACTING"})
		p.ownerCommand(tok, sp+"/advance", map[string]any{"to": "CONDITIONS_PENDING"})
		for _, code := range []string{"SURVEY_CHARTING", "PURCHASE_AGREEMENT", "BALANCE_PAYMENT", "STATE_CONSENT", "POSSESSION_HANDOVER"} {
			p.ownerCommand(tok, sp+"/milestones", map[string]any{"code": code, "action": "EVIDENCE", "evidence_media_ids": []ids.ID{title}})
			if code == "BALANCE_PAYMENT" {
				p.checked(p.actor(platform.MarketplaceService, buyer, "POST", sp+"/customer-action", map[string]any{"action": "CONFIRM_MILESTONE", "milestone_code": code}), 200)
			}
		}
		p.ownerCommand(tok, sp+"/advance", map[string]any{"to": "CLOSING"})

		return ""
	}
	finish := func() string {
		verify("CLOSING", 3)
		p.ownerCommand(tok, sp+"/advance", map[string]any{"to": "COMPLETED"})
		if s := p.checked(p.asUser(tok, "GET", "/api/v1/owner/listings/"+m.listingID.String(), nil, ""), 200)["status"]; s != "WITHDRAWN" {
			t.Fatalf("completed sale still listed: %v", s)
		}

		return ""
	}
	runWithCounterparties(t, p, m.mgrEmail, freeAddr(t), "sale-browser.mjs", []counterparty{
		{"review-offer", func() string { return review("SALE_OFFER") }}, {"accept", accept}, {"diligence", diligence},
		{"review-handover", func() string { return review("SALE_HANDOVER") }}, {"complete", finish},
	}, "PM_TEST_PROPERTY="+m.propertyID.String())
}
