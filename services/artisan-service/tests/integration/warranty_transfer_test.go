package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"strings"
	"testing"
	"time"
)

func exerciseWarrantyTransfer(t *testing.T, k *domaintest.Kit, owner, session, other, foreign, shipment ids.ID, buy domainkit.CommerceHoldRequest) {
	ctx := t.Context()
	type body = map[string]any
	expect := func(r domaintest.Response, want int) body {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	post := func(path string, data any, code int) body {
		t.Helper()
		return expect(k.ActorSession(owner, session, "POST", path, ids.New().String(), data), code)
	}
	request := func(actor ids.ID, method, path, key string, data any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: actor}, method, "/vendor-artisan/commerce/"+path, key, data)
	}
	send := func(actor ids.ID, path string, data any, code int) body {
		t.Helper()
		return expect(request(actor, "POST", path, ids.New().String(), data), code)
	}
	code := strings.Repeat("b", 16)
	post("/vendor/shipments/"+shipment.String()+"/record-proof", body{"version": 3, "code": code}, 200)
	send(buy.Buyer, "commitments/inspection", domainkit.BuyerInspection{CommerceHoldRequest: buy, PickupInspection: domainkit.PickupInspection{Shipment: shipment, Code: code, Outcome: "ACCEPTED"}}, 200)
	var wid ids.ID
	var batch string
	if e := k.RT.Pool.QueryRow(ctx, `SELECT w.id,i.batch FROM vendor_product_warranties w JOIN vendor_warranty_items i ON i.warranty_id=w.id WHERE w.shipment_id=$1`, shipment).Scan(&wid, &batch); e != nil {
		t.Fatal(e)
	}
	recipient := ids.New()
	read := func(actor ids.ID, want int) body {
		t.Helper()
		v := request(actor, "GET", "product-warranties/"+wid.String(), "", nil)
		if strings.Contains(string(v.Raw), buy.Buyer.String()) || strings.Contains(string(v.Raw), buy.Checkout.String()) || strings.Contains(string(v.Raw), shipment.String()) {
			t.Fatal("order exposure", string(v.Raw))
		}
		return expect(v, want)
	}
	read(recipient, 404)
	prior := read(buy.Buyer, 200)
	invite := domainkit.BuyerWarrantyInvitation{CommerceHoldRequest: buy, WarrantyInvitation: domainkit.WarrantyInvitation{Warranty: wid, Recipient: recipient, Version: 1}}
	send(other, "warranty-invitations", invite, 404)
	invitation := send(buy.Buyer, "warranty-invitations", invite, 201)
	send(buy.Buyer, "warranty-invitations", invite, 409)
	view := read(recipient, 200)
	if view["access"] != "INVITED" || view["terms_digest"] != invitation["terms_digest"] || view["claims"] != nil {
		t.Fatal(view)
	}
	respond := domainkit.HolderTransfer{Actor: buy.Buyer, Warranty: wid, WarrantyTransfer: domainkit.WarrantyTransfer{ID: ids.MustParse(invitation["invitation_id"].(string)), Terms: invitation["terms_digest"].(string), Decision: "ACCEPT"}}
	send(buy.Buyer, "warranty-transfers", respond, 404)
	respond.Decision = "REVOKE"
	send(buy.Buyer, "warranty-transfers", respond, 200)
	read(recipient, 404)
	invitation = send(buy.Buyer, "warranty-invitations", invite, 201)
	respond.Actor = recipient
	respond.Decision = "ACCEPT"
	respond.ID = ids.MustParse(invitation["invitation_id"].(string))
	send(recipient, "warranty-transfers", respond, 404)
	respond.Terms = invitation["terms_digest"].(string)
	key := ids.New().String()
	for range 2 {
		expect(request(recipient, "POST", "warranty-transfers", key, respond), 200)
	}
	send(recipient, "warranty-transfers", respond, 404)
	read(buy.Buyer, 404)
	current := read(recipient, 200)
	if current["access"] != "BENEFICIARY" || current["ends_at"] != prior["ends_at"] || current["version"] != 2.0 || current["issuer"] != prior["issuer"] {
		t.Fatal(current)
	}
	claim := domainkit.BuyerClaim{CommerceHoldRequest: buy, ClaimInput: domainkit.ClaimInput{Warranty: wid, Action: "submit", Detail: "Broken seam at bottom", Batch: batch}}
	send(buy.Buyer, "claims", claim, 404)
	claim.CommerceHoldRequest = domainkit.CommerceHoldRequest{Buyer: recipient}
	claim.Transfer = &respond.ID
	file := ids.New()
	claim.Evidence = []ids.ID{file, file}
	send(recipient, "claims", claim, 409)
	claim.Evidence = []ids.ID{file}
	cid := ids.MustParse(send(recipient, "claims", claim, 200)["id"].(string))
	var bound ids.ID
	if e := k.RT.Pool.QueryRow(ctx, "SELECT media_id FROM vendor_product_claim_files WHERE claim_id=$1", cid).Scan(&bound); e != nil || bound != file {
		t.Fatal("evidence binding", e)
	}

	route := "/vendor/claims/" + cid.String() + "/"
	post(route+"inspect", body{"version": 1, "detail": "Torn stitching verified"}, 200)
	post(route+"resolve", body{"version": 2, "remedy": "REVISIT", "detail": "Replace seam reinforcement on site"}, 200)
	path := route + "visits"
	offer := body{"action": "OFFER", "claim_version": 3, "starts_at": time.Now().UTC().Add(-time.Minute), "ends_at": time.Now().UTC().Add(time.Hour)}
	expect(k.Actor(owner, "POST", path, ids.New().String(), offer), 403)
	expect(k.ActorSession(other, foreign, "POST", path, ids.New().String(), offer), 404)
	vid := ids.MustParse(post(path, offer, 200)["id"].(string))
	post(path, offer, 409)
	choice := domainkit.HolderVisitChoice{Warranty: wid, Actor: buy.Buyer, VisitChoice: domainkit.VisitChoice{Claim: cid, Visit: vid, Version: 3, Decision: "ACCEPT"}}
	send(buy.Buyer, "warranty-visits", choice, 404)
	completion := body{"action": "COMPLETE", "claim_version": 3, "visit_id": vid, "proof_ref": ids.New()}
	post(path, completion, 409)
	choice.Actor = recipient
	send(recipient, "warranty-visits", choice, 200)
	send(recipient, "warranty-visits", choice, 409)
	claim.Claim, claim.Action, claim.Version, claim.Evidence = &cid, "accept", 3, nil
	claim.Detail = "Repair confirmed"
	send(recipient, "claims", claim, 409)
	post(path, completion, 200)
	post(path, completion, 409)
	if read(recipient, 200)["claims"].([]any)[0].(body)["visits"].([]any)[0].(body)["state"] != "COMPLETED" {
		t.Fatal("missing visit history")
	}
	send(recipient, "claims", claim, 200)
	original := request(buy.Buyer, "GET", "commitments/"+buy.Quote.String()+"/orders?buyer_ref="+buy.Buyer.String()+"&checkout_ref="+buy.Checkout.String()+"&quote_digest="+buy.Digest, "", nil)
	expect(original, 200)
	if strings.Contains(string(original.Raw), cid.String()) || strings.Contains(string(original.Raw), recipient.String()) || strings.Contains(string(original.Raw), file.String()) || !strings.Contains(string(original.Raw), `"transferred":true`) {
		t.Fatal("holder claim disclosed to payer", string(original.Raw))
	}
}
