package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestBusinessProjectAuthority(t *testing.T) {
	c, _ := newS15(t)
	now := time.Now().UTC()
	type reference struct {
		ID ids.ID `json:"id"`
	}
	cc := commercialData[reference](t, c.must(c.owner, "POST", "/cost-centres", businesshttp.CostCentreCreate{PropertyID: &c.property.ID, Code: "WORKS", Name: "Building works", Reason: "Approved construction"}, 201))
	period := commercialData[reference](t, c.must(c.owner, "POST", "/fiscal-periods", businesshttp.FiscalPeriodCreate{Code: "WORKS", StartsOn: now.AddDate(0, 0, -1).Format(time.DateOnly), EndsOn: now.AddDate(0, 1, 0).Format(time.DateOnly), Reason: "Works period"}, 201))
	total := int64(100000)
	budget := commercialData[businesshttp.Budget](t, c.must(c.owner, "POST", "/budgets", businesshttp.BudgetCreate{CostCentreID: cc.ID, FiscalPeriodID: period.ID, Currency: "NGN", Lines: []businesshttp.BudgetLine{{LineNo: 1, Category: "CAPEX", AmountMinor: total, ApprovalThresholdMinor: 10000}}, Reason: "Project works"}, 201))
	activation := c.companyApproval("COMMERCIAL_BUDGET_ACTIVATION", "finance:approve", &total, "NGN", map[string]any{"budget_id": budget.ID, "budget_version": 1})
	c.must(c.owner, "POST", "/budgets/"+budget.ID.String()+"/activate", businesshttp.FinanceApprovalCommand{Version: budget.Version, ApprovalID: activation, Reason: "Approved capital budget"}, 200)

	proposal := businesshttp.ProjectAuthorityProposal{Property: c.property.ID, Budget: budget.ID, Line: 1, Contractor: ids.New(), Inspector: ids.New(), Amount: 70000, Currency: "NGN", Scope: "Refurbish garage", Expires: now.Add(48 * time.Hour)}
	pending := commercialData[domainkit.ProjectGrant](t, c.must(c.owner, "POST", "/project-authorizations", proposal, 201))
	path := "/project-authorizations/" + pending.ID.String()
	signed := func(signer *serviceauth.Signer, suffix string, want int) []byte {
		t.Helper()
		token, e := signer.TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{})
		if e != nil {
			t.Fatal(e)
		}
		status, raw := c.rootGet("/internal/v1/business-supply"+path+suffix, map[string]string{"Authorization": "Bearer " + token})
		if status != want {
			t.Fatalf("internal %s got %d want %d %s", suffix, status, want, raw)
		}
		return raw
	}
	professional := c.supplySigner(platform.ProfessionalServicesService)
	signed(c.supplySigner(platform.ArtisanService), "", 403)
	signed(professional, "", 409)
	decision := businesshttp.ProjectAuthorityDecision{Version: pending.Version, Digest: pending.Digest, Reason: "Independent works approval"}
	c.must(c.owner, "POST", path+"/approve", decision, 403)
	approve := func(action, digest string) ids.ID {
		return c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &proposal.Amount, "NGN", map[string]any{"project_authorization_id": pending.ID, "digest": digest, "budget_id": budget.ID, "budget_line_no": 1, "decision": action})
	}
	decision.Approval = approve("approve", pending.Digest)
	c.must(c.owner, "POST", path+"/approve", decision, 200)
	c.must(c.owner, "POST", path+"/approve", decision, 409)
	grant := commercialData[domainkit.ProjectGrant](t, signed(professional, "", 200))
	if !grant.Valid(now) || grant.Approval != decision.Approval || grant.Project != pending.Project || grant.Source != platform.DomainBusinessOperations {
		t.Fatalf("incorrect source grant %+v", grant)
	}
	overspend := businesshttp.ExpenseRequestCreate{BudgetID: budget.ID, BudgetLineNo: 1, Description: "Replace garage doors", CounterpartyReference: "vendor:doors", AmountMinor: 40000, Reason: "Routine spend"}
	c.must(c.owner, "POST", "/expense-requests", overspend, 409)
	c.must(c.owner, "POST", "/project-authorizations", proposal, 409)

	schedule := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: []domainkit.ProjectLine{{ID: ids.New(), Type: ids.New(), Kind: "MATERIAL", Unit: "BAG", Quantity: "10", Ceiling: 70000, Specification: "Cement"}}}
	schedule.Digest = schedule.ComputeDigest()
	review := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/internal/v1/professionals/project-contracts/"+grant.Contract.String()+"/schedule" || r.Header.Get("Authorization") == "" {
			t.Error("wrong signed review path")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": schedule})
	}))
	defer review.Close()
	var err error
	c.domain.Projects, err = httpx.NewClient(httpx.ClientConfig{BaseURL: review.URL, Tokens: c.supplySigner(platform.BusinessOperationsService), Audience: string(platform.ProfessionalServicesService)})
	if err != nil {
		t.Fatal(err)
	}
	suffix := "/schedule?digest=" + schedule.Digest
	signed(professional, suffix, 409)
	c.must(c.owner, "GET", path+"/schedule", nil, 200)
	decision.Version = schedule.Version
	c.must(c.owner, "POST", path+"/schedule", decision, 409)
	decision.Digest = schedule.Digest
	decision.Approval = approve("schedule", schedule.Digest)
	c.must(c.owner, "POST", path+"/schedule", decision, 200)
	signed(professional, suffix, 200)
	signed(professional, "/schedule?digest=bad", 409)
	c.must(c.owner, "POST", path+"/revoke", businesshttp.ProjectAuthorityDecision{Version: grant.Version, Digest: grant.Digest, Reason: "Withdrawn authority"}, 200)
	signed(professional, "", 409)
	signed(professional, suffix, 409)
	c.must(c.owner, "POST", "/expense-requests", overspend, 409)
}
