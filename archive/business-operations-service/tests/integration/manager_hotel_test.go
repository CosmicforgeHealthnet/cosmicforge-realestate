package integration

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/approvals"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/hospitality"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestBusinessDelegatedHotelOperations covers the Business side of PM-09
// (S13-02): a manager under a live hospitality delegation records
// housekeeping state (declaring a room ready needs the step-up PM enforced),
// assigns the inspected room to a confirmed reservation, opens and resolves a
// guest request for the in-house stay, recommends a folio charge without
// touching the ledger, and validates the night audit — all through the Business
// PMS rules. Refused: a room outside the property, unblocking a room (stays
// with the organisation), a stale room version, a closed-day close without
// the organisation's approval, and anything after the delegation ends.
func TestBusinessDelegatedHotelOperations(t *testing.T) {
	c := newCommercialHTTPForArrival(t, 0)
	c.approver = c.user()
	c.secure(c.approver)
	c.join(c.approver, c.owner, []string{"approvals:decide", "reservations:approve", "pms:approve", "folios:approve", "pricing:approve"})
	second := pmsTwoRoomStock(c)
	mgr := ids.New()
	ends := time.Now().UTC().Add(72 * time.Hour)
	a := opsRec(c, c.owner, "POST", "/manager-assignments", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, Kind: "PROPERTY_MANAGER", Title: "Managed hotel operations",
		CounterpartyReference: businesshttp.PartnerReference(platform.PropertyManagerService, mgr), EndsAt: &ends,
		Attributes: map[string]any{"capabilities": []string{"pms:read", "pms:write", "housekeeping:write", "inbox:reply"}, "mandate_reference": "pm-agreement-hotel"}, Reason: "Appoint the hotel manager"}, 201)
	approval := c.approval(approvals.ActionExternalManagerAccess, "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": a.ID, "action": "ACTIVATE", "version": a.Version})
	a = opsMove(c, c.owner, "/manager-assignments", a, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: []ids.ID{ids.New()}}, 200)
	token, err := c.supplySigner(platform.PropertyManagerService).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
	if err != nil {
		t.Fatal(err)
	}
	auth := map[string]string{"Authorization": "Bearer " + token}
	capability := map[string]string{"HOTEL_ROOM_ASSIGN": "pms:write", "HOTEL_ROOM_STATUS": "housekeeping:write", "HOTEL_GUEST_REQUEST": "inbox:reply", "HOTEL_FOLIO_RECOMMEND": "pms:read", "HOTEL_NIGHT_AUDIT_ACTION": "pms:write"}
	send := func(action string, payload map[string]any, stepUp bool, approval *ids.ID) (int, []byte) {
		body := map[string]any{"command_id": ids.New(), "account_id": mgr, "assignment_id": a.ID, "property_id": c.property.ID, "action": action, "capability": capability[action],
			"payload": payload, "digest": commandDigest(action, a.ID, payload), "performed_by": ids.New()}
		if stepUp {
			body["step_up"] = true
		}
		if approval != nil {
			body["approval_request_id"] = *approval
		}
		return c.rootCall("/internal/v1/business-supply/delegated-commands", body, auth)
	}
	commit := func(action string, payload map[string]any, stepUp bool) json.RawMessage {
		t.Helper()
		st, raw := send(action, payload, stepUp, nil)
		rc := commercialData[businesshttp.ManagerCommandReceipt](t, raw)
		if st != 201 || rc.State != "COMMITTED" {
			t.Fatalf("%s: %d %s", action, st, raw)
		}
		return rc.Result
	}
	refuse := func(action string, payload map[string]any, stepUp bool, status int, code string) {
		t.Helper()
		if st, raw := send(action, payload, stepUp, nil); st != status || code != "" && commercialErrorCode(raw) != code {
			t.Fatalf("%s should be refused %d %s: %d %s", action, status, code, st, raw)
		}
	}
	room := func(id ids.ID) hospitality.RoomStatus {
		return commercialData[hospitality.RoomStatus](t, c.must(c.owner, "GET", "/room-status/"+id.String(), nil, 200))
	}
	status := func(id ids.ID, to string, version int64) map[string]any {
		return map[string]any{"room_id": id.String(), "status": to, "expected_version": version, "evidence_reference": "turnover-checklist-" + to, "reason": "Housekeeping turnover by the managing firm"}
	}

	// Housekeeping: dirty → clean → inspected; ready states need step-up.
	commit("HOTEL_ROOM_STATUS", status(c.unit.ID, "VACANT_DIRTY", 0), false)
	refuse("HOTEL_ROOM_STATUS", status(c.unit.ID, "VACANT_CLEAN", 1), false, 403, "")
	commit("HOTEL_ROOM_STATUS", status(c.unit.ID, "VACANT_CLEAN", 1), true)
	refuse("HOTEL_ROOM_STATUS", status(c.unit.ID, "INSPECTED", 1), true, 409, "ROOM_STATUS_TRANSITION") // stale version
	commit("HOTEL_ROOM_STATUS", status(c.unit.ID, "INSPECTED", 2), true)
	if r := room(c.unit.ID); r.State != "INSPECTED" || r.Version != 3 {
		t.Fatalf("room after turnover %+v", r)
	}
	// A room outside the delegated property is not the manager's.
	refuse("HOTEL_ROOM_STATUS", status(ids.New(), "VACANT_DIRTY", 0), false, 403, "")

	// Room assignment for a confirmed reservation.
	v, g := pmsConfirmed(c)
	inspected := room(c.unit.ID)
	var assigned hospitality.Assignment
	_ = json.Unmarshal(commit("HOTEL_ROOM_ASSIGN", map[string]any{"reservation_id": v.Reservation.ID.String(), "reservation_room_id": v.Rooms[0].ID.String(), "room_id": c.unit.ID.String(),
		"reservation_version": v.Reservation.Version, "room_status_version": inspected.Version, "slot": 1, "reason": "Assign the inspected room for arrival"}, false), &assigned)
	if assigned.State != "ASSIGNED" || assigned.RoomID != c.unit.ID {
		t.Fatalf("assignment %+v", assigned)
	}

	// Staff check the guest in (identity stays with the front desk).
	in := businesshttp.PMSCheckInCommand{AssignmentID: assigned.ID, AssignmentVersion: assigned.Version, ReservationVersion: v.Reservation.Version, RoomStatusVersion: inspected.Version, GuestID: g.Guest.ID, RegistrationReference: "actual-front-desk-registration-reference", Reason: "Check in the registered guest after inspecting the backed physical room"}
	if arrival, e := hospitality.LocalInstant(assigned.DateFrom, v.Reservation.PolicySnapshot.CheckInLocal, v.Reservation.PolicySnapshot.AcceptanceTimezone); e != nil {
		t.Fatal(e)
	} else if time.Now().Before(arrival) {
		op := in
		in.ApprovalID = c.approval("COMMERCIAL_PMS_EARLY_CHECK_IN", "pms:approve", "", nil, "", map[string]any{"command": op})
	}
	checked := commercialData[struct {
		StayID  ids.ID `json:"stay_id"`
		FolioID ids.ID `json:"folio_id"`
	}](t, c.must(c.owner, "POST", "/reservations/"+v.Reservation.ID.String()+"/check-in", in, 201))

	// Guest request for the in-house stay, opened and resolved by the manager.
	var request businesshttp.PMSGuestRequest
	_ = json.Unmarshal(commit("HOTEL_GUEST_REQUEST", map[string]any{"reservation_id": v.Reservation.ID.String(), "kind": "HOUSEKEEPING", "request": "Extra towels requested at the front desk"}, false), &request)
	if request.State != "OPEN" || request.StayID != checked.StayID {
		t.Fatalf("guest request %+v", request)
	}
	commit("HOTEL_GUEST_REQUEST", map[string]any{"reservation_id": v.Reservation.ID.String(), "guest_request_id": request.ID.String(), "version": 1, "state": "RESOLVED", "request": "Towels delivered by housekeeping"}, false)
	refuse("HOTEL_GUEST_REQUEST", map[string]any{"reservation_id": ids.New().String(), "request": "Not a stay of this property"}, false, 409, "GUEST_REQUEST_STAY_INACTIVE")

	// Folio: a recommendation for the organisation, never a posting.
	items := pmCount(c, `SELECT count(*) FROM folio_items WHERE folio_id=$1`, checked.FolioID)
	var rec businesshttp.ManagerApprovalRequest
	_ = json.Unmarshal(commit("HOTEL_FOLIO_RECOMMEND", map[string]any{"folio_id": checked.FolioID.String(), "recommendation": "Waive the late checkout fee: lift outage delayed departure", "kind": "ADJUSTMENT", "amount_minor": 5000}, false), &rec)
	if rec.State != "PENDING" || rec.AmountMinor == nil || *rec.AmountMinor != 5000 || pmCount(c, `SELECT count(*) FROM folio_items WHERE folio_id=$1`, checked.FolioID) != items {
		t.Fatalf("recommendation changed the ledger or was not recorded %+v", rec)
	}

	// A maintenance block may be raised, but lifting it stays with the organisation.
	commit("HOTEL_ROOM_STATUS", status(second.ID, "VACANT_DIRTY", 0), false)
	commit("HOTEL_ROOM_STATUS", status(second.ID, "OUT_OF_ORDER", 1), false)
	refuse("HOTEL_ROOM_STATUS", status(second.ID, "VACANT_DIRTY", 2), false, 403, "")

	// Night audit: the manager validates; closing needs the organisation's approval.
	c.must(c.owner, "POST", "/night-audit/validate", businesshttp.PMSAuditCommand{PropertyID: c.property.ID, Reason: "Open the business day"}, 201)
	var day string
	if err = c.db.Pool.QueryRow(t.Context(), `SELECT day::text FROM hospitality_business_days WHERE property_id=$1 AND state='OPEN'`, c.property.ID).Scan(&day); err != nil {
		t.Fatal(err)
	}
	refuse("HOTEL_NIGHT_AUDIT_ACTION", map[string]any{"business_date": "2000-01-01", "step": "VALIDATE"}, true, 409, "BUSINESS_DAY_MISMATCH")
	refuse("HOTEL_NIGHT_AUDIT_ACTION", map[string]any{"business_date": day, "step": "VALIDATE"}, false, 403, "")
	var audit businesshttp.PMSAuditResult
	_ = json.Unmarshal(commit("HOTEL_NIGHT_AUDIT_ACTION", map[string]any{"business_date": day, "step": "VALIDATE", "reason": "Manager night audit"}, true), &audit)
	if audit.SnapshotDigest == "" || pmCount(c, `SELECT count(*) FROM night_audits WHERE id=$1`, audit.ID) != 1 {
		t.Fatalf("audit %+v", audit)
	}
	refuse("HOTEL_NIGHT_AUDIT_ACTION", map[string]any{"business_date": day, "step": "CLOSE", "audit_id": audit.ID.String(), "snapshot_digest": audit.SnapshotDigest}, true, 409, "APPROVAL_REQUIRED")
	if pmCount(c, `SELECT count(*) FROM business_day_closes WHERE property_id=$1`, c.property.ID) != 0 {
		t.Fatal("a day closed without the organisation")
	}

	// Short-let on the Business PMS: turnover becomes a housekeeping task;
	// arrivals stay with the front desk.
	capability["SHORTLET_TURNOVER"], capability["SHORTLET_CHECK_IN"] = "housekeeping:write", "pms:write"
	commit("SHORTLET_TURNOVER", map[string]any{"booking_id": ids.New().String(), "room_id": second.ID.String(), "title": "Turnover after departure"}, false)
	if pmCount(c, `SELECT count(*) FROM housekeeping_tasks WHERE subject_id=$1 AND kind='TURNOVER' AND state='PLANNED'`, second.ID) != 1 {
		t.Fatal("turnover task")
	}
	refuse("SHORTLET_CHECK_IN", map[string]any{"booking_id": ids.New().String()}, false, 422, "ACTION_RESERVED_TO_ORGANISATION")

	// Source KPIs for the manager's own delegation (S13-03).
	kst, raw := c.rootGet("/internal/v1/business-supply/manager-kpis/"+a.ID.String()+"?account_id="+mgr.String(), auth)
	kpi := commercialData[map[string]any](t, raw)
	if _, ok := kpi["occupancy_bps"]; kst != 200 || !ok || kpi["definitions_version"] != businesshttp.KPIDefinitionsVersion || kpi["read_at"] == nil {
		t.Fatalf("manager KPIs %d %s", kst, raw)
	}
	if kst, _ = c.rootGet("/internal/v1/business-supply/manager-kpis/"+a.ID.String()+"?account_id="+ids.New().String(), auth); kst != 404 {
		t.Fatalf("another manager read the KPIs: %d", kst)
	}

	// Hotel records read live for the delegated property (no PM copy).
	records := func(kind string) (int, []any) {
		st, raw := c.rootGet("/internal/v1/business-supply/manager-records/"+a.ID.String()+"?kind="+kind+"&account_id="+mgr.String(), auth)
		items, _ := commercialData[map[string]any](t, raw)["items"].([]any)
		return st, items
	}
	for kind, want := range map[string]int{"reservations": 1, "guest-requests": 1, "housekeeping": 1} {
		if st, items := records(kind); st != 200 || len(items) < want {
			t.Fatalf("%s %d %v", kind, st, items)
		}
	}
	if st, _ := records("night-audits"); st != 200 {
		t.Fatalf("night audits %d", st)
	}

	// The delegation ends: nothing more.
	current := commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/manager-assignments/"+a.ID.String(), nil, 200)).Record
	c.must(c.owner, "POST", "/manager-assignments/"+a.ID.String()+"/revoke", businesshttp.OpsRecordTransition{Version: current.Version, Reason: "Mandate ended"}, 200)
	refuse("HOTEL_GUEST_REQUEST", map[string]any{"reservation_id": v.Reservation.ID.String(), "request": "After the mandate ended"}, false, 403, "")
}
