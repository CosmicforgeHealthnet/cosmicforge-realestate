package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"strings"
	"testing"
	"time"
)

func exerciseInvoicePeriod(t *testing.T, k *domaintest.Kit, owner, contract, buyer ids.ID, workspace string) {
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
	exec(`INSERT INTO provider_service_payment_refs(booking_id,quote_ref,intent_ref,allocation_ref,amount_minor,fee_minor,tax_minor,currency)
 VALUES($1,$2,$3,$4,150000,1000,3500,'NGN')`, contract, ids.New(), ids.New(), ids.New())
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
}
