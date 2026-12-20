package e2e

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// POJ-39. A verified company and its manager independently reserve the
// inspected self-operated mower. Neither reservation authorizes a debit,
// changes custody or accepts the Marketplace operator agreement.
func (j *providerJourney) exerciseBusinessHires(equipment ids.ID) {
	t, p := j.t, j.crossEnv
	t.Helper()
	b := supplyBusinessProperty(t, p)
	b.stepUp(b.owner)
	b.stepUp(b.approver)
	now := time.Now().UTC().Truncate(time.Second)
	amount := int64(10060) // rent 6000, tax 60, refundable deposit 4000
	type obj = map[string]any
	type record struct {
		ID      ids.ID
		Version int64
	}
	create := func(path string, data any) record {
		t.Helper()
		return dataOf[record](t, b.must(b.owner, "POST", path, data, 201))
	}
	approve := func(action string, operation any) ids.ID {
		t.Helper()
		return b.approval(action, "finance:approve", "", &amount, "NGN", operation, "COMPANY", b.owner.org)
	}
	centre := create("/cost-centres", obj{"property_id": b.property, "code": "GROUNDS", "name": "Grounds maintenance", "reason": "Equipment rental"})
	period := create("/fiscal-periods", obj{"code": "GARDEN", "starts_on": now.AddDate(0, 0, -1).Format(time.DateOnly), "ends_on": now.AddDate(0, 1, 0).Format(time.DateOnly), "reason": "Grounds maintenance period"})
	budget := create("/budgets", obj{"cost_centre_id": centre.ID, "fiscal_period_id": period.ID, "currency": "NGN", "reason": "Approved equipment hire", "lines": []obj{{"line_no": 1, "category": "MAINTENANCE", "amount_minor": amount, "approval_threshold_minor": 10000}}})
	activation := approve("COMMERCIAL_BUDGET_ACTIVATION", obj{"budget_id": budget.ID, "budget_version": budget.Version})
	b.must(b.owner, "POST", "/budgets/"+budget.ID.String()+"/activate", obj{"version": budget.Version, "approval_id": activation, "reason": "Independent hire review"}, 200)
	terms := func(version int64, offset time.Duration) domainkit.ManagedTerms {
		start := now.Add(offset)
		return domainkit.ManagedTerms{SourceVersion: version, Listing: equipment, Revision: 1, Currency: "NGN", Deadline: now.Add(15 * time.Minute), Start: &start, Duration: 1, RentalTax: 60, RentalDeposit: 4000, Amount: amount}
	}
	direct := terms(b.node(b.property).Version, 2*time.Hour)
	pending := dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "POST", "/supply/purchase-requests", obj{"action": domainkit.ManagedRental, "property_id": b.property, "budget_id": budget.ID, "budget_line_no": 1, "terms": direct}, 201))
	path := "/supply/orders/" + pending.ID.String()
	decision := approve("COMMERCIAL_EXPENSE_APPROVAL", obj{"supply_order_id": pending.ID, "decision": "AUTHORIZE", "version": pending.Version, "digest": pending.Digest})
	authorize := func(digest string, want int) response {
		t.Helper()
		return b.must(b.owner, "POST", path+"/approve", obj{"action": "AUTHORIZE", "version": pending.Version, "digest": digest, "approval_id": decision}, want)
	}
	authorize(strings.Repeat("a", 64), 403)
	unchanged := dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "GET", path, nil, 200))
	if unchanged.State != "PENDING" || unchanged.Version != pending.Version || unchanged.Digest != pending.Digest || unchanged.Provider != nil || unchanged.Budget == nil || *unchanged.Budget != budget.ID {
		t.Fatal("wrong hire digest consumed company approval", unchanged)
	}
	authorize(pending.Digest, 200)
	directHold := j.checkUnpaidHire(t, b, pending.ID, pending.Digest, direct, true)

	m := newSupplyManager(t, p, b, "equipment@manager.cross", amount, true)
	pm := m.supplyRequest(t)
	delegated := terms(m.assignment.Version, 4*time.Hour)
	mandate := "/mandates/" + m.mandate.String()
	approval := dataOf[record](t, pm("POST", "/approval-requests", obj{"mandate_source": "BUSINESS", "mandate_id": m.mandate, "action": domainkit.ManagedRental, "payload": delegated, "amount_minor": amount, "currency": "NGN", "summary": "One hour self-operated grounds equipment"}, 201))
	b.stepUp(b.owner)
	b.must(b.owner, "POST", "/manager-approval-requests/"+approval.ID.String()+"/decision", obj{"decision": "APPROVE", "version": 1}, 200)
	eventually(t, 30*time.Second, "single-use equipment approval", func() bool {
		return dataOf[struct{ State string }](t, pm("GET", "/approval-requests/"+approval.ID.String(), nil, 200)).State == "APPROVED"
	})
	submit := func(items domainkit.ManagedTerms, want int) response {
		t.Helper()
		return pm("POST", mandate+"/rental-requests", obj{"mandate_source": "BUSINESS", "approval_request_id": approval.ID, "payload": items}, want)
	}
	changed := terms(m.assignment.Version, 5*time.Hour)
	if r := submit(changed, 409); !strings.Contains(string(r.body), "APPROVAL_DIGEST_MISMATCH") {
		t.Fatal("changed hire window was not denied against the exact manager approval", string(r.body))
	}
	rc := dataOf[obj](t, submit(delegated, 201))
	if rc["state"] != "COMMITTED" || rc["property_id"] != b.property.String() || rc["mandate_id"] != m.mandate.String() || rc["source_assignment_id"] != m.assignment.ID.String() || rc["manager_account_id"] != m.id.String() || rc["approval_request_id"] != approval.ID.String() || rc["action"] != domainkit.ManagedRental {
		t.Fatal("rental escaped the approved property or manager mandate", rc)
	}
	command := ids.MustParse(rc["id"].(string))
	read := func() domainkit.ManagedResult {
		t.Helper()
		return dataOf[struct{ Provider domainkit.ManagedResult }](t, pm("GET", mandate+"/supply-commands/"+command.String(), nil, 200)).Provider
	}
	reserved := read()
	if reserved.State != "HELD" || reserved.Command != command || reserved.ID.IsZero() || reserved.ID == directHold {
		t.Fatal("wrong manager equipment hold", reserved)
	}
	id := j.checkUnpaidHire(t, b, command, rc["digest"].(string), delegated, false)
	if ended := read(); id != reserved.ID || ended.ID != id || ended.Command != command || ended.State != "CANCELLED" || ended.Version <= reserved.Version {
		t.Fatal("manager did not read the company's cancellation of the same hire", ended)
	}
	t.Log("POJ-39: direct company and approved manager held and cancelled separate windows. No invoice, payment or custody transfer.")
}

func (j *providerJourney) checkUnpaidHire(t *testing.T, b *bizEnv, id ids.ID, digest string, terms domainkit.ManagedTerms, direct bool) ids.ID {
	t.Helper()
	path := "/supply/orders/" + id.String()
	observe := func(state string) domainkit.SupplyOrder {
		t.Helper()
		for range 4 {
			current := dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "GET", path, nil, 200))
			r := b.call(b.owner, "POST", path+"/reconcile", map[string]any{"version": current.Version})
			if r.status == 409 {
				time.Sleep(150 * time.Millisecond)
				continue
			}
			o := dataOf[domainkit.SupplyOrder](t, mustStatus(t, r, 200))
			if o.State != state || o.Pending != nil {
				continue
			}
			if o.ID != id || o.Action != domainkit.ManagedRental || o.Property != b.property || o.Direct != direct || o.Digest != digest || !reflect.DeepEqual(o.Terms, terms) ||
				o.Payment != nil || o.PaymentApproval != nil || o.Provider == nil || o.Provider.Command != id || o.Provider.State != state || o.Provider.Digest != digest || o.Provider.Invoice != nil {
				t.Fatal("incorrect or billed equipment hold", o)
			}
			return o
		}
		t.Fatalf("company hire did not reach %s", state)
		return domainkit.SupplyOrder{}
	}
	held := observe("HELD")
	verify := func(visible bool, order domainkit.SupplyOrder) {
		t.Helper()
		var rows struct {
			Items []struct {
				domainkit.Rental
				Handed    *time.Time `json:"handed_at"`
				Confirmed *time.Time `json:"confirmed_at"`
			}
		}
		mustStatus(t, j.as(j.owner, "GET", providerPrefix+"/vendor/rentals", nil), 200).data(t, &rows)
		found := false
		for _, row := range rows.Items {
			if row.ID != held.Provider.ID {
				continue
			}
			found = true
			if row.Terms.ID != row.ID || row.State != order.State || row.Version != order.Provider.Version || row.Terms.Equipment != terms.Listing || row.Terms.Operator != nil || row.Terms.Package != nil || row.Terms.Revision != terms.Revision || row.Terms.Units != terms.Duration || row.EarningsReady || row.Handed != nil || row.Confirmed != nil ||
				row.Terms.Rent+row.Terms.Deposit+terms.RentalTax != terms.Amount || row.Terms.Rent != 6000 || row.Terms.Deposit != terms.RentalDeposit || !row.Terms.Start.Equal(*terms.Start) || !row.Terms.End.Equal(terms.Start.Add(time.Hour)) || row.Digest != row.Terms.Digest() {
				t.Fatal("seller agreement or custody mismatch", row)
			}
		}
		if !found {
			t.Fatal("missing seller rental")
		}
		path := buyerPrefix + "/catalogue/rentals?rate_unit=HOUR&units=1&region=NG-LA&starts_at=" + terms.Start.Format(time.RFC3339)
		page := j.request("", "GET", path, nil, 200)
		available := false
		for _, item := range page["items"].([]any) {
			if item.(map[string]any)["id"] == terms.Listing.String() {
				available = true
			}
		}
		if available != visible {
			t.Fatal("wrong public availability for equipment", order.State)
		}
	}
	verify(false, held)
	stop := func(hash string, want int) {
		t.Helper()
		b.must(b.owner, "POST", path+"/approve", domainkit.SupplyReview{Version: held.Version, Digest: hash, Action: "CANCEL", Reason: "Hold no longer required"}, want)
	}
	stop(strings.Repeat("f", 64), 409)
	stop(digest, 200)
	ended := observe("CANCELLED")
	if ended.Provider.ID != held.Provider.ID || ended.Provider.Version <= held.Provider.Version {
		t.Fatal("cancellation lost original rental")
	}
	verify(true, ended)
	return held.Provider.ID
}
