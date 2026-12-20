package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"slices"
)

func (s *Service) supplySuccessor(ctx context.Context, manager, assignment, property ids.ID) (db.ManagerAssignment, error) {
	tx := mustTx(ctx)
	if _, e := tx.Exec(ctx, "SELECT id FROM manager_assignments WHERE id=$1 FOR SHARE", assignment); e != nil {
		return db.ManagerAssignment{}, e
	}
	a, p, e := s.liveManagerAssignment(ctx, tx, manager, assignment, property)
	if e != nil {
		return a, e
	}
	if !slices.Contains(p.Capabilities, string(authz.CapMaintenanceApprove)) {
		return a, supplyDenied()
	}
	return a, nil
}

func (s *Service) HandoverSupply(ctx context.Context, subj authz.Subject, id ids.ID, in domainkit.SupplyHandoverInput) (domainkit.SupplyOrder, error) {
	return s.withSupply(ctx, subj, id, true, func(ctx context.Context, rec *domainkit.SupplyRecord) error {
		if e := rec.Handover(in, s.now()); e != nil {
			return e
		}
		if in.Action == "REVOKE" {
			return nil
		}
		if e := s.supplyAuthority(ctx, *rec, true); e != nil {
			return e
		}
		old, e := s.q.GetManagerAssignment(ctx, mustTx(ctx), rec.Grant.Assignment)
		if e != nil {
			return e
		}
		if old.Status != "REVOKED" && old.Status != "EXPIRED" && s.now().Before(old.EndsAt) {
			return supplyDenied()
		}
		t := in.Target
		a, e := s.supplySuccessor(ctx, t.Manager, t.Assignment, rec.Order.Property)
		if e != nil {
			return e
		}
		if a.CreatedByAccount != rec.Principal || t.PermissionVersion != int64(a.CurrentPermissionVersion) || t.Expires.After(a.EndsAt) {
			return supplyDenied()
		}
		return nil
	})
}

func (s *Service) ManagedSupplyHandovers(ctx context.Context, subj authz.Subject, property, assignment ids.ID) ([]domainkit.SupplyHandoverStatus, error) {
	manager, e := managerActor(subj)
	if e != nil {
		return nil, e
	}
	var out []domainkit.SupplyHandoverStatus
	e = s.InTx(ctx, func(ctx context.Context) error {
		a, e := s.supplySuccessor(ctx, manager, assignment, property)
		if e != nil {
			return e
		}
		if _, _, e = s.projectAuthority(ctx, property, a.CreatedByAccount); e != nil {
			return e
		}
		out, e = domainkit.SupplyHandovers(ctx, mustTx(ctx), a.CreatedByAccount, property, a.ID, manager, int64(a.CurrentPermissionVersion), s.now())
		return e
	})
	return out, e
}
