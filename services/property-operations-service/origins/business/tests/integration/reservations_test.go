package integration

import (
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/reservations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"sync"
	"testing"
	"time"
)

func reservationPolicyFixture(c *commercialHarness, risk bool) businesshttp.ReservationPolicyView {
	c.t.Helper()
	in := businesshttp.ReservationPolicyCommand{PropertyID: c.property.ID, Definition: reservations.Policy{AllowedPaymentPolicyIDs: []ids.ID{reservationPaymentProvider(c).policy.ID}, AllowedSources: []string{"DIRECT", "GROUP", "MARKETPLACE", "OTA", "WALK_IN", "CORPORATE"}, AllowedGuarantees: []string{"PAY_AT_PROPERTY", "CHANNEL_COLLECT"}, MaxGuaranteeMinor: 1000000, HoldSeconds: 600, AllowSourceCancellation: true, RequireRiskClear: risk, CancellationHours: 24, CancellationPenaltyBPS: 5000, NoShowGraceHours: 2, NoShowRetainNights: 1, CheckInLocal: "14:00", CheckOutLocal: "11:00", PolicyReference: "hotel-disposable-fixture:v1"}, EffectiveAt: time.Now().UTC().Add(-time.Minute), Reason: "Explicit reviewed reservation acceptance policy"}
	op := in
	op.ApprovalID = ids.Nil
	in.ApprovalID = c.approval("COMMERCIAL_RESERVATION_POLICY_CHANGE", "reservations:approve", "", nil, "", map[string]any{"command": op})
	return commercialData[businesshttp.ReservationPolicyView](c.t, c.must(c.owner, "POST", "/reservation-policies", in, 201))
}

func reservationCommandFixture(c *commercialHarness, guarantee bool) reservations.Create {
	q := c.quote()
	in := reservations.Create{PropertyID: c.property.ID, Source: "DIRECT", SourceReference: "direct-booker:fixture", State: "HOLD", PaymentResponsibility: "PLATFORM_COLLECT", Reason: "Accept quoted physical inventory atomically", Rooms: []reservations.RoomCommand{{ProductID: c.product.ID, ProductVersion: c.product.Version, PoolVersion: c.pool.Version, QuoteID: q.QuoteID, DateFrom: q.DateFrom, DateTo: q.DateTo, Quantity: 1}}, Guests: []reservations.GuestCommand{{SourceKind: "DIRECT", SourceReference: "business-guest:fixture", IsPrimary: true}}}
	if guarantee {
		in.PaymentResponsibility = "PAY_AT_PROPERTY"
		op := in
		in.GuaranteeApprovalID = c.approval("COMMERCIAL_RESERVATION_GUARANTEE", "reservations:approve", "", &q.AmountMinor, q.Currency, map[string]any{"command": op})
	}
	return in
}

func TestBusinessReservationConcurrentAcceptanceCannotDoubleBook(t *testing.T) {
	c := newCommercialHTTP(t)
	reservationPolicyFixture(c, false)
	in := reservationCommandFixture(c, false)
	var wg sync.WaitGroup
	statuses := make(chan int, 2)
	for range 2 {
		wg.Go(func() { code, _ := c.call(c.owner, "POST", "/reservations", in, nil); statuses <- code })
	}
	wg.Wait()
	close(statuses)
	success, conflict := 0, 0
	for code := range statuses {
		switch code {
		case 201:
			success++
		case 409:
			conflict++
		default:
			t.Fatalf("unexpected status %d", code)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("accepted=%d conflicts=%d", success, conflict)
	}
	var roots, rooms, prices int
	if e := c.db.Pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM reservations),(SELECT count(*) FROM reservation_rooms),(SELECT count(*) FROM reservation_price_snapshots)`).Scan(&roots, &rooms, &prices); e != nil {
		t.Fatal(e)
	}
	if roots != 1 || rooms != 1 || prices != 1 {
		t.Fatalf("failed command leaked rows %d %d %d", roots, rooms, prices)
	}
}
