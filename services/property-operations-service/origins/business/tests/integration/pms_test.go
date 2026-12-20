package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/hospitality"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/inventory"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/reservations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
	"time"
)

func pmsReady(c *commercialHarness) hospitality.RoomStatus {
	c.t.Helper()
	cmd := businesshttp.PMSRoomStatusCommand{PropertyID: c.property.ID, RoomID: c.unit.ID, State: "VACANT_DIRTY", EvidenceReference: "disposable-front-desk-inspection-reference", Reason: "Record the actual physical room readiness observation"}
	path := "/room-status/" + c.unit.ID.String()
	c.must(c.owner, "PUT", path, cmd, 200)
	cmd.ExpectedVersion = 1
	cmd.State = "VACANT_CLEAN"
	c.must(c.owner, "PUT", path, cmd, 200)
	cmd.ExpectedVersion = 2
	cmd.State = "INSPECTED"
	return commercialData[hospitality.RoomStatus](c.t, c.must(c.owner, "PUT", path, cmd, 200))
}

func pmsConfirmed(c *commercialHarness) (reservations.Detail, crmRegisteredGuest) {
	c.t.Helper()
	reservationPolicyFixture(c, false)
	g := crmGuestFixture(c)
	in := reservationCommandFixture(c, false)
	in.PaymentResponsibility = "PAY_AT_PROPERTY"
	in.Guests = []reservations.GuestCommand{{GuestID: &g.Guest.ID, SourceKind: "DIRECT", SourceReference: g.SourceReference, IsPrimary: true}}
	q := c.quote()
	in.Rooms[0].QuoteID = q.QuoteID
	op := in
	in.GuaranteeApprovalID = c.approval("COMMERCIAL_RESERVATION_GUARANTEE", "reservations:approve", "", &q.AmountMinor, q.Currency, map[string]any{"command": op})
	created := commercialData[reservations.Detail](c.t, c.must(c.owner, "POST", "/reservations", in, 201))
	v := commercialData[reservations.Detail](c.t, c.must(c.owner, "POST", "/reservations/"+created.Reservation.ID.String()+"/confirm", reservations.Command{Version: created.Reservation.Version, Reason: "Confirm the real accepted inventory under its reviewed financial guarantee"}, 200))
	return v, g
}

func pmsAssign(c *commercialHarness, v reservations.Detail, status hospitality.RoomStatus) hospitality.Assignment {
	c.t.Helper()
	in := businesshttp.PMSAssignmentCommand{ReservationID: v.Reservation.ID, ReservationVersion: v.Reservation.Version, ReservationRoomID: v.Rooms[0].ID, RoomID: c.unit.ID, RoomStatusVersion: status.Version, Slot: 1, Reason: "Assign the inspected canonical physical room to its backed quantity slot"}
	return commercialData[hospitality.Assignment](c.t, c.must(c.owner, "POST", "/room-assignments", in, 201))
}

func TestBusinessPMSConcurrentPhysicalAssignmentAndHazardHold(t *testing.T) {
	c := newCommercialHTTP(t)
	v, _ := pmsConfirmed(c)
	status := pmsReady(c)
	in := businesshttp.PMSAssignmentCommand{ReservationID: v.Reservation.ID, ReservationVersion: v.Reservation.Version, ReservationRoomID: v.Rooms[0].ID, RoomID: c.unit.ID, RoomStatusVersion: status.Version, Slot: 1, Reason: "Concurrent assignment must not duplicate canonical physical room occupancy"}
	statuses := make(chan int, 2)
	for range 2 {
		go func() { code, _ := c.call(c.owner, "POST", "/room-assignments", in, nil); statuses <- code }()
	}
	a, b := <-statuses, <-statuses
	if !(a == 201 && b == 409 || b == 201 && a == 409) {
		t.Fatalf("assignment race %d/%d", a, b)
	}
	var assigned ids.ID
	if e := c.db.Pool.QueryRow(t.Context(), `SELECT id FROM room_assignments WHERE reservation_id=$1`, v.Reservation.ID).Scan(&assigned); e != nil {
		t.Fatal(e)
	}
	c.must(c.owner, "POST", "/reservations/"+v.Reservation.ID.String()+"/cancel", reservations.Command{Version: v.Reservation.Version, Reason: "Cannot cancel while the physical assignment is still effective"}, 409)
	c.must(c.owner, "POST", "/room-assignments/"+assigned.String()+"/release", businesshttp.PMSVersionCommand{Version: 1, Reason: "Release prearrival physical reservation before canonical cancellation"}, 200)
	hazard := businesshttp.PMSRoomStatusCommand{PropertyID: c.property.ID, RoomID: c.unit.ID, ExpectedVersion: status.Version, State: "OUT_OF_ORDER", EvidenceReference: "actual-hard-maintenance-hazard-reference", Reason: "Close physical room and conservatively close the pool to further sales"}
	c.must(c.owner, "PUT", "/room-status/"+c.unit.ID.String(), hazard, 200)
	days, e := inventory.Calendar(t.Context(), c.db.Pool, c.owner.registered.OrganisationID, c.pool.ID, c.dates, c.property.Timezone, "", time.Now(), false)
	if e != nil {
		t.Fatal(e)
	}
	for _, d := range days {
		if d.Available != 0 || d.PhysicalAvailable != 0 {
			t.Fatal("hard physical hazard remained commercially sellable")
		}
	}
	c.must(c.owner, "POST", "/room-assignments", in, 409)
	if _, e = c.db.Pool.Exec(t.Context(), `UPDATE room_status_current SET state='INSPECTED',version=version+1 WHERE room_id=$1`, c.unit.ID); e == nil {
		t.Fatal("readiness changed without immutable operational evidence")
	}
	outsider := c.user()
	c.must(outsider, "GET", "/room-status/"+c.unit.ID.String(), nil, 404)
}
