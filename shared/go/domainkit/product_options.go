package domainkit

// Options describe the particular SKU the customer is accepting. A bundle
// is a pre-packed SKU with its own stock, never an implicit substitution.
type ProductOptions struct {
	Kind          string   `json:"kind"`
	GTIN          string   `json:"gtin,omitempty"`
	Finish        string   `json:"finish,omitempty"`
	Colour        string   `json:"colour,omitempty"`
	Size          string   `json:"size,omitempty"`
	Model         string   `json:"model,omitempty"`
	Contents      []string `json:"contents,omitempty"`
	Compatibility string   `json:"compatibility,omitempty"`
}
type SupplyTerms struct {
	LeadDays     int    `json:"lead_days"`
	Backorder    string `json:"backorder"`
	Handling     string `json:"handling,omitempty"`
	Restrictions string `json:"restrictions,omitempty"`
}
