package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func exerciseMaintenanceAgreement(t *testing.T, k *domaintest.Kit, owner, buyer, service, visit, checkout, order ids.ID) {
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	// Extend the eligibility window for the separate weekly contract only.
	exec("UPDATE provider_eligibility_reviews SET expires_at=now()+interval '30 days'")
	body := map[string]any{"version": 1, "region": "NG-LA", "starts_at": time.Now().UTC().Add(48 * time.Hour), "time_zone": "Africa/Lagos", "repeat": domainkit.RepeatRule{Count: 3, Frequency: "WEEKLY", Checklist: "Inspect solar panel circuits", SLA: "Visit within two hours"}}
	schedule := k.Actor(owner, "POST", "/artisan/services/"+service.String()+"/slots", ids.New().String(), body)
	if schedule.Status != 201 {
		t.Fatal("weekly maintenance", string(schedule.Raw))
	}
	slot := ids.MustParse(schedule.Data()["id"].(string))
	terms := domainkit.BuyerBooking{Buyer: buyer, BookingInput: domainkit.BookingInput{Service: service, Revision: 1, Slot: slot, Property: "RESIDENTIAL"}}
	held := quotedServiceCall(t, k, buyer, "bookings/hold", ids.New().String(), terms, 200).Data()
	id := ids.MustParse(held["id"].(string))
	proposal := domainkit.ContractProposal{Booking: id, Version: 1, Digest: held["digest"].(string), Cycle: "MONTHLY"}
	quoted := k.Actor(owner, "POST", "/artisan/contracts/quote", ids.New().String(), proposal)
	if quoted.Status != 201 {
		t.Fatal("monthly quote", string(quoted.Raw))
	}
	consent := domainkit.BuyerBooking{Buyer: buyer, BookingInput: domainkit.BookingInput{Version: 1, Digest: proposal.Digest, ContractQuote: quoted.Data()["digest"].(string), Maintenance: &checkout}}
	path := "contracts/" + id.String() + "/accept"
	post := func(want int) domaintest.Response {
		t.Helper()
		return quotedServiceCall(t, k, buyer, path, ids.New().String(), consent, want)
	}
	quotedServiceCall(t, k, buyer, "bookings/"+id.String()+"/accept", ids.New().String(), consent, 409)
	post(409)
	// The real gateway covers collection and buyer report approval. Isolate
	// those read models here from the new schedule and acceptance commands.
	exec("UPDATE vendor_seller_orders SET state='COLLECTED' WHERE id=$1", order)
	post(409)
	exec("UPDATE artisan_service_bookings SET report_digest=repeat('a',64) WHERE id=$1", visit)
	exec(`INSERT INTO artisan_visit_history(booking_id,version,state,action,detail,actor_domain,actor_ref,digest)
 SELECT id,version,'COMPLETED','accept','Completed work confirmed','marketplace',$2,report_digest FROM artisan_service_bookings WHERE id=$1`, visit, buyer)
	fake := ids.New()
	consent.Maintenance = &fake
	post(409)
	consent.Maintenance = &checkout
	if r := post(200); r.Data()["maintenance_checkout_id"] != checkout.String() {
		t.Fatal("missing maintenance link", string(r.Raw))
	}
	post(409)
	read := quotedServiceCall(t, k, buyer, "combined/transactions/"+checkout.String(), "", nil, 200)
	if read.Data()["maintenance_contract_id"] != id.String() {
		t.Fatal("missing maintenance schedule", string(read.Raw))
	}
	var n int
	if e := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM artisan_service_bookings b WHERE b.contract_id=$1 AND b.state='CONFIRMED' AND NOT EXISTS(SELECT FROM provider_service_payment_refs p WHERE p.booking_id=b.id)`, id).Scan(&n); e != nil || n != 3 {
		t.Fatal("follow-up was charged or lost", e, n)
	}
}
