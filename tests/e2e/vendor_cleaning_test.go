package e2e

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const agencyCategory = "artisan/cleaning-housekeeping-hygiene/cleaning-hygiene-services"
const regularCleaning = "4a82fe64-2f95-53b6-af86-8f4b09322e3e"

// J25 uses independently registered companies. A Vendor can navigate the
// trade catalogue but needs Artisan eligibility to offer cleaning services.
func TestVendorCleaningAgencyRealProcess(t *testing.T) {
	agency := startProviderTest(t, []string{"ARTISAN"}, "ARTISAN_SERVICE")
	shop := agency.newProvider("housekeeping-supplier@example.test", []string{"VENDOR"})
	approve := func(j *providerJourney, role, category, name, number string) {
		t.Helper()
		workspace := providerPrefix + "/workspaces/" + j.workspace
		j.request(j.owner, "PATCH", workspace, map[string]any{"expected_version": 1, "legal_name": name, "registration_country": "NG", "registration_registry": "CAC", "registration_number": number}, 200)
		reg := j.workspaceDocument(role+"-registration.pdf", "", "", "")
		proof, _ := j.submitProof(map[string]any{"requirement_key": "BUSINESS_REGISTRATION", "media_ids": []string{reg}})
		const cases = providerPrefix + "/verification-cases/"
		if j.request(j.owner, "POST", cases+proof+"/refresh", nil, 200)["registry_status"] != "REGISTERED" {
			t.Fatal("company registration missing")
		}
		flow := providerPrefix + "/onboarding/" + j.flow
		details := map[string]any{"categories": []string{category}}
		if role == "ARTISAN" {
			details["regions"] = []string{"NG-LA"}
		} else {
			details["merchant_models"] = []string{"RETAIL"}
		}
		j.request(j.owner, "PUT", flow+"/role-details/"+role, map[string]any{"expected_version": 1, "details": details}, 200)
		j.request(j.owner, "POST", flow+"/submit", nil, 202)
		doc := j.workspaceDocument(role+"-eligibility.pdf", "CATEGORY_ELIGIBILITY", role, category)
		check, _ := j.submitProof(map[string]any{"requirement_key": "CATEGORY_ELIGIBILITY", "role": role, "category_key": category, "media_ids": []string{doc}})
		path := cases + check + "/eligibility-review"
		j.request(j.owner, "POST", path, nil, 200)
		j.decideCase(j.openCase("PROVIDER_ELIGIBILITY", "provider-category:"+check), "APPROVED")
		j.request(j.owner, "POST", path, nil, 200)
		caps := j.request(j.owner, "GET", providerPrefix+"/capabilities?workspace_id="+j.workspace, nil, 200)["items"].([]any)
		if len(caps) != 1 || caps[0].(map[string]any)["category_key"] != category || caps[0].(map[string]any)["role_state"] != "ACTIVE" {
			t.Fatal("independent category not activated", caps)
		}
	}
	approve(shop, "VENDOR", cementCategory, "Household Supply Ltd", "RC-AGENCY-9840")
	approve(agency, "ARTISAN", agencyCategory, "Housekeeping Agency Ltd", "RC-AGENCY-9841")
	navigation := shop.request(shop.owner, "GET", providerPrefix+"/artisan/trade-mappings", nil, 200)
	mapped := map[string]string{}
	for _, raw := range navigation["items"].([]any) {
		row := raw.(map[string]any)
		mapped[row["trade"].(string)] = row["example_service_type_id"].(string)
	}
	if navigation["navigation_only"] != true || len(mapped) != 16 || mapped["CLEANING"] != regularCleaning || mapped["PLUMBING"] != plumbingType || mapped["PEST_CONTROL"] == regularCleaning {
		t.Fatal("invalid legacy trade navigation")
	}
	for _, leaf := range []string{regularCleaning, plumbingType} {
		n := agency.request(agency.owner, "GET", providerPrefix+"/categories/"+leaf+"/schema?role=ARTISAN&version=1", nil, 200)
		if n["role"] != "ARTISAN" || n["level"] != "SERVICE_TYPE" || n["id"] != leaf {
			t.Fatal("wrong service form")
		}
	}
	const categories = "/vendor-artisan/categories/"
	rule := agency.admin(false, categories+"drafts", map[string]any{
		"category_type_id": regularCleaning, "role": "ARTISAN", "schema_version": 1, "version": 1, "effective_at": time.Now().UTC().Add(-time.Minute),
		"listing_modes": []string{"BOOKING", "RECURRING", "QUOTE"}, "conditions": []string{}, "required_proofs": []string{"LEGAL", "CATEGORY", "CERTIFICATION"},
	}, 201)
	policy := rule["id"].(string)
	agency.admin(false, categories+policy+"/submit", map[string]any{"digest": rule["digest"]}, 200)
	agency.admin(true, categories+policy+"/approve", map[string]any{"digest": rule["digest"], "rationale": "Reviewed the cleaning qualifications and scope"}, 200)
	mustStatus(t, adminRequest(t, agency.gateway, agency.supervisor, "POST", categories+policy+"/publish", nil, "", ids.New().String()), 200)
	const services = providerPrefix + "/artisan/services"
	publish := func(mode, model string, rate int) string {
		t.Helper()
		attrs := map[string]any{"property_type": []string{"RESIDENTIAL"}, "pricing_model": model, "duration_minutes": 90, "crew_size": 1, "materials_included": true, "supplies_included": true, "emergency_available": false, "recurring_available": mode == "BOOKING"}
		body := map[string]any{"workspace_id": agency.workspace, "service_type_id": regularCleaning, "schema_version": 1, "scope": "Regular house cleaning", "exclusions": "Pest control", "materials": "Supplies included", "booking_conditions": "Clear access", "warranty_terms": "Report omissions within a day", "mode": mode, "price_model": model, "rate_minor": rate, "currency": "NGN", "capacity": 1, "service_areas": []string{"NG-LA"}, "attributes": attrs}
		agency.request(agency.owner, "POST", services, body, 422)
		attrs["cleaning_type"] = "Housekeeping"
		body["workspace_id"] = shop.workspace
		shop.request(shop.owner, "POST", services, body, 403)
		body["workspace_id"] = agency.workspace
		shop.request(shop.owner, "POST", services, body, 403)
		attrs["qualification_refs"] = []string{agency.workspaceDocument(mode+"-cleaning.pdf", "SERVICE_QUALIFICATION", "", "")}
		id := agency.request(agency.owner, "POST", services, body, 201)["id"].(string)
		path := services + "/" + id
		shop.request(shop.owner, "GET", path+"/schema", nil, 404)
		form := agency.request(agency.owner, "GET", path+"/schema", nil, 200)
		if form["attribute_template"] != "cleaning" || form["schema_version"] != 1.0 {
			t.Fatal("cleaning attributes not saved")
		}
		expected := map[string]int{"version": 1}
		agency.request(agency.owner, "POST", path+"/submit", expected, 200)
		agency.request("", "GET", buyerPrefix+"/catalogue/services/"+id, nil, 404)
		agency.decideCase(agency.openCase("MODERATION", "artisan-service:"+id+":1:"+policy), "KEEP")
		agency.request(agency.owner, "POST", path+"/publish", expected, 200)
		listing := agency.request("", "GET", buyerPrefix+"/catalogue/services/"+id, nil, 200)
		if listing["mode"] != mode || listing["price_model"] != model || listing["rate_minor"] != float64(rate) || listing["qualification_refs"] != nil || listing["workspace_id"] != nil || listing["category_key"] != agencyCategory {
			t.Fatal("wrong disclosed terms or private evidence released", listing)
		}
		return id
	}
	fixed := publish("BOOKING", "FIXED", 150000)
	quoted := publish("QUOTE", "QUOTE_ONLY", 0)
	buyer, _ := agency.domainUser(platform.DomainMarketplace, "housekeeping-customer@example.test")
	other, _ := agency.domainUser(platform.DomainMarketplace, "other-housekeeping-customer@example.test")
	ruleInput := domainkit.RepeatRule{Count: 3, Frequency: "WEEKLY", Checklist: "Clean rooms, inspect sinks and replenish hand towels", SLA: "Remedy missed cleaning within one day"}
	zone, e := time.LoadLocation("Africa/Lagos")
	if e != nil {
		t.Fatal(e)
	}
	schedule := plumbingJourney{providerJourney: agency, buyer: buyer, other: other, maintenance: fixed}
	contract := schedule.scheduleMaintenance(time.Now().In(zone).Add(36*time.Hour).Truncate(time.Second), ruleInput)
	agency.recoverCleaningDevice(shop, contract)
	demand := domainkit.JobDemand{Service: ids.MustParse(quoted), Revision: 1, Region: "NG-LA", Property: "RESIDENTIAL", Description: "Quote additional room cleaning", Access: "Contact building manager for access", Deadline: time.Now().UTC().Add(48 * time.Hour)}
	agency.request(buyer, "POST", buyerPrefix+"/service-requests", demand, 200)
	demand.Service = ids.MustParse(fixed)
	agency.request(buyer, "POST", buyerPrefix+"/service-requests", demand, 409)
	t.Log("J40 local recommendations without external AI")
	const recommendations = providerPrefix + "/analytics/recommendations"
	filter := map[string]any{"workspace_id": agency.workspace, "view": "ARTISAN", "category_key": agencyCategory}
	shop.request(shop.owner, "POST", recommendations, filter, 403)
	result := agency.request(agency.owner, "POST", recommendations, filter, 200)
	raw, _ := json.Marshal(result)
	if result["engine"] != "DETERMINISTIC" || result["advisory_only"] != true || result["version"] == nil || !bytes.Contains(raw, []byte("MATCH_OPEN_JOBS")) || bytes.Contains(raw, []byte(demand.Access)) || bytes.Contains(raw, []byte(demand.Description)) {
		t.Fatal("job matching authority or privacy mismatch")
	}
	open := agency.request(agency.owner, "GET", providerPrefix+"/artisan/job-requests?workspace_id="+agency.workspace, nil, 200)["items"].([]any)
	if inbox, _ := json.Marshal(open); bytes.Contains(inbox, []byte(demand.Access)) {
		t.Fatal("provider inbox disclosed private site instructions")
	}
	if len(open) != 1 || open[0].(map[string]any)["state"] != "OPEN" {
		t.Fatal("recommendation altered the open request")
	}
}

// J40 revokes the installation across two different booked occurrences.
// Device retirement must persist across an actual OTP sign-in.
func (j *providerJourney) recoverCleaningDevice(shop *providerJourney, contract domainkit.ServiceContract) {
	t := j.t
	t.Helper()
	t.Log("J40 lost installation and replacement after fresh authentication")
	if len(contract.Visits) != 3 {
		t.Fatal("missing cleaning visits")
	}
	installation := ids.New()
	grantInput := map[string]any{"device_id": installation, "version": 2}
	first := providerPrefix + "/artisan/jobs/" + contract.Visits[0].ID.String()
	second := providerPrefix + "/artisan/jobs/" + contract.Visits[1].ID.String()
	firstGrant := j.request(j.owner, "POST", first+"/offline-grants", grantInput, 201)
	otherGrant := j.request(j.owner, "POST", second+"/offline-grants", grantInput, 201)
	read := map[string]any{"grant_id": otherGrant["id"], "device_id": installation}
	private := j.request(j.owner, "POST", second+"/offline-context", read, 200)
	if private["encryption_required"] != true || private["booking_id"] != contract.Visits[1].ID.String() || private["expires_at"] == nil || private["buyer_ref"] != nil || private["amount_minor"] != nil {
		t.Fatal("wrong offline scope")
	}
	revoke := map[string]any{"grant_id": firstGrant["id"], "reason": "LOST"}
	shop.request(shop.owner, "POST", first+"/offline-revoke", revoke, 404)
	j.request(j.owner, "POST", first+"/offline-revoke", revoke, 200)
	j.request(j.owner, "POST", second+"/offline-context", read, 409)
	j.request(j.owner, "POST", second+"/offline-grants", grantInput, 409)
	challenge := j.request("", "POST", providerPrefix+"/auth/otp/request", map[string]any{"email": j.email, "purpose": "ACCESS"}, 202)
	var code string
	eventually(t, 30*time.Second, "fresh OTP after installation loss", func() bool { code = j.capturedCode(j.email); return code != j.code })
	j.owner = j.request("", "POST", providerPrefix+"/auth/otp/verify", map[string]any{"challenge_id": challenge["challenge_id"], "code": code}, 200)["access_token"].(string)
	j.code = code
	j.request(j.owner, "POST", first+"/offline-grants", grantInput, 409)
	j.request(j.owner, "POST", second+"/offline-grants", grantInput, 409)
	note := map[string]any{"device_id": installation, "grant_id": otherGrant["id"], "operation_id": ids.New(), "version": 2, "observed_at": time.Now().UTC(), "kind": "PROGRESS", "detail": "Check access arrangements"}
	j.request(j.owner, "POST", second+"/offline-sync", note, 409)
	fresh := ids.New()
	replacement := j.request(j.owner, "POST", second+"/offline-grants", map[string]any{"device_id": fresh, "version": 2}, 201)
	j.request(j.owner, "POST", second+"/offline-context", map[string]any{"device_id": fresh, "grant_id": replacement["id"]}, 200)
	state := j.request(j.owner, "GET", second+"/field-status", nil, 200)
	if len(state["offline_grants"].([]any)) != 1 || len(state["records"].([]any)) != 0 || state["version"] != 2.0 {
		t.Fatal("unapproved sync changed the cleaning job")
	}
}
