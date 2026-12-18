package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A revisit records work actually performed, never buyer acceptance.
// Diagnosis, further repair and the customer's decision remain separate.
func (s *svc) workmanshipRevisit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Version  int64     `json:"version"`
		Media    ids.ID    `json:"media_id"`
		Detail   string    `json:"detail"`
		Occurred time.Time `json:"occurred_at"`
	}
	pre := func(ctx context.Context) error {
		if input.Media.ValidateV7() != nil || input.Version < 1 || !jobText(input.Detail) || len(input.Detail) > 1000 || input.Occurred.IsZero() || input.Occurred.After(s.rt.Now()) {
			return apperrors.InvalidRequest("Specify the visit time, findings and evidence on the inspected claim.")
		}
		return s.rt.VerifyEvidence(ctx, domainkit.ActorID(ctx), []ids.ID{input.Media})
	}
	s.rt.CommandWithPre(w, r, "workmanship.revisit", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var warranty ids.ID
		var version int64
		err := tx.QueryRow(ctx, `UPDATE vendor_warranty_claims c SET version=c.version+1
 FROM artisan_warranty_jobs w JOIN artisan_service_bookings b ON b.id=w.booking_id
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id
 WHERE c.id=$1 AND (c.workmanship_id=w.workmanship_id OR c.service_warranty_id=w.service_warranty_id) AND m.account_id=$2 AND m.membership='OWNER'
 AND c.state='INSPECTED' AND c.version=$3 AND c.submitted_at<=$4
 AND NOT EXISTS(SELECT FROM artisan_claim_revisits v WHERE v.claim_id=c.id AND v.occurred_at>=$4)
 RETURNING coalesce(c.workmanship_id,c.service_warranty_id),c.version`, id, domainkit.ActorID(ctx), input.Version, input.Occurred).Scan(&warranty, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, claimConflict()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		change, err := s.claimChange(ctx, tx, warranty, id, version, "INSPECTED", input.Detail)
		if err != nil {
			return domainkit.Change{}, err
		}
		tag, err := tx.Exec(ctx, "INSERT INTO artisan_claim_revisits(claim_id,version,media_id,occurred_at) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", id, version, input.Media, input.Occurred)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, claimConflict()
		}
		change.Audit.Action = "workmanship_claim.revisit"
		return change, nil
	})
}
