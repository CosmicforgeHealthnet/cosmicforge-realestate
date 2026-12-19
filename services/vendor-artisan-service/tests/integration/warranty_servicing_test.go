package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestWarrantyServicing(t *testing.T) { exerciseCatalogue(t, nil, nil, true) }

// Continue the collected serialized replacement through a full closure,
// including the original inspection, repair, appeal and replacement history.
func exerciseServicing(t *testing.T, original *domaintest.Kit, verify string, revoked *atomic.Bool, seller, successor, origin, warranty ids.ID, buy domainkit.CommerceHoldRequest, order string) {
	type body = map[string]any
	var approval atomic.Value
	var held, blocked atomic.Bool
	authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned authority read")
		}
		var d body
		switch {
		case r.URL.Path == "/internal/v1/cases" && r.Method == "POST":
			if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
				t.Error(err)
				return
			}
			if d["kind"] != "PRIVACY_REQUEST" || d["source_reference"] != r.Header.Get("Idempotency-Key") {
				t.Error("wrong approval request", d)
			}
			d["id"], d["version"], d["source_service"], d["state"], d["outcome"] = ids.New(), 3, "artisan-service", "DECIDED", "APPROVED"
			d["proposed_by"], d["decided_by"] = ids.New(), ids.New()
			approval.Store(d)
		case r.URL.Path == "/internal/v1/cases/by-source":
			d = approval.Load().(body)
			if r.URL.Query().Get("reference") != d["source_reference"] {
				t.Error("wrong approval read")
			}
		case r.URL.Path == "/internal/v1/vendor-artisan/holds":
			d = body{"subject_ref": r.URL.Query().Get("subject_ref"), "held": held.Load()}
		case r.URL.Path == "/internal/v1/provider-clearance/"+seller.String():
			d = body{"account_id": seller, "vendor_blocked": blocked.Load(), "artisan_blocked": false}
		default:
			t.Error("unexpected authority", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body{"data": d})
	}))
	defer authority.Close()
	t.Setenv("ADMIN_SERVICE_URL", authority.URL)
	t.Setenv("PAYMENT_SERVICE_URL", authority.URL)
	t.Setenv("VERIFICATION_SERVICE_URL", verify)
	k := *original
	k.RT.Cfg.Loader = config.New()
	k.App = usecases.New(k.RT)
	k.Server = httptest.NewServer(k.RT.Handler(k.App))
	defer k.Server.Close()
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	assert := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if e := k.RT.Pool.QueryRow(ctx, sql, args...).Scan(&ok); e != nil || !ok {
			t.Fatal(sql, e)
		}
	}
	expect := func(r domaintest.Response, want int) body {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	sessions := map[ids.ID]ids.ID{seller: ids.New(), successor: ids.New()}
	for actor, session := range sessions {
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, actor)
	}
	post := func(actor ids.ID, path string, in body) domaintest.Response {
		return k.ActorSession(actor, sessions[actor], "POST", path, ids.New().String(), in)
	}
	const base = "/vendor-artisan/commerce/"
	asBuyer := func(buyer ids.ID, method, path, key string, in any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, method, base+path, key, in)
	}
	readWarranty := func() body {
		t.Helper()
		path := "commitments/" + buy.Quote.String() + "/orders?buyer_ref=" + buy.Buyer.String() + "&checkout_ref=" + buy.Checkout.String() + "&quote_digest=" + buy.Digest
		d := expect(asBuyer(buy.Buyer, "GET", path, "", nil), 200)
		return d["orders"].([]any)[0].(body)["shipments"].([]any)[0].(body)["warranty"].(body)
	}
	prior := readWarranty()
	expect(asBuyer(buy.Buyer, "POST", "warranty-invitations", ids.New().String(), domainkit.BuyerWarrantyInvitation{CommerceHoldRequest: buy, WarrantyInvitation: domainkit.WarrantyInvitation{Warranty: warranty, Version: 1, Recipient: ids.New()}}), 409)
	if prior["id"] != warranty.String() || prior["handover"] != nil {
		t.Fatal(prior)
	}
	var target ids.ID
	var version int
	if e := k.RT.Pool.QueryRow(ctx, "SELECT id,(SELECT version FROM provider_workspaces WHERE id=$1) FROM provider_workspaces WHERE created_by=$2", origin, successor).Scan(&target, &version); e != nil {
		t.Fatal(e)
	}
	// Let unrelated unaccepted offers lapse. Never modify a hold, return or claim.
	exec("UPDATE vendor_commerce_quotes q SET expires_at=now()-interval '1 second' WHERE NOT EXISTS(SELECT FROM vendor_checkout_holds h WHERE h.quote_id=q.id)")
	req := "/privacy/requests/" + expect(post(seller, "/workspaces/"+origin.String()+"/closure-requests", body{"version": version, "detail": "Closing this shop"}), 202)["id"].(string)
	sweep := func() body {
		t.Helper()
		exec("UPDATE provider_privacy_requests SET next_check=now() WHERE resolved_at IS NULL")
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
		return expect(k.Actor(seller, "GET", req, "", nil), 200)
	}
	if d := sweep(); d["reason"] != "OPEN_COMMITMENTS" || len(d["commitments"].([]any)) != 1 {
		t.Fatal("unexpected blockers", d)
	}
	hid := expect(post(seller, req+"/handovers", body{"resource_id": warranty, "kind": "WARRANTY", "successor_workspace_id": target}), 201)["id"].(string)
	offered := k.Actor(successor, "GET", "/privacy/handovers", "", nil)
	if offered.Status != 200 || len(offered.Items()) != 1 || strings.Contains(string(offered.Raw), "KIT-101") || strings.Contains(string(offered.Raw), buy.Buyer.String()) {
		t.Fatal(string(offered.Raw))
	}
	conditions := offered.Items()[0].(body)["warranty"].(body)
	if conditions["terms"] != prior["terms"] || conditions["issuer"] != prior["issuer"] {
		t.Fatal(conditions)
	}
	digest := conditions["terms_digest"].(string)
	ack := "/privacy/handovers/" + hid + "/decide"
	expect(post(successor, ack, body{"accept": true}), 409)
	expect(post(successor, ack, body{"accept": true, "terms_digest": strings.Repeat("0", 64)}), 409)
	expect(post(successor, ack, body{"accept": true, "terms_digest": digest}), 200)
	if d := sweep(); d["state"] != "BLOCKED" {
		t.Fatal("acknowledgment discharged warranty", d)
	}
	proposal := readWarranty()["handover"].(body)
	if proposal["terms_digest"] != digest || proposal["handover_id"] != hid || proposal["servicing_name"] == "" {
		t.Fatal(proposal)
	}
	consent := domainkit.BuyerWarrantyConsent{CommerceHoldRequest: buy, WarrantyConsent: domainkit.WarrantyConsent{ID: ids.MustParse(hid), Warranty: warranty, Terms: digest, Accept: true}}
	accept := func(key string) domaintest.Response {
		return asBuyer(buy.Buyer, "POST", "warranty-handover", key, consent)
	}
	expect(asBuyer(ids.New(), "POST", "warranty-handover", ids.New().String(), consent), 404)
	consent.Digest = strings.Repeat("b", 64)
	expect(accept(ids.New().String()), 404)
	consent.Digest = buy.Digest
	consent.Accept = false
	expect(accept(ids.New().String()), 404)
	consent.Accept = true
	held.Store(true)
	expect(accept(ids.New().String()), 409)
	held.Store(false)
	revoked.Store(true)
	expect(accept(ids.New().String()), 409)
	revoked.Store(false)
	exec("UPDATE provider_category_grants SET state='WITHDRAWN' WHERE workspace_id=$1", target)
	expect(accept(ids.New().String()), 409)
	exec("UPDATE provider_category_grants SET state='ACTIVE' WHERE workspace_id=$1", target)
	// A timely claim arriving after the invitation freezes the handover.
	dispute := domainkit.BuyerClaim{CommerceHoldRequest: buy, Serial: "KIT-101", ClaimInput: domainkit.ClaimInput{Action: "submit", Warranty: warranty, Detail: "Inspect the delivered seal", Batch: "fresh"}}
	raise := func() domaintest.Response { return asBuyer(buy.Buyer, "POST", "claims", ids.New().String(), dispute) }
	priorClaim := ids.MustParse(expect(raise(), 200)["id"].(string))
	expect(accept(ids.New().String()), 404)
	if readWarranty()["handover"] != nil {
		t.Fatal("proposal active during a claim")
	}
	prefix := "/vendor/claims/" + priorClaim.String() + "/"
	expect(post(successor, prefix+"inspect", body{"version": 1, "detail": "Inspection before transfer"}), 404)
	expect(post(seller, prefix+"inspect", body{"version": 1, "detail": "Confirmed seal defect"}), 200)
	expect(post(seller, prefix+"resolve", body{"version": 2, "remedy": "REPAIR", "detail": "Seal repair"}), 200)
	dispute.Action, dispute.Version, dispute.Claim = "accept", 3, &priorClaim
	expect(raise(), 200)
	assert("SELECT NOT EXISTS(SELECT FROM vendor_warranty_servicing)")
	key := ids.New().String()
	for range 2 {
		expect(accept(key), 200)
	}
	expect(accept(ids.New().String()), 404)
	assert("SELECT NOT EXISTS(SELECT FROM provider_communication_resources WHERE kind='WARRANTY' AND resource_id=$1)", warranty)
	assert("SELECT count(*)=1 AND bool_and(workspace_id=$2) FROM provider_open_commitments WHERE kind='WARRANTY' AND resource_id=$1", warranty, target)
	next := sweep()
	if next["state"] != "READY" {
		t.Fatal(next)
	}
	closeShop := func() domaintest.Response { return post(seller, req+"/complete", body{"version": next["version"]}) }
	blocked.Store(true)
	expect(closeShop(), 409)
	blocked.Store(false)
	revoked.Store(true)
	expect(closeShop(), 409)
	revoked.Store(false)
	assert("SELECT closed_at IS NULL FROM provider_workspaces WHERE id=$1", origin)
	expect(closeShop(), 200)
	assert("SELECT closed_at IS NOT NULL FROM provider_workspaces WHERE id=$1", origin)
	after := readWarranty()
	for _, k := range []string{"id", "issuer", "terms", "starts_at", "ends_at"} {
		if after[k] != prior[k] {
			t.Fatal("term changed", k, after[k], prior[k])
		}
	}
	if after["handover"] != nil || after["servicing_name"] != proposal["servicing_name"] {
		t.Fatal(after)
	}
	wc := domainkit.BuyerClaim{CommerceHoldRequest: buy, Serial: "KIT-101", ClaimInput: domainkit.ClaimInput{Action: "submit", Warranty: warranty, Detail: "Replacement split after closure", Batch: "fresh"}}
	submit := func() domaintest.Response { return asBuyer(buy.Buyer, "POST", "claims", ids.New().String(), wc) }
	cid := expect(submit(), 200)["id"].(string)
	assert("SELECT count(*)=1 AND bool_and(workspace_id=$2) FROM provider_open_commitments WHERE kind='WARRANTY_CLAIM' AND resource_id=$1", cid, target)
	assert("SELECT count(*)=1 AND bool_and(n.recipient_id=$2 AND n.workspace_id=$3) FROM provider_activity_notices n JOIN outbox_events e ON e.event_id=n.event_id WHERE e.aggregate_id=$1", cid, successor, target)
	successorList := k.Actor(successor, "GET", "/vendor/warranties?workspace_id="+target.String(), "", nil)
	if successorList.Status != 200 || !strings.Contains(string(successorList.Raw), cid) || !strings.Contains(string(successorList.Raw), "KIT-101") || strings.Contains(string(successorList.Raw), priorClaim.String()) || strings.Contains(string(successorList.Raw), "Seam defect confirmed") || strings.Contains(string(successorList.Raw), buy.Buyer.String()) || strings.Contains(string(successorList.Raw), strings.TrimPrefix(order, "/vendor/orders/")) {
		t.Fatal(string(successorList.Raw))
	}
	if old := k.Actor(seller, "GET", order, "", nil); strings.Contains(string(old.Raw), cid) || !strings.Contains(string(old.Raw), priorClaim.String()) {
		t.Fatal("new claim exposed to former seller")
	}
	stats := expect(k.Actor(successor, "GET", "/vendor/analytics?workspace_id="+target.String(), "", nil), 200)
	quality := stats["metrics"].(body)["quality"].(body)
	if quality["warranty_claims"] != 1.0 || quality["awaiting_response"] != 1.0 || quality["accepted_claims"] != 0.0 {
		t.Fatal("cross-workspace reporting", quality)
	}
	route := "/vendor/claims/" + cid + "/"
	inspect := body{"version": 1, "detail": "Fault confirmed"}
	expect(post(seller, route+"inspect", inspect), 401)
	expect(k.Actor(seller, "POST", route+"inspect", ids.New().String(), inspect), 404)
	expect(post(successor, route+"inspect", inspect), 200)
	expect(post(successor, route+"resolve", body{"version": 2, "remedy": "REPAIR", "detail": "Approved reseal"}), 200)
	claim := ids.MustParse(cid)
	wc.Action, wc.Version, wc.Claim = "accept", 3, &claim
	expect(submit(), 200)
	assert("SELECT NOT EXISTS(SELECT FROM provider_open_commitments WHERE kind='WARRANTY_CLAIM' AND resource_id=$1)", cid)
}
