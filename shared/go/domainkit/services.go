package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

// Keep verification documents and workspace keys out of directory responses.
type ServiceTerms struct {
	Type       ids.ID   `json:"service_type_id"`
	Schema     int      `json:"schema_version"`
	Scope      string   `json:"scope"`
	Exclusions string   `json:"exclusions"`
	Materials  string   `json:"materials"`
	Conditions string   `json:"booking_conditions"`
	Warranty   string   `json:"warranty_terms"`
	Model      string   `json:"price_model"`
	Rate       int64    `json:"rate_minor"`
	Currency   string   `json:"currency"`
	Capacity   int      `json:"capacity"`
	Areas      []string `json:"service_areas"`
	Mode       string   `json:"mode"`
}
type PublicService struct {
	AreaRequired      bool   `json:"dispatch_area_required,omitempty"`
	RangeKM           int    `json:"approximate_distance_km,omitempty"`
	EmergencyGuidance string `json:"public_emergency_guidance,omitempty"`
	ResponseMinutes   int    `json:"response_target_minutes,omitempty"`
	Incident          string `json:"incident,omitempty"`
	ServiceTerms
	ID            ids.ID   `json:"id"`
	Version       int64    `json:"version"`
	Name          string   `json:"name"`
	Category      string   `json:"category_key"`
	Duration      int      `json:"duration_minutes"`
	Crew          int      `json:"crew_size"`
	Unit          string   `json:"scope_unit,omitempty"`
	PropertyTypes []string `json:"property_type"`
	Included      bool     `json:"materials_included"`
	Assessment    bool     `json:"assessment_required"`
	WarrantyDays  int      `json:"warranty_days"`
}
type ServiceResults struct {
	Facets []CategoryFacet `json:"category_facets"`
	Items  []PublicService `json:"items"`
	Next   *ids.ID         `json:"next_cursor,omitempty"`
}
