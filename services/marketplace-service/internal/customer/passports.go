package customer

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A property passport belongs to Property Operations. Marketplace keeps no
// copy: it shows the public part beside a live listing, and passes on the
// access that a holder gave to one named customer.

func (s *svc) passport(w http.ResponseWriter, r *http.Request, path string) {
	w.Header().Set("Cache-Control", "private, no-store")
	if s.deps.Properties == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Property passports are not configured."))
		return
	}
	var out struct{ Data json.RawMessage }
	if err := s.deps.Properties.Do(r.Context(), httpx.Request{Method: http.MethodGet, Path: "/internal/v1/property-operations/passports" + path}, &out); err != nil {
		domainkit.Fail(w, r, httpx.ToAppError(err))
		return
	}
	domainkit.Data(w, http.StatusOK, out.Data)
}

// listingPassport is what anyone may see of the property behind a listing.
func (s *svc) listingPassport(w http.ResponseWriter, r *http.Request) {
	source := listingSource(w, r, "BUSINESS")
	if source == "" {
		return
	}
	id, err := pathID(r)
	domain, property := platform.DomainBusinessOperations, ids.Nil
	if err == nil && source == "OWNER" {
		domain = platform.DomainIndividualOwner
		err = s.rt.Pool.QueryRow(r.Context(), `SELECT property_id FROM owner_listings WHERE listing_id=$1 AND status='PUBLISHED'`, id).Scan(&property)
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.NotFound("LISTING_NOT_FOUND", "Listing not found.")
		}
	} else if err == nil {
		var p projection
		p, err = s.loadListing(r.Context(), s.rt.Pool, id)
		property = p.PropertyID
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.passport(w, r, "/public/"+string(domain)+"/"+property.String())
}

func (s *svc) sharedPassport(w http.ResponseWriter, r *http.Request) {
	grant, err := ids.ParseV7(chi.URLParam(r, "grant_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A grant UUID is required."))
		return
	}
	s.passport(w, r, "/shared/"+grant.String())
}

func (s *svc) sharedPassportReport(w http.ResponseWriter, r *http.Request) {
	grant, err := ids.ParseV7(chi.URLParam(r, "grant_id"))
	component, err2 := ids.ParseV7(chi.URLParam(r, "component_id"))
	if errors.Join(err, err2) != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A grant UUID and a component UUID are required."))
		return
	}
	s.passport(w, r, "/shared/"+grant.String()+"/components/"+component.String()+"/report")
}
