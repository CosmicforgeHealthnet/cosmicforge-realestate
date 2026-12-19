package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestPickupDelegate(t *testing.T) {
	shipment, order, permit := ids.New(), ids.New(), ids.New()
	warranty, invitation, file, claim, visit := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	terms := strings.Repeat("a", 64)
	revoked := ids.New()
	photo, signature, foreign, unsafe, otherType, buyerPhoto, buyerSignature := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	var buyer, delegate ids.ID
	q := domainkit.CommerceQuote{ID: ids.New(), Checkout: order, Digest: strings.Repeat("b", 64)}
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" || r.Method == "POST" && r.Header.Get("Idempotency-Key") == "" {
			t.Error("unsigned command")
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/warranty-invitations") {
			var d domainkit.BuyerWarrantyInvitation
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil || d.Checkout != order || d.Quote != q.ID || d.Digest != q.Digest || d.Buyer != buyer || d.Recipient != delegate || d.Warranty != warranty {
				t.Error("invitation binding", e)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.WarrantyInvitationAck{WarrantyInvitation: d.WarrantyInvitation, ID: invitation, Terms: terms, Expires: time.Now().UTC().Add(time.Hour)}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/product-warranties/"+warranty.String()) {
			end := time.Now().UTC().Add(24 * time.Hour)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.WarrantyRecord{ProductWarranty: domainkit.ProductWarranty{ID: warranty, State: "ACTIVE"}, Access: "INVITED", Invitation: &invitation, Digest: terms, Expires: &end}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/warranty-transfers") {
			var d domainkit.HolderTransfer
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil || d.Actor != delegate || d.Warranty != warranty || d.ID != invitation || d.Terms != terms {
				t.Error("wrong recipient", e)
				return
			}
			if d.Decision == "DECLINE" {
				d.Decision = "ACCEPT"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/warranty-visits") {
			var d domainkit.HolderVisitChoice
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil || d.Actor != delegate || d.Warranty != warranty || d.Claim != claim || d.Visit != visit {
				t.Error("wrong appointment", e)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/claims") {
			var d domainkit.BuyerClaim
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil || d.Buyer != delegate || d.Warranty != warranty || d.Transfer == nil || *d.Transfer != invitation || len(d.Evidence) != 1 || d.Evidence[0] != file || !d.Checkout.IsZero() {
				t.Error("wrong beneficiary claim", e)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": claim, "state": "SUBMITTED", "warranty_id": warranty}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/warranty-extensions") {
			var d domainkit.BuyerExtensionConsent
			if e := json.NewDecoder(r.Body).Decode(&d); e != nil || d.Checkout != order || d.Quote != q.ID || d.Digest != q.Digest || d.Buyer != buyer || !d.Valid() {
				t.Error("wrong extension authority", e)
				return
			}
			if d.Decision == "DECLINE" {
				d.Decision = "ACCEPT"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": d.ExtensionChoice})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/returns") {
			var d domainkit.BuyerReturn
			if err := json.NewDecoder(r.Body).Decode(&d); err != nil || d.Buyer != buyer || d.Checkout != order || d.Quote != q.ID || d.Collection == nil || d.Collection.Code != "1234567890aaaabc" || !d.Collection.Consent {
				t.Error("wrong return collection", err)
				return
			}
			if d.Shipment != shipment {
				d.Collection.End = d.Collection.End.Add(time.Hour)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": ids.New(), "shipment_id": d.Shipment, "state": "REQUESTED", "collection": domainkit.CollectionStatus{Start: d.Collection.Start, End: d.Collection.End, State: "REQUESTED"}}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/delivery") {
			var d domainkit.BuyerDelivery
			if err := json.NewDecoder(r.Body).Decode(&d); err != nil || d.Buyer != buyer || d.Checkout != order || d.Quote != q.ID || d.Digest != q.Digest || d.Site == nil || !d.Site.Consent || d.Site.Instructions != "Meet at the rear gate" {
				t.Error("wrong site authority", err)
				return
			}
			if d.Shipment != shipment {
				d.Site.Unloading = "VENDOR"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"shipment_id": d.Shipment, "mode": d.Mode, "appointment": d.Site.DeliveryAppointment}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/delegate-inspection") {
			var d domainkit.DelegatedInspection
			if json.NewDecoder(r.Body).Decode(&d) != nil || d.Permit != permit || d.Shipment != shipment || d.Delegate != delegate || d.Outcome != "ACCEPTED" {
				t.Error("delegate binding")
			}
			digest, ok := d.EvidenceDigest(delegate, permit)
			if !ok {
				t.Error("bad delegate evidence")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"shipment_id": shipment, "state": d.Outcome, "evidence_digest": digest}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/inspection") {
			var d domainkit.BuyerInspection
			if json.NewDecoder(r.Body).Decode(&d) != nil || d.Buyer != buyer || d.Checkout != order || d.Photo == nil || *d.Photo != buyerPhoto || d.Signature == nil || *d.Signature != buyerSignature {
				t.Error("customer evidence binding")
			}
			digest, ok := d.EvidenceDigest(buyer, order)
			if !ok {
				t.Error("bad customer evidence")
			}
			if d.Shipment != shipment {
				digest = strings.Repeat("x", 64)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"shipment_id": d.Shipment, "state": d.Outcome, "evidence_digest": digest}})
			return
		}
		var d domainkit.PickupAuthorization
		if json.NewDecoder(r.Body).Decode(&d) != nil || d.Buyer != buyer || d.Quote != q.ID || d.Digest != q.Digest || d.Checkout != order || d.Shipment != shipment {
			t.Error("missing buyer binding")
		}
		status := "ACTIVE"
		if d.Revoke != nil {
			if *d.Revoke != revoked {
				t.Error("wrong permit")
			}
			status = "REVOKED"
		} else if d.Delegate != delegate {
			t.Error("unexpected delegate")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.PickupPermit{ID: func() ids.ID {
			if d.Revoke != nil {
				return revoked
			}
			return permit
		}(), Shipment: shipment, State: status, Expires: time.Now().Add(time.Hour)}})
	}))
	defer vendor.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: vendor.URL, Audience: string(platform.ArtisanService), Tokens: rt.Cfg.Identity.Signer})
		if e != nil {
			t.Fatal(e)
		}
		return customer.NewWith(rt, customer.Deps{Artisans: c})
	})
	buyer = k.Account("buyer@collection.test")
	delegate = k.Account("delegate@collection.test")
	_, e := k.RT.Pool.Exec(t.Context(), `INSERT INTO commerce_checkouts(id,account_id,state,version,lines,quote,hold_ref) VALUES($1,$2,'PAID',3,'[]',$3,$4)`, order, buyer, q, ids.New())
	if e != nil {
		t.Fatal(e)
	}
	send := func(actor ids.ID, path string, body any, expect int) {
		t.Helper()
		r := k.Actor(actor, "POST", path, ids.New().String(), body)
		if r.Status != expect {
			t.Fatalf("%s %d expected %d %s", path, r.Status, expect, r.Raw)
		}
	}
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		id := strings.TrimPrefix(c.Path, "/internal/v1/media/")
		actor, scan, class := delegate, "CLEAN", "IMAGE"
		switch id {
		case foreign.String(), buyerPhoto.String(), buyerSignature.String():
			actor = buyer
		case unsafe.String():
			scan = "PENDING"
		case otherType.String():
			class = "DOCUMENT"
		}
		return 200, map[string]any{"media_id": id, "owner_domain": "marketplace", "owner_type": "USER", "owner_id": actor, "media_class": class, "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": scan}
	}
	prefix := "/commerce-checkouts/" + order.String()
	invite := domainkit.WarrantyInvitation{Warranty: warranty, Recipient: ids.New(), Version: 1}
	send(buyer, prefix+"/warranty-invitations", invite, 409)
	invite.Recipient = delegate
	send(buyer, prefix+"/warranty-invitations", invite, 201)
	benefits := "/product-warranties/" + warranty.String()
	if v := k.Actor(delegate, "GET", benefits, "", nil); v.Status != 200 || v.Data()["access"] != "INVITED" {
		t.Fatal(string(v.Raw))
	}
	choice := domainkit.WarrantyTransfer{ID: invitation, Terms: terms, Decision: "DECLINE"}
	send(delegate, benefits+"/transfer", choice, 409)
	choice.Decision = "ACCEPT"
	send(delegate, benefits+"/transfer", choice, 200)
	remedy := map[string]any{"warranty_id": warranty, "invitation_id": invitation, "action": "submit", "detail": "Faulty equipment", "batch": "B", "evidence_media_ids": []ids.ID{foreign}}
	send(delegate, benefits+"/claims", remedy, 422)
	remedy["evidence_media_ids"] = []ids.ID{file}
	send(delegate, benefits+"/claims", remedy, 200)
	send(delegate, benefits+"/visits", domainkit.VisitChoice{Claim: claim, Visit: visit, Version: 3, Decision: "ACCEPT"}, 200)
	extension := domainkit.ExtensionChoice{Warranty: ids.New(), ExtensionConsent: domainkit.ExtensionConsent{ID: ids.New(), Terms: strings.Repeat("c", 64), Decision: "ACCEPT"}}
	send(delegate, prefix+"/warranty-extensions", extension, 404)
	send(buyer, prefix+"/warranty-extensions", extension, 200)
	extension.Decision = "DECLINE"
	send(buyer, prefix+"/warranty-extensions", extension, 409)
	extension.Decision = "APPROVE"
	send(buyer, prefix+"/warranty-extensions", extension, 409)
	returned := domainkit.ReturnRequest{Shipment: shipment, Reason: "DEFECTIVE", Batch: "abc", Quantity: "1", Collection: &domainkit.ReturnCollection{Start: time.Now().UTC(), End: time.Now().UTC().Add(time.Hour), Pickup: ids.New(), Code: "1234567890aaaabc"}}
	send(buyer, prefix+"/returns", returned, 400)
	returned.Collection.Consent = true
	send(delegate, prefix+"/returns", returned, 404)
	send(buyer, prefix+"/returns", returned, 200)
	returned.Shipment = ids.New()
	send(buyer, prefix+"/returns", returned, 409)
	send(delegate, prefix+"/delegate", domainkit.PickupAuthority{Shipment: shipment, Delegate: buyer}, 404)
	send(buyer, prefix+"/delegate", domainkit.PickupAuthority{Shipment: shipment, Delegate: ids.New()}, 409)
	send(buyer, prefix+"/delegate", domainkit.PickupAuthority{Shipment: shipment, Delegate: delegate}, 200)
	send(buyer, prefix+"/revoke-delegate", map[string]any{"shipment_id": shipment, "revoke_id": revoked}, 200)
	send(delegate, "/pickup-permits/"+permit.String()+"/inspection", domainkit.PickupInspection{Shipment: shipment, Code: strings.Repeat("b", 16), Outcome: "ACCEPTED"}, 200)
	path := "/pickup-permits/" + permit.String() + "/inspection"
	proof := domainkit.PickupInspection{Shipment: shipment, Code: strings.Repeat("b", 16), Outcome: "ACCEPTED", Photo: &photo, Signature: &signature}
	send(delegate, path, proof, 400)
	proof.ConfirmSignature = true
	proof.Signature = &photo
	send(delegate, path, proof, 400)
	for _, media := range []ids.ID{foreign, unsafe, otherType} {
		proof.Signature = &media
		send(delegate, path, proof, 422)
	}
	proof.Signature = &signature
	send(delegate, path, proof, 200)
	proof.Photo, proof.Signature = &buyerPhoto, &buyerSignature
	send(buyer, prefix+"/inspection", proof, 200)
	proof.Shipment = ids.New()
	send(buyer, prefix+"/inspection", proof, 409)
	delivery := domainkit.DeliverySelection{Mode: "VENDOR", Destination: ids.New(), Shipment: shipment, Region: "NG-LA", Site: &domainkit.SiteDelivery{DeliveryAppointment: domainkit.DeliveryAppointment{Start: time.Now().UTC().Add(time.Hour), End: time.Now().UTC().Add(2 * time.Hour), Loading: "VENDOR", Unloading: "RECIPIENT", Payer: "VENDOR"}, Instructions: "Meet at the rear gate"}}
	send(buyer, prefix+"/delivery", delivery, 400)
	delivery.Site.Consent = true
	send(delegate, prefix+"/delivery", delivery, 404)
	send(buyer, prefix+"/delivery", delivery, 201)
	delivery.Shipment = ids.New()
	send(buyer, prefix+"/delivery", delivery, 409)
}
