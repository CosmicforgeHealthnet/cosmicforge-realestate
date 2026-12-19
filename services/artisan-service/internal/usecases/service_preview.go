package usecases

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Read through the same effective publication policy and dispatch coverage
// as discovery. Do not copy estimates into a booking or payment authority.
func (s *svc) servicePreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil || !signedBuyer(r.Context(), domainkit.ActorID(r.Context())) {
		domainkit.Fail(w, r, missingService())
		return
	}
	measure, e := domainkit.PreviewMeasure(r.URL.Query())
	if e != nil || !regionRE.MatchString(measure.Region) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a service version, region and valid measure."))
		return
	}
	q := discoveryFilter{Region: measure.Region, Limit: 1}
	pref, e := servicePreferences(r, q)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	q.ID = &id
	var list []struct {
		domainkit.PublicService
		Draft offeringDraft `json:"draft"`
	}
	var facets []domainkit.CategoryFacet
	e = s.discover(r, q, directoryServices, &list, &facets, q.Mode, false, q.MinPrice, q.MaxPrice, q.MinRating, q.MinCapacity, q.Skill, pref.lat, pref.lon, pref.property, (*ids.ID)(nil), pref.start, pref.end, false, nil)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if len(list) != 1 || list[0].ID != id || list[0].AreaRequired && pref.lat == nil {
		domainkit.Fail(w, r, missingService())
		return
	}
	item, e := publicServiceDetails(list[0].PublicService, list[0].Draft)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if item.Version != measure.Version {
		domainkit.Fail(w, r, changedService())
		return
	}
	if item.Incident != "" {
		item.EmergencyGuidance = publicEmergencyGuidance
		item.ResponseMinutes = 15
	}
	result, e := measure.EstimateFor(item)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, result)
}
