package e2e

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

// This is a private contract double. No public Karryam protocol or
// credentials are assumed. The request MAC covers the full freight snapshot.
func (c *solarPurchase) attachCarrier(shipment, destination string) *atomic.Int32 {
	t := c.t
	t.Helper()
	var calls atomic.Int32
	secret := security.RandomBytes(32)
	quote, job, proof := ids.New(), ids.New(), ids.New()
	until := time.Now().UTC().Truncate(time.Microsecond).Add(15 * time.Minute)
	carrier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, e := io.ReadAll(io.LimitReader(r.Body, 16384))
		var in struct {
			Terms struct {
				ID          ids.ID `json:"id"`
				Shipment    string `json:"shipment_id"`
				Destination string `json:"destination_ref"`
				Mode        string `json:"mode"`
			}
			Operation, Digest, Key string
			Quote, Job             *ids.ID
		}
		if e != nil || r.URL.Path != "/exchange" || r.Method != "POST" || !security.VerifyHMACSHA256Hex(secret, raw, r.Header.Get("X-Contract-Signature")) || json.Unmarshal(raw, &in) != nil ||
			in.Terms.Mode != "KARRYAM" || in.Terms.Shipment != shipment || in.Terms.Destination != destination || in.Key != in.Terms.ID.String()+":"+in.Operation || len(in.Digest) != 64 {
			t.Error("wrong shipment or carrier authentication")
			w.WriteHeader(403)
			return
		}
		n := calls.Add(1)
		if n == 1 {
			w.WriteHeader(503)
			return
		}
		status := struct {
			ID                ids.ID
			Digest            string
			Version           int64
			State             string
			Quote, Job, Proof *ids.ID
			Fee               int64
			Expires           time.Time
		}{ID: in.Terms.ID, Digest: in.Digest, Quote: &quote, Fee: 2500, Expires: until}
		switch {
		case n <= 3 && in.Operation == "QUOTE" && in.Quote == nil && in.Job == nil:
			status.State, status.Version = "QUOTED", 1
		case n == 4 && in.Operation == "BOOK" && in.Quote != nil && *in.Quote == quote && in.Job == nil:
			status.State, status.Version, status.Job = "BOOKED", 2, &job
		case n >= 5 && n <= 7 && in.Operation == "STATUS" && in.Quote != nil && *in.Quote == quote && in.Job != nil && *in.Job == job:
			status.State, status.Version, status.Job = "DISPATCHED", 3, &job
			// Deliver the previous status twice, then give signed receipt evidence.
			if n == 7 {
				status.State, status.Version, status.Proof = "DELIVERED", 4, &proof
			}
		default:
			t.Error("duplicate booking or out-of-sequence carrier command", n)
			w.WriteHeader(409)
			return
		}
		payload, _ := json.Marshal(status)
		signature := security.HMACSHA256Hex(secret, payload)
		if n == 2 {
			signature = "invalid"
		}
		w.Header().Set("X-Contract-Signature", signature)
		_, _ = w.Write(payload)
	}))
	t.Cleanup(carrier.Close)
	for _, env := range []map[string]string{c.apiEnv[platform.ArtisanService], c.env[platform.ArtisanService]} {
		env["CF_TEST_CARRIER_ADDR"] = carrier.Listener.Addr().String()
		env["CF_TEST_CARRIER_KEY"] = base64.RawURLEncoding.EncodeToString(secret)
	}
	c.startAPI(platform.ArtisanService)
	c.restartWorker(platform.ArtisanService)
	return &calls
}

// exerciseDelivery sends the two paid seller orders via different channels.
// Only scheduling fields are accelerated in the disposable Provider database.
func (c *solarPurchase) exerciseDelivery(first, second solarCompany) {
	t := c.t
	t.Helper()
	root := solarCheckout + "/" + c.id
	db, e := pgx.Connect(t.Context(), c.dbs[platform.ArtisanService])
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close(t.Context())
	update := func(sql, id string) {
		t.Helper()
		tag, e := db.Exec(t.Context(), sql, id)
		if e != nil || tag.RowsAffected() != 1 {
			t.Fatalf("fixture schedule: %v %v", tag, e)
		}
	}
	for i, v := range []solarCompany{first, second} {
		update("UPDATE vendor_pickup_windows SET starts_at=now() WHERE id=$1", c.windows[v.sku])
		path := providerPrefix + "/vendor/orders/" + c.orders[v.sku]
		order := c.request(v.owner, "GET", path, nil, 200)
		version := int(order["version"].(float64))
		line := order["lines"].([]any)[0].(map[string]any)
		pick := map[string]any{"version": version, "line_id": line["id"], "window_id": c.windows[v.sku], "quantity": "1"}
		shipment := c.request(v.owner, "POST", path+"/shipments", pick, 200)["shipment_id"].(string)
		url := providerPrefix + "/vendor/shipments/" + shipment
		post := func(action string, body any, status int) map[string]any {
			t.Helper()
			return c.request(v.owner, "POST", url+"/"+action, body, status)
		}
		post("pack", map[string]int{"version": version + 1}, 200)
		destination := ids.New().String()
		selection := map[string]any{"shipment_id": shipment, "region": "NG-LA", "destination_ref": destination, "mode": "KARRYAM"}
		c.request(c.other, "POST", root+"/delivery", selection, 404)
		var calls *atomic.Int32
		if i == 0 {
			// A missing adapter must not consume the delivery choice.
			c.request(c.buyer, "POST", root+"/delivery", selection, 503)
			selection["mode"] = "VENDOR"
		} else {
			calls = c.attachCarrier(shipment, destination)
		}
		c.request(c.buyer, "POST", root+"/delivery", selection, 201)
		c.request(c.buyer, "POST", root+"/delivery", selection, 409)
		code := []string{"dcefdcefdcefdcef", "cbbacbbacbbacbba"}[i]
		proof := map[string]any{"version": version + 2, "code": code}
		post("record-proof", proof, 409)
		freight := map[string]any{"weight_grams": 50000, "length_mm": 400, "width_mm": 300, "height_mm": 100, "vehicle": "VAN", "handling": "Carry under cover", "restricted": true}
		if i == 0 {
			freight["fee_minor"] = 2500
		}
		post("quote", freight, 409)
		freight["restricted"] = false
		post("quote", freight, 200)
		status := func(state string, version int) {
			t.Helper()
			slip := c.request(v.owner, "GET", url, nil, 200)
			delivery := slip["delivery"].(map[string]any)
			if slip["state"] != "PACKED" || delivery["state"] != state || delivery["version"] != float64(version) {
				t.Fatal("incorrect delivery status", slip)
			}
		}
		wait := func(n int32, state string, version int) {
			t.Helper()
			if n > 1 && n != 4 {
				update("UPDATE vendor_transport_jobs SET next_attempt=now() WHERE shipment_id=$1", shipment)
			}
			eventually(t, 45*time.Second, state+" readback", func() bool {
				if calls.Load() < n {
					return false
				}
				var matched bool
				if e := db.QueryRow(t.Context(), "SELECT state=$2 AND version=$3 FROM vendor_transport_jobs WHERE shipment_id=$1", shipment, state, version).Scan(&matched); e != nil {
					t.Fatal(e)
				}
				return matched
			})
			status(state, version)
		}
		bookVersion := 1
		if i == 1 {
			wait(1, "QUOTING", 1)
			wait(2, "QUOTING", 1)
			wait(3, "QUOTED", 2)
			bookVersion = 2
		}
		post("book", map[string]int{"version": bookVersion, "fee_minor": 2100}, 409)
		post("book", map[string]int{"version": bookVersion, "fee_minor": 2500}, 200)
		post("record-proof", proof, 409)
		if i == 0 {
			post("dispatch", map[string]int{"version": 2}, 200)
			post("delivered", map[string]any{"version": 3, "proof_ref": ids.New()}, 200)
			status("DELIVERED", 4)
		} else {
			wait(4, "BOOKED", 4)
			wait(5, "DISPATCHED", 5)
			wait(6, "DISPATCHED", 5)
			wait(7, "DELIVERED", 6)
		}
		orders := c.request(c.buyer, "GET", root+"/orders", nil, 200)
		view, _ := json.Marshal(orders)
		if !strings.Contains(string(view), `"state":"DELIVERED"`) || strings.Contains(string(view), destination) || strings.Contains(string(view), "proof_ref") {
			t.Fatal("missing tracking or leaked private reference")
		}
		allocation := c.checked(c.signedCall(platform.MarketplaceService, platform.PaymentService, serviceauth.Delegation{}, "GET", "/internal/v1/allocations/"+c.allocation, nil, ""), 200)
		for _, item := range allocation["lines"].([]any) {
			if item.(map[string]any)["released_minor"] != 0.0 {
				t.Fatal("delivery released funds before acceptance")
			}
		}
		post("record-proof", proof, 200)
		check := map[string]any{"shipment_id": shipment, "outcome": "ACCEPTED", "code": "ffffffffffffffff"}
		c.request(c.other, "POST", root+"/inspection", check, 404)
		c.request(c.buyer, "POST", root+"/inspection", check, 409)
		check["code"] = code
		if i == 1 {
			check["outcome"] = "SHORTAGE"
		}
		c.request(c.buyer, "POST", root+"/inspection", check, 200)
		c.request(c.buyer, "POST", root+"/inspection", check, 404)
		if i == 0 {
			v.checkStock("0.000000", "0")
			c.replaceSerial(v, shipment)
		} else {
			v.checkStock("5.000000", "1.000000")
			if c.request(v.owner, "GET", path, nil, 200)["state"] != "EXCEPTION" {
				t.Fatal("shipment shortage hidden")
			}
		}
	}
	t.Log("J20 unavailable carrier fallback, vendor delivery, signed quote/book/tracking replay, recipient checks and shortage")
}

// Serial numbers follow the shipment, never the SKU alone. Costs remain
// private to each owner. A replacement must consume another unit exactly once.
func (c *solarPurchase) replaceSerial(v solarCompany, shipment string) {
	t := c.t
	t.Helper()
	root := solarCheckout + "/" + c.id
	const vendor = providerPrefix + "/vendor/"
	claim := map[string]any{"shipment_id": shipment, "quantity": "1", "batch": "SUN-1", "reason": "DEFECTIVE", "serial": "KIT-300"}
	c.request(c.buyer, "POST", root+"/returns", claim, 404)
	claim["serial"] = "KIT-201"
	id := c.request(c.buyer, "POST", root+"/returns", claim, 200)["id"].(string)
	url := vendor + "returns/" + id
	c.request(v.owner, "POST", url+"/authorize", map[string]int{"version": 1}, 200)
	receive := map[string]any{"version": 2, "quantity": "1", "batch": "SUN-1", "serial": "KIT-300"}
	c.request(v.owner, "POST", url+"/receive", receive, 409)
	receive["serial"] = "KIT-201"
	c.request(v.owner, "POST", url+"/receive", receive, 200)
	c.request(v.owner, "POST", url+"/inspect", map[string]any{"version": 3, "findings": "Isolate defective panel", "disposition": "QUARANTINE"}, 200)
	v.checkStock("0.000000", "0")
	v.lot = c.request(v.owner, "POST", vendor+"inventory/receive", map[string]any{"warehouse_id": v.warehouse, "sku_id": v.sku, "batch": "SUN-2", "serial": "KIT-202", "unit_cost_minor": 74000, "cost_currency": "NGN", "qty": "1", "unit": "PIECE", "owner_ref": "VENDOR"}, 201)["lot_id"].(string)
	readCoverage := func() map[string]any {
		t.Helper()
		r := c.request(c.buyer, "GET", root+"/orders", nil, 200)
		for _, item := range r["orders"].([]any) {
			o := item.(map[string]any)
			if o["id"] == c.orders[v.sku] {
				for _, row := range o["shipments"].([]any) {
					manifest := row.(map[string]any)
					if manifest["id"] == shipment {
						return manifest["warranty"].(map[string]any)
					}
				}
			}
		}
		t.Fatal("missing buyer product warranty")
		return nil
	}
	coverage := readCoverage()
	proof := map[string]any{"version": 4, "batch": "SUN-2", "serial": "KIT-201", "code": "e9e9e9e9e9e9e9e9", "warranty_id": coverage["id"]}
	c.request(v.owner, "POST", url+"/replace", proof, 409)
	proof["serial"] = "KIT-202"
	c.request(v.owner, "POST", url+"/replace", proof, 200)
	delete(proof, "warranty_id")
	proof["version"], proof["return_id"], proof["serial"] = 5, id, "KIT-201"
	c.request(c.buyer, "POST", root+"/replacements", proof, 409)
	proof["serial"] = "KIT-202"
	c.request(c.buyer, "POST", root+"/replacements", proof, 200)
	c.request(c.buyer, "POST", root+"/replacements", proof, 409)
	v.checkStock("0.000000", "0")
	c.request(v.owner, "POST", url+"/request-refund", map[string]int{"version": 6, "amount_minor": 101000}, 404)
	record := c.request(v.owner, "GET", url, nil, 200)
	if record["serial"] != "KIT-201" || record["unit_cost_minor"] != 72000.0 || record["replacement"].(map[string]any)["unit_cost_minor"] != 74000.0 {
		t.Fatal("incorrect return ledger", record)
	}
	orders := c.request(c.buyer, "GET", root+"/orders", nil, 200)
	view, _ := json.Marshal(orders)
	content := string(view)
	if !strings.Contains(content, "KIT-201") || !strings.Contains(content, "KIT-202") || !strings.Contains(content, "REPLACED") || strings.Contains(content, "unit_cost_minor") {
		t.Fatal("buyer replacement absent or private cost exposed")
	}
	t.Log("J21 serialized replacement consumed once, no duplicate refund")
	after := readCoverage()
	items := after["items"].([]any)
	if after["id"] != coverage["id"] || after["ends_at"] != coverage["ends_at"] || after["issuer"] != "WEST" || len(items) != 1 || items[0].(map[string]any)["serial"] != "KIT-202" {
		t.Fatal("unexpected warranty coverage", after)
	}
	v.stepUp()
	workspace := providerPrefix + "/workspaces/" + v.workspace
	version := v.request(v.owner, "GET", workspace, nil, 200)["version"]
	v.request(v.owner, "POST", workspace+"/closure-requests", map[string]any{"version": version, "detail": "Closing shop with outstanding customer warranties"}, 202)
	ticket := map[string]any{"action": "submit", "batch": "SUN-1", "serial": "KIT-201", "warranty_id": coverage["id"], "detail": "Faulty replacement terminal"}
	c.request(c.buyer, "POST", root+"/claims", ticket, 409)
	ticket["batch"] = "SUN-2"
	c.request(c.buyer, "POST", root+"/claims", ticket, 409)
	ticket["serial"] = "KIT-202"
	c.request(c.other, "POST", root+"/claims", ticket, 404)
	ticketID := c.request(c.buyer, "POST", root+"/claims", ticket, 200)["id"].(string)
	c.request(c.buyer, "POST", root+"/claims", ticket, 409)
	decision := vendor + "claims/" + ticketID
	c.request(c.providerJourney.owner, "POST", decision+"/inspect", map[string]any{"version": 1, "detail": "Wrong vendor"}, 404)
	c.request(v.owner, "POST", decision+"/inspect", map[string]any{"version": 1, "detail": "Terminal fault confirmed"}, 200)
	c.request(v.owner, "POST", decision+"/resolve", map[string]any{"version": 2, "detail": "Replace faulty terminal", "remedy": "REPAIR"}, 200)
	c.request(c.buyer, "POST", root+"/claims", map[string]any{"warranty_id": coverage["id"], "action": "accept", "claim_id": ticketID, "version": 3, "detail": "Repair reviewed and accepted"}, 200)
	resolved := readCoverage()["claims"].([]any)[0].(map[string]any)
	if resolved["serial"] != "KIT-202" || resolved["state"] != "ACCEPTED" {
		t.Fatal("missing replacement warranty outcome", resolved)
	}
	t.Log("J22 replacement retained the original term and buyer claim access during closure review")
}
