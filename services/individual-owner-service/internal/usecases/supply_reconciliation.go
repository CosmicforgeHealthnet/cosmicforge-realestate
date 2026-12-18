package usecases

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func (s *Service) ReconcileSupplyOrders(ctx context.Context, limit int) error {
	worker := domainkit.SupplyPoller{Pool: s.Pool, Provider: s.Suppliers, Payment: s.SupplyPayments, Domain: platform.DomainIndividualOwner, Entity: s.SupplyEntity, Now: s.now}
	worker.Commit = func(ctx context.Context, record domainkit.SupplyRecord) error {
		return s.InTx(ctx, func(ctx context.Context) error {
			changed, e := record.WriteObservation(ctx, mustTx(ctx), platform.IndividualOwnerService)
			if e != nil || !changed {
				return e
			}
			o := record.Order
			if e = s.record(ctx, "supply.order.reconciled", "supply_order", o.ID, map[string]any{"version": o.Version, "state": o.State}, map[string]any{"source_service": platform.IndividualOwnerService}); e != nil {
				return e
			}
			return s.publish(ctx, "owner.supply_order.changed.v1", "supply_order", o.ID, ProjectChange{o.ID, o.Version, o.State})
		})
	}
	return errors.Join(s.recoverRFQ(ctx, limit), worker.Refresh(ctx, limit))
}
