package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

// PublicRental is a browse result. A reservation still requires an
// authenticated quote and a fresh, exclusive calendar check.
type PublicRental struct {
	ID       ids.ID `json:"id"`
	Product  ids.ID `json:"product_id"`
	Revision int64  `json:"product_version"`
	Category string `json:"category_key"`
	Type     ids.ID `json:"category_type_id"`
	Title    string `json:"title"`
	Region   string `json:"region"`
	Operator bool   `json:"operator_required"`
	Delivery bool   `json:"site_delivery"`
	Unit     string `json:"rate_unit"`
	Rate     int64  `json:"rate_minor"`
	Minimum  int    `json:"minimum_units"`
	Maximum  int    `json:"maximum_units"`
	Deposit  int64  `json:"deposit_minor"`
	Currency string `json:"currency"`
}
type RentalResults struct {
	Items  []PublicRental  `json:"items"`
	Facets []CategoryFacet `json:"category_facets"`
	Next   string          `json:"next_cursor,omitempty"`
}
