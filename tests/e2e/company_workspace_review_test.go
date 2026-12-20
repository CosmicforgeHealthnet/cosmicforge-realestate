package e2e

import (
	"maps"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const reviewPOPrefix = "/api/v1/property-operations"

// Authenticate the personal account independently. Linking requires a fresh
// Owner MFA session and explicit consent from the canonical account.
func linkReviewOwner(t *testing.T, p *crossEnv, account string) ids.ID {
	t.Helper()
	token, owner := p.activeOwner(t)
	const prefix = "/api/v1/owner"
	doc := p.platformEnv.upload(t, token, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("representative identity"))
	mustStatus(t, p.as(token, "POST", prefix+"/verification", map[string]any{"evidence": []map[string]any{{"media_id": doc, "evidence_type": "ID_DOCUMENT_FRONT"}}}), 201)
	eventually(t, 45*time.Second, "verified separate personal identity", func() bool {
		r := p.as(token, "GET", prefix+"/verification", nil)
		return r.status == 200 && strings.Contains(string(r.body), `"status":"VERIFIED"`)
	})
	recovery := p.secureOwnerFixture(token)
	me := dataMap(t, p.as(token, "GET", prefix+"/me", nil), 200)
	challenge := dataMap(t, p.asUser("", "POST", prefix+"/auth/login", map[string]any{"email": me["email"], "password": "correct horse battery"}, ""), 200)
	if challenge["status"] != "MFA_REQUIRED" {
		t.Fatal("expected personal MFA challenge")
	}
	login := dataMap(t, p.asUser("", "POST", prefix+"/auth/mfa/verify", map[string]any{"method": "RECOVERY_CODE", "mfa_token": challenge["mfa"].(map[string]any)["mfa_token"], "code": recovery}, ""), 200)
	if login["status"] != "AUTHENTICATED" || login["account"].(map[string]any)["account_id"] != owner.String() {
		t.Fatal("personal login did not match the verified owner")
	}
	mustStatus(t, p.as(account, "POST", reviewPOPrefix+"/auth/link", map[string]any{"origin": "OWNER", "access_token": login["tokens"].(map[string]any)["access_token"], "consent": true}), 204)
	ws := dataMap(t, p.as(account, "POST", reviewPOPrefix+"/workspaces/import-origin", map[string]string{"origin": "OWNER"}), 200)
	if ws["kind"] != "INDIVIDUAL" || ws["role"] != "OWNER" {
		t.Fatal("wrong personal workspace")
	}
	return ids.MustParse(ws["id"].(string))
}

// No seeded company, source approval or Admin decision. Only the negative
// counterpart probes use fixture-signed service identities.
func TestPOJ26CompanyWorkspaceReviewRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("requires the consolidated company workspace mapping")
	}
	p := startCrossPlatform(t)
	reviewer, reviewerID := p.domainUser(platform.DomainAdmin, "reviewer@admin.cross")
	supervisor, supervisorID := p.domainUser(platform.DomainAdmin, "supervisor@admin.cross")
	checker := p.adminMFA(supervisor)
	type obj = map[string]any
	type company struct {
		ID             ids.ID `json:"organisation_id"`
		Representative ids.ID `json:"representative_account_id"`
		Version        int64
		State          string
	}
	profile := func(b *bizEnv) company {
		t.Helper()
		return dataOf[company](t, b.must(b.owner, "GET", "/organisation", nil, 200))
	}
	const wsPath = reviewPOPrefix + "/workspaces/"
	setup := func(b *bizEnv) (string, ids.ID) {
		t.Helper()
		b.stepUp(b.owner)
		auth := dataMap(t, p.as("", "POST", reviewPOPrefix+"/auth/exchange", obj{"origin": "BUSINESS", "access_token": b.owner.access, "create_account": true}), 200)
		access := auth["access_token"].(string)
		ws := dataMap(t, p.as(access, "POST", wsPath+"import-origin", obj{"origin": "BUSINESS"}), 200)
		if ws["kind"] != "BUSINESS" || ws["role"] != "REPRESENTATIVE" || ws["id"] == b.owner.org.String() {
			t.Fatal("wrong Business representative workspace")
		}
		return access, ids.MustParse(ws["id"].(string))
	}
	selectWorkspace := func(access string, ws ids.ID) string {
		t.Helper()
		selected := dataMap(t, p.as(access, "POST", wsPath+ws.String()+"/switch", nil), 200)
		if selected["workspace"].(obj)["id"] != ws.String() {
			t.Fatal("wrong workspace selected")
		}
		return selected["access_token"].(string)
	}
	other := onboardBusinessAs(t, p, "Court Logistics", "RC5832097")
	otherAccess, otherWS := setup(other)
	unrelated := profile(other)
	b := onboardBusinessAs(t, p, "Court Homes", "RC5832098")
	access, ws := setup(b)
	personal := linkReviewOwner(t, p, access)
	personalToken := selectWorkspace(access, personal)
	scoped := selectWorkspace(access, ws)
	initial := profile(b)
	kyb := dataOf[obj](t, b.must(b.owner, "GET", "/organisation/verification", nil, 200))
	if initial.ID != b.owner.org || initial.Representative != b.owner.account || initial.State != "ACTIVE" || kyb["provider_status"] != "VERIFIED" || unrelated.State != "ACTIVE" || unrelated.ID == initial.ID || ws == otherWS || personal == ws {
		t.Fatal("expected separate verified companies and personal workspace")
	}

	const lifecycle = "/organisation/lifecycle"
	const intake = lifecycle + "/reviews"
	review := ids.New()
	operation := obj{"state": "SUSPENDED", "version": initial.Version, "reason": "Voluntary protective suspension", "company_review": obj{"review_id": review}}
	approval := b.approval("ORGANISATION_STATE_CHANGE", "approvals:decide", "", nil, "", operation, "COMPANY", initial.ID)
	approved := dataOf[obj](t, b.must(b.owner, "GET", "/approvals/"+approval.String(), nil, 200))
	request := approved["approval"].(obj)
	votes := request["decisions"].([]any)
	mapping := approved["context"].(obj)["operation"].(obj)["company_review"].(obj)
	if request["state"] != "APPROVED" || request["requester_id"] != initial.Representative.String() || len(votes) != 1 || votes[0].(obj)["actor_id"] != b.approver.account.String() || votes[0].(obj)["outcome"] != "APPROVED" || mapping["review_id"] != review.String() || mapping["workspace_id"] != ws.String() || mapping["party_id"] == nil {
		t.Fatal("company approval did not bind the independent decision and workspace")
	}
	operation["approval_id"] = approval
	bad := maps.Clone(operation)
	bad["approval_id"] = ids.New()
	b.must(b.owner, "POST", intake, bad, 409)
	b.must(b.approver, "POST", intake, operation, 403)
	other.must(other.owner, "POST", intake, operation, 409)
	read := func(state, outcome string) obj {
		t.Helper()
		raw := b.must(b.owner, "POST", intake, operation, 200)
		row := dataOf[obj](t, raw)
		if row["state"] != state || row["outcome"] != outcome || row["review_only"] != true || strings.Contains(string(raw.body), reviewerID.String()) || strings.Contains(string(raw.body), supervisorID.String()) || strings.Contains(string(raw.body), kyb["case_id"].(string)) {
			t.Fatal("incorrect or unsafe company receipt")
		}
		citation := row["company_review"].(obj)
		if citation["review_id"] != review.String() || len(citation["evidence_digest"].(string)) != 64 {
			t.Fatal("review basis missing")
		}
		return citation
	}
	opened := read("OPEN", "")
	if opened["case_version"] != 1.0 || !maps.Equal(opened, read("OPEN", "")) {
		t.Fatal("intake retry did not retain the open case")
	}
	caseID := opened["case_id"].(string)
	path := "/cases/" + caseID
	ref := "company-workspace:" + review.String()
	lookup := "/internal/v1/cases/by-source?kind=COMPANY_WORKSPACE&reference=" + url.QueryEscape(ref)
	for _, d := range []serviceauth.Delegation{
		{ActorDomain: platform.DomainBusinessOperations, ActorID: b.owner.account, OrganizationID: other.owner.org},
		{ActorDomain: platform.DomainBusinessOperations, ActorID: b.approver.account, OrganizationID: b.owner.org},
	} {
		r := mustStatus(t, p.signedCall(platform.BusinessOperationsService, platform.AdminService, d, "GET", lookup, nil, ""), 404)
		if strings.Contains(string(r.body), caseID) {
			t.Fatal("foreign company read private review")
		}
	}
	admin := func(token, method, suffix string, body any, code string, want int) obj {
		t.Helper()
		r := mustStatus(t, adminRequest(t, p.gateway, token, method, path+suffix, body, code, ids.New().String()), want)
		if want != 200 {
			return nil
		}
		return dataOf[obj](t, r)
	}
	admin(reviewer, "GET", "", nil, "", 403)
	admin(reviewer, "POST", "/claim", obj{"version": 1}, "", 200)
	detail := admin(reviewer, "GET", "", nil, "", 200)["case"].(obj)
	basis := detail["attributes"].(obj)
	if detail["source_reference"] != ref || detail["organisation_id"] != initial.ID.String() || detail["kind"] != "COMPANY_WORKSPACE" || detail["review_only"] != true || basis["workspace_id"] != ws.String() || basis["party_id"] != mapping["party_id"] || basis["representative_account_id"] != b.owner.account.String() || basis["kyb_case_id"] != kyb["case_id"] || basis["evidence_id"] != approval.String() || basis["source_version"] != strconv.FormatInt(initial.Version, 10) || basis["digest"] != opened["evidence_digest"] {
		t.Fatal("company evidence did not reach the assigned reviewer")
	}
	proposal := obj{"version": 2, "outcome": "SUPPORTED", "rationale": "Reviewed the voluntary request for this company.", "evidence_digest": basis["digest"]}
	admin(reviewer, "POST", "/propose", proposal, "", 200)
	decision := obj{"version": 3, "rationale": "Independent check of the reviewed company and scope.", "evidence_digest": basis["digest"]}
	admin(reviewer, "POST", "/decide", decision, "", 403)
	admin(supervisor, "POST", "/decide", decision, "", 403)
	result := admin(supervisor, "POST", "/decide", decision, checker.code(t), 200)
	if result["review_only"] != true || result["proposed_by"] != reviewerID.String() || result["decided_by"] != supervisorID.String() || result["outcome"] != "SUPPORTED" {
		t.Fatal("reviewer and supervisor did not independently decide the requested review")
	}
	cited := read("DECIDED", "SUPPORTED")
	if cited["case_id"] != caseID || cited["case_version"] != 4.0 || cited["evidence_digest"] != basis["digest"] || profile(b) != initial {
		t.Fatal("review changed the company or evidence")
	}
	selectWorkspace(access, ws)
	invalid := maps.Clone(cited)
	invalid["case_version"] = 3
	bad = maps.Clone(operation)
	bad["company_review"] = invalid
	b.must(b.owner, "POST", lifecycle, bad, 409)
	if profile(b) != initial {
		t.Fatal("stale decision changed the company")
	}

	apply := maps.Clone(operation)
	apply["company_review"] = cited
	b.stepUp(b.owner)
	key := ids.New().String()
	for range 2 {
		receipt := dataMap(t, send(t, "POST", p.gateway+"/api/v1/business"+lifecycle, b.owner.access, "", apply, key), 200)
		if receipt["state"] != "SUSPENDED" || receipt["version"] != float64(initial.Version+1) {
			t.Fatal("voluntary suspension was not idempotent")
		}
	}
	suspended := initial
	suspended.State, suspended.Version = "SUSPENDED", initial.Version+1
	if profile(b) != suspended || profile(other) != unrelated {
		t.Fatal("wrong organisation affected")
	}
	mustStatus(t, p.as(access, "POST", wsPath+ws.String()+"/switch", nil), 404)
	mustStatus(t, p.as(scoped, "GET", wsPath+ws.String()+"/properties", nil), 404)
	mustStatus(t, p.as(personalToken, "GET", wsPath+personal.String()+"/properties", nil), 200)
	selectWorkspace(access, personal)
	selectWorkspace(otherAccess, otherWS)
	t.Log("POJ-26: voluntary company action retained the linked personal workspace and unrelated organisation")
}
