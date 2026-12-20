package businesshttp

import (
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

// A professional may have several appointments at the same organization.
// Check the current grant and both referenced records in one snapshot.
// Media and original Business clients retain their existing contract.
func (h *Handler) professionalAppointmentGrant(w http.ResponseWriter, r *http.Request, p serviceauth.Principal, grant ids.ID) bool {
	if p.Service != platform.ProfessionalServicesService || !auth.InternalBinding(r.Context()) {
		return false
	}
	w.Header().Set("Cache-Control", "private, no-store")
	q, e := url.ParseQuery(r.URL.RawQuery)
	account, ae := ids.ParseV7(q.Get("account_id"))
	appointment, pe := ids.ParseV7(q.Get("appointment_id"))
	if e != nil || ae != nil || pe != nil || len(q) != 2 || len(q["account_id"]) != 1 || len(q["appointment_id"]) != 1 || p.Delegation.HasActor() {
		reply(w, r, 0, nil, apperrors.InvalidRequest("One professional account and appointment are required."))
		return true
	}
	var allowed bool
	var expires time.Time
	var policy string
	var purpose *string
	err := h.Auth.Service.Pool.QueryRow(r.Context(), `SELECT
   g.state='ACTIVE' AND (g.starts_at IS NULL OR g.starts_at<=$5) AND g.ends_at>$5
     AND a.state<>'CANCELLED' AND room.state='OPEN',
   g.ends_at,g.kind,g.attributes->>'purpose'
 FROM data_room_grants g
 JOIN professional_appointments a ON a.organisation_id=g.organisation_id AND a.id=g.parent_id AND a.property_id=g.property_id
 JOIN data_rooms room ON room.organisation_id=g.organisation_id AND room.id=g.subject_id AND room.property_id=g.property_id
 WHERE g.organisation_id=$1 AND g.id=$2 AND a.id=$3 AND a.counterparty_reference=$4`,
		p.Delegation.OrganizationID, grant, appointment, PartnerReference(platform.ProfessionalServicesService, account), h.Auth.Service.Now().UTC()).Scan(&allowed, &expires, &policy, &purpose)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	}
	if err != nil {
		reply(w, r, 0, nil, err)
		return true
	}
	reply(w, r, 200, map[string]any{"appointment_id": appointment, "grant_id": grant, "allowed": allowed, "download_policy": policy, "purpose": purpose, "expires_at": expires, "watermark": policy == "WATERMARKED_DOWNLOAD"}, nil)
	return true
}
