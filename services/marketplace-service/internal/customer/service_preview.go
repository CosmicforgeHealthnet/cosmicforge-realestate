package customer

import (
	"net/http"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
)

func (s *svc) servicePreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	v := r.URL.Query()
	measure, e := domainkit.PreviewMeasure(v)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	unavailable := apperrors.Unavailable("The service price preview is unavailable.")
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, unavailable)
		return
	}
	var out struct{ Data domainkit.ServicePreview }
	e = s.deps.Artisans.Do(r.Context(), httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/services/" + id.String() + "/price-preview", Query: v}, &out)
	if e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	p := out.Data
	expected, e := measure.EstimateFor(p.Service)
	if e != nil || p.Service.ID != id || !slices.Contains(p.Service.Areas, measure.Region) || p.Service.AreaRequired && (!v.Has("lat_e1") || !v.Has("lon_e1")) ||
		p.Region != expected.Region || p.Unit != expected.Unit || p.Milli != expected.Milli || p.Basis != expected.Basis || p.Estimate != expected.Estimate || p.Rounded != expected.Rounded || p.Binding || p.Quote != expected.Quote || p.Approval != expected.Approval {
		domainkit.Fail(w, r, unavailable)
		return
	}
	domainkit.Data(w, http.StatusOK, expected)
}
