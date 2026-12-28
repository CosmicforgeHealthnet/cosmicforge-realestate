package owner

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The parent runs account recovery on the owner's own tables. These methods
// are what it needs from the accounts.

func (o *Origin) FindForRecovery(ctx context.Context, tx pgx.Tx, channel, address string) (ids.ID, error) {
	return o.app.Service.FindForRecovery(ctx, tx, channel, address)
}

func (o *Origin) ContactInUse(ctx context.Context, tx pgx.Tx, except ids.ID, channel, address string) (bool, error) {
	return o.app.Service.ContactInUse(ctx, tx, except, channel, address)
}

func (o *Origin) RecoveryNotices(ctx context.Context, tx pgx.Tx, account ids.ID) (email, phone string, err error) {
	return o.app.Service.RecoveryNotices(ctx, tx, account)
}

func (o *Origin) Recover(ctx context.Context, tx pgx.Tx, account ids.ID, channel, address string) error {
	return o.app.Service.Recover(ctx, tx, account, channel, address)
}
