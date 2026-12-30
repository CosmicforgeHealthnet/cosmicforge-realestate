package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/approvals"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/hospitality"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/inventory"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/reservations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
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

func TestManagedHotelAvailability(t *testing.T) {
	c := newCommercialHTTP(t)
	v, _ := pmsConfirmed(c)
	mgr := ids.New()
	now := time.Now().UTC()
	ends := now.Add(72 * time.Hour)
	a := opsRec(c, c.owner, "POST", "/manager-assignments", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, Kind: "PROPERTY_MANAGER", Title: "Managed property", CounterpartyReference: businesshttp.PartnerReference(platform.PropertyManagerService, mgr), EndsAt: &ends, Attributes: map[string]any{"capabilities": []string{"pms:write", "housekeeping:write"}, "mandate_reference": "pm-hotel", "supply_limit_minor": 100000}, Reason: "Appoint the manager"}, 201)
	approval := c.approval(approvals.ActionExternalManagerAccess, "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": a.ID, "action": "ACTIVATE", "version": a.Version})
	a = opsMove(c, c.owner, "/manager-assignments", a, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: []ids.ID{ids.New()}}, 200)
	signed := func(svc platform.Service) map[string]string {
		token, e := c.supplySigner(svc).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
		if e != nil {
			t.Fatal(e)
		}
		return map[string]string{"Authorization": "Bearer " + token}
	}

	path := "/internal/v1/business-supply/manager-records/" + a.ID.String() + "?account_id=" + mgr.String() + "&kind="
	read := func(kind string) []map[string]any {
		status, raw := c.rootGet(path+kind, signed(platform.PropertyManagerService))
		if status != 200 {
			t.Fatalf("room read %d %s", status, raw)
		}
		return commercialData[struct{ Items []map[string]any }](t, raw).Items
	}
	options := "assignment-options&reservation_id=" + v.Reservation.ID.String()
	if len(read(options)) != 0 {
		t.Fatal("uninspected room")
	}
	submit := func(action, cap string, payload map[string]any, step bool, want int) {
		t.Helper()
		got, raw := c.rootCall("/internal/v1/business-supply/delegated-commands", map[string]any{"command_id": ids.New(), "account_id": mgr, "assignment_id": a.ID, "property_id": c.property.ID, "performed_by": mgr, "step_up": step, "capability": cap, "action": action, "payload": payload, "digest": commandDigest(action, a.ID, payload)}, signed(platform.PropertyManagerService))
		if got != want {
			t.Fatalf("%s expected %d got %d %s", action, want, got, raw)
		}
	}
	status := func(state string, v int64, step bool, want int) {
		t.Helper()
		submit("HOTEL_ROOM_STATUS", "housekeeping:write", map[string]any{"room_id": c.unit.ID.String(), "expected_version": v, "status": state, "reason": "Physical room inspection complete"}, step, want)
	}
	status("VACANT_DIRTY", 0, false, 201)
	status("VACANT_CLEAN", 1, false, 403)
	status("VACANT_CLEAN", 1, true, 201)
	status("INSPECTED", 2, true, 201)

	rooms := read("physical-rooms")
	if len(rooms) == 0 {
		t.Fatal("missing room")
	}
	choice := read(options)
	if len(choice) != 1 || choice[0]["room_id"] != c.unit.ID.String() || choice[0]["reservation_room_id"] != v.Rooms[0].ID.String() || choice[0]["room_status_version"] != float64(3) || choice[0]["guest_id"] != nil {
		t.Fatalf("room choices %+v", choice)
	}
	if len(read("assignment-options&reservation_id="+ids.New().String())) != 0 {
		t.Fatal("mismatched reservation")
	}
	payload := map[string]any{"reservation_id": v.Reservation.ID.String(), "reservation_version": v.Reservation.Version, "reservation_room_id": v.Rooms[0].ID.String(), "room_id": c.unit.ID.String(), "room_status_version": 2, "slot": 1, "reason": "Confirmed room assignment"}
	submit("HOTEL_ROOM_ASSIGN", "pms:write", payload, false, 409)
	payload["room_status_version"] = 3
	submit("HOTEL_ROOM_ASSIGN", "pms:write", payload, false, 201)
	if len(read(options)) != 0 {
		t.Fatal("already assigned room")
	}
}
