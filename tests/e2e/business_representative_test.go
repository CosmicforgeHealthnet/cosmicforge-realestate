package e2e

import (
	"maps"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// No direct database writes. Verification runs its local provider adapter, and
// the independent company decision uses only the existing approval policy.
func TestBusinessRepresentativeHandoverRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("requires retained Business authority")
	}
	p := startCrossPlatform(t)
	b, role := prepareBusinessWithApprover(t, p, "Harbour Towers")
	successor, _ := b.inviteStaff(role, "successor", "Company successor", []string{"organisation:read"})
	b.verifyCompany("Harbour Towers", "RC9856321")
	if successor.account.ValidateV7() != nil || successor.account == b.owner.account || successor.account == b.approver.account || successor.org != b.owner.org {
		t.Fatal("expected a separate active successor in the verified company")
	}
	type obj = map[string]any
	type company struct {
		ID             ids.ID `json:"organisation_id"`
		Representative ids.ID `json:"representative_account_id"`
		Version        int64  `json:"version"`
		State          string `json:"state"`
	}
	profile := func() company { return dataOf[company](t, b.must(successor, "GET", "/organisation", nil, 200)) }
	original := profile()
	if original.ID != b.owner.org || original.Representative != b.owner.account || original.State != "ACTIVE" || original.Version < 1 {
		t.Fatal("incorrect initial company")
	}
	kyb := dataOf[obj](t, b.must(b.owner, "GET", "/organisation/verification", nil, 200))
	doc := p.upload(successor.access, "VERIFICATION_DOCUMENT", "national-id.pdf", "application/pdf", pdf("new representative identity"), obj{"document_type": "NATIONAL_ID"})
	const issue = "/organisation/representative-verification"
	b.must(b.owner, "POST", issue, obj{"media_id": doc}, 403)
	proof := dataOf[struct {
		ID ids.ID `json:"verification_id"`
	}](t, b.must(successor, "POST", issue, obj{"media_id": doc}, 200))
	if proof.ID.ValidateV7() != nil {
		t.Fatal("invalid successor verification ID")
	}
	actor := serviceauth.Delegation{ActorDomain: platform.DomainBusinessOperations, ActorID: successor.account, OrganizationID: b.owner.org}
	eventually(t, 45*time.Second, "current company-bound Business successor evidence", func() bool {
		r := p.signedCall(platform.BusinessOperationsService, platform.VerificationService, actor, "GET", "/internal/v1/verifications/"+proof.ID.String(), nil, "")
		if r.status != 200 {
			return false
		}
		got := dataOf[obj](t, r)
		subject, _ := got["subject"].(obj)
		return got["status"] == "VERIFIED" && got["verification_type"] == "IDENTITY" && got["verification_id"] == proof.ID.String() &&
			got["organization_id"] == original.ID.String() && got["caller_reference"] == "representative:"+original.ID.String()+":"+kyb["case_id"].(string) &&
			subject["subject_type"] == "USER" && subject["subject_domain"] == "business-operations" && subject["subject_id"] == successor.account.String()
	})
	const action = "/organisation/representative"
	command := obj{"version": original.Version, "account_id": successor.account, "verification_id": proof.ID, "reason": "Appoint the verified successor"}
	b.must(b.owner, "POST", action, command, 403)
	approval := b.approval("REPRESENTATIVE_CHANGE", "approvals:decide", "", nil, "", command, "COMPANY", original.ID)
	command["approval_id"] = approval
	bad := maps.Clone(command)
	bad["reason"] = "Modified appointment after approval"
	b.must(b.owner, "POST", action, bad, 403)
	b.must(b.approver, "POST", action, command, 403)
	if profile() != original {
		t.Fatal("unauthorized change modified company")
	}
	b.must(b.owner, "POST", action, command, 200)
	after := profile()
	if after.ID != original.ID || after.Version != original.Version+1 || after.Representative != successor.account || after.State != "ACTIVE" {
		t.Fatal("authorized representative was not applied exactly once")
	}
	b.must(b.owner, "POST", action, command, 403)
	if profile() != after {
		t.Fatal("consumed appointment applied twice")
	}
}
