package market

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/supply"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// ---------------------------------------------------------------- offers

type stayDay struct {
	Day             string `json:"day"`
	Available       int    `json:"available"`
	AmountMinor     int64  `json:"amount_minor"`
	Currency        string `json:"currency"`
	MinNights       int    `json:"minimum_nights"`
	MaxNights       int    `json:"maximum_nights"`
	StopSell        bool   `json:"stop_sell"`
	ClosedToArrival bool   `json:"closed_to_arrival"`
}

func (d stayDay) open() bool { return d.Available > 0 && !d.StopSell }

type staySupply struct {
	Content *struct {
		Title         string   `json:"title"`
		Description   string   `json:"description"`
		Amenities     []string `json:"amenities"`
		HouseRules    []string `json:"house_rules"`
		CheckInLocal  string   `json:"check_in_local"`
		CheckOutLocal string   `json:"check_out_local"`
		Place         struct {
			PropertyType  string   `json:"property_type"`
			RoomType      string   `json:"room_type"`
			City          string   `json:"city"`
			StateRegion   string   `json:"state_region"`
			CountryCode   string   `json:"country_code"`
			AreaLabel     string   `json:"area_label"`
			Latitude      *float64 `json:"latitude"`
			Longitude     *float64 `json:"longitude"`
			Bedrooms      *int     `json:"bedrooms"`
			Bathrooms     *int     `json:"bathrooms"`
			ParkingSpaces *int     `json:"parking_spaces"`
			PetsAllowed   *bool    `json:"pets_allowed"`
			InstantBook   *bool    `json:"instant_book"`
			MealPlan      string   `json:"meal_plan"`
			Cancellation  string   `json:"cancellation"`
			Accessibility []string `json:"accessibility"`
		} `json:"place"`
	} `json:"content"`
	Product *struct {
		MaxGuests *int `json:"max_guests"`
	} `json:"product"`
	OfferedBy *struct {
		Organisation string     `json:"organisation_name"`
		Property     string     `json:"property_name"`
		Timezone     string     `json:"timezone"`
		Verified     bool       `json:"authority_verified"`
		VerifiedAt   *time.Time `json:"authority_verified_at"`
		Until        *time.Time `json:"authority_expires_at"`
	} `json:"offered_by"`
	Media *[]ids.ID  `json:"media"`
	ARI   *[]stayDay `json:"ari"`
}

// OnSupply keeps a stay in step with what a company sells through its
// Marketplace connection. The company's quote stays the authority for price
// and rooms.
func OnSupply(ctx context.Context, tx pgx.Tx, x supply.Change) error {
	if x.State != "PUBLISHED" {
		return setState(ctx, tx, "STAY", x.ListingID, x.State, x.CanonicalVersion, x.At)
	}
	// The newest statement counts; what it leaves out was said before.
	var v staySupply
	for _, raw := range []json.RawMessage{x.Content, x.Payload} {
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil //nolint:nilerr // Business may send content that is not for display
		}
	}
	if v.Content == nil || v.Content.Title == "" {
		return nil
	}
	c, at := v.Content, x.At
	g := c.Place
	p := place{Source: "STAY", State: "LIVE", Listing: x.ListingID, Property: &x.PropertyID, Organisation: &x.OrganisationID, Version: x.CanonicalVersion, Occurred: at, Deal: "HOSPITALITY", Category: "HOSPITALITY",
		PropertyType: g.PropertyType, Title: c.Title, Description: c.Description, City: g.City, Region: g.StateRegion, Country: g.CountryCode, Area: g.AreaLabel, Latitude: g.Latitude, Longitude: g.Longitude,
		Bedrooms: g.Bedrooms, Bathrooms: g.Bathrooms, Parking: g.ParkingSpaces, Pets: g.PetsAllowed, Availability: "UNAVAILABLE", Confirmed: &at, Published: &at}
	p.Journey = journeyOf(p.Deal, p.Category, p.PropertyType)
	if v.Product != nil {
		p.Guests = v.Product.MaxGuests
	}
	if by := v.OfferedBy; by != nil {
		p.OrganisationName, p.Verified, p.VerifiedAt, p.VerifiedUntil = by.Organisation, by.Verified, by.VerifiedAt, by.Until
		p.Detail.Terms = map[string]any{"property_name": by.Property, "timezone": by.Timezone}
	}
	d := &p.Detail
	d.InstantBook, d.CheckIn, d.CheckOut, d.UnitLabel = g.InstantBook, c.CheckInLocal, c.CheckOutLocal, g.RoomType
	for i, rule := range c.HouseRules {
		if i > 0 {
			d.Rules += "\n"
		}
		d.Rules += rule
	}
	if d.Terms == nil {
		d.Terms = map[string]any{}
	}
	d.Terms["meal_plan"], d.Terms["cancellation"] = g.MealPlan, g.Cancellation
	for _, f := range c.Amenities {
		p.feature(Feature{Key: f, Category: "AMENITY"})
	}
	for _, f := range g.Accessibility {
		p.feature(Feature{Key: f, Category: "ACCESSIBILITY"})
	}
	if g.InstantBook != nil && *g.InstantBook {
		p.feature(Feature{Key: "instant_book"})
	}
	if v.Media != nil {
		for i, id := range *v.Media {
			d.Media = append(d.Media, Medium{ID: id, Position: i, Cover: i == 0})
		}
	}
	days := []stayDay{}
	if v.ARI != nil {
		days = *v.ARI
	}
	today := at.Format(time.DateOnly)
	for _, n := range days {
		if n.Day < today || !n.open() {
			continue
		}
		if p.Cost.Currency == "" || n.Currency == p.Cost.Currency && n.AmountMinor < p.Cost.PriceMinor {
			p.Cost = Cost{Currency: n.Currency, PriceMinor: n.AmountMinor, UpfrontMinor: n.AmountMinor}
			d.MinNights = n.MinNights
		}
		p.Availability = "AVAILABLE"
	}
	p.Cost.Period, p.Cost.Basis = "NIGHTLY", "The lowest open night. The total comes with a quote for your dates."
	if p.Cost.PriceMinor > 0 {
		p.Cost.Lines = []CostLine{{Code: "NIGHT", Label: "One night", AmountMinor: p.Cost.PriceMinor, Recurring: true}}
	}
	// A night that opens again is news for whoever waits for these dates.
	// Nights that only now come into the calendar are not.
	opened := []string{}
	for _, n := range days {
		if n.open() {
			opened = append(opened, n.Day)
		}
	}
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM market_stay_days s JOIN market_properties m ON m.id=s.property_id WHERE m.source='STAY' AND m.listing_id=$1 AND m.version<=$3 AND s.day>=$4::text::date AND (s.available<1 OR s.stop_sell) AND s.day=ANY($2::text[]::date[]))`, x.ListingID, opened, x.CanonicalVersion, today).Scan(&p.Reopened); err != nil {
		return err
	}
	if err := put(ctx, tx, p); err != nil || v.ARI == nil {
		return err
	}
	var id ids.ID
	err := tx.QueryRow(ctx, `SELECT id FROM market_properties WHERE source='STAY' AND listing_id=$1 AND version=$2`, x.ListingID, x.CanonicalVersion).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // a newer statement is known
	}
	if err != nil {
		return err
	}
	raw, err := json.Marshal(days)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM market_stay_days WHERE property_id=$1`, id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO market_stay_days(property_id,day,available,amount_minor,currency,minimum_nights,maximum_nights,stop_sell,closed_to_arrival)
 SELECT $1,d.day,d.available,d.amount_minor,d.currency,coalesce(d.minimum_nights,0),coalesce(d.maximum_nights,0),coalesce(d.stop_sell,false),coalesce(d.closed_to_arrival,false)
 FROM jsonb_to_recordset($2::jsonb) d(day date,available integer,amount_minor bigint,currency text,minimum_nights integer,maximum_nights integer,stop_sell boolean,closed_to_arrival boolean) WHERE d.day>=$3::text::date ON CONFLICT DO NOTHING`, id, raw, today)
	return err
}

// closing are the states in which a booking takes nights from a host.
var closing = []string{"HOLD", "PENDING_APPROVAL", "PENDING_PAYMENT", "CONFIRMED", "CHECKED_IN", "CHECKED_OUT", "COMPLETED", "DISPUTED"}

// onHostBooking remembers which nights of a private host are taken.
func onHostBooking(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	var b struct {
		Booking ids.ID `json:"booking_id"`
		Listing ids.ID `json:"listing_id"`
		Status  string `json:"status"`
		From    string `json:"check_in"`
		To      string `json:"check_out"`
		Version int64  `json:"booking_version"`
	}
	if err := e.DecodePayload(&b); err != nil {
		return events.Permanent(err)
	}
	if b.Booking.IsZero() || b.Listing.IsZero() || day(&b.From) == nil || day(&b.To) == nil || b.To <= b.From {
		return nil
	}
	closes, was := slices.Contains(closing, b.Status), false
	err := tx.QueryRow(ctx, `SELECT closes FROM market_booked_nights WHERE booking_id=$1 AND version<=$2 FOR UPDATE`, b.Booking, b.Version).Scan(&was)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO market_booked_nights(booking_id,listing_id,check_in,check_out,closes,version) VALUES($1,$2,$3::text::date,$4::text::date,$5,$6)
 ON CONFLICT (booking_id) DO UPDATE SET check_in=excluded.check_in,check_out=excluded.check_out,closes=excluded.closes,version=excluded.version,updated_at=now() WHERE excluded.version>=market_booked_nights.version`,
		b.Booking, b.Listing, b.From, b.To, closes, b.Version); err != nil || !was || closes {
		return err
	}
	// The nights are free again: whoever saved these dates hears of it.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('market.property.changes',0))`); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO market_property_changes(property_id,kinds,version,currency,price_minor,price_before,upfront_minor,price_period) SELECT id,'{AVAILABLE_AGAIN}',version,currency,price_minor,price_minor,upfront_minor,price_period FROM market_properties WHERE source='OWNER' AND listing_id=$1 AND state='LIVE'`, b.Listing)
	return err
}

// ---------------------------------------------------------------- my stays

// Stay is one booked stay, at a company or at a private host. A company's
// booking keeps the id of its checkout, a host's that of its transaction.
type Stay struct {
	ID          ids.ID    `json:"id" db:"id"`
	Source      string    `json:"source" db:"source"`
	Title       string    `json:"title" db:"title"`
	PropertyID  *ids.ID   `json:"property_id" db:"property_id"`
	State       string    `json:"state" db:"state"`
	Upcoming    bool      `json:"upcoming" db:"upcoming"`
	DateFrom    *string   `json:"date_from" db:"date_from"`
	DateTo      *string   `json:"date_to" db:"date_to"`
	AmountMinor *int64    `json:"amount_minor" db:"amount_minor"`
	Currency    string    `json:"currency" db:"currency"`
	NextActions []string  `json:"next_actions" db:"next_actions"`
	Version     int64     `json:"version" db:"version"`
	CreatedAt   time.Time `json:"created_at" db:"created_at"`
}

const staysSQL = `WITH s AS (
 SELECT c.id,'STAY'::text AS source,coalesce(p.title,'') AS title,p.id AS property_id,coalesce(c.business_state,c.state) AS state,c.date_from,c.date_to,c.amount_minor,c.currency,'{}'::text[] AS next_actions,c.version,c.created_at,c.state NOT IN ('CANCELLED','EXPIRED','COMPLETED') AS live
 FROM checkouts c LEFT JOIN LATERAL (SELECT m.id,m.title FROM market_properties m JOIN listing_projections l ON l.listing_id=m.listing_id WHERE m.source='STAY' AND l.connection_id=c.connection_id AND (m.listing_id=c.listing_id OR coalesce(c.listing_id,c.connection_id)=c.connection_id) ORDER BY m.id LIMIT 1) p ON true
 WHERE c.account_id=$1 AND c.business_reservation_id IS NOT NULL
 UNION ALL
 SELECT r.id,'OWNER',r.title,(SELECT p.id FROM market_properties p WHERE p.source='OWNER' AND p.listing_id=r.listing_id),r.state,r.starts_at::date,r.ends_at::date,r.amount_minor,r.currency,r.next_actions,r.version,r.created_at,NOT r.state=ANY(` + closed + `)
 FROM market_records r WHERE r.account_id=$1 AND r.family='STAY' AND r.ended_access_at IS NULL)
SELECT id,source,title,property_id,state,(live AND date_to>=current_date) AS upcoming,date_from::text,date_to::text,amount_minor,currency,next_actions,version,created_at FROM s`

func (s *Service) readStays(ctx context.Context, account ids.ID, where string, args ...any) ([]Stay, error) {
	rows, err := s.RT.Pool.Query(ctx, staysSQL+where, append([]any{account}, args...)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByNameLax[Stay])
}

// Stays is the list with a word on how fresh the private hosts' part is.
type Stays struct {
	Items   []Stay `json:"items"`
	Next    string `json:"next_cursor"`
	Current bool   `json:"current"`
}

func (s *Service) stays(ctx context.Context, c *Call) (Stays, error) {
	limit, err := limitOf(c.Q("limit"), 50, 100)
	if err != nil {
		return Stays{}, err
	}
	var before *ids.ID
	if v := c.Q("cursor"); v != "" {
		id, err := ids.ParseV7(v)
		if err != nil {
			return Stays{}, bad("cursor", "This cursor cannot be read.")
		}
		before = &id
	}
	out := Stays{}
	if out.Current, err = s.fresh(ctx, c.Account, false); err != nil {
		return out, err
	}
	out.Items, err = s.readStays(ctx, c.Account, ` WHERE ($2='' OR $2='UPCOMING' AND live AND date_to>=current_date OR $2='PAST' AND NOT (live AND date_to>=current_date)) AND ($3::uuid IS NULL OR id<$3) ORDER BY id DESC LIMIT $4`, c.Q("view"), before, limit+1)
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = out.Items[limit-1].ID.String()
	}
	if out.Items == nil {
		out.Items = []Stay{}
	}
	return out, err
}

// HotelStay is what the hotel says of the booking. The hotel keeps it; a
// request changes nothing until the hotel changes the booking.
type HotelStay struct {
	Property    string         `json:"property_name"`
	State       string         `json:"state"`
	Financial   string         `json:"financial_state"`
	Version     int64          `json:"version"`
	DateFrom    string         `json:"date_from"`
	DateTo      string         `json:"date_to"`
	AmountMinor int64          `json:"amount_minor"`
	Currency    string         `json:"currency"`
	Terms       HotelTerms     `json:"terms"`
	Rooms       []HotelRoom    `json:"rooms"`
	Stays       []HotelPresent `json:"stays"`
	Requests    []StayRequest  `json:"requests"`
	MayAsk      []string       `json:"may_ask"`
	UpdatedAt   time.Time      `json:"updated_at"`
}

// HotelTerms are the rules that were accepted with the booking.
type HotelTerms struct {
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

// HotelRoom is one booked line.
type HotelRoom struct {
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
}

// HotelPresent is one room that the guests moved into.
type HotelPresent struct {
	ID           ids.ID      `json:"id"`
	State        string      `json:"state"`
	Room         string      `json:"room"`
	CheckedInAt  time.Time   `json:"checked_in_at"`
	CheckedOutAt *time.Time  `json:"checked_out_at"`
	DateFrom     string      `json:"date_from"`
	DateTo       string      `json:"date_to"`
	Folio        *HotelFolio `json:"folio"`
}

// HotelFolio is the running bill of one room. What a company pays is counted
// and not shown.
type HotelFolio struct {
	ID              ids.ID        `json:"id"`
	State           string        `json:"state"`
	Currency        string        `json:"currency"`
	Charges         []HotelCharge `json:"charges"`
	TotalMinor      int64         `json:"total_minor"`
	BalanceMinor    *int64        `json:"balance_minor"`
	BilledElsewhere int           `json:"charges_billed_elsewhere"`
	Version         int64         `json:"version"`
}

// HotelCharge is one line of the bill.
type HotelCharge struct {
	ID          ids.ID    `json:"id"`
	Kind        string    `json:"kind"`
	Description string    `json:"description"`
	Quantity    int       `json:"quantity"`
	AmountMinor int64     `json:"amount_minor"`
	Corrects    *ids.ID   `json:"corrects_charge_id"`
	At          time.Time `json:"at"`
}

// StayRequest is what a guest asked, with the hotel's answer.
type StayRequest struct {
	ID               ids.ID         `json:"id"`
	StayID           *ids.ID        `json:"stay_id"`
	Kind             string         `json:"kind"`
	State            string         `json:"state"`
	Statement        string         `json:"statement"`
	Details          map[string]any `json:"details"`
	Answer           string         `json:"answer"`
	OutcomeReference string         `json:"outcome_reference"`
	Version          int64          `json:"version"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
}

// StayView is one stay. hotel is empty for a private host, whose steps are
// under /transactions/{id}.
type StayView struct {
	Stay
	Hotel       *HotelStay `json:"hotel"`
	Transaction *ids.ID    `json:"transaction_id"`
	Current     bool       `json:"current"`
}

type hotelBooking struct{ Org, Connection, Reservation ids.ID }

func (b hotelBooking) path(rest string) string {
	return companyPrefix + "/reservations/" + b.Reservation.String() + rest
}

func (s *Service) hotelBooking(ctx context.Context, q database.Querier, account, id ids.ID) (hotelBooking, error) {
	var b hotelBooking
	err := q.QueryRow(ctx, `SELECT organisation_id,connection_id,business_reservation_id FROM checkouts WHERE id=$1 AND account_id=$2 AND business_reservation_id IS NOT NULL`, id, account).Scan(&b.Org, &b.Connection, &b.Reservation)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("STAY_NOT_FOUND", "This stay is not one of yours.")
	}
	return b, err
}

func (s *Service) stay(ctx context.Context, c *Call) (StayView, error) {
	id, err := c.ID("id")
	if err != nil {
		return StayView{}, err
	}
	current, err := s.fresh(ctx, c.Account, false)
	if err != nil {
		return StayView{}, err
	}
	list, err := s.readStays(ctx, c.Account, ` WHERE id=$2`, id)
	if err != nil {
		return StayView{}, err
	}
	if len(list) == 0 {
		return StayView{}, apperrors.NotFound("STAY_NOT_FOUND", "This stay is not one of yours.")
	}
	out := StayView{Stay: list[0], Current: current}
	if out.Source == "OWNER" {
		out.Transaction = &out.ID
		return out, nil
	}
	b, err := s.hotelBooking(ctx, s.RT.Pool, c.Account, id)
	if err != nil {
		return out, err
	}
	var hotel HotelStay
	err = s.call(ctx, c.Account, b.Org, http.MethodGet, b.path("/guest-view?connection_id="+url.QueryEscape(b.Connection.String())), "", nil, &hotel)
	var e *apperrors.Error
	if errors.As(err, &e) && e.Status >= 500 {
		// The booking is still known while the hotel cannot be reached.
		out.Current = false
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Hotel, out.Current, out.State = &hotel, true, hotel.State
	out.DateFrom, out.DateTo = &hotel.DateFrom, &hotel.DateTo
	return out, nil
}

// StayRequestInput asks the hotel for something. A change of dates names
// date_from and date_to in details, a longer or shorter stay date_to, and
// fewer rooms their number.
type StayRequestInput struct {
	StayID    *ids.ID        `json:"stay_id"`
	Kind      string         `json:"kind" schema:"required,enum=GUEST_DETAILS|ARRIVAL_TIME|SPECIAL_REQUEST|EARLY_CHECK_IN|LATE_CHECK_OUT|ONLINE_CHECK_IN|CHANGE_DATES|CANCEL_ROOMS|EXTEND_STAY|CHANGE_ROOM|LEAVE_EARLY|HOUSEKEEPING|MAINTENANCE|SERVICE|ACCESSIBILITY|MEALS|SPA|LAUNDRY|TRANSFER|TOUR|EVENT|LOST_PROPERTY|INCIDENT|EMERGENCY|CHARGE_QUESTION|OTHER"`
	Statement string         `json:"statement" schema:"required,min=1,max=2000"`
	Details   map[string]any `json:"details"`
}

func (s *Service) askHotel(ctx context.Context, c *Call, in StayRequestInput, key string) (StayRequest, error) {
	var out StayRequest
	b, err := s.ownHotel(ctx, c)
	if err != nil {
		return out, err
	}
	body := map[string]any{"connection_id": b.Connection, "kind": in.Kind, "statement": in.Statement}
	if in.StayID != nil {
		body["stay_id"] = in.StayID
	}
	if in.Details != nil {
		body["details"] = in.Details
	}
	return out, s.call(ctx, c.Account, b.Org, http.MethodPost, b.path("/guest-requests"), key, body, &out)
}

// ownHotel finds the booking of the path. A private host's guest is sent to
// the steps that this host offers.
func (s *Service) ownHotel(ctx context.Context, c *Call) (hotelBooking, error) {
	id, err := c.ID("id")
	if err != nil {
		return hotelBooking{}, err
	}
	b, err := s.hotelBooking(ctx, s.RT.Pool, c.Account, id)
	if err != nil {
		var host bool
		if e := s.RT.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM market_records WHERE id=$1 AND account_id=$2 AND family='STAY' AND ended_access_at IS NULL)`, id, c.Account).Scan(&host); e == nil && host {
			err = apperrors.Conflict("USE_TRANSACTION_ACTIONS", "This stay is with a private host. Use the next_actions of its transaction.")
		}
	}
	return b, err
}

// StayWithdrawal takes a request back while the hotel has not answered it.
type StayWithdrawal struct {
	Version int64 `json:"version" schema:"required,min=1"`
}

func (s *Service) withdrawFromHotel(ctx context.Context, c *Call, in StayWithdrawal, key string) (StayRequest, error) {
	var out StayRequest
	request, err := c.ID("request_id")
	if err != nil {
		return out, err
	}
	b, err := s.ownHotel(ctx, c)
	if err != nil {
		return out, err
	}
	return out, s.call(ctx, c.Account, b.Org, http.MethodPost, b.path("/guest-requests/"+request.String()+"/withdraw"), key, map[string]any{"connection_id": b.Connection, "version": in.Version}, &out)
}

func stayAsked[In any](action string) func(context.Context, pgx.Tx, *Call, In, StayRequest) (Done[StayRequest], error) {
	return func(_ context.Context, _ pgx.Tx, c *Call, _ In, out StayRequest) (Done[StayRequest], error) {
		return done(out, "stay.request_"+action, "stay_request", out.ID, map[string]any{"stay_id": c.Param("id"), "kind": out.Kind, "state": out.State})
	}
}

// onStayRequest tells the guest that the hotel answered. The words are read
// at the hotel.
func (s *Service) onStayRequest(ctx context.Context, tx pgx.Tx, b domainkit.BusinessEvent) error {
	account, ok := s.RT.AccountFromReference(b.Snapshot.CounterpartyReference)
	if !ok || b.Snapshot.SubjectID == nil || b.State == "OPEN" || b.State == "WITHDRAWN" {
		return nil
	}
	var stay ids.ID
	var title string
	err := tx.QueryRow(ctx, `SELECT c.id,coalesce((SELECT m.title FROM market_properties m WHERE m.source='STAY' AND m.organisation_id=c.organisation_id AND m.property_id=c.property_id ORDER BY (m.listing_id=c.listing_id) DESC NULLS LAST,m.id LIMIT 1),'') FROM checkouts c WHERE c.account_id=$1 AND c.business_reservation_id=$2`, account, *b.Snapshot.SubjectID).Scan(&stay, &title)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return raise(ctx, tx, account, "UPDATE", "stay-request:"+b.TargetID.String()+":"+itoa(b.Version), nil, "stay", &stay, title, map[string]any{"request_id": b.TargetID, "request_kind": b.Snapshot.Kind, "state": b.State}, true)
}

func (s *Service) stayRoutes() []Route {
	const tag = "Stays"
	return []Route{
		get("/stays", tag, "My hotel, resort and short-let bookings", s.stays, append([]option{q("view", "UPCOMING or PAST; default all")}, page...)...),
		get("/stays/{id}", tag, "One stay with its rooms, terms, running bill and requests. current says whether the hotel answered just now", s.stay),
		remote(s, "POST", "/stays/{id}/requests", tag, "Ask the hotel for something. hotel.may_ask lists what it takes now. Dates, rooms and payments stay as they are until the hotel changes them", s.askHotel, stayAsked[StayRequestInput]("sent"), created),
		remote(s, "POST", "/stays/{id}/requests/{request_id}/withdraw", tag, "Take a request back that the hotel has not answered", s.withdrawFromHotel, stayAsked[StayWithdrawal]("withdrawn")),
	}
}
