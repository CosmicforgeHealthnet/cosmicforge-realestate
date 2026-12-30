package market

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// CompanyConsumer is the durable consumer of company market offers.
const CompanyConsumer = "marketplace-service-company-offers"

// CompanyEvents are the consumed company offer events.
var CompanyEvents = []string{"market.offer.updated.v1"}

// place is one offered place in Marketplace's own terms.
type place struct {
	Source, OrganisationName, State                 string
	Listing                                         ids.ID
	Property, Unit, Organisation, Development       *ids.ID
	Version                                         int64
	Occurred                                        time.Time
	Journey, Deal, Category, PropertyType           string
	Title, Description, City, Region, Country, Area string
	Latitude, Longitude                             *float64
	Bedrooms, Bathrooms                             *int
	FloorArea, LandArea                             *float64
	Cost                                            Cost
	Features                                        []string
	Furnishing, TitleDocument, PermittedUse         string
	Pets, Fenced                                    *bool
	Parking, Guests, MinTerm                        *int
	Stage, Phase                                    string
	Completion, AvailableFrom                       *string
	Availability                                    string
	Confirmed                                       *time.Time
	Verified                                        bool
	VerifiedAt, VerifiedUntil                       *time.Time
	VerificationLevel                               string
	Published                                       *time.Time
	Cover                                           *ids.ID
	// Reopened says that nights came free which were taken before.
	Reopened bool
	Detail   Detail
}

// Detail is the public part of a place that nobody filters by.
type Detail struct {
	Media          []Medium       `json:"media"`
	Features       []Feature      `json:"features"`
	Rules          string         `json:"rules,omitempty"`
	Highlights     []string       `json:"highlights,omitempty"`
	UnitLabel      string         `json:"unit_label,omitempty"`
	Terms          map[string]any `json:"terms,omitempty"`
	PaymentPlan    any            `json:"payment_plan,omitempty"`
	JointVenture   bool           `json:"accepts_joint_venture,omitempty"`
	LegalReview    any            `json:"legal_review,omitempty"`
	Cost           Cost           `json:"cost"`
	PricingVersion *ids.ID        `json:"pricing_version_id,omitempty"`
	Negotiable     bool           `json:"negotiable"`
	InstantBook    *bool          `json:"instant_book,omitempty"`
	CheckIn        string         `json:"check_in_time,omitempty"`
	CheckOut       string         `json:"check_out_time,omitempty"`
	MinNights      int            `json:"minimum_nights,omitempty"`
	FitOut         string         `json:"fit_out,omitempty"`
}

// Medium is one photograph, plan or film of a place.
type Medium struct {
	ID       ids.ID `json:"media_id"`
	Position int    `json:"position"`
	Cover    bool   `json:"is_cover"`
	Kind     string `json:"kind,omitempty"`
	Text     string `json:"alternative_text,omitempty"`
}

// Feature is one property feature as its owner stated it.
type Feature struct {
	Key      string `json:"key"`
	Category string `json:"category,omitempty"`
	Value    string `json:"value,omitempty"`
}

// CostLine is one amount that a customer pays.
type CostLine struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	AmountMinor int64  `json:"amount_minor"`
	Refundable  bool   `json:"refundable"`
	Recurring   bool   `json:"recurring"`
	Optional    bool   `json:"optional"`
}

// Cost says what a place costs. Unknown charges are named; amounts of
// different currencies are never added.
type Cost struct {
	Currency          string     `json:"currency"`
	PriceMinor        int64      `json:"price_minor"`
	Period            string     `json:"period"`
	MonthlyMinor      *int64     `json:"monthly_equivalent_minor"`
	UpfrontMinor      int64      `json:"due_before_start_minor"`
	RefundableMinor   int64      `json:"refundable_minor"`
	RecurringMinor    int64      `json:"recurring_per_period_minor"`
	Lines             []CostLine `json:"lines"`
	UndisclosedOrOpen []string   `json:"unknown_charges"`
	Basis             string     `json:"basis"`
}

var periodMonths = map[string]int64{"MONTHLY": 1, "QUARTERLY": 3, "BIANNUAL": 6, "ANNUAL": 12}

func (c *Cost) finish() {
	if n := periodMonths[c.Period]; n > 0 && c.PriceMinor > 0 {
		m := c.PriceMinor / n
		if c.PriceMinor%n*2 >= n {
			m++
		}
		c.MonthlyMinor = &m
	}
	if c.Lines == nil {
		c.Lines = []CostLine{}
	}
	if c.UndisclosedOrOpen == nil {
		c.UndisclosedOrOpen = []string{}
	}
}

// ---------------------------------------------------------------- owners

type ownerSnapshot struct {
	Listing     ids.ID   `json:"listing_id"`
	Property    ids.ID   `json:"property_id"`
	Unit        *ids.ID  `json:"unit_id"`
	UnitLabel   *string  `json:"unit_label"`
	Version     int64    `json:"version_no"`
	Transaction string   `json:"transaction_type"`
	Category    string   `json:"category"`
	Type        string   `json:"property_type"`
	Title       string   `json:"title"`
	Description *string  `json:"description"`
	Bedrooms    *int     `json:"bedrooms"`
	Bathrooms   *int     `json:"bathrooms"`
	Floor       *float64 `json:"floor_area_sqm"`
	City        string   `json:"city"`
	Region      string   `json:"state_region"`
	Country     string   `json:"country_code"`
	Area        *string  `json:"area_label"`
	Latitude    *float64 `json:"latitude"`
	Longitude   *float64 `json:"longitude"`
	Details     struct {
		Furnishing   string   `json:"furnishing"`
		MinTerm      *int     `json:"min_term_months"`
		Pets         *bool    `json:"pets_allowed"`
		Parking      *int     `json:"parking_spaces"`
		Title        string   `json:"title_document_type"`
		Guests       *int     `json:"max_guests"`
		MinNights    int      `json:"min_nights"`
		CheckIn      string   `json:"check_in_time"`
		CheckOut     string   `json:"check_out_time"`
		Rules        string   `json:"house_rules"`
		InstantBook  *bool    `json:"instant_book"`
		PermittedUse string   `json:"permitted_use"`
		FitOut       string   `json:"fit_out"`
		Fenced       *bool    `json:"fenced"`
		Highlights   []string `json:"highlights"`
	} `json:"details"`
	Features []struct {
		Key      string  `json:"key"`
		Category string  `json:"category"`
		Value    *string `json:"value"`
	} `json:"features"`
	Media []struct {
		ID       ids.ID `json:"media_id"`
		Position int    `json:"position"`
		Cover    bool   `json:"is_cover"`
		Status   string `json:"media_status"`
	} `json:"media"`
	Pricing *struct {
		ID         ids.ID `json:"pricing_version_id"`
		Currency   string `json:"currency"`
		Amount     int64  `json:"base_amount_minor"`
		Period     string `json:"base_period"`
		Cycle      string `json:"payment_cycle"`
		Negotiable bool   `json:"negotiable"`
	} `json:"pricing"`
	Cost *struct {
		Lines []struct {
			Code       string `json:"code"`
			Label      string `json:"label"`
			Amount     int64  `json:"amount_minor"`
			Refundable bool   `json:"refundable"`
			Timing     string `json:"timing"`
		} `json:"lines"`
		Optional []struct {
			Code   string `json:"code"`
			Label  string `json:"label"`
			Amount int64  `json:"amount_minor"`
		} `json:"optional_lines"`
		Upfront     int64    `json:"upfront_total_minor"`
		Refundable  int64    `json:"refundable_total_minor"`
		Recurring   int64    `json:"recurring_per_cycle_minor"`
		Assumptions []string `json:"assumptions"`
	} `json:"all_in_cost"`
	Availability *struct {
		Status    string     `json:"status"`
		From      *string    `json:"available_from"`
		Confirmed *time.Time `json:"last_confirmed_at"`
	} `json:"availability"`
	Verified bool   `json:"authority_verified"`
	Level    string `json:"verification_level"`
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ownerPlace(o ownerSnapshot, status string, at time.Time) place {
	p := place{Source: "OWNER", State: "LIVE", Listing: o.Listing, Property: &o.Property, Unit: o.Unit, Version: o.Version, Occurred: at, Category: o.Category, PropertyType: o.Type,
		Title: o.Title, Description: text(o.Description), City: o.City, Region: o.Region, Country: o.Country, Area: text(o.Area), Latitude: o.Latitude, Longitude: o.Longitude,
		Bedrooms: o.Bedrooms, Bathrooms: o.Bathrooms, FloorArea: o.Floor, Furnishing: o.Details.Furnishing, TitleDocument: o.Details.Title, PermittedUse: o.Details.PermittedUse,
		Pets: o.Details.Pets, Fenced: o.Details.Fenced, Parking: o.Details.Parking, Guests: o.Details.Guests, MinTerm: o.Details.MinTerm, Availability: "UNKNOWN",
		Verified: o.Verified, VerificationLevel: o.Level, Published: &at}
	if status != "PUBLISHED" {
		p.State = "PAUSED"
		if status != "PAUSED" {
			p.State = "ENDED"
		}
	}
	p.Deal = map[string]string{"RENT_LONG_TERM": "RENT", "SALE": "SALE", "SHORT_LET": "SHORT_LET", "COMMERCIAL_LEASE": "COMMERCIAL_LEASE", "LAND_LEASE": "LAND_LEASE"}[o.Transaction]
	if p.Deal == "SALE" && o.Category == "LAND" {
		p.Deal = "LAND_SALE"
	}
	if o.Category == "LAND" && p.FloorArea != nil {
		p.LandArea, p.FloorArea = p.FloorArea, nil
	}
	p.Journey = journeyOf(p.Deal, p.Category, p.PropertyType)
	d := &p.Detail
	d.Rules, d.Highlights, d.UnitLabel, d.InstantBook, d.CheckIn, d.CheckOut, d.MinNights, d.FitOut = o.Details.Rules, o.Details.Highlights, text(o.UnitLabel), o.Details.InstantBook, o.Details.CheckIn, o.Details.CheckOut, o.Details.MinNights, o.Details.FitOut
	for _, f := range o.Features {
		p.feature(Feature{Key: f.Key, Category: f.Category, Value: text(f.Value)})
	}
	for _, m := range o.Media {
		if m.Status == "READY" {
			d.Media = append(d.Media, Medium{ID: m.ID, Position: m.Position, Cover: m.Cover})
		}
	}
	if x := o.Availability; x != nil {
		p.Availability, p.AvailableFrom, p.Confirmed = x.Status, x.From, x.Confirmed
	}
	if x := o.Pricing; x != nil {
		d.PricingVersion, d.Negotiable = &x.ID, x.Negotiable
		c := Cost{Currency: x.Currency, PriceMinor: x.Amount, Period: map[string]string{"MONTH": "MONTHLY", "YEAR": "ANNUAL", "NIGHT": "NIGHTLY", "TOTAL": "ONE_TIME"}[x.Period], Basis: "The owner's price list for the usual term."}
		if y := o.Cost; y != nil {
			c.UpfrontMinor, c.RefundableMinor, c.RecurringMinor = y.Upfront, y.Refundable, y.Recurring
			for _, l := range y.Lines {
				c.Lines = append(c.Lines, CostLine{Code: l.Code, Label: l.Label, AmountMinor: l.Amount, Refundable: l.Refundable, Recurring: l.Timing == "RECURRING"})
			}
			for _, l := range y.Optional {
				c.Lines = append(c.Lines, CostLine{Code: l.Code, Label: l.Label, AmountMinor: l.Amount, Optional: true})
			}
			if len(y.Assumptions) > 0 {
				c.Basis = strings.Join(y.Assumptions, " ")
			}
		}
		p.Cost = c
	}
	return p
}

func (p *place) feature(f Feature) {
	p.Detail.Features = append(p.Detail.Features, f)
	if f.Value == "false" || f.Value == "none" {
		return
	}
	key := strings.ToLower(f.Key)
	if key != "" && !slices.Contains(p.Features, key) {
		p.Features = append(p.Features, key)
	}
}

func journeyOf(deal, category, kind string) string {
	switch deal {
	case "SHORT_LET":
		return "SHORT_LET"
	case "HOSPITALITY":
		if slices.Contains([]string{"SHORT_LET", "SHORT_LET_APARTMENT", "SERVICED_APARTMENT", "VACATION_HOME", "VILLA"}, kind) {
			return "SHORT_LET"
		}
		return "HOTELS_AND_RESORTS"
	case "OFF_PLAN":
		return "NEW_DEVELOPMENTS"
	case "LAND_LEASE", "LAND_SALE":
		return "LAND"
	case "COMMERCIAL_LEASE":
		return "COMMERCIAL"
	case "SALE":
		if category == "COMMERCIAL" {
			return "COMMERCIAL"
		}
		return "BUY"
	}
	return "RENT"
}

// OnOwnerListing keeps a place in step with the owner's listing event. The
// caller has checked the producer and the shape of the event.
func OnOwnerListing(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	var in struct {
		Listing  ids.ID          `json:"listing_id"`
		Status   string          `json:"status"`
		Version  int64           `json:"version_no"`
		At       time.Time       `json:"occurred_at"`
		Snapshot json.RawMessage `json:"snapshot"`
	}
	if err := e.DecodePayload(&in); err != nil {
		return events.Permanent(err)
	}
	if in.Status == "PUBLISHED" && len(in.Snapshot) > 0 && string(in.Snapshot) != "null" {
		var o ownerSnapshot
		if err := json.Unmarshal(in.Snapshot, &o); err != nil || o.Listing != in.Listing || o.Pricing == nil || o.Transaction == "" {
			// An older or partial statement is read again at the origin.
			return nil
		}
		return put(ctx, tx, ownerPlace(o, in.Status, in.At))
	}
	if in.Status == "PUBLISHED" {
		return nil
	}
	return setState(ctx, tx, "OWNER", in.Listing, in.Status, in.Version, in.At)
}

// setState hides a place whose origin paused or ended it.
func setState(ctx context.Context, tx pgx.Tx, source string, listing ids.ID, status string, version int64, at time.Time) error {
	state := "PAUSED"
	if !slices.Contains([]string{"PAUSED", "DRAFT", "READY_FOR_REVIEW", "IN_REVIEW"}, status) {
		state = "ENDED"
	}
	_, err := tx.Exec(ctx, `UPDATE market_properties SET state=$3,hidden_reason=$4,version=greatest(version,$5),occurred_at=$6,updated_at=now() WHERE source=$1 AND listing_id=$2 AND (version<$5 OR version=$5 AND occurred_at<$6)`, source, listing, state, status, version, at)
	return err
}

// ---------------------------------------------------------------- companies

// OnCompanyOffer keeps a place in step with a company's market offer.
func OnCompanyOffer(ctx context.Context, tx pgx.Tx, e events.Envelope, b domainkit.BusinessEvent) error {
	x := b.Snapshot
	if b.TargetID.ValidateV7() != nil || b.OrganisationID.ValidateV7() != nil || b.Version < 1 {
		return events.Permanent(errors.New("invalid company offer payload"))
	}
	if b.State != "PUBLISHED" {
		return setState(ctx, tx, "COMPANY", b.TargetID, b.State, b.Version, e.OccurredAt)
	}
	p, ok := companyPlace(b.OrganisationID, b.TargetID, b.Version, e.OccurredAt, x.Kind, x.Title, x.ScopeID, x.SubjectID, x.AmountMinor, x.Currency, x.Attributes)
	if !ok {
		return events.Permanent(errors.New("incomplete company offer payload"))
	}
	return put(ctx, tx, p)
}

func companyPlace(org, offer ids.ID, version int64, at time.Time, kind, title string, scope ids.ID, unit *ids.ID, amount *int64, currency *string, m map[string]any) (place, bool) {
	raw, _ := json.Marshal(m)
	var a struct {
		Description  string         `json:"description"`
		Category     string         `json:"category"`
		Type         string         `json:"property_type"`
		Bedrooms     *int           `json:"bedrooms"`
		Bathrooms    *int           `json:"bathrooms"`
		Floor        *float64       `json:"floor_area_sqm"`
		Land         *float64       `json:"land_area_sqm"`
		City         string         `json:"city"`
		Region       string         `json:"state_region"`
		Country      string         `json:"country_code"`
		Area         string         `json:"area_label"`
		Latitude     *float64       `json:"latitude"`
		Longitude    *float64       `json:"longitude"`
		Features     []any          `json:"features"`
		Media        []any          `json:"media"`
		Terms        map[string]any `json:"terms"`
		From         *string        `json:"available_from"`
		Availability string         `json:"availability"`
		UnitLabel    string         `json:"unit_label"`
		Phase        string         `json:"phase"`
		Stage        string         `json:"stage"`
		Completion   *string        `json:"completion_on"`
		Plan         any            `json:"payment_plan"`
		Joint        bool           `json:"accepts_joint_venture"`
		Organisation string         `json:"organisation_name"`
		Verified     bool           `json:"authority_verified"`
		VerifiedAt   *time.Time     `json:"authority_verified_at"`
		Until        *time.Time     `json:"authority_expires_at"`
		Review       map[string]any `json:"legal_review"`
		Published    *time.Time     `json:"published_at"`
		Site         *ids.ID        `json:"site_property_id"`
	}
	if json.Unmarshal(raw, &a) != nil || amount == nil || currency == nil || title == "" {
		return place{}, false
	}
	p := place{Source: "COMPANY", State: "LIVE", Listing: offer, Property: &scope, Unit: unit, Organisation: &org, OrganisationName: a.Organisation, Version: version, Occurred: at, Deal: kind, Category: a.Category, PropertyType: a.Type,
		Title: title, Description: a.Description, City: a.City, Region: a.Region, Country: a.Country, Area: a.Area, Latitude: a.Latitude, Longitude: a.Longitude, Bedrooms: a.Bedrooms, Bathrooms: a.Bathrooms,
		FloorArea: a.Floor, LandArea: a.Land, Phase: a.Phase, Stage: a.Stage, Completion: day(a.Completion), AvailableFrom: day(a.From), Availability: a.Availability, Confirmed: &at,
		Verified: a.Verified, VerifiedAt: a.VerifiedAt, VerifiedUntil: a.Until, Published: a.Published}
	if p.Availability == "" {
		p.Availability = "AVAILABLE"
	}
	if p.Category == "" {
		p.Category = map[string]string{"LAND_SALE": "LAND", "LAND_LEASE": "LAND", "COMMERCIAL_LEASE": "COMMERCIAL"}[kind]
		if p.Category == "" {
			p.Category = "RESIDENTIAL"
		}
	}
	if kind == "OFF_PLAN" {
		p.Development = &scope
		if a.Site != nil {
			p.Property = a.Site
		}
	}
	if v, ok := a.Review["expires_at"].(string); ok {
		if t, err := time.Parse(time.RFC3339, v); err == nil && (p.VerifiedUntil == nil || t.Before(*p.VerifiedUntil)) {
			p.VerifiedUntil = &t
		}
	}
	p.Journey = journeyOf(p.Deal, p.Category, p.PropertyType)
	if kind == "COMMERCIAL_LEASE" || kind == "LAND_LEASE" || kind == "LAND_SALE" {
		p.PermittedUse = strings.Join(words(a.Terms["permitted_use"]), ", ")
	}
	d := &p.Detail
	d.UnitLabel, d.PaymentPlan, d.JointVenture, d.LegalReview, d.Terms = a.UnitLabel, a.Plan, a.Joint, publicReview(a.Review), a.Terms
	for _, f := range a.Features {
		switch v := f.(type) {
		case string:
			p.feature(Feature{Key: v})
		case map[string]any:
			key, _ := v["key"].(string)
			category, _ := v["category"].(string)
			value, _ := v["value"].(string)
			if key != "" {
				p.feature(Feature{Key: key, Category: category, Value: value})
			}
		}
	}
	for i, f := range a.Media {
		m := Medium{Position: i, Cover: i == 0}
		switch v := f.(type) {
		case string:
			m.ID, _ = ids.ParseV7(v)
		case map[string]any:
			id, _ := v["media_id"].(string)
			m.ID, _ = ids.ParseV7(id)
			m.Kind, _ = v["kind"].(string)
			m.Text, _ = v["alternative_text"].(string)
		}
		if !m.ID.IsZero() {
			d.Media = append(d.Media, m)
		}
	}
	whole := func(k string) int64 { v, _ := a.Terms[k].(float64); return int64(v) }
	if v := int(whole("minimum_term_months")); v > 0 {
		p.MinTerm = &v
	} else if v = int(whole("term_months")); v > 0 {
		p.MinTerm = &v
	}
	period, _ := a.Terms["frequency"].(string)
	c := Cost{Currency: *currency, PriceMinor: *amount, Period: period, UpfrontMinor: *amount, UndisclosedOrOpen: words(a.Terms["undisclosed_charges"]), Basis: "The first period and every charge due before the start, as the company stated them."}
	first := CostLine{Code: "RENT", Label: "First rent", AmountMinor: *amount, Recurring: true}
	if period == "ONE_TIME" {
		first = CostLine{Code: "PRICE", Label: "Price", AmountMinor: *amount}
		c.Basis = "The price and every charge that the company stated."
	} else {
		c.RecurringMinor = *amount
	}
	c.Lines = []CostLine{first}
	add := func(l CostLine) {
		if l.AmountMinor == 0 {
			return
		}
		c.Lines = append(c.Lines, l)
		c.UpfrontMinor += l.AmountMinor
		if l.Refundable {
			c.RefundableMinor += l.AmountMinor
		}
		if l.Recurring {
			c.RecurringMinor += l.AmountMinor
		}
	}
	add(CostLine{Code: "DEPOSIT", Label: "Deposit", AmountMinor: whole("deposit_minor"), Refundable: true})
	add(CostLine{Code: "SERVICE_CHARGE", Label: "Service charge", AmountMinor: whole("service_charge_minor"), Recurring: period != "ONE_TIME"})
	add(CostLine{Code: "AGENCY_FEE", Label: "Agency fee", AmountMinor: whole("agency_fee_minor")})
	add(CostLine{Code: "LEGAL_FEE", Label: "Legal fee", AmountMinor: whole("legal_fee_minor")})
	if fees, ok := a.Terms["other_fees"].([]any); ok {
		for _, f := range fees {
			v, _ := f.(map[string]any)
			minor, _ := v["amount_minor"].(float64)
			l := CostLine{AmountMinor: int64(minor)}
			l.Code, _ = v["code"].(string)
			l.Label, _ = v["label"].(string)
			l.Refundable, _ = v["refundable"].(bool)
			l.Recurring, _ = v["recurring"].(bool)
			add(l)
		}
	}
	p.Cost = c
	return p, true
}

// publicReview keeps what the public may know of a legal review.
func publicReview(m map[string]any) any {
	if len(m) == 0 {
		return nil
	}
	out := map[string]any{}
	for _, k := range []string{"decision", "effective_at", "effective_on", "expires_at", "checks", "limitations", "reviewed_by_role", "kind"} {
		if v, ok := m[k]; ok {
			out[k] = v
		}
	}
	return out
}

func words(v any) []string {
	out := []string{}
	list, _ := v.([]any)
	for _, x := range list {
		if t, ok := x.(string); ok && t != "" {
			out = append(out, t)
		}
	}
	return out
}

func day(s *string) *string {
	if s == nil || len(*s) < 10 {
		return nil
	}
	d := (*s)[:10]
	if _, err := time.Parse(time.DateOnly, d); err != nil {
		return nil
	}
	return &d
}

// ---------------------------------------------------------------- storing

// put writes a place unless a newer statement is already known, and records
// what changed for the people who follow it.
func put(ctx context.Context, tx pgx.Tx, p place) error {
	p.Cost.finish()
	p.Detail.Cost = p.Cost
	if p.Detail.Media == nil {
		p.Detail.Media = []Medium{}
	}
	if p.Detail.Features == nil {
		p.Detail.Features = []Feature{}
	}
	for i := range p.Detail.Media {
		if m := p.Detail.Media[i]; m.Cover || p.Cover == nil {
			p.Cover = &p.Detail.Media[i].ID
		}
	}
	p.Country = strings.ToUpper(p.Country)
	var sqm *int64
	if area := first(p.LandArea, p.FloorArea); area != nil && *area > 0 && p.Cost.PriceMinor > 0 {
		v := int64(math.Round(float64(p.Cost.PriceMinor) / *area))
		sqm = &v
	}
	detail, err := json.Marshal(p.Detail)
	if err != nil {
		return err
	}
	var old struct {
		ID       ids.ID
		Version  int64
		At       time.Time
		State    string
		Price    *int64
		Currency string
		Period   string
		Verified bool
		Has      bool
	}
	err = tx.QueryRow(ctx, `SELECT id,version,occurred_at,state,price_minor,currency,price_period,verified,true FROM market_properties WHERE source=$1 AND listing_id=$2 FOR UPDATE`, p.Source, p.Listing).
		Scan(&old.ID, &old.Version, &old.At, &old.State, &old.Price, &old.Currency, &old.Period, &old.Verified, &old.Has)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if old.Has && (old.Version > p.Version || old.Version == p.Version && p.Occurred.Before(old.At)) {
		return nil
	}
	id := old.ID
	if !old.Has {
		id = ids.New()
	}
	if p.Features == nil {
		p.Features = []string{}
	}
	args := []any{id, p.Source, p.Listing, p.Property, p.Unit, p.Organisation, p.OrganisationName, p.Version, p.Occurred, p.State, p.Journey, p.Deal, p.Category, p.PropertyType, p.Title, p.Description, p.City, p.Region, p.Country, p.Area,
		p.Latitude, p.Longitude, p.Bedrooms, p.Bathrooms, p.FloorArea, p.LandArea, p.Cost.Currency, p.Cost.PriceMinor, p.Cost.Period, p.Cost.MonthlyMinor, p.Cost.UpfrontMinor, sqm, len(p.Cost.UndisclosedOrOpen) > 0,
		p.Features, p.Furnishing, p.Pets, p.Parking, p.Guests, p.MinTerm, p.TitleDocument, p.PermittedUse, p.Fenced, p.Stage, p.Phase, p.Development, p.Completion, p.AvailableFrom, p.Availability, p.Confirmed,
		p.Verified, p.VerifiedAt, p.VerifiedUntil, p.VerificationLevel, p.Published, p.Cover, detail}
	if _, err = tx.Exec(ctx, putSQL, args...); err != nil {
		if database.IsUniqueViolation(err, "market_properties_source_listing_id_key") {
			return errors.New("the place was stored at the same moment; try again")
		}
		return err
	}
	if p.State != "LIVE" {
		return nil
	}
	var kinds []string
	price := p.Cost.PriceMinor
	same := old.Has && old.Currency == p.Cost.Currency && old.Period == p.Cost.Period && old.Price != nil
	switch {
	case !old.Has:
		kinds = append(kinds, "NEW")
	case old.State != "LIVE" || p.Reopened:
		kinds = append(kinds, "AVAILABLE_AGAIN")
	}
	if same && price < *old.Price {
		kinds = append(kinds, "PRICE_DROP")
	} else if old.Has && (!same || price != *old.Price) {
		kinds = append(kinds, "PRICE_CHANGED")
	}
	if p.Verified && old.Has && !old.Verified {
		kinds = append(kinds, "NEWLY_VERIFIED")
	}
	if len(kinds) == 0 {
		return nil
	}
	var before *int64
	if same {
		before = old.Price
	}
	// One change at a time, so that their numbers appear in order.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('market.property.changes',0))`); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO market_property_changes(property_id,kinds,version,currency,price_minor,price_before,upfront_minor,price_period) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, kinds, p.Version, p.Cost.Currency, price, before, p.Cost.UpfrontMinor, p.Cost.Period)
	return err
}

func first(v ...*float64) *float64 {
	for _, x := range v {
		if x != nil {
			return x
		}
	}
	return nil
}

var putColumns = []string{"id", "source", "listing_id", "property_id", "unit_id", "organisation_id", "organisation_name", "version", "occurred_at", "state", "journey", "deal", "category", "property_type", "title", "description", "city", "state_region", "country_code", "area_label",
	"latitude", "longitude", "bedrooms", "bathrooms", "floor_area_sqm", "land_area_sqm", "currency", "price_minor", "price_period", "monthly_minor", "upfront_minor", "price_sqm_minor", "charges_unknown",
	"features", "furnishing", "pets_allowed", "parking_spaces", "max_guests", "min_term_months", "title_document", "permitted_use", "fenced", "stage", "phase", "development_id", "completion_on", "available_from", "availability", "confirmed_at",
	"verified", "verified_at", "verified_until", "verification_level", "published_at", "cover_media_id", "detail"}

var putSQL = func() string {
	var values, set strings.Builder
	for i, c := range putColumns {
		if i > 0 {
			values.WriteString(",")
		}
		values.WriteString("$" + strconv.Itoa(i+1))
		if c == "completion_on" || c == "available_from" {
			values.WriteString("::text::date")
		}
		if i > 2 {
			if c == "published_at" {
				set.WriteString("published_at=CASE WHEN market_properties.state='LIVE' THEN market_properties.published_at ELSE excluded.published_at END,")
				continue
			}
			set.WriteString(c + "=excluded." + c + ",")
		}
	}
	return `INSERT INTO market_properties(` + strings.Join(putColumns, ",") + `) VALUES(` + values.String() + `) ON CONFLICT (id) DO UPDATE SET ` + set.String() + `hidden_reason='',updated_at=now()`
}()
