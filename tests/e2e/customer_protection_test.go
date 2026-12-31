package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// needsLegalReview turns on the rule that a deployment starts with: nothing
// is offered to the public without a clearance that is still valid.
func (p *crossEnv) needsLegalReview() {
	p.t.Helper()
	service := processService(platform.PropertyOperationsService)
	for _, env := range []map[string]string{p.apiEnv[service], p.env[service]} {
		env["LEGAL_REVIEW_REQUIRED"], env["LEGAL_REVIEW_GRACE"] = "true", "0s"
	}
	p.startAPI(platform.PropertyOperationsService)
	p.restartWorker(platform.PropertyOperationsService)
}

// asStaff calls the platform's own review endpoints as one administrator.
func (p *crossEnv) asStaff(who ids.ID, method, path string, body any, want int) fields {
	p.t.Helper()
	r := p.signedCall(platform.AdminService, platform.PropertyOperationsService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: who}, method, "/internal/v1/property-operations/passports"+path, body, ids.New().String())
	if r.status != want {
		p.t.Fatalf("%s %s returned %d, want %d: %s", method, path, r.status, want, r.body)
	}
	if want >= 400 {
		return nil
	}
	return p.checked(r, want)
}

// TestCustomerProtectionRealProcess follows one home that a customer found.
// Its legal clearance lapses before the customer applies, and later somebody
// says that the owner is not the owner. Both stop the offer everywhere, and
// neither shows one side who the other is.
func TestCustomerProtectionRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("legal reviews belong to the consolidated Property Operations service")
	}
	p := startCrossPlatformWithDelivery(t, true, "", true)
	ada, eve := p.shopper("ada.careful@home.cross"), p.shopper("eve.heir@home.cross")
	home := p.managedListingOf(t, "checked", "RENT_LONG_TERM", []string{"property.view"}, 0)
	first, second := ids.New(), ids.New()
	passport := "/api/v1/owner/properties/" + home.propertyID.String() + "/passport"
	deed := p.platformEnv.upload(t, home.tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("title for the legal team"))

	// A person of the legal team clears it from documents, not a registry.
	review := p.checked(p.as(home.tok, "POST", passport+"/legal-reviews", fields{"intended_use": "RENT", "evidence": []ids.ID{deed}}), 201)
	checks := []fields{}
	for code, method := range map[string]string{"HOLDER_IDENTITY": "IDENTITY_RECORD", "AUTHORITY_TO_OFFER": "DOCUMENT_REVIEW", "TITLE_DOCUMENT": "DOCUMENT_REVIEW", "DUPLICATES_AND_CONFLICTS": "PLATFORM_RECORDS"} {
		checks = append(checks, fields{"code": code, "outcome": "SATISFIED", "method": method, "note": "Compared with the papers of the owner"})
	}
	clears := func(review fields) {
		t.Helper()
		read := p.asStaff(first, "GET", "/legal-reviews/"+idIn(review), nil, 200)
		p.asStaff(first, "POST", "/legal-reviews/"+idIn(review)+"/decision", fields{"version": read["version"], "decision": "CLEAR", "checks": checks[:3], "valid_until": time.Now().UTC().AddDate(0, 6, 0), "reason": "The papers agree"}, 422)
		done := p.asStaff(first, "POST", "/legal-reviews/"+idIn(review)+"/decision", fields{"version": read["version"], "decision": "CLEAR", "checks": checks, "valid_until": time.Now().UTC().AddDate(0, 6, 0), "reason": "The papers agree"}, 200)
		if done["state"] != "CLEARED" {
			t.Fatalf("review %v", done)
		}
	}
	clears(review)
	p.needsLegalReview()
	place, version := ada.seen("RENT", home)
	page, _ := p.as(ada.token, "GET", "/api/v1/marketplace/properties/"+place, nil), 0
	if text := strings.ToLower(string(page.body)); page.status != 200 || strings.Contains(text, "risk free") || strings.Contains(text, "guaranteed title") {
		t.Fatalf("page %d %s", page.status, page.body)
	}
	listed := func(s *shopper) bool {
		t.Helper()
		for _, x := range s.items("/properties/search?journey=RENT&limit=60") {
			if idIn(x.(fields)) == place {
				return true
			}
		}
		return false
	}
	draft := ada.call(201, "POST", "/applications", fields{"property_id": place, "content": fields{"desired_move_in": onDay(0), "term_months": 12, "occupants": 1, "tenancy_type": "RESIDENTIAL_LONG_TERM", "statement": "A home for one",
		"applicants": []fields{{"role": "PRIMARY", "display_name": "Ada Careful", "employment_status": "EMPLOYED"}}}})

	// The clearance ends between the search and the application.
	db, err := pgx.Connect(t.Context(), p.dbs[platform.PropertyOperationsService])
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	if got, err := db.Exec(t.Context(), `UPDATE property_operations.legal_reviews SET decided_at=decided_at-interval '1 hour',valid_until=now()-interval '1 minute' WHERE property_id=$1 AND state='CLEARED'`, home.propertyID); err != nil || got.RowsAffected() != 1 {
		t.Fatalf("clearance not ended: %v", err)
	}
	apply := fields{"version": draft["version"], "property_version": version, "consent": true}
	if r := p.as(ada.token, "POST", "/api/v1/marketplace/applications/"+idIn(draft)+"/submit", apply); r.status != http.StatusConflict && r.status != http.StatusNotFound && r.status != http.StatusUnprocessableEntity {
		t.Fatalf("an application on a lapsed clearance returned %d %s", r.status, r.body)
	}
	eventually(t, 90*time.Second, "the lapsed home to leave the search", func() bool { return !listed(eve) })
	var none []fields
	if mustStatus(t, p.as(home.tok, "GET", "/api/v1/owner/applications?property_id="+home.propertyID.String(), nil), 200).data(t, &none); len(none) != 0 {
		t.Fatalf("the owner received %v", none)
	}
	// The owner hears why, proves it anew and offers the home again.
	again := func() {
		t.Helper()
		p.ownerCommand(home.tok, "/listings/"+home.listingID.String()+"/publish", nil)
	}
	stopped := func() bool {
		t.Helper()
		return p.checked(p.as(home.tok, "GET", "/api/v1/owner/listings/"+home.listingID.String(), nil), 200)["status"] == "PAUSED"
	}
	eventually(t, 90*time.Second, "the listing paused at its source", stopped)
	if r := p.as(home.tok, "POST", "/api/v1/owner/listings/"+home.listingID.String()+"/publish", nil); r.status < 400 {
		t.Fatalf("a home without a clearance went public: %s", r.body)
	}
	clears(p.checked(p.as(home.tok, "POST", passport+"/legal-reviews", fields{"intended_use": "RENT", "evidence": []ids.ID{deed}}), 201))
	again()
	eventually(t, 90*time.Second, "the cleared home back in the search", func() bool { return listed(eve) })

	// Eve says it is her late father's house. A report alone stops nothing;
	// a person holds the home while they look.
	will := eve.p.upload(eve.token, "DOCUMENT", "will.pdf", "application/pdf", pdf("the will"), fields{"document_type": "WILL"})
	claim := eve.call(201, "POST", "/protection-requests", fields{"area": "FRAUD", "category": "FALSE_OWNERSHIP", "property_id": place, "statement": "This was my late father's house and it is not theirs to let.", "evidence": []ids.ID{will}})["case"].(fields)
	ada.call(404, "GET", "/cases/"+idIn(claim), nil)
	if !listed(ada) {
		t.Fatal("a report alone removed the home")
	}
	var open fields
	for _, x := range list(p.asStaff(first, "GET", "/cases?state=OPEN", nil, 200)) {
		if v := x.(fields); v["property_id"] == home.propertyID.String() && v["category"] == "FALSE_OWNERSHIP" {
			open = v
		}
	}
	if open == nil {
		t.Fatal("staff have no case")
	}
	held := p.asStaff(first, "POST", "/cases/"+idIn(open)+"/decision", fields{"version": open["version"], "decision": "HOLD", "reason": "A credible claim with a paper", "notice": "Somebody disputes your right to offer this property."}, 200)
	eventually(t, 90*time.Second, "the held home to leave the search", func() bool { return !listed(ada) })
	if r := p.as(ada.token, "POST", "/api/v1/marketplace/applications/"+idIn(draft)+"/submit", apply); r.status < 400 || r.status >= 500 {
		t.Fatalf("an application on a held home returned %d %s", r.status, r.body)
	}
	p.asStaff(first, "POST", "/cases/"+idIn(open)+"/decision", fields{"version": held["version"], "decision": "CONFIRM", "reason": "The will names another person", "notice": "The papers name another owner."}, 200)

	// The owner reads what is doubted and answers, but not who doubts.
	seen := mustStatus(t, p.as(home.tok, "GET", passport+"/cases", nil), 200)
	for _, secret := range []string{eve.account.String(), eve.id, "father", "eve.heir"} {
		if strings.Contains(string(seen.body), secret) {
			t.Fatalf("the owner learns who reported: %s", seen.body)
		}
	}
	var cases struct{ Items []fields }
	seen.data(t, &cases)
	if len(cases.Items) != 1 {
		t.Fatalf("cases of the owner %s", seen.body)
	}
	answered := p.checked(p.as(home.tok, "POST", passport+"/cases/"+idIn(cases.Items[0])+"/answer", fields{"version": cases.Items[0]["version"], "answer": "The estate transferred the title to me in 2019.", "evidence": []ids.ID{deed}}), 200)
	clear := fields{"version": answered["version"], "decision": "CLEAR", "reason": "The transfer is documented"}
	p.asStaff(first, "POST", "/cases/"+idIn(open)+"/decision", clear, 409)
	p.asStaff(second, "POST", "/cases/"+idIn(open)+"/decision", clear, 200)
	eventually(t, 90*time.Second, "the held listing paused at its source", stopped)
	// The confirmed doubt took the old clearance, so the papers are read anew.
	if r := p.as(home.tok, "POST", "/api/v1/owner/listings/"+home.listingID.String()+"/publish", nil); r.status != 422 {
		t.Fatalf("the home went public on a revoked clearance: %d %s", r.status, r.body)
	}
	clears(p.checked(p.as(home.tok, "POST", passport+"/legal-reviews", fields{"intended_use": "RENT", "evidence": []ids.ID{deed}}), 201))
	again()
	eventually(t, 90*time.Second, "the cleared home back in the search", func() bool { return listed(ada) })
	outcome := p.as(eve.token, "GET", "/api/v1/marketplace/cases/"+idIn(claim), nil)
	if outcome.status != 200 || strings.Contains(string(outcome.body), "2019") || strings.Contains(string(outcome.body), home.mgrEmail) {
		t.Fatalf("the reporter reads %d %s", outcome.status, outcome.body)
	}
}
