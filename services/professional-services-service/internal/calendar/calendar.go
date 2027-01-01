// Package calendar holds availability, bookings and field visits. The
// database refuses two confirmed bookings of one person or resource, in any
// workspace, so concurrent requests cannot both win a slot.
package calendar

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // zone rules do not depend on the host image

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// BookingChanged announces a confirmed, moved or ended booking.
var BookingChanged = core.Event("professional.booking.changed.v1", "booking", map[string]any{"booking_id": core.UUID, "workspace_id": core.UUID, "mandate_id": core.NUUID, "kind": core.Str, "state": core.Str, "starts_at": core.Time, "ends_at": core.Time})

func init() {
	core.Machine("bookings", "PROPOSED>CONFIRMED,PROPOSED>CANCELLED,CONFIRMED>IN_PROGRESS,CONFIRMED>CANCELLED,CONFIRMED>PROPOSED,CONFIRMED>NO_SHOW,CONFIRMED>COMPLETED,IN_PROGRESS>COMPLETED,IN_PROGRESS>CANCELLED")
}

// Module manages time.
type Module struct{ Engagements *engagements.Module }

// Rule is a weekly working period in a named timezone.
type Rule struct {
	ID           ids.ID   `json:"id"`
	AccountID    ids.ID   `json:"account_id"`
	WorkspaceID  ids.ID   `json:"workspace_id"`
	Weekday      int      `json:"weekday"`
	StartsMinute int      `json:"starts_minute"`
	EndsMinute   int      `json:"ends_minute"`
	Timezone     string   `json:"timezone"`
	Kinds        []string `json:"kinds"`
}

// RuleInput is one weekly period; minutes count from local midnight.
type RuleInput struct {
	Weekday      int      `json:"weekday" schema:"min=0,max=6"`
	StartsMinute int      `json:"starts_minute" schema:"min=0,max=1439"`
	EndsMinute   int      `json:"ends_minute" schema:"required,min=1,max=1440"`
	Kinds        []string `json:"kinds" schema:"enum=CONSULTATION|DOCUMENT_REVIEW|SITE_VISIT|REGISTRY_VISIT|CLOSING,items=5"`
}

// Availability replaces the caller's working hours in this workspace.
type Availability struct {
	Timezone string      `json:"timezone" schema:"required,format=timezone"`
	Rules    []RuleInput `json:"rules" schema:"items=50"`
}

// Rules answers with the stored working hours.
type Rules struct {
	Items []Rule `json:"items"`
}

// Booking is reserved time.
type Booking struct {
	core.Base
	AccountID          ids.ID     `json:"account_id"`
	MandateID          *ids.ID    `json:"mandate_id"`
	RequestID          *ids.ID    `json:"request_id"`
	Kind               string     `json:"kind"`
	Mode               string     `json:"mode"`
	Title              string     `json:"title"`
	StartsAt           time.Time  `json:"starts_at"`
	EndsAt             time.Time  `json:"ends_at"`
	Timezone           string     `json:"timezone"`
	BufferMinutes      int        `json:"buffer_minutes"`
	ResourceIDs        []ids.ID   `json:"resource_ids"`
	Directions         string     `json:"directions"`
	AccessRequirements string     `json:"access_requirements"`
	AttendeeName       string     `json:"attendee_name"`
	AttendeeAuthority  string     `json:"attendee_authority"`
	RepresentativeID   *ids.ID    `json:"representative_id"`
	ContextID          *ids.ID    `json:"context_id"`
	Reschedules        int        `json:"reschedules"`
	Reason             string     `json:"reason"`
	RemindedAt         *time.Time `json:"reminded_at"`
}

// Database timestamps can carry the server's local offset. Keep the
// booking instant independent of the host and the venue zone explicit.
type bookingWire Booking

func (b Booking) wire() bookingWire {
	b.StartsAt, b.EndsAt = b.StartsAt.UTC(), b.EndsAt.UTC()
	return bookingWire(b)
}

func (b Booking) MarshalJSON() ([]byte, error) { return json.Marshal(b.wire()) }

// Detail embeds Booking, so it must also retain its own access records.
func (d Detail) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		bookingWire
		Grants  []VisitGrant  `json:"grants"`
		Records []VisitRecord `json:"records"`
	}{d.Booking.wire(), d.Grants, d.Records})
}

// Input books time. The local clock time and zone decide the instant.
type Input struct {
	AccountID          *ids.ID  `json:"account_id"`
	MandateID          *ids.ID  `json:"mandate_id"`
	RequestID          *ids.ID  `json:"request_id"`
	Kind               string   `json:"kind" schema:"required,enum=CONSULTATION|DOCUMENT_REVIEW|SITE_VISIT|REGISTRY_VISIT|CLOSING|INTERNAL|LEAVE"`
	Mode               string   `json:"mode" schema:"required,enum=IN_PERSON|REMOTE"`
	Title              string   `json:"title" schema:"required,min=3,max=150"`
	LocalStart         string   `json:"local_start" schema:"required,min=16,max=16"`
	Timezone           string   `json:"timezone" schema:"required,format=timezone"`
	Minutes            int      `json:"minutes" schema:"required,min=5,max=20160"`
	BufferMinutes      int      `json:"buffer_minutes" schema:"min=0,max=240"`
	ResourceIDs        []ids.ID `json:"resource_ids" schema:"items=10"`
	Directions         string   `json:"directions" schema:"max=1000"`
	AccessRequirements string   `json:"access_requirements" schema:"max=1000"`
	AttendeeName       string   `json:"attendee_name" schema:"max=150"`
	AttendeeAuthority  string   `json:"attendee_authority" schema:"max=300"`
	RepresentativeID   *ids.ID  `json:"representative_id"`
	ContextID          *ids.ID  `json:"context_id"`
}

// Move reschedules a booking.
type Move struct {
	Version    int64  `json:"version" schema:"required,min=1"`
	LocalStart string `json:"local_start" schema:"required,min=16,max=16"`
	Timezone   string `json:"timezone" schema:"required,format=timezone"`
	Minutes    int    `json:"minutes" schema:"required,min=5,max=20160"`
	Reason     string `json:"reason" schema:"required,min=3,max=500"`
}

// Outcome ends a booking.
type Outcome struct {
	State  string `json:"state" schema:"required,enum=CANCELLED|NO_SHOW|COMPLETED"`
	Reason string `json:"reason" schema:"max=500"`
}

// Instant resolves a local time. A time that a clock change skips is
// refused; one that occurs twice means the first occurrence.
func Instant(local, zone string) (time.Time, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, core.Bad("INVALID_TIMEZONE", "Use an IANA timezone.")
	}
	t, err := time.ParseInLocation("2006-01-02T15:04", local, loc)
	if err != nil {
		return t, core.Bad("INVALID_TIME", "Give the local start as YYYY-MM-DDTHH:MM.")
	}
	if t.Format("2006-01-02T15:04") != local {
		return t, core.Bad("TIME_DOES_NOT_EXIST", "The clocks change over that time. Choose another.")
	}
	if b := t.Add(-time.Hour); b.Format("2006-01-02T15:04") == local {
		t = b
	}
	return t.UTC(), nil
}

func (m *Module) setRules(c *core.C, in Availability) (Rules, error) {
	if _, err := c.Exec(`DELETE FROM availability_rules WHERE workspace_id=$1 AND account_id=$2`, c.P.Workspace, c.P.Account); err != nil {
		return Rules{}, err
	}
	for i, r := range in.Rules {
		if r.EndsMinute <= r.StartsMinute {
			return Rules{}, core.Bad("INVALID_PERIOD", "Rule %d ends before it starts.", i+1)
		}
		if _, err := c.Exec(`INSERT INTO availability_rules(id,account_id,workspace_id,weekday,starts_minute,ends_minute,timezone,kinds) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, ids.New(), c.P.Account, c.P.Workspace, r.Weekday, r.StartsMinute, r.EndsMinute, in.Timezone, append([]string{}, r.Kinds...)); err != nil {
			return Rules{}, err
		}
	}
	return rules(c, c.P.Account)
}

func rules(c *core.C, account ids.ID) (Rules, error) {
	v, err := core.All[Rule](c, `availability_rules WHERE workspace_id=$1 AND account_id=$2 ORDER BY weekday,starts_minute`, c.P.Workspace, account)
	return Rules{Items: v}, err
}

// within checks working hours; without any rules every time is open.
func within(c *core.C, workspace, account ids.ID, kind string, from, to time.Time) error {
	list, err := core.All[Rule](c, `availability_rules WHERE workspace_id=$1 AND account_id=$2`, workspace, account)
	if err != nil || len(list) == 0 || kind == "LEAVE" || kind == "INTERNAL" {
		return err
	}
	for _, r := range list {
		loc, err := time.LoadLocation(r.Timezone)
		if err != nil {
			return err
		}
		a, b := from.In(loc), to.In(loc)
		start := a.Hour()*60 + a.Minute()
		end := start + int(math.Ceil(b.Sub(a).Minutes()))
		if int(a.Weekday()) == r.Weekday && start >= r.StartsMinute && end <= r.EndsMinute && (len(r.Kinds) == 0 || slices.Contains(r.Kinds, kind)) {
			return nil
		}
	}
	return core.Refuse("OUTSIDE_AVAILABILITY", "That time is outside the professional's working hours.")
}

func inWorkspace(c *core.C, account ids.ID) error {
	ok, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, c.P.Workspace, account)
	if err == nil && !ok {
		err = core.Missing("member")
	}
	return err
}

func (m *Module) book(c *core.C, in Input) (Booking, error) {
	b := Booking{Base: c.New("PROPOSED"), AccountID: c.P.Account, MandateID: in.MandateID, RequestID: in.RequestID, Kind: in.Kind, Mode: in.Mode, Title: in.Title, Timezone: in.Timezone, BufferMinutes: in.BufferMinutes, ResourceIDs: in.ResourceIDs, Directions: in.Directions, AccessRequirements: in.AccessRequirements,
		AttendeeName: in.AttendeeName, AttendeeAuthority: in.AttendeeAuthority, RepresentativeID: in.RepresentativeID, ContextID: in.ContextID}
	if in.AccountID != nil {
		b.AccountID = *in.AccountID
	}
	if err := inWorkspace(c, b.AccountID); err != nil {
		return b, err
	}
	var err error
	if b.StartsAt, err = Instant(in.LocalStart, in.Timezone); err != nil {
		return b, err
	}
	b.EndsAt = b.StartsAt.Add(time.Duration(in.Minutes) * time.Minute)
	if b.StartsAt.Before(c.Now().Add(-time.Minute)) {
		return b, core.Bad("IN_THE_PAST", "Choose a time in the future.")
	}
	if in.RepresentativeID != nil {
		if err = inWorkspace(c, *in.RepresentativeID); err != nil {
			return b, err
		}
	}
	for _, r := range in.ResourceIDs {
		if ok, err := c.Exists(`firm_resources WHERE id=$1 AND workspace_id=$2 AND active`, r, c.P.Workspace); err != nil || !ok {
			return b, errors.Join(err, core.Missing("resource"))
		}
	}
	if in.MandateID != nil {
		if _, err = engagements.Active(c, *in.MandateID, false); err != nil {
			return b, err
		}
		if _, err = engagements.MemberOf(c, *in.MandateID, b.AccountID); err != nil {
			return b, err
		}
	} else if in.Kind == "SITE_VISIT" || in.Kind == "REGISTRY_VISIT" || in.Kind == "CLOSING" {
		return b, core.Bad("MANDATE_REQUIRED", "A visit or closing belongs to a mandate.")
	}
	if in.RequestID != nil {
		if _, err = core.Own[engagements.Request](c, "service_requests", "request", *in.RequestID); err != nil {
			return b, err
		}
	}
	if err = within(c, c.P.Workspace, b.AccountID, b.Kind, b.StartsAt, b.EndsAt); err != nil {
		return b, err
	}
	if b, err = core.Insert(c, "bookings", b); err != nil {
		return b, err
	}
	c.Audit("booking.proposed", "booking", b.ID, map[string]any{"kind": b.Kind})
	if b.Kind == "LEAVE" || b.Kind == "INTERNAL" {
		return m.move(c, b, "CONFIRMED", nil)
	}
	return b, m.tell(c, b, "A time is proposed", "proposed")
}

func (m *Module) client(c *core.C, b Booking) (ids.ID, error) {
	var id ids.ID
	_, err := c.Scan([]any{&id}, `SELECT client_id FROM mandates WHERE id=$1 UNION SELECT client_id FROM service_requests WHERE id=$2 LIMIT 1`, b.MandateID, b.RequestID)
	return id, err
}

func (m *Module) tell(c *core.C, b Booking, title, key string) error {
	id, err := m.client(c, b)
	if err != nil || id.IsZero() {
		return err
	}
	return engagements.TellClient(c, id, title, "booking", b.ID, fmt.Sprintf("booking:%s:%s:%d", b.ID, key, b.Version))
}

func (m *Module) move(c *core.C, b Booking, to string, set core.Set) (Booking, error) {
	b, err := core.Transition[Booking](c, "bookings", b.Base, to, set)
	if err != nil {
		return b, err
	}
	c.Audit("booking.state_changed", "booking", b.ID, map[string]any{"to": to})
	return b, c.Emit(BookingChanged, "booking", b.ID, map[string]any{"booking_id": b.ID, "workspace_id": b.WorkspaceID, "mandate_id": b.MandateID, "kind": b.Kind, "state": b.State, "starts_at": b.StartsAt, "ends_at": b.EndsAt})
}

// confirm reserves the slot. Without a client the professional confirms;
// otherwise the client does, because it is their appointment too.
func (m *Module) confirm(c *core.C, _ core.None) (Booking, error) {
	b, err := core.Lock[Booking](c, "bookings", "booking", c.ID("id"))
	if err != nil {
		return b, err
	}
	if id, err := m.client(c, b); err != nil || !id.IsZero() {
		off, e := c.Exists(`clients WHERE id=$1 AND kind<>'PLATFORM' AND email=''`, id)
		if err = errors.Join(err, e); err != nil || !off {
			return b, errors.Join(err, core.Refuse("CLIENT_CONFIRMS", "The client confirms this time."))
		}
	}
	return m.move(c, b, "CONFIRMED", nil)
}

func forParty(c *core.C, p engagements.Party, id ids.ID) (Booking, error) {
	cond, args := p.Match(2)
	managed, _ := p.MatchMandates(2)
	return core.One[Booking](c, "booking", `bookings WHERE id=$1 AND (mandate_id IN (SELECT id FROM mandates WHERE `+managed+`) OR request_id IN (SELECT id FROM service_requests WHERE `+cond+`)) FOR UPDATE`, append([]any{id}, args...)...)
}

// PartyAnswer is a client's answer to a proposed or confirmed time.
type PartyAnswer struct {
	Version      int64  `json:"version" schema:"required,min=1"`
	State        string `json:"state" schema:"required,enum=CONFIRMED|CANCELLED"`
	Reason       string `json:"reason" schema:"max=500"`
	AllowsAccess bool   `json:"allows_access"`
	Scope        string `json:"scope" schema:"max=500"`
}

func (m *Module) partyAnswer(c *core.C, p engagements.Party, in PartyAnswer) (Booking, error) {
	b, err := forParty(c, p, c.ID("id"))
	if err != nil {
		return b, err
	}
	if err = core.Expect(b.Version, in.Version); err != nil {
		return b, err
	}
	if in.State == "CANCELLED" {
		return m.cancel(c, b, in.State, "Client: "+in.Reason)
	}
	if b, err = m.move(c, b, "CONFIRMED", nil); err != nil {
		return b, err
	}
	// Entry to a property is a separate yes from the person who controls it.
	if in.AllowsAccess && b.Kind == "SITE_VISIT" {
		if len(in.Scope) < 3 {
			return b, core.Bad("SCOPE_REQUIRED", "Say which parts of the property may be entered.")
		}
		holder := b.AccountID
		if b.RepresentativeID != nil {
			holder = *b.RepresentativeID
		}
		if _, err = c.Exec(`INSERT INTO visit_grants(id,booking_id,workspace_id,holder_id,scope,granted_by,valid_from,valid_to) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, ids.New(), b.ID, b.WorkspaceID, holder, in.Scope, p.Name(), b.StartsAt.Add(-30*time.Minute), b.EndsAt.Add(30*time.Minute)); err != nil {
			return b, err
		}
		c.Audit("visit.access_granted", "booking", b.ID, map[string]any{"by": p.Name()})
	}
	return b, c.Notify(core.Notice{Kind: "CALENDAR", Account: b.AccountID, Workspace: b.WorkspaceID, Title: "A client confirmed a time", Message: "Open your calendar.", LinkType: "booking", Link: b.ID, Dedupe: fmt.Sprintf("booking-confirmed:%s:%d", b.ID, b.Version)})
}

func (m *Module) cancel(c *core.C, b Booking, to, reason string) (Booking, error) {
	b, err := m.move(c, b, to, core.Set{"reason": reason})
	if err != nil {
		return b, err
	}
	if _, err = c.Exec(`UPDATE visit_grants SET revoked_at=now(),version=version+1,updated_at=now() WHERE booking_id=$1 AND revoked_at IS NULL`, b.ID); err != nil {
		return b, err
	}
	return b, m.tell(c, b, "An appointment changed", "ended")
}

func (m *Module) reschedule(c *core.C, in Move) (Booking, error) {
	b, err := core.Lock[Booking](c, "bookings", "booking", c.ID("id"))
	if err != nil {
		return b, err
	}
	if b.State != "PROPOSED" && b.State != "CONFIRMED" {
		return b, core.Refuse("BOOKING_CLOSED", "This booking can no longer move.")
	}
	at, err := Instant(in.LocalStart, in.Timezone)
	if err != nil {
		return b, err
	}
	end := at.Add(time.Duration(in.Minutes) * time.Minute)
	if at.Before(c.Now()) {
		return b, core.Bad("IN_THE_PAST", "Choose a time in the future.")
	}
	if err = within(c, b.WorkspaceID, b.AccountID, b.Kind, at, end); err != nil {
		return b, err
	}
	// The old access window and the client's confirmation were for the old time.
	if _, err = c.Exec(`UPDATE visit_grants SET revoked_at=now(),version=version+1,updated_at=now() WHERE booking_id=$1 AND revoked_at IS NULL`, b.ID); err != nil {
		return b, err
	}
	set := core.Set{"starts_at": at, "ends_at": end, "timezone": in.Timezone, "reason": in.Reason, "reschedules": b.Reschedules + 1, "reminded_at": nil}
	if b.Kind != "LEAVE" && b.Kind != "INTERNAL" {
		set["state"] = "PROPOSED"
	}
	if b, err = core.Update[Booking](c, "bookings", b.ID, in.Version, set); err != nil {
		return b, err
	}
	c.Audit("booking.rescheduled", "booking", b.ID, map[string]any{"reason": in.Reason})
	return b, m.tell(c, b, "A new time is proposed", "moved")
}

func (m *Module) finish(c *core.C, in Outcome) (Booking, error) {
	b, err := core.Lock[Booking](c, "bookings", "booking", c.ID("id"))
	if err != nil {
		return b, err
	}
	if in.State != "COMPLETED" && len(in.Reason) < 3 {
		return b, core.Bad("REASON_REQUIRED", "Give a reason.")
	}
	if in.State != "CANCELLED" && c.Now().Before(b.StartsAt) {
		return b, core.Refuse("NOT_STARTED", "The booking has not started.")
	}
	return m.cancel(c, b, in.State, in.Reason)
}

// chargeNoShow asks the client to accept a fee that the mandate allows.
func (m *Module) chargeNoShow(c *core.C, _ core.None) (engagements.Change, error) {
	b, err := core.Lock[Booking](c, "bookings", "booking", c.ID("id"))
	if err != nil {
		return engagements.Change{}, err
	}
	if b.MandateID == nil || b.State != "NO_SHOW" {
		return engagements.Change{}, core.Refuse("NO_SHOW_REQUIRED", "Only a missed appointment under a mandate can carry this fee.")
	}
	v, err := engagements.Working(c, *b.MandateID, true)
	if err != nil {
		return engagements.Change{}, err
	}
	fee, _ := v.Terms["no_show_fee_minor"].(float64)
	if fee <= 0 {
		return engagements.Change{}, core.Denied("FEE_NOT_AGREED", "The mandate has no fee for missed appointments.")
	}
	if used, err := c.Exists(`mandate_changes WHERE booking_id=$1 AND state<>'WITHDRAWN'`, b.ID); err != nil || used {
		return engagements.Change{}, errors.Join(err, core.Refuse("ALREADY_PROPOSED", "This fee was already proposed."))
	}
	return m.Engagements.Propose(c, v, engagements.Change{Kind: "NO_SHOW_FEE", Description: "Missed appointment: " + b.Title, AmountMinor: int64(fee), BookingID: &b.ID})
}

// VisitGrant is one permission to enter, for one person and one window.
type VisitGrant struct {
	ID        ids.ID     `json:"id"`
	Version   int64      `json:"version"`
	BookingID ids.ID     `json:"booking_id"`
	HolderID  ids.ID     `json:"holder_id"`
	Scope     string     `json:"scope"`
	GrantedBy string     `json:"granted_by"`
	ValidFrom time.Time  `json:"valid_from"`
	ValidTo   time.Time  `json:"valid_to"`
	UsedAt    *time.Time `json:"used_at"`
	LeftAt    *time.Time `json:"left_at"`
	RevokedAt *time.Time `json:"revoked_at"`
}

// VisitRecord is one append-only fact about a visit.
type VisitRecord struct {
	ID          ids.ID    `json:"id"`
	BookingID   ids.ID    `json:"booking_id"`
	GrantID     *ids.ID   `json:"grant_id"`
	AccountID   ids.ID    `json:"account_id"`
	Kind        string    `json:"kind"`
	Note        string    `json:"note"`
	Consent     bool      `json:"consent"`
	Latitude    *float64  `json:"latitude"`
	Longitude   *float64  `json:"longitude"`
	EvidenceIDs []ids.ID  `json:"evidence_ids"`
	RecordedAt  time.Time `json:"recorded_at"`
	CreatedAt   time.Time `json:"created_at"`
}

// VisitInput records an event of a visit. Coordinates are rounded to about
// a hundred metres: they support attendance, they do not track a person.
type VisitInput struct {
	Kind        string     `json:"kind" schema:"required,enum=CHECK_IN|CHECK_OUT|DELAY|NO_ACCESS|SAFETY|NOTE"`
	Note        string     `json:"note" schema:"max=2000"`
	Consent     bool       `json:"consent"`
	Latitude    *float64   `json:"latitude"`
	Longitude   *float64   `json:"longitude"`
	EvidenceIDs []ids.ID   `json:"evidence_ids" schema:"items=30"`
	RecordedAt  *time.Time `json:"recorded_at"`
}

func (m *Module) checkFiles(c *core.C, in VisitInput) (core.None, error) {
	if len(in.EvidenceIDs) == 0 {
		return core.None{}, nil
	}
	return core.None{}, c.E.RT.VerifyEvidence(c, c.P.Account, in.EvidenceIDs)
}

func (m *Module) record(c *core.C, in VisitInput, _ core.None) (VisitRecord, error) {
	b, err := core.Lock[Booking](c, "bookings", "booking", c.ID("id"))
	if err != nil {
		return VisitRecord{}, err
	}
	who := b.AccountID
	if b.RepresentativeID != nil {
		who = *b.RepresentativeID
	}
	if who != c.P.Account {
		return VisitRecord{}, core.Denied("NOT_ASSIGNED", "Only the person assigned to this visit records it.")
	}
	if in.Latitude != nil || in.Longitude != nil {
		if !in.Consent || in.Latitude == nil || in.Longitude == nil || math.Abs(*in.Latitude) > 90 || math.Abs(*in.Longitude) > 180 {
			return VisitRecord{}, core.Bad("INVALID_LOCATION", "A location needs your consent and valid coordinates.")
		}
	}
	at := c.Now()
	if in.RecordedAt != nil { // an offline draft may be older, never newer
		if in.RecordedAt.After(at) || in.RecordedAt.Before(b.StartsAt.Add(-time.Hour)) || at.Sub(*in.RecordedAt) > 72*time.Hour {
			return VisitRecord{}, core.Bad("INVALID_TIME", "An offline record must be from this visit and at most 72 hours old.")
		}
		at = *in.RecordedAt
	}
	var grant *ids.ID
	if in.Kind == "CHECK_IN" || in.Kind == "CHECK_OUT" {
		if b.MandateID == nil {
			return VisitRecord{}, core.Refuse("NOT_A_VISIT", "This booking is not a visit under a mandate.")
		}
		v, err := engagements.Active(c, *b.MandateID, false)
		if err != nil {
			return VisitRecord{}, err
		}
		if b.Kind == "SITE_VISIT" {
			g, err := core.All[VisitGrant](c, `visit_grants WHERE booking_id=$1 AND holder_id=$2 AND revoked_at IS NULL FOR UPDATE`, b.ID, c.P.Account)
			if err != nil {
				return VisitRecord{}, err
			}
			if len(g) == 0 || at.Before(g[0].ValidFrom) || at.After(g[0].ValidTo) && in.Kind == "CHECK_IN" {
				return VisitRecord{}, core.Denied("ACCESS_NOT_GRANTED", "There is no current permission to enter.")
			}
			if (in.Kind == "CHECK_IN") != (g[0].UsedAt == nil) || g[0].LeftAt != nil {
				return VisitRecord{}, core.Refuse("ACCESS_USED", "This permission was already used.")
			}
			col := "used_at"
			if in.Kind == "CHECK_OUT" {
				col = "left_at"
			}
			if _, err = c.Exec(`UPDATE visit_grants SET `+col+`=$2,version=version+1,updated_at=now() WHERE id=$1`, g[0].ID, at); err != nil {
				return VisitRecord{}, err
			}
			grant = &g[0].ID
		}
		if in.Kind == "CHECK_IN" {
			e, err := credentials.Eligible(c, v.LeadID, v.Service, v.Jurisdiction, true)
			if err = errors.Join(err, e.Err()); err != nil {
				return VisitRecord{}, err
			}
			if b, err = m.move(c, b, "IN_PROGRESS", nil); err != nil {
				return VisitRecord{}, err
			}
		} else if b, err = m.move(c, b, "COMPLETED", nil); err != nil {
			return VisitRecord{}, err
		}
	} else if in.Note == "" {
		return VisitRecord{}, core.Bad("NOTE_REQUIRED", "Describe what happened.")
	}
	round := func(v *float64) *float64 {
		if v == nil {
			return nil
		}
		r := math.Round(*v*1000) / 1000
		return &r
	}
	r, err := core.Insert(c, "visit_records", VisitRecord{ID: ids.New(), BookingID: b.ID, GrantID: grant, AccountID: c.P.Account, Kind: in.Kind, Note: in.Note, Consent: in.Consent, Latitude: round(in.Latitude), Longitude: round(in.Longitude), EvidenceIDs: in.EvidenceIDs, RecordedAt: at})
	if err != nil {
		return r, err
	}
	c.Audit("visit."+strings.ToLower(in.Kind), "booking", b.ID, nil)
	switch in.Kind {
	case "DELAY", "NO_ACCESS":
		return r, m.tell(c, b, map[string]string{"DELAY": "Your visit is delayed", "NO_ACCESS": "The professional could not get in"}[in.Kind], r.ID.String())
	case "SAFETY":
		var lead ids.ID
		if _, err = c.Scan([]any{&lead}, `SELECT account_id FROM workspace_memberships WHERE workspace_id=$1 AND state='ACTIVE' ORDER BY ($2=ANY(roles)) DESC,created_at LIMIT 1`, b.WorkspaceID, core.RoleProprietor); err != nil {
			return r, err
		}
		return r, c.Notify(core.Notice{Kind: "SAFETY", Account: lead, Workspace: b.WorkspaceID, Urgent: true, Title: "Safety report from a visit", Message: "Contact your colleague now, then open the visit.", LinkType: "booking", Link: b.ID, Dedupe: "safety:" + r.ID.String()})
	}
	return r, nil
}

// Detail is a booking with its access and history.
type Detail struct {
	Booking
	Grants  []VisitGrant  `json:"grants"`
	Records []VisitRecord `json:"records"`
}

func (m *Module) detail(c *core.C) (Detail, error) {
	b, err := core.Own[Booking](c, "bookings", "booking", c.ID("id"))
	d := Detail{Booking: b}
	if err != nil {
		return d, err
	}
	if d.Grants, err = core.All[VisitGrant](c, `visit_grants WHERE booking_id=$1 ORDER BY id DESC LIMIT 50`, b.ID); err != nil {
		return d, err
	}
	d.Records, err = core.All[VisitRecord](c, `visit_records WHERE booking_id=$1 ORDER BY id LIMIT 200`, b.ID)
	return d, err
}

// Resource is equipment, a room or a vehicle that can be booked.
type Resource struct {
	ID          ids.ID `json:"id"`
	Version     int64  `json:"version"`
	WorkspaceID ids.ID `json:"workspace_id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Active      bool   `json:"active"`
}

// ResourceInput adds a resource.
type ResourceInput struct {
	Name string `json:"name" schema:"required,min=2,max=120"`
	Kind string `json:"kind" schema:"required,enum=ROOM|VEHICLE|EQUIPMENT|INSTRUMENT"`
}

// Busy is committed time without a reason or a place.
type Busy struct {
	SubjectID ids.ID    `json:"subject_id"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
}

// BusyTimes is a bounded list.
type BusyTimes struct {
	Items []Busy `json:"items"`
}

func period(c *core.C) (time.Time, time.Time, error) {
	from, e1 := time.Parse(time.RFC3339, c.Query("from"))
	to, e2 := time.Parse(time.RFC3339, c.Query("to"))
	if e1 != nil || e2 != nil || !to.After(from) || to.Sub(from) > 100*24*time.Hour {
		return from, to, apperrors.InvalidRequest("from and to must be RFC 3339 times at most 100 days apart.")
	}
	return from, to, nil
}

// List is the calendar of a period.
type List struct {
	Items []Booking `json:"items"`
}

// Routes declares the calendar API.
func (m *Module) Routes() []core.Route {
	from, to := core.Q("from", "Start of the period, RFC 3339."), core.Q("to", "End of the period, RFC 3339.")
	own := core.Tagged("Calendar and visits",
		core.Get("/availability", "calendar.view", "My working hours in this workspace", func(c *core.C) (Rules, error) { return rules(c, c.P.Account) }),
		core.Put("/availability", "calendar.manage", "Replace my working hours", m.setRules),
		core.Get("/bookings", "calendar.view", "The calendar of a period", func(c *core.C) (List, error) {
			a, b, err := period(c)
			if err != nil {
				return List{}, err
			}
			v, err := core.All[Booking](c, `bookings WHERE workspace_id=$1 AND starts_at<$3 AND ends_at>$2 AND ($4 OR account_id=$5 OR representative_id=$5) ORDER BY starts_at,id LIMIT 1000`, c.P.Workspace, a, b, c.P.Can("engagement.view_all"), c.P.Account)
			return List{Items: v}, err
		}, from, to),
		core.Get("/bookings/{id}", "calendar.view", "One booking with access and visit history", m.detail),
		core.Post("/bookings", "calendar.manage", "Propose a time, or block it for leave or internal work", m.book, core.Status(201)),
		core.Post("/bookings/{id}/confirm", "calendar.manage", "Confirm a time that no client has to confirm", m.confirm),
		core.Post("/bookings/{id}/reschedule", "calendar.manage", "Propose another time; earlier access permission ends", m.reschedule),
		core.Post("/bookings/{id}/finish", "calendar.manage", "Cancel, complete or mark as missed", m.finish),
		core.Post("/bookings/{id}/no-show-fee", "calendar.manage", "Ask the client to accept the agreed fee for a missed appointment", m.chargeNoShow, core.Status(201)),
		core.PostX("/bookings/{id}/visit", "calendar.manage", "Check in or out, or record a delay, lack of access or a safety problem", m.checkFiles, m.record, core.Status(201)),
		core.Get("/bookings/busy", "calendar.view", "Committed time of colleagues and resources, without details", func(c *core.C) (BusyTimes, error) {
			a, b, err := period(c)
			if err != nil {
				return BusyTimes{}, err
			}
			v, err := core.All[Busy](c, `busy_slots WHERE starts_at<$3 AND ends_at>$2 AND subject_id IN (SELECT account_id FROM workspace_memberships WHERE workspace_id=$1 AND state='ACTIVE' UNION SELECT id FROM firm_resources WHERE workspace_id=$1) ORDER BY starts_at LIMIT 2000`, c.P.Workspace, a, b)
			return BusyTimes{Items: v}, err
		}, from, to),
		core.Get("/resources", "calendar.view", "Rooms, vehicles and instruments", func(c *core.C) (core.Page[Resource], error) {
			return core.List[Resource](c, "firm_resources", "workspace_id=$1", c.P.Workspace)
		}, core.Paging()),
		core.Post("/resources", "calendar.manage", "Add a resource", func(c *core.C, in ResourceInput) (Resource, error) {
			return core.Insert(c, "firm_resources", Resource{ID: ids.New(), WorkspaceID: c.P.Workspace, Name: in.Name, Kind: in.Kind, Active: true})
		}, core.Status(201)),
	)
	client := slices.Concat(
		engagements.Reads("/bookings", "My appointments with professionals", func(c *core.C, p engagements.Party) (core.Page[Booking], error) {
			cond, args := p.Match(1)
			managed, _ := p.MatchMandates(1)
			return core.List[Booking](c, "bookings", `mandate_id IN (SELECT id FROM mandates WHERE `+managed+`) OR request_id IN (SELECT id FROM service_requests WHERE `+cond+`)`, args...)
		}, core.Paging()),
		engagements.Both("/bookings/{id}/answer", "Confirm or cancel a time, and permit entry for a visit", m.partyAnswer),
	)
	return append(own, core.Tagged("Clients of professionals", client...)...)
}

// Ended cancels what is still planned when a mandate ends.
func (m *Module) Ended(c *core.C, v engagements.Mandate) error {
	list, err := core.All[Booking](c, `bookings WHERE mandate_id=$1 AND state IN ('PROPOSED','CONFIRMED') ORDER BY id FOR UPDATE`, v.ID)
	for _, b := range list {
		if err == nil {
			_, err = m.cancel(c, b, "CANCELLED", "The mandate ended.")
		}
	}
	return err
}

// Sweep reminds people a day ahead.
func (m *Module) Sweep(c *core.C) error {
	return c.InTx(func() error {
		list, err := core.All[Booking](c, `bookings WHERE state='CONFIRMED' AND reminded_at IS NULL AND kind NOT IN ('LEAVE','INTERNAL') AND starts_at BETWEEN $1 AND $1::timestamptz+interval '24 hours' ORDER BY starts_at LIMIT 200 FOR UPDATE SKIP LOCKED`, c.Now())
		if err != nil {
			return err
		}
		for _, b := range list {
			if b, err = core.Update[Booking](c, "bookings", b.ID, b.Version, core.Set{"reminded_at": c.Now()}); err != nil {
				return err
			}
			if err = errors.Join(m.tell(c, b, "Reminder: you have an appointment soon", "reminder"), c.Notify(core.Notice{Kind: "CALENDAR", Account: b.AccountID, Workspace: b.WorkspaceID, Title: "Reminder: an appointment is coming up", Message: "Open your calendar.", LinkType: "booking", Link: b.ID, Dedupe: fmt.Sprintf("booking-reminder:%s:%d", b.ID, b.Version)})); err != nil {
				return err
			}
		}
		return nil
	})
}

// Leave reserves approved absence; a confirmed appointment in that period
// must be moved first.
func (m *Module) Leave(c *core.C, account ids.ID, from, to time.Time) (ids.ID, error) {
	b, err := core.Insert(c, "bookings", Booking{Base: c.New("PROPOSED"), AccountID: account, Kind: "LEAVE", Mode: "REMOTE", Title: "Leave", StartsAt: from, EndsAt: to, Timezone: "UTC", ResourceIDs: []ids.ID{}})
	if err == nil {
		b, err = m.move(c, b, "CONFIRMED", nil)
	}
	return b.ID, err
}

// EndLeave frees reserved absence.
func (m *Module) EndLeave(c *core.C, id ids.ID) error {
	b, err := core.One[Booking](c, "booking", `bookings WHERE id=$1 AND kind='LEAVE' FOR UPDATE`, id)
	if err == nil {
		_, err = m.move(c, b, "CANCELLED", core.Set{"reason": "Leave cancelled"})
	}
	return err
}
