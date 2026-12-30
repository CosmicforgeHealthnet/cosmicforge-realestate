package market

import (
	"encoding/json"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The shapes in this file document answers that handlers put together.

// SearchResult is a page of places.
type SearchResult struct {
	Items     []Card            `json:"items"`
	Next      string            `json:"next_cursor"`
	Applied   map[string]string `json:"applied_filters"`
	Supported []string          `json:"supported_filters"`
	Sort      string            `json:"sort"`
	AsOf      time.Time         `json:"as_of"`
	Facets    map[string]any    `json:"facets"`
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

// PropertyPage is a place with who offers it, what is proved and what to do.
type PropertyPage struct {
	Property  Property `json:"property"`
	OfferedBy struct {
		Role  string  `json:"role"`
		Label string  `json:"label"`
		OrgID *ids.ID `json:"organisation_id"`
	} `json:"offered_by"`
	Trust     map[string]any `json:"trust"`
	Actions   []any          `json:"actions"`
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
	Country    string           `json:"country_code"`
	Region     string           `json:"state_region"`
	City       string           `json:"city"`
	Area       string           `json:"area_label"`
	Indicators []Fact           `json:"indicators"`
	Market     []Market         `json:"market"`
	Note       string           `json:"market_note"`
	Location   map[string]any   `json:"location"`
	Distances  []map[string]any `json:"distances"`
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
	Viewed   []Card            `json:"viewed"`
	Searches []json.RawMessage `json:"searches"`
}

// AlertPage are alerts, newest first.
type AlertPage struct {
	Items  []Alert `json:"items"`
	Unread int64   `json:"unread"`
	Next   string  `json:"next_cursor"`
}

// ComparisonPage are places side by side.
type ComparisonPage struct {
	Comparison Comparison       `json:"comparison"`
	Places     []map[string]any `json:"places"`
	Notes      []Note           `json:"notes"`
	Shares     []Share          `json:"shares"`
	Basis      []string         `json:"basis"`
	MayComment bool             `json:"may_comment"`
	AsOf       time.Time        `json:"as_of"`
}

// NewShare is a link with its secret, shown once.
type NewShare struct {
	Share Share  `json:"share"`
	Token string `json:"token"`
	Note  string `json:"note"`
}

type anything struct{}
