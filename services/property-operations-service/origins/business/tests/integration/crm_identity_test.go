package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/crm"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type crmRegisteredGuest struct {
	Guest           crm.Guest `json:"guest"`
	SourceKind      string    `json:"source_kind"`
	SourceReference string    `json:"source_reference"`
}

func crmGuestFixture(c *commercialHarness) crmRegisteredGuest {
	c.t.Helper()
	return commercialData[crmRegisteredGuest](c.t, c.must(c.owner, "POST", "/guests", businesshttp.CRMGuestCreate{PropertyID: c.property.ID, Profile: crm.Profile{DisplayName: "Disposable guest", Language: "en"}, SourceKind: "DIRECT", RegistrationReference: "local-registration:" + ids.New().String(), Reason: "Record an actual operator-captured local registration reference"}, 201))
}
