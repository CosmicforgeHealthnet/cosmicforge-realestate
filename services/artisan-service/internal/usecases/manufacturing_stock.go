package usecases

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type factoryMaterial struct {
	Lot      ids.ID `json:"lot_id"`
	Unit     string `json:"unit"`
	Quantity string `json:"quantity"`
	Cost     *int64 `json:"cost_minor"`
}
type factoryPlan struct {
	Version   int64             `json:"version"`
	Order     ids.ID            `json:"order_id"`
	Warehouse ids.ID            `json:"warehouse_id"`
	Batch     string            `json:"batch"`
	Route     []string          `json:"route"`
	Materials []factoryMaterial `json:"materials"`
	Start     time.Time         `json:"starts_at"`
	Due       time.Time         `json:"due_at"`
}
type factoryConsume struct {
	Version int64             `json:"version"`
	Waste   map[string]string `json:"waste_by_lot"`
}
type factoryStep struct {
	Version       int64  `json:"version"`
	Number        int    `json:"step"`
	Operator      string `json:"operator"`
	Equipment     string `json:"equipment"`
	Labour        *int64 `json:"labour_cost_minor"`
	EquipmentCost *int64 `json:"equipment_cost_minor"`
	Note          string `json:"note"`
}
type factoryFinish struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
	Serial  string `json:"serial,omitempty"`
}
type factoryQC struct {
	Version int64  `json:"version"`
	Outcome string `json:"outcome"`
	Report  string `json:"report"`
}

func validFactoryCost(c *int64) bool { return c != nil && *c >= 0 && *c <= 9000000000000 }

func planProduction(ctx context.Context, tx pgx.Tx, o factoryOrder, p *factoryPlan) error {
	p.Batch = strings.TrimSpace(p.Batch)
	if len(p.Materials) == 0 || len(p.Materials) > 100 || len(p.Route) == 0 || len(p.Route) > 100 || p.Batch == "" || len(p.Batch) > 100 || p.Start.IsZero() || !p.Due.After(p.Start) {
		return apperrors.InvalidRequest("Choose a batch, schedule, 1 to 100 BOM lines and work steps.")
	}
	for _, step := range p.Route {
		if !jobText(step) {
			return apperrors.InvalidRequest("Specify each work step.")
		}
	}
	tag, e := tx.Exec(ctx, `INSERT INTO vendor_production_orders(order_id,warehouse_id,batch,route,starts_at,due_at)
 SELECT o.id,w.id,$3,$4,$5,$6 FROM vendor_custom_orders o JOIN vendor_warehouses w ON w.workspace_id=o.workspace_id
 WHERE o.id=$1 AND w.id=$2 AND $6>clock_timestamp() AND NOT EXISTS(SELECT FROM vendor_stock_lots WHERE warehouse_id=w.id AND sku_id=o.sku_id AND batch=$3) AND w.closed_at IS NULL FOR SHARE OF w
 ON CONFLICT DO NOTHING`, o.ID, p.Warehouse, p.Batch, p.Route, p.Start, p.Due)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return factoryConflict()
	}
	// The same total ordering is used for reserves and consumption. Count existing
	// holds in a fresh statement after waiting for the lot lock.
	slices.SortFunc(p.Materials, func(a, b factoryMaterial) int { return ids.Compare(a.Lot, b.Lot) })
	for i, m := range p.Materials {
		if !validFactoryCost(m.Cost) || !validStockQuantity(m.Quantity, m.Unit) || i > 0 && p.Materials[i-1].Lot == m.Lot {
			return apperrors.InvalidRequest("Use each lot once and supply valid quantities and costs.")
		}
		var ok bool
		e = tx.QueryRow(ctx, `SELECT true FROM vendor_stock_lots l JOIN vendor_product_skus k ON k.variant_id=l.sku_id JOIN vendor_products p ON p.id=k.product_id
 WHERE l.id=$1 AND l.warehouse_id=$2 AND l.owner_ref='VENDOR' AND l.unit=$3 AND (l.expires_at IS NULL OR l.expires_at>=$4)
 AND l.sku_id<>$5 AND p.recall_state='' AND p.state<>'ARCHIVED' FOR UPDATE OF l FOR SHARE OF p`, m.Lot, p.Warehouse, m.Unit, p.Due, o.SKU).Scan(&ok)
		if errors.Is(e, pgx.ErrNoRows) {
			return factoryConflict()
		}
		if e != nil {
			return e
		}
		hold := ids.New()
		tag, e = tx.Exec(ctx, `INSERT INTO vendor_stock_reservations(id,lot_id,qty,created_by,expires_at,state)
 SELECT $1,id,$3::text::numeric,$4,$5,'HELD' FROM vendor_stock_lots l WHERE id=$2 AND $5>clock_timestamp()
 AND l.on_hand>=$3::text::numeric+(SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations WHERE lot_id=l.id AND state='HELD' AND expires_at>clock_timestamp())`, hold, m.Lot, m.Quantity, domainkit.ActorID(ctx), p.Due)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return factoryConflict()
		}
		_, e = tx.Exec(ctx, `WITH line AS (INSERT INTO vendor_production_materials(order_id,lot_id,reservation_id,cost_minor) VALUES($1,$2,$3,$4) RETURNING reservation_id)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $5,h.lot_id,h.id,'HOLD',h.qty,h.created_by FROM line JOIN vendor_stock_reservations h ON h.id=line.reservation_id`, o.ID, m.Lot, hold, *m.Cost, ids.New())
		if e != nil {
			return e
		}
	}
	return nil
}

func releaseProduction(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	rows, e := tx.Query(ctx, `SELECT h.id FROM vendor_production_materials m JOIN vendor_stock_reservations h ON h.id=m.reservation_id
 WHERE m.order_id=$1 AND h.state='HELD' ORDER BY h.id FOR UPDATE OF h`, id)
	if e != nil {
		return e
	}
	held, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if e != nil {
		return e
	}
	for _, hold := range held {
		_, e = tx.Exec(ctx, `WITH done AS (UPDATE vendor_stock_reservations SET state=CASE WHEN expires_at<=clock_timestamp() THEN 'EXPIRED' ELSE 'RELEASED' END WHERE id=$1 RETURNING *)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $2,lot_id,id,CASE WHEN state='EXPIRED' THEN 'EXPIRE' ELSE 'RELEASE' END,qty,CASE WHEN state='RELEASED' THEN created_by END FROM done`, hold, ids.New())
		if e != nil {
			return e
		}
	}
	return nil
}

func consumeProduction(ctx context.Context, tx pgx.Tx, o factoryOrder, in *factoryConsume) error {
	type line struct {
		Lot, Hold ids.ID
		Unit      string
		Eligible  bool
	}
	rows, e := tx.Query(ctx, `SELECT l.id,h.id,l.unit,h.state='HELD' AND m.consumed_id IS NULL AND p.recall_state='' AND p.state<>'ARCHIVED' AND po.starts_at<=clock_timestamp()
 FROM vendor_production_materials m JOIN vendor_production_orders po ON po.order_id=m.order_id
 JOIN vendor_stock_reservations h ON h.id=m.reservation_id AND m.lot_id=h.lot_id JOIN vendor_stock_lots l ON l.id=h.lot_id
 JOIN vendor_product_skus k ON k.variant_id=l.sku_id JOIN vendor_products p ON p.id=k.product_id
 WHERE m.order_id=$1 ORDER BY l.id FOR UPDATE OF l,h FOR SHARE OF p`, o.ID)
	if e != nil {
		return e
	}
	lines, e := pgx.CollectRows(rows, pgx.RowToStructByPos[line])
	if e != nil {
		return e
	}
	if len(lines) == 0 || len(lines) != len(in.Waste) {
		return factoryConflict()
	}
	for _, m := range lines {
		waste := in.Waste[m.Lot.String()]
		if !m.Eligible || waste != "0" && !validStockQuantity(waste, m.Unit) {
			return factoryConflict()
		}
		tag, e := tx.Exec(ctx, `WITH consumed AS (
 UPDATE vendor_stock_reservations SET state='COLLECTED' WHERE id=$1 AND state='HELD' AND expires_at>clock_timestamp() AND qty>$2::text::numeric RETURNING *
 ), reduced AS (
 UPDATE vendor_stock_lots l SET on_hand=l.on_hand-c.qty,version=l.version+1 FROM consumed c WHERE l.id=c.lot_id AND l.on_hand>=c.qty RETURNING l.id
 ), movement AS (
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,production_reservation,action,qty,actor_id)
 SELECT $3,c.lot_id,c.id,c.id,'CONSUME',c.qty,$4 FROM consumed c JOIN reduced r ON r.id=c.lot_id RETURNING id
 ) UPDATE vendor_production_materials m SET consumed_id=movement.id,waste=$2::text::numeric FROM movement WHERE reservation_id=$1 AND m.consumed_id IS NULL`, m.Hold, waste, ids.New(), domainkit.ActorID(ctx))
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return factoryConflict()
		}
	}
	return nil
}

func recordFactoryStep(ctx context.Context, tx pgx.Tx, o factoryOrder, in *factoryStep) (string, error) {
	if !jobText(in.Note) || strings.TrimSpace(in.Operator) == "" || len(in.Operator) > 120 || strings.TrimSpace(in.Equipment) == "" || len(in.Equipment) > 120 || !validFactoryCost(in.Labour) || !validFactoryCost(in.EquipmentCost) {
		return "", apperrors.InvalidRequest("Provide the operator, equipment, work record and labour and equipment costs.")
	}
	var last bool
	e := tx.QueryRow(ctx, `UPDATE vendor_production_orders SET steps_done=$2,labour_cost_minor=labour_cost_minor+$3,equipment_cost_minor=equipment_cost_minor+$4
 WHERE order_id=$1 AND (($5 AND cardinality(route)=$2) OR (NOT $5 AND steps_done+1=$2 AND $2<=cardinality(route))) RETURNING steps_done=cardinality(route)`, o.ID, in.Number, *in.Labour, *in.EquipmentCost, o.State == "REWORK").Scan(&last)
	if errors.Is(e, pgx.ErrNoRows) {
		return "", factoryConflict()
	}
	if last {
		return "QUALITY_CHECK", e
	}
	return "IN_PROGRESS", e
}

func receiveProduction(ctx context.Context, tx pgx.Tx, o factoryOrder, serial string) error {
	if serial != "" && (len(serial) < 2 || len(serial) > 100 || serial != strings.TrimSpace(serial) || validStockQuantity("0.5", o.Unit)) {
		return apperrors.InvalidRequest("Only one indivisible unit can carry a production serial.")
	}
	// A made-to-order batch belongs to the customer and must never increase
	// public availability. Ready-stock runs produce an ordinary Vendor lot.
	// Do not round a fractional production cost into a permanent unit price.
	// The total remains available on the original production receipt.
	tag, e := tx.Exec(ctx, `WITH costs AS (
 SELECT c.workspace_id,p.warehouse_id,c.sku_id,p.batch,c.unit,c.buyer_ref,c.qty,
 p.labour_cost_minor+p.equipment_cost_minor+(SELECT sum(cost_minor) FROM vendor_production_materials WHERE order_id=$1) total
 FROM vendor_custom_orders c JOIN vendor_production_orders p ON p.order_id=c.id
 WHERE c.id=$1 AND p.steps_done=cardinality(p.route)
 AND EXISTS(SELECT FROM vendor_warehouses w WHERE w.id=p.warehouse_id AND w.closed_at IS NULL FOR SHARE)
 AND EXISTS(SELECT FROM vendor_production_materials WHERE order_id=$1)
 AND NOT EXISTS(SELECT FROM vendor_production_materials WHERE order_id=$1 AND consumed_id IS NULL)
 AND ($5::text='' OR c.qty=1)
 ), priced AS (
 SELECT *, CASE WHEN mod(total,qty)=0 AND total/qty<=9000000000000000 THEN (total/qty)::bigint END unit_cost FROM costs
 ), received AS (
 INSERT INTO vendor_stock_lots(id,workspace_id,warehouse_id,sku_id,batch,unit,owner_ref,on_hand,serial,serial_origin,unit_cost_minor,cost_currency)
 SELECT $2,workspace_id,warehouse_id,sku_id,batch,unit,CASE WHEN buyer_ref IS NULL THEN 'VENDOR' ELSE 'CUSTOMER' END,qty,
 nullif($5,''),$5<>'',unit_cost,CASE WHEN unit_cost IS NOT NULL THEN 'NGN' END FROM priced
 ON CONFLICT DO NOTHING RETURNING id,on_hand
 ), receipt AS (
 INSERT INTO vendor_stock_movements(id,lot_id,action,qty,actor_id)
 SELECT $3,id,'RECEIVE',on_hand,$4 FROM received RETURNING id,lot_id
 ) INSERT INTO vendor_production_receipts(order_id,lot_id,movement_id,total_cost_minor)
 SELECT $1,r.lot_id,r.id,c.total FROM receipt r CROSS JOIN costs c`, o.ID, ids.New(), ids.New(), domainkit.ActorID(ctx), serial)
	if e == nil && tag.RowsAffected() != 1 {
		return factoryConflict()
	}
	return e
}

func (s *svc) sweepManufacturing(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if err := s.expireVariations(ctx, tx); err != nil {
			return err
		}
		rows, e := tx.Query(ctx, `SELECT o.id,o.version,o.state FROM vendor_custom_orders o LEFT JOIN vendor_production_orders p ON p.order_id=o.id
 WHERE (o.state='BALANCE_READY' AND EXISTS(SELECT FROM vendor_factory_advances a WHERE a.payment_id=o.balance_id AND a.valid_until<=now()))
 OR (o.state IN ('QUOTED','AWAITING_DEPOSIT','DEPOSIT_READY') AND o.quote_until<=now()) OR (o.state IN ('PLANNED','IN_PROGRESS','QUALITY_CHECK','PASSED','REWORK') AND p.due_at<=now() AND p.overdue_at IS NULL)
 ORDER BY o.id LIMIT 30 FOR UPDATE OF o SKIP LOCKED`)
		if e != nil {
			return e
		}
		due, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (factoryOrder, error) {
			var o factoryOrder
			err := row.Scan(&o.ID, &o.Version, &o.State)
			return o, err
		})
		if e != nil {
			return e
		}
		for _, o := range due {
			next, action := o.State, "delayed"
			if o.State == "BALANCE_READY" {
				if e = renewFactoryBalance(ctx, tx, o.ID); e != nil {
					return e
				}
				next, action = "FINISHED", "balance_expired"
			} else if o.State == "QUOTED" || o.State == "AWAITING_DEPOSIT" || o.State == "DEPOSIT_READY" || o.State == "PLANNED" {
				if o.State == "PLANNED" {
					if e = releaseProduction(ctx, tx, o.ID); e != nil {
						return e
					}
				}
				next, action = "EXPIRED", "expire"
				if o.State == "PLANNED" {
					next, e = factoryCancelled(ctx, tx, o.ID, next)
					if e != nil {
						return e
					}
				}
			} else {
				if _, e = tx.Exec(ctx, "UPDATE vendor_production_orders SET overdue_at=now() WHERE order_id=$1", o.ID); e != nil {
					return e
				}
			}
			if _, e = s.commitFactory(ctx, tx, o, next, action, map[string]string{"reason": "DEADLINE_ELAPSED"}, false); e != nil {
				return e
			}
		}
		return nil
	})
}
