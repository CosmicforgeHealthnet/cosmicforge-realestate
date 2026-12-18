package usecases

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) quoteState(ctx context.Context, tx pgx.Tx, id, checkout ids.ID, expires time.Time, state string) error {
	return s.emit(ctx, tx, "artisan.commerce_quote.updated.v1", "commerce_quote", id, map[string]any{
		"checkout_ref": checkout, "state": state, "expires_at": expires.UTC(),
	})
}

// The commitment handler and this sweep serialize on the same quote.
// A committed hold takes over expiry, including the stock and visit release.
// Skip paid and cancelled orders, including any created by older binaries.
func (s *svc) expireUnheldQuotes(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH due AS (
    SELECT id FROM vendor_commerce_quotes WHERE awaiting_hold AND expires_at<=now()
    ORDER BY expires_at,id LIMIT 50 FOR UPDATE SKIP LOCKED)
    UPDATE vendor_commerce_quotes q SET awaiting_hold=false FROM due WHERE q.id=due.id
    RETURNING q.id,q.checkout_ref,q.expires_at`)
		if e != nil {
			return e
		}
		type dueQuote struct {
			ID, Checkout ids.ID
			Expires      time.Time
		}
		due, e := pgx.CollectRows(rows, pgx.RowToStructByPos[dueQuote])
		if e != nil {
			return e
		}
		for _, q := range due {
			var held bool
			if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM vendor_checkout_holds WHERE quote_id=$1)", q.ID).Scan(&held); e != nil {
				return e
			}
			if !held {
				if e = s.quoteState(ctx, tx, q.ID, q.Checkout, q.Expires, "EXPIRED"); e != nil {
					return e
				}
			}
		}
		return nil
	})
}
