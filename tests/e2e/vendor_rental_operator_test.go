package e2e

import (
	"bytes"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const operatorCategory = "artisan/manpower-property-support/equipment-operators"
const operatorLeaf = "4e2b14ee-f0d3-5d38-bbec-03843e27bfd1"

// Qualify the operator trade independently from the Vendor equipment grant.
func (j *providerJourney) publishOperatorService() string {
	t := j.t
	t.Helper()
	workspace := providerPrefix + "/workspaces/" + j.workspace
	proof := j.workspaceDocument("machinery-operator.pdf", "CATEGORY_ELIGIBILITY", "ARTISAN", operatorCategory)
	category := j.request(j.owner, "POST", workspace+"/verification-cases", map[string]any{"requirement_key": "CATEGORY_ELIGIBILITY", "role": "ARTISAN", "category_key": operatorCategory, "media_ids": []string{proof}}, 201)["id"].(string)
	path := providerPrefix + "/verification-cases/" + category
	j.request(j.owner, "POST", path+"/submit", nil, 202)
	eventually(t, 45*time.Second, "machinery operator category", func() bool { return j.request(j.owner, "GET", path, nil, 200)["status"] == "VERIFIED" })
	j.request(j.owner, "POST", path+"/eligibility-review", nil, 200)
	j.decideCase(j.openCase("PROVIDER_ELIGIBILITY", "provider-category:"+category), "APPROVED")
	j.request(j.owner, "POST", path+"/eligibility-review", nil, 200)
	const policies = "/vendor-artisan/categories/"
	rule := j.admin(false, policies+"drafts", map[string]any{
		"category_type_id": operatorLeaf, "role": "ARTISAN", "schema_version": 1, "version": 1, "effective_at": time.Now().UTC().Add(-time.Minute),
		"listing_modes": []string{"BOOKING"}, "conditions": []string{}, "required_proofs": []string{"LEGAL", "CATEGORY", "CERTIFICATION"},
	}, 201)
	ruleID := rule["id"].(string)
	path = policies + ruleID
	j.admin(false, path+"/submit", map[string]any{"digest": rule["digest"]}, 200)
	j.admin(true, path+"/approve", map[string]any{"digest": rule["digest"], "rationale": "Confirm independent machinery operator bookings"}, 200)
	mustStatus(t, adminRequest(t, j.gateway, j.supervisor, "POST", path+"/publish", nil, "", ids.New().String()), 200)
	cert := j.workspaceDocument("operator-training.pdf", "SERVICE_QUALIFICATION", "ARTISAN", operatorCategory)
	services := providerPrefix + "/artisan/services"
	terms := map[string]any{"workspace_id": j.workspace, "service_type_id": operatorLeaf, "schema_version": 1,
		"scope": "Safe operation of garden machinery", "exclusions": "Electrical repair", "materials": "Labour only", "booking_conditions": "Clear site access", "warranty_terms": "Workmanship for 30 days", "price_model": "FIXED", "rate_minor": 150000, "currency": "NGN", "capacity": 1, "service_areas": []string{"NG-LA"}, "mode": "BOOKING",
		"attributes": map[string]any{"property_type": []string{"RESIDENTIAL"}, "pricing_model": "FIXED", "duration_minutes": 240, "crew_size": 1, "materials_included": false, "emergency_available": false, "recurring_available": false, "warranty_days": 30, "qualification_refs": []string{cert}}}
	service := j.request(j.owner, "POST", services, terms, 201)["id"].(string)
	path = services + "/" + service
	revision := map[string]int{"version": 1}
	j.request(j.owner, "POST", path+"/submit", revision, 200)
	j.decideCase(j.openCase("MODERATION", "artisan-service:"+service+":1:"+ruleID), "KEEP")
	j.request(j.owner, "POST", path+"/publish", revision, 200)
	return service
}

func (j *providerJourney) operatorShift() string {
	t := j.t
	t.Helper()
	const email = "operator-worker@example.test"
	j.stepUp()
	member := j.request(j.owner, "POST", providerPrefix+"/workspaces/"+j.workspace+"/invitations", map[string]any{"email": email, "permissions": []string{"ARTISAN_FIELD"}}, 201)["id"].(string)
	req := j.request("", "POST", providerPrefix+"/auth/otp/request", map[string]any{"email": email, "purpose": "ACCESS"}, 202)
	token := j.request("", "POST", providerPrefix+"/auth/otp/verify", map[string]any{"challenge_id": req["challenge_id"], "code": j.capturedCode(email)}, 200)["access_token"].(string)
	j.request(token, "POST", providerPrefix+"/invitations/"+member+"/accept", map[string]int{"version": 1}, 200)
	doc := func(name, kind string) ids.ID {
		raw := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(name+" credential\n"), 50)...)
		return j.upload(token, "VERIFICATION_DOCUMENT", name+".pdf", "application/pdf", raw, map[string]any{"document_type": kind, "access_classification": "DOMAIN_RESTRICTED"})
	}
	path := providerPrefix + "/memberships/" + member
	in := map[string]any{"worker_name": "Morgan Edwards", "category_key": operatorCategory, "identity_media_id": doc("operator", "NATIONAL_ID"), "credential_media_id": doc("licence", "PROFESSIONAL_LICENSE")}
	check := j.request(token, "POST", path+"/qualifications", in, 202)
	now := time.Now().UTC()
	var shift string
	offer := map[string]any{"qualification_id": check["id"], "region": "NG-LA", "starts_at": now.Add(-time.Minute), "ends_at": now.Add(6 * time.Hour)}
	eventually(t, 60*time.Second, "verified operator shift", func() bool {
		resp := send(t, "POST", j.gateway+path+"/shifts", token, "", offer, ids.New().String())
		if resp.status == 409 {
			return false
		}
		shift = j.checked(resp, 201)["id"].(string)
		return shift != ""
	})
	return shift
}

func (j *providerJourney) reserveOperator(customer, service, shift string, start time.Time) (string, func()) {
	t := j.t
	t.Helper()
	const bookings = buyerPrefix + "/service-bookings"
	slot := j.request(j.owner, "POST", providerPrefix+"/artisan/services/"+service+"/slots", map[string]any{"version": 1, "starts_at": start, "time_zone": "Africa/Lagos", "region": "NG-LA"}, 201)
	booking := j.request(customer, "POST", bookings+"/hold", map[string]any{"service_id": service, "service_version": 1, "slot_id": slot["id"], "property_type": "RESIDENTIAL"}, 200)
	id := booking["id"].(string)
	accept := map[string]any{"version": 1, "digest": booking["digest"]}
	path := bookings + "/" + id
	j.request(customer, "POST", path+"/accept", accept, 200)
	crew := map[string]any{"version": 2, "shift_ids": []string{shift}, "reason": "Assign a licensed machinery operator"}
	j.request(j.owner, "POST", providerPrefix+"/artisan/bookings/"+id+"/assign-crew", crew, 200)
	return id, func() {
		t.Helper()
		accept["version"] = 3
		j.request(customer, "POST", path+"/cancel", accept, 409)
		t.Log("J18 linked operator appointment retained through reservation")
	}
}
