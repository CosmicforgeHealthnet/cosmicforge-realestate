package domainkit

// CategoryFacet counts eligible listings before the cursor is applied. A
// cross-link to a canonical type never creates another listing or category.
type CategoryFacet struct {
	Role  string `json:"role"`
	Key   string `json:"category_key"`
	Label string `json:"label"`
	Count int64  `json:"count"`
}
