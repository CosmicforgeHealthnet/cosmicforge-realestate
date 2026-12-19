package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) readPickup(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	buyer, _ := ids.ParseV7(q.Get("buyer_ref"))
	checkout, _ := ids.ParseV7(q.Get("checkout_ref"))
	ctx := r.Context()
	tx, err := s.rt.Pool.Begin(ctx)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	plan, err := checkoutPickup(ctx, tx, domainkit.PickupRequest{CommerceHoldRequest: domainkit.CommerceHoldRequest{Quote: id, Buyer: buyer, Checkout: checkout, Digest: q.Get("quote_digest")}})
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, plan)
}

func (s *svc) reservePickup(w http.ResponseWriter, r *http.Request) {
	var in domainkit.PickupRequest
	s.rt.Command(w, r, "pickup.reserve", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if len(in.Windows) == 0 {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a collection time at each location.")
		}
		plan, err := checkoutPickup(ctx, tx, in)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: plan, Audit: &audit.Event{Action: "pickup.reserved", TargetType: "commerce_hold", TargetID: plan.Hold}}, nil
	})
}

func checkoutPickup(ctx context.Context, tx pgx.Tx, in domainkit.PickupRequest) (domainkit.PickupPlan, error) {
	var plan domainkit.PickupPlan
	if !signedBuyer(ctx, in.Buyer) {
		return plan, commitmentMissing()
	}
	err := tx.QueryRow(ctx, `SELECT h.id,q.expires_at FROM vendor_checkout_holds h JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE q.id=$1 AND q.buyer_ref=$2 AND q.checkout_ref=$3 AND q.digest=$4 AND h.state='HELD' AND q.expires_at>clock_timestamp() FOR UPDATE OF h`,
		in.Quote, in.Buyer, in.Checkout, in.Digest).Scan(&plan.Hold, &plan.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return plan, commitmentMissing()
	}
	if err != nil {
		return plan, err
	}
	conflict := apperrors.Conflict("PICKUP_CHANGED", "Review the available times for every collection point.")
	var current domainkit.CheckoutAddresses
	e := tx.QueryRow(ctx, "SELECT payer_ref,recipient_ref,region FROM vendor_checkout_addresses WHERE hold_id=$1", plan.Hold).Scan(&current.Payer, &current.Recipient, &current.Region)
	if e == nil {
		plan.Addresses = &current
	} else if !errors.Is(e, pgx.ErrNoRows) {
		return plan, e
	}
	if len(in.Windows) > 0 {
		if !in.Addresses.Valid() {
			return plan, apperrors.InvalidRequest("Choose valid payer and recipient address references and a delivery region.")
		}
		if !plan.Addresses.Same(in.Addresses) {
			if plan.Addresses != nil || in.Addresses == nil {
				return plan, conflict
			}
			// Bind once, under the same hold lock as capacity. Even an earlier
			// in-person reservation cannot be changed after terms were displayed.
			tag, err := tx.Exec(ctx, `INSERT INTO vendor_checkout_addresses(hold_id,payer_ref,recipient_ref,region)
 SELECT $1,$2,$3,$4 WHERE NOT EXISTS(SELECT FROM vendor_pickup_reservations WHERE hold_id=$1)`, plan.Hold, in.Addresses.Payer, in.Addresses.Recipient, in.Addresses.Region)
			if err != nil {
				return plan, err
			}
			if tag.RowsAffected() != 1 {
				return plan, conflict
			}
			plan.Addresses = in.Addresses
		}
		// Lock in stable order, then query usage with a fresh read-committed snapshot.
		rows, e := tx.Query(ctx, `SELECT w.id FROM vendor_pickup_windows w WHERE w.id=ANY($1::uuid[]) AND w.closed_at IS NULL
 AND EXISTS(SELECT FROM vendor_stock_reservations s JOIN vendor_stock_lots l ON s.lot_id=l.id
 WHERE s.commerce_hold=$2 AND s.state='HELD' AND l.warehouse_id=w.warehouse_id) ORDER BY w.id FOR UPDATE OF w`, in.Windows, plan.Hold)
		if e != nil {
			return plan, e
		}
		locked, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
		if e != nil {
			return plan, e
		}
		if len(locked) != len(in.Windows) {
			return plan, conflict
		}
	}
	// Group actual reserved lots by origin. Never publish a private warehouse
	// address or internal workspace ID. Stock must last through handover.
	rows, err := tx.Query(ctx, `WITH stock AS (
 SELECT l.warehouse_id,l.sku_id,l.unit,sum(s.qty) qty,min(l.expires_at) expiry
 FROM vendor_stock_reservations s JOIN vendor_stock_lots l ON l.id=s.lot_id
 WHERE s.commerce_hold=$1 AND s.state='HELD' GROUP BY l.warehouse_id,l.sku_id,l.unit),
 origins AS (SELECT warehouse_id,min(expiry) expiry,jsonb_agg(jsonb_build_object('variant_id',sku_id,'quantity',trim_scale(qty)::text,'unit',unit) ORDER BY sku_id) items FROM stock GROUP BY warehouse_id)
 SELECT o.warehouse_id,o.items,r.window_id,coalesce((SELECT jsonb_agg(jsonb_build_object('id',w.id,'public_point',w.public_point,'starts_at',w.starts_at,'ends_at',w.ends_at) ORDER BY w.starts_at,w.id)
 FROM vendor_pickup_windows w WHERE w.warehouse_id=o.warehouse_id AND w.closed_at IS NULL AND w.starts_at>=$2 AND (o.expiry IS NULL OR w.ends_at<=o.expiry)
 AND (w.id=r.window_id OR (r.window_id IS NULL AND w.capacity>`+pickupUsage+`))),'[]'::jsonb)
 FROM origins o LEFT JOIN vendor_pickup_reservations r ON r.warehouse_id=o.warehouse_id AND r.hold_id=$1 ORDER BY o.warehouse_id`, plan.Hold, plan.Expires)
	if err != nil {
		return plan, err
	}
	type origin struct {
		depot ids.ID
		group domainkit.PickupGroup
	}
	origins, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (origin, error) {
		var o origin
		err := row.Scan(&o.depot, &o.group.Items, &o.group.Selected, &o.group.Options)
		return o, err
	})
	if err != nil {
		return plan, err
	}
	if len(origins) == 0 || len(in.Windows) > 0 && len(origins) != len(in.Windows) {
		return plan, conflict
	}
	chosen := map[ids.ID]bool{}
	for _, id := range in.Windows {
		chosen[id] = true
	}
	for _, o := range origins {
		g := o.group
		if len(chosen) > 0 {
			var selected *domainkit.PickupWindow
			for i := range g.Options {
				if chosen[g.Options[i].ID] {
					selected = &g.Options[i]
				}
			}
			if selected == nil {
				return plan, conflict
			}
			if g.Selected == nil {
				_, err = tx.Exec(ctx, `INSERT INTO vendor_pickup_reservations(hold_id,warehouse_id,window_id) VALUES($1,$2,$3)`, plan.Hold, o.depot, selected.ID)
				if err != nil {
					return plan, err
				}
				g.Selected = &selected.ID
			}
			g.Options = []domainkit.PickupWindow{*selected}
		}
		plan.Groups = append(plan.Groups, g)
	}
	if plan.Addresses != nil {
		if err := deliveryCoverage(ctx, tx, plan.Hold); err != nil {
			return plan, err
		}
	}
	var expired bool
	if err = tx.QueryRow(ctx, "SELECT clock_timestamp()>=$1::timestamptz", plan.Expires).Scan(&expired); err != nil {
		return plan, err
	}
	if expired {
		return plan, quoteExpired()
	}
	return plan, nil
}

// Recheck the origin coverage when selecting terms and again before
// confirming an order. Explicit warehouse coverage overrides its region.
func deliveryCoverage(ctx context.Context, tx pgx.Tx, hold ids.ID) error {
	rows, e := tx.Query(ctx, `SELECT w.closed_at IS NULL AND CASE WHEN coalesce(cardinality(w.coverage),0)>0 THEN a.region=ANY(w.coverage) ELSE a.region=w.region END
 FROM vendor_checkout_addresses a JOIN vendor_pickup_reservations p ON p.hold_id=a.hold_id
 JOIN vendor_warehouses w ON w.id=p.warehouse_id WHERE a.hold_id=$1 ORDER BY w.id FOR SHARE OF w`, hold)
	if e != nil {
		return e
	}
	allowed, e := pgx.CollectRows(rows, pgx.RowTo[bool])
	if e != nil {
		return e
	}
	for _, ok := range allowed {
		if !ok {
			return staleSale()
		}
	}
	return nil
}
