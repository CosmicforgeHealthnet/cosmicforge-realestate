package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// reportFiles is called both on submission and on Owner consumption. No
// access policy is created or replaced. Only the recorded uploader's own
// restricted, scanned report and finding evidence may cross this boundary.
func (s *svc) reportFiles(ctx context.Context, account ids.ID, in ownerUpdateInput) ([]domainkit.MediaRef, error) {
	if in.Type != "REPORT" || !in.ReportSigned || in.ReportMediaID == nil || len(in.Findings) > 100 {
		return nil, apperrors.Unprocessable("REPORT_INVALID", "A signed report is required.")
	}
	files := []ids.ID{*in.ReportMediaID}
	for _, f := range in.Findings {
		if f.MediaID != nil {
			files = append(files, *f.MediaID)
		}
	}
	seen := make(map[ids.ID]bool)
	out := make([]domainkit.MediaRef, 0, len(files))
	for i, id := range files {
		if seen[id] {
			continue
		}
		seen[id] = true
		m, err := s.rt.MediaMetadata(ctx, id)
		if err != nil {
			return nil, err
		}
		if !domainkit.OwnerReportFile(m, account, id, i == 0) {
			return nil, apperrors.Unprocessable("REPORT_EVIDENCE_INVALID", "Use only your own ready, restricted report and finding files.")
		}
		out = append(out, m)
	}
	return out, nil
}

// ownerReportEvidence only accepts the retained Individual Owner source.
// Media identifiers come from the append-only report, never a request list.
func (s *svc) ownerReportEvidence(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Cache-Control", "no-store")
	if _, err := domainkit.RequireCaller(ctx, platform.IndividualOwnerService); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	uid, err := pathID(r, "update_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	proof := domainkit.OwnerReportProof{EngagementID: id, UpdateID: uid}
	var raw []byte
	err = s.rt.Pool.QueryRow(ctx, `SELECT e.owner_appointment_id,e.professional_ref,e.professional_account_id,u.body
 FROM owner_engagements e JOIN owner_engagement_updates u ON u.engagement_id=e.id AND u.created_by=e.professional_account_id
 JOIN professional_profiles p ON p.account_id=e.professional_account_id
 WHERE e.id=$1 AND u.id=$2 AND u.update_type='REPORT' AND e.status IN ('IN_PROGRESS','REPORT_SUBMITTED','ACCEPTED','DISPUTED')
 AND e.professional_ref IN (p.account_id,p.id)`, id, uid).Scan(&proof.AppointmentID, &proof.ProfessionalRef, &proof.AccountID, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("OWNER_REPORT_NOT_FOUND", "No such report on this engagement.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var update struct {
		ownerUpdateInput
		Appointment ids.ID `json:"appointment_id"`
		Ref         ids.ID `json:"professional_ref"`
		Update      ids.ID `json:"external_ref"`
		Version     int    `json:"report_proof_version"`
	}
	if json.Unmarshal(raw, &update) != nil || update.Appointment != proof.AppointmentID || update.Ref != proof.ProfessionalRef || update.Update != uid || update.Version != 1 {
		domainkit.Fail(w, r, apperrors.NotFound("OWNER_REPORT_NOT_FOUND", "No such report on this engagement."))
		return
	}
	proof.Digest = domainkit.OwnerReportDigest(raw)
	proof.Files, err = s.reportFiles(ctx, proof.AccountID, update.ownerUpdateInput)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, proof)
}
