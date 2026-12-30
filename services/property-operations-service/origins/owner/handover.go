package owner

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projects"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/dbx"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The parent carries out a decided purchase claim in one transaction whose
// search path it set to this schema.

func (o *Origin) TakeOver(ctx context.Context, tx pgx.Tx, h passport.Handover) (ids.ID, error) {
	return o.app.Service.TakeOver(dbx.WithTx(ctx, tx), h)
}

func (o *Origin) Release(ctx context.Context, tx pgx.Tx, h passport.Handover) (passport.Asset, error) {
	return o.app.Service.Release(dbx.WithTx(ctx, tx), h)
}

func (o *Origin) Receive(ctx context.Context, tx pgx.Tx, h passport.Handover, a passport.Asset) (ids.ID, error) {
	return o.app.Service.Receive(dbx.WithTx(ctx, tx), h, a)
}

func (o *Origin) JoinOwner(ctx context.Context, tx pgx.Tx, property, account, party ids.ID, name string) error {
	return o.app.Service.JoinOwner(dbx.WithTx(ctx, tx), property, account, party, name)
}

func (o *Origin) RecordBuilt(ctx context.Context, tx pgx.Tx, property ids.ID, b projects.Built) (map[ids.ID]ids.ID, error) {
	return o.app.Service.RecordBuilt(dbx.WithTx(ctx, tx), property, b)
}
