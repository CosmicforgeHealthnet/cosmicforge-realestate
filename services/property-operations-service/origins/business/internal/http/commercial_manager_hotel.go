package businesshttp

// Delegated hotel operations (PM spec §13, S13-02, J14). A manager acting
// under a live HOSPITALITY/SHORT_LET delegation assigns rooms, records
// housekeeping state, opens and resolves guest requests, recommends folio
// charges and runs night-audit steps — each through the same Business PMS
// rules staff use (reservation and room versions, physical-room eligibility,
// occupancy protection, stay state, business-day cutoff and audit digest).
// What stays with the organisation: approvals, unblocking a blocked or
// out-of-order room, posting to or settling a folio, and closing a day with
// exceptions. Closing a day needs the organisation's approval of the exact
// command.

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/hospitality"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/reservations"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// managerHotelCapabilities are the staff capabilities each hotel action may
// use once the delegated capability has been checked.
var managerHotelCapabilities = map[string][]string{
	"HOTEL_ROOM_ASSIGN":        {"pms:write"},
	"HOTEL_ROOM_STATUS":        {"room_status:write", "room_status:inspect"},
	"HOTEL_GUEST_REQUEST":      {"pms:write"},
	"HOTEL_FOLIO_RECOMMEND":    {},
	"HOTEL_NIGHT_AUDIT_ACTION": {"night_audit:write"},
}

var businessDateRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

func payloadID(p map[string]any, key string) (ids.ID, error) {
	raw, _ := p[key].(string)
	id, err := ids.ParseV7(raw)
	if err != nil {
		return id, apperrors.InvalidRequest("payload." + key + " must be a canonical id.")
	}
	return id, nil
}

func hotelInt(p map[string]any, key string) (int64, bool) {
	f, ok := p[key].(float64)
	return int64(f), ok && f == float64(int64(f))
}

func payloadText(p map[string]any, key, fallback string) string {
	if s, _ := p[key].(string); s != "" {
		return s
	}
	return fallback
}

func (h *Handler) dispatchManagerHotel(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerCommandEnvelope) (any, error) {
	if a.CreatedBy == nil {
		return nil, apperrors.Unavailable("The delegation has no organisation author to act on behalf of.")
	}
	ctx = withManagerActing(ctx, managerActing{Organisation: org, Assignment: a.ID, Property: a.ScopeID, Manager: in.AccountID, Delegator: *a.CreatedBy,
		Capabilities: managerHotelCapabilities[in.Action], StepUp: in.StepUp})
	p := in.Payload
	reason := payloadText(p, "reason", "Delegated property manager "+in.Action+" (command "+in.CommandID.String()+")")
	evidence := payloadText(p, "evidence_reference", "pm-command:"+in.CommandID.String())
	result := func(_ int, out any, err error) (any, error) { return out, err }
	switch in.Action {
	case "HOTEL_ROOM_ASSIGN":
		cmd := PMSAssignmentCommand{Reason: reason}
		var err error
		if cmd.ReservationID, err = payloadID(p, "reservation_id"); err != nil {
			return nil, err
		}
		if cmd.RoomID, err = payloadID(p, "room_id"); err != nil {
			return nil, err
		}
		if cmd.ReservationRoomID, err = payloadID(p, "reservation_room_id"); err != nil {
			return nil, err
		}
		rv, ok1 := hotelInt(p, "reservation_version")
		sv, ok2 := hotelInt(p, "room_status_version")
		slot, ok3 := hotelInt(p, "slot")
		if !ok3 {
			slot, ok3 = 1, true
		}
		cmd.ReservationVersion, cmd.RoomStatusVersion, cmd.Slot = rv, sv, int(slot)
		if !ok1 || !ok2 || !validPMSAssignment(cmd) {
			return nil, apperrors.InvalidRequest("payload.reservation_room_id, reservation_version and room_status_version (and optionally slot) are required.")
		}
		pre, err := reservations.Get(ctx, tx, org, cmd.ReservationID)
		if err != nil || pre.PropertyID != a.ScopeID {
			return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
		}
		return result(h.assignPhysicalRoom(ctx, tx, pre, cmd, ""))
	case "HOTEL_ROOM_STATUS":
		cmd := PMSRoomStatusCommand{PropertyID: a.ScopeID, EvidenceReference: evidence, Reason: reason}
		var err error
		if cmd.RoomID, err = payloadID(p, "room_id"); err != nil {
			return nil, err
		}
		cmd.State, _ = p["status"].(string)
		v, ok := hotelInt(p, "expected_version")
		cmd.ExpectedVersion = v
		if !ok || v < 0 || !slices.Contains([]string{"VACANT_CLEAN", "VACANT_DIRTY", "INSPECTED", "BLOCKED", "OUT_OF_ORDER"}, cmd.State) {
			return nil, apperrors.InvalidRequest("payload.status (VACANT_CLEAN, VACANT_DIRTY, INSPECTED, BLOCKED, OUT_OF_ORDER) and payload.expected_version are required.")
		}
		return result(h.applyRoomStatus(ctx, tx, cmd))
	case "HOTEL_GUEST_REQUEST":
		reservation, err := payloadID(p, "reservation_id")
		if err != nil {
			return nil, err
		}
		request, _ := p["request"].(string)
		if !validStaffReason(request) || len(evidence) < 5 || len(evidence) > 300 {
			return nil, apperrors.InvalidRequest("payload.request (what the guest needs or what was done) is required.")
		}
		if raw, _ := p["guest_request_id"].(string); raw != "" {
			id, err := payloadID(p, "guest_request_id")
			if err != nil {
				return nil, err
			}
			v, _ := hotelInt(p, "version")
			state, _ := p["state"].(string)
			if !slices.Contains([]string{"ACKNOWLEDGED", "RESOLVED", "CANCELLED"}, state) || v < 1 {
				return nil, apperrors.InvalidRequest("payload.state (ACKNOWLEDGED, RESOLVED, CANCELLED) and payload.version are required to update a guest request.")
			}
			var stay ids.ID
			if err = tx.QueryRow(ctx, `SELECT stay_id FROM guest_requests WHERE organisation_id=$1 AND id=$2`, org, id).Scan(&stay); err != nil {
				return nil, opsNotFound(err)
			}
			if err = h.stayOfReservation(ctx, tx, org, a.ScopeID, reservation, &stay, false); err != nil {
				return nil, err
			}
			return result(h.updateGuestRequest(ctx, tx, a.ScopeID, id, PMSGuestRequestUpdate{Version: v, State: state, EvidenceReference: evidence, Reason: request}))
		}
		kind := payloadText(p, "kind", "SERVICE")
		if !slices.Contains([]string{"HOUSEKEEPING", "MAINTENANCE", "SERVICE", "ACCESSIBILITY", "OTHER"}, kind) {
			return nil, apperrors.InvalidRequest("payload.kind must be HOUSEKEEPING, MAINTENANCE, SERVICE, ACCESSIBILITY or OTHER.")
		}
		var stay ids.ID
		if raw, _ := p["stay_id"].(string); raw != "" {
			if stay, err = payloadID(p, "stay_id"); err != nil {
				return nil, err
			}
		}
		if err = h.stayOfReservation(ctx, tx, org, a.ScopeID, reservation, &stay, true); err != nil {
			return nil, err
		}
		return result(h.openGuestRequest(ctx, tx, a.ScopeID, PMSGuestRequestCommand{StayID: stay, Kind: kind, EvidenceReference: evidence, Reason: request}))
	case "HOTEL_FOLIO_RECOMMEND":
		folio, err := payloadID(p, "folio_id")
		if err != nil {
			return nil, err
		}
		recommendation, _ := p["recommendation"].(string)
		f, err := hospitality.Load[hospitality.Folio](ctx, tx, `SELECT to_jsonb(f) FROM folios f WHERE organisation_id=$1 AND id=$2`, org, folio)
		if err != nil || f.PropertyID != a.ScopeID {
			return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
		}
		if f.State != "OPEN" {
			return nil, apperrors.Conflict("FOLIO_NOT_OPEN", "Only an open folio can take a recommendation.")
		}
		var amount *int64
		var currency *string
		if v, ok := hotelInt(p, "amount_minor"); ok {
			cur := payloadText(p, "currency", f.Currency)
			if cur != f.Currency {
				return nil, apperrors.InvalidRequest("A recommendation is in the folio's currency (" + f.Currency + ").")
			}
			if v < 0 {
				v = -v
			}
			amount, currency = &v, &cur
		}
		// A recommendation only: the organisation decides and posts it
		// itself; the folio ledger is never touched here.
		return h.insertManagerApproval(ctx, tx, org, a, ManagerApprovalRequestCreate{ApprovalRequestID: in.CommandID, AccountID: in.AccountID, AssignmentID: a.ID, PropertyID: a.ScopeID,
			Action: in.Action, Payload: p, Digest: in.Digest, AmountMinor: amount, Currency: currency, Summary: recommendation, PerformedBy: in.PerformedBy})
	case "HOTEL_NIGHT_AUDIT_ACTION":
		day, _ := p["business_date"].(string)
		step, _ := p["step"].(string)
		if !businessDateRE.MatchString(day) || step != "VALIDATE" && step != "CLOSE" {
			return nil, apperrors.InvalidRequest("payload.business_date (YYYY-MM-DD) and payload.step (VALIDATE or CLOSE) are required.")
		}
		t, _, err := h.authorize(ctx, tx, "night_audit:write", "PROPERTY", a.ScopeID, true)
		if err != nil {
			return nil, err
		}
		d, err := h.pmsDay(ctx, tx, t, a.ScopeID, false)
		if err != nil {
			return nil, err
		}
		if d.Day != day {
			return nil, apperrors.Conflict("BUSINESS_DAY_MISMATCH", "The property's open business day is "+d.Day+".")
		}
		if step == "VALIDATE" {
			return h.validatePMSNightAudit(ctx, tx, t, a.ScopeID, reason)
		}
		audit, err := payloadID(p, "audit_id")
		if err != nil {
			return nil, err
		}
		digest, _ := p["snapshot_digest"].(string)
		if len(digest) != 64 {
			return nil, apperrors.InvalidRequest("payload.snapshot_digest of the validated audit is required.")
		}
		if err = h.useManagerApproval(ctx, tx, org, a, in); err != nil {
			return nil, err
		}
		snapshot, err := h.pmsAuditSnapshot(ctx, tx, t, d)
		if err != nil {
			return nil, err
		}
		if len(snapshot.Exceptions) > 0 {
			return nil, apperrors.Conflict("NIGHT_AUDIT_EXCEPTIONS_RESERVED", "The day has audit exceptions; resolving or approving them stays with the organisation.")
		}
		return h.closePMSBusinessDay(ctx, tx, t, PMSDayCloseCommand{PropertyID: a.ScopeID, BusinessDayID: d.ID, Version: d.Version, AuditID: audit, SnapshotDigest: digest, Reason: reason})
	}
	return nil, apperrors.Unprocessable("ACTION_NOT_SUPPORTED_BY_SOURCE", in.Action+" is not available for Business properties yet.")
}

// stayOfReservation resolves (or checks) the in-house stay of a reservation
// in the delegated property.
func (h *Handler) stayOfReservation(ctx context.Context, tx pgx.Tx, org, property, reservation ids.ID, stay *ids.ID, active bool) error {
	var found ids.ID
	err := tx.QueryRow(ctx, `SELECT id FROM stay_records WHERE organisation_id=$1 AND property_id=$2 AND reservation_id=$3 AND ($4::uuid IS NULL OR id=$4) AND (NOT $5 OR state='ACTIVE') ORDER BY checked_in_at DESC LIMIT 1`,
		org, property, reservation, nilIfZero(*stay), active).Scan(&found)
	if err != nil {
		if active {
			return apperrors.Conflict("GUEST_REQUEST_STAY_INACTIVE", "New operational requests require an actual in-house stay of that reservation.")
		}
		return opsNotFound(err)
	}
	*stay = found
	return nil
}

// internalManagerKPIs gives a manager the Annex H KPIs of the property its
// delegation (id) covers, for a window inside the delegation (S13-03). The
// manager must be the delegation's counterparty and hold pms:read or
// reservations:read; an ended delegation still reads its own past term. A
// KPI without a source or denominator is null, never estimated.
func (h *Handler) internalManagerKPIs(w http.ResponseWriter, r *http.Request) {
	org, e := managerCaller(r)
	id, ie := ids.ParseV7(chi.URLParam(r, "id"))
	account, ae := ids.ParseV7(r.URL.Query().Get("account_id"))
	if e == nil && (ie != nil || ae != nil) {
		e = apperrors.InvalidRequest("Canonical delegation and account identifiers are required.")
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	from, to, e := reputationWindow(r, h.Auth.Service.Now().UTC())
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	ctx := r.Context()
	a, e := opsGet[OpsRecord](ctx, h.Auth.Service.Pool, "manager_assignment_refs", org, id)
	if e == nil {
		e = partnerOwns(platform.PropertyManagerService, opsDomains["manager_assignment"], a, account)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	caps, _ := attr(&a)["capabilities"].([]any)
	switch {
	case a.State == "PROPOSED":
		e = apperrors.PermissionDenied("The delegation has not started.")
	case !slices.Contains(caps, any("pms:read")) && !slices.Contains(caps, any("reservations:read")):
		e = apperrors.PermissionDenied("The delegation does not grant pms:read or reservations:read.")
	case a.StartsAt != nil && from.Before(a.StartsAt.Truncate(24*time.Hour)) || a.EndsAt != nil && to.After(a.EndsAt.Add(24*time.Hour)):
		e = apperrors.PermissionDenied("The window must lie within the delegation.")
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	out, e := commandCenterKPIs(ctx, h.Auth.Service.Pool, org, a.ScopeID, from.Truncate(24*time.Hour), to.Truncate(24*time.Hour))
	if out != nil {
		out["delegation_id"], out["read_at"] = a.ID, h.Auth.Service.Now().UTC()
	}
	reply(w, r, 200, out, e)
}
