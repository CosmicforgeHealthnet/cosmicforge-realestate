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

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestBusinessSupplyVisit(t *testing.T) {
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
	body := businesshttp.BusinessSupplyRequest{Budget: budget.ID, Line: 1, Property: c.property.ID, Action: domainkit.ManagedService, Terms: domainkit.ManagedTerms{SourceVersion: version, Listing: ids.New(), Revision: 1, Currency: "NGN", Deadline: now.Add(time.Hour), Amount: 75000, Scope: "Repair garden wall", PropertyType: "RESIDENTIAL", Region: "NG-LA"}}
	pending := commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "POST", "/supply/purchase-requests", body, 201))
	path := "/supply/orders/" + pending.ID.String()
	decision := businesshttp.BusinessSupplyReview{Version: 1, Action: "AUTHORIZE", Digest: pending.Digest}
	c.must(c.owner, "POST", path+"/approve", decision, 403)
	decision.Approval = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &body.Terms.Amount, "NGN", map[string]any{"supply_order_id": pending.ID, "digest": pending.Digest, "decision": "AUTHORIZE", "version": 1})
	c.must(c.owner, "POST", path+"/approve", decision, 200)

	booking := ids.New()
	out := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{Command: pending.ID, ID: ids.New(), State: "ACCEPTED", Version: 4}, Booking: &booking, Digest: pending.Digest}
	report := strings.Repeat("b", 64)
	photo := domainkit.SupplyVisitPhoto{Digest: report, Phase: "AFTER"}
	nowStamp := time.Now().UTC()
	feedbackID := ids.New()
	var malformed atomic.Bool
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned supplier call")
		}
		w.Header().Set("Content-Type", "application/json")
		var data any
		switch r.Method + " " + r.URL.Path {
		case "POST " + domainkit.SupplyPrefix, "GET " + domainkit.SupplyPrefix + "/" + pending.ID.String() + "/status":
			data = out
		case "GET " + domainkit.SupplyPrefix + "/" + booking.String() + "/visit/feedback", "POST " + domainkit.SupplyPrefix + "/" + booking.String() + "/visit/feedback":
			if r.Method == "POST" {
				var in domainkit.SupplyFeedbackCommand
				if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Command != pending.ID || in.Request != out.ID || in.Digest != pending.Digest || len(in.EmailHash) != 64 || in.Input.Kind != "COMPLAINT" || in.Input.Version != 6 || in.Input.Report != report || r.Header.Get("Idempotency-Key") == "" {
					t.Error("wrong feedback authority")
				}
				w.WriteHeader(202)
			}
			response := domainkit.SupplyFeedbackReceipt{Version: 6, Report: report, Command: pending.ID, Request: out.ID, Booking: booking, Digest: pending.Digest, Items: []domainkit.SupplyFeedbackItem{{ID: feedbackID, Kind: "COMPLAINT", State: "PENDING", Reason: "WARRANTY", Created: nowStamp}}}
			if malformed.Load() {
				response.Request = ids.New()
			}
			data = response
		case "GET " + domainkit.SupplyPrefix + "/" + booking.String() + "/visit":
			v := domainkit.SupplyVisit{Command: pending.ID, Request: out.ID, Booking: booking, SourceDigest: pending.Digest, Version: 5, State: "SUBMITTED", Starts: nowStamp, Ends: nowStamp.Add(time.Hour), Report: report, Before: 1, After: 1}
			if malformed.Load() {
				v.Command = ids.New()
			}
			data = v
		case "POST " + domainkit.SupplyPrefix + "/" + booking.String() + "/visit/evidence":
			data = map[string]any{"photo": photo, "booking_id": booking, "link": domainkit.VisitLink{URL: "https://storage.example.test/restricted", Expires: nowStamp.Add(time.Minute)}}
		case "POST " + domainkit.SupplyPrefix + "/" + booking.String() + "/visit/accept":
			var in domainkit.BuyerVisit
			if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Buyer != out.ID || in.Version != 5 || in.Digest != report || r.Header.Get("Idempotency-Key") == "" {
				t.Error("bad source decision")
			}
			data = domainkit.VisitReceipt{ID: booking, Version: 6, State: "COMPLETED"}
		default:
			t.Error(r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer provider.Close()

	var e error
	c.domain.Suppliers, e = httpx.NewClient(httpx.ClientConfig{BaseURL: provider.URL, Tokens: c.supplySigner(platform.BusinessOperationsService), Audience: string(platform.ArtisanService)})
	if e != nil {
		t.Fatal(e)
	}
	visit := path + "/visit"
	decide := domainkit.SupplyVisitCommand{Action: "ACCEPT", Version: 5, Digest: report, Detail: "Source inspected work"}
	c.must(c.owner, "GET", visit, nil, 409)
	c.must(c.owner, "POST", path+"/reconcile", map[string]any{"version": 2}, 200)
	c.must(c.approver, "GET", visit, nil, 403)
	malformed.Store(true)
	c.must(c.owner, "GET", visit, nil, 409)
	malformed.Store(false)
	c.must(c.owner, "GET", visit, nil, 200)
	c.must(c.owner, "POST", visit+"/evidence", photo, 200)
	c.must(c.approver, "POST", visit, decide, 403)
	c.must(c.owner, "POST", visit, decide, 200)
	result := commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "GET", path, nil, 200))
	if result.VisitDecision == nil || result.VisitDecision.ID != booking || result.VisitDecision.State != "COMPLETED" || result.VisitDecision.Version != 6 {
		t.Fatal(result)
	}
	feedback := visit + "/feedback"
	in := domainkit.SupplyFeedbackInput{Kind: "COMPLAINT", Version: 6, Report: report, Reason: "WARRANTY", Detail: "Inspect the warranty period"}
	c.must(c.approver, "POST", feedback, in, 403)
	c.must(c.owner, "POST", feedback, in, 202)
	c.must(c.approver, "GET", feedback, nil, 403)
	c.must(c.owner, "GET", feedback, nil, 200)
	malformed.Store(true)
	c.must(c.owner, "GET", feedback, nil, 409)
	c.must(c.owner, "POST", feedback, in, 409)
}
