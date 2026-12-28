package integration

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/originfixture"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// PS-INT-01 and PS-INT-05, company half: staff act under company-wide
// permissions, and a charge is approved by somebody else for exactly its
// digest and amount before Professional Services hears a yes.
func TestCompanyWorksWithProfessionals(t *testing.T) {
	c := newCommercialHTTP(t)
	work := originfixture.NewWork(t, c.supplySigner(platform.BusinessOperationsService))
	c.domain.Projects, c.domain.SupplyPayments = work.Client, work.Client
	c.grant(c.approver, "finance:approve")
	const base = "/professional-services"
	verifier, err := serviceauth.NewVerifier(serviceauth.VerifierConfig{Self: platform.BusinessOperationsService, Registry: c.registry})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(c.domain.ProfessionalRouter(verifier, "/api/v1/business"+base))
	t.Cleanup(srv.Close)
	company := c.server
	at := func(u *businessUser, method, path string, body any, headers map[string]string, want int) string {
		t.Helper()
		c.server = srv
		status, raw := c.call(u, method, base+path, body, headers)
		c.server = company
		if status != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, status, raw, want)
		}
		return string(raw)
	}
	reader := c.user()
	c.secure(reader)
	c.join(reader, c.owner, []string{"professional:read"})
	at(nil, "GET", "/reports", nil, nil, 401)
	at(reader, "GET", "/reports", nil, nil, 200)
	at(reader, "POST", "/requests", map[string]any{"service": "TITLE_SEARCH"}, nil, 403)
	at(c.owner, "POST", "/requests", map[string]any{"service": "TITLE_SEARCH"}, nil, 200)
	org := c.owner.registered.OrganisationID
	got := work.Calls("/professionals/requests")
	if len(got) != 1 || got[0].Caller != string(platform.BusinessOperationsService) || got[0].Domain != string(platform.DomainBusinessOperations) || got[0].Actor != c.owner.registered.AccountID.String() || got[0].Org != org.String() {
		t.Fatalf("request %+v", got)
	}

	// Work names only a property, project or sale of this company.
	sale := ids.New()
	if _, err := c.domain.Auth.Service.Pool.Exec(t.Context(), `INSERT INTO sale_transactions(id,organisation_id,scope_kind,scope_id,property_id,kind,state,title,created_by) SELECT $1,organisation_id,'PROPERTY',id,id,'UNIT_SALE','LISTED','Sale of a unit',$3 FROM properties WHERE id=$2`, sale, c.property.ID, c.owner.registered.AccountID); err != nil {
		t.Fatal(err)
	}
	for _, claim := range []map[string]any{{"property_ref": ids.New()}, {"property_ref": c.property.ID, "project_ref": ids.New()}, {"sale_ref": ids.New()}} {
		at(c.owner, "POST", "/requests", claim, nil, 404)
		at(c.owner, "POST", "/tenders", claim, nil, 404)
	}
	at(c.owner, "POST", "/requests", map[string]any{"property_ref": 7}, nil, 400)
	if n := len(work.Calls("/professionals/requests")); n != 1 {
		t.Fatalf("%d refused claims left the company", n-1)
	}
	at(c.owner, "POST", "/requests", map[string]any{"property_ref": c.property.ID, "sale_ref": sale}, nil, 200)

	charge := "/charges/" + work.Charge.String()
	yes := map[string]any{"digest": work.Digest, "approve": true}
	sent := func(n int) {
		t.Helper()
		if got := work.Calls("/answer"); len(got) != n || n > 0 && got[n-1].Body["company_approval_id"] != nil {
			t.Fatalf("%d answers, want %d: %+v", len(got), n, got)
		}
	}
	at(reader, "POST", charge+"/answer", yes, nil, 403)
	at(c.owner, "POST", charge+"/answer", yes, nil, 403)
	preview := at(c.owner, "GET", charge+"/company-approval", nil, nil, 200)
	if !strings.Contains(preview, work.Digest) || !strings.Contains(preview, "COMMERCIAL_EXPENSE_APPROVAL") {
		t.Fatal(preview)
	}
	operation := map[string]any{"professional_charge_id": work.Charge, "digest": work.Digest, "decision": "APPROVE_PROFESSIONAL_CHARGE"}
	low, exact := int64(1000), int64(250000)
	yes["company_approval_id"] = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &low, "NGN", operation)
	at(c.owner, "POST", charge+"/answer", yes, nil, 403) // approved for another amount
	approval := c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &exact, "NGN", operation)
	yes["company_approval_id"] = approval
	at(c.owner, "POST", charge+"/answer", map[string]any{"digest": strings.Repeat("b", 64), "approve": true, "company_approval_id": approval}, nil, 409)
	sent(0)
	once := map[string]string{"Idempotency-Key": "answer-" + ids.New().String()}
	at(c.owner, "POST", charge+"/answer", yes, once, 200)
	at(c.owner, "POST", charge+"/answer", yes, once, 200) // a repeat uses no second approval
	sent(2)
	if a := work.Calls("/answer"); a[0].Key != a[1].Key {
		t.Fatal("a repeat looks like a new answer")
	}
	at(c.owner, "POST", charge+"/answer", yes, nil, 403) // the approval is used up
	at(c.owner, "POST", charge+"/answer", map[string]any{"digest": work.Digest, "approve": false, "reason": "Not our work"}, nil, 200)
	sent(3)

	at(reader, "POST", charge+"/pay", nil, nil, 403)
	at(c.owner, "POST", charge+"/pay", nil, nil, 409)
	wallet := work.Calls("/wallets/ensure")
	if len(wallet) != 1 || wallet[0].Body["role"] != "CORPORATE_OWNER" || wallet[0].Body["party_kind"] != "ORGANIZATION" || wallet[0].Body["account_id"] != org.String() || wallet[0].Actor != "" || wallet[0].Body["registration_ref"] != "business-organisation:"+org.String() {
		t.Fatalf("wallet %+v", wallet)
	}
	originfixture.SameRoutes(t, srv.Config.Handler, "/api/v1/business/professional-services")
}
