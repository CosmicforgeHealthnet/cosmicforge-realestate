package market

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The shapes in this file document answers that handlers put together.

// SearchResult is a page of places.
type SearchResult struct {
	Items     []FoundPlace       `json:"items"`
	Next      string             `json:"next_cursor"`
	Applied   map[string]string  `json:"applied_filters"`
	Supported []string           `json:"supported_filters"`
	Sort      string             `json:"sort"`
	AsOf      time.Time          `json:"as_of"`
	Facets    map[string][]Facet `json:"facets,omitempty"`
	Note      string             `json:"note"`
}

// Category is one way of looking for a place.
type Category struct {
	Journey string   `json:"journey"`
	Live    int64    `json:"live"`
	Types   []Facet  `json:"property_types"`
	Filters []string `json:"filters"`
	Sorts   []string `json:"sorts"`
	Search  string   `json:"search"`
}

// List is a whole list, without further pages.
type List[T any] struct {
	Items []T `json:"items"`
}

// CategoryList are the journeys of the menu.
type CategoryList struct {
	Journeys []Category `json:"journeys"`
}

// SimilarPlaces are places like one place, and how they were chosen.
type SimilarPlaces struct {
	Items []Card `json:"items"`
	Why   string `json:"why"`
}

// PriceStep is a price that was public, and since when.
type PriceStep struct {
	At       time.Time `json:"at"`
	Currency string    `json:"currency"`
	Price    *int64    `json:"price_minor"`
	Upfront  *int64    `json:"due_before_start_minor"`
	Period   string    `json:"price_period"`
}

// PriceHistory are the prices of a place, newest first.
type PriceHistory struct {
	Items []PriceStep `json:"items"`
	Note  string      `json:"note"`
}

// PropertyPage is a place with who offers it, what is proved and what to do.
type PropertyPage struct {
	Property  Property `json:"property"`
	OfferedBy struct {
		Role  string  `json:"role"`
		Label string  `json:"label"`
		OrgID *ids.ID `json:"organisation_id,omitempty"`
	} `json:"offered_by"`
	Trust     map[string]any `json:"trust"`
	Actions   []string       `json:"actions"`
	Freshness struct {
		Checked   bool       `json:"checked_with_source"`
		CheckedAt time.Time  `json:"checked_at"`
		Confirmed *time.Time `json:"confirmed_at"`
		Published *time.Time `json:"published_at"`
	} `json:"freshness"`
}

// CostPage is what a place costs.
type CostPage struct {
	Cost Cost `json:"cost"`
}

// AreaPage are the sourced facts and asking prices of an area.
type AreaPage struct {
	Country    string   `json:"country_code"`
	Region     string   `json:"state_region"`
	City       string   `json:"city"`
	Area       string   `json:"area_label"`
	Indicators []Fact   `json:"indicators"`
	Market     []Market `json:"market"`
	Note       string   `json:"market_note"`
	// Location and Distances belong to one place, not to an area.
	Location  *Position  `json:"location,omitempty"`
	Distances []Distance `json:"distances,omitempty"`
}

// Position is where a place stands, as far as that is public.
type Position struct {
	Shown      string   `json:"shown" schema:"enum=AREA|POINT"`
	Note       string   `json:"note,omitempty"`
	Latitude   *float64 `json:"latitude,omitempty"`
	Longitude  *float64 `json:"longitude,omitempty"`
	Directions string   `json:"directions,omitempty"`
}

// Distance is how far a place is from a point that the reader named.
type Distance struct {
	To      string   `json:"to"`
	Known   bool     `json:"known"`
	KM      *float64 `json:"straight_line_km,omitempty"`
	Walking *int     `json:"estimated_minutes_walking,omitempty"`
	Driving []int    `json:"estimated_minutes_driving,omitempty"`
	Note    string   `json:"note"`
}

// Recommended are suggested places and why.
type Recommended struct {
	Personalised bool     `json:"personalised"`
	Items        []Card   `json:"items"`
	Basis        []string `json:"basis"`
	Note         string   `json:"note"`
}

// Recent is what a person looked at.
type Recent struct {
	Viewed   []Card       `json:"viewed"`
	Searches []PastSearch `json:"searches"`
}

// PastSearch is a search that a person made.
type PastSearch struct {
	Filters map[string]string `json:"filters"`
	At      time.Time         `json:"at"`
}

// AlertPage are alerts, newest first.
type AlertPage struct {
	Items  []Alert `json:"items"`
	Unread int64   `json:"unread"`
	Next   string  `json:"next_cursor"`
}

// ComparisonPage are places side by side.
type ComparisonPage struct {
	Comparison Comparison      `json:"comparison"`
	Places     []ComparedPlace `json:"places"`
	Notes      []Note          `json:"notes"`
	Shares     []Share         `json:"shares,omitempty"`
	Basis      []string        `json:"basis"`
	MayComment bool            `json:"may_comment,omitempty"`
	AsOf       time.Time       `json:"as_of"`
}

// FoundPlace is a Card of a list. view=compact leaves out what may be missing here.
type FoundPlace struct {
	ID              ids.ID     `json:"id"`
	Source          string     `json:"source,omitempty"`
	Journey         string     `json:"journey,omitempty"`
	Deal            string     `json:"deal,omitempty"`
	Category        string     `json:"category,omitempty"`
	PropertyType    string     `json:"property_type,omitempty"`
	Title           string     `json:"title"`
	Summary         string     `json:"summary,omitempty"`
	City            string     `json:"city"`
	Region          string     `json:"state_region,omitempty"`
	Country         string     `json:"country_code,omitempty"`
	Area            string     `json:"area_label"`
	Latitude        *float64   `json:"latitude,omitempty"`
	Longitude       *float64   `json:"longitude,omitempty"`
	Bedrooms        *int       `json:"bedrooms"`
	Bathrooms       *int       `json:"bathrooms,omitempty"`
	FloorArea       *float64   `json:"floor_area_sqm,omitempty"`
	LandArea        *float64   `json:"land_area_sqm,omitempty"`
	Currency        string     `json:"currency"`
	PriceMinor      *int64     `json:"price_minor"`
	Period          string     `json:"price_period"`
	MonthlyMinor    *int64     `json:"monthly_equivalent_minor,omitempty"`
	UpfrontMinor    *int64     `json:"due_before_start_minor"`
	PerSqmMinor     *int64     `json:"price_per_sqm_minor,omitempty"`
	ChargesUnknown  bool       `json:"charges_unknown,omitempty"`
	Features        []string   `json:"features,omitempty"`
	Organisation    string     `json:"offered_by,omitempty"`
	Verified        bool       `json:"authority_verified"`
	VerifiedUntil   *time.Time `json:"verified_until,omitempty"`
	Availability    string     `json:"availability,omitempty"`
	AvailableFrom   *string    `json:"available_from,omitempty"`
	ConfirmedAt     *time.Time `json:"confirmed_at,omitempty"`
	Cover           *ids.ID    `json:"cover_media_id,omitempty"`
	RatingAverage   *float64   `json:"rating_average,omitempty"`
	RatingCount     int        `json:"rating_count,omitempty"`
	PublishedAt     *time.Time `json:"published_at,omitempty"`
	DistanceKM      *float64   `json:"distance_km,omitempty"`
	StayTotalMinor  *int64     `json:"stay_total_minor,omitempty"`
	Reasons         []string   `json:"why_shown,omitempty"`
	AvailableToSign bool       `json:"live,omitempty"`
}

// ComparedPlace is one place of a comparison on the common basis. A place that
// is not offered any more has only its title and a note, and each kind of
// offer has its own terms.
type ComparedPlace struct {
	Property      ids.ID     `json:"property_id"`
	Live          bool       `json:"live"`
	Title         string     `json:"title"`
	Journey       string     `json:"journey,omitempty"`
	Deal          string     `json:"deal,omitempty"`
	Category      string     `json:"category,omitempty"`
	PropertyType  string     `json:"property_type,omitempty"`
	City          string     `json:"city,omitempty"`
	AreaLabel     string     `json:"area_label,omitempty"`
	Organisation  string     `json:"offered_by,omitempty"`
	Source        string     `json:"source,omitempty"`
	Currency      string     `json:"currency,omitempty"`
	PriceMinor    *int64     `json:"price_minor,omitempty"`
	Period        string     `json:"price_period,omitempty"`
	MonthlyMinor  *int64     `json:"monthly_equivalent_minor,omitempty"`
	UpfrontMinor  *int64     `json:"due_before_start_minor,omitempty"`
	Refundable    int64      `json:"refundable_minor,omitempty"`
	Recurring     int64      `json:"recurring_per_period_minor,omitempty"`
	PerSqmMinor   *int64     `json:"price_per_sqm_minor,omitempty"`
	Bedrooms      *int       `json:"bedrooms,omitempty"`
	Bathrooms     *int       `json:"bathrooms,omitempty"`
	FloorArea     *float64   `json:"floor_area_sqm,omitempty"`
	LandArea      *float64   `json:"land_area_sqm,omitempty"`
	Furnishing    string     `json:"furnishing,omitempty"`
	Parking       *int       `json:"parking_spaces,omitempty"`
	Features      []string   `json:"features,omitempty"`
	Verified      bool       `json:"authority_verified,omitempty"`
	VerifiedUntil *time.Time `json:"verified_until,omitempty"`
	Level         string     `json:"verification_level,omitempty"`
	MinTerm       *int       `json:"minimum_term_months,omitempty"`
	AvailableFrom *string    `json:"available_from,omitempty"`
	RatingAverage *float64   `json:"rating_average,omitempty"`
	RatingCount   int        `json:"rating_count,omitempty"`
	Version       int64      `json:"version,omitempty"`
	Deposit       *int64     `json:"deposit_minor,omitempty"`
	Service       *int64     `json:"service_charge_minor,omitempty"`
	Escalation    *int64     `json:"escalation_bps,omitempty"`
	RentFree      *int64     `json:"rent_free_months,omitempty"`
	PermittedUse  string     `json:"permitted_use,omitempty"`
	FitOut        string     `json:"fit_out,omitempty"`
	TitleDocument string     `json:"title_document,omitempty"`
	Fenced        *bool      `json:"fenced,omitempty"`
	PaymentPlan   any        `json:"payment_plan,omitempty"`
	Completion    *string    `json:"completion_on,omitempty"`
	Stage         string     `json:"stage,omitempty"`
	Guests        *int       `json:"max_guests,omitempty"`
	CheckIn       string     `json:"check_in_time,omitempty"`
	CheckOut      string     `json:"check_out_time,omitempty"`
	MinNights     int        `json:"minimum_nights,omitempty"`
	Area          []Fact     `json:"area,omitempty"`
	Unknown       []string   `json:"unknown,omitempty"`
	Note          string     `json:"note,omitempty"`
}

// NewShare is a link with its secret, shown once.
type NewShare struct {
	Share Share  `json:"share"`
	Token string `json:"token"`
	Note  string `json:"note"`
}

type anything struct{}
