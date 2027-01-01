package authority

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const (
	MarketScope      Work = "market_scope"
	DevelopmentScope Work = "development_scope"
	MarketOffer      Work = "market_offer"
	DevelopmentOffer Work = "development_offer"
)

// OfferReference resolves only the company in WorkspaceScope. Properties must
// have an unambiguous canonical grant. Parcels and developments have no
// canonical property identity and keep their company inventory IDs. The
// origin still enforces the user's live permissions on that exact node.
func (s *Store) OfferReference(ctx context.Context, session Session, workspace ids.ID, scope OriginScope, kind Work, input ids.ID) (value, property ids.ID, err error) {
	if input.ValidateV7() != nil || scope.OrganizationID.IsZero() {
		return ids.Nil, ids.Nil, ErrUnavailable
	}
	switch kind {
	case MarketScope, DevelopmentScope:
		var parcel, development, canonical bool
		err = s.pool.QueryRow(ctx, `SELECT
    EXISTS(SELECT 1 FROM po_business.inventory_nodes WHERE organisation_id=$1 AND id=$2 AND kind='PARCEL'),
    EXISTS(SELECT 1 FROM po_business.inventory_nodes WHERE organisation_id=$1 AND id=$2 AND kind='DEVELOPMENT'),
    EXISTS(SELECT 1 FROM property_operations.properties WHERE id=$2)`, scope.OrganizationID, input).Scan(&parcel, &development, &canonical)
		if err != nil {
			return ids.Nil, ids.Nil, err
		}
		if canonical && !parcel && !development && kind == MarketScope {
			granted, e := s.WorkProperty(ctx, session, workspace, input, Business, scope)
			if e != nil {
				return ids.Nil, ids.Nil, e
			}
			return granted.PropertyID, input, nil
		}
		if !canonical && ((kind == MarketScope && parcel) || (kind == DevelopmentScope && development)) {
			return input, ids.Nil, nil
		}
	case MarketOffer, DevelopmentOffer:
		var node ids.ID
		var nodeKind string
		err = s.pool.QueryRow(ctx, `SELECT o.scope_id,o.scope_kind
   FROM po_business.market_offers o JOIN po_business.inventory_nodes n
    ON n.organisation_id=o.organisation_id AND n.id=o.scope_id AND n.kind=o.scope_kind
   WHERE o.organisation_id=$1 AND o.id=$2 AND (
     ($3 AND o.scope_kind='DEVELOPMENT' AND o.kind='OFF_PLAN' AND o.property_id IS NULL) OR
     (NOT $3 AND ((o.scope_kind='PARCEL' AND o.kind IN ('LAND_SALE','LAND_LEASE') AND o.property_id IS NULL)
        OR (o.scope_kind='PROPERTY' AND o.kind IN ('RENT','SALE','COMMERCIAL_LEASE') AND o.property_id=o.scope_id))))`, scope.OrganizationID, input, kind == DevelopmentOffer).Scan(&node, &nodeKind)
		if errors.Is(err, pgx.ErrNoRows) {
			return ids.Nil, ids.Nil, ErrUnavailable
		}
		if err != nil {
			return ids.Nil, ids.Nil, err
		}
		if nodeKind == "PROPERTY" {
			canonical, _, e := s.WorkRecord(ctx, session, workspace, SourceProperty, node, Business, scope)
			if e != nil {
				return ids.Nil, ids.Nil, e
			}
			return input, canonical, nil
		}
		return input, ids.Nil, nil
	}
	return ids.Nil, ids.Nil, ErrUnavailable
}
