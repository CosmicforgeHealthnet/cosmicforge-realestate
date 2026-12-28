package e2e

import (
	"fmt"
	"testing"
	"time"
)

// Use the privacy journey's running services but no existing identities.
// The only mailbox here is the test Notification capture.
func exerciseProviderRegistration(t *testing.T, shared *providerJourney) {
	t.Helper()
	const auth = providerPrefix + "/auth/"
	const onboarding = providerPrefix + "/onboarding"
	var colleague *providerJourney
	for i, roles := range [][]string{{"VENDOR"}, {"ARTISAN"}, {"VENDOR", "ARTISAN"}} {
		j := &providerJourney{crossEnv: shared.crossEnv, email: fmt.Sprintf("start-%d@example.test", i)}
		request := map[string]any{"email": j.email, "phone": testPhone(j.email), "display_name": "New Provider"}
		challenge := j.request("", "POST", auth+"register", request, 202)
		j.code = j.capturedCode(j.email)
		verify := map[string]any{"challenge_id": challenge["challenge_id"], "code": j.code}
		session := j.request("", "POST", auth+"otp/verify", verify, 200)
		j.request("", "POST", auth+"otp/verify", verify, 400)
		j.owner = session["access_token"].(string)
		opts := j.request(j.owner, "GET", onboarding+"/options", nil, 200)
		if len(opts["paths"].([]any)) != 6 || len(opts["roles"].([]any)) != 2 {
			t.Fatal("unexpected registration choices")
		}
		j.request(j.owner, "POST", onboarding, map[string]any{"legal_type": "INDIVIDUAL", "roles": []string{"BOTH"}}, 400)
		var company string
		for _, legal := range []string{"INDIVIDUAL", "BUSINESS"} {
			body := map[string]any{"roles": roles, "legal_type": legal}
			draft := j.request(j.owner, "POST", onboarding, body, 201)
			path := onboarding + "/" + draft["id"].(string)
			for _, role := range roles {
				details := map[string]any{"merchant_models": []string{"RETAIL"}, "categories": []string{"vendor/building-materials-construction-supplies/cement-concrete-aggregates"}}
				if role == "ARTISAN" {
					details = map[string]any{"regions": []string{"NG-LA"}, "categories": []string{"artisan/building-construction-trades/masonry-bricklaying"}}
				}
				j.request(j.owner, "PUT", path+"/role-details/"+role, map[string]any{"expected_version": 1, "details": details}, 200)
				if j.request(j.owner, "POST", onboarding, body, 200)["id"] != draft["id"] {
					t.Fatal("resume replaced draft")
				}
			}
			submitted := j.request(j.owner, "POST", path+"/submit", nil, 202)
			for _, role := range roles {
				if submitted["applications"].(map[string]any)[role].(map[string]any)["state"] != "EVIDENCE_REQUIRED" {
					t.Fatal("application bypassed verification")
				}
			}
			common := "IDENTITY"
			if legal == "BUSINESS" {
				common = "BUSINESS_REGISTRATION"
				company = path
				j.workspace = draft["workspace_id"].(string)
				j.flow = draft["id"].(string)
			}
			items := j.request(j.owner, "GET", path+"/requirements", nil, 200)["items"].([]any)
			if len(items) != len(roles)+1 || items[0].(map[string]any)["requirement_key"] != common {
				t.Fatal("incorrect case requirements")
			}
			j.request(shared.owner, "GET", path+"/requirements", nil, 404)
		}
		if i != 2 {
			j.exerciseAdditionalRole(roles[0])
			colleague = j
			continue
		}
		j.reviewer, j.supervisor, j.checker, j.reviewerID = shared.reviewer, shared.supervisor, shared.checker, shared.reviewerID
		destination := map[string]any{"email": "changed-start@example.test"}
		j.request(j.owner, "POST", auth+"email-change", destination, 403)
		j.exerciseDualGrants(shared.owner, colleague)
		change := j.request(j.owner, "POST", auth+"email-change", destination, 202)
		newCode := j.capturedCode(destination["email"].(string))
		proof := map[string]any{"challenge_id": change["challenge_id"], "code": newCode}
		j.request("", "POST", auth+"recovery/verify", proof, 400)
		mustStatus(t, send(t, "POST", j.gateway+auth+"email-change/verify", j.owner, "", proof, ""), 204)
		j.request(j.owner, "GET", providerPrefix+"/me", nil, 401)
		j.request("", "POST", auth+"refresh", map[string]any{"refresh_token": session["refresh_token"]}, 401)
		recovery := j.request("", "POST", auth+"recovery", destination, 202)
		var current string
		eventually(t, 35*time.Second, "deliver account recovery", func() bool { current = j.capturedCode(destination["email"].(string)); return current != newCode })
		claim := map[string]any{"challenge_id": recovery["challenge_id"], "code": current}
		recovered := j.request("", "POST", auth+"recovery/verify", claim, 200)
		if recovered["account_id"] != session["account_id"] {
			t.Fatal("account changed after recovery")
		}
		j.request("", "POST", auth+"recovery/verify", claim, 400)
		j.request(recovered["access_token"].(string), "GET", company, nil, 200)
		refresh := map[string]any{"refresh_token": recovered["refresh_token"]}
		rotated := j.request("", "POST", auth+"refresh", refresh, 200)
		j.request("", "POST", auth+"refresh", refresh, 401)
		j.request(rotated["access_token"].(string), "GET", providerPrefix+"/me", nil, 401)
	}
}
