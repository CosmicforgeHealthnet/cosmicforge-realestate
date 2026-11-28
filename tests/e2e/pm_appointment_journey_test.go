package e2e

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPMJ03J05J06J21AppointmentToHandoverRealProcess certifies J03, J05,
// J06 and J21 (and the start of J15) with real processes: a manager
// verified by the real verification-service publishes a price book; the
// owner finds the manager and appoints at the locked quoted price through
// the owner app; both parties accept the exact agreement; the owner service
// creates and binds its canonical assignment and the agreement becomes
// ACTIVE in property-manager-service; an amendment accepted by both parties
// is applied by the owner worker and becomes EFFECTIVE; the first fee
// obligation is billed and stays DUE while Payment is not configured. J21:
// the owner terminates; the owner revokes access at once and PM opens the
// handover; keys must be returned before the KEYS item resolves, balances
// stay open while Payment has not settled the fee, so the handover and the
// account closure stay blocked; an admin-service legal hold blocks erasure
// and is released by admin-service only, with the history retained.
func TestPMJ03J05J06J21AppointmentToHandoverRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	tok, _ := p.activeOwner(t)
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }
	mgrTok, mgrID := p.domainAccount(platform.DomainPropertyManager, "j06-"+ids.New().String()[24:]+"@pm.e2e")
	pm := func(method, path string, body any) response {
		return p.asUser(mgrTok, method, "/api/v1/property-manager"+path, body, ids.New().String())
	}

	// Owner with a verified identity and a published listing in Lagos.
	idDoc := p.upload(t, tok, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("identity "))
	dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/verification", map[string]any{"evidence": []map[string]any{{"media_id": idDoc, "evidence_type": "ID_DOCUMENT_FRONT"}}}, ids.New().String()), 201)
	testkit.Eventually(t, 45*time.Second, func() bool {
		r := p.asUser(tok, "GET", "/api/v1/owner/verification", nil, "")
		return r.status == 200 && strings.Contains(string(r.body), `"status":"VERIFIED"`)
	}, "owner identity never verified")
	deed := p.upload(t, tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("deed "))
	propertyID, _ := p.primaryListing(tok, "RESIDENTIAL", "APARTMENT", "RENT_LONG_TERM", map[string]any{"furnishing": "SEMI_FURNISHED", "min_term_months": 12},
		map[string]any{"currency": "NGN", "base_amount_minor": 360000000, "base_period": "YEAR", "payment_cycle": "ANNUAL", "deposit_amount_minor": 50000000}, 3, deed)
	p.secureOwnerFixture(tok)

	// The manager's identity is verified by the real verification-service.
	mgrDoc := p.upload(t, mgrTok, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("manager identity "))
	vc := dataMap(t, pm("POST", "/verification-cases", map[string]any{"verification_type": "IDENTITY"}), 201)
	vid := vc["id"].(string)
	dataMap(t, pm("POST", "/verification-cases/"+vid+"/evidence", map[string]any{"media_id": mgrDoc, "evidence_type": "ID_DOCUMENT_FRONT"}), 201)
	cur := dataMap(t, pm("GET", "/verification-cases/"+vid, nil), 200)
	dataMap(t, pm("POST", "/verification-cases/"+vid+"/submit", map[string]any{"version": cur["version"]}), 200)
	testkit.Eventually(t, 60*time.Second, func() bool {
		return dataMap(t, pm("GET", "/verification-cases/"+vid, nil), 200)["status"] == "VERIFIED"
	}, "manager identity never verified")

	// The manager publishes a long-let package, capacity and a price book.
	dataMap(t, pm("PATCH", "/profile", map[string]any{"display_name": "Lekki Lettings E2E", "languages": []string{"en"}}), 200)
	pkg := dataMap(t, pm("POST", "/packages", map[string]any{"key": "LONG_LET", "name": "Long-let management", "service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL"}), 201)["id"].(string)
	dataMap(t, pm("POST", "/packages/"+pkg+"/publish", nil), 200)
	dataMap(t, pm("POST", "/capacity-rules", map[string]any{"service_code": "LONG_LET_MANAGEMENT", "property_category": "RESIDENTIAL", "region_code": "NG-LA", "max_units": 20}), 201)
	book := dataMap(t, pm("POST", "/price-books", map[string]any{"package_id": pkg, "region_code": "NG-LA",
		"rule": map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 5000000}}), 201)["id"].(string)
	dataMap(t, pm("POST", "/price-books/"+book+"/publish", nil), 200)
	dataMap(t, pm("POST", "/service-areas", map[string]any{"region_code": "NG-LA"}), 201)
	prof := dataMap(t, pm("GET", "/profile", nil), 200)
	dataMap(t, pm("POST", "/profile/publish", map[string]any{"consent": true, "version": prof["version"]}), 200)
	profileID := prof["id"].(string)

	// The owner finds the manager and appoints at the locked quoted price.
	if r := p.asUser(tok, "GET", "/api/v1/owner/managers/search?region_code=NG-LA", nil, ""); r.status != 200 || !strings.Contains(string(r.body), profileID) {
		t.Fatalf("owner search: %d %s", r.status, r.body)
	}
	today := time.Now().UTC().Format("2006-01-02")
	quote := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-quotes", map[string]any{"profile_id": profileID, "price_book_id": book, "property_id": propertyID,
		"billing_start": today, "term_months": 12}, ids.New().String()), 201)
	appt := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-appointments", map[string]any{"quote_id": quote["id"]}, ids.New().String()), 201)
	var request map[string]any
	testkit.Eventually(t, 30*time.Second, func() bool {
		request = firstItem(t, pm("GET", "/appointment-requests", nil))
		return request != nil && request["id"] == appt["id"]
	}, "appointment request never reached the manager")
	accepted := dataMap(t, pm("POST", "/appointment-requests/"+appt["id"].(string)+"/accept", map[string]any{"version": request["version"]}), 200)
	agreementID := accepted["agreement_id"].(string)
	agreement := dataMap(t, pm("GET", "/agreements/"+agreementID, nil), 200)
	dataMap(t, pm("POST", "/agreements/"+agreementID+"/accept", map[string]any{"digest": agreement["digest"]}), 200)
	signed := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-agreements/"+agreementID+"/accept", map[string]any{"digest": agreement["digest"]}, ids.New().String()), 200)
	if len(signed["assignment_ids"].([]any)) != 1 {
		t.Fatalf("owner acceptance %v", signed)
	}
	testkit.Eventually(t, 60*time.Second, func() bool {
		return dataMap(t, pm("GET", "/agreements/"+agreementID, nil), 200)["state"] == "ACTIVE"
	}, "the agreement never became ACTIVE after the owner service bound its assignment")

	// J06: an amendment both parties accept becomes effective through the owner worker.
	am := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-agreements/"+agreementID+"/amend", map[string]any{"term_months": 18, "effective_on": today, "reason": "Longer term"}, ids.New().String()), 201)
	amID, digest := am["id"].(string), am["digest"].(string)
	dataMap(t, pm("POST", "/agreements/"+agreementID+"/amendments/"+amID+"/accept", map[string]any{"digest": digest}), 200)
	dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-agreements/"+agreementID+"/amendments/"+amID+"/accept", map[string]any{"digest": digest}, ids.New().String()), 200)
	testkit.Eventually(t, 90*time.Second, func() bool {
		return dataMap(t, pm("GET", "/agreements/"+agreementID+"/amendments/"+amID, nil), 200)["state"] == "EFFECTIVE"
	}, "the amendment never became EFFECTIVE")
	if g := dataMap(t, pm("GET", "/agreements/"+agreementID, nil), 200); g["digest"] != digest {
		t.Fatalf("the amended version is current: %v", g["digest"])
	}

	// J15 (start): the fee obligation is billed; Payment is not configured, so it stays DUE.
	testkit.Eventually(t, 60*time.Second, func() bool {
		fee := firstItem(t, pm("GET", "/fees", nil))
		return fee != nil && fee["state"] == "DUE" && fee["reason_code"] == "PAYMENT_NOT_CONFIGURED"
	}, "no fee obligation was billed")

	// J21: the manager holds a key under the live mandate the agreement created.
	var mandate map[string]any
	testkit.Eventually(t, 45*time.Second, func() bool {
		mandate = firstItem(t, pm("GET", "/owner-mandates", nil))
		return mandate != nil && mandate["agreement_id"] == agreementID
	}, "the agreement's owner mandate never reached the manager")
	key := dataMap(t, pm("POST", "/keys", map[string]any{"mandate_source": "OWNER", "mandate_id": mandate["id"], "kind": "PHYSICAL_KEY", "label": "Front door set"}), 201)

	// The owner terminates: access ends at the owner now; PM opens the handover.
	ended := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-agreements/"+agreementID+"/terminate", map[string]any{"reason": "Moving to another manager"}, ids.New().String()), 200)
	if len(ended["revoked_assignment_ids"].([]any)) != 1 {
		t.Fatalf("termination revokes the assignment: %v", ended)
	}
	var handover map[string]any
	testkit.Eventually(t, 60*time.Second, func() bool {
		handover = firstItem(t, pm("GET", "/handover-cases", nil))
		return handover != nil && handover["agreement_id"] == agreementID && handover["state"] == "OPEN"
	}, "PM never opened the handover after the owner terminated")
	hid := handover["id"].(string)
	item := func(kind, state string) response {
		return pm("POST", "/handover-cases/"+hid+"/items", map[string]any{"item": kind, "state": state})
	}
	if r := item("KEYS", "DONE"); r.status != 409 || !strings.Contains(string(r.body), "KEYS_IN_CUSTODY") {
		t.Fatalf("KEYS resolved while the key is held: %d %s", r.status, r.body)
	}
	dataMap(t, pm("POST", "/keys/"+key["id"].(string)+"/return", map[string]any{"version": key["version"], "note": "Handed to the owner"}), 200)
	dataMap(t, item("KEYS", "DONE"), 200)
	dataMap(t, item("DOCUMENTS", "DONE"), 200)
	dataMap(t, item("OPEN_TASKS", "DONE"), 200)
	if r := item("BALANCES", "NOT_APPLICABLE"); r.status != 409 || !strings.Contains(string(r.body), "BALANCES_OPEN") {
		t.Fatalf("BALANCES waved through while Payment has not settled the fee: %d %s", r.status, r.body)
	}
	if r := pm("POST", "/handover-cases/"+hid+"/complete", nil); r.status != 409 {
		t.Fatalf("handover completed with balances open: %d %s", r.status, r.body)
	}
	if r := pm("POST", "/account/closure", map[string]any{"reason": "Leaving"}); r.status != 409 ||
		!strings.Contains(string(r.body), "OPEN_FEES") || !strings.Contains(string(r.body), "OPEN_HANDOVERS") {
		t.Fatalf("closure must wait for fees and the handover: %d %s", r.status, r.body)
	}

	// Legal hold by admin-service: erasure is blocked until admin-service releases it.
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	hold := map[string]any{"account_id": mgrID, "reason": "Regulator inquiry (TEST)"}
	if r := p.asServiceActor(platform.IndividualOwnerService, platform.PropertyManagerService, serviceauth.Delegation{ActorDomain: platform.DomainIndividualOwner, ActorID: ids.New()},
		"POST", "/internal/v1/legal-holds", hold); r.status != 403 {
		t.Fatalf("only admin-service places legal holds: %d %s", r.status, r.body)
	}
	placed := dataMap(t, p.asServiceActor(platform.AdminService, platform.PropertyManagerService, admin, "POST", "/internal/v1/legal-holds", hold), 201)
	if r := dataMap(t, pm("POST", "/privacy-requests", map[string]any{"kind": "ERASURE"}), 201); r["state"] != "BLOCKED_LEGAL_HOLD" {
		t.Fatalf("erasure under a legal hold: %v", r)
	}
	dataMap(t, p.asServiceActor(platform.AdminService, platform.PropertyManagerService, admin, "POST", "/internal/v1/legal-holds/"+placed["id"].(string)+"/release",
		map[string]any{"reason": "Inquiry closed (TEST)"}), 200)
	if r := dataMap(t, pm("POST", "/privacy-requests", map[string]any{"kind": "ERASURE"}), 201); r["state"] != "BLOCKED_OBLIGATIONS" {
		t.Fatalf("after the release the open fee and handover still block erasure: %v", r)
	}
}
