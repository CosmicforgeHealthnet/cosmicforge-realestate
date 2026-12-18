package integration

import (
	"encoding/json"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestBusinessSupplyOrder(t *testing.T) {
	c, _ := newS15(t)
	now := time.Now().UTC()
	type reference struct {
		ID ids.ID `json:"id"`
	}
	cc := commercialData[reference](t, c.must(c.owner, "POST", "/cost-centres", businesshttp.CostCentreCreate{PropertyID: &c.property.ID, Code: "WORKS", Name: "Building works", Reason: "Approved construction"}, 201))
	period := commercialData[reference](t, c.must(c.owner, "POST", "/fiscal-periods", businesshttp.FiscalPeriodCreate{Code: "WORKS", StartsOn: now.AddDate(0, 0, -1).Format(time.DateOnly), EndsOn: now.AddDate(0, 1, 0).Format(time.DateOnly), Reason: "Works period"}, 201))
	total := int64(100000)
	budget := commercialData[businesshttp.Budget](t, c.must(c.owner, "POST", "/budgets", businesshttp.BudgetCreate{CostCentreID: cc.ID, FiscalPeriodID: period.ID, Currency: "NGN", Lines: []businesshttp.BudgetLine{{LineNo: 1, Category: "MAINTENANCE", AmountMinor: total, ApprovalThresholdMinor: 10000}}, Reason: "Maintenance materials"}, 201))
	activation := c.companyApproval("COMMERCIAL_BUDGET_ACTIVATION", "finance:approve", &total, "NGN", map[string]any{"budget_id": budget.ID, "budget_version": 1})
	c.must(c.owner, "POST", "/budgets/"+budget.ID.String()+"/activate", businesshttp.FinanceApprovalCommand{Version: budget.Version, ApprovalID: activation, Reason: "Approved materials budget"}, 200)
	var version int64
	if e := c.domain.Auth.Service.Pool.QueryRow(t.Context(), "SELECT version FROM inventory_nodes WHERE id=$1", c.property.ID).Scan(&version); e != nil {
		t.Fatal(e)
	}
	variant := ids.New()
	body := businesshttp.BusinessSupplyRequest{Budget: budget.ID, Line: 1, Property: c.property.ID, Action: domainkit.ManagedPurchase, Terms: domainkit.ManagedTerms{SourceVersion: version, Listing: ids.New(), Revision: 1, Currency: "NGN", Deadline: now.Add(time.Hour), Amount: 75000, Quantity: "2", Unit: "BAG", Variant: &variant}}
	pending := commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "POST", "/supply/purchase-requests", body, 201))
	path := "/supply/orders/" + pending.ID.String()
	decision := businesshttp.BusinessSupplyReview{Version: 1, Action: "AUTHORIZE", Digest: pending.Digest}
	c.must(c.owner, "POST", path+"/approve", decision, 403)
	decision.Approval = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &body.Terms.Amount, "NGN", map[string]any{"supply_order_id": pending.ID, "digest": pending.Digest, "decision": "AUTHORIZE", "version": 1})
	c.must(c.owner, "POST", path+"/approve", decision, 200)
	token, e := c.supplySigner(platform.ArtisanService).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
	if e != nil {
		t.Fatal(e)
	}
	status, raw := c.rootGet("/internal/v1/business-supply/managed-supply/"+pending.ID.String(), map[string]string{"Authorization": "Bearer " + token})
	if status != 200 || commercialData[domainkit.ManagedGrant](t, raw).Approval != decision.Approval {
		t.Fatalf("%d %s", status, raw)
	}
	c.must(c.owner, "GET", path, nil, 200)
	out := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{Command: pending.ID, ID: ids.New(), State: "RESERVED", Version: 1}, Digest: pending.Digest}
	var delivered atomic.Bool
	delivery := domainkit.SupplyDelivery{ID: ids.New(), Digest: strings.Repeat("c", 64), Quantity: "2", Decision: "ACCEPT"}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != domainkit.SupplyPrefix+"/"+pending.ID.String()+"/status" || r.URL.Query().Get("organisation_id") != c.owner.registered.OrganisationID.String() || r.Header.Get("Authorization") == "" {
			t.Error("wrong supplier observation")
		}
		w.Header().Set("Content-Type", "application/json")
		snapshot := out
		if delivered.Load() {
			snapshot.State = "ACCEPTED"
			snapshot.Version = 3
			snapshot.Deliveries = []domainkit.SupplyDelivery{delivery}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": snapshot})
	}))
	defer provider.Close()
	c.domain.Suppliers, e = httpx.NewClient(httpx.ClientConfig{BaseURL: provider.URL, Tokens: c.supplySigner(platform.BusinessOperationsService), Audience: string(platform.ArtisanService)})
	if e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if _, e = c.domain.Auth.Service.Pool.Exec(t.Context(), "UPDATE property_supply_orders SET sync_after=now()-interval '1 minute' WHERE id=$1", pending.ID); e != nil {
			t.Fatal(e)
		}
		if e = c.domain.ReconcileSupplyOrders(t.Context(), 2); e != nil {
			t.Fatal(e)
		}
	}
	if order := commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "GET", path, nil, 200)); order.Version != 3 || order.State != "RESERVED" {
		t.Fatal(order)
	}

	c.must(c.owner, "GET", "/supply/orders?property_id="+c.property.ID.String(), nil, 200)
	c.must(c.owner, "POST", "/supply/purchase-requests", body, 409)
	claim := businesshttp.BusinessSupplyRequest{Budget: budget.ID, Line: 1, Property: c.property.ID, Action: domainkit.ManagedReturn, Terms: domainkit.ManagedTerms{Listing: body.Terms.Listing, Revision: 3, SourceVersion: version, Currency: "NGN", Deadline: now.Add(time.Hour), Claim: "RETURN", Original: &pending.ID, Scope: "Incorrect article supplied", Delivery: delivery.Digest}}
	c.must(c.owner, "POST", "/supply/purchase-requests", claim, 409)
	delivered.Store(true)
	if _, e = c.domain.Auth.Service.Pool.Exec(t.Context(), "UPDATE property_supply_orders SET sync_after=now()-interval '1 minute' WHERE id=$1", pending.ID); e != nil {
		t.Fatal(e)
	}
	if e = c.domain.ReconcileSupplyOrders(t.Context(), 2); e != nil {
		t.Fatal(e)
	}
	remedy := commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "POST", "/supply/purchase-requests", claim, 201))
	review := businesshttp.BusinessSupplyReview{Action: "AUTHORIZE", Version: 1, Digest: remedy.Digest}
	claimPath := "/supply/orders/" + remedy.ID.String() + "/approve"
	c.must(c.owner, "POST", claimPath, review, 403)
	review.Approval = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &claim.Terms.Amount, "NGN", map[string]any{"supply_order_id": remedy.ID, "digest": remedy.Digest, "decision": "AUTHORIZE", "version": 1})
	c.must(c.owner, "POST", claimPath, review, 200)
	c.must(c.owner, "POST", "/supply/purchase-requests", claim, 409)
	status, raw = c.rootGet("/internal/v1/business-supply/managed-supply/"+remedy.ID.String(), map[string]string{"Authorization": "Bearer " + token})
	if status != 200 {
		t.Fatalf("claim proof %d %s", status, raw)
	}
	proof := commercialData[domainkit.ManagedGrant](t, raw).Origin
	if proof == nil || proof.Order != out.ID || proof.Digest != pending.Digest || proof.Assignment != pending.ID {
		t.Fatal("incorrect original purchase binding")
	}
	c.must(c.owner, "POST", "/expense-requests", businesshttp.ExpenseRequestCreate{BudgetID: budget.ID, BudgetLineNo: 1, Description: "Doors", CounterpartyReference: "vendor:doors", AmountMinor: 40000, Reason: "Routine spend"}, 409)
}
