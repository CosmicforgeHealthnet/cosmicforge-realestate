package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func (s *svc) checkTriageMedia(ctx context.Context, buyer, id ids.ID) error {
	m, e := s.rt.MediaMetadata(ctx, id)
	if e != nil {
		return e
	}
	if !domainkit.IsTriageFile(m, id, buyer) || m.Status != "READY" || m.ScanStatus != "CLEAN" {
		return apperrors.Unprocessable("INVALID_TRIAGE_MEDIA", "Use a private scanned request attachment.")
	}
	return nil
}

func saveTriage(ctx context.Context, tx pgx.Tx, id ids.ID, summary *domainkit.JobTriageSummary, v *domainkit.JobTriage) error {
	if v == nil {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO artisan_job_triage(request_id,digest,asset_serial,share_with_lead)
 VALUES($1,$2,nullif($3,''),$4)`, id, summary.Digest, v.Serial, v.Consent); err != nil {
		return err
	}
	for i, media := range v.Files {
		tag, err := tx.Exec(ctx, `INSERT INTO artisan_job_triage_files(request_id,file_index,media_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, id, i, media)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperrors.Conflict("TRIAGE_FILE_USED", "Choose a fresh attachment for this request.")
		}
	}
	return nil
}

func (s *svc) triageEvidence(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input domainkit.VisitPhoto
	if err = httpx.DecodeJSON(w, r, &input, 1024); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	view, err := s.currentJobAccess(ctx, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if input.Version != view.Version || input.Index < 0 || input.Index >= len(view.Media) {
		domainkit.Fail(w, r, missingBooking())
		return
	}
	media := view.Media[input.Index]
	if err = s.checkTriageMedia(ctx, view.Buyer, media); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	receipt := ids.New()
	link, err := s.visitLink(ctx, media, "TRIAGE "+id.String()+" "+receipt.String())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	// A buyer can revoke access or the company can rotate the crew during
	// the Media calls. Recheck before returning the short-lived link.
	current, err := s.currentJobAccess(ctx, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if current.Version != view.Version || current.Buyer != view.Buyer || input.Index >= len(current.Media) || current.Media[input.Index] != media {
		domainkit.Fail(w, r, missingBooking())
		return
	}
	if err = s.recordVisitRead(ctx, visitRead{scope: "TRIAGE", caller: platform.ArtisanService, booking: id, media: media, actor: domainkit.ActorID(ctx), version: input.Version, index: input.Index}, receipt, link); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, link)
}
