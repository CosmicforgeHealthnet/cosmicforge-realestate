package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestOwnerRFQ(t *testing.T) {
	h := newHarness(t)
	o := h.register(true)
	other := h.register(true)
	co := h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	p := h.createProperty(o, "42 Supply Crescent")
	invite := h.post(o, "/properties/"+p.ID.String()+"/co-owners", map[string]any{"party_role": "CO_OWNER", "email": co.email, "display_name": "Co Owner", "share_bps": 4000})
	h.expect(invite, 201, "")
	var party struct{ ID ids.ID }
	invite.data(t, &party)
	h.expect(h.post(co, "/co-owner-invitations/"+party.ID.String()+"/accept", nil), 200, "")
	h.verifyProperty(o, p.ID)
	revision := int64(h.count("SELECT version FROM ownership_records WHERE property_id=$1 AND is_primary", p.ID))
	now := h.clock.now().UTC()
	seller := ids.New()
	in := usecases.OwnerRFQInput{Property: p.ID, SourceVersion: revision, Region: "NG-LA", Ceiling: 9800, Deadline: now.Add(10 * time.Minute), Sellers: []ids.ID{seller}, Lines: []domainkit.SupplyRFQLine{{Type: ids.New(), Specification: "Approved Portland cement", Unit: "BAG", Quantity: "2", Due: now.Add(2 * time.Hour)}}}
	assets := "/properties/" + p.ID.String() + "/assets"
	added := h.post(o, assets, map[string]any{"asset_type": "GENERATOR", "name": "Backup generator", "model": "BX-45", "serial_number": "GEN-198"})
	h.expect(added, 201, "")
	var asset usecases.AssetView
	added.data(t, &asset)
	in.Replacement = &domainkit.SupplyReplacement{Asset: asset.ID, Version: asset.Version + 1}
	h.expect(h.post(o, "/supply/rfqs", in), 409, "")
	in.Replacement.Version = asset.Version
	r := h.post(o, "/supply/rfqs", in)
	h.expect(r, 201, "")
	var q usecases.OwnerRFQ
	r.data(t, &q)
	g := q.Grant
	if !g.Valid(now) || g.Replacement == nil || *g.Replacement != *in.Replacement || g.Owner == nil || *g.Owner != o.id {
		t.Fatal("invalid owner source")
	}
	root := "/supply/rfqs/" + g.ID.String()
	h.expect(h.get(other, root), 404, "")
	h.expect(h.get(co, root), 200, "")
	decision := usecases.RFQApproval{Version: 1, Digest: g.Digest}
	h.expect(h.post(o, root+"/authorize", decision), 403, "")
	signed := func() result {
		return h.do(call{method: "GET", path: internal + "/procurement/requests/" + g.ID.String(), as: platform.ArtisanService})
	}
	h.expect(signed(), 404, "")
	consent := func() {
		t.Helper()
		var approvals []struct {
			ID       ids.ID
			Decision string
		}
		h.get(co, "/consents").data(t, &approvals)
		for _, a := range approvals {
			if a.Decision == "PENDING" {
				h.expect(h.post(co, "/consents/"+a.ID.String()+"/decision", map[string]any{"decision": "APPROVED"}), 200, "")
				return
			}
		}
		t.Fatal("missing co-owner approval")
	}
	consent()
	h.expect(h.get(co, root), 404, "")
	h.expect(h.post(o, root+"/authorize", decision), 200, "")
	h.expect(h.post(o, root+"/authorize", decision), 409, "")
	h.expect(signed(), 200, "")
	offer := domainkit.SupplyOffer{Award: domainkit.SupplyAwardRef{Request: g.ID, Line: g.Lines[0].ID, Version: 1, Bid: ids.New(), BidVersion: 1}, Seller: seller, Product: ids.New(), Variant: ids.New(), Revision: 1, Unit: "BAG", Quantity: "2", Price: 4700, Tax: 100, Shipping: 100, Brand: "Example", Grade: "42.5", Warranty: "Manufacturer warranty", Detail: "Deliver to source property", Expires: now.Add(8 * time.Minute), Due: g.Lines[0].Due}
	offer.Award.Digest = offer.ComputeDigest()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned supplier call")
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" {
			var req domainkit.SupplyRFQDispatch
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Owner == nil || *req.Owner != o.id || req.Request != g.ID || !req.Organisation.IsZero() || r.Header.Get("Idempotency-Key") != "rfq-"+g.ID.String() {
				t.Error("wrong supplier publication")
			}
			w.WriteHeader(201)
			return
		}
		if r.URL.Path != domainkit.ProcurementPrefix+"/requests/"+g.ID.String() || r.URL.Query().Get("owner_account_id") != o.id.String() || r.URL.Query().Has("organisation_id") {
			t.Error("incorrect request scope")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": domainkit.SupplyRFQStatus{Request: g.ID, Digest: g.Digest, State: "OPEN", Version: 1, Offers: []domainkit.SupplyOffer{offer}}})
	}))
	defer provider.Close()
	var e error
	h.app.Service.Suppliers, e = httpx.NewClient(httpx.ClientConfig{BaseURL: provider.URL, Tokens: h.app.Cfg.Identity.Signer, Audience: string(platform.ArtisanService)})
	if e != nil {
		t.Fatal(e)
	}
	r = h.post(o, root+"/reconcile", map[string]any{"version": 2})
	h.expect(r, 200, "")
	r.data(t, &q)
	if q.State != "PUBLISHED" || q.Supplier == nil || len(q.Supplier.Offers) != 1 || q.Supplier.Offers[0].Award != offer.Award {
		t.Fatal("missing approved offer")
	}
	purchase := domainkit.SupplyInput{Action: domainkit.ManagedPurchase, Property: p.ID, Terms: domainkit.ManagedTerms{SourceVersion: revision, RFQ: &offer.Award, Listing: offer.Product, Revision: offer.Revision, Variant: &offer.Variant, Quantity: offer.Quantity, Unit: offer.Unit, Currency: "NGN", Deadline: offer.Due, Amount: 9700, Tax: 200}}
	h.expect(h.post(o, "/supply/orders", purchase), 409, "")
	purchase.Terms.Amount = 9800
	r = h.post(o, "/supply/orders", purchase)
	h.expect(r, 201, "")
	var pending domainkit.SupplyOrder
	r.data(t, &pending)
	approval := domainkit.SupplyReview{Version: 1, Action: "AUTHORIZE", Digest: pending.Digest}
	path := "/supply/orders/" + pending.ID.String() + "/authorize"
	h.expect(h.post(o, path, approval), 403, "")
	consent()
	h.expect(h.post(o, path, approval), 200, "")
	r = h.do(call{method: "GET", path: internal + "/managed-supply/" + pending.ID.String(), as: platform.ArtisanService})
	h.expect(r, 200, "")
	var grant domainkit.ManagedGrant
	r.data(t, &grant)
	if grant.Terms.RFQ == nil || *grant.Terms.RFQ != offer.Award || grant.Actor != o.id {
		t.Fatal("wrong signed owner approval")
	}
	h.expect(h.post(o, "/supply/orders", purchase), 409, "")
	h.expect(h.write(o, "PUT", assets+"/"+asset.ID.String(), asset.Version, map[string]any{"asset_type": "GENERATOR", "name": "Backup generator", "status": "RETIRED"}), 200, "")
	h.expect(signed(), 409, "")
	h.expect(h.do(call{method: "GET", path: internal + "/managed-supply/" + pending.ID.String(), as: platform.ArtisanService}), 409, "")
}
