package domainkit

import "regexp"
import "strings"
import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

// PublicProduct is the allow-list at both directory boundaries. Never include
// owner identifiers, raw media, warehouse balances or the seller's internal SKU.
type PublicProduct struct {
	AllowWarrantyHandover bool            `json:"allow_warranty_handover,omitempty"`
	AllowWarrantyTransfer bool            `json:"allow_warranty_transfer,omitempty"`
	ImageCount            int             `json:"image_count,omitempty"`
	Supply                *SupplyTerms    `json:"supply,omitempty"`
	PackQuantity          string          `json:"pack_quantity,omitempty"`
	ReturnDays            int             `json:"return_window_days,omitempty"`
	WarrantyDays          int             `json:"warranty_days,omitempty"`
	Issuer                string          `json:"warranty_issuer,omitempty"`
	ID                    ids.ID          `json:"id"`
	Version               int64           `json:"version"`
	Type                  ids.ID          `json:"category_type_id"`
	Category              string          `json:"category_key"`
	Title                 string          `json:"title"`
	Description           string          `json:"description"`
	Brand                 string          `json:"brand,omitempty"`
	Region                string          `json:"region"`
	Unit                  string          `json:"unit"`
	Condition             string          `json:"condition"`
	Currency              string          `json:"currency"`
	Modes                 []string        `json:"listing_modes"`
	Delivery              string          `json:"delivery_terms"`
	Returns               string          `json:"return_terms"`
	Warranty              string          `json:"warranty_terms"`
	Variants              []PublicVariant `json:"variants"`
}
type PublicVariant struct {
	Options *ProductOptions `json:"options,omitempty"`
	ID      ids.ID          `json:"id"`
	Label   string          `json:"label"`
	Price   int64           `json:"price_minor"`
	Stock   bool            `json:"in_stock"`
}
type ProductResults struct {
	Facets []CategoryFacet `json:"category_facets"`
	Items  []PublicProduct `json:"items"`
	Next   string          `json:"next_cursor,omitempty"`
}

var stockQuantity = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})(\.[0-9]{1,6})?$`)

func ValidStockQuantity(qty, unit string) bool {
	if !stockQuantity.MatchString(qty) || strings.Trim(qty, "0.") == "" {
		return false
	}
	spec, ok := measures[unit]
	return ok && (spec.scale > 0 || !strings.Contains(qty, "."))
}
