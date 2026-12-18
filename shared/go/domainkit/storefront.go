package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// StorefrontDetails is the complete allowlist for a reviewed public profile.
// Legal details, team identities, evidence and private addresses stay private.
type StorefrontDetails struct {
	Name          string   `json:"name"`
	Description   string   `json:"description"`
	Region        string   `json:"region"`
	Languages     []string `json:"languages"`
	Hours         string   `json:"hours"`
	Accessibility string   `json:"accessibility"`
	Terms         string   `json:"terms"`
	Emergency     bool     `json:"emergency"`
	Experience    int      `json:"experience_years"`
	TeamSize      int      `json:"team_size"`
	Radius        int      `json:"radius_km"`
}
type Storefront struct {
	ID             ids.ID            `json:"id"`
	Role           string            `json:"role"`
	Version        int64             `json:"version"`
	Details        StorefrontDetails `json:"details"`
	Listing        ids.ID            `json:"listing_id"`
	ListingVersion int64             `json:"listing_version"`
	Type           ids.ID            `json:"category_type_id"`
	Category       string            `json:"category_key"`
	Published      time.Time         `json:"published_at"`
	ValidUntil     time.Time         `json:"verified_until"`
}
type StorefrontResults struct {
	Facets []CategoryFacet `json:"category_facets"`
	Items  []Storefront    `json:"items"`
	Next   string          `json:"next_cursor,omitempty"`
}
