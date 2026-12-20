package businesshttp

import (
	"context"
	"errors"
	"strings"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A correction keeps the original provider and approved price. A free-text
// attribute is never sufficient to bypass the single-payee collection rule.
func assignmentRework(ctx context.Context, tx pgx.Tx, t tenant, rec *OpsRecord, stage string, cmd *OpsRecordTransition) error {
	value, supplied := cmd.Attributes["rework_of"]
	if !supplied {
		return nil
	}
	reject := apperrors.Conflict("REWORK_SOURCE_CHANGED", "Use the completed original assignment for the same provider and work order under rework.")
	if stage != "create" && stage != "after:CREATE" {
		return reject
	}
	raw, _ := value.(string)
	prior, err := ids.ParseV7(raw)
	if err != nil || rec.ParentID == nil || rec.Kind != "ARTISAN" || rec.AmountMinor != nil {
		return reject
	}
	if stage == "after:CREATE" {
		_, err = tx.Exec(ctx, `INSERT INTO business_maintenance_rework(organisation_id,work_order_id,original_id,assignment_id)
     VALUES($1,$2,$3,$4)`, t.Organisation, *rec.ParentID, prior, rec.ID)
		return err
	}
	actor, err := ids.ParseV7(strings.TrimPrefix(rec.CounterpartyReference, string(platform.ArtisanService)+":account:"))
	if err != nil || PartnerReference(platform.ArtisanService, actor) != rec.CounterpartyReference {
		return reject
	}
	var confirmed ids.ID
	err = tx.QueryRow(ctx, `SELECT p.id FROM provider_assignment_refs p
 JOIN work_orders w ON w.id=p.parent_id AND w.organisation_id=p.organisation_id AND w.scope_id=p.scope_id
 WHERE p.id=$1 AND p.organisation_id=$2 AND p.parent_id=$3 AND p.scope_id=$4 AND p.counterparty_reference=$5
 AND p.kind='ARTISAN' AND p.state='COMPLETED' AND NOT p.attributes ? 'rework_of' AND w.state='REWORK'
 AND NOT EXISTS(SELECT FROM business_maintenance_rework r WHERE r.assignment_id=p.id)
 FOR SHARE OF p,w`, prior, t.Organisation, *rec.ParentID, rec.ScopeID, rec.CounterpartyReference).Scan(&confirmed)
	if errors.Is(err, pgx.ErrNoRows) {
		return reject
	}
	return err
}
