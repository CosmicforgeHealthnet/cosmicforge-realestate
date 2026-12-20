package integration

import (
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"maps"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

// A synthetic Business source attests a review requested by this representative.
// No live organisation, Verification case or protected file is contacted.
func companyRequest(d serviceauth.Delegation, ref string) map[string]any {
	workspace, party, member, kyb, evidence := ids.New().String(), ids.New().String(), ids.New().String(), ids.New().String(), ids.New().String()
	sum := sha256.Sum256([]byte(strings.Join([]string{"company-workspace-v1", ref, d.OrganizationID.String(), workspace, party, d.ActorID.String(), member, kyb, evidence, "7", "PROTECTIVE_REVIEW_REQUEST"}, "\n")))
	return map[string]any{"kind": "COMPANY_WORKSPACE", "title": "Company workspace review", "source_reference": ref, "attributes": map[string]string{
		"organisation_id": d.OrganizationID.String(), "workspace_id": workspace, "party_id": party, "representative_account_id": d.ActorID.String(),
		"membership_id": member, "kyb_case_id": kyb, "evidence_id": evidence, "source_version": "7", "reason_code": "PROTECTIVE_REVIEW_REQUEST", "digest": hex.EncodeToString(sum[:]),
	}}
}

func TestAdminCompanyWorkspaceIsReviewOnly(t *testing.T) {
	sealer, err := totp.NewSealer("company-test", []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	clk := &clock{now: time.Now().UTC()}
	k := domaintest.New(t, platform.AdminService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Now = clk.Now
		return usecases.NewWith(rt, usecases.Deps{Sealer: sealer})
	})
	check := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	sup := k.Account("supervisor@admin.test")
	rev := k.Account("company-review@admin.test")
	enrollment := check(k.Actor(sup, "POST", "/mfa/enrol", "", nil), 201)
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(enrollment["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	check(k.Actor(sup, "POST", "/mfa/confirm", "", map[string]string{"code": clk.code(secret)}), 200)
	act := func(path, key string, body any) domaintest.Response {
		return k.ActorWithHeaders(sup, "POST", path, key, body, map[string]string{usecases.HeaderMFA: clk.code(secret)})
	}
	check(act("/accounts/"+rev.String()+"/roles", "workspace-roles", map[string]any{"roles": []string{"REVIEWER", "SUPERVISOR"}, "reason": "Check same-person approval refusal."}), 200)
	const business = platform.BusinessOperationsService
	origin := serviceauth.Delegation{ActorDomain: platform.DomainBusinessOperations, ActorID: ids.New(), OrganizationID: ids.New()}
	ref := "company-workspace:" + ids.New().String()
	in := companyRequest(origin, ref)
	attrs := in["attributes"].(map[string]string)
	read := "/cases/by-source?kind=COMPANY_WORKSPACE&reference=" + url.QueryEscape(ref)
	post := func(d serviceauth.Delegation, key string, body any) domaintest.Response {
		return k.ServiceAs(business, d, "POST", "/cases", key, body)
	}
	check(k.ServiceAs(platform.MarketplaceService, origin, "POST", "/cases", "other-service", in), 403)
	check(k.Service(business, origin.OrganizationID, "POST", "/cases", "org-only", in), 403)
	wrongActor, wrongDomain, wrongOrg := origin, origin, origin
	wrongActor.ActorID = ids.New()
	wrongDomain.ActorDomain = platform.DomainAdmin
	wrongOrg.OrganizationID = ids.New()
	check(post(wrongDomain, "other-domain", in), 403)
	for field, value := range map[string]string{"kyb_case_id": "", "evidence_id": "", "source_version": "07", "workspace_id": ids.New().String(), "digest": strings.Repeat("0", 64), "custom_name": "Company", "membership_id": attrs["party_id"]} {
		bad, fields := maps.Clone(in), maps.Clone(attrs)
		fields[field] = value
		bad["attributes"] = fields
		check(post(origin, "bad-"+field, bad), 400)
	}
	bare := maps.Clone(in)
	bare["attributes"] = map[string]string{"organisation_id": origin.OrganizationID.String(), "representative_account_id": origin.ActorID.String(), "digest": attrs["digest"]}
	check(post(origin, "bare", bare), 400)
	for field, value := range map[string]any{"amount_minor": 4200, "subject_account_id": ids.New(), "subject_service": string(platform.ArtisanService), "summary": "Act against a target"} {
		bad := maps.Clone(in)
		bad[field] = value
		check(post(origin, "bad-"+field, bad), 400)
	}
	opened := check(post(origin, "company-open", in), 201)
	id := opened["id"].(string)
	if opened["review_only"] != true || opened["organisation_id"] != origin.OrganizationID.String() || opened["state"] != "OPEN" {
		t.Fatal("missing review basis")
	}
	// Scope must also hold before middleware serves an idempotency replay.
	for _, d := range []serviceauth.Delegation{wrongOrg, wrongActor} {
		check(post(d, "company-open", in), 403)
		check(post(d, "new-reference-key", companyRequest(d, ref)), 404)
		check(k.ServiceAs(business, d, "GET", read, "", nil), 404)
	}
	check(k.Service(business, origin.OrganizationID, "GET", read, "", nil), 403)
	check(k.ServiceAs(business, wrongDomain, "GET", read, "", nil), 403)
	check(k.ServiceAs(platform.MarketplaceService, origin, "GET", read, "", nil), 403)
	check(k.ServiceAs(business, origin, "GET", read+"&reference="+url.QueryEscape(ref), "", nil), 403)
	if check(post(origin, "company-open", in), 201)["id"] != id || check(post(origin, "company-repeat", in), 200)["id"] != id {
		t.Fatal("duplicate case")
	}
	check(post(origin, "company-rebind", companyRequest(origin, ref)), 409)
	path := "/cases/" + id
	check(k.Actor(rev, "GET", path, "", nil), 403)
	hidden := func(r domaintest.Response) {
		t.Helper()
		check(r, 200)
		for _, field := range []string{"digest", "workspace_id", "kyb_case_id", "representative_account_id", "evidence_id"} {
			if strings.Contains(string(r.Raw), attrs[field]) {
				t.Fatalf("disclosed %s", field)
			}
		}
	}
	hidden(k.Actor(rev, "GET", "/cases?kind=COMPANY_WORKSPACE", "", nil))
	hidden(k.Actor(rev, "POST", path+"/claim", "company-claim", map[string]int{"version": 1}))
	detail := check(k.Actor(rev, "GET", path, "", nil), 200)["case"].(map[string]any)
	if detail["attributes"].(map[string]any)["digest"] != attrs["digest"] || detail["organisation_id"] != origin.OrganizationID.String() {
		t.Fatal("missing claimed evidence")
	}
	check(k.Actor(sup, "GET", path, "", nil), 403)
	if _, err = k.RT.Pool.Exec(t.Context(), "UPDATE review_cases SET organisation_id=$2,version=version+1 WHERE id=$1", id, wrongOrg.OrganizationID); err == nil {
		t.Fatal("company binding mutable")
	}
	proposal := map[string]any{"outcome": "SUPPORTED", "rationale": "Covered by the submitted protective request."}
	propose := func(key string) domaintest.Response { return k.Actor(rev, "POST", path+"/propose", key, proposal) }
	check(propose("company-no-basis"), 409)
	proposal["version"] = 2
	proposal["evidence_digest"] = strings.Repeat("a", 64)
	check(propose("company-wrong-basis"), 409)
	proposal["evidence_digest"] = attrs["digest"]
	proposal["outcome"] = "RESTRICT"
	check(propose("company-invalid-action"), 400)
	proposal["outcome"] = "SUPPORTED"
	hidden(propose("company-supported"))
	decision := map[string]any{"version": 3, "rationale": "Independently reviewed the specific company request.", "evidence_digest": attrs["digest"]}
	check(k.Actor(rev, "POST", path+"/decide", "company-self", decision), 403)
	check(k.Actor(sup, "POST", path+"/decide", "company-no-mfa", decision), 403)
	decision["version"] = 2
	check(act(path+"/decide", "company-stale", decision), 409)
	decision["version"] = 3
	decision["evidence_digest"] = strings.Repeat("1", 64)
	check(act(path+"/decide", "company-wrong-proof", decision), 409)
	decision["evidence_digest"] = attrs["digest"]
	ticket := check(k.Actor(sup, "GET", path, "", nil), 200)["case"].(map[string]any)
	if ticket["state"] != "PROPOSED" || ticket["version"] != 3.0 || ticket["attributes"].(map[string]any)["digest"] != attrs["digest"] {
		t.Fatal("denied decision altered proposal")
	}
	hidden(act(path+"/decide", "company-decide", decision))
	hidden(act(path+"/decide", "company-decide", decision))
	if _, err = k.RT.Pool.Exec(t.Context(), "UPDATE review_cases SET rationale='new rationale after decision',version=version+1 WHERE id=$1", id); err == nil {
		t.Fatal("final review mutable")
	}
	for _, row := range []map[string]any{check(k.ServiceAs(business, origin, "GET", read, "", nil), 200), check(post(origin, "company-recover", in), 200)} {
		if row["review_only"] != true || row["source_service"] != string(business) || row["source_reference"] != ref || row["organisation_id"] != origin.OrganizationID.String() || row["id"] != id || row["version"] != 4.0 || row["state"] != "DECIDED" || row["outcome"] != "SUPPORTED" || row["proposed_by"] != rev.String() || row["decided_by"] != sup.String() || row["rationale"] != nil || row["proposed_rationale"] != nil {
			t.Fatalf("wrong review receipt: %v", row)
		}
		for name, value := range attrs {
			if row["attributes"].(map[string]any)[name] != value {
				t.Fatalf("changed basis: %s", name)
			}
		}
	}
	check(k.ServiceAs(business, origin, "POST", path+"/appeals", "company-appeal", map[string]string{"appellant_reference": ref, "grounds": "No standing enforcement to appeal."}), 409)
	check(k.Actor(rev, "POST", "/restrictions", "company-restrict", map[string]any{"case_id": id, "subject_service": "professional-services-service", "subject_account_id": ids.New(), "reason": "No collateral restriction is allowed."}), 409)
	if len(k.Business.Calls()) != 0 {
		t.Fatal("company review called an enforcement endpoint")
	}
}
