package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// ResidentVisitAuthority binds the original customer, unit and actual
// occupancy in one snapshot. Neither an unaccepted agreement nor a
// reservation without a recorded arrival confers any authority.
func (s *Service) ResidentVisitAuthority(ctx context.Context, subj authz.Subject, id ids.ID, role string, before, command ids.ID) (domainkit.ResidentAuthority, error) {
	var out domainkit.ResidentAuthority
	if subj.Kind != authz.KindService || subj.Service != platform.ArtisanService || subj.ActorDomain != platform.DomainMarketplace || subj.ActorID.ValidateV7() != nil {
		return out, supplyDenied()
	}
	if role != "TENANT" && role != "GUEST" || !before.IsZero() && !command.IsZero() {
		return out, notFound("resident_visit")
	}
	var cursor, target *ids.ID
	if !before.IsZero() {
		cursor = &before
	}
	if !command.IsZero() {
		target = &command
	}
	err := s.dbq(ctx).QueryRow(ctx, `WITH occupancy AS(
 SELECT t.property_id,t.unit_id,t.version,t.move_in_at entered,
 least($4::timestamptz,t.ended_at,((t.termination_effective_date+1)::timestamp AT TIME ZONE 'UTC'),((t.end_date+1)::timestamp AT TIME ZONE 'UTC')) departed
 FROM tenancies t WHERE $3='TENANT' AND t.id=$1 AND t.customer_ref_id=$2 AND t.move_in_at IS NOT NULL AND t.status<>'PENDING_MOVE_IN'
 UNION ALL
 SELECT b.property_id,l.unit_id,b.version,b.checked_in_at,least($4::timestamptz,b.checked_out_at)
 FROM shortlet_bookings b JOIN listings l ON b.listing_id=l.id AND l.property_id=b.property_id
 WHERE $3='GUEST' AND b.id=$1 AND b.customer_ref_id=$2 AND b.checked_in_at IS NOT NULL
 AND b.status IN ('CHECKED_IN','CHECKED_OUT','COMPLETED','DISPUTED')
 )
 SELECT h.version,h.entered,h.departed,coalesce((
 SELECT jsonb_agg(jsonb_build_object('command_id',o.id,'digest',o.digest) ORDER BY o.id DESC)
 FROM (SELECT p.id,p.grant_data->>'digest' digest FROM property_supply_orders p
 WHERE p.property_id=h.property_id AND p.approval_id IS NOT NULL AND p.grant_data->>'action'='SUPPLY_SERVICE'
 AND p.grant_data->'terms'->>'unit_id'=h.unit_id::text AND p.projection->'terms'->>'unit_id'=h.unit_id::text
 AND p.projection->>'digest'=p.grant_data->>'digest' AND p.created_at<h.departed
 AND ($5::uuid IS NULL OR p.id<$5) AND ($6::uuid IS NULL OR p.id=$6)
 ORDER BY p.id DESC LIMIT 51) o),'[]'::jsonb)
 FROM occupancy h JOIN property_units u ON u.id=h.unit_id AND u.property_id=h.property_id
 WHERE h.entered<h.departed`, id, subj.ActorID, role, s.now().UTC(), cursor, target).Scan(&out.Version, &out.Start, &out.Until, &out.Orders)
	if isNoRows(err) {
		return out, notFound("resident_visit")
	}
	if err != nil {
		return out, err
	}
	out.Actor, out.Occupancy, out.Relationship = subj.ActorID, id, role
	if len(out.Orders) > 50 {
		out.Orders = out.Orders[:50]
		next := out.Orders[49].Command
		out.Before = &next
	}
	return out, nil
}
