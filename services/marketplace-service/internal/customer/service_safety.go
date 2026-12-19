package customer

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
)

// This advisory read makes no dispatch, media or booking calls.
func (s *svc) serviceSafety(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Incident string `json:"incident"`
		domainkit.SafetyAnswers
	}
	if err := httpx.DecodeJSON(w, r, &in, 1024); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	result, err := in.Advice(in.Incident)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, result)
}
