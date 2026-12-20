package usecases

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestPropertyOriginEvidenceServices(t *testing.T) {
	for _, tc := range []struct {
		service  platform.Service
		accepted bool
	}{
		{platform.BusinessOperationsService, true},
		{platform.IndividualOwnerService, true},
		{platform.VerificationService, true},
		{platform.PropertyOperationsService, false},
		{platform.MediaDocumentService, false},
		{platform.PaymentService, false},
		{platform.APIGateway, false},
		{platform.NotificationService, false},
	} {
		in := draftInput{Terms: PolicyTerms{EvidenceServices: []string{string(tc.service)}}}
		forbidden := false
		for _, d := range validate(in, nil) {
			if d.Code == "BUSINESS_EVIDENCE_SERVICE_REQUIRED" {
				forbidden = true
			}
		}
		if forbidden == tc.accepted {
			t.Fatalf("release evidence from %s accepted=%v", tc.service, !forbidden)
		}
	}
}
