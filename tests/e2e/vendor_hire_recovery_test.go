package e2e

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// TestVendorHireRecoveryRealProcess brings a hired machine to the customer,
// replaces it when it breaks down, and repairs the damage through an insurer.
func TestVendorHireRecoveryRealProcess(t *testing.T) {
	j := startProviderTest(t, []string{"VENDOR", "ARTISAN"}, "VENDOR_RENTAL")
	customer, _ := j.domainUser(platform.DomainMarketplace, "site-hire@example.test")
	other, _ := j.domainUser(platform.DomainMarketplace, "other-site@example.test")
	_, rule := j.publishRental()
	cover := j.verifyRentalCover()
	policy := j.activateRentalPolicy()
	product := j.publishMower(rule, "MOWER-SITE", false)
	const seller, rentals = providerPrefix + "/vendor", buyerPrefix + "/rentals"
	depot := j.request(j.owner, "POST", seller+"/warehouses", map[string]any{"workspace_id": j.workspace, "name": "Garden depot", "region": "NG-LA", "address": "Warehouse A"}, 201)["id"]
	machine := func(serial string) string {
		t.Helper()
		id := j.request(j.owner, "POST", seller+"/equipment", map[string]any{"product_id": product, "product_version": 1, "warehouse_id": depot, "serial": serial, "rate_unit": "HOUR", "rate_minor": 6000, "minimum_units": 1, "maximum_units": 3, "deposit_minor": 4000, "currency": "NGN", "collection_terms": "Return to original depot", "site_delivery_terms": "Delivered locally by the seller"}, 201)["id"].(string)
		j.request(j.owner, "POST", seller+"/equipment/"+id+"/inspections", map[string]any{"version": 1, "media_id": j.rentalMedia(serial+".png", "IMAGE"), "safe": true, "ends_at": time.Now().UTC().AddDate(0, 0, 9), "detail": "Checked guard, battery and cutting blade"}, 200)
		return id
	}
	first, spare := machine("SITE-1"), machine("SITE-2")

	start, place := time.Now().UTC().Add(40*time.Second).Truncate(time.Second), ids.New()
	b := j.request(customer, "POST", rentals+"/quote", map[string]any{"equipment_id": first, "starts_at": start, "units": 2, "destination_ref": place}, 200)
	rental, digest := b["id"].(string), b["digest"].(string)
	act := func(token, action string, extra map[string]any, want int) map[string]any {
		t.Helper()
		root := rentals
		if token == j.owner {
			root = seller + "/rentals"
		}
		body := map[string]any{"version": b["version"], "digest": digest}
		for k, v := range extra {
			body[k] = v
		}
		v := j.request(token, "POST", root+"/"+rental+"/"+action, body, want)
		if want == 200 && v["id"] == rental {
			b = v
		}
		return v
	}
	act(customer, "reserve", nil, 200)
	act(j.owner, "earnings", nil, 200)
	plan := j.request(customer, "GET", rentals+"/"+rental+"/payment-terms", nil, 200)
	paid := act(customer, "pay", map[string]any{"policy_id": policy, "amount_minor": plan["amount_minor"]}, 200)
	ref := strings.TrimPrefix(paid["checkout_url"].(string), "https://checkout.paystack.test/")
	if !j.paystack.pay(ref, "success") || j.paystack.webhook(t, j.gateway, j.providerAccount, "charge.success", ref).status >= 300 {
		t.Fatal("the charge of the payment double")
	}
	eventually(t, 90*time.Second, "verified charge", func() bool {
		return j.request(customer, "POST", rentals+"/"+rental+"/sync-payment", nil, 200)["state"] == "VERIFIED_SUCCESS"
	})
	j.paymentCommand("transaction-funding", map[string]any{"intent_id": paid["intent_id"], "settlement_ref": j.paystack.settle(ref), "cash_evidence_ref": "test-bank-site", "approvers": []string{"finance-a", "finance-b"}})
	// Reading the payment advanced the record; take the version it has now.
	for _, x := range j.request(customer, "GET", rentals, nil, 200)["items"].([]any) {
		if x.(map[string]any)["id"] == rental {
			b = x.(map[string]any)
		}
	}
	act(customer, "confirm", map[string]any{"payment_quote_id": rental}, 200)

	photo := func(name string) string { t.Helper(); return j.rentalMedia(name+".png", "IMAGE") }
	took := map[string]any{"destination_ref": place, "detail": "Received with no visible damage"}
	act(customer, "receive", took, 409) // nothing was sent yet
	eventually(t, 70*time.Second, "the agreed hire begins", func() bool { return time.Now().After(start) })
	act(j.owner, "dispatch", map[string]any{"media_id": photo("loaded"), "detail": "Inspected and loaded"}, 200)
	act(customer, "receive", map[string]any{"destination_ref": ids.New(), "detail": took["detail"]}, 409)
	act(other, "receive", took, 404)
	if v := act(customer, "receive", took, 200); v["state"] != "OUT" || v["received_at"] == nil {
		t.Fatal("received machine", v)
	}
	broken := map[string]any{"detail": "The blade bent and broke a window"}
	act(other, "breakdown", broken, 404)
	if v := act(customer, "breakdown", broken, 200); v["state"] != "BREAKDOWN" {
		t.Fatal("reported breakdown", v)
	}
	act(customer, "breakdown", broken, 409)
	offer := act(j.owner, "offer-replacement", map[string]any{"equipment_id": spare, "media_id": photo("spare"), "detail": "The same model at the same price"}, 200)["replacement"].(map[string]any)
	swap := map[string]any{"equipment_id": spare, "replacement_digest": strings.Repeat("a", 64)}
	act(customer, "accept-replacement", swap, 409)
	swap["replacement_digest"] = offer["digest"]
	act(other, "accept-replacement", swap, 404)
	if v := act(customer, "accept-replacement", swap, 200); v["state"] != "OUT" || v["current_equipment_id"] != spare || v["digest"] != digest {
		t.Fatal("the swap changed the paid agreement", v)
	}
	act(customer, "accept-replacement", swap, 409)
	j.insurerRepairs(customer, other, rental, cover)
}

// insurerRepairs follows a claim to a repair that the insurer reports and the
// customer disputes, and to a replacement that the customer confirms. The
// insurer is an external party: a signed double speaks for it on loopback.
func (j *providerJourney) insurerRepairs(customer, other, rental, policy string) {
	t := j.t
	t.Helper()
	var done atomic.Bool
	secret := security.RandomBytes(32)
	insurer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 16384))
		var in struct {
			Claim, Policy, Digest string
			FollowUp              *struct{ State, DecisionRef, DisputedWork string }
		}
		if err != nil || r.URL.Path != "/exchange" || !security.VerifyHMACSHA256Hex(secret, raw, r.Header.Get("X-Contract-Signature")) || json.Unmarshal(raw, &in) != nil {
			t.Error("a claim without the signature of the service")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		out := map[string]any{"Claim": in.Claim, "Policy": in.Policy, "Digest": in.Digest, "State": "REPAIR", "DecisionRef": "order-REPAIR", "Detail": "Repair authorised after the inspection."}
		if f := in.FollowUp; f != nil {
			switch {
			case f.State == "DISPUTED":
				out["State"], out["DecisionRef"], out["Detail"] = "REPLACEMENT", "order-REPLACEMENT", "Replacement authorised after the dispute."
			case !done.Load():
				out["State"], out["DecisionRef"] = f.State, f.DecisionRef
			default:
				out["State"], out["DecisionRef"], out["Detail"] = "AWAITING_CONFIRMATION", "report-"+f.State, "The workshop reported completed work."
				out["Work"] = map[string]any{"Authorization": f.DecisionRef, "Reference": "work-" + f.State, "Remedy": f.State, "CompletedAt": time.Now().UTC(), "EvidenceDigest": security.SHA256Hex([]byte(f.State))}
			}
		}
		reply, _ := json.Marshal(out)
		w.Header().Set("X-Contract-Signature", security.HMACSHA256Hex(secret, reply))
		_, _ = w.Write(reply)
	}))
	t.Cleanup(insurer.Close)
	for _, env := range []map[string]string{j.apiEnv[platform.ArtisanService], j.env[platform.ArtisanService]} {
		env["CF_TEST_INSURER_ADDR"] = insurer.Listener.Addr().String()
		env["CF_TEST_INSURER_KEY"] = base64.RawURLEncoding.EncodeToString(secret)
	}
	j.startAPI(platform.ArtisanService)
	j.restartWorker(platform.ArtisanService)

	raw := append([]byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}, []byte(strings.Repeat("w", 1024))...)
	picture := []ids.ID{j.upload(customer, "IMAGE", "window.jpg", "image/jpeg", raw, nil)}
	incident := j.request(customer, "POST", buyerPrefix+"/incidents", map[string]any{"source_kind": "RENTAL", "source_id": rental, "reason": "UNSAFE_WORK", "detail": "The blade broke a window", "occurred_at": time.Now().UTC(), "evidence_media_ids": picture}, 202)["id"]
	claim := buyerPrefix + "/insurance/claims/" + j.request(customer, "POST", buyerPrefix+"/insurance/claims", map[string]any{"incident_id": incident, "policy_id": policy, "requested_remedy": "REPAIR", "detail": "Repair the broken window"}, 202)["id"].(string)
	if v := j.request(customer, "POST", claim+"/refer", map[string]any{"version": 1}, 202); v["state"] != "REFERRED" {
		t.Fatal("referred claim", v)
	}
	read := func() map[string]any { return j.request(customer, "GET", claim, nil, 200) }
	reaches := func(state string) map[string]any {
		t.Helper()
		eventually(t, 100*time.Second, "the insurer's "+state, func() bool { return read()["state"] == state })
		return read()
	}
	// The customer may ask for the insurer's answer, never write it.
	ask := func(from string) {
		t.Helper()
		v := reaches(from)
		j.request(other, "POST", claim+"/record-outcome", map[string]any{"version": v["version"]}, 404)
		j.request(customer, "POST", claim+"/record-outcome", map[string]any{"version": v["version"], "state": "PAID"}, 400)
		done.Store(true)
		j.request(customer, "POST", claim+"/record-outcome", map[string]any{"version": v["version"]}, 202)
	}
	answer := func(action, state string) {
		t.Helper()
		v := reaches("AWAITING_CONFIRMATION")
		work := v["work"].(map[string]any)
		body := map[string]any{"version": v["version"], "confirmation_digest": strings.Repeat("a", 64), "action": action}
		j.request(customer, "POST", claim+"/work-response", body, 409)
		body["confirmation_digest"] = work["confirmation_digest"]
		j.request(other, "POST", claim+"/work-response", body, 404)
		done.Store(false)
		if got := j.request(customer, "POST", claim+"/work-response", body, 202); got["state"] != state {
			t.Fatal("answer to the work", got)
		}
		j.request(customer, "POST", claim+"/work-response", body, 409)
	}
	ask("REPAIR")
	answer("DISPUTE", "DISPUTED")
	ask("REPLACEMENT")
	answer("CONFIRM", "FULFILLED")
	if v := read(); v["payment_receipt"] != nil || v["warranty_preserved"] != true {
		t.Fatal("the confirmed work moved money or a warranty", v)
	}
}
