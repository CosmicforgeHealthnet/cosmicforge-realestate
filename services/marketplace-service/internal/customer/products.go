package customer

import (
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func (s *svc) relatedProducts(w http.ResponseWriter, r *http.Request) {
	var links struct {
		Product string `json:"product_id"`
		Version int64  `json:"product_version"`
		Items   []struct {
			ID      string `json:"id"`
			Kind    string `json:"kind"`
			Version int64  `json:"version"`
			Title   string `json:"title"`
		} `json:"items"`
	}
	s.readDirectory(w, r, "products", &links, nil, nil, "")
}

func (s *svc) catalogueProducts(w http.ResponseWriter, r *http.Request) {
	s.directory(w, r, "products", &domainkit.PublicProduct{}, &domainkit.ProductResults{}, []string{"q", "region", "category_key", "category_type_id", "attribute_filter", "brand", "condition", "collection", "mode", "in_stock", "min_price_minor", "max_price_minor", "min_rating", "cursor", "limit"})
}
func (s *svc) catalogueServices(w http.ResponseWriter, r *http.Request) {
	s.directory(w, r, "services", &domainkit.PublicService{}, &domainkit.ServiceResults{}, []string{"q", "region", "category_key", "collection", "mode", "service_type_id", "attribute_filter", "available", "min_price_minor", "max_price_minor", "min_rating", "min_capacity", "skill", "cursor", "limit", "property_type", "ranked", "preferred_service_id", "exclude_service_id", "lat_e1", "lon_e1", "starts_after", "starts_before"})
}
func (s *svc) directory(w http.ResponseWriter, r *http.Request, kind string, detail, list any, keys []string) {
	s.readDirectory(w, r, kind, detail, list, keys, "")
}

func (s *svc) roleProfile(role string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.readDirectory(w, r, "storefronts", &domainkit.Storefront{}, nil, nil, role)
	}
}

func (s *svc) readDirectory(w http.ResponseWriter, r *http.Request, kind string, detail, list any, keys []string, role string) {
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Catalogue unavailable."))
		return
	}
	path := "/internal/v1/vendor-artisan/" + kind
	query := url.Values{}
	var data any
	if chi.URLParam(r, "id") != "" {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		path += "/" + id.String()
		if kind == "products" && strings.HasSuffix(r.URL.Path, "/related") {
			path += "/related"
		}
		data = detail
	} else {
		for _, key := range keys {
			if len(r.URL.Query()[key]) > 1 && (kind == "services" || kind == "products") {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Choose each catalogue filter once."))
				return
			}
			if key == "attribute_filter" && r.URL.Query().Has(key) {
				value := r.URL.Query().Get(key)
				if len(value) == 0 || len(value) > 2048 {
					domainkit.Fail(w, r, apperrors.InvalidRequest("Use one bounded JSON filter."))
					return
				}
			}
			if value := r.URL.Query().Get(key); value != "" {
				query.Set(key, value)
			}
		}
		data = list
	}
	result := struct {
		Data any `json:"data"`
	}{Data: data}
	var families []string
	switch kind {
	case "products":
		families = []string{"products", "stock"}
	case "services":
		families = []string{"services", "slots", "bookings"}
	case "rental-catalogue":
		families = []string{"products", "rentals"}
	case "storefronts":
		families = []string{"products", "services"}
	}
	err := s.sourceRead(r.Context(), httpx.Request{Method: "GET", Path: path, Query: query}, &result, families...)
	if err != nil {
		var remote *httpx.RemoteError
		if errors.As(err, &remote) && (remote.Status == 400 || remote.Status == 404) {
			domainkit.Fail(w, r, httpx.ToAppError(err))
			return
		}
		domainkit.Fail(w, r, apperrors.Unavailable("Catalogue unavailable."))
		return
	}
	if profile, ok := data.(*domainkit.Storefront); ok && (profile.ID.String() != chi.URLParam(r, "id") || role != "" && profile.Role != role) {
		domainkit.Fail(w, r, apperrors.NotFound("PROFILE_NOT_FOUND", "No published profile."))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	// Ranked services have no paid positions or continuation cursor.
	meta := directorySnapshot{ReadAt: time.Now().UTC(), Order: "ID_ASC", Recheck: true}
	switch v := data.(type) {
	case *domainkit.ProductResults:
		data = struct {
			*domainkit.ProductResults
			directorySnapshot
		}{v, meta}
	case *domainkit.ServiceResults:
		if query.Get("ranked") == "true" {
			meta.Order = "PREFERENCE_SKILL_RATING_DISTANCE_CAPACITY"
		}
		data = struct {
			*domainkit.ServiceResults
			directorySnapshot
		}{v, meta}
	case *domainkit.StorefrontResults:
		data = struct {
			*domainkit.StorefrontResults
			directorySnapshot
		}{v, meta}
	}
	domainkit.Data(w, http.StatusOK, data)
}

type directorySnapshot struct {
	ReadAt    time.Time `json:"retrieved_at"`
	Order     string    `json:"sort_order"`
	Sponsored bool      `json:"sponsored_placements"`
	Recheck   bool      `json:"requires_recheck"`
}

func (s *svc) storefronts(w http.ResponseWriter, r *http.Request) {
	s.directory(w, r, "storefronts", &domainkit.Storefront{}, &domainkit.StorefrontResults{}, []string{"q", "cursor", "role", "category_key", "region", "category_type_id", "collection", "min_capacity", "min_rating", "limit"})
}

func (s *svc) directoryImage(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if s.deps.Artisans == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Directory unavailable."))
			return
		}
		q := r.URL.Query()
		var result struct{ Data domainkit.VisitLink }
		err = s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/" + kind + "/" + id.String() + "/image", Query: url.Values{"version": {q.Get("version")}, "position": {q.Get("position")}}}, &result)
		if err != nil {
			domainkit.Fail(w, r, httpx.ToAppError(err))
			return
		}
		if !result.Data.Valid(s.rt.Now()) {
			domainkit.Fail(w, r, apperrors.Unavailable("Directory image unavailable."))
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, result.Data)
	}
}

func (s *svc) catalogueCategories(w http.ResponseWriter, r *http.Request) {
	s.directory(w, r, "categories", nil, &domainkit.CategoryNavigation{}, []string{"role", "q", "category_key", "parent_id", "locale"})
}

func (s *svc) publicRentals(w http.ResponseWriter, r *http.Request) {
	s.directory(w, r, "rental-catalogue", nil, &domainkit.RentalResults{}, []string{"q", "region", "collection", "category_key", "category_type_id", "cursor", "limit", "starts_at", "units", "rate_unit", "min_price_minor", "max_price_minor", "operator_required", "site_delivery"})
}
