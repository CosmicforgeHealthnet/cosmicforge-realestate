package businesshttp

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func managedDenied() error {
	return apperrors.PermissionDenied("Current manager mandate, scope, limit and exact approval required.")
}

// The organisation sets a cumulative NGN cap on the manager assignment.
// liveManagerAssignment locks that assignment before the delegated receipt
// is inserted, serializing approvals against all earlier supply commitments.
func (h *Handler) checkManagedSupply(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, g domainkit.ManagedGrant, commit bool) error {
	t := g.Terms
	if t.WholesaleBook != nil {
		return managedDenied()
	}
	now := h.Auth.Service.Now()
	limit, ok := hotelInt(attr(&a), "supply_limit_minor")
	if !ok || limit <= 0 || limit > 9000000000000000 || a.Version != t.SourceVersion || !t.Deadline.After(now) && !(g.Action == domainkit.ManagedRental && !commit && g.RentalAuthority != nil && g.RentalAuthority.Allocation != nil) || a.EndsAt == nil || t.Deadline.After(*a.EndsAt) || a.StartsAt != nil && now.Before(*a.StartsAt) || g.Manager.IsZero() || g.Property != a.ScopeID {
		return managedDenied()
	}
	tenant := tenant{Organisation: org}
	if e := tx.QueryRow(ctx, "SELECT state FROM organisations WHERE id=$1 FOR SHARE", org).Scan(&tenant.State); e != nil {
		return e
	}
	if e := h.commercialGate(ctx, tx, tenant, a.ScopeID); e != nil {
		return e
	}
	if t.UnitID != nil {
		var active bool
		e := tx.QueryRow(ctx, `WITH RECURSIVE parents(id) AS (
 SELECT id FROM inventory_nodes WHERE id=$1 AND organisation_id=$2 AND kind='UNIT' AND state='ACTIVE'
 UNION SELECT e.parent_id FROM inventory_edges e JOIN parents p ON p.id=e.child_id WHERE e.organisation_id=$2 AND e.relation='CONTAINS')
 SELECT EXISTS(SELECT FROM parents WHERE id=$3)`, *t.UnitID, org, a.ScopeID).Scan(&active)
		if e != nil {
			return e
		}
		if !active {
			return managedDenied()
		}
	}
	if t.Original != nil {
		var valid bool
		e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM delegated_command_receipts WHERE organisation_id=$1 AND command_id=$2 AND assignment_id=$3 AND state='COMMITTED'
 AND action IN ('SUPPLY_PURCHASE','SUPPLY_RENTAL') AND result->'terms'->>'listing_id'=$4 AND result->'terms'->>'unit_id' IS NOT DISTINCT FROM $5::uuid::text)`, org, *t.Original, g.Assignment, t.Listing.String(), t.UnitID).Scan(&valid)
		if e != nil {
			return e
		}
		if !valid {
			return managedDenied()
		}
	}
	if commit {
		var used int64
		e := tx.QueryRow(ctx, `SELECT coalesce(sum((result->'terms'->>'amount_minor')::bigint),0) FROM delegated_command_receipts
 WHERE organisation_id=$1 AND assignment_id=$2 AND state='COMMITTED' AND action IN ('SUPPLY_PURCHASE','SUPPLY_RENTAL','SUPPLY_SERVICE') AND `+domainkit.OpenSupplyCommitment, org, a.ID).Scan(&used)
		if e != nil {
			return e
		}
		if t.Amount > limit-used {
			return managedDenied()
		}
	}
	return nil
}
func (h *Handler) commitManagedSupply(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerCommandEnvelope) (domainkit.ManagedGrant, error) {
	t, valid := domainkit.ParseManagedTerms(in.Action, in.Payload, h.Auth.Service.Now())
	if !valid || t.ProjectHire != nil || t.RFQ != nil || !in.StepUp || in.ApprovalRequestID == nil || in.PerformedBy == nil || in.PerformedBy.ValidateV7() != nil {
		return domainkit.ManagedGrant{}, managedDenied()
	}
	g := domainkit.ManagedGrant{Command: in.CommandID, Assignment: a.ID, Property: a.ScopeID, Manager: in.AccountID, Actor: *in.PerformedBy, Approval: *in.ApprovalRequestID, Action: in.Action, Digest: in.Digest, Terms: t}
	if e := h.checkManagedSupply(ctx, tx, org, a, g, true); e != nil {
		return g, e
	}
	return g, domainkit.DelegatedSupply(org, a.ID, g).Write(ctx, tx, g.Actor)
}
func (h *Handler) internalManagedSupply(w http.ResponseWriter, r *http.Request) {
	p, e := partnerCaller(r)
	if e != nil || p.Service != platform.ArtisanService {
		reply(w, r, 0, nil, managedDenied())
		return
	}
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var g domainkit.ManagedGrant
	org := p.Delegation.OrganizationID
	e = withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) error {
		rec, e := domainkit.LoadSupply(ctx, tx, org, id, false)
		if e != nil {
			return e
		}
		if rec.Order.State == "PENDING" || rec.Order.UnusedGrantExpired(h.Auth.Service.Now()) {
			return managedDenied()
		}
		if rec.Order.Direct || rec.Order.Pending != nil && (rec.Order.Pending.Action == "ACCEPT" || rec.Order.Pending.Action == "DISPUTE" || rec.Order.Pending.Action == "CANCEL" || rec.Order.Pending.Action == "RETURN_RENTAL") {
			g = rec.RentalGrant(rec.Grant)
			t := tenant{Organisation: org}
			if e = tx.QueryRow(ctx, "SELECT state FROM organisations WHERE id=$1 FOR SHARE", org).Scan(&t.State); e != nil {
				return e
			}
			return h.supplyScope(ctx, tx, t, rec, false)
		}
		e = tx.QueryRow(ctx, `SELECT r.result FROM delegated_command_receipts r JOIN manager_approval_requests ap ON r.approval_id=ap.id AND ap.organisation_id=r.organisation_id AND ap.state='USED' AND ap.digest=r.digest
 WHERE r.organisation_id=$1 AND r.command_id=$2 AND r.state='COMMITTED' AND r.action IN ('SUPPLY_PURCHASE','SUPPLY_SERVICE','SUPPLY_RENTAL','SUPPLY_RETURN')`, org, id).Scan(&g)
		if errors.Is(e, pgx.ErrNoRows) {
			return apperrors.NotFound("SUPPLY_NOT_FOUND", "No accessible supply command.")
		}
		if e != nil {
			return e
		}
		a, e := h.liveManagerAssignment(ctx, tx, org, g.Assignment, g.Manager, g.Property, "maintenance:write")
		if e != nil {
			return e
		}
		g.Decision = rec.Grant.Decision
		g.Origin = rec.Grant.Origin
		g = rec.RentalGrant(g)
		return h.checkManagedSupply(ctx, tx, org, a, g, false)
	})
	w.Header().Set("Cache-Control", "private, no-store")
	reply(w, r, 200, g, e)
}
