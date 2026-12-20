package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestPropertyOriginCaseIsolation(t *testing.T) {
	h := newHarness(t)
	id, key := ids.New(), ids.New().String()
	const path = "/internal/v1/verifications"
	previous := ids.Nil
	for _, origin := range []struct {
		service, other platform.Service
		domain         platform.Domain
	}{
		{platform.IndividualOwnerService, platform.BusinessOperationsService, platform.DomainIndividualOwner},
		{platform.BusinessOperationsService, platform.IndividualOwnerService, platform.DomainBusinessOperations},
	} {
		post := call{method: "POST", path: path, as: origin.service, key: key,
			body: map[string]any{"verification_type": "IDENTITY", "subject": map[string]any{
				"subject_type": "USER", "subject_domain": origin.domain, "subject_id": id,
			}}}
		read := func(req call, status int) caseView {
			t.Helper()
			r := h.do(req)
			if r.status != status {
				t.Fatalf("%s %s as %s: %d %s", req.method, req.path, req.as, r.status, r.code())
			}
			var v caseView
			r.data(t, &v)
			if v.VerificationID.IsZero() || v.Subject.Domain != string(origin.domain) || v.Subject.ID != id {
				t.Fatal("typed subject changed")
			}
			return v
		}
		c := read(post, 201)
		if c.VerificationID == previous || read(post, 201).VerificationID != c.VerificationID {
			t.Fatal("idempotency replay crossed origins or duplicated a case")
		}
		previous = c.VerificationID
		get := call{method: "GET", path: path + "/" + c.VerificationID.String(), as: origin.service}
		if read(get, 200).VerificationID != c.VerificationID {
			t.Fatal("case identity changed on readback")
		}
		get.as = origin.other
		if r := h.do(get); r.status != 404 {
			t.Fatalf("cross-origin read returned %d", r.status)
		}
		// A trusted transport key grants no canonical case capabilities,
		// even when presenting an otherwise valid original delegation.
		for _, req := range []call{post, get,
			{method: "POST", path: get.path + "/submit", key: key},
			{method: "POST", path: "/internal/v1/financial-attestations", key: key},
		} {
			req.as = platform.PropertyOperationsService
			req.actor = &serviceauth.Delegation{ActorDomain: origin.domain, ActorID: id}
			if r := h.do(req); r.status != 403 {
				t.Fatalf("host key on %s: %d %s", req.path, r.status, r.code())
			}
		}
		// The canonical account is not an alias for the original subject.
		if r := h.do(call{method: "GET", path: "/api/v1/verification/cases/" + c.VerificationID.String(), as: platform.APIGateway,
			header: serviceauth.HeaderServiceAuthorization, actor: &serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: id}}); r.status != 404 {
			t.Fatalf("canonical actor reading original case: %d %s", r.status, r.code())
		}
	}
}

func TestVerificationRejectsHostDelegationBeforeIdempotency(t *testing.T) {
	h := newHarness(t)
	for _, service := range []platform.Service{platform.IndividualOwnerService, platform.BusinessOperationsService} {
		origin, _ := platform.DomainForService(service)
		subject := ids.New()
		post := call{method: "POST", path: "/internal/v1/verifications", key: ids.New().String(), body: map[string]any{
			"verification_type": "IDENTITY", "subject": map[string]any{"subject_type": "USER", "subject_domain": origin, "subject_id": subject},
		}}
		if r := h.do(post); r.status != 401 {
			t.Fatalf("unsigned create returned %d", r.status)
		}
		post.as = service
		post.actor = &serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: subject}
		before := h.count("SELECT count(*) FROM idempotency_records")
		if r := h.do(post); r.status != 403 {
			t.Fatalf("delegating host through %s: %d %s", service, r.status, r.code())
		}
		if h.count("SELECT count(*) FROM idempotency_records") != before {
			t.Fatal("a denied issuer reached the command store")
		}
		post.actor.ActorDomain = origin
		if r := h.do(post); r.status != 201 {
			t.Fatalf("original delegation create returned %d %s", r.status, r.code())
		}
		post.actor.ActorDomain = platform.DomainPropertyOperations
		if r := h.do(post); r.status != 403 || r.header.Get("Idempotent-Replayed") != "" {
			t.Fatalf("host replay returned %d", r.status)
		}
		if h.count("SELECT count(*) FROM idempotency_records") != before+1 {
			t.Fatal("rejected replay created an additional record")
		}
	}
}
