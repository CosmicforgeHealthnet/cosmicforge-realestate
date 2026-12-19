package usecases

import (
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func taxonomyNode(seed *catalogue.Seed, raw, role string) (catalogue.Node, error) {
	id, err := ids.Parse(raw)
	if err != nil || id.Version() != 5 {
		return catalogue.Node{}, apperrors.InvalidRequest("Choose a catalogue UUIDv5.")
	}
	for _, node := range seed.Nodes {
		if node.ID == id && (role == "" || node.Role == role) {
			return node, nil
		}
	}
	return catalogue.Node{}, apperrors.NotFound("CATEGORY_NOT_FOUND", "The requested category was not found.")
}

func (s *svc) categories(w http.ResponseWriter, r *http.Request) {
	s.browseCategories(w, r, false)
}
func (s *svc) directoryCategories(w http.ResponseWriter, r *http.Request) {
	s.browseCategories(w, r, true)
}
func (s *svc) browseCategories(w http.ResponseWriter, r *http.Request, directory bool) {
	seed, err := catalogue.Open()
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	query := r.URL.Query()
	role, parent, filter := query.Get("role"), query.Get("parent_id"), strings.ToLower(strings.TrimSpace(query.Get("q")))
	if path := chi.URLParam(r, "id"); path != "" {
		parent = path
	}
	var parentID ids.ID
	if parent != "" {
		node, err := taxonomyNode(seed, parent, role)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		role, parentID = node.Role, node.ID
	}
	if len(filter) > 150 || role != vendorRole && role != Role && !(directory && role == "") {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose Vendor or Artisan."))
		return
	}
	locale := query.Get("locale")
	if locale != "" && !categoryLocale.MatchString(locale) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Use a language or language-region code."))
		return
	}
	display, err := s.categoryDisplay(r, role, filter)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items := []displayedNode{}
	category := query.Get("category_key")
	if category != "" && !seed.HasCategory(role, category) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a category belonging to the requested role."))
		return
	}
	for _, node := range seed.Nodes {
		shown := displayedNode{Node: node, Locale: "en"}
		custom := display[node.ID]
		if custom.Settings != nil {
			shown.Icon, shown.Order = custom.Settings.Icon, custom.Settings.Order
			if label := custom.Settings.Labels[locale]; label != "" {
				shown.Name, shown.Locale = label, locale
			}
		}
		if role != "" && node.Role != role || !custom.Matched && !strings.Contains(strings.ToLower(node.Name), filter) && !strings.Contains(strings.ToLower(shown.Name), filter) {
			continue
		}
		if parent != "" && (node.ParentID == nil || *node.ParentID != parentID) {
			continue
		}
		if category != "" && (!strings.HasPrefix(node.Key, category+"/") || node.Level != "PRODUCT_TYPE" && node.Level != "SERVICE_TYPE") {
			continue
		}
		if parent == "" && filter == "" && category == "" && node.ParentID != nil {
			continue
		}
		shown.Attributes, shown.PublicationPolicy = nil, nil
		items = append(items, shown)
	}
	sortCategories(items)
	if directory {
		result := domainkit.CategoryNavigation{Version: seed.Version, Items: make([]domainkit.CategoryPath, 0, len(items))}
		for _, node := range items {
			result.Items = append(result.Items, domainkit.CategoryPath{Locale: node.Locale, Icon: node.Icon, Order: node.Order, ID: node.ID, Role: node.Role, Name: node.Name, Key: node.Key, Level: node.Level, Parent: node.ParentID, Canonical: node.CanonicalID})
		}
		domainkit.Data(w, 200, result)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items, "version": seed.Version})
}

func (s *svc) categorySchema(w http.ResponseWriter, r *http.Request) {
	seed, err := catalogue.Open()
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	node, err := taxonomyNode(seed, chi.URLParam(r, "id"), r.URL.Query().Get("role"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if node.Level != "PRODUCT_TYPE" && node.Level != "SERVICE_TYPE" {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Select a canonical product or service type."))
		return
	}
	if version := r.URL.Query().Get("version"); version != "" && version != strconv.Itoa(node.SchemaVersion) {
		domainkit.Fail(w, r, apperrors.Conflict("SCHEMA_VERSION_CHANGED", "Load the current category schema."))
		return
	}
	// A draft can be prepared before the first approval. Keep the seed
	// separate from the active constraints and never expose the request ID.
	var policy *domainkit.ProviderPolicy
	err = s.rt.Pool.QueryRow(r.Context(), `SELECT policy FROM provider_publication_policies WHERE type_id=$1
 AND effective_at<=statement_timestamp() ORDER BY revision DESC LIMIT 1`, node.ID).Scan(&policy)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		domainkit.Fail(w, r, err)
		return
	}
	if policy != nil {
		policy.Request = nil
	}
	if r.Method == http.MethodGet {
		filters, err := node.FilterFields()
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		axes, err := catalogue.VariantFields(node.Role, node.Level, node.Attributes)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		domainkit.Data(w, http.StatusOK, struct {
			catalogue.Node
			Policy  *domainkit.ProviderPolicy `json:"effective_policy"`
			Fields  []string                  `json:"variant_fields"`
			Filters []string                  `json:"filter_fields"`
		}{node, policy, axes, filters})
		return
	}
	var in struct {
		InspectionCertificate *ids.ID                    `json:"inspection_certificate_id,omitempty"`
		PolicyVersion         *int64                     `json:"policy_version,omitempty"`
		Role                  string                     `json:"role"`
		Version               int                        `json:"schema_version"`
		Attributes            map[string]json.RawMessage `json:"attributes"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 128<<10); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if err := node.ValidateAttributes(in.Role, in.Version, in.Attributes); err != nil {
		domainkit.Fail(w, r, apperrors.Unprocessable("INVALID_LISTING_ATTRIBUTES", err.Error()))
		return
	}
	var current int64
	if policy != nil {
		current = policy.Version
	}
	if in.PolicyVersion != nil && (*in.PolicyVersion != current || policy == nil || policy.Retired || policy.Role != in.Role || policy.SchemaVersion != in.Version) {
		domainkit.Fail(w, r, apperrors.Conflict("POLICY_REVISION_CHANGED", "Load the active approval for this type."))
		return
	}
	if in.Role != vendorRole && in.InspectionCertificate != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A condition inspection applies to a product only."))
		return
	}
	if in.Role == vendorRole {
		var active *domainkit.ProviderPolicy
		if in.PolicyVersion != nil {
			active = policy
		}
		if err := inspectionEvidence(in.Attributes, in.InspectionCertificate, active); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	}
	if in.PolicyVersion != nil && in.Role == vendorRole {
		if err := productFieldRestrictions(in.Attributes, *policy); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"valid": true, "schema_version": node.SchemaVersion, "category_type_id": node.ID, "policy_version": current, "policy_checked": in.PolicyVersion != nil})
}

func (s *svc) units(w http.ResponseWriter, r *http.Request) {
	seed, err := catalogue.Open()
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	definitions := make([]domainkit.UnitDefinition, 0, len(seed.Units))
	for _, code := range seed.Units {
		unit, ok := domainkit.StockUnit(code)
		if !ok {
			domainkit.Fail(w, r, apperrors.Unavailable("Incomplete catalogue units."))
			return
		}
		definitions = append(definitions, unit)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": seed.Units, "definitions": definitions, "version": seed.Version})
}
