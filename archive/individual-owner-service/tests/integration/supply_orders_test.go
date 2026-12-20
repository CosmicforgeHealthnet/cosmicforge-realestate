package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestOwnerSupplyOrder(t *testing.T)        { ownerSupplyOrder(t, false, false) }
func TestOwnerRentalApproval(t *testing.T)     { ownerSupplyOrder(t, true, false) }
func TestOwnerExpiredSupplyGrant(t *testing.T) { ownerSupplyOrder(t, false, true) }
func ownerSupplyOrder(t *testing.T, rental, expired bool) {
	t.Helper()
	h := newHarness(t)
	o := h.register(true)
	other := h.register(true)
	co := h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	p := h.createProperty(o, "3 Supply Crescent")
	invite := h.post(o, "/properties/"+p.ID.String()+"/co-owners", map[string]any{"party_role": "CO_OWNER", "email": co.email, "display_name": "Co Owner", "share_bps": 4000})
	h.expect(invite, 201, "")
	var party struct{ ID ids.ID }
	invite.data(t, &party)
	h.expect(h.post(co, "/co-owner-invitations/"+party.ID.String()+"/accept", nil), 200, "")
	h.verifyProperty(o, p.ID)
	revision := h.count("SELECT version FROM ownership_records WHERE property_id=$1 AND is_primary", p.ID)
	variant := ids.New()
	body := domainkit.SupplyInput{Action: domainkit.ManagedPurchase, Property: p.ID, Terms: domainkit.ManagedTerms{SourceVersion: int64(revision), Listing: ids.New(), Revision: 1, Currency: "NGN", Deadline: h.clock.now().Add(time.Hour), Amount: 9800, Quantity: "2", Unit: "BAG", Variant: &variant}}
	if rental {
		start := body.Terms.Deadline.Add(time.Hour)
		body.Action = domainkit.ManagedRental
		body.Terms = domainkit.ManagedTerms{SourceVersion: int64(revision), Listing: ids.New(), Revision: 1, Currency: "NGN", Deadline: body.Terms.Deadline, Amount: 45400, RentalTax: 400, RentalDeposit: 5000, Start: &start, Duration: 1}
	}
	r := h.post(o, "/supply/orders", body)
	h.expect(r, 201, "")
	var pending domainkit.SupplyOrder
	r.data(t, &pending)
	path := "/supply/orders/" + pending.ID.String()
	h.expect(h.get(other, path), 404, "")
	signed := func() result {
		return h.do(call{method: "GET", path: internal + "/managed-supply/" + pending.ID.String(), as: platform.ArtisanService})
	}
	h.expect(signed(), 404, "")
	decision := domainkit.SupplyReview{Version: 1, Action: "AUTHORIZE", Digest: pending.Digest}
	h.expect(h.post(o, path+"/authorize", decision), 403, "")
	h.expect(h.get(co, path), 200, "")
	var consents []struct{ ID ids.ID }
	h.get(co, "/consents").data(t, &consents)
	if len(consents) != 1 {
		t.Fatal(consents)
	}
	h.expect(h.post(co, "/consents/"+consents[0].ID.String()+"/decision", map[string]any{"decision": "APPROVED"}), 200, "")
	h.expect(h.get(co, path), 404, "")
	h.expect(h.post(o, path+"/authorize", decision), 200, "")
	h.expect(h.post(o, path+"/authorize", decision), 409, "")
	h.expect(signed(), 200, "")
	out := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{Command: pending.ID, ID: ids.New(), State: "RESERVED", Version: 1}, Digest: pending.Digest}
	if rental {
		i := domainkit.SupplyInvoice{Order: out.ID, Command: pending.ID, SourceDigest: pending.Digest, Amount: body.Terms.Amount, Tax: 400, Fee: 800, Currency: "NGN", Policy: ids.New(), Revision: "rental-1", Expires: body.Terms.Deadline, Rental: &domainkit.SupplyRentalTerms{Agreement: strings.Repeat("a", 64), Equipment: body.Terms.Listing, Revision: body.Terms.Revision, Start: body.Terms.Start.UTC().Truncate(time.Microsecond), Units: 1, Rent: 40000, Deposit: 5000}}
		i.Digest = i.ComputeDigest()
		out.State, out.Invoice, out.Version = "PAYMENT_PENDING", &i, 2
	}
	var available atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned supplier call")
		}
		w.Header().Set("Content-Type", "application/json")
		if expired {
			if r.Method != "GET" {
				t.Error("new purchase after approval expiry")
			}
			if !available.Load() {
				w.WriteHeader(503)
				return
			}
		}
		switch r.Method + " " + r.URL.Path {
		case "POST " + domainkit.SupplyPrefix:
			if r.Header.Get("Idempotency-Key") != pending.ID.String() {
				t.Error("unstable provider key")
			}
		case "GET " + domainkit.SupplyPrefix + "/" + pending.ID.String() + "/status":
		default:
			t.Error(r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
	}))
	defer provider.Close()
	var e error
	h.app.Service.Suppliers, e = httpx.NewClient(httpx.ClientConfig{BaseURL: provider.URL, Tokens: h.app.Cfg.Identity.Signer, Audience: string(platform.ArtisanService)})
	if e != nil {
		t.Fatal(e)
	}
	if expired {
		h.clock.advance(2 * time.Hour)
		h.expect(signed(), 403, "")
		for _, phase := range []string{"GRANT_EXPIRED", "GRANT_EXPIRED", "RESERVED", "RESERVED"} {
			available.Store(phase == "RESERVED")
			if _, err := h.db.Pool.Exec(t.Context(), "UPDATE property_supply_orders SET sync_after=now()-interval '1 minute' WHERE id=$1", pending.ID); err != nil {
				t.Fatal(err)
			}
			if err := h.app.Service.ReconcileSupplyOrders(t.Context(), 2); err != nil {
				t.Fatal(err)
			}
			var ok bool
			if err := h.db.Pool.QueryRow(t.Context(), `SELECT state=$2 AND amount_minor=9800 AND approval_id IS NOT NULL AND
  version=CASE WHEN $2='RESERVED' THEN 4 ELSE 3 END AND
  ($2<>'RESERVED' OR projection#>>'{provider,id}'=$3) FROM property_supply_orders WHERE id=$1`, pending.ID, phase, out.ID.String()).Scan(&ok); err != nil || !ok {
				t.Fatal("owner recovery", phase, err)
			}
		}
		return
	}
	r = h.post(o, path+"/reconcile", map[string]any{"version": 2})
	h.expect(r, 200, "")
	var resultOrder domainkit.SupplyOrder
	r.data(t, &resultOrder)
	if rental {
		if resultOrder.Provider == nil || resultOrder.Provider.Invoice == nil || resultOrder.State != "PAYMENT_PENDING" {
			t.Fatal("owner did not observe invoice")
		}
		approval := domainkit.SupplyReview{Version: resultOrder.Version, Action: "PAY", Digest: pending.Digest}
		h.expect(h.post(o, path+"/authorize", approval), 409, "")
		approval.Digest = out.Invoice.Digest
		h.expect(h.post(o, path+"/authorize", approval), 200, "")
		approval.Version++
		approval.Action = "CONFIRM_RENTAL"
		h.expect(h.post(o, path+"/authorize", approval), 409, "")
		var grant domainkit.ManagedGrant
		signed().data(t, &grant)
		if grant.RentalAuthority == nil || grant.RentalAuthority.Principal.IsZero() || grant.RentalAuthority.Intent != nil || grant.Decision != nil {
			t.Fatal("approval alone authorized handover")
		}
		return
	}
	if resultOrder.Provider == nil || resultOrder.Provider.ID != out.ID || resultOrder.State != "RESERVED" {
		t.Fatal(resultOrder)
	}
	h.expect(h.get(o, "/supply/orders?property_id="+p.ID.String()), 200, "")
	h.expect(h.post(o, path+"/authorize", domainkit.SupplyReview{Version: 3, Action: "CANCEL", Digest: pending.Digest, Reason: "Order no longer needed"}), 200, "")
	r = signed()
	h.expect(r, 200, "")
	var g domainkit.ManagedGrant
	r.data(t, &g)
	if g.Decision == nil || g.Decision.Action != "CANCEL" || g.Decision.Version != 1 {
		t.Fatal("missing cancellation")
	}
}
