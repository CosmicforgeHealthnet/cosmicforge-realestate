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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestBusinessSupplyOrder(t *testing.T)        { businessPurchase(t, "retail") }
func TestBusinessRFQ(t *testing.T)                { businessPurchase(t, "tender") }
func TestBusinessRentalApproval(t *testing.T)     { businessPurchase(t, "rental") }
func TestBusinessExpiredSupplyGrant(t *testing.T) { businessPurchase(t, "expired") }
func TestBusinessWholesalePurchase(t *testing.T)  { businessPurchase(t, "wholesale") }
func businessPurchase(t *testing.T, mode string) {
	tender, rental, expired, wholesale := mode == "tender", mode == "rental", mode == "expired", mode == "wholesale"
	t.Helper()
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
	if wholesale {
		book := ids.New()
		body.Terms.WholesaleBook = &book
	}
	if rental {
		start := body.Terms.Deadline.Add(time.Hour)
		body.Action = domainkit.ManagedRental
		body.Terms = domainkit.ManagedTerms{SourceVersion: version, Listing: ids.New(), Revision: 1, Currency: "NGN", Deadline: body.Terms.Deadline, Amount: 45400, RentalTax: 400, RentalDeposit: 5000, Start: &start, Duration: 1}
	}
	if tender {
		seller := ids.New()
		request := domainkit.SupplyRFQ{Property: c.property.ID, SourceVersion: version, Budget: budget.ID, Line: 1, Region: "NG-LA", Ceiling: 75000, Deadline: now.Add(10 * time.Minute), Sellers: []ids.ID{seller}, Lines: []domainkit.SupplyRFQLine{{Type: ids.New(), Specification: "Approved Portland cement", Unit: "BAG", Quantity: "2", Grades: []string{"42.5"}, Due: now.Add(45 * time.Minute)}}}
		asset := c.commercialNode("/assets", map[string]any{"parent_id": c.property.ID, "code": "BOILER-301", "name": "Boiler", "attributes": map[string]any{"serial": "HX-04", "model": "Heat-X"}})
		request.Replacement = &domainkit.SupplyReplacement{Asset: asset.ID, Version: int64(asset.Version)}
		c.must(c.owner, "POST", "/supply/rfqs", request, 409)
		asset = c.activateNode(asset)
		c.must(c.owner, "POST", "/supply/rfqs", request, 409)
		request.Replacement.Version = int64(asset.Version)
		q := commercialData[businesshttp.CorporateRFQ](t, c.must(c.owner, "POST", "/supply/rfqs", request, 201))
		g := q.Grant
		if !g.Valid(now) || g.Replacement == nil || *g.Replacement != *request.Replacement || g.Organisation != c.owner.registered.OrganisationID || q.Version != 1 || q.State != "PROPOSED" {
			t.Fatal("incorrect source request")
		}
		root := "/supply/rfqs/" + g.ID.String()
		decision := businesshttp.RFQApproval{Version: 1, Digest: g.Digest}
		c.must(c.owner, "POST", root+"/approve", decision, 403)
		decision.Approval = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &g.Ceiling, "NGN", map[string]any{"supply_rfq_id": g.ID, "digest": g.Digest, "decision": "PUBLISH", "version": 1})
		c.must(c.owner, "POST", root+"/approve", decision, 200)
		c.must(c.owner, "POST", root+"/approve", decision, 409)
		for _, svc := range []platform.Service{platform.PropertyManagerService, platform.ArtisanService} {
			token, e := c.supplySigner(svc).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: g.Organisation})
			if e != nil {
				t.Fatal(e)
			}
			got, raw := c.rootGet("/internal/v1/business-supply/procurement/requests/"+g.ID.String(), map[string]string{"Authorization": "Bearer " + token})
			if svc != platform.ArtisanService {
				if got != 403 {
					t.Fatalf("unauthorized grant %d %s", got, raw)
				}
				continue
			}
			if got != 200 || commercialData[domainkit.SupplyRFQ](t, raw).Approval != decision.Approval {
				t.Fatalf("grant %d %s", got, raw)
			}
		}
		offer := domainkit.SupplyOffer{Award: domainkit.SupplyAwardRef{Request: g.ID, Line: g.Lines[0].ID, Version: 1, Bid: ids.New(), BidVersion: 1}, Seller: seller, Product: ids.New(), Variant: ids.New(), Revision: 1, Unit: "BAG", Quantity: "2", Price: 36000, Tax: 1000, Shipping: 500, Brand: "Example", Grade: "42.5", Lead: 0, Warranty: "Manufacturer warranty", Detail: "Delivery to buyer warehouse", Expires: now.Add(8 * time.Minute), Due: g.Lines[0].Due}
		offer.Award.Digest = offer.ComputeDigest()
		var invalid atomic.Bool
		var submissions atomic.Int32
		invalid.Store(true)
		supplier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				t.Error("unsigned supplier call")
			}
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == domainkit.SupplyPrefix+"/products" {
				if r.Method != "GET" || r.URL.Query().Get("q") != "cement" || len(r.URL.Query()) != 1 {
					t.Error("private property scope leaked to supplier catalogue")
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"items": []any{}}})
				return
			}
			if r.Method == "POST" {
				var in domainkit.SupplyRFQDispatch
				submissions.Add(1)
				if r.Header.Get("Idempotency-Key") != "rfq-"+g.ID.String() || json.NewDecoder(r.Body).Decode(&in) != nil || in.Organisation != g.Organisation || in.Request != g.ID || r.URL.Path != domainkit.ProcurementPrefix+"/requests" {
					t.Error("wrong publication")
				}
				w.WriteHeader(409) // Original publication response was lost. Read back the signed state.
				return
			}
			if r.Method != "GET" || r.URL.Path != domainkit.ProcurementPrefix+"/requests/"+g.ID.String() || r.URL.Query().Get("organisation_id") != g.Organisation.String() {
				t.Error("wrong offer readback")
			}
			v := offer
			if invalid.Load() {
				v.Seller = ids.New()
				v.Award.Digest = v.ComputeDigest()
			}
			out := domainkit.SupplyRFQStatus{Request: g.ID, Digest: g.Digest, State: "OPEN", Version: 1, Offers: []domainkit.SupplyOffer{v}}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": out})
		}))
		defer supplier.Close()
		var err error
		c.domain.Suppliers, err = httpx.NewClient(httpx.ClientConfig{BaseURL: supplier.URL, Tokens: c.supplySigner(platform.BusinessOperationsService), Audience: string(platform.ArtisanService)})
		if err != nil {
			t.Fatal(err)
		}
		query := "?property_id=" + c.property.ID.String() + "&branch_id=" + c.property.BranchID.String()
		c.must(c.owner, "GET", "/supply/catalogue"+query+"&kind=products&q=cement", nil, 200)
		c.must(c.owner, "GET", "/supply/catalogue"+query+"&kind=products&department_id="+ids.New().String(), nil, 403)
		c.must(c.owner, "GET", "/supply/rfqs?property_id="+c.property.ID.String()+"&branch_id="+ids.New().String(), nil, 403)
		refresh := businesshttp.BusinessSupplyRefresh{Version: 2}
		c.must(c.owner, "POST", root+"/reconcile", refresh, 409)
		invalid.Store(false)
		if _, err = c.domain.Auth.Service.Pool.Exec(t.Context(), "UPDATE business_supply_rfqs SET sync_after=now()-interval '1 minute' WHERE id=$1", g.ID); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err = c.domain.ReconcileSupplyOrders(t.Context(), 2); err != nil {
				t.Fatal(err)
			}
		}
		if submissions.Load() != 2 {
			t.Fatalf("unexpected publication attempts %d", submissions.Load())
		}
		c.must(c.owner, "POST", root+"/reconcile", businesshttp.BusinessSupplyRefresh{Version: 3}, 200)
		c.must(c.owner, "POST", root+"/reconcile", refresh, 409)
		published := commercialData[businesshttp.CorporateRFQ](t, c.must(c.owner, "GET", root, nil, 200))
		page := commercialData[struct{ Items []businesshttp.CorporateRFQ }](t, c.must(c.owner, "GET", "/supply/rfqs"+query, nil, 200))
		if len(page.Items) != 1 || page.Items[0].Grant.ID != g.ID || page.Items[0].State != "PUBLISHED" {
			t.Fatal("tender not visible in branch")
		}
		if published.State != "PUBLISHED" || published.Supplier == nil || len(published.Supplier.Offers) != 1 || published.Supplier.Offers[0].Award != offer.Award {
			t.Fatal("lost offer")
		}
		body.Terms = domainkit.ManagedTerms{SourceVersion: version, RFQ: &offer.Award, Listing: offer.Product, Revision: offer.Revision, Variant: &offer.Variant, Quantity: offer.Quantity, Unit: offer.Unit, Currency: "NGN", Deadline: offer.Due, Amount: 74000, Tax: 2000}
		c.must(c.owner, "POST", "/supply/purchase-requests", body, 409)
		body.Terms.Amount = 75000
	}
	pending := commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "POST", "/supply/purchase-requests", body, 201))
	// Both independent PO requests fit the available budget when raised.
	// Either may be approved first, but the second decision cannot overrun
	// the approved line even with a valid expense approval.
	var competing domainkit.SupplyOrder
	var rival businesshttp.BusinessSupplyReview
	if wholesale {
		competing = commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "POST", "/supply/purchase-requests", body, 201))
		rival = businesshttp.BusinessSupplyReview{Version: 1, Action: "AUTHORIZE", Digest: competing.Digest}
		rival.Approval = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &body.Terms.Amount, "NGN", map[string]any{"supply_order_id": competing.ID, "digest": competing.Digest, "decision": "AUTHORIZE", "version": 1})
	}
	path := "/supply/orders/" + pending.ID.String()
	decision := businesshttp.BusinessSupplyReview{Version: 1, Action: "AUTHORIZE", Digest: pending.Digest}
	c.must(c.owner, "POST", path+"/approve", decision, 403)
	decision.Approval = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &body.Terms.Amount, "NGN", map[string]any{"supply_order_id": pending.ID, "digest": pending.Digest, "decision": "AUTHORIZE", "version": 1})
	c.must(c.owner, "POST", path+"/approve", decision, 200)
	if wholesale {
		other := "/supply/orders/" + competing.ID.String()
		raw := c.must(c.owner, "POST", other+"/approve", rival, 409)
		if !strings.Contains(string(raw), "BUDGET_EXCEEDED") {
			t.Fatal("expected current budget denial")
		}
		blocked := commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "GET", other, nil, 200))
		if blocked.Version != 1 || blocked.State != "PENDING" || blocked.Provider != nil {
			t.Fatal("an unfunded order was dispatched")
		}
	}
	token, e := c.supplySigner(platform.ArtisanService).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
	if e != nil {
		t.Fatal(e)
	}
	status, raw := c.rootGet("/internal/v1/business-supply/managed-supply/"+pending.ID.String(), map[string]string{"Authorization": "Bearer " + token})
	if wholesale {
		grant := commercialData[domainkit.ManagedGrant](t, raw)
		if grant.Terms.WholesaleBook == nil || *grant.Terms.WholesaleBook != *body.Terms.WholesaleBook || grant.Terms.Amount != body.Terms.Amount || grant.Terms.Quantity != body.Terms.Quantity {
			t.Fatal("missing approved wholesale terms")
		}
	}
	if status != 200 || commercialData[domainkit.ManagedGrant](t, raw).Approval != decision.Approval {
		t.Fatalf("%d %s", status, raw)
	}
	c.must(c.owner, "GET", path, nil, 200)
	if tender {
		grant := commercialData[domainkit.ManagedGrant](t, raw)
		if grant.Terms.RFQ == nil || *grant.Terms.RFQ != *body.Terms.RFQ {
			t.Fatal("award omitted from supplier authority")
		}
		c.must(c.owner, "POST", "/supply/purchase-requests", body, 409)
		var posts atomic.Int32
		reserved := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{Command: pending.ID, ID: ids.New(), State: "RESERVED", Version: 1}, Digest: pending.Digest}
		processor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				t.Error("unsigned supplier call")
			}
			w.Header().Set("Content-Type", "application/json")
			if r.Method == "POST" {
				var in domainkit.ManagedDispatch
				if json.NewDecoder(r.Body).Decode(&in) != nil || in.Command != pending.ID || in.Organisation == nil || *in.Organisation != c.owner.registered.OrganisationID || r.URL.Path != domainkit.ProcurementPrefix+"/awards" || r.Header.Get("Idempotency-Key") != pending.ID.String() {
					t.Error("wrong corporate dispatch")
				}
				posts.Add(1)
				w.WriteHeader(409)
				return
			}
			if r.Method != "GET" || r.URL.Path != domainkit.SupplyPrefix+"/"+pending.ID.String()+"/status" || r.URL.Query().Get("organisation_id") != c.owner.registered.OrganisationID.String() {
				t.Error("wrong order readback")
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": reserved})
		}))
		defer processor.Close()
		c.domain.Suppliers, e = httpx.NewClient(httpx.ClientConfig{BaseURL: processor.URL, Tokens: c.supplySigner(platform.BusinessOperationsService), Audience: string(platform.ArtisanService)})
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
		received := commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "GET", path, nil, 200))
		if received.State != "RESERVED" || received.Provider == nil || received.Provider.ID != reserved.ID || posts.Load() != 1 {
			t.Fatal("corporate recovery did not converge")
		}
		return
	}
	out := domainkit.SupplyStatus{ManagedResult: domainkit.ManagedResult{Command: pending.ID, ID: ids.New(), State: "RESERVED", Version: 1}, Digest: pending.Digest}
	if rental {
		grant := commercialData[domainkit.ManagedGrant](t, raw)
		if grant.RentalAuthority == nil || grant.RentalAuthority.Principal != c.owner.registered.OrganisationID || grant.RentalAuthority.Intent != nil {
			t.Fatal("wrong organization or fabricated hire funding")
		}
		i := domainkit.SupplyInvoice{Order: out.ID, Command: pending.ID, SourceDigest: pending.Digest, Amount: body.Terms.Amount, Tax: 400, Fee: 800, Currency: "NGN", Policy: ids.New(), Revision: "rental-1", Expires: body.Terms.Deadline, Rental: &domainkit.SupplyRentalTerms{Agreement: strings.Repeat("a", 64), Equipment: body.Terms.Listing, Revision: body.Terms.Revision, Start: body.Terms.Start.UTC().Truncate(time.Microsecond), Units: 1, Rent: 40000, Deposit: 5000}}
		i.Digest = i.ComputeDigest()
		out.State, out.Invoice, out.Version = "PAYMENT_PENDING", &i, 2
	}
	var delivered, available atomic.Bool
	delivery := domainkit.SupplyDelivery{ID: ids.New(), Digest: strings.Repeat("c", 64), Quantity: "2", Decision: "ACCEPT"}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != domainkit.SupplyPrefix+"/"+pending.ID.String()+"/status" || r.URL.Query().Get("organisation_id") != c.owner.registered.OrganisationID.String() || r.Header.Get("Authorization") == "" {
			t.Error("wrong supplier observation")
		}
		w.Header().Set("Content-Type", "application/json")
		if expired && !available.Load() {
			w.WriteHeader(503)
			return
		}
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
	if expired {
		previous := c.domain.Auth.Service.Now
		c.domain.Auth.Service.Now = func() time.Time { return now.Add(2 * time.Hour) }
		defer func() { c.domain.Auth.Service.Now = previous }()
		code, _ := c.rootGet("/internal/v1/business-supply/managed-supply/"+pending.ID.String(), map[string]string{"Authorization": "Bearer " + token})
		if code != 403 {
			t.Fatalf("expired source returned %d", code)
		}
		for _, phase := range []string{"GRANT_EXPIRED", "GRANT_EXPIRED", "RESERVED", "RESERVED"} {
			available.Store(phase == "RESERVED")
			pool := c.domain.Auth.Service.Pool
			if _, err := pool.Exec(t.Context(), "UPDATE property_supply_orders SET sync_after=now()-interval '1 minute' WHERE id=$1", pending.ID); err != nil {
				t.Fatal(err)
			}
			if err := c.domain.ReconcileSupplyOrders(t.Context(), 2); err != nil {
				t.Fatal(err)
			}
			var ok bool
			if err := pool.QueryRow(t.Context(), `SELECT state=$2 AND amount_minor=75000 AND budget_id=$4 AND approval_id=$5 AND
  version=CASE WHEN $2='RESERVED' THEN 4 ELSE 3 END AND
  ($2<>'RESERVED' OR projection#>>'{provider,id}'=$3) FROM property_supply_orders WHERE id=$1`, pending.ID, phase, out.ID.String(), budget.ID, decision.Approval).Scan(&ok); err != nil || !ok {
				t.Fatal("Business recovery", phase, err)
			}
		}
		return
	}
	for range 2 {
		if _, e = c.domain.Auth.Service.Pool.Exec(t.Context(), "UPDATE property_supply_orders SET sync_after=now()-interval '1 minute' WHERE id=$1", pending.ID); e != nil {
			t.Fatal(e)
		}
		if e = c.domain.ReconcileSupplyOrders(t.Context(), 2); e != nil {
			t.Fatal(e)
		}
	}
	if rental {
		order := commercialData[domainkit.SupplyOrder](t, c.must(c.owner, "GET", path, nil, 200))
		if order.Provider == nil || order.Provider.Invoice == nil || order.State != "PAYMENT_PENDING" {
			t.Fatal("business missing rental invoice")
		}
		pay := businesshttp.BusinessSupplyReview{Version: order.Version, Action: "PAY", Digest: out.Invoice.Digest}
		c.must(c.owner, "POST", path+"/approve", pay, 403)
		pay.Approval = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &body.Terms.Amount, "NGN", map[string]any{"supply_order_id": pending.ID, "digest": pay.Digest, "decision": pay.Action, "version": pay.Version})
		c.must(c.owner, "POST", path+"/approve", pay, 200)
		pay.Version++
		pay.Action = "CONFIRM_RENTAL"
		c.must(c.owner, "POST", path+"/approve", pay, 409)
		return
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
