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
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Product catalogue unavailable."))
		return
	}
	path := "/internal/v1/vendor-artisan/products"
	query := url.Values{}
	var data any
	if chi.URLParam(r, "id") != "" {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		path += "/" + id.String()
		data = &domainkit.PublicProduct{}
	} else {
		for _, key := range []string{"q", "region", "category_key", "category_type_id", "brand", "condition", "in_stock", "cursor", "limit"} {
			if value := r.URL.Query().Get(key); value != "" {
				query.Set(key, value)
			}
		}
		data = &domainkit.ProductResults{}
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
		domainkit.Fail(w, r, apperrors.Unavailable("Product catalogue unavailable."))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, data)
}
