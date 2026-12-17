package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Lock the role before its categories, in the same order as review reconciliation.
// Reads still enforce the deadline even when this sweep has not run yet.
func (s *svc) expireGrants(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT g.id,g.workspace_id,g.role,g.state FROM provider_role_grants g WHERE EXISTS(
 SELECT 1 FROM provider_category_grants c JOIN provider_eligibility_reviews r ON r.category_case_id=c.category_case_id
 WHERE c.role_id=g.id AND c.state IN ('ACTIVE','UNDER_REVIEW') AND r.expires_at<=now())
 ORDER BY g.id LIMIT 100 FOR UPDATE OF g SKIP LOCKED`)
		if err != nil {
			return err
		}
		type grant struct {
			ID, Workspace ids.ID
			Role, State   string
		}
		roles, err := pgx.CollectRows(rows, pgx.RowToStructByPos[grant])
		if err != nil {
			return err
		}
		for _, g := range roles {
			rows, err := tx.Query(ctx, `UPDATE provider_category_grants c SET state='EXPIRED',version=version+1
 FROM provider_eligibility_reviews r WHERE c.role_id=$1 AND c.category_case_id=r.category_case_id
 AND c.state IN ('ACTIVE','UNDER_REVIEW') AND r.expires_at<=now()
 RETURNING c.category_case_id,c.category_key,c.version`, g.ID)
			if err != nil {
				return err
			}
			type category struct {
				ID      ids.ID
				Key     string
				Version int64
			}
			expired, err := pgx.CollectRows(rows, pgx.RowToStructByPos[category])
			if err != nil {
				return err
			}
			for _, c := range expired {
				e, err := s.rt.Event(ctx, "artisan.category.eligibility_changed.v1", "category_case", c.ID, map[string]any{"workspace_id": g.Workspace, "role": g.Role, "category_key": c.Key, "state": "EXPIRED", "version": c.Version, "reason": "PROOF_EXPIRED"})
				if err != nil {
					return err
				}
				if err = s.rt.Outbox.Add(ctx, tx, e); err != nil {
					return err
				}
			}
			if len(expired) == 0 || g.State != "ACTIVE" && g.State != "UNDER_REVIEW" {
				continue
			}
			var valid bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM provider_category_grants WHERE role_id=$1 AND state=$2)`, g.ID, g.State).Scan(&valid)
			if err != nil {
				return err
			}
			if !valid {
				change, err := s.recordRole(ctx, tx, g.ID, g.Workspace, g.Role, "EXPIRED", "PROOF_EXPIRED")
				if err != nil {
					return err
				}
				if err = s.rt.Commit(ctx, tx, change); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
