package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func exerciseInvoicePeriod(t *testing.T, k *domaintest.Kit, owner, contract, buyer ids.ID, workspace string, status, observed *atomic.Value, wallet ids.ID) {
	t.Helper()
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	session := ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, owner)
	manage := func(p string, b any) domaintest.Response {
		return k.ActorSession(owner, session, "POST", p, ids.New().String(), b)
	}
	get := func(p string) map[string]any { return expect(k.Actor(owner, "GET", p, "", nil), 200) }
	path := "/finance/contracts/" + contract.String() + "/invoices"
	expect(k.Actor(k.Account("other-issuer@example.test"), "GET", path, "", nil), 404)
	if got := get(path)["occurrences"].([]any); len(got) != 3 || got[0].(map[string]any)["billable"] != false {
		t.Fatal(got)
	}
	body := map[string]any{"workspace_id": workspace, "source": "SERVICE", "source_id": contract, "due_at": time.Now().UTC().Add(time.Hour)}
	expect(manage("/finance/invoices", body), 409)
	// Isolate billing on one occurrence. Appointment execution is covered by
	// the surrounding service test. Completion alone is insufficient.
	exec(`UPDATE artisan_service_slots t SET starts_at=now()-interval '30 hours',ends_at=now()-interval '29 hours'
 FROM artisan_service_bookings b WHERE b.id=$1 AND t.id=b.slot_id`, contract)
	exec("UPDATE artisan_service_bookings SET visit_state='COMPLETED',version=version+1,report_digest=repeat('c',64) WHERE id=$1", contract)
	expect(manage("/finance/invoices", body), 409)
	exec(`INSERT INTO artisan_visit_history(booking_id,version,state,action,detail,actor_domain,actor_ref,digest)
 SELECT id,version,'COMPLETED','accept','Completed work confirmed','marketplace',$2,report_digest
 FROM artisan_service_bookings WHERE id=$1`, contract, buyer)
	id := expect(manage("/finance/invoices", body), 201)["id"].(string)
	bill := "/finance/invoices/" + id
	expect(manage("/finance/invoices", body), 409)
	v := get(bill)
	terms := v["schedule"].(map[string]any)
	if terms["kind"] != "RECURRING" || terms["contract_id"] != contract.String() || terms["time_zone"] != "Africa/Lagos" || terms["report_digest"] != strings.Repeat("c", 64) || v["amount_minor"] != 150000.0 {
		t.Fatal(v)
	}
	review := map[string]any{"version": 1, "amount_minor": 150000}
	expect(manage(bill+"/refresh", review), 409)
	// A later signed readback supplies the tax separately. Never issue stale
	// draft pricing, overwrite the previous version, or debit the customer.
	earnings := "/artisan/bookings/" + contract.String() + "/earnings"
	version := int(terms["booking_version"].(float64))
	charge := expect(manage(earnings, map[string]int{"version": version}), 200)
	if charge["model"] != "SERVICE_PERIOD" || charge["labour_minor"] != 150000.0 {
		t.Fatal(charge)
	}
	q := domainkit.BookingBacking{Booking: contract, Quote: ids.MustParse(charge["payment_id"].(string)), Buyer: buyer, Agreement: charge["agreement_digest"].(string), Terms: strings.Repeat("b", 64), Labour: 150000, Amount: 153500, Fee: 1000, Tax: 3500, Currency: "NGN", State: "READY"}
	preview := "/finance/fee-preview?kind=ARTISAN_RECURRING&preview_id=" + q.Quote.String()
	if v := get(preview); v["gross_minor"] != 150000.0 || v["locked"] != false || v["policy_key"] != "ARTISAN_RECURRING" {
		t.Fatal(v)
	}
	expect(k.Actor(owner, "GET", strings.Replace(preview, "ARTISAN_RECURRING", "ARTISAN_MANPOWER", 1), "", nil), 404)
	status.Store(q)
	approve := func() domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+contract.String()+"/payment", ids.New().String(), domainkit.BookingConsent{Payment: q.Quote, Amount: q.Amount, Terms: q.Terms, Authorize: true})
	}
	expect(approve(), 409)
	q.Model = "SERVICE_PERIOD"
	status.Store(q)
	expect(approve(), 200)
	expect(k.Actor(owner, "GET", preview, "", nil), 404)
	expect(approve(), 409)
	intent, allocation := ids.New(), ids.New()
	q.Intent, q.Allocation, q.State, q.Protected, q.Funded = &intent, &allocation, "VERIFIED_SUCCESS", true, true
	status.Store(q)
	if err := k.App.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	expect(manage(bill+"/issue", review), 409)
	expect(manage(bill+"/refresh", review), 409)
	review["amount_minor"] = 153500
	expect(manage(bill+"/refresh", review), 200)
	expect(manage(bill+"/issue", review), 409)
	review["version"] = 2
	expect(manage(bill+"/issue", review), 200)
	v = get(bill)
	if v["state"] != "COLLECTED" || len(v["draft_history"].([]any)) != 2 {
		t.Fatal(v)
	}
	review["version"] = 3
	expect(manage(bill+"/refresh", review), 409)
	rows := get(path)["occurrences"].([]any)
	if len(rows) != 3 || rows[0].(map[string]any)["invoice_id"] != id || rows[0].(map[string]any)["outstanding_minor"] != 0.0 || rows[1].(map[string]any)["invoice_id"] != nil {
		t.Fatal(rows)
	}
	exercisePaymentSignals(t, k, owner, session, wallet, workspace, q, observed)
}

func checkDeliveryPayable(t *testing.T, k *domaintest.Kit, seller, other ids.ID, shipment string, eligible bool) {
	t.Helper()
	ctx := t.Context()
	var job, workspace ids.ID
	e := k.RT.Pool.QueryRow(ctx, `SELECT j.id,o.workspace_id FROM vendor_transport_jobs j JOIN vendor_shipments h ON h.id=j.shipment_id
 JOIN vendor_seller_orders o ON o.id=h.order_id WHERE j.shipment_id=$1`, shipment).Scan(&job, &workspace)
	if e != nil {
		t.Fatal(e)
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	draft := func(actor ids.ID) domaintest.Response {
		return k.Actor(actor, "POST", "/finance/invoices", ids.New().String(), map[string]any{"workspace_id": workspace, "source": "DELIVERY", "source_id": job, "due_at": time.Now().UTC().Add(24 * time.Hour)})
	}
	expect(draft(other), 404)
	if !eligible {
		expect(draft(seller), 409)
		return
	}
	invoice := expect(draft(seller), 201)["id"].(string)
	expect(draft(seller), 409)
	session := ids.New()
	_, e = k.RT.Pool.Exec(ctx, "INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, seller)
	if e != nil {
		t.Fatal(e)
	}
	path := "/finance/invoices/" + invoice
	expect(k.ActorSession(seller, session, "POST", path+"/issue", ids.New().String(), map[string]int{"version": 1, "amount_minor": 2500}), 200)
	r := k.Actor(seller, "GET", path, "", nil)
	v := expect(r, 200)
	if v["direction"] != "PAYABLE" || v["outstanding_minor"] != 2500.0 || v["verified_minor"] != 0.0 || v["cash_minor"] != 0.0 || v["payment_ref"] != nil || strings.Contains(string(r.Raw), "proof_ref") || strings.Contains(string(r.Raw), "destination_ref") {
		t.Fatal(string(r.Raw))
	}
}
