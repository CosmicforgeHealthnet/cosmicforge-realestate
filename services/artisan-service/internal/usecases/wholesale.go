package usecases

import (
	"context"
	"errors"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func wholesaleUnavailable() error {
	return apperrors.Conflict("WHOLESALE_CHANGED", "Check the approved wholesale model, quantity and commercial terms. Use a separate wholesale checkout.")
}

// The commercial model must belong to the same application and active
// category as the approved product, even when another role shares its owner.
func requireWholesale(ctx context.Context, tx pgx.Tx, product ids.ID, version int64) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT true FROM vendor_products p
 JOIN vendor_publication_reviews v ON v.product_id=p.id AND v.version=p.version AND v.decision='KEEP'
 JOIN provider_category_verification_cases c ON c.id=v.category_case_id AND c.workspace_id=p.workspace_id AND c.provider_role='VENDOR'
 JOIN provider_role_applications a ON a.flow_id=c.application_flow_id AND a.role='VENDOR' AND a.state='EVIDENCE_REQUIRED' AND a.details->'merchant_models' ? 'WHOLESALE'
 JOIN provider_category_grants g ON g.category_case_id=c.id AND g.workspace_id=c.workspace_id AND g.state='ACTIVE'
 JOIN provider_role_grants r ON r.id=g.role_id AND r.role='VENDOR' AND r.state='ACTIVE'
 JOIN provider_eligibility_reviews proof ON proof.category_case_id=c.id AND proof.state='APPROVED' AND proof.expires_at>clock_timestamp()
 WHERE p.id=$1 AND p.version=$2 AND p.state='PUBLISHED' AND p.recall_state=''
 FOR SHARE OF p,v,c,a,g,r,proof`, product, version).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return wholesaleUnavailable()
	}
	return err
}
