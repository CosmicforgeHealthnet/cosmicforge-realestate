package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/customer"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestMixedCheckout(t *testing.T)             { exerciseMixedCheckout(t, false) }
func TestMaintenanceCheckout(t *testing.T)       { exerciseMixedCheckout(t, true) }
func TestInstallationRefundConsent(t *testing.T) { exerciseMixedCheckout(t, false, true) }
func exerciseMixedCheckout(t *testing.T, maintenance bool, review ...bool) {
	var reviewCalls atomic.Int32
	contract, dependency := "SUPPLY_AND_INSTALL", "COLLECT_BEFORE_INSTALL"
	if maintenance {
		contract, dependency = "SUPPLY_AND_MAINTAIN", "COLLECT_BEFORE_MAINTENANCE"
	}
	const goodsCategory = "vendor/electrical-energy-lighting-security/solar-renewable-energy"
	const labourCategory = "artisan/electrical-energy-mechanical-services/solar-backup-power"
	now := time.Now().UTC().Truncate(time.Microsecond)
	sku, hold, pickup, policy, slot, pkg, booking, order := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	wallet, intent, allocation := ids.New(), ids.New(), ids.New()
	var signedBuyer atomic.Value
	var claims, consents atomic.Int32
	workWarranty, productWarranty, handover := ids.New(), ids.New(), ids.New()
	consent := domainkit.WarrantyConsent{ID: handover, Warranty: productWarranty, Accept: true, Terms: strings.Repeat("e", 64)}
	var preview atomic.Pointer[domainkit.CommerceQuote]
	var stored atomic.Pointer[domainkit.OrderGroup]
	var status atomic.Pointer[domainkit.GoodsStatus]
	var lock atomic.Int32
	var committed atomic.Pointer[map[string]any]
	var releaseCalls, evidenceCalls, posted atomic.Int32
	var proof atomic.Value
	var accepted, settled, swapped, reversed atomic.Bool
	lineID, journal := ids.New(), ids.New()
	goodsLine, shipment, goodsJournal := ids.New(), ids.New(), ids.New()
	var acceptedProof atomic.Value
	var goodsCalls atomic.Int32
	report := strings.Repeat("c", 64)
	window := domainkit.PickupGroup{Selected: &pickup, Options: []domainkit.PickupWindow{{ID: pickup, Point: "Solar store", Start: now.Add(time.Hour), End: now.Add(2 * time.Hour)}}}
	if e := json.Unmarshal([]byte(`[{"variant_id":"`+sku.String()+`","quantity":"1","unit":"PIECE"}]`), &window.Items); e != nil {
		t.Fatal(e)
	}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned command")
		}
		reply := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": v}) }
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/combined/checkout"):
			var in domainkit.MixedQuoteRequest
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil || in.Buyer.IsZero() {
				t.Error(e)
			}
			q := domainkit.CommerceQuote{Kind: contract, ID: ids.New(), Checkout: in.Checkout, Currency: "NGN", Amount: 6000, Expires: now.Add(8 * time.Minute),
				Lines: []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Variant: sku, Quantity: "1", Unit: "PIECE"}, Amount: 6000}},
				Visit: &domainkit.MixedVisit{Package: pkg, Version: 1, Dependency: dependency, Booking: booking, Terms: domainkit.BookingTerms{Property: "RESIDENTIAL", Slot: domainkit.ServiceSlot{ID: slot, Start: now.Add(3 * time.Hour)}, Service: domainkit.PublicService{ServiceTerms: domainkit.ServiceTerms{Rate: 4000, Currency: "NGN"}}}}}
			if maintenance {
				q.Categories = map[string]string{sku.String(): goodsCategory, "labour-" + booking.String(): labourCategory}
			}
			raw, _ := json.Marshal(q)
			q.Digest = security.SHA256Hex(raw)
			signedBuyer.Store(in.Buyer)
			preview.Store(&q)
			reply(q)
		case path == "/internal/v1/vendor-artisan/bookings/"+booking.String()+"/claims":
			var b map[string]any
			if e := json.NewDecoder(r.Body).Decode(&b); e != nil || len(b) != 4 || b["warranty_id"] != workWarranty.String() || b["buyer_ref"] != signedBuyer.Load().(ids.ID).String() || b["detail"] != "Installation fault" || b["action"] != "submit" {
				t.Error("wrong workmanship claim", e, b)
			}
			claims.Add(1)
			reply(map[string]any{"id": ids.New(), "warranty_id": workWarranty, "state": "SUBMITTED"})
		case path == "/internal/v1/vendor-artisan/commerce/claims":
			var b domainkit.BuyerClaim
			if e := json.NewDecoder(r.Body).Decode(&b); e != nil || b.Warranty != productWarranty || b.Buyer != signedBuyer.Load() || b.Batch != "kit" || b.Serial != "A101" || b.Checkout != preview.Load().Checkout || b.Quote != preview.Load().ID || b.Digest != preview.Load().Digest {
				t.Error("wrong product claim", e, b)
			}
			claims.Add(1)
			reply(map[string]any{"id": ids.New(), "warranty_id": productWarranty, "state": "SUBMITTED"})
		case path == "/internal/v1/vendor-artisan/commerce/warranty-handover":
			var b domainkit.BuyerWarrantyConsent
			if e := json.NewDecoder(r.Body).Decode(&b); e != nil || b.WarrantyConsent != consent || b.Buyer != signedBuyer.Load() || b.Checkout != preview.Load().Checkout || b.Quote != preview.Load().ID || b.Digest != preview.Load().Digest {
				t.Error("wrong consent", e, b)
			}
			if consents.Add(1) == 1 {
				b.ID = ids.New()
			}
			reply(b.WarrantyConsent)
		case strings.HasSuffix(path, "/commitments/hold"):
			q := preview.Load()
			reply(domainkit.CommerceHold{ID: hold, State: "HELD", Quote: q.ID, Expires: q.Expires})
		case strings.HasSuffix(path, "/pickup"):
			reply(domainkit.PickupPlan{Hold: hold, Expires: preview.Load().Expires, Groups: []domainkit.PickupGroup{window}})
		case strings.HasSuffix(path, "/financial-policies/resolve"):
			var p map[string]any
			_ = json.NewDecoder(r.Body).Decode(&p)
			if p["policy_key"] != "MIXED_GOODS_SERVICES" || p["contract_type"] != contract || p["product"] != "PACKAGE" {
				t.Errorf("wrong scope %v", p)
			}
			p["active"] = true
			p["policy_id"] = policy
			p["version"] = "test-1"
			p["effective_from"] = now.Add(-time.Hour)
			p["schedules"] = []string{"ONE_TIME"}
			rule := func(kind, bearer string, bps int) any {
				return map[string]any{"component": kind, "bearer": bearer, "base": "COMPONENT_GROSS", "rate": map[string]any{"bps": bps, "rounding": "DOWN"}}
			}
			p["component_fees"] = []any{rule("GOODS", "BENEFICIARY", 500), rule("LABOUR", "BENEFICIARY", 100)}
			p["component_taxes"] = []any{rule("LABOUR", "PAYER", 200), rule("GOODS", "PAYER", 100)}
			if maintenance {
				goods := p["component_fees"].([]any)[0].(map[string]any)
				goods["rate"] = map[string]any{"bps": 100, "rounding": "DOWN"}
				goods["category_rates"] = []any{map[string]any{"category_key": goodsCategory, "rate": map[string]any{"bps": 800, "cap_minor": 300, "rounding": "UP"}}}
				labour := p["component_taxes"].([]any)[0].(map[string]any)
				labour["rate"] = map[string]any{"bps": 50, "rounding": "DOWN"}
				labour["category_rates"] = []any{map[string]any{"category_key": labourCategory, "rate": map[string]any{"bps": 200, "rounding": "HALF_UP"}}}
			}
			reply(p)
		case strings.HasSuffix(path, "/orders"):
			if r.Method == "POST" {
				var in domainkit.SellerOrderRequest
				_ = json.NewDecoder(r.Body).Decode(&in)
				if in.Labour == nil || in.Labour.Booking != booking || in.Labour.Fee != 40 || in.Labour.Tax != 80 || in.Lines[0].Fee != 300 || in.Lines[0].Tax != 60 {
					t.Errorf("charges %v", in)
				}
				stored.Store(&domainkit.OrderGroup{Acceptance: in.Acceptance, Terms: in.Terms, Orders: []domainkit.SellerOrder{{ID: order, Version: 3, State: "AWAITING_PAYMENT", EarningsReady: true, Expires: in.Expires, Pickup: []domainkit.PickupGroup{window}, Lines: []domainkit.SellerOrderLine{{ID: ids.New(), Product: preview.Load().Lines[0], Tax: 60, Fee: 300}}}}})
			}
			reply(stored.Load())
		case strings.HasSuffix(path, "/wallets/ensure"):
			reply(map[string]any{"wallet_id": wallet, "domain": "marketplace", "currency": "NGN", "state": "ACTIVE", "legal_entity": "test"})
		case strings.HasSuffix(path, "/locked-quotes"):
			var q map[string]any
			_ = json.NewDecoder(r.Body).Decode(&q)
			lines := q["components"].([]any)
			if len(lines) != 4 || lines[0].(map[string]any)["beneficiary_authority_id"] != order.String() || lines[2].(map[string]any)["beneficiary_authority_id"] != booking.String() || q["amount_minor"] != 10140.0 {
				t.Errorf("wrong components %v", q)
			}
			lock.Add(1)
			committed.Store(&q)
			g := stored.Load()
			status.Store(&domainkit.GoodsStatus{Quote: g.Acceptance, Business: "commerce:" + preview.Load().Checkout.String(), Digest: g.Terms, Amount: 10140, Currency: "NGN", Expires: preview.Load().Expires, Hold: &hold, State: "READY"})
			reply(q)
		case strings.Contains(path, "/goods-commitments/"):
			reply(status.Load())
		case strings.HasSuffix(path, "/payment-intents"):
			var q map[string]any
			_ = json.NewDecoder(r.Body).Decode(&q)
			if q["category"] != "MIXED_GOODS_SERVICES" || q["amount_minor"] != 10140.0 {
				t.Errorf("intent %v", q)
			}
			v := *status.Load()
			v.State = "VERIFIED_SUCCESS"
			v.Intent = &intent
			status.Store(&v)
			reply(v)
		case strings.HasSuffix(path, "/allocations"):
			var a struct {
				Lines []map[string]any `json:"lines"`
			}
			_ = json.NewDecoder(r.Body).Decode(&a)
			if len(a.Lines) != 2 || a.Lines[0]["amount_minor"] != 5700.0 || a.Lines[1]["amount_minor"] != 3960.0 || a.Lines[1]["authority_id"] != booking.String() {
				t.Errorf("allocation %v", a)
			}
			v := *status.Load()
			v.Allocation = &allocation
			status.Store(&v)
			reply(v)
		case strings.HasSuffix(path, "/installation-review"):
			var in domainkit.InstallationReview
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || !in.Confirm || in.Amount != 4080 || in.Booking != booking || r.Header.Get("Idempotency-Key") != "installation-review-"+preview.Load().Checkout.String() {
				t.Error("wrong request", in, err)
			}
			amount := int64(4080)
			if reviewCalls.Add(1) == 1 {
				amount--
			}
			reply(domainkit.InstallationDecision{Return: ids.New(), Checkout: preview.Load().Checkout, Booking: booking, Amount: amount, State: "PENDING_PAYMENT"})
		case strings.Contains(path, "/combined/transactions/"):
			visit, proof := "SUBMITTED", ""
			if accepted.Load() {
				visit, proof = "COMPLETED", report
			}
			reply(map[string]any{"id": preview.Load().Checkout, "booking_id": booking, "booking_state": "CONFIRMED", "visit_state": visit, "payment_state": "VERIFIED_SUCCESS", "allocation_id": allocation, "labour_minor": 4000, "labour_fee_minor": 40, "labour_tax_minor": 80, "accepted_report_digest": proof})
		case strings.HasSuffix(path, "/receipt"):
			authority := booking
			if swapped.Load() {
				authority = order
			}
			reversedAmount := 0
			if reversed.Load() {
				reversedAmount = 1
			}
			line := map[string]any{"line_id": lineID, "component_ref": "labour-" + booking.String(), "amount_minor": 3960, "kind": "BENEFICIARY", "authority_id": authority, "state": "PROTECTED"}
			if posted.Load() > 0 {
				line["state"], line["released_minor"] = "AVAILABLE", 3960
			}
			goods := map[string]any{"line_id": goodsLine, "component_ref": sku, "amount_minor": 5700, "kind": "BENEFICIARY", "authority_id": order, "state": "PROTECTED"}
			reply(map[string]any{"quote": committed.Load(), "collection_state": "VERIFIED_SUCCESS", "settlement_state": "SETTLED", "funding_confirmed": settled.Load(), "reversed_minor": reversedAmount, "intent_id": intent,
				"allocations": []any{map[string]any{"allocation_id": allocation, "quote_id": stored.Load().Acceptance, "intent_id": intent, "policy_id": policy, "lines": []any{line, goods}}}})
		case strings.HasSuffix(path, "/release-evidence"):
			var cmd map[string]any
			if e := json.NewDecoder(r.Body).Decode(&cmd); e != nil {
				t.Error(e)
			}
			if cmd["line_id"] == goodsLine.String() {
				if cmd["evidence_version"] != shipment.String() || cmd["condition"] != "ACCEPTANCE" {
					t.Error("wrong shipment", cmd)
				}
				if !acceptedProof.CompareAndSwap(nil, cmd["evidence_id"]) && acceptedProof.Load() != cmd["evidence_id"] {
					t.Error("proof changed during recovery")
				}
				reply(map[string]any{})
				return
			}
			if cmd["line_id"] != lineID.String() || cmd["condition"] != "ACCEPTANCE" || cmd["evidence_version"] != report {
				t.Error("wrong proof", cmd)
			}
			identity := cmd["evidence_id"].(string)
			if identity == proof.Load() {
				t.Error("expired registration reused")
			}
			proof.Store(identity)
			if evidenceCalls.Add(1) == 1 {
				w.WriteHeader(503)
				reply(nil)
				return
			}
			reply(map[string]any{})
		case strings.HasSuffix(path, "/allocation-releases"):
			var cmd map[string]any
			if e := json.NewDecoder(r.Body).Decode(&cmd); e != nil {
				t.Error(e)
			}
			if cmd["line_id"] == goodsLine.String() {
				if cmd["evidence_ids"].([]any)[0] != acceptedProof.Load() || cmd["amount_minor"] != 5700.0 {
					t.Error("wrong goods release", cmd)
				}
				switch goodsCalls.Add(1) {
				case 1:
					w.WriteHeader(503)
					reply(nil)
					return
				case 2:
					w.WriteHeader(403)
					_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "SOURCE_NOT_AUTHORIZED", "message": "Unavailable"}})
					return
				}
				reply(map[string]any{"journal_id": goodsJournal})
				return
			}
			if cmd["amount_minor"] != 3960.0 || cmd["line_id"] != lineID.String() || cmd["policy_version"] != "test-1" {
				t.Error("wrong labour allocation", cmd)
			}
			if cmd["evidence_ids"].([]any)[0] != proof.Load() {
				t.Error("wrong proof identity")
			}
			switch releaseCalls.Add(1) {
			case 1:
				w.WriteHeader(503)
				reply(nil)
				return
			case 2:
				w.WriteHeader(403)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "STALE_RELEASE_EVIDENCE", "message": "Expired"}})
				return
			case 3:
				posted.Add(1)
				w.WriteHeader(503)
				reply(nil)
				return
			}
			reply(map[string]any{"journal_id": journal})
		default:
			t.Errorf("unexpected call %s", path)
		}
	}))
	defer remote.Close()
	k := domaintest.New(t, platform.MarketplaceService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		client := func(service platform.Service) *httpx.Client {
			c, e := httpx.NewClient(httpx.ClientConfig{BaseURL: remote.URL, Audience: string(service), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
			if e != nil {
				t.Fatal(e)
			}
			return c
		}
		return customer.NewWith(rt, customer.Deps{Artisans: client(platform.ArtisanService), Payment: client(platform.PaymentService), LegalEntity: "test"})
	})
	buyer := k.Account("solar@example.test")
	call := func(path string, data any, want int) map[string]any {
		t.Helper()
		verb, key := "POST", ids.New().String()
		if data == nil {
			verb, key = "GET", ""
		}
		r := k.Actor(buyer, verb, path, key, data)
		if r.Status != want {
			t.Fatalf("%s %d %s", path, r.Status, r.Raw)
		}
		return r.Data()
	}
	offer := call("/combined/quotes", domainkit.MixedSelection{Package: pkg, Version: 1, Slot: slot, Property: "RESIDENTIAL"}, 201)
	id := offer["id"].(string)
	root := "/commerce-checkouts/" + id
	query := "?checkout_id=" + id
	call("/combined/holds"+query, map[string]any{"version": 1, "quote_digest": preview.Load().Digest}, 200)
	terms := call(root+"/terms", nil, 200)
	if terms["amount_minor"] != 10140.0 {
		t.Fatal(terms)
	}
	confirm := call("/combined/confirm"+query, map[string]any{"version": 2, "collect_in_person": true, "digest": terms["digest"]}, 200)
	pay := map[string]any{"acceptance_id": confirm["acceptance_id"], "digest": terms["digest"]}
	call(root+"/orders", pay, 200)
	pay["amount_minor"] = 10140
	pay["authorize_payment"] = false
	call(root+"/pay", pay, 400)
	pay["authorize_payment"] = true
	for range 2 {
		if data := call(root+"/pay", pay, 200); data["state"] != "PAID" {
			t.Fatal(data)
		}
	}
	if lock.Load() != 1 {
		t.Fatal("duplicate payment")
	}
	call("/combined/cancel"+query, map[string]int{"version": 3}, 409)
	if len(review) > 0 {
		path := "/combined/transactions/" + id + "/installation-review"
		in := domainkit.InstallationReview{Booking: booking, Amount: 4080, Confirm: true}
		for _, bad := range []domainkit.InstallationReview{{Booking: order, Amount: 4080, Confirm: true}, {Booking: booking, Amount: 4000, Confirm: true}, {Booking: booking, Amount: 4080}} {
			call(path, bad, 409)
		}
		if reviewCalls.Load() != 0 {
			t.Fatal("unapproved review reached provider")
		}
		call(path, in, 409)
		if d := call(path, in, 202); d["booking_id"] != booking.String() || d["amount_minor"] != 4080.0 {
			t.Fatal(d)
		}
		return
	}
	denied := consent
	denied.Accept = false
	hpath := root + "/warranty-handover"
	call(hpath, denied, 409)
	if r := k.Actor(k.Account("another-warranty@example.test"), "POST", hpath, ids.New().String(), consent); r.Status != 404 {
		t.Fatal("foreign consent", r.Status)
	}
	call(hpath, consent, 409)
	key := ids.New().String()
	for range 2 {
		if r := k.Actor(buyer, "POST", hpath, key, consent); r.Status != 200 || r.Data()["handover_id"] != handover.String() {
			t.Fatal("handover", string(r.Raw))
		}
	}
	input := map[string]any{"coverage_type": "UNSUPPORTED", "action": "submit", "detail": "Installation fault", "warranty_id": workWarranty}
	call(root+"/claims", input, 409)
	input["coverage_type"] = "WORKMANSHIP"
	input["serial"] = "A101"
	call(root+"/claims", input, 409)
	delete(input, "serial")
	call(root+"/claims", input, 200)
	call(root+"/claims", map[string]any{"action": "submit", "detail": "Factory defect", "warranty_id": productWarranty, "batch": "kit", "serial": "A101"}, 200)
	if claims.Load() != 2 || consents.Load() != 2 {
		t.Fatal("duplicate or misrouted claim", claims.Load(), consents.Load())
	}
	path := "/combined/transactions/" + id + "/release"
	release := map[string]any{"booking_id": booking, "amount_minor": 3960, "report_digest": report, "authorize_release": true}
	call(path, release, 409)
	accepted.Store(true)
	call(path, release, 409)
	settled.Store(true)
	if r := k.Actor(k.Account("other-buyer@example.test"), "POST", path, ids.New().String(), release); r.Status != 404 {
		t.Fatal("foreign buyer", string(r.Raw))
	}
	for key, value := range map[string]any{"booking_id": order, "amount_minor": 4000, "report_digest": strings.Repeat("a", 64), "authorize_release": false} {
		previous := release[key]
		release[key] = value
		call(path, release, 409)
		release[key] = previous
	}
	swapped.Store(true)
	call(path, release, 409)
	swapped.Store(false)
	reversed.Store(true)
	call(path, release, 409)
	reversed.Store(false)
	if evidenceCalls.Load() != 0 || releaseCalls.Load() != 0 {
		t.Fatal("premature installer release")
	}
	expire := func(registered bool) {
		t.Helper()
		var id ids.ID
		err := k.RT.Pool.QueryRow(t.Context(), "UPDATE commerce_installation_releases SET expires_at=now()-interval '1 minute' WHERE booking_id=$1 AND evidence_registered=$2 AND journal_ref IS NULL RETURNING evidence_id", booking, registered).Scan(&id)
		if err != nil || proof.Load() != id.String() {
			t.Fatal("wrong recovery marker", err, registered, id, proof.Load())
		}
	}
	call(path, release, 503) // Registration timed out before any release was attempted.
	if releaseCalls.Load() != 0 {
		t.Fatal("registration bypass")
	}
	expire(false)
	call(path, release, 503) // Registered but the release result is unknown.
	expire(true)
	call(path, release, 403) // Exact replay definitively rejected as stale.
	call(path, release, 503) // Payment posted the new proof and lost the reply.
	expire(true)
	for range 2 {
		if r := call(path, release, 200); r["booking_id"] != booking.String() || r["released_minor"] != 3960.0 {
			t.Fatal(r)
		}
	}
	if evidenceCalls.Load() != 3 || releaseCalls.Load() != 4 || posted.Load() != 1 {
		t.Fatal("duplicate installer release")
	}
	// An expired proof with an unknown release result is still the lookup
	// key for the original journal. Retry it through unrelated 4xx responses.
	ship := domainkit.Shipment{ID: shipment, Line: stored.Load().Orders[0].Lines[0].ID, Window: pickup, Quantity: "1", State: "ACCEPTED", Inspected: &now, SellerAmount: 5700}
	warranty := ids.New()
	update := func(state string) {
		v := *stored.Load()
		v.Orders = append([]domainkit.SellerOrder(nil), v.Orders...)
		v.Orders[0].State = "COLLECTED"
		ship.Warranty = &domainkit.ProductWarranty{ID: warranty, State: "ACTIVE", Claims: []domainkit.ProductClaim{{State: state}}}
		v.Orders[0].Shipments = []domainkit.Shipment{ship}
		stored.Store(&v)
	}
	goods := map[string]any{"shipment_id": shipment, "authorize_release": true, "amount_minor": 5700}
	update("SUBMITTED")
	call(root+"/release", goods, 409)
	update("ACCEPTED")
	dispute := domainkit.OrderDispute{ID: ids.New(), Order: order, Line: ship.Line, Version: 1, Reason: "DELIVERY", Created: now}
	setDispute := func(state string) {
		v := *stored.Load()
		v.Orders = append([]domainkit.SellerOrder(nil), v.Orders...)
		v.Orders[0].Lines = append([]domainkit.SellerOrderLine(nil), v.Orders[0].Lines...)
		dispute.State = state
		v.Orders[0].Lines[0].Disputes = []domainkit.OrderDispute{dispute}
		stored.Store(&v)
	}
	for _, state := range []string{"PENDING", "APPEALED", "UPHELD", "PARTIALLY_UPHELD"} {
		setDispute(state)
		call(root+"/release", goods, 409)
	}
	if goodsCalls.Load() != 0 {
		t.Fatal("unresolved line reached Payment")
	}
	dispute.Decision, dispute.Version, dispute.Resolved = "UPHELD", 3, &now
	setDispute("RESOLVED")
	call(root+"/release", goods, 503)
	if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE commerce_goods_releases SET expires_at=now()-interval '1 minute' WHERE shipment_id=$1", shipment); e != nil {
		t.Fatal(e)
	}
	ship.Delivery = &domainkit.DeliveryProgress{State: "DELIVERED"}
	update("ACCEPTED")
	call(root+"/release", goods, 403)
	for range 2 {
		call(root+"/release", goods, 200)
	}
	if goodsCalls.Load() != 3 {
		t.Fatal("goods replay", goodsCalls.Load())
	}
}
