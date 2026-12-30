package business

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projects"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The parent carries out a decided purchase claim in one transaction whose
// search path it set to this schema.

func (a *API) Release(ctx context.Context, tx pgx.Tx, org ids.ID, h passport.Handover) (passport.Asset, error) {
	return businesshttp.ReleasePurchase(ctx, tx, a.accounts.Outbox, org, h)
}

func (a *API) Receive(ctx context.Context, tx pgx.Tx, h passport.Handover, asset passport.Asset) (ids.ID, error) {
	return businesshttp.ReceivePurchase(ctx, tx, a.accounts.Outbox, h, asset)
}

func (a *API) RecordBuilt(ctx context.Context, tx pgx.Tx, property ids.ID, b projects.Built) (map[ids.ID]ids.ID, error) {
	return businesshttp.RecordBuilt(ctx, tx, a.accounts.Outbox, property, b)
}
