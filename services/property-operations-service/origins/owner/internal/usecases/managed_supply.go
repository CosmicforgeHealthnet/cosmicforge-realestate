package usecases

import (
	"context"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func supplyDenied() error {
	return apperrors.PermissionDenied("Current owner mandate, scope, limit and exact approval required.")
}

// Count committed supply commands once alongside manager maintenance spend.
// A pending or denied command never consumes the owner's monthly limit.
const managedMonthlySpend = `SELECT coalesce(sum(amount_minor),0) FROM (
 SELECT amount_minor FROM maintenance_approvals WHERE assignment_id=$1 AND approved_via='MANAGER' AND decision='APPROVED'
 AND currency=$2 AND created_at>=date_trunc('month',$3::timestamptz)
 UNION ALL SELECT (result->'terms'->>'amount_minor')::bigint FROM delegated_command_receipts
 WHERE assignment_id=$1 AND state='COMMITTED' AND action IN ('SUPPLY_PURCHASE','SUPPLY_SERVICE','SUPPLY_RENTAL')
 AND result->'terms'->>'currency'=$2 AND created_at>=date_trunc('month',$3::timestamptz) AND ` + domainkit.OpenSupplyCommitment + `
) spend`

func (s *Service) checkManagedSupply(ctx context.Context, g domainkit.ManagedGrant, a db.ManagerAssignment, p db.ManagerPermission, commit bool) error {
	t := g.Terms
	if t.WholesaleBook != nil {
		return supplyDenied()
	}
	if g.Manager != a.ManagerRefID || g.Property != a.PropertyID || t.SourceVersion != int64(p.VersionNo) || t.Currency != p.Currency || !slices.Contains(p.Capabilities, string(authz.CapMaintenanceApprove)) || !t.Deadline.After(s.now()) && !(g.Action == domainkit.ManagedRental && !commit && g.RentalAuthority != nil && g.RentalAuthority.Allocation != nil) || t.Deadline.After(a.EndsAt) || t.Amount > p.SpendLimitMinor {
		return supplyDenied()
	}
	if _, _, e := s.projectAuthority(ctx, g.Property, a.CreatedByAccount); e != nil {
		return e
	}
	tx := mustTx(ctx)
	if t.UnitID != nil {
		var ok bool
		if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM property_units WHERE id=$1 AND property_id=$2 AND status='ACTIVE' FOR SHARE)", *t.UnitID, g.Property).Scan(&ok); e != nil {
			return e
		}
		if !ok {
			return supplyDenied()
		}
	}
	if t.Original != nil {
		var ok bool
		e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM delegated_command_receipts WHERE command_id=$1 AND assignment_id=$2 AND state='COMMITTED' AND action IN ('SUPPLY_PURCHASE','SUPPLY_RENTAL')
 AND result->'terms'->>'listing_id'=$3 AND result->'terms'->>'unit_id' IS NOT DISTINCT FROM $4::uuid::text)`, *t.Original, g.Assignment, t.Listing.String(), t.UnitID).Scan(&ok)
		if e != nil {
			return e
		}
		if !ok {
			return supplyDenied()
		}
	}
	if commit && p.PeriodLimitMinor != nil {
		var used int64
		if e := tx.QueryRow(ctx, managedMonthlySpend, g.Assignment, t.Currency, s.now()).Scan(&used); e != nil {
			return e
		}
		if t.Amount > *p.PeriodLimitMinor-used {
			return supplyDenied()
		}
	}
	return nil
}

func (s *Service) approveManagedSupply(ctx context.Context, in DelegatedCommandInput, a db.ManagerAssignment) (domainkit.ManagedGrant, error) {
	t, valid := domainkit.ParseManagedTerms(in.Action, in.Payload, s.now())
	if !valid || t.ProjectHire != nil || t.RFQ != nil || !in.StepUp || in.ApprovalRequestID == nil || in.PerformedBy == nil || in.PerformedBy.ValidateV7() != nil || in.PermissionVersion == nil || int64(*in.PermissionVersion) != t.SourceVersion {
		return domainkit.ManagedGrant{}, supplyDenied()
	}
	g := domainkit.ManagedGrant{Command: in.CommandID, Assignment: a.ID, Property: a.PropertyID, Manager: a.ManagerRefID, Actor: *in.PerformedBy, Approval: *in.ApprovalRequestID, Action: in.Action, Digest: in.Digest, Terms: t}
	_, p, e := s.liveManagerAssignment(ctx, mustTx(ctx), g.Manager, g.Assignment, g.Property)
	if e != nil {
		return g, e
	}
	if e = s.checkManagedSupply(ctx, g, a, p, true); e != nil {
		return g, e
	}
	authority, _, e := s.projectAuthority(ctx, g.Property, a.CreatedByAccount)
	if e != nil {
		return g, e
	}
	return g, s.saveSupply(ctx, domainkit.DelegatedSupply(a.CreatedByAccount, authority, g), g.Actor)
}

// A signed provider fetches the committed source receipt before reserving.
// Expired, suspended, replaced and revoked assignments fail closed.
func (s *Service) ManagedSupply(ctx context.Context, subj authz.Subject, id ids.ID) (domainkit.ManagedGrant, error) {
	var g domainkit.ManagedGrant
	if subj.Kind != authz.KindService || subj.Service != platform.ArtisanService {
		return g, supplyDenied()
	}
	e := s.InTx(ctx, func(ctx context.Context) error {
		tx := mustTx(ctx)
		var owner ids.ID
		e := tx.QueryRow(ctx, "SELECT principal_id FROM property_supply_orders WHERE id=$1 AND approval_id IS NOT NULL", id).Scan(&owner)
		if isNoRows(e) {
			return notFound("managed_supply")
		}
		if e != nil {
			return e
		}
		rec, e := domainkit.LoadSupply(ctx, tx, owner, id, false)
		if e != nil {
			return e
		}
		if rec.Order.UnusedGrantExpired(s.now()) {
			return supplyDenied()
		}
		if rec.Order.Direct || rec.Order.Pending != nil && (rec.Order.Pending.Action == "ACCEPT" || rec.Order.Pending.Action == "DISPUTE" || rec.Order.Pending.Action == "CANCEL" || rec.Order.Pending.Action == "RETURN_RENTAL") {
			g = rec.RentalGrant(rec.Grant)
			return s.supplyAuthority(ctx, rec, true)
		}
		err := tx.QueryRow(ctx, `SELECT r.result FROM delegated_command_receipts r JOIN manager_approval_requests ap ON r.approval_id=ap.id AND ap.state='USED' AND ap.digest=r.digest
 JOIN manager_assignments a ON a.id=r.assignment_id
 WHERE r.command_id=$1 AND r.state='COMMITTED' AND r.action IN ('SUPPLY_PURCHASE','SUPPLY_SERVICE','SUPPLY_RENTAL','SUPPLY_RETURN') FOR SHARE OF a,ap`, id).Scan(&g)
		if isNoRows(err) {
			return notFound("managed_supply")
		}
		if err != nil {
			return err
		}
		a, p, err := s.liveManagerAssignment(ctx, tx, g.Manager, g.Assignment, g.Property)
		if err != nil {
			return err
		}
		g.Decision = rec.Grant.Decision
		g.Origin = rec.Grant.Origin
		g = rec.RentalGrant(g)
		return s.checkManagedSupply(ctx, g, a, p, false)
	})
	return g, e
}
