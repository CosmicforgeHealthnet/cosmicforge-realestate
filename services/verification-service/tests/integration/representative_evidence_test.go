package integration

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestBusinessRepresentativeEvidenceScope(t *testing.T) {
	h := newHarness(t)
	account, org, kyb, other := ids.New(), ids.New(), ids.New(), ids.New()
	as := func(a, o ids.ID) *serviceauth.Delegation {
		return &serviceauth.Delegation{ActorDomain: platform.DomainBusinessOperations, ActorID: a, OrganizationID: o}
	}
	post := func(suffix string, body any) call {
		return call{method: "POST", as: platform.BusinessOperationsService, actor: as(account, org), path: "/internal/v1/verifications" + suffix, key: ids.New().String(), body: body}
	}
	expect := func(req call, status int) result {
		t.Helper()
		got := h.do(req)
		if got.status != status || status >= 400 && got.header.Get("Idempotent-Replayed") != "" {
			t.Fatalf("expected %d, received %d %s", status, got.status, got.code())
		}
		return got
	}
	var c caseView
	expect(post("", map[string]any{"verification_type": "IDENTITY", "caller_reference": "representative:" + org.String() + ":" + kyb.String(), "subject": map[string]any{"subject_type": "USER", "subject_domain": "business-operations", "subject_id": account}}), 201).data(t, &c)
	path := "/" + c.VerificationID.String()
	own := media.Info{MediaID: ids.New(), OwnerType: "USER", OwnerDomain: "business-operations", OwnerID: account, Status: "READY", AccessClassification: "ADMIN_RESTRICTED", ChecksumSHA256: strings.Repeat("a", 64)}
	attach := func(m media.Info) call {
		h.media.put(m)
		return post(path+"/evidence", map[string]any{"media_id": m.MediaID, "evidence_type": "IDENTITY_DOCUMENT"})
	}
	for _, change := range []func(*media.Info){
		func(v *media.Info) { v.OwnerID = other },
		func(v *media.Info) { v.OwnerType = "BUSINESS"; v.OwnerID = org },
		func(v *media.Info) { v.OwnerDomain = "individual-owner" },
		func(v *media.Info) { v.AccessClassification = "PUBLIC" },
	} {
		bad := own
		change(&bad)
		expect(attach(bad), 422)
	}
	uploaded := attach(own)
	expect(uploaded, 201)
	checkCaller := func(req call) {
		t.Helper()
		for _, wrong := range []*serviceauth.Delegation{nil, as(other, org), as(account, other)} {
			req.actor = wrong
			expect(req, 403)
		}
	}
	checkCaller(uploaded)
	submit := post(path+"/submit", map[string]any{})
	bad := own
	bad.OwnerID = other
	h.media.put(bad)
	expect(submit, 422)
	h.media.put(own)
	submit.key = ids.New().String()
	expect(submit, 200)
	checkCaller(submit)
	if expect(submit, 200).header.Get("Idempotent-Replayed") == "" || h.count("SELECT count(*) FROM verification_evidence_refs WHERE verification_id=$1", c.VerificationID) != 1 {
		t.Fatal("evidence replay or scope failed")
	}
}
