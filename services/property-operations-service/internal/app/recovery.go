package app

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// onePerson recovers the one identity of a person: their own account and the
// company account that belongs to it.
type onePerson struct {
	domainkit.RecoverableAccounts
	company *pgxpool.Pool
	now     func() time.Time
}

func (p onePerson) Recover(ctx context.Context, tx pgx.Tx, account ids.ID, channel, address string) error {
	if err := p.RecoverableAccounts.Recover(ctx, tx, account, channel, address); err != nil {
		return err
	}
	var company ids.ID
	err := tx.QueryRow(ctx, `SELECT c.source_account_id FROM property_operations.account_origins o
 JOIN property_operations.account_origins c ON c.account_id=o.account_id AND c.origin='BUSINESS' AND c.state='LINKED'
 WHERE o.source_account_id=$1 AND o.origin='OWNER' AND o.state='LINKED'`, account).Scan(&company)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if channel != "EMAIL" {
		address = "" // company accounts have no phone number
	}
	// This commits before the caller does. When the caller has to try again,
	// it finds the company account as it should be.
	return business.Recovered(ctx, p.company, company, address, p.now())
}
