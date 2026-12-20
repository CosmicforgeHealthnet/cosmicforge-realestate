package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestPropertyOriginRecipientIsolation(t *testing.T) {
	h := newHarness(t)
	id := ids.New()
	const base = "/internal/v1/notifications"
	for _, tc := range []struct {
		domain platform.Domain
		caller platform.Service
		status int
	}{
		{platform.DomainIndividualOwner, platform.IndividualOwnerService, 202},
		{platform.DomainBusinessOperations, platform.BusinessOperationsService, 202},
		{platform.DomainIndividualOwner, platform.BusinessOperationsService, 403},
		{platform.DomainBusinessOperations, platform.IndividualOwnerService, 403},
		{platform.DomainBusinessOperations, platform.PropertyOperationsService, 403},
		{platform.DomainPropertyOperations, platform.PaymentService, 400},
		{platform.DomainPropertyOperations, platform.VerificationService, 400},
	} {
		body := alert("EMAIL")
		body["recipient"] = map[string]any{"recipient_domain": tc.domain, "recipient_id": id}
		r := h.do(call{method: "POST", path: base, as: tc.caller, key: ids.New().String(), body: body})
		if r.status != tc.status {
			t.Fatalf("%s to %s: %d %s", tc.caller, tc.domain, r.status, r.code())
		}
	}
	if r := h.do(call{method: "GET", path: base + "/recipients/property-operations/" + id.String() + "/push-endpoints", as: platform.AdminService}); r.status != 400 {
		t.Fatalf("canonical recipient lookup returned %d", r.status)
	}
	if r := h.do(call{method: "GET", path: "/api/v1/notifications/preferences", as: platform.APIGateway, gateway: true,
		actor: &serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: id}}); r.status != 403 {
		t.Fatalf("gateway delegated unsupported recipient: %d", r.status)
	}
}
