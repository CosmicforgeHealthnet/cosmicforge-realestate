package usecases

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
)

// Link issuance is a live read. Never persist an expiring URL in a
// command replay record. Provider checks the delegated inspector account.
func (s *svc) projectPhoto(w http.ResponseWriter, r *http.Request) {
	var in domainkit.ProjectPhoto
	if e := httpx.DecodeJSON(w, r, &in, 2048); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	link, e := in.Read(r.Context(), s.provider, nil, s.rt.Now)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, link)
}
