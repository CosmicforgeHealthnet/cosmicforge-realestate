package customer

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type artisanSearchResult struct {
	ProfileID       ids.ID   `json:"profile_id"`
	DisplayName     string   `json:"display_name"`
	Trades          []string `json:"trades"`
	Regions         []string `json:"regions"`
	Skills          []string `json:"skills"`
	Availability    string   `json:"availability"`
	CalloutFeeMinor *int64   `json:"callout_fee_minor"`
	FeeCurrency     *string  `json:"fee_currency"`
}

func (s *svc) searchArtisans(w http.ResponseWriter, r *http.Request) {
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("The artisan directory is currently unavailable."))
		return
	}
	query := url.Values{}
	requested := r.URL.Query()
	for _, key := range []string{"trade", "region", "skill", "availability", "limit"} {
		if raw := requested.Get(key); raw != "" {
			query.Set(key, raw)
		}
	}
	var result struct {
		Data struct {
			Items []artisanSearchResult `json:"items"`
		} `json:"data"`
	}
	result.Data.Items = []artisanSearchResult{}
	err := s.deps.Artisans.Do(r.Context(), httpx.Request{Method: http.MethodGet, Path: "/internal/v1/vendor-artisan/artisans", Query: query}, &result)
	if err != nil {
		var remote *httpx.RemoteError
		if errors.As(err, &remote) && remote.Status == http.StatusBadRequest {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Check the trade, region and availability filters."))
			return
		}
		domainkit.Fail(w, r, apperrors.Unavailable("The artisan directory is currently unavailable."))
		return
	}
	domainkit.Data(w, http.StatusOK, result.Data)
}
