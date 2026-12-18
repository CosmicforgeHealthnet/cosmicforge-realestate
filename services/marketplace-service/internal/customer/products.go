package customer

import (
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/go-chi/chi/v5"
	"net/http"
	"net/url"
)

func (s *svc) catalogueProducts(w http.ResponseWriter, r *http.Request) {
	s.directory(w, r, "products", &domainkit.PublicProduct{}, &domainkit.ProductResults{}, []string{"q", "region", "category_key", "category_type_id", "brand", "condition", "collection", "mode", "in_stock", "cursor", "limit"})
}
func (s *svc) catalogueServices(w http.ResponseWriter, r *http.Request) {
	s.directory(w, r, "services", &domainkit.PublicService{}, &domainkit.ServiceResults{}, []string{"q", "region", "category_key", "collection", "mode", "service_type_id", "available", "cursor", "limit"})
}
func (s *svc) directory(w http.ResponseWriter, r *http.Request, kind string, detail, list any, keys []string) {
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
		data = detail
	} else {
		for _, key := range keys {
			if value := r.URL.Query().Get(key); value != "" {
				query.Set(key, value)
			}
		}
		data = list
	}
	result := struct {
		Data any `json:"data"`
	}{Data: data}
	err := s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: path, Query: query}, &result)
	if err != nil {
		var remote *httpx.RemoteError
		if errors.As(err, &remote) && (remote.Status == 400 || remote.Status == 404) {
			domainkit.Fail(w, r, httpx.ToAppError(err))
			return
		}
		domainkit.Fail(w, r, apperrors.Unavailable("Catalogue unavailable."))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, data)
}

func (s *svc) storefronts(w http.ResponseWriter, r *http.Request) {
	s.directory(w, r, "storefronts", &domainkit.Storefront{}, &domainkit.StorefrontResults{}, []string{"q", "cursor", "role", "category_key", "region", "category_type_id", "collection", "limit"})
}
