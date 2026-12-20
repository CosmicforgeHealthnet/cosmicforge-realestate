package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/hospitality"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/reservations"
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
