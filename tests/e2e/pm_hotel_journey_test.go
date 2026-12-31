package e2e

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestPMJ14BusinessHotelOperationsRealProcess certifies J14 with real
// processes (gateway, Business, Marketplace, Payment with the provider
// double, Property Manager, Verification, Media, Notification, one JetStream
// broker). A hotel organisation delegates hospitality operations to a
// manager; a Marketplace guest books and pays (Business confirms after its
// Payment readback). Through PM's typed commands, checked again by the
// Business PMS: the manager prepares the room (declaring it ready needs the
// manager's step-up), assigns it to the reservation, handles the in-house
// guest's request, recommends a folio adjustment that the organisation
// decides (the ledger is never touched), turns the room over after
// departure and validates the night audit; closing the day needs the
// organisation's approval. The manager's hospitality report carries the
// source's Annex H KPIs, labelled. Refused at the source: a room outside the
// property, lifting a maintenance block, and everything once the delegation
// is revoked.
func TestPMJ14BusinessHotelOperationsRealProcess(t *testing.T) {
	exerciseHotel(t, false)
}
func TestPropertyManagerHotelBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "hotel-browser.mjs" {
		t.Skip("different browser scenario")
	}
	exerciseHotel(t, true)
}

func exerciseHotel(t *testing.T, browser bool) {
	p := startCrossPlatform(t)
	b := onboardBusiness(t, p)
	b.supplyBusiness()
	title := b.distribute()
	q := strings.Fields(title)[2]
	eventually(t, 60*time.Second, "published listing discoverable on Marketplace", func() bool {
		r := send(t, "GET", p.gateway+"/api/v1/marketplace/listings?q="+q, "", "", nil, "")
		return r.status == 200 && strings.Contains(string(r.body), title)
	})
	customer, checkout := bookPaidStay(t, p, b, "guest@hotel.cross")
	if checkout.BusinessReservationID == nil {
		t.Fatal("no Business reservation")
	}
	rid := checkout.BusinessReservationID.String()

	// The organisation delegates hospitality operations to the manager.
	const managerEmail = "ife@hotel.cross"
	manager, managerID := p.domainUser(platform.DomainPropertyManager, managerEmail)
	evidence := []ids.ID{p.upload(b.owner.access, "DOCUMENT", "hotel-mandate.pdf", "application/pdf", pdf("hotel operations agreement"), map[string]any{"document_type": "MANAGEMENT_AGREEMENT"})}
	ends := time.Now().UTC().Add(30 * 24 * time.Hour)
	as := b.opsCreate(b.owner, "/manager-assignments", map[string]any{"scope_id": b.property, "kind": "PROPERTY_MANAGER", "title": "Lekki Suites hotel operations",
		"counterparty_reference": "property-manager-service:account:" + managerID.String(), "ends_at": ends,
		"attributes": map[string]any{"capabilities": []string{"pms:read", "pms:write", "housekeeping:write", "inbox:reply"}, "mandate_reference": "hotel-ops-1"}})
	approval := b.approval("EXTERNAL_MANAGER_ACCESS", "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": as.ID, "action": "ACTIVATE", "version": as.Version}, "PROPERTY", b.property)
	as = b.opsMove(b.owner, "/manager-assignments", as, map[string]any{"action": "ACTIVATE", "approval_id": approval, "evidence_refs": evidence})
	var mandate ids.ID
	eventually(t, 60*time.Second, "hotel mandate projected by the Property Manager Service", func() bool {
		var list struct {
			Items []struct {
				ID ids.ID `json:"id"`
			} `json:"items"`
		}
		p.as(manager, "GET", "/api/v1/property-manager/mandates", nil).data(t, &list)
		if len(list.Items) == 1 {
			mandate = list.Items[0].ID
		}
		return !mandate.IsZero()
	})
	mustStatus(t, p.as(manager, "POST", "/api/v1/property-manager/mandates/"+mandate.String()+"/accept", map[string]any{}), 200)

	type receipt struct {
		ID         ids.ID         `json:"id"`
		State      string         `json:"state"`
		ReasonCode string         `json:"reason_code"`
		Result     map[string]any `json:"result"`
	}
	command := func(action string, payload map[string]any, approvalID string) (int, receipt) {
		t.Helper()
		body := map[string]any{"mandate_source": "BUSINESS", "mandate_id": mandate, "action": action, "payload": payload}
		if approvalID != "" {
			body["approval_request_id"] = approvalID
		}
		r := p.as(manager, "POST", "/api/v1/property-manager/delegated-commands", body)
		var rc receipt
		if r.status == 201 || r.status == 200 {
			r.data(t, &rc)
		}
		return r.status, rc
	}
	committed := func(action string, payload map[string]any) map[string]any {
		t.Helper()
		st, rc := command(action, payload, "")
		if st != 201 || rc.State != "COMMITTED" {
			t.Fatalf("%s not committed by Business: %d %+v", action, st, rc)
		}
		return rc.Result
	}
	refused := func(action string, payload map[string]any) receipt {
		t.Helper()
		st, rc := command(action, payload, "")
		if st == 201 && rc.State == "COMMITTED" {
			t.Fatalf("%s should have been refused: %+v", action, rc)
		}
		return rc
	}
	roomStatus := func(room ids.ID, state string, version int64) map[string]any {
		return map[string]any{"room_id": room.String(), "status": state, "expected_version": version, "evidence_reference": "turnover-checklist-" + strings.ToLower(state), "reason": "Housekeeping by the managing firm"}
	}
	stepUp := func() {
		p.platformEnv.managerStepUp(t, managedListing{mgrTok: manager, mgrEmail: managerEmail})
	}

	// Housekeeping: a ready room needs the manager's step-up.
	committed("HOTEL_ROOM_STATUS", roomStatus(b.unit, "VACANT_DIRTY", 0))
	if st, _ := command("HOTEL_ROOM_STATUS", roomStatus(b.unit, "VACANT_CLEAN", 1), ""); st != 403 {
		t.Fatalf("declaring a room ready without step-up: %d", st)
	}
	stepUp()
	committed("HOTEL_ROOM_STATUS", roomStatus(b.unit, "VACANT_CLEAN", 1))
	inspected := committed("HOTEL_ROOM_STATUS", roomStatus(b.unit, "INSPECTED", 2))
	if rc := refused("HOTEL_ROOM_STATUS", roomStatus(ids.New(), "VACANT_DIRTY", 0)); rc.State != "DENIED" {
		t.Fatalf("a room outside the delegated property: %+v", rc)
	}

	// Room assignment for the paid Marketplace reservation.
	type resDetail struct {
		Reservation struct {
			Version int64 `json:"version"`
		} `json:"reservation"`
		Rooms []struct {
			ID ids.ID `json:"id"`
		} `json:"rooms"`
	}
	reservation := func() resDetail { return dataOf[resDetail](t, b.must(b.owner, "GET", "/reservations/"+rid, nil, 200)) }
	v := reservation()
	assignment := map[string]any{"reservation_id": rid, "reservation_room_id": v.Rooms[0].ID.String(), "room_id": b.unit.String(),
		"reservation_version": v.Reservation.Version, "room_status_version": inspected["version"], "slot": 1, "reason": "Assign the inspected suite for arrival"}
	var resolveOffline func()
	if consolidatePropertyOperations() {
		resolveOffline = b.rehearseHotelOfflineAssignment(t, *checkout.BusinessReservationID, assignment)
		b.configureManualRoomAccess()
	}
	assigned := committed("HOTEL_ROOM_ASSIGN", assignment)
	if assigned["state"] != "ASSIGNED" {
		t.Fatalf("assignment %v", assigned)
	}
	if resolveOffline != nil {
		resolveOffline()
	}

	// The front desk registers and checks the guest in (identity stays with
	// the organisation).
	var g struct {
		Guest struct {
			ID      ids.ID `json:"id"`
			Version int64  `json:"version"`
		} `json:"guest"`
	}
	b.must(b.owner, "POST", "/guests", map[string]any{"property_id": b.property, "profile": map[string]any{"display_name": "Hotel Guest", "language": "en"}, "source_kind": "DIRECT",
		"registration_reference": "front-desk-registration:" + ids.New().String(), "reason": "Record the arriving guest's registration"}, 201).data(t, &g)
	var customerAccount struct {
		ID ids.ID `json:"id"`
	}
	mustStatus(t, p.as(customer, "GET", "/api/v1/marketplace/me", nil), 200).data(t, &customerAccount)
	sourceRef := "marketplace-customer:" + customerAccount.ID.String()
	projection := dataOf[struct {
		ID ids.ID `json:"id"`
	}](t, b.must(b.owner, "GET", "/guest-source-projections?property_id="+b.property.String()+"&source_kind=MARKETPLACE&source_reference="+sourceRef, nil, 200))
	link := map[string]any{"guest_version": g.Guest.Version, "source_kind": "MARKETPLACE", "source_reference": sourceRef, "projection_id": projection.ID, "evidence_reference": "front-desk-id-check:" + ids.New().String(), "reason": "Link the arriving guest to the Marketplace booking identity"}
	link["approval_id"] = b.approval("COMMERCIAL_GUEST_IDENTITY_LINK", "guest_privacy:write", "", nil, "", map[string]any{"guest_id": g.Guest.ID, "property_id": b.property, "command": withoutApproval(link)}, "PROPERTY", b.property)
	b.must(b.owner, "POST", "/guests/"+g.Guest.ID.String()+"/identity-links", link, 201)
	v = reservation()
	b.must(b.owner, "POST", "/reservations/"+rid+"/guest-registrations", map[string]any{"version": v.Reservation.Version, "source_kind": "MARKETPLACE", "source_reference": sourceRef, "guest_id": g.Guest.ID,
		"registration_reference": "front-desk-registration-card-0099", "reason": "Register the arriving Marketplace guest"}, 200)
	v = reservation()
	checkIn := map[string]any{"assignment_id": assigned["id"], "assignment_version": assigned["version"], "reservation_version": v.Reservation.Version, "room_status_version": inspected["version"],
		"guest_id": g.Guest.ID, "registration_reference": "front-desk-registration-card-0099", "reason": "Check in the registered guest"}
	checkIn["approval_id"] = b.approval("COMMERCIAL_PMS_EARLY_CHECK_IN", "pms:approve", "", nil, "", map[string]any{"command": withoutApproval(checkIn)}, "PROPERTY", b.property)
	var stay struct {
		StayID  ids.ID `json:"stay_id"`
		FolioID ids.ID `json:"folio_id"`
	}
	b.must(b.owner, "POST", "/reservations/"+rid+"/check-in", checkIn, 201).data(t, &stay)
	if consolidatePropertyOperations() {
		b.observeManualRoomAccess(t, stay.StayID, "ISSUE")
	}

	// Manager projections bind active stays, open folios and requests
	// without leaking source policy snapshots, guest or payment identities.
	lookup := func(path, id string) map[string]any {
		t.Helper()
		list := dataMap(t, p.as(manager, "GET", "/api/v1/property-manager/"+path+"?mandate_id="+mandate.String()+"&mandate_source=BUSINESS&limit=25", nil), 200)
		for _, raw := range list["items"].([]any) {
			row := raw.(map[string]any)
			for _, key := range []string{"guest_id", "source_reference", "risk_status", "policy_snapshot", "corporate_contract_id", "created_by", "evidence_reference", "snapshot", "registration_reference", "guest", "payment_responsibility"} {
				if _, found := row[key]; found {
					t.Fatal("unnecessary manager disclosure", path, key)
				}
			}
			if row["id"] == id {
				return row
			}
		}
		t.Fatal("missing record", path)
		return nil
	}
	active := lookup("reservations", rid)
	if active["active_stays"].([]any)[0].(map[string]any)["stay_id"] != stay.StayID.String() || active["open_folios"].([]any)[0].(map[string]any)["id"] != stay.FolioID.String() {
		t.Fatal("incorrect room or folio")
	}
	// Folio: a recommendation the organisation decides; the ledger is untouched.
	type folioView struct {
		Items []any `json:"items"`
	}
	before := dataOf[folioView](t, b.must(b.owner, "GET", "/folios/"+stay.FolioID.String(), nil, 200))

	latest := func(action string) map[string]any {
		t.Helper()
		r := firstItem(t, p.as(manager, "GET", "/api/v1/property-manager/delegated-commands?action="+action+"&workspace=PERSONAL", nil))
		if r == nil || r["state"] != "COMMITTED" || r["property_id"] != b.property.String() {
			t.Fatal("missing hotel confirmation", action)
		}
		return r["result"].(map[string]any)
	}
	var day string
	var request, recommendation, validated map[string]any
	checkRequest := func() string {
		t.Helper()
		if browser {
			request = latest("HOTEL_GUEST_REQUEST")
		}
		if request["state"] != "OPEN" || request["stay_id"] != stay.StayID.String() {
			t.Fatalf("guest request %v", request)
		}
		current := lookup("guest-requests", request["id"].(string))
		if current["reservation_id"] != rid || current["request"] != "Extra pillows requested by the guest" {
			t.Fatal("missing guest request context")
		}

		return ""
	}
	departure := func() string {
		t.Helper()
		if browser {
			recommendation = latest("HOTEL_FOLIO_RECOMMEND")
		}
		if resolved := lookup("guest-requests", request["id"].(string)); resolved["state"] != "RESOLVED" {
			t.Fatal("guest request not resolved")
		}
		if recommendation["state"] != "PENDING" {
			t.Fatalf("recommendation %v", recommendation)
		}
		b.must(b.owner, "POST", "/manager-approval-requests/"+recommendation["id"].(string)+"/decision", map[string]any{"decision": "APPROVE", "version": recommendation["version"]}, 200)
		if after := dataOf[folioView](t, b.must(b.owner, "GET", "/folios/"+stay.FolioID.String(), nil, 200)); len(after.Items) != len(before.Items) {
			t.Fatalf("a manager recommendation posted to the folio: %d -> %d", len(before.Items), len(after.Items))
		}

		// Departure by the front desk, then turnover by the manager.
		var detail struct {
			Stay struct {
				Version int64 `json:"version"`
			} `json:"stay"`
			Folio struct {
				Version  int64  `json:"version"`
				Currency string `json:"currency"`
			} `json:"folio"`
			BalanceMinor int64 `json:"balance_minor"`
		}
		b.must(b.owner, "GET", "/stays/"+stay.StayID.String(), nil, 200).data(t, &detail)
		v = reservation()
		out := map[string]any{"stay_id": stay.StayID, "version": detail.Stay.Version, "reservation_version": v.Reservation.Version, "folio_version": detail.Folio.Version, "reason": "Guest departed"}
		if detail.BalanceMinor != 0 {
			exposure := detail.BalanceMinor
			if exposure < 0 {
				exposure = -exposure
			}
			out["approval_id"] = b.approval("COMMERCIAL_PMS_DEPARTURE_DEBT", "pms:approve", "", &exposure, detail.Folio.Currency, map[string]any{"stay_id": stay.StayID, "command": withoutApproval(out)}, "PROPERTY", b.property)
		}
		b.must(b.owner, "POST", "/reservations/"+rid+"/check-out", out, 200)
		if consolidatePropertyOperations() {
			b.observeManualRoomAccess(t, stay.StayID, "REVOKE")
		}
		room := dataOf[struct {
			State   string `json:"state"`
			Version int64  `json:"version"`
		}](t, b.must(b.owner, "GET", "/room-status/"+b.unit.String(), nil, 200))
		if room.State != "VACANT_DIRTY" {
			t.Fatalf("after departure the room is %s", room.State)
		}
		if ended := lookup("reservations", rid); len(ended["active_stays"].([]any)) != 0 || len(ended["open_folios"].([]any)) != 0 {
			t.Fatal("departed stay still actionable")
		}
		// (the manager's step-up from earlier is still within its window)
		committed("HOTEL_ROOM_STATUS", roomStatus(b.unit, "VACANT_CLEAN", room.Version))
		// A maintenance block can be raised; lifting it stays with the organisation.
		committed("HOTEL_ROOM_STATUS", roomStatus(b.unit, "OUT_OF_ORDER", room.Version+1))
		if rc := refused("HOTEL_ROOM_STATUS", roomStatus(b.unit, "VACANT_DIRTY", room.Version+2)); rc.State != "DENIED" {
			t.Fatalf("lifting a maintenance block: %+v", rc)
		}

		// Night audit: the manager validates; closing needs the organisation.
		audit := dataOf[struct {
			Snapshot struct {
				Day struct {
					Day string `json:"day"`
				} `json:"day"`
			} `json:"snapshot"`
		}](t, b.must(b.owner, "POST", "/night-audit/validate", map[string]any{"property_id": b.property, "reason": "Front desk audit"}, 201))
		day = audit.Snapshot.Day.Day

		return day
	}
	if browser {
		runWithCounterparties(t, p.platformEnv, managerEmail, freeAddr(t), "hotel-browser.mjs", []counterparty{{"request", checkRequest}, {"checkout", departure}}, "PM_TEST_PROPERTY="+b.property.String())
		validated = latest("HOTEL_NIGHT_AUDIT_ACTION")
	} else {
		request = committed("HOTEL_GUEST_REQUEST", map[string]any{"reservation_id": rid, "kind": "HOUSEKEEPING", "request": "Extra pillows requested by the guest"})

		checkRequest()
		current := lookup("guest-requests", request["id"].(string))
		committed("HOTEL_GUEST_REQUEST", map[string]any{"reservation_id": current["reservation_id"], "guest_request_id": current["id"], "version": current["version"], "state": "RESOLVED", "request": "Pillows delivered by housekeeping"})

		recommendation = committed("HOTEL_FOLIO_RECOMMEND", map[string]any{"folio_id": stay.FolioID.String(), "recommendation": "Waive minibar charge: fridge was faulty on arrival", "kind": "ADJUSTMENT", "amount_minor": 2000})

		departure()
		validated = committed("HOTEL_NIGHT_AUDIT_ACTION", map[string]any{"business_date": day, "step": "VALIDATE", "reason": "Manager night audit"})

	}
	night := lookup("night-audits", validated["id"].(string))
	if night["business_date"] != day || night["snapshot_digest"] != validated["snapshot_digest"] || (night["state"] == "EXCEPTIONS" && night["can_request_close"] != false) {
		t.Fatal("incorrect audit snapshot")
	}
	if validated["snapshot_digest"] == nil {
		t.Fatalf("night audit %v", validated)
	}
	if rc := refused("HOTEL_NIGHT_AUDIT_ACTION", map[string]any{"business_date": day, "step": "CLOSE", "audit_id": validated["id"], "snapshot_digest": validated["snapshot_digest"]}); rc.ReasonCode != "APPROVAL_REQUIRED" {
		t.Fatalf("closing the day without the organisation: %+v", rc)
	}

	// The manager's hospitality report carries the source's KPIs, labelled.
	var report struct {
		ID      ids.ID `json:"id"`
		Version int64  `json:"version"`
		Content struct {
			SourceKPIs struct {
				Status  string                    `json:"status"`
				Metrics map[string]map[string]any `json:"metrics"`
			} `json:"source_kpis"`
		} `json:"content"`
	}
	mustStatus(t, p.as(manager, "POST", "/api/v1/property-manager/reports", map[string]any{"mandate_source": "BUSINESS", "mandate_id": mandate, "kind": "HOSPITALITY",
		"window_start": time.Now().UTC().Add(-24 * time.Hour), "window_end": time.Now().UTC().Add(48 * time.Hour), "currency": "NGN"}), 201).data(t, &report)
	kpis := report.Content.SourceKPIs
	if kpis.Status != "READ" || kpis.Metrics["occupancy_bps"]["status"] != "SOURCE_VERIFIED" || kpis.Metrics["sold_room_nights"]["status"] != "SOURCE_VERIFIED" {
		t.Fatalf("source KPIs %+v", kpis)
	}
	mustStatus(t, p.as(manager, "POST", "/api/v1/property-manager/reports/"+report.ID.String()+"/submit", map[string]any{"version": report.Version}), 200)

	// The organisation revokes the delegation: the next command is refused.
	cur := b.opsGet("/manager-assignments/" + as.ID.String())
	b.must(b.owner, "POST", "/manager-assignments/"+as.ID.String()+"/revoke", map[string]any{"version": cur.Version, "reason": "Hotel operations contract ended"}, 200)
	if st, rc := command("HOTEL_GUEST_REQUEST", map[string]any{"reservation_id": rid, "request": "After the contract ended"}, ""); st == 201 && rc.State == "COMMITTED" {
		t.Fatalf("a revoked delegation acted: %+v", rc)
	}
}
