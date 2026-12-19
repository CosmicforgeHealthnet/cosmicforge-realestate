package usecases

import (
	"context"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/media-document-service/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type HoldRequest struct {
	Case   ids.ID `json:"case_id"`
	Action string `json:"action"`
}

// Case retention is independent of access. The source that requested
// retention can release only its own hold, never another case or class rule.
func (s *Service) CaseHoldTx(ctx context.Context, tx pgx.Tx, p domain.Principal, id ids.ID, in HoldRequest) error {
	m, err := s.lock(ctx, tx, id)
	if err != nil {
		return err
	}
	if !domain.CanManage(ref(m), p) {
		return domain.ErrNotFound()
	}
	if in.Case.ValidateV7() != nil || (in.Action != "PLACE" && in.Action != "RELEASE") {
		return apperrors.InvalidRequest("Choose a case and a hold action.")
	}
	if m.Status != string(domain.StatusReady) {
		return apperrors.Conflict(domain.CodeNotReady, "Only ready evidence can be retained.")
	}
	sql := `INSERT INTO media_case_holds(media_id,case_id,source_service,placed_at) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`
	if in.Action == "RELEASE" {
		sql = `UPDATE media_case_holds SET released_at=$4 WHERE media_id=$1 AND case_id=$2 AND source_service=$3 AND released_at IS NULL`
	}
	tag, err := tx.Exec(ctx, sql, id, in.Case, string(p.Service), s.now())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return apperrors.Conflict("MEDIA_HOLD_CHANGED", "The source case hold has changed.")
	}
	_, err = s.audit.Record(ctx, tx, audit.Event{Action: "media.hold_" + strings.ToLower(in.Action), TargetType: "media", TargetID: id, Metadata: map[string]any{"case_id": in.Case.String(), "source_service": string(p.Service)}})
	return err
}

// Access checks enforce expiry even if this reconciliation worker is stopped.
func (s *Service) ExpireCaseGrants(ctx context.Context) (int, error) {
	ctx = jobCtx(ctx, "media-case-expiry")
	n := 0
	err := database.WithTx(ctx, s.db, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH due AS (SELECT policy_id FROM access_policies WHERE revoked_at IS NULL AND expires_at<=$1
 ORDER BY expires_at,policy_id LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE access_policies p SET revoked_at=$1 FROM due WHERE p.policy_id=due.policy_id
 RETURNING p.media_id,p.policy_id,p.case_id`, s.now())
		if err != nil {
			return err
		}
		type expired struct{ Media, Policy, Case ids.ID }
		batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[expired])
		if err != nil {
			return err
		}
		n = len(batch)
		for _, grant := range batch {
			if _, err = s.audit.Record(ctx, tx, audit.Event{Action: "media.case_grant_expired", ActorType: audit.ActorSystem, TargetType: "media", TargetID: grant.Media, Metadata: map[string]any{"case_id": grant.Case.String(), "policy_id": grant.Policy.String()}}); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}
