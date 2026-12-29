package e2e

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const masonryCategory = "artisan/building-construction-trades/masonry-bricklaying"
const cementCategory = "vendor/building-materials-construction-supplies/cement-concrete-aggregates"

func (j *providerJourney) exerciseAdditionalRole(existing string) {
	j.t.Helper()
	role, key := "VENDOR", cementCategory
	details := map[string]any{"merchant_models": []string{"RETAIL"}}
	if existing == "VENDOR" {
		role, key = "ARTISAN", masonryCategory
		details = map[string]any{"regions": []string{"NG-LA"}}
	}
	details["categories"] = []string{key}
	apply := providerPrefix + "/roles/applications"
	in := map[string]any{"workspace_id": j.workspace, "role": role, "categories": []string{key}}
	draft := j.request(j.owner, "POST", apply, in, 201)
	if draft["id"] != j.flow || draft["applications"].(map[string]any)[existing].(map[string]any)["state"] != "EVIDENCE_REQUIRED" {
		j.t.Fatal("prior application changed")
	}
	j.request(j.owner, "POST", apply, in, 200)
	flow := providerPrefix + "/onboarding/" + j.flow
	j.request(j.owner, "POST", flow+"/submit", nil, 422)
	j.request(j.owner, "PUT", flow+"/role-details/"+role, map[string]any{"expected_version": 1, "details": details}, 200)
	j.request(j.owner, "POST", flow+"/submit", nil, 202)
	caps := j.request(j.owner, "GET", providerPrefix+"/capabilities?workspace_id="+j.workspace, nil, 200)["items"].([]any)
	if len(caps) != 2 {
		j.t.Fatal("second application missing")
	}
	for _, row := range caps {
		if row.(map[string]any)["role_state"] != "EVIDENCE_REQUIRED" {
			j.t.Fatal("application granted a role")
		}
	}
}

// approvedMason is a new company whose registration and trade are verified and
// approved by administration. It returns the sign-in of its owner.
func (base *providerJourney) approvedMason() string {
	base.t.Helper()
	j := base.newProvider("approved-mason@example.test", []string{"ARTISAN"})
	workspace, flow := providerPrefix+"/workspaces/"+j.workspace, providerPrefix+"/onboarding/"+j.flow
	j.request(j.owner, "PATCH", workspace, map[string]any{"expected_version": 1, "legal_name": "Slab and Wall Masons Ltd", "registration_country": "NG", "registration_registry": "CAC", "registration_number": "RC-MASON-551"}, 200)
	j.request(j.owner, "PUT", flow+"/role-details/ARTISAN", map[string]any{"expected_version": 1, "details": map[string]any{"categories": []string{masonryCategory}, "regions": []string{"NG-LA"}}}, 200)
	legal, _ := j.submitProof(map[string]any{"requirement_key": "BUSINESS_REGISTRATION", "media_ids": []string{j.workspaceDocument("mason-registration.pdf", "", "", "")}})
	j.request(j.owner, "POST", providerPrefix+"/verification-cases/"+legal+"/refresh", nil, 200)
	j.request(j.owner, "POST", flow+"/submit", nil, 202)
	trade, _ := j.submitProof(map[string]any{"requirement_key": "CATEGORY_ELIGIBILITY", "role": "ARTISAN", "category_key": masonryCategory, "media_ids": []string{j.workspaceDocument("mason-trade.pdf", "CATEGORY_ELIGIBILITY", "ARTISAN", masonryCategory)}})
	review := providerPrefix + "/verification-cases/" + trade + "/eligibility-review"
	j.request(j.owner, "POST", review, nil, 200)
	open := j.openCase("PROVIDER_ELIGIBILITY", "provider-category:"+trade)
	j.request(j.owner, "GET", providerPrefix+"/owner-work-requests", nil, 403)
	j.decideCase(open, "APPROVED")
	j.request(j.owner, "POST", review, nil, 200)
	j.request(j.owner, "GET", providerPrefix+"/owner-work-requests", nil, 200)
	return j.owner
}

func (j *providerJourney) submitProof(body map[string]any) (string, string) {
	j.t.Helper()
	id := j.request(j.owner, "POST", providerPrefix+"/workspaces/"+j.workspace+"/verification-cases", body, 201)["id"].(string)
	path := providerPrefix + "/verification-cases/" + id
	j.request(j.owner, "POST", path+"/submit", nil, 202)
	var proof string
	eventually(j.t, 45*time.Second, "new verification returned by Verification", func() bool {
		r := j.request(j.owner, "GET", path, nil, 200)
		if r["status"] != "VERIFIED" {
			return false
		}
		proof = r["verification_id"].(string)
		return proof != ""
	})
	return id, proof
}

func (j *providerJourney) exerciseDualGrants(other string, colleague *providerJourney) {
	t := j.t
	t.Helper()
	workspace := providerPrefix + "/workspaces/" + j.workspace
	details := map[string]any{"expected_version": 1, "legal_name": "Masonry and Supplies Ltd", "registration_country": "NG", "registration_registry": "CAC", "registration_number": "RC-START-771"}
	j.request(j.owner, "PATCH", workspace, details, 200)
	kinds := []string{"BUSINESS_REGISTRATION_DOCUMENT", "REGISTERED_ADDRESS", "BENEFICIAL_OWNERS", "AUTHORIZED_REPRESENTATIVES", "SIGNATORY_AUTHORITY"}
	var media []string
	for _, kind := range kinds {
		media = append(media, j.workspaceDocument(kind+".pdf", "", "", ""))
	}
	input := map[string]any{"requirement_key": "BUSINESS_REGISTRATION", "media_ids": media[:4], "evidence_types": kinds[:4]}
	j.request(j.owner, "POST", workspace+"/verification-cases", input, 422)
	input["media_ids"], input["evidence_types"] = media, kinds
	common, kyb := j.submitProof(input)
	cases := providerPrefix + "/verification-cases/"
	if j.request(j.owner, "POST", cases+common+"/refresh", nil, 200)["registry_status"] != "REGISTERED" {
		t.Fatal("company registration missing")
	}
	j.request(other, "GET", cases+common, nil, 404)

	// A second business under the same sign-in cannot inherit an existing
	// registration or attach the first company's documents.
	second := *j
	second.workspace = j.request(j.owner, "POST", providerPrefix+"/workspaces", map[string]any{"legal_type": "BUSINESS", "roles": []string{"VENDOR"}}, 201)["workspace_id"].(string)
	if second.workspace == j.workspace {
		t.Fatal("separate company reused workspace")
	}
	another := providerPrefix + "/workspaces/" + second.workspace
	j.request(j.owner, "PATCH", another, details, 200)
	j.request(j.owner, "POST", another+"/verification-cases", input, 422)
	duplicate, _ := second.submitProof(map[string]any{"requirement_key": "BUSINESS_REGISTRATION", "media_ids": []string{second.workspaceDocument("other-registration.pdf", "", "", "")}})
	if j.request(j.owner, "POST", cases+duplicate+"/refresh", nil, 200)["registry_status"] != "REGISTRATION_CONFLICT" {
		t.Fatal("duplicate CAC registration accepted")
	}

	approve := func(role, key string) (string, string) {
		t.Helper()
		doc := j.workspaceDocument(role+".pdf", "CATEGORY_ELIGIBILITY", role, key)
		category := map[string]any{"requirement_key": "CATEGORY_ELIGIBILITY", "role": role, "category_key": key, "media_ids": []string{doc}, "evidence_types": []string{"PRODUCT_PROVENANCE"}}
		if role == "ARTISAN" {
			j.request(j.owner, "POST", workspace+"/verification-cases", category, 400)
			category["evidence_types"] = []string{"TRADE_QUALIFICATION"}
			j.request(j.owner, "POST", workspace+"/verification-cases", category, 422)
			category["media_ids"] = []string{doc, j.workspaceDocument("experience.pdf", "CATEGORY_ELIGIBILITY", role, key)}
			category["evidence_types"] = []string{"TRADE_QUALIFICATION", "WORK_EXPERIENCE"}
		}
		id, proof := j.submitProof(category)
		path := cases + id + "/eligibility-review"
		j.request(j.owner, "POST", path, nil, 200)
		j.decideCase(j.openCase("PROVIDER_ELIGIBILITY", "provider-category:"+id), "APPROVED")
		j.request(j.owner, "POST", path, nil, 200)
		return id, proof
	}
	caps := func() map[string]map[string]any {
		items := j.request(j.owner, "GET", providerPrefix+"/capabilities?workspace_id="+j.workspace, nil, 200)["items"].([]any)
		out := map[string]map[string]any{}
		for _, row := range items {
			x := row.(map[string]any)
			out[x["category_key"].(string)] = x
		}
		return out
	}
	dashboard := providerPrefix + "/dashboard?workspace_id=" + j.workspace + "&view="
	vendor, _ := approve("VENDOR", cementCategory)
	state := caps()
	if state[cementCategory]["role_state"] != "ACTIVE" || state[masonryCategory]["role_state"] != "EVIDENCE_REQUIRED" {
		t.Fatal("one decision activated both roles")
	}
	j.request(j.owner, "GET", dashboard+"VENDOR", nil, 200)
	j.request(j.owner, "GET", dashboard+"ALL", nil, 403)
	j.request(j.owner, "GET", dashboard+"ARTISAN", nil, 403)
	trade, licence := approve("ARTISAN", masonryCategory)
	j.request(j.owner, "GET", dashboard+"ALL", nil, 200)
	j.request(j.owner, "GET", dashboard+"ARTISAN", nil, 200)
	if len(j.request(j.owner, "GET", workspace+"/verification-cases", nil, 200)["items"].([]any)) != 1 {
		t.Fatal("duplicate common proof")
	}
	j.exerciseStaffContact(colleague)
	v := caps()[cementCategory]
	path := providerPrefix + "/roles/" + v["role_id"].(string)
	change := map[string]any{"version": v["version"], "categories": []string{gardenCategory}}
	j.request(other, "POST", path+"/categories", change, 404)
	j.request(j.owner, "POST", path+"/categories", change, 200)
	j.request(j.owner, "POST", path+"/categories", change, 409)
	state = caps()
	if state[gardenCategory]["category_state"] != "EVIDENCE_REQUIRED" || state[cementCategory]["category_state"] != "ACTIVE" {
		t.Fatal("category permission leaked across scopes")
	}
	j.appealRejectedCategory(caps)
	state = caps()
	j.request(j.owner, "POST", path+"/pause", map[string]any{"version": state[cementCategory]["version"]}, 200)
	j.request(j.owner, "GET", dashboard+"ARTISAN", nil, 200)
	j.request(j.owner, "GET", dashboard+"VENDOR", nil, 403)
	renewal := map[string]any{"version": caps()[cementCategory]["version"], "category_case_id": trade}
	j.request(j.owner, "POST", path+"/renew", renewal, 403)
	renewal["category_case_id"] = vendor
	j.request(j.owner, "POST", path+"/renew", renewal, 200)
	expire := func(id, key string) {
		t.Helper()
		path := "/internal/v1/verifications/" + id + "/expire"
		actor := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: j.reviewerID}
		body := map[string]any{"reason_code": "VALIDITY_ELAPSED"}
		mustStatus(t, j.signedCall(platform.AdminService, platform.VerificationService, serviceauth.Delegation{}, "POST", path, body, ids.New().String()), 403)
		requestID := ids.New().String()
		send := func() {
			mustStatus(t, j.signedCall(platform.AdminService, platform.VerificationService, actor, "POST", path, body, requestID), 200)
		}
		if key == masonryCategory {
			j.proofOutage(id, send)
		} else {
			send()
		}
		eventually(t, 90*time.Second, "expire grant via Verification event and Provider sweep", func() bool {
			c := caps()[key]
			return c["role_state"] == "EXPIRED" && c["category_state"] == "EXPIRED"
		})
	}
	expire(licence, masonryCategory)
	j.request(j.owner, "GET", dashboard+"VENDOR", nil, 200)
	j.request(j.owner, "GET", dashboard+"ARTISAN", nil, 403)
	expire(kyb, cementCategory)
	j.request(j.owner, "GET", dashboard+"VENDOR", nil, 403)
	if j.request(j.owner, "GET", another, nil, 200)["id"] != second.workspace {
		t.Fatal("other workspace lost after proof expiry")
	}
}

func (j *providerJourney) appealRejectedCategory(caps func() map[string]map[string]any) {
	t := j.t
	t.Helper()
	upload := func(name string) string {
		return j.workspaceDocument(name+".pdf", "CATEGORY_ELIGIBILITY", "VENDOR", gardenCategory)
	}
	id, proof := j.submitProof(map[string]any{"requirement_key": "CATEGORY_ELIGIBILITY", "role": "VENDOR", "category_key": gardenCategory, "media_ids": []string{upload("garden")}})
	source := providerPrefix + "/verification-cases/"
	path := source + id
	j.request(j.owner, "POST", path+"/eligibility-review", nil, 200)
	parent := j.openCase("PROVIDER_ELIGIBILITY", "provider-category:"+id)
	j.decideCase(parent, "REJECTED")
	j.request(j.owner, "POST", path+"/eligibility-review", nil, 200)
	denied := func() {
		state := caps()
		if state[gardenCategory]["category_state"] != "REJECTED" || state[cementCategory]["category_state"] != "ACTIVE" {
			t.Fatal("decision crossed category scope")
		}
	}
	denied()
	replacement := map[string]any{"verification_id": proof, "reason": "New regional supply certificate", "media_ids": []string{upload("new-garden")}}
	j.request(j.owner, "POST", path+"/reapply", replacement, 409)
	appeal := map[string]any{"verification_id": proof, "grounds": "Review the supplier category on the original certificate"}
	j.request(j.owner, "POST", path+"/appeal", appeal, 202)
	j.request(j.owner, "POST", path+"/appeal", appeal, 409)
	j.decideCase(j.openCase("APPEAL", "appeal:"+parent), "OVERTURNED")
	eventually(t, 90*time.Second, "read exact category appeal decision", func() bool {
		return j.request(j.owner, "GET", path+"/appeal", nil, 200)["state"] == "OVERTURNED"
	})
	denied()
	next := j.request(j.owner, "POST", path+"/reapply", replacement, 201)["id"].(string)
	j.request(j.owner, "POST", source+next+"/submit", nil, 202)
	eventually(t, 45*time.Second, "fresh verification after appeal", func() bool { return j.request(j.owner, "GET", source+next, nil, 200)["status"] == "VERIFIED" })
	j.request(j.owner, "POST", source+next+"/eligibility-review", nil, 200)
	j.decideCase(j.openCase("PROVIDER_ELIGIBILITY", "provider-category:"+next), "APPROVED")
	j.request(j.owner, "POST", source+next+"/eligibility-review", nil, 200)
	state := caps()
	if state[gardenCategory]["category_state"] != "ACTIVE" || state[gardenCategory]["category_case_id"] != next || state[cementCategory]["category_state"] != "ACTIVE" {
		t.Fatal("incorrectly replaced grant")
	}
}
