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
	revoked := ids.New()
	var buyer, delegate ids.ID
	q := domainkit.CommerceQuote{ID: ids.New(), Checkout: order, Digest: strings.Repeat("b", 64)}
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" || r.Header.Get("Idempotency-Key") == "" {
			t.Error("unsigned command")
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/delegate-inspection") {
			var d domainkit.DelegatedInspection
			if json.NewDecoder(r.Body).Decode(&d) != nil || d.Permit != permit || d.Shipment != shipment || d.Delegate != delegate || d.Outcome != "ACCEPTED" {
				t.Error("delegate binding")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"shipment_id": shipment, "state": d.Outcome}})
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
	prefix := "/commerce-checkouts/" + order.String()
	send(delegate, prefix+"/delegate", domainkit.PickupAuthority{Shipment: shipment, Delegate: buyer}, 404)
	send(buyer, prefix+"/delegate", domainkit.PickupAuthority{Shipment: shipment, Delegate: ids.New()}, 409)
	send(buyer, prefix+"/delegate", domainkit.PickupAuthority{Shipment: shipment, Delegate: delegate}, 200)
	send(buyer, prefix+"/revoke-delegate", map[string]any{"shipment_id": shipment, "revoke_id": revoked}, 200)
	send(delegate, "/pickup-permits/"+permit.String()+"/inspection", domainkit.PickupInspection{Shipment: shipment, Code: strings.Repeat("b", 16), Outcome: "ACCEPTED"}, 200)
}
