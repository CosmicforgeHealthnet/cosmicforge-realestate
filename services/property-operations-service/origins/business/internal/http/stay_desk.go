package businesshttp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/hospitality"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/reservations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// The stay desk is where a guest who booked through Marketplace reads the
// own booking, stay and bill, and asks the hotel for something. A request
// decides nothing: dates, rooms and charges change only when staff use the
// existing reservation, stay and folio commands. A refused extension
// therefore leaves the booked dates and payments as they were.

const stayRequestEvent = "stay.request.updated.v1"

// guestSource is how Marketplace names its customer on a booking.
func guestSource(person ids.ID) string { return "marketplace-customer:" + person.String() }

// Requests that make sense before the arrival and during the stay.
var (
	beforeStay = []string{"GUEST_DETAILS", "ARRIVAL_TIME", "SPECIAL_REQUEST", "EARLY_CHECK_IN", "LATE_CHECK_OUT", "ONLINE_CHECK_IN", "CHANGE_DATES", "CANCEL_ROOMS", "ACCESSIBILITY", "TRANSFER", "TOUR", "EVENT", "CHARGE_QUESTION", "OTHER"}
	duringStay = []string{"GUEST_DETAILS", "SPECIAL_REQUEST", "LATE_CHECK_OUT", "EXTEND_STAY", "CHANGE_ROOM", "LEAVE_EARLY", "HOUSEKEEPING", "MAINTENANCE", "SERVICE", "ACCESSIBILITY", "MEALS", "SPA", "LAUNDRY", "TRANSFER", "TOUR", "EVENT", "LOST_PROPERTY", "INCIDENT", "EMERGENCY", "CHARGE_QUESTION", "OTHER"}
	afterStay  = []string{"LOST_PROPERTY", "INCIDENT", "CHARGE_QUESTION", "OTHER"}
	// roomService turns an accepted request into a task for the house.
	roomService = map[string]string{"HOUSEKEEPING": "HOUSEKEEPING", "MAINTENANCE": "MAINTENANCE", "SERVICE": "SERVICE", "MEALS": "SERVICE", "SPA": "SERVICE", "LAUNDRY": "SERVICE", "ACCESSIBILITY": "ACCESSIBILITY", "INCIDENT": "OTHER", "EMERGENCY": "OTHER", "LOST_PROPERTY": "OTHER"}
)

// StayDeskRequestInput is what the guest asks.
type StayDeskRequestInput struct {
	ConnectionID ids.ID         `json:"connection_id"`
	StayID       *ids.ID        `json:"stay_id,omitempty"`
	Kind         string         `json:"kind"`
	Statement    string         `json:"statement"`
	Details      map[string]any `json:"details,omitempty"`
}

// StayDeskRequest is one request with the hotel's answer.
type StayDeskRequest struct {
	ID               ids.ID          `json:"id"`
	PropertyID       ids.ID          `json:"property_id"`
	ReservationID    ids.ID          `json:"reservation_id"`
	StayID           *ids.ID         `json:"stay_id"`
	Kind             string          `json:"kind"`
	State            string          `json:"state"`
	Statement        string          `json:"statement"`
	Details          json.RawMessage `json:"details"`
	Answer           string          `json:"answer"`
	OutcomeReference string          `json:"outcome_reference"`
	GuestRequestID   *ids.ID         `json:"guest_request_id,omitempty"`
	Version          int64           `json:"version"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

// StayDeskAnswer is what staff do with a request.
type StayDeskAnswer struct {
	Version          int64  `json:"version"`
	State            string `json:"state"`
	Answer           string `json:"answer"`
	OutcomeReference string `json:"outcome_reference,omitempty"`
}

// GuestCharge is one line of the guest's own bill.
type GuestCharge struct {
	ID          ids.ID    `json:"id"`
	Kind        string    `json:"kind"`
	Description string    `json:"description"`
	Quantity    int       `json:"quantity"`
	AmountMinor int64     `json:"amount_minor"`
	Corrects    *ids.ID   `json:"corrects_charge_id,omitempty"`
	At          time.Time `json:"at"`
}

// GuestFolio is the bill of one room. Charges that a company pays are only
// counted, never shown.
type GuestFolio struct {
	ID              ids.ID        `json:"id"`
	State           string        `json:"state"`
	Currency        string        `json:"currency"`
	Charges         []GuestCharge `json:"charges"`
	TotalMinor      int64         `json:"total_minor"`
	BalanceMinor    *int64        `json:"balance_minor"`
	BilledElsewhere int           `json:"charges_billed_elsewhere"`
	Version         int64         `json:"version"`
}

// GuestStay is one occupied or departed room of the booking.
type GuestStay struct {
	ID           ids.ID      `json:"id"`
	State        string      `json:"state"`
	Room         string      `json:"room"`
	CheckedInAt  time.Time   `json:"checked_in_at"`
	CheckedOutAt *time.Time  `json:"checked_out_at"`
	DateFrom     string      `json:"date_from"`
	DateTo       string      `json:"date_to"`
	Folio        *GuestFolio `json:"folio"`
}

// GuestRoom is one booked line.
type GuestRoom struct {
	ID          ids.ID `json:"id"`
	Name        string `json:"name"`
	State       string `json:"state"`
	DateFrom    string `json:"date_from"`
	DateTo      string `json:"date_to"`
	Quantity    int    `json:"quantity"`
	Adults      int    `json:"adults"`
	Children    int    `json:"children"`
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
	Version     int64  `json:"version"`
}

// GuestTerms are the rules that were accepted with the booking.
type GuestTerms struct {
	CheckIn            string `json:"check_in_local"`
	CheckOut           string `json:"check_out_local"`
	Timezone           string `json:"timezone"`
	FreeCancelHours    int    `json:"free_cancellation_hours"`
	PenaltyBPS         int64  `json:"cancellation_penalty_bps"`
	NoShowNights       int    `json:"no_show_nights_charged"`
	GuestMayCancel     bool   `json:"guest_may_cancel"`
	PolicyReference    string `json:"policy_reference"`
	PaidThroughPayment bool   `json:"paid_through_payment_service"`
}

// GuestView is the whole booking as its guest may see it.
type GuestView struct {
	ReservationID ids.ID            `json:"reservation_id"`
	PropertyID    ids.ID            `json:"property_id"`
	Property      string            `json:"property_name"`
	State         string            `json:"state"`
	Financial     string            `json:"financial_state"`
	Version       int64             `json:"version"`
	DateFrom      string            `json:"date_from"`
	DateTo        string            `json:"date_to"`
	AmountMinor   int64             `json:"amount_minor"`
	Currency      string            `json:"currency"`
	Terms         GuestTerms        `json:"terms"`
	Rooms         []GuestRoom       `json:"rooms"`
	Stays         []GuestStay       `json:"stays"`
	Requests      []StayDeskRequest `json:"requests"`
	MayAsk        []string          `json:"may_ask"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

func (h *Handler) registerStayDesk(r chi.Router) {
	r.Get("/stay-desk/requests", h.stayDeskList)
	r.Post("/stay-desk/requests/{id}/answer", h.stayDeskAnswer)
}

func (h *Handler) registerGuestDesk(r chi.Router) {
	r.Get("/reservations/{id}/guest-view", h.guestView)
	r.Post("/reservations/{id}/guest-requests", h.guestAsk)
	r.Post("/reservations/{id}/guest-requests/{request_id}/withdraw", h.guestWithdraw)
}

// guestBooking loads the booking only for the customer who made it. Anyone
// else, and any other connection, learns nothing about it.
func (h *Handler) guestBooking(r *http.Request, connection ids.ID) (person ids.ID, v reservations.Reservation, err error) {
	org, person, err := deskPerson(r)
	if err != nil {
		return person, v, err
	}
	id, err := pathCommercialID(r)
	if err != nil {
		return person, v, err
	}
	c, err := h.marketplaceConnection(r.Context(), org, connection, "READBACK")
	if err != nil {
		return person, v, err
	}
	if v, err = h.marketplaceReservation(r.Context(), h.Auth.Service.Pool, c, id); err != nil {
		return person, v, err
	}
	var own bool
	if err = h.Auth.Service.Pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM reservation_guests WHERE organisation_id=$1 AND reservation_id=$2 AND source_kind='MARKETPLACE' AND source_reference=$3)`, org, id, guestSource(person)).Scan(&own); err == nil && !own {
		err = apperrors.NotFound("SOURCE_RESERVATION_NOT_FOUND", "Reservation does not belong to this provider connection.")
	}
	return person, v, err
}

const stayRequestFields = `id,property_id,reservation_id,stay_id,kind,state,statement,details,answer,outcome_reference,guest_request_id,version,created_at,updated_at`

func stayRequests(ctx context.Context, q database.Querier, where string, args ...any) ([]StayDeskRequest, error) {
	rows, err := q.Query(ctx, `SELECT `+stayRequestFields+` FROM stay_desk_requests WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[StayDeskRequest])
	if out == nil {
		out = []StayDeskRequest{}
	}
	return out, err
}

func (h *Handler) guestView(w http.ResponseWriter, r *http.Request) {
	connection, err := queryCommercialID(r, "connection_id")
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	person, v, err := h.guestBooking(r, connection)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	out, err := h.readGuestView(r.Context(), h.Auth.Service.Pool, person, v)
	reply(w, r, 200, out, err)
}

func (h *Handler) readGuestView(ctx context.Context, q database.Querier, person ids.ID, v reservations.Reservation) (GuestView, error) {
	p := v.PolicySnapshot
	out := GuestView{ReservationID: v.ID, PropertyID: v.PropertyID, State: v.State, Financial: v.FinancialState, Version: v.Version, DateFrom: v.DateFrom, DateTo: v.DateTo, AmountMinor: v.AmountMinor, Currency: v.Currency, UpdatedAt: v.UpdatedAt,
		Terms: GuestTerms{CheckIn: p.CheckInLocal, CheckOut: p.CheckOutLocal, FreeCancelHours: p.CancellationHours, PenaltyBPS: p.CancellationPenaltyBPS, NoShowNights: p.NoShowRetainNights, GuestMayCancel: p.AllowSourceCancellation, PolicyReference: p.PolicyReference, PaidThroughPayment: v.PaymentResponsibility == "PLATFORM_COLLECT"}, Stays: []GuestStay{}, MayAsk: []string{}}
	if err := q.QueryRow(ctx, `SELECT name,timezone FROM inventory_nodes WHERE organisation_id=$1 AND id=$2`, v.OrganisationID, v.PropertyID).Scan(&out.Property, &out.Terms.Timezone); err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT x.id,s.name,x.state,x.date_from::text,x.date_to::text,x.quantity,x.adults,x.children,x.amount_minor,x.currency,x.version FROM reservation_rooms x JOIN sellable_products s ON s.organisation_id=x.organisation_id AND s.id=x.product_id WHERE x.organisation_id=$1 AND x.reservation_id=$2 ORDER BY x.date_from,x.id`, v.OrganisationID, v.ID)
	if err != nil {
		return out, err
	}
	if out.Rooms, err = pgx.CollectRows(rows, pgx.RowToStructByPos[GuestRoom]); err != nil {
		return out, err
	}
	type occupied struct {
		Stay  GuestStay
		Folio *hospitality.Folio
	}
	rows, err = q.Query(ctx, `SELECT s.id,s.state,CASE WHEN s.state='ACTIVE' THEN n.name ELSE '' END,s.checked_in_at,s.checked_out_at,a.date_from::text,a.date_to::text,to_jsonb(f) FROM stay_records s JOIN room_assignments a ON a.organisation_id=s.organisation_id AND a.id=s.assignment_id JOIN inventory_nodes n ON n.organisation_id=a.organisation_id AND n.id=a.room_id LEFT JOIN folios f ON f.organisation_id=s.organisation_id AND f.stay_id=s.id WHERE s.organisation_id=$1 AND s.reservation_id=$2 ORDER BY s.checked_in_at,s.id`, v.OrganisationID, v.ID)
	if err != nil {
		return out, err
	}
	stays, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (occupied, error) {
		var x occupied
		s := &x.Stay
		return x, row.Scan(&s.ID, &s.State, &s.Room, &s.CheckedInAt, &s.CheckedOutAt, &s.DateFrom, &s.DateTo, &x.Folio)
	})
	if err != nil {
		return out, err
	}
	active, departed := false, len(stays) > 0
	for _, x := range stays {
		if x.Stay.State == "ACTIVE" {
			active, departed = true, false
		}
		if x.Folio != nil {
			if x.Stay.Folio, err = h.guestFolio(ctx, q, *x.Folio); err != nil {
				return out, err
			}
		}
		out.Stays = append(out.Stays, x.Stay)
	}
	if out.Requests, err = stayRequests(ctx, q, `organisation_id=$1 AND reservation_id=$2 AND customer_id=$3 ORDER BY id DESC LIMIT 100`, v.OrganisationID, v.ID, person); err != nil {
		return out, err
	}
	switch {
	case active:
		out.MayAsk = duringStay
	case departed:
		out.MayAsk = afterStay
	case slices.Contains([]string{"PENDING_APPROVAL", "CONFIRMED"}, v.State) && v.AllocationState == "ACTIVE":
		out.MayAsk = beforeStay
	}
	return out, nil
}

func (h *Handler) guestFolio(ctx context.Context, q database.Querier, f hospitality.Folio) (*GuestFolio, error) {
	out := &GuestFolio{ID: f.ID, State: f.State, Currency: f.Currency, Charges: []GuestCharge{}, Version: f.Version}
	items, err := hospitality.FolioItems(ctx, q, f.OrganisationID, f.ID)
	if err != nil {
		return nil, err
	}
	// What a company pays, wholly or in part, is between it and the hotel.
	rows, err := q.Query(ctx, `SELECT folio_item_id FROM stay_extensions WHERE organisation_id=$1 AND folio_id=$2 AND payer_mode<>'RESERVATION_TERMS'
 UNION SELECT a.folio_item_id FROM folio_collection_allocations a JOIN folio_collection_agreements g ON g.organisation_id=a.organisation_id AND g.id=a.agreement_id WHERE g.organisation_id=$1 AND g.folio_id=$2 AND g.payer_type='CORPORATE_BOOKER'`, f.OrganisationID, f.ID)
	if err != nil {
		return nil, err
	}
	others, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return nil, err
	}
	for _, x := range items {
		if slices.Contains(others, x.ID) || x.AdjustsItemID != nil && slices.Contains(others, *x.AdjustsItemID) {
			out.BilledElsewhere++
			continue
		}
		out.TotalMinor += x.AmountMinor
		out.Charges = append(out.Charges, GuestCharge{ID: x.ID, Kind: x.Kind, Description: chargeText(x), Quantity: x.Quantity, AmountMinor: x.AmountMinor, Corrects: x.AdjustsItemID, At: x.CreatedAt})
	}
	if out.BilledElsewhere == 0 {
		balance, err := hospitality.Balance(ctx, q, f.OrganisationID, f.ID, h.Auth.Service.Now())
		if err != nil {
			return nil, err
		}
		out.BalanceMinor = &balance
	}
	return out, nil
}

// chargeText names the charge. The reason that staff wrote stays inside.
func chargeText(x hospitality.Item) string {
	if t, ok := map[string]string{"ACCOMMODATION": "Accommodation", "TAX": "Tax", "FEE": "Fee", "MEALS": "Meals", "MINIBAR": "Minibar", "LAUNDRY": "Laundry", "SPA": "Spa", "TRANSFER": "Transfer", "EVENT": "Event", "DAMAGE": "Damage", "ADJUSTMENT": "Correction"}[x.Kind]; ok {
		return t
	}
	return "Other"
}

func validStayRequest(in StayDeskRequestInput) bool {
	raw, err := json.Marshal(in.Details)
	if err != nil || len(raw) > 8000 || !opsText(in.Statement, 1, 2000) {
		return false
	}
	date := func(k string) bool {
		v, _ := in.Details[k].(string)
		_, err := time.Parse(time.DateOnly, v)
		return err == nil
	}
	switch in.Kind {
	case "CHANGE_DATES":
		return date("date_from") && date("date_to") && in.Details["date_to"].(string) > in.Details["date_from"].(string)
	case "EXTEND_STAY", "LEAVE_EARLY":
		return date("date_to")
	case "CANCEL_ROOMS":
		n, ok := in.Details["rooms"].(float64)
		return ok && n >= 1 && n == float64(int(n))
	}
	return true
}

func (h *Handler) guestAsk(w http.ResponseWriter, r *http.Request) {
	var in StayDeskRequestInput
	if !decode(w, r, &in) {
		return
	}
	key, err := deskKey(r)
	if err == nil && !validStayRequest(in) {
		err = apperrors.InvalidRequest("Say what you need. A change of dates needs the dates, and fewer rooms needs their number.")
	}
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	person, v, err := h.guestBooking(r, in.ConnectionID)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	var out StayDeskRequest
	err = withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) error {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(append(raw, v.ID.String()...))
		digest := hex.EncodeToString(sum[:])
		// One request at a time for each booking keeps the limit exact.
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('stay-desk:'||$1::text,0))`, v.ID); err != nil {
			return err
		}
		var seen ids.ID
		var before string
		err = tx.QueryRow(ctx, `SELECT id,request_digest FROM stay_desk_requests WHERE customer_id=$1 AND request_key=$2`, person, key).Scan(&seen, &before)
		if err == nil {
			if before != digest {
				return apperrors.Conflict("IDEMPOTENCY_KEY_REUSED", "This key was used for another request.")
			}
			out, err = oneStayRequest(ctx, tx, v.OrganisationID, seen)
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if v, err = reservations.Get(ctx, tx, v.OrganisationID, v.ID); err != nil {
			return err
		}
		view, err := h.readGuestView(ctx, tx, person, v)
		if err != nil {
			return err
		}
		if !slices.Contains(view.MayAsk, in.Kind) {
			return apperrors.Conflict("REQUEST_NOT_POSSIBLE", "The hotel does not take this request at this moment of the booking.")
		}
		open := 0
		for _, x := range view.Requests {
			if x.State == "OPEN" || x.State == "ACKNOWLEDGED" {
				open++
				if x.Kind == in.Kind && slices.Contains([]string{"CHANGE_DATES", "EXTEND_STAY", "CANCEL_ROOMS", "LEAVE_EARLY"}, in.Kind) {
					return apperrors.Conflict("REQUEST_ALREADY_OPEN", "The hotel has not answered your last request of this kind yet.")
				}
			}
		}
		if open >= 20 {
			return apperrors.Conflict("TOO_MANY_REQUESTS", "Wait for an answer or withdraw a request before you send another.")
		}
		stay := in.StayID
		if stay != nil && !slices.ContainsFunc(view.Stays, func(s GuestStay) bool { return s.ID == *stay }) {
			return apperrors.NotFound("STAY_NOT_FOUND", "This room is not part of the booking.")
		}
		if stay == nil && len(view.Stays) == 1 {
			stay = &view.Stays[0].ID
		}
		if in.Kind == "EXTEND_STAY" {
			if stay == nil {
				return apperrors.InvalidRequest("Name the room that you want to keep longer.")
			}
			i := slices.IndexFunc(view.Stays, func(s GuestStay) bool { return s.ID == *stay })
			if in.Details["date_to"].(string) <= view.Stays[i].DateTo {
				return apperrors.InvalidRequest("Choose a later date than the one you leave on now.")
			}
		}
		if in.Kind == "CANCEL_ROOMS" {
			rooms := 0
			for _, x := range view.Rooms {
				if x.State == "ACTIVE" {
					rooms += x.Quantity
				}
			}
			if in.Details["rooms"].(float64) >= float64(rooms) {
				return apperrors.InvalidRequest("To give back every room, cancel the booking.")
			}
		}
		if in.Details == nil {
			in.Details = map[string]any{}
		}
		id, now := ids.New(), h.Auth.Service.Now().UTC()
		if _, err = tx.Exec(ctx, `INSERT INTO stay_desk_requests(id,organisation_id,property_id,reservation_id,stay_id,customer_id,kind,statement,details,request_key,request_digest,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$12)`,
			id, v.OrganisationID, v.PropertyID, v.ID, stay, person, in.Kind, in.Statement, marshalCommercial(in.Details), key, digest, now); err != nil {
			return err
		}
		if out, err = oneStayRequest(ctx, tx, v.OrganisationID, id); err != nil {
			return err
		}
		return h.stayRequestCommit(ctx, tx, workerTenant(v.OrganisationID), person, out, "ASKED", "")
	})
	reply(w, r, 201, out, err)
}

func oneStayRequest(ctx context.Context, q database.Querier, org, id ids.ID) (StayDeskRequest, error) {
	list, err := stayRequests(ctx, q, `organisation_id=$1 AND id=$2 FOR UPDATE`, org, id)
	if err == nil && len(list) == 0 {
		return StayDeskRequest{}, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	}
	if err != nil {
		return StayDeskRequest{}, err
	}
	return list[0], nil
}

// stayRequestCommit records the step and tells Marketplace. The words of the
// guest and of the hotel are read at the origin, never carried in the event.
func (h *Handler) stayRequestCommit(ctx context.Context, tx pgx.Tx, t tenant, person ids.ID, x StayDeskRequest, action, from string) error {
	return h.opsCommit(ctx, tx, t, x.PropertyID, x.ID, "stay_desk_request", action, from, x.State, stayRequestEvent, x.Version,
		map[string]any{"domain": "stay_desk_request", "kind": x.Kind, "scope_kind": "PROPERTY", "scope_id": x.PropertyID, "subject_id": x.ReservationID, "counterparty_reference": PartnerReference(platform.MarketplaceService, person), "version": x.Version})
}

func (h *Handler) guestWithdraw(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ConnectionID ids.ID `json:"connection_id"`
		Version      int64  `json:"version"`
	}
	if !decode(w, r, &in) {
		return
	}
	request, err := ids.ParseV7(chi.URLParam(r, "request_id"))
	if err != nil {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A request identifier is required."))
		return
	}
	person, v, err := h.guestBooking(r, in.ConnectionID)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	var out StayDeskRequest
	err = withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) error {
		x, err := oneStayRequest(ctx, tx, v.OrganisationID, request)
		if err != nil {
			return err
		}
		var own bool
		if err = tx.QueryRow(ctx, `SELECT customer_id=$2 AND reservation_id=$3 FROM stay_desk_requests WHERE id=$1`, x.ID, person, v.ID).Scan(&own); err != nil {
			return err
		}
		if !own {
			return apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
		}
		if x.State == "WITHDRAWN" {
			out = x
			return nil
		}
		if x.Version != in.Version {
			return apperrors.Conflict("VERSION_CONFLICT", "The hotel changed this request. Read it again.")
		}
		if x.State != "OPEN" && x.State != "ACKNOWLEDGED" {
			return apperrors.Conflict("INVALID_TRANSITION", "The hotel has already answered this request.")
		}
		if out, err = h.moveStayRequest(ctx, tx, v.OrganisationID, x, "WITHDRAWN", "", "", nil, nil); err != nil {
			return err
		}
		return h.stayRequestCommit(ctx, tx, workerTenant(v.OrganisationID), person, out, "WITHDRAWN", x.State)
	})
	reply(w, r, 200, out, err)
}

func (h *Handler) moveStayRequest(ctx context.Context, tx pgx.Tx, org ids.ID, x StayDeskRequest, state, answer, outcome string, task, by *ids.ID) (StayDeskRequest, error) {
	if _, err := tx.Exec(ctx, `UPDATE stay_desk_requests SET state=$3,answer=CASE WHEN $4='' THEN answer ELSE $4 END,outcome_reference=CASE WHEN $5='' THEN outcome_reference ELSE $5 END,guest_request_id=coalesce($6,guest_request_id),answered_by=coalesce($7,answered_by),version=version+1,updated_at=$8 WHERE organisation_id=$1 AND id=$2`,
		org, x.ID, state, answer, outcome, task, by, h.Auth.Service.Now().UTC()); err != nil {
		return x, err
	}
	return oneStayRequest(ctx, tx, org, x.ID)
}

// stayDeskList shows staff what guests of one property wait for. An
// emergency comes first.
func (h *Handler) stayDeskList(w http.ResponseWriter, r *http.Request) {
	property, err := queryCommercialID(r, "property_id")
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	t, err := h.commercialScope(r, "pms:read", property, false)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	limit, offset, err := pagination(r)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	where := `organisation_id=$1 AND property_id=$2 AND state IN ('OPEN','ACKNOWLEDGED') ORDER BY (kind='EMERGENCY') DESC,created_at,id LIMIT $3 OFFSET $4`
	if r.URL.Query().Get("view") == "ALL" {
		where = `organisation_id=$1 AND property_id=$2 ORDER BY id DESC LIMIT $3 OFFSET $4`
	}
	items, err := stayRequests(r.Context(), h.Auth.Service.Pool, where, t.Organisation, property, limit, offset)
	reply(w, r, 200, map[string]any{"items": items, "limit": limit, "offset": offset}, err)
}

func (h *Handler) stayDeskAnswer(w http.ResponseWriter, r *http.Request) {
	var in StayDeskAnswer
	if !decode(w, r, &in) {
		return
	}
	id, err := pathCommercialID(r)
	if err == nil && (in.Version < 1 || !slices.Contains([]string{"ACKNOWLEDGED", "DONE", "DECLINED"}, in.State) || len(in.Answer) > 2000 || in.State != "ACKNOWLEDGED" && !opsText(in.Answer, 3, 2000) || len(in.OutcomeReference) > 300) {
		err = apperrors.InvalidRequest("The current version, an outcome and words for the guest are required.")
	}
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	t, err := h.load(r.Context(), h.Auth.Service.Pool)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	list, err := stayRequests(r.Context(), h.Auth.Service.Pool, `organisation_id=$1 AND id=$2`, t.Organisation, id)
	if err == nil && len(list) == 0 {
		err = apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	}
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	property := list[0].PropertyID
	h.execute(w, r, "stay-desk:answer:"+id.String(), in, "pms:write", "PROPERTY", property, false, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		t, _, err := h.authorize(ctx, tx, "pms:write", "PROPERTY", property, false)
		if err != nil {
			return 0, nil, err
		}
		x, err := oneStayRequest(ctx, tx, t.Organisation, id)
		if err != nil {
			return 0, nil, err
		}
		if x.Version != in.Version {
			return 0, nil, apperrors.Conflict("VERSION_CONFLICT", "The request changed. Read it again.")
		}
		if x.State != "OPEN" && x.State != "ACKNOWLEDGED" || in.State == "ACKNOWLEDGED" && x.State != "OPEN" {
			return 0, nil, apperrors.Conflict("INVALID_TRANSITION", "The request has already been answered.")
		}
		if err = h.stayOutcome(ctx, tx, t.Organisation, x, in); err != nil {
			return 0, nil, err
		}
		var task *ids.ID
		if kind := roomService[x.Kind]; kind != "" && x.StayID != nil && x.GuestRequestID == nil && in.State != "DECLINED" {
			stay, err := hospitality.GetStay(ctx, tx, t.Organisation, *x.StayID)
			if err != nil {
				return 0, nil, err
			}
			if stay.State == "ACTIVE" {
				_, made, err := h.openGuestRequest(ctx, tx, property, PMSGuestRequestCommand{StayID: stay.ID, Kind: kind, EvidenceReference: "stay-desk-request:" + x.ID.String(), Reason: "The guest asked through Marketplace"})
				if err != nil {
					return 0, nil, err
				}
				id := made.(PMSGuestRequest).ID
				task = &id
			}
		}
		var person ids.ID
		if err = tx.QueryRow(ctx, `SELECT customer_id FROM stay_desk_requests WHERE id=$1`, x.ID).Scan(&person); err != nil {
			return 0, nil, err
		}
		out, err := h.moveStayRequest(ctx, tx, t.Organisation, x, in.State, in.Answer, in.OutcomeReference, task, &t.Account)
		if err != nil {
			return 0, nil, err
		}
		return 200, out, h.stayRequestCommit(ctx, tx, t, person, out, in.State, x.State)
	})
}

// stayOutcome refuses to tell a guest that something was done which the
// books do not show.
func (h *Handler) stayOutcome(ctx context.Context, tx pgx.Tx, org ids.ID, x StayDeskRequest, in StayDeskAnswer) error {
	if in.State != "DONE" {
		return nil
	}
	var asked struct {
		From  string `json:"date_from"`
		To    string `json:"date_to"`
		Rooms int    `json:"rooms"`
	}
	_ = json.Unmarshal(x.Details, &asked)
	sql, args := "", []any{org, x.ReservationID, x.CreatedAt}
	switch x.Kind {
	case "EXTEND_STAY":
		sql, args = `SELECT EXISTS(SELECT 1 FROM stay_extensions WHERE organisation_id=$1 AND reservation_id=$2 AND created_at>=$3 AND stay_id=$4 AND date_to>=$5::text::date)`, append(args, x.StayID, asked.To)
	case "CHANGE_DATES":
		sql, args = `SELECT EXISTS(SELECT 1 FROM reservations WHERE organisation_id=$1 AND id=$2 AND updated_at>=$3 AND date_from=$4::text::date AND date_to=$5::text::date)`, append(args, asked.From, asked.To)
	case "CANCEL_ROOMS":
		sql = `SELECT EXISTS(SELECT 1 FROM reservation_quantity_changes WHERE organisation_id=$1 AND reservation_id=$2 AND created_at>=$3 AND action='PARTIAL_CANCEL') OR EXISTS(SELECT 1 FROM reservation_rooms WHERE organisation_id=$1 AND reservation_id=$2 AND state='CANCELLED' AND updated_at>=$3)`
	default:
		return nil
	}
	var done bool
	if err := tx.QueryRow(ctx, sql, args...).Scan(&done); err != nil {
		return err
	}
	if !done {
		return apperrors.Conflict("OUTCOME_NOT_RECORDED", "Change the booking first. Then the guest can be told that it is done.")
	}
	return nil
}
