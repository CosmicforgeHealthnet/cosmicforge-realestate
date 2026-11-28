package e2e

import (
	"bytes"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestPMJ12SaleOfferDiligenceDataRoomClosingRealProcess certifies J12 with
// real processes (Owner source): a Marketplace buyer offers on the owner's
// land; sale authority stays the owner's: without approval the manager is
// refused by PM, and even with the owner's approval of the exact decision and
// a step-up the owner service refuses the manager (no unapproved sale), as
// it does a stage move; the owner accepts and opens due diligence and opens the data room and grants the buyer
// time-bound, purpose-bound access, which an unrelated buyer never gets, and
// revokes it; the manager cannot advance to completion (no unapproved title
// change); the owner records the closing milestones and completes the sale,
// which withdraws the listing.
func TestPMJ12SaleOfferDiligenceDataRoomClosingRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListingOf(t, "j12", "SALE", []string{"property.view", "offers.manage"}, 0)
	tok := m.tok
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

	// No unapproved sale: the manager's acceptance needs the owner's approval and a step-up.
	accept := map[string]any{"sale_id": saleID, "offer_id": idOf(offer), "decision": "ACCEPT", "settlement": "OFF_PLATFORM"}
	if d := p.pmCommand(t, m, "SALE_OFFER", accept, ""); d["state"] == "COMMITTED" {
		t.Fatalf("a sale accepted without the owner: %v", d)
	}
	// Sale authority stays the owner's: even with the owner's approval of the
	// exact decision and a step-up, the owner service refuses the manager.
	p.managerStepUp(t, m)
	if rc := p.pmApprovedReceipt(t, m, "SALE_OFFER", accept, "Accept the J12 buyer's offer"); rc["state"] != "DENIED" {
		t.Fatalf("the owner service must refuse a manager's sale decision: %v", rc)
	}
	if rc := p.pmCommand(t, m, "SALE_CONDITION", map[string]any{"sale_id": saleID, "to": "DUE_DILIGENCE"}, ""); rc["state"] == "COMMITTED" {
		t.Fatalf("a manager advanced the sale: %v", rc)
	}
	p.ownerCommand(tok, sp+"/offers/"+idOf(offer)+"/decision", map[string]any{"decision": "ACCEPT", "settlement": "OFF_PLATFORM"})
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

	// No unapproved title change: the manager cannot complete the sale.
	if r := p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/delegated-commands", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID,
		"action": "SALE_HANDOVER", "payload": map[string]any{"sale_id": saleID, "to": "COMPLETED"}}, ids.New().String()); r.status != 409 || !bytes.Contains(r.body, []byte("APPROVAL_REQUIRED")) {
		t.Fatalf("a manager completing the sale must be refused: %d %s", r.status, r.body)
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
	p.ownerCommand(tok, sp+"/advance", map[string]any{"to": "COMPLETED"})
	if s := p.checked(p.asUser(tok, "GET", "/api/v1/owner/listings/"+m.listingID.String(), nil, ""), 200)["status"]; s != "WITHDRAWN" {
		t.Fatalf("completed sale still listed: %v", s)
	}
}
