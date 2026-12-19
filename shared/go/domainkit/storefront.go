package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

// StorefrontDetails is the complete allowlist for a reviewed public profile.
// Legal details, team identities, evidence and private addresses stay private.
type StorefrontDetails struct {
	Contact       string   `json:"contact_preference,omitempty"`
	Branches      []string `json:"showrooms,omitempty"`
	Capacity      int      `json:"capacity,omitempty"`
	LinkRoles     bool     `json:"link_other_role,omitempty"`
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
	HasLogo        bool              `json:"has_logo"`
	GalleryCount   int               `json:"gallery_count"`
	Peer           *ids.ID           `json:"other_profile_id,omitempty"`
	Rating         *float64          `json:"verified_rating,omitempty"`
	Reviews        int               `json:"review_count"`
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

// Category navigation is independent from listing approval and availability.
type CategoryPath struct {
	Locale    string  `json:"locale,omitempty"`
	Icon      string  `json:"icon,omitempty"`
	Order     int     `json:"display_order,omitempty"`
	ID        ids.ID  `json:"id"`
	Key       string  `json:"key"`
	Level     string  `json:"level"`
	Role      string  `json:"role"`
	Name      string  `json:"name"`
	Parent    *ids.ID `json:"parent_id,omitempty"`
	Canonical *ids.ID `json:"canonical_id,omitempty"`
}
type CategoryNavigation struct {
	Items   []CategoryPath `json:"items"`
	Version string         `json:"version"`
}
