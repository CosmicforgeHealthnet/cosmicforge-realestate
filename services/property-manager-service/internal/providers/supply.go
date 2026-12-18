package providers

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"net/http"
)

func (m *Module) supplyOffers(vendors bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		md, e := m.liveMandate(r.Context(), r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		kind := r.URL.Query().Get("kind")
		if vendors {
			kind = "VENDORS"
		} else if kind == "" {
			kind = "GOODS"
		}
		directory := map[string]string{"VENDORS": "vendors", "GOODS": "products", "SERVICE": "services", "RENTAL": "equipment"}[kind]
		if directory == "" {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose GOODS, SERVICE or RENTAL."))
			return
		}
		items, e := m.search(r.Context(), m.artisans, "/internal/v1/vendor-artisan/managed-supply/"+directory, filters(r.URL.Query(), "q", "region", "cursor"))
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var version int64
		if md.PermissionVersion != nil {
			version = *md.PermissionVersion
		} else if e = m.rt.Pool.QueryRow(r.Context(), "SELECT business_version FROM mandates WHERE id=$1", md.ID).Scan(&version); e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, http.StatusOK, map[string]any{"items": items, "mandate_id": md.ID, "source_version": version, "kind": kind, "source": "artisan-service"})
	}
}
