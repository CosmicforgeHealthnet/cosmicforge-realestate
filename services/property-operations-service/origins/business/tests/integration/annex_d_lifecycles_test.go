package integration

import (
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
)

var annexDApproverCapabilities = []string{"residential:write", "residential:read", "leasing:write", "leasing:read", "land:write", "land:read", "sales:write", "sales:read", "sales:approve",
	"projects:write", "projects:read", "maintenance:write", "maintenance:read", "maintenance:approve", "managers:write", "managers:read", "professional:write", "professional:read",
	"risk:write", "risk:read", "pms:write", "pms:read", "financing:write", "financing:read", "insurance:write", "insurance:read", "integrations:write", "integrations:read",
	"tax:write", "tax:read", "organisation:write", "organisation:read", "organisation:verify", "housekeeping:write", "housekeeping:read", "content:write", "content:read",
	"rms:write", "rms:read", "analytics:read", "products:write", "products:read", "finance:approve"}

type annexD struct {
	*commercialHarness
	pay *financePaymentFake
	cc  ids.ID
}

func newAnnexD(t *testing.T) *annexD {
	c, fake := newS15(t)
	for _, capability := range annexDApproverCapabilities {
		c.grant(c.approver, capability)
	}
	cc := commercialData[struct {
		ID ids.ID `json:"id"`
	}](t, c.must(c.owner, "POST", "/cost-centres", businesshttp.CostCentreCreate{Code: "ANNEX-D", Name: "Annex D operations", Reason: "Company cost centre"}, 201))
	return &annexD{commercialHarness: c, pay: fake, cc: cc.ID}
}

func evidence() []ids.ID { return []ids.ID{ids.New()} }
