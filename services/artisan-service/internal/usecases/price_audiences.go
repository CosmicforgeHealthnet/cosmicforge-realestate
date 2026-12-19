package usecases

import (
	"context"
	"errors"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type priceAudience struct {
	Warehouse *ids.ID      `json:"warehouse_id,omitempty"`
	Order     *ids.ID      `json:"prior_order_id,omitempty"`
	Purchases *int         `json:"completed_orders,omitempty"`
	Tiers     []volumeTier `json:"tiers"`
}
type sellingTerms struct {
	Wholesale bool            `json:"wholesale,omitempty"`
	Minimum   string          `json:"minimum_qty,omitempty"`
	Starts    *time.Time      `json:"starts_at,omitempty"`
	Ends      *time.Time      `json:"ends_at,omitempty"`
	Audiences []priceAudience `json:"audiences,omitempty"`
}

func (b priceBook) active(now time.Time) error {
	if b.Starts != nil && now.Before(*b.Starts) || b.Ends != nil && !b.Ends.After(now) {
		return apperrors.Conflict("PRICE_WINDOW_CLOSED", "Choose a price book within its selling period.")
	}
	return nil
}

func (b priceBook) addAudiences(ctx context.Context, tx pgx.Tx) error {
	invalid := apperrors.InvalidRequest("Choose a distinct branch, a prior collected order for one customer, or a completed order threshold for each price schedule.")
	if len(b.Audiences) > 50 {
		return invalid
	}
	buyers := map[ids.ID]bool{}
	for _, a := range b.Audiences {
		options := 0
		if a.Warehouse != nil {
			options++
		}
		if a.Order != nil {
			options++
		}
		if a.Purchases != nil {
			options++
		}
		if options != 1 || a.Purchases != nil && (*a.Purchases < 1 || *a.Purchases > 1000) {
			return invalid
		}
		tierBook := b
		tierBook.Tiers = a.Tiers
		if e := tierBook.validate(); e != nil {
			return e
		}
		if a.Warehouse != nil {
			var active bool
			e := tx.QueryRow(ctx, `SELECT true FROM vendor_warehouses w JOIN vendor_products p ON p.workspace_id=w.workspace_id
 WHERE p.id=$1 AND w.id=$2 AND w.closed_at IS NULL FOR SHARE OF w`, b.Product, a.Warehouse).Scan(&active)
			if errors.Is(e, pgx.ErrNoRows) {
				return invalid
			}
			if e != nil {
				return e
			}
		}
		if a.Order != nil {
			// A previous order proves the relationship without exposing an account
			// identifier to the vendor. Reject duplicate buyers across prior orders.
			var buyer ids.ID
			e := tx.QueryRow(ctx, `SELECT q.buyer_ref FROM vendor_seller_orders o JOIN vendor_products p ON p.workspace_id=o.workspace_id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE p.id=$1 AND o.id=$2 AND o.state='COLLECTED' FOR SHARE OF o`, b.Product, a.Order).Scan(&buyer)
			if errors.Is(e, pgx.ErrNoRows) || buyers[buyer] {
				return invalid
			}
			if e != nil {
				return e
			}
			buyers[buyer] = true
		}
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_price_audiences(id,price_book_id,warehouse_id,prior_order_id,completed_orders,tiers)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, ids.New(), b.ID, a.Warehouse, a.Order, a.Purchases, a.Tiers)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return invalid
		}
	}
	return nil
}

const readSellingTerms = `coalesce(trim_scale(b.minimum_qty)::text,''),b.starts_at,b.ends_at,b.wholesale,
 (SELECT coalesce(jsonb_agg(jsonb_strip_nulls(to_jsonb(a)-'id'-'price_book_id') ORDER BY a.id),'[]'::jsonb)
 FROM vendor_price_audiences a WHERE a.price_book_id=b.id)`

// Either the authenticated register branch or the verified checkout payer
// selects the price. A combined package retains its explicitly published rate.
type pricingContext struct {
	BusinessBook *ids.ID
	Checkout     *ids.ID
	Warehouse    *ids.ID
	Buyer        *ids.ID
	Through      time.Time
}

func (b *priceBook) selectTiers(ctx context.Context, tx pgx.Tx, scope pricingContext) (string, error) {
	if scope.Warehouse == nil && scope.Buyer == nil {
		return "", nil
	}
	var tiers []volumeTier
	var kind string
	e := tx.QueryRow(ctx, `WITH history AS MATERIALIZED(
 SELECT o.id FROM vendor_commerce_quotes q JOIN vendor_checkout_holds h ON h.quote_id=q.id
 JOIN vendor_seller_orders o ON o.hold_id=h.id JOIN vendor_products p ON p.workspace_id=o.workspace_id
 WHERE p.id=$2 AND q.buyer_ref=$3 AND o.state='COLLECTED')
 SELECT tiers,CASE WHEN warehouse_id IS NOT NULL THEN 'BRANCH' WHEN prior_order_id IS NOT NULL THEN 'CUSTOMER' ELSE 'VOLUME_CUSTOMER' END
 FROM vendor_price_audiences WHERE price_book_id=$1 AND (warehouse_id=$4 OR prior_order_id IN (SELECT id FROM history)
 OR completed_orders<=(SELECT count(*) FROM history))
 ORDER BY (prior_order_id IS NOT NULL) DESC,completed_orders DESC LIMIT 1`, b.ID, b.Product, scope.Buyer, scope.Warehouse).Scan(&tiers, &kind)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", nil
	}
	if e != nil {
		return "", e
	}
	b.Tiers = tiers
	return kind, nil
}
