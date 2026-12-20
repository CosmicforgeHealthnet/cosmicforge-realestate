package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Run last: the real Verification service revokes this disposable hotel's
// title and KYB. Only the Admin delegation uses a fixture signer. No source
// verification statuses, workspace grants or credential claims are seeded.
func verifyCompanyExpiry(t *testing.T, b *bizEnv) {
	t.Helper()
	p := b.p
	priorBiz, priorPlatform := b.t, p.t
	b.t, p.t = t, t
	defer func() { b.t, p.t = priorBiz, priorPlatform }()
	// A previous graph subtest may have consumed the old exchange proof.
	b.login(b.owner)
	const prefix = "/api/v1/property-operations"
	type token struct {
		Access string `json:"access_token"`
	}
	post := func(access, path string, body any, want int) response {
		t.Helper()
		r := p.as(access, "POST", prefix+path, body)
		if r.status != want {
			t.Fatalf("POST %s HTTP %d want %d", path, r.status, want)
		}
		return r
	}
	identity := dataOf[token](t, post("", "/auth/exchange", map[string]any{"origin": "BUSINESS", "access_token": b.owner.access, "create_account": true}, 200))
	source := map[string]string{"origin": "BUSINESS"}
	ws := dataOf[struct {
		ID         ids.ID
		Kind, Role string
	}](t, post(identity.Access, "/workspaces/import-origin", source, 200))
	if ws.Role != "REPRESENTATIVE" || ws.Kind != "BUSINESS" || ws.ID == b.owner.org || ws.ID.ValidateV7() != nil {
		t.Fatal("missing verified company representative")
	}
	path := "/workspaces/" + ws.ID.String()
	scoped := dataOf[token](t, post(identity.Access, path+"/switch", nil, 200))
	propertyInput := map[string]any{"origin": "BUSINESS", "source_property_id": b.property}
	property := dataOf[bizNode](t, post(scoped.Access, path+"/properties/import-origin", propertyInput, 200))
	if property.ID == b.property || property.ID.ValidateV7() != nil || property.State != "VERIFIED" {
		t.Fatal("verified title was not adopted")
	}
	detail := prefix + "/properties/" + property.ID.String()
	graph := prefix + "/business/inventory-nodes/" + property.ID.String() + "/summary"
	mustStatus(t, p.as(scoped.Access, "GET", detail, nil), 200)
	mustStatus(t, p.as(scoped.Access, "GET", graph, nil), 200)

	type status struct {
		ID    ids.ID `json:"case_id"`
		Title string `json:"status"`
		KYB   string `json:"provider_status"`
	}
	type company struct {
		ID             ids.ID `json:"organisation_id"`
		Representative ids.ID `json:"representative_account_id"`
		State          string
		Version        int64
	}
	profile := func() company { return dataOf[company](t, b.must(b.owner, "GET", "/organisation", nil, 200)) }
	titleView := func() status {
		return dataOf[status](t, b.must(b.owner, "GET", "/inventory-nodes/"+b.property.String()+"/verification", nil, 200))
	}
	kybView := func() status {
		return dataOf[status](t, b.must(b.owner, "GET", "/organisation/verification", nil, 200))
	}
	title, kyb, org := titleView(), kybView(), profile()
	if title.ID.ValidateV7() != nil || kyb.ID.ValidateV7() != nil || title.ID == kyb.ID || title.Title != "VERIFIED" || kyb.KYB != "VERIFIED" ||
		org.ID != b.owner.org || org.Representative != b.owner.account || org.State != "ACTIVE" {
		t.Fatal("missing independent source cases")
	}
	// Company KYB is not the independent identity proof of this successor.
	denied := b.must(b.owner, "POST", "/organisation/representative", map[string]any{
		"account_id": b.approver.account, "verification_id": kyb.ID, "version": org.Version, "reason": "Check signed successor authority",
	}, 403)
	if !strings.Contains(string(denied.body), "PERMISSION_DENIED") {
		t.Fatal("expected representative authority denial")
	}
	if current := profile(); current.Representative != org.Representative || current.Version != org.Version {
		t.Fatal("rejected successor evidence changed the representative")
	}

	expireCompanyCase(t, p, title.ID, "PROPERTY_AUTHORITY", "PROPERTY", b.property)
	eventually(t, 45*time.Second, "same property title expired on source", func() bool {
		v := titleView()
		return v.ID == title.ID && v.Title == "EXPIRED"
	})
	if v := kybView(); v.ID != kyb.ID || v.KYB != "VERIFIED" || profile().State != "ACTIVE" {
		t.Fatal("title expiry restricted an unrelated company case")
	}
	for _, endpoint := range []string{detail, graph} {
		r := mustStatus(t, p.as(scoped.Access, "GET", endpoint, nil), 404)
		if r.header.Get("X-Canonical-Property-ID") != "" || strings.Contains(string(r.body), b.property.String()) {
			t.Fatal("expired property leaked origin context")
		}
	}
	post(scoped.Access, path+"/properties/import-origin", propertyInput, 403)
	post(identity.Access, path+"/switch", nil, 200)

	expireCompanyCase(t, p, kyb.ID, "BUSINESS", "BUSINESS", b.owner.org)
	eventually(t, 45*time.Second, "same KYB case expired and company restricted", func() bool {
		v := kybView()
		return v.ID == kyb.ID && v.KYB == "EXPIRED" && profile().State == "RESTRICTED"
	})
	list := dataOf[struct{ Items []bizNode }](t, mustStatus(t, p.as(identity.Access, "GET", prefix+"/workspaces", nil), 200))
	if list.Items == nil || len(list.Items) != 0 {
		t.Fatal("restricted company remained selectable")
	}
	post(identity.Access, path+"/switch", nil, 404)
	post(identity.Access, "/workspaces/import-origin", source, 403)
	mustStatus(t, p.as(scoped.Access, "GET", prefix+path+"/properties", nil), 404)
	b.must(b.owner, "POST", "/branches", map[string]any{"name": "Restricted branch", "timezone": "Africa/Lagos", "currency": "NGN"}, 403)
}

func expireCompanyCase(t *testing.T, p *crossEnv, id ids.ID, kind, subjectType string, subject ids.ID) {
	t.Helper()
	path := "/internal/v1/verifications/" + id.String() + "/expire"
	reason := map[string]string{"reason_code": "DOCUMENT_REVOKED"}
	mustStatus(t, p.signedCall(platform.BusinessOperationsService, platform.VerificationService, serviceauth.Delegation{}, "POST", path, reason, ids.New().String()), 403)
	actor := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	result := dataOf[struct {
		ID      ids.ID `json:"verification_id"`
		Type    string `json:"verification_type"`
		Status  string
		Subject struct {
			ID     ids.ID          `json:"subject_id"`
			Domain platform.Domain `json:"subject_domain"`
			Type   string          `json:"subject_type"`
		}
	}](t, mustStatus(t, p.signedCall(platform.AdminService, platform.VerificationService, actor, "POST", path, reason, ids.New().String()), 200))
	if result.ID != id || result.Type != kind || result.Subject.Type != subjectType || result.Subject.Domain != platform.DomainBusinessOperations || result.Subject.ID != subject || result.Status != "EXPIRED" {
		t.Fatal("expiry changed the original company verification identity or scope")
	}
}
