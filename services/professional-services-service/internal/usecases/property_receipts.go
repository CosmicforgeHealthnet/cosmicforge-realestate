package usecases

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// These are source acknowledgements, never instructions to make or approve
// a professional decision. On an action-level replay Business can return the
// prior result. Require its original subject and evidence before committing.
type professionalRecord struct {
	domainkit.BusinessOps
	LastAction string   `json:"last_action"`
	Evidence   []ids.ID `json:"evidence_refs"`
	Attributes struct {
		Service      string `json:"reported_by_service"`
		Account      ids.ID `json:"reported_by_account"`
		Verification string `json:"professional_verification_reference"`
	} `json:"attributes"`
}

func (s *svc) reportAction(ctx context.Context, org ids.ID, domain string, id, scope ids.ID, key, state string, body map[string]any) error {
	actor := domainkit.ActorID(ctx)
	if !s.canonical {
		_, err := s.rt.PartnerTransition(ctx, org, domain, id, actor, key, body)
		return err
	}
	body["account_id"] = actor
	var ack struct {
		Domain string             `json:"domain"`
		Record professionalRecord `json:"record"`
	}
	if err := s.rt.CallBusiness(ctx, org, "POST", "/partner-records/"+domain+"/"+id.String()+"/transitions", key, body, &ack); err != nil {
		return err
	}
	rec := ack.Record
	action, _ := body["action"].(string)
	evidence, _ := body["evidence_refs"].([]ids.ID)
	attrs, _ := body["attributes"].(map[string]any)
	if action == "START_REVIEW" {
		state = "PROFESSIONAL_REVIEW"
	}
	if ack.Domain != domain || rec.ID != id || rec.ScopeID != scope || rec.Version < 1 || rec.State != state || rec.LastAction != action ||
		domain == "professional_appointment" && (rec.PropertyID == nil || *rec.PropertyID != scope) ||
		rec.CounterpartyReference != s.rt.PartnerReference(actor) || rec.Attributes.Account != actor || rec.Attributes.Service != string(platform.ProfessionalServicesService) ||
		attrs != nil && rec.Attributes.Verification != attrs["professional_verification_reference"] ||
		body["external_reference"] != nil && rec.ExternalReference != body["external_reference"] ||
		len(rec.Evidence) < len(evidence) || !slices.Equal(rec.Evidence[len(rec.Evidence)-len(evidence):], evidence) {
		return apperrors.Unavailable("The source did not confirm the requested professional action.")
	}
	return nil
}

func (s *svc) matchesFinding(ctx context.Context, rec professionalRecord, a Appointment, in findingInput, key, verification string) bool {
	return rec.ID.ValidateV7() == nil && rec.Version > 0 && rec.State != "" && rec.ParentID != nil && *rec.ParentID == a.BusinessAppointmentID &&
		rec.ScopeID == a.PropertyID && rec.PropertyID != nil && *rec.PropertyID == a.PropertyID && rec.Kind == in.Kind && rec.Title == in.Title &&
		rec.ExternalReference == "prof-finding:pf-"+key && rec.CounterpartyReference == s.rt.PartnerReference(domainkit.ActorID(ctx)) &&
		rec.Attributes.Verification == verification && rec.Attributes.Service == string(platform.ProfessionalServicesService) &&
		slices.Equal(rec.Evidence, in.EvidenceRefs)
}

func (s *svc) appointmentAuthorization(w http.ResponseWriter, r *http.Request, a Appointment, grant ids.ID, path string) {
	var out struct {
		Grant       ids.ID    `json:"grant_id"`
		Appointment ids.ID    `json:"appointment_id"`
		Allowed     *bool     `json:"allowed"`
		Purpose     *string   `json:"purpose"`
		Policy      string    `json:"download_policy"`
		Expires     time.Time `json:"expires_at"`
	}
	w.Header().Set("Cache-Control", "private, no-store")
	path += "&appointment_id=" + a.BusinessAppointmentID.String()
	if err := s.rt.CallBusiness(r.Context(), a.OrganisationID, http.MethodGet, path, "", nil, &out); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if out.Grant != grant || out.Appointment != a.BusinessAppointmentID || out.Allowed == nil || out.Expires.IsZero() ||
		(out.Policy != "VIEW_ONLY" && out.Policy != "WATERMARKED_DOWNLOAD") {
		domainkit.Fail(w, r, apperrors.Unavailable("The source did not confirm the requested appointment grant."))
		return
	}
	allowed := *out.Allowed && out.Expires.After(s.rt.Now()) && a.State != "CANCELLED"
	domainkit.Data(w, http.StatusOK, map[string]any{"appointment_id": a.ID, "grant_id": grant, "allowed": allowed, "purpose": out.Purpose, "expires_at": out.Expires, "download_policy": out.Policy})
}
