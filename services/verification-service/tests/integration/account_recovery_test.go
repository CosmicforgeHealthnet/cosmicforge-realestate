package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Whether an applicant is the person of an account is decided by a member of
// staff. No provider, not even a requested one, can answer it.
func TestAccountRecoveryIsDecidedByAPerson(t *testing.T) {
	h := newHarness(t)
	open := func(as platform.Service, domain platform.Domain, provider string) (result, ids.ID) {
		body := map[string]any{"subject": map[string]any{"subject_type": "USER", "subject_domain": domain, "subject_id": ids.New()}, "verification_type": "ACCOUNT_RECOVERY"}
		if provider != "" {
			body["provider"] = provider
		}
		r := h.do(call{method: "POST", path: "/internal/v1/verifications", as: as, key: ids.New().String(), body: body})
		var out struct {
			VerificationID ids.ID `json:"verification_id"`
		}
		if r.status == 201 {
			r.data(t, &out)
		}
		return r, out.VerificationID
	}
	if r, _ := open(platform.IndividualOwnerService, platform.DomainIndividualOwner, "fake-kyc"); r.status < 400 {
		t.Fatalf("an automated check was accepted: %d %s", r.status, r.body)
	}
	r, id := open(platform.IndividualOwnerService, platform.DomainIndividualOwner, "")
	if r.status != 201 {
		t.Fatalf("create: %d %s", r.status, r.body)
	}
	for _, kind := range []string{"IDENTITY_DOCUMENT", "PHOTO_WITH_DOCUMENT"} {
		if r := h.do(call{method: "POST", path: "/internal/v1/verifications/" + id.String() + "/evidence", as: platform.IndividualOwnerService, key: ids.New().String(),
			body: map[string]any{"media_id": h.newMedia(platform.DomainIndividualOwner, "READY"), "evidence_type": kind}}); r.status >= 300 {
			t.Fatalf("evidence: %d %s", r.status, r.body)
		}
	}
	h.submitAndProcess(id)
	h.dispatch()
	if s := h.status(id); s != "MANUAL_REVIEW" {
		t.Fatalf("status %s", s)
	}
	decide := func(as platform.Service) result {
		c := call{method: "POST", path: "/internal/v1/verifications/" + id.String() + "/manual-review/decision", as: as, key: ids.New().String(),
			body: map[string]any{"decision": "VERIFIED", "reason_code": "DOCS_CONFIRMED", "notes": "same person"}}
		if as == platform.AdminService {
			c.actor = adminActor()
		}
		return h.do(c)
	}
	if r := decide(platform.IndividualOwnerService); r.status != 403 {
		t.Fatalf("the asking service decided: %d", r.status)
	}
	if r := decide(platform.AdminService); r.status != 200 || h.status(id) != "VERIFIED" {
		t.Fatalf("decision: %d %s", r.status, r.body)
	}
	if n := h.count(`SELECT count(*) FROM verification_cases WHERE verification_type='IDENTITY'`); n != 0 {
		t.Fatal("a recovery counted as an identity verification")
	}
}
