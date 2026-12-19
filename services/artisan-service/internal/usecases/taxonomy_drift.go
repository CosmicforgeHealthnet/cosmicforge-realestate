package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Discovery checks the effective policy synchronously. Independently catch up
// seller state, including stale reviews created while a revision was in flight.
// Compare against the latest effective policy, never against a delayed event.
const staleProducts = `WITH stale AS (
 SELECT p.id,p.version,p.workspace_id,p.category_type_id,r.policy_id,live.id AS effective,v.payload->'variants' AS variants
 FROM vendor_products p JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
 JOIN vendor_publication_reviews r ON r.product_id=p.id AND r.version=p.version
 JOIN LATERAL (SELECT id FROM provider_publication_policies WHERE type_id=p.category_type_id AND effective_at<=now() ORDER BY revision DESC LIMIT 1) live ON true
 WHERE p.state IN ('PUBLISHED','UNDER_REVIEW') AND live.id<>r.policy_id
 ORDER BY p.id LIMIT 50 FOR UPDATE OF p SKIP LOCKED)
 UPDATE vendor_products p SET state='PAUSED',updated_at=now() FROM stale t WHERE p.id=t.id AND p.version=t.version
 RETURNING t.id,t.version,t.workspace_id,t.category_type_id,t.policy_id,t.effective,t.variants`

const staleServices = `WITH stale AS (
 SELECT s.id,s.version,s.workspace_id,s.service_type_id,r.policy_id,live.id AS effective
 FROM artisan_services s JOIN artisan_service_reviews r ON r.service_id=s.id AND r.version=s.version
 JOIN LATERAL (SELECT id FROM provider_publication_policies WHERE type_id=s.service_type_id AND effective_at<=now() ORDER BY revision DESC LIMIT 1) live ON true
 WHERE s.state IN ('PUBLISHED','UNDER_REVIEW') AND live.id<>r.policy_id
 ORDER BY s.id LIMIT 50 FOR UPDATE OF s SKIP LOCKED)
 UPDATE artisan_services s SET state='PAUSED',updated_at=now() FROM stale t WHERE s.id=t.id AND s.version=t.version
 RETURNING t.id,t.version,t.workspace_id,t.service_type_id,t.policy_id,t.effective,'[]'::jsonb`

func (s *svc) reconcileListingPolicies(ctx context.Context, tx pgx.Tx) error {
	type stale struct {
		ID                                   ids.ID
		Version                              int64
		Workspace, Type, Reviewed, Effective ids.ID
		Variants                             []productVariant
	}
	for _, batch := range []struct{ kind, sql string }{{"product", staleProducts}, {"service", staleServices}} {
		rows, e := tx.Query(ctx, batch.sql)
		if e != nil {
			return e
		}
		items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[stale])
		if e != nil {
			return e
		}
		for _, x := range items {
			if batch.kind == "product" {
				e = s.productChanged(ctx, tx, productView{ID: x.ID, Version: x.Version, State: "PAUSED", productDraft: productDraft{Variants: x.Variants}})
			} else {
				e = s.emit(ctx, tx, "artisan.service.withdrawn.v1", "service_offering", x.ID, map[string]any{"id": x.ID, "version": x.Version, "service_type_id": x.Type})
			}
			if e != nil {
				return e
			}
			if _, e = s.rt.Audit.Record(ctx, tx, audit.Event{Action: "taxonomy.review_required", TargetType: batch.kind, TargetID: x.ID, Changes: map[string]any{
				"version": x.Version, "workspace_id": x.Workspace, "reviewed_policy_id": x.Reviewed, "effective_policy_id": x.Effective, "state": "PAUSED",
			}}); e != nil {
				return e
			}
		}
	}
	return nil
}
