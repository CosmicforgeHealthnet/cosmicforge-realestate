package usecases

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/catalogue"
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
	aliases := map[ids.ID]bool{}
	if filter != "" {
		rows, e := s.rt.Pool.Query(r.Context(), `WITH live AS (SELECT DISTINCT ON(type_id) type_id,policy FROM provider_publication_policies WHERE effective_at<=now() ORDER BY type_id,revision DESC)
 SELECT type_id FROM live WHERE policy->>'retired'='false' AND EXISTS(SELECT FROM jsonb_array_elements_text(policy->'aliases') a WHERE strpos(lower(a.value),$1)>0)`, filter)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var id ids.ID
			if e = rows.Scan(&id); e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			aliases[id] = true
		}
		if e = rows.Err(); e != nil {
			domainkit.Fail(w, r, e)
			return
		}
	}
	items := []catalogue.Node{}
	category := query.Get("category_key")
	if category != "" && !seed.HasCategory(role, category) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a category belonging to the requested role."))
		return
	}
	for _, node := range seed.Nodes {
		if role != "" && node.Role != role || !aliases[node.ID] && !strings.Contains(strings.ToLower(node.Name), filter) {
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
		node.Attributes, node.PublicationPolicy = nil, nil
		items = append(items, node)
	}
	if directory {
		result := domainkit.CategoryNavigation{Version: seed.Version, Items: make([]domainkit.CategoryPath, 0, len(items))}
		for _, node := range items {
			result.Items = append(result.Items, domainkit.CategoryPath{ID: node.ID, Role: node.Role, Name: node.Name, Key: node.Key, Level: node.Level, Parent: node.ParentID, Canonical: node.CanonicalID})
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
	if r.Method == http.MethodGet {
		domainkit.Data(w, http.StatusOK, node)
		return
	}
	var in struct {
		Role       string                     `json:"role"`
		Version    int                        `json:"schema_version"`
		Attributes map[string]json.RawMessage `json:"attributes"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 128<<10); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if err := node.ValidateAttributes(in.Role, in.Version, in.Attributes); err != nil {
		domainkit.Fail(w, r, apperrors.Unprocessable("INVALID_LISTING_ATTRIBUTES", err.Error()))
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"valid": true, "schema_version": node.SchemaVersion, "category_type_id": node.ID})
}

func (s *svc) units(w http.ResponseWriter, r *http.Request) {
	seed, err := catalogue.Open()
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": seed.Units, "version": seed.Version})
}
