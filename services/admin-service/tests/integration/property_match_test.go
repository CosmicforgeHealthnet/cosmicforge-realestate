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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

func matchRequest(ref string, comparison ids.ID) map[string]any {
	legacy := ids.New().String() // A legacy ID collision is allowed, but proves no equivalence.
	owner, business, ow, bw, oc, bc := ids.New().String(), ids.New().String(), ids.New().String(), ids.New().String(), ids.New().String(), ids.New().String()
	sum := sha256.Sum256([]byte(strings.Join([]string{"property-match-v1", ref, owner, legacy, ow, oc, business, legacy, bw, bc, comparison.String(), "3", "8"}, "\n")))
	return map[string]any{"kind": "PROPERTY_MATCH", "source_reference": ref, "title": "Property match review", "attributes": map[string]string{
		"owner_property_id": owner, "business_property_id": business, "owner_source_property_id": legacy, "business_source_property_id": legacy,
		"owner_workspace_id": ow, "business_workspace_id": bw, "owner_title_case_id": oc, "business_title_case_id": bc,
		"match_evidence_id": comparison.String(), "owner_version": "3", "business_version": "8", "digest": hex.EncodeToString(sum[:]),
	}}
}

func TestAdminPropertyMatchIsReviewOnly(t *testing.T) {
	sealer, err := totp.NewSealer("match-test", []byte("0123456789abcdef0123456789abcdef"))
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
	rev := k.Account("property-review@admin.test")
	registration := check(k.Actor(sup, "POST", "/mfa/enrol", "", nil), 201)
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(registration["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	check(k.Actor(sup, "POST", "/mfa/confirm", "", map[string]string{"code": clk.code(secret)}), 200)
	act := func(path, key string, body any) domaintest.Response {
		return k.ActorWithHeaders(sup, "POST", path, key, body, map[string]string{usecases.HeaderMFA: clk.code(secret)})
	}
	// A maker with both roles must still be denied self-approval.
	check(act("/accounts/"+rev.String()+"/roles", "match-roles", map[string]any{"roles": []string{"REVIEWER", "SUPERVISOR"}, "reason": "Synthetic dual-role reviewer"}), 200)
	const po = platform.PropertyOperationsService
	ref := "property-match:" + ids.New().String()
	proof := ids.New()
	in := matchRequest(ref, proof)
	attrs := in["attributes"].(map[string]string)
	digest := attrs["digest"]
	post := func(key string, body any) domaintest.Response {
		return k.Service(po, ids.Nil, "POST", "/cases", key, body)
	}
	read := "/cases/by-source?kind=PROPERTY_MATCH&reference=" + url.QueryEscape(ref)
	check(k.Service(platform.BusinessOperationsService, ids.Nil, "POST", "/cases", "match-business", in), 403)
	check(k.Service(po, ids.New(), "POST", "/cases", "match-org", in), 403)
	check(post("other-kind", map[string]string{"kind": "HIGH_RISK", "source_reference": ref, "title": "Wrong scope"}), 403)
	check(k.Service(po, ids.Nil, "GET", "/vendor-artisan/holds", "", nil), 403)
	check(k.Service(po, ids.Nil, "GET", "/cases/by-source?kind=MODERATION&reference=abc", "", nil), 403)
	fields := maps.Clone(attrs)
	fields["address"] = "shared street"
	bad := maps.Clone(in)
	bad["attributes"] = fields
	check(post("match-address", bad), 400)
	delete(fields, "address")
	delete(fields, "match_evidence_id")
	check(post("match-missing", bad), 400)
	fields["match_evidence_id"] = ids.New().String()
	check(post("match-tampered", bad), 400)
	data := check(post("match-open", in), 201)
	cid := data["id"].(string)
	if data["state"] != "OPEN" || data["version"] != 1.0 {
		t.Fatal("wrong new case")
	}
	if check(post("match-repeat", in), 200)["id"] != cid {
		t.Fatal("duplicate case")
	}
	check(post("match-conflict", matchRequest(ref, ids.New())), 409)
	check(k.Service(platform.BusinessOperationsService, ids.Nil, "GET", read, "", nil), 403)
	check(k.Service(po, ids.New(), "GET", read, "", nil), 403)
	check(k.Service(po, ids.Nil, "GET", read+"&kind=HIGH_RISK", "", nil), 403)
	path := "/cases/" + cid
	check(k.Actor(rev, "GET", path, "", nil), 403)
	check(k.Service(po, ids.Nil, "POST", path+"/appeals", "match-appeal", map[string]string{}), 403)
	hidden := func(r domaintest.Response) {
		t.Helper()
		check(r, 200)
		if strings.Contains(string(r.Raw), digest) || strings.Contains(string(r.Raw), proof.String()) {
			t.Fatal("comparison evidence disclosed outside assigned review")
		}
	}
	hidden(k.Actor(rev, "GET", "/cases?kind=PROPERTY_MATCH", "", nil))
	hidden(k.Actor(rev, "POST", path+"/claim", "match-claim", map[string]int{"version": 1}))
	detail := check(k.Actor(rev, "GET", path, "", nil), 200)["case"].(map[string]any)
	if detail["attributes"].(map[string]any)["digest"] != digest {
		t.Fatal("assigned reviewer did not receive target")
	}
	check(k.Actor(sup, "GET", path, "", nil), 403)
	proposal := map[string]any{"version": 2, "outcome": "VERIFIED", "rationale": "Comparison evidence supports this pair.", "evidence_digest": digest}
	propose := func(key string) domaintest.Response { return k.Actor(rev, "POST", path+"/propose", key, proposal) }
	proposal["version"] = 1
	check(propose("match-old-proposal"), 409)
	proposal["version"] = 2
	proposal["evidence_digest"] = strings.Repeat("0", 64)
	check(propose("match-wrong-proposal"), 409)
	proposal["evidence_digest"] = digest
	proposal["outcome"] = "RESTRICT"
	check(propose("match-invalid-outcome"), 400)
	proposal["outcome"] = "VERIFIED"
	hidden(propose("match-propose"))
	if _, err = k.RT.Pool.Exec(t.Context(), "UPDATE review_cases SET attributes='{}'::jsonb,version=version+1 WHERE id=$1", cid); err == nil {
		t.Fatal("review evidence mutable")
	}
	decision := map[string]any{"rationale": "Independent review of both references.", "evidence_digest": digest, "version": 3}
	check(k.Actor(rev, "POST", path+"/decide", "match-self", decision), 403)
	check(k.Actor(sup, "POST", path+"/decide", "match-no-code", decision), 403)
	decision["version"] = 2
	check(act(path+"/decide", "match-stale", decision), 409)
	decision["version"] = 3
	decision["evidence_digest"] = strings.Repeat("1", 64)
	check(act(path+"/decide", "match-wrong", decision), 409)
	decision["evidence_digest"] = digest
	ticket := check(k.Actor(sup, "GET", path, "", nil), 200)["case"].(map[string]any)
	if ticket["version"] != 3.0 || ticket["state"] != "PROPOSED" || ticket["attributes"].(map[string]any)["digest"] != digest {
		t.Fatal("failed decision altered proposal")
	}
	hidden(act(path+"/decide", "match-decide", decision))
	hidden(act(path+"/decide", "match-decide", decision))
	result := check(k.Service(po, ids.Nil, "GET", read, "", nil), 200)
	if result["id"] != cid || result["version"] != 4.0 || result["state"] != "DECIDED" || result["outcome"] != "VERIFIED" ||
		result["proposed_by"] != rev.String() || result["decided_by"] != sup.String() || result["rationale"] != nil ||
		result["source_reference"] != ref || result["source_service"] != string(po) || result["attributes"].(map[string]any)["digest"] != digest {
		t.Fatalf("wrong signed readback: %+v", result)
	}
	check(k.Service(platform.BusinessOperationsService, ids.Nil, "POST", path+"/appeals", "match-foreign-appeal", map[string]string{"appellant_reference": "foreign", "grounds": "A different service cannot appeal this match."}), 409)
	check(k.Actor(rev, "POST", "/restrictions", "match-restriction", map[string]any{"case_id": cid, "subject_service": "professional-services-service", "subject_account_id": ids.New(), "reason": "A review alone cannot restrict another account."}), 409)
	if len(k.Business.Calls()) != 0 {
		t.Fatal("a review triggered external enforcement")
	}
}
