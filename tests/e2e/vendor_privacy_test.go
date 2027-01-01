package e2e

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

const providerPrefix = platform.VendorArtisanAPIPrefix
const buyerPrefix = "/api/v1/marketplace"

type providerJourney struct {
	*crossEnv
	reviewer, supervisor, owner, email, code, workspace, flow string
	checker                                                   *bizUser
	reviewerID                                                ids.ID
}

func startProviderJourney(t *testing.T, rental bool) *providerJourney {
	t.Helper()
	if rental {
		return startProviderTest(t, []string{"VENDOR"}, "VENDOR_RENTAL")
	}
	return startProviderTest(t, []string{"VENDOR"})
}

func startProviderTest(t *testing.T, roles []string, categories ...string) *providerJourney {
	t.Helper()
	return startProviderTestForSources(t, false, roles, categories...)
}

func startProviderTestForSources(t *testing.T, withOwner bool, roles []string, categories ...string) *providerJourney {
	t.Helper()
	p := startCrossPlatformWithOwner(t, withOwner)
	if len(categories) > 0 {
		// Restrict category activation to this disposable, loopback test rail.
		allowed := `"MANAGER_FEE","` + strings.Join(categories, `","`) + `"`
		for _, env := range []map[string]string{p.apiEnv[platform.PaymentService], p.env[platform.PaymentService]} {
			env["PAYMENT_PROVIDER_CONFIG"] = strings.Replace(env["PAYMENT_PROVIDER_CONFIG"], `"MANAGER_FEE"`, allowed, 1)
		}
		p.startAPI(platform.PaymentService)
		p.restartWorker(platform.PaymentService)
		for _, env := range []map[string]string{p.apiEnv[platform.MarketplaceService], p.env[platform.MarketplaceService]} {
			env["VENDOR_ARTISAN_SERVICE_URL"] = p.internal[platform.ArtisanService]
			env["MEDIA_SERVICE_URL"] = p.internal[platform.MediaDocumentService]
		}
		p.startAPI(platform.MarketplaceService)
		p.restartWorker(platform.MarketplaceService)
		p.run(string(platform.ArtisanService)+"-migrate", map[string]string{"DATABASE_URL": p.dbs[platform.ArtisanService]}, "catalogue", "--apply")
	}
	otp := base64.RawURLEncoding.EncodeToString(security.RandomBytes(32))
	for _, env := range []map[string]string{p.apiEnv[platform.ArtisanService], p.env[platform.ArtisanService]} {
		env["VENDOR_ARTISAN_OTP_KEY"] = otp
		env["ARTISAN_LEGACY_SELF_REGISTRATION"] = "false"
		env["NOTIFICATION_SERVICE_URL"] = p.internal[platform.NotificationService]
		env["ADMIN_SERVICE_URL"] = p.internal[platform.AdminService]
		env["PAYMENT_SERVICE_URL"] = p.internal[platform.PaymentService]
		env["MEDIA_SERVICE_URL"] = p.internal[platform.MediaDocumentService]
	}
	p.startAPI(platform.ArtisanService)
	p.restartWorker(platform.ArtisanService)
	j := &providerJourney{crossEnv: p}
	j.reviewer, j.reviewerID = p.domainUser(platform.DomainAdmin, "reviewer@admin.cross")
	j.supervisor, _ = p.domainUser(platform.DomainAdmin, "supervisor@admin.cross")
	j.checker = p.adminMFA(j.supervisor)
	return j.newProvider("garden-vendor@example.test", roles)
}

// Keep the signed-in reviewers while giving each company a distinct owner.
func (base *providerJourney) newProvider(email string, roles []string) *providerJourney {
	base.t.Helper()
	j := &providerJourney{crossEnv: base.crossEnv, reviewer: base.reviewer, reviewerID: base.reviewerID, supervisor: base.supervisor, checker: base.checker, email: email}
	j.owner, _ = j.codeSignUp(providerPrefix, j.email)
	j.code = j.capturedCode(j.email)
	draft := j.request(j.owner, "POST", providerPrefix+"/onboarding", map[string]any{"legal_type": "BUSINESS", "roles": roles}, 201)
	j.workspace = draft["workspace_id"].(string)
	j.flow = draft["id"].(string)
	return j
}

func (j *providerJourney) request(token, method, path string, body any, status int) map[string]any {
	j.t.Helper()
	key := ""
	if method != "GET" && !strings.Contains(path, "/auth/") {
		key = ids.New().String()
	}
	r := send(j.t, method, j.gateway+path, token, "", body, key)
	if r.status != status {
		j.t.Fatalf("%s %s expected %d got %d: %s", method, path, status, r.status, r.body)
	}
	return j.checked(r, status)
}

// lists says that a list shows the record to one person, and to another not.
func (j *providerJourney) lists(path, id, token string, others ...string) {
	j.t.Helper()
	if s := asText(j.request(token, "GET", path, nil, 200)); !strings.Contains(s, id) {
		j.t.Fatalf("%s does not show %s: %s", path, id, s)
	}
	for _, other := range others {
		if s := asText(j.request(other, "GET", path, nil, 200)); strings.Contains(s, id) {
			j.t.Fatalf("%s shows %s to somebody else", path, id)
		}
	}
}

func (j *providerJourney) stepUp() {
	j.t.Helper()
	path := providerPrefix + "/auth/step-up"
	c := j.request(j.owner, "POST", path+"/request", nil, 202)
	var code string
	eventually(j.t, 25*time.Second, "fresh provider step-up", func() bool { code = j.capturedCode(j.email); return code != j.code })
	j.request(j.owner, "POST", path+"/verify", map[string]any{"challenge_id": c["challenge_id"], "code": code}, 200)
	j.code = code
}

func (j *providerJourney) admin(check bool, path string, body any, status int) map[string]any {
	j.t.Helper()
	actor, code := j.reviewer, ""
	if check {
		actor, code = j.supervisor, j.checker.code(j.t)
	}
	return j.checked(adminRequest(j.t, j.gateway, actor, "POST", path, body, code, ids.New().String()), status)
}

func (j *providerJourney) openCase(kind, source string) string {
	j.t.Helper()
	var result string
	eventually(j.t, 75*time.Second, "Admin case for "+kind, func() bool {
		cases := j.checked(adminRequest(j.t, j.gateway, j.reviewer, "GET", "/cases?kind="+kind+"&state=OPEN", nil, "", ""), 200)
		for _, item := range cases["items"].([]any) {
			c := item.(map[string]any)
			if c["source_reference"] == source {
				result = c["id"].(string)
				return true
			}
		}
		return false
	})
	return result
}

func (j *providerJourney) decideCase(id, outcome string) {
	j.t.Helper()
	path := "/cases/" + id
	j.admin(false, path+"/claim", map[string]any{}, 200)
	j.admin(false, path+"/propose", map[string]any{"outcome": outcome, "rationale": "Reviewed the supplied evidence"}, 200)
	j.admin(true, path+"/decide", map[string]string{"rationale": "Checked the exact decision and policy"}, 200)
}

// TestProviderPrivacyClosureRealProcess checks a hold, export and final
// account session revocation through the gateway against independent owners.
func TestProviderPrivacyClosureRealProcess(t *testing.T) {
	j := startProviderJourney(t, false)
	exerciseProviderRegistration(t, j)
	owner := j.owner
	privacy := providerPrefix + "/privacy"
	prefs := map[string]any{"version": 1, "accessible_format": "SCREEN_READER", "optional_consent": false}
	j.request(owner, "POST", privacy+"/preferences", prefs, 200)
	j.request(owner, "POST", privacy+"/preferences", prefs, 409)
	j.stepUp()
	exp := j.request(owner, "POST", privacy+"/requests", map[string]any{"action": "EXPORT", "detail": "Check personal data before closure"}, 202)["id"].(string)
	input := map[string]any{"version": 1, "detail": "Closing a dormant company workspace"}
	closeID := j.request(owner, "POST", providerPrefix+"/workspaces/"+j.workspace+"/closure-requests", input, 202)["id"].(string)
	path := privacy + "/requests/" + closeID
	export := privacy + "/requests/" + exp
	j.request(owner, "GET", export+"/export", nil, 404)
	j.request(owner, "POST", path+"/complete", map[string]int{"version": 1}, 409)
	caseID := j.openCase("PRIVACY_REQUEST", "provider-privacy:"+closeID)
	h := j.admin(false, "/vendor-artisan/privacy/"+caseID+"/holds", map[string]any{"policy_ref": "PRESERVE-V1", "reason": "Preserve documents until review", "expires_at": time.Now().UTC().Add(time.Hour)}, 201)
	hold := "/vendor-artisan/holds/" + h["id"].(string) + "/decide"
	j.admin(true, hold, map[string]any{"version": 1, "decision": "ACTIVE", "reason": "Confirmed preservation policy"}, 200)
	j.decideCase(caseID, "APPROVED")
	j.decideCase(j.openCase("PRIVACY_REQUEST", "provider-privacy:"+exp), "APPROVED")
	eventually(t, 90*time.Second, "hold blocks workspace closure", func() bool {
		r := j.request(owner, "GET", path, nil, 200)
		return r["state"] == "BLOCKED" && r["reason"] == "LEGAL_HOLD"
	})
	eventually(t, 90*time.Second, "personal export while records are preserved", func() bool {
		return j.request(owner, "GET", export, nil, 200)["state"] == "COMPLETED"
	})
	// The initial ten-minute step-up is still valid for this export. Avoid a second challenge within the resend window.
	data := j.request(owner, "GET", export+"/export", nil, 200)
	if data["email"] != j.email || data["accessible_format"] != "SCREEN_READER" || data["optional_consent"] != false || len(data["workspaces"].([]any)) != 1 {
		t.Fatal("personal export scope")
	}
	j.request(owner, "POST", path+"/complete", map[string]int{"version": 2}, 409)
	j.admin(true, hold, map[string]any{"version": 2, "decision": "LIFTED", "reason": "Preservation review complete"}, 200)
	var version any
	eventually(t, 100*time.Second, "Payment and Admin clearance ready", func() bool {
		r := j.request(owner, "GET", path, nil, 200)
		version = r["version"]
		return r["state"] == "READY"
	})
	j.stepUp()
	if j.request(owner, "POST", path+"/complete", map[string]any{"version": version}, 200)["state"] != "COMPLETED" {
		t.Fatal("closure not completed")
	}
	j.request(owner, "GET", providerPrefix+"/me", nil, 401)
	j.request(owner, "GET", "/api/v1/artisan/me", nil, 401)
	j.checkProviderDelivery()
}
