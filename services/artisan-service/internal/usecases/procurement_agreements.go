package usecases

import (
	"context"
	"errors"
	"math/big"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// A schedule can divide an existing order into phases. Neither party can
// enlarge the award, revise its consideration or extend its deadline.
func (s *svc) proposeSupply(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Order    ids.ID `json:"order_id"`
		Version  int64  `json:"order_version"`
		Terms    string `json:"terms"`
		Schedule []struct {
			Due time.Time `json:"due_at"`
			Qty string    `json:"quantity"`
		} `json:"schedule"`
	}
	s.rt.Command(w, r, "procurement.propose_schedule", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !jobText(in.Terms) || len(in.Schedule) == 0 || len(in.Schedule) > 40 {
			return domainkit.Change{}, procurementInput()
		}
		actor := domainkit.ActorID(ctx)
		var qty, unit string
		var workspace ids.ID
		var end time.Time
		e := tx.QueryRow(ctx, `SELECT r.workspace_id,o.qty::text,l.unit,o.due_at FROM vendor_purchase_orders o
 JOIN vendor_supplier_bids b ON b.id=o.bid_id AND b.seller_id IS NOT NULL
 JOIN vendor_rfq_lines l ON l.id=b.line_id JOIN vendor_rfqs r ON r.id=l.rfq_id
 WHERE o.id=$1 AND o.version=$2 AND r.created_by=$3 AND o.state='APPROVED' AND o.due_at>clock_timestamp() FOR UPDATE OF o`, in.Order, in.Version, actor).Scan(&workspace, &qty, &unit, &end)
		if e != nil {
			return domainkit.Change{}, procurementErr(e)
		}
		if e = procurementOwner(ctx, tx, workspace); e != nil {
			return domainkit.Change{}, e
		}
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_supply_agreements(id,order_id,order_version,proposer,terms)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, id, in.Order, in.Version, actor, in.Terms)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementStale()
		}
		remaining, _ := new(big.Rat).SetString(qty)
		after := s.rt.Now()
		for _, phase := range in.Schedule {
			due := phase.Due.UTC().Truncate(time.Microsecond)
			if !due.After(after) || due.After(end) || !validStockQuantity(phase.Qty, unit) {
				return domainkit.Change{}, procurementInput()
			}
			n, _ := new(big.Rat).SetString(phase.Qty)
			remaining.Sub(remaining, n)
			if _, e = tx.Exec(ctx, "INSERT INTO vendor_scheduled_deliveries(agreement_id,due_at,qty) VALUES($1,$2,$3::text::numeric)", id, due, phase.Qty); e != nil {
				return domainkit.Change{}, e
			}
			after = due
		}
		if remaining.Sign() != 0 {
			return domainkit.Change{}, procurementInput()
		}
		return s.supplyDecision(ctx, tx, id, "PROPOSED", 201)
	})
}

func (s *svc) decideSupply(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	s.rt.Command(w, r, "procurement.decide_schedule", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !jobText(input.Reason) || (input.Decision != "AGREED" && input.Decision != "DECLINED") {
			return domainkit.Change{}, procurementInput()
		}
		actor := domainkit.ActorID(ctx)
		var seller, order ids.ID
		var version int64
		e := tx.QueryRow(ctx, `SELECT b.seller_id,o.id,o.version FROM vendor_supply_agreements a
 JOIN vendor_purchase_orders o ON o.id=a.order_id JOIN vendor_supplier_bids b ON b.id=o.bid_id
 WHERE a.id=$1 AND b.submitted_by=$2 AND b.seller_id IS NOT NULL AND a.order_version=o.version AND o.state='APPROVED'
 AND a.state='PROPOSED' FOR UPDATE OF o,a`, id, actor).Scan(&seller, &order, &version)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, procurementMissing()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = procurementOwner(ctx, tx, seller); e != nil {
			return domainkit.Change{}, e
		}
		if input.Decision == "AGREED" {
			var prev ids.ID
			e = tx.QueryRow(ctx, "UPDATE vendor_supply_agreements SET state='SUPERSEDED' WHERE order_id=$1 AND state='AGREED' RETURNING id", order).Scan(&prev)
			if e == nil {
				if _, e = s.supplyDecision(ctx, tx, prev, "SUPERSEDED", 200); e != nil {
					return domainkit.Change{}, e
				}
			} else if !errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, e
			}
		}
		tag, e := tx.Exec(ctx, `UPDATE vendor_supply_agreements SET state=$2,reason=$3,decided_by=$4,decided_at=clock_timestamp()
 WHERE id=$1 AND ($2='DECLINED' OR NOT EXISTS(SELECT FROM vendor_scheduled_deliveries d WHERE d.agreement_id=$1 AND d.due_at<=clock_timestamp()))`, id, input.Decision, input.Reason, actor)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementStale()
		}
		if input.Decision == "AGREED" {
			if _, e = tx.Exec(ctx, "UPDATE vendor_purchase_orders SET version=version+1 WHERE id=$1", order); e != nil {
				return domainkit.Change{}, e
			}
			if e = s.purchaseEvent(ctx, tx, order, "APPROVED", version+1); e != nil {
				return domainkit.Change{}, e
			}
		}
		return s.supplyDecision(ctx, tx, id, input.Decision, 200)
	})
}

func (s *svc) supplyDecision(ctx context.Context, tx pgx.Tx, id ids.ID, state string, status int) (domainkit.Change, error) {
	e := s.emit(ctx, tx, "artisan.supply_agreement.changed.v1", "supply_agreement", id, map[string]any{"id": id, "state": state})
	return procurementChange("schedule", "supply_agreement", id, status, map[string]any{"state": state}), e
}

func (s *svc) supplyList(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT a.id,jsonb_build_object('id',a.id,'order_id',o.id,'order_version',a.order_version,'terms',a.terms,
 'state',CASE WHEN o.state='CANCELLED' THEN 'CANCELLED' WHEN a.state='PROPOSED' AND a.order_version<>o.version THEN 'STALE' ELSE a.state END,
 'decided_at',a.decided_at,'reason',a.reason,'schedule',(SELECT jsonb_agg(jsonb_build_object('quantity',trim_scale(d.qty)::text,
 'due_at',d.due_at,'delivered',o.accepted>=d.cumulative,'overdue_at',(SELECT observed_at FROM vendor_schedule_alerts WHERE agreement_id=a.id AND due_at=d.due_at)) ORDER BY d.due_at) FROM
 (SELECT qty,due_at,sum(qty) OVER (ORDER BY due_at) cumulative FROM vendor_scheduled_deliveries WHERE agreement_id=a.id) d))
 FROM vendor_supply_agreements a JOIN vendor_purchase_orders o ON o.id=a.order_id JOIN vendor_supplier_bids b ON b.id=o.bid_id
 WHERE ($2::uuid IS NULL OR a.id<$2) AND (a.proposer=$1 OR b.submitted_by=$1) ORDER BY a.id DESC LIMIT 51`)
}

func (s *svc) supplierPerformance(w http.ResponseWriter, r *http.Request) {
	var filter *ids.ID
	if chi.URLParam(r, "id") != "" {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		filter = &id
	}
	s.privatePage(w, r, `SELECT coalesce(b.seller_id,b.supplier_id) ref,jsonb_build_object('seller_id',b.seller_id,'supplier_id',b.supplier_id,
 'orders',count(*),'cancelled',count(*) FILTER(WHERE o.state='CANCELLED'),'matched',count(*) FILTER(WHERE o.state='MATCHED'),
 'received',count(*) FILTER(WHERE o.state IN ('RECEIVED','MATCHED')),
 'late',count(*) FILTER(WHERE o.state<>'CANCELLED' AND coalesce(g.last_receipt,clock_timestamp())>o.due_at),
 'discrepancies',count(*) FILTER(WHERE g.discrepancy))
 FROM vendor_purchase_orders o JOIN vendor_supplier_bids b ON b.id=o.bid_id JOIN vendor_rfqs r ON r.id=b.rfq_id
 CROSS JOIN LATERAL (SELECT CASE WHEN o.accepted=o.qty THEN max(created_at) END last_receipt,
 bool_or(rejected>0 OR action='RETURN') discrepancy FROM vendor_goods_receipts WHERE order_id=o.id) g
 WHERE r.created_by=$1 AND ($3::uuid IS NULL OR coalesce(b.seller_id,b.supplier_id)=$3) AND ($2::uuid IS NULL OR coalesce(b.seller_id,b.supplier_id)<$2)
 GROUP BY b.seller_id,b.supplier_id ORDER BY ref DESC LIMIT 51`, filter)
}
