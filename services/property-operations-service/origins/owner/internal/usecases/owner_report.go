package usecases

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Historical updates have no proof marker and retain their original
// direct Media authorization. A marked report must always use the signed
// Professional read, even when the Owner service has other file grants.
func (s *Service) professionalReportEvidence(ctx context.Context, subj authz.Subject, e events.Envelope, p ProfessionalUpdateEvent) (Evidence, error) {
	var marker struct {
		Version json.RawMessage `json:"report_proof_version"`
	}
	if err := json.Unmarshal(e.Payload, &marker); err != nil {
		return Evidence{}, precondition("REPORT_PROOF_INVALID", "Invalid report metadata.")
	}
	if len(marker.Version) == 0 {
		return s.CheckProviderEvidence(ctx, subj, p.MediaRefs(), "DOCUMENT", "IMAGE")
	}
	if _, err := s.requireProvider(ctx, subj, platform.DomainProfessionalServices); err != nil {
		return Evidence{}, err
	}
	invalid := func() (Evidence, error) {
		return Evidence{}, precondition("REPORT_PROOF_INVALID", "Professional report evidence does not match the appointment.")
	}
	if string(marker.Version) != "1" || p.Type != "REPORT" || !p.ReportSigned || p.ReportMediaID == nil || p.ReportMediaID.ValidateV7() != nil ||
		p.ExternalRef == nil || p.AppointmentID.ValidateV7() != nil || p.ProfessionalRef.ValidateV7() != nil ||
		e.AggregateType != "owner_engagement" || e.AggregateID.ValidateV7() != nil || len(p.Findings) > 100 {
		return invalid()
	}
	update, err := ids.ParseV7(*p.ExternalRef)
	if err != nil {
		return invalid()
	}
	if s.Projects == nil {
		return Evidence{}, unavailable("Professional report validation", "professional-services-service")
	}
	var reply struct{ Data domainkit.OwnerReportProof }
	path := "/internal/v1/professionals/owner-engagements/" + e.AggregateID.String() + "/updates/" + update.String() + "/evidence"
	if err = s.Projects.Do(ctx, httpx.Request{Method: http.MethodGet, Path: path}, &reply); err != nil {
		return Evidence{}, httpx.ToAppError(err)
	}
	proof := reply.Data
	files := uniqueIDs(p.MediaRefs())
	if proof.EngagementID != e.AggregateID || proof.UpdateID != update || proof.AppointmentID != p.AppointmentID || proof.ProfessionalRef != p.ProfessionalRef ||
		proof.Digest == "" || proof.Digest != domainkit.OwnerReportDigest(e.Payload) || len(proof.Files) != len(files) {
		return invalid()
	}
	ev := Evidence{checked: make(map[ids.ID]media.Media, len(files))}
	for i, id := range files {
		m := proof.Files[i]
		if !domainkit.OwnerReportFile(m, proof.AccountID, id, i == 0) {
			return invalid()
		}
		ev.checked[id] = media.Media{MediaID: id, OwnerDomain: m.OwnerDomain, OwnerType: m.OwnerType, OwnerID: m.OwnerID, MediaClass: m.Class, AccessClassification: m.Classification, Status: m.Status}
	}
	return ev, nil
}
