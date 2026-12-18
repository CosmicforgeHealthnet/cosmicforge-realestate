package businesshttp

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func (h *Handler) ReconcileSupplyOrders(ctx context.Context, limit int) error {
	worker := domainkit.SupplyPoller{Pool: h.Auth.Service.Pool, Provider: h.Suppliers, Payment: h.SupplyPayments, Domain: platform.DomainBusinessOperations, Entity: "cosmicforge-ng", Now: h.Auth.Service.Now}
	worker.Commit = func(ctx context.Context, record domainkit.SupplyRecord) error {
		return withServiceTx(ctx, h, func(ctx context.Context, tx pgx.Tx) error {
			changed, e := record.WriteObservation(ctx, tx, platform.BusinessOperationsService)
			if e != nil || !changed {
				return e
			}
			o := record.Order
			return h.opsCommit(ctx, tx, tenant{Organisation: record.Principal}, o.Property, o.ID, "supply_order", "RECONCILE", "", o.State, "finance.supply_order.changed.v1", o.Version, map[string]any{"digest": o.Digest})
		})
	}
	return worker.Refresh(ctx, limit)
}
