package usecases

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/jackc/pgx/v5"
)

// readRental has locked both the equipment and the agreement. A pending
// charge on an extension must resolve before shortening the term. The
// original custody, checkout and accrued deposit rights remain in force.
func requestEarlyReturn(ctx context.Context, tx pgx.Tx, b *domainkit.Rental, in rentalCommand, now time.Time) error {
	if b.State != "OUT" || b.Terms.ContinuationOf != nil || b.EarlyReturn != nil ||
		in.ReturnBy == nil || in.AgreedRent == nil || !jobText(in.Detail) ||
		in.EarlyDigest != "" || in.ApproveEarly != nil || in.Damage != nil {
		return rentalConflict()
	}
	t := b.EarlyReturnTerms(in.Version, *in.ReturnBy, in.Detail)
	if !t.ReturnBy.After(now) || !t.ReturnBy.Before(b.DueAt()) || t.AgreedRent != *in.AgreedRent {
		return rentalConflict()
	}
	var reserved bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_rentals
 WHERE continuation_of=$1 AND state IN ('HELD','PAYMENT_PENDING'))`, b.ID).Scan(&reserved); err != nil {
		return err
	}
	if reserved {
		return rentalConflict()
	}
	b.EarlyReturn = &t
	return nil
}

func decideEarlyReturn(b *domainkit.Rental, in rentalCommand, now time.Time) error {
	t := b.EarlyReturn
	if b.State != "OUT" || t == nil || t.Accepted || !t.ReturnBy.After(now) ||
		in.ApproveEarly == nil || in.EarlyDigest != t.Digest || !jobText(in.Detail) ||
		in.ReturnBy != nil || in.AgreedRent != nil || in.Damage != nil ||
		b.EarlyReturnTerms(b.Version-1, t.ReturnBy, t.Detail) != *t {
		return rentalConflict()
	}
	if *in.ApproveEarly {
		t.Accepted = true
	} else {
		b.EarlyReturn = nil
	}
	return nil
}
