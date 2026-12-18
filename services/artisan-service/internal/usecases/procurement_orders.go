package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type supplyOrder struct {
	ID, RFQ, Workspace, Bid     ids.ID
	Unit, State                 string
	Amount, Version, BidVersion int64
}

func (s *svc) purchaseAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in struct {
			Version  int64  `json:"version"`
			Ref      string `json:"reference"`
			Quantity string `json:"quantity"`
			Rejected string `json:"rejected"`
			Note     string `json:"note"`
			Amount   int64  `json:"amount_minor"`
		}
		s.rt.Command(w, r, "procurement."+action, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			o := supplyOrder{ID: id}
			owner := false
			e := tx.QueryRow(ctx, `SELECT r.id,r.workspace_id,b.id,l.unit,o.state,o.amount_minor,o.version,o.bid_version,r.created_by=$1
 FROM vendor_purchase_orders o JOIN vendor_supplier_bids b ON b.id=o.bid_id JOIN vendor_rfq_lines l ON l.id=b.line_id JOIN vendor_rfqs r ON r.id=l.rfq_id
 WHERE o.id=$2 AND (r.created_by=$1 OR ($3 AND `+directStaff+`)) FOR UPDATE OF r,b,l,o`, actor, id, action == "receive" || action == "return").Scan(&o.RFQ, &o.Workspace, &o.Bid, &o.Unit, &o.State, &o.Amount, &o.Version, &o.BidVersion, &owner)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, procurementMissing()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if o.Version != in.Version || o.State == "MATCHED" || o.State == "CANCELLED" {
				return domainkit.Change{}, procurementStale()
			}
			if owner {
				if e = procurementOwner(ctx, tx, o.Workspace); e != nil {
					return domainkit.Change{}, e
				}
			} else {
				var ok bool
				e = tx.QueryRow(ctx, `SELECT true FROM provider_staff g JOIN vendor_rfqs r ON r.warehouse_id=g.warehouse_id
 WHERE r.id=$1 AND g.account_id=$2 AND g.state='ACTIVE' AND 'VENDOR_WAREHOUSE'=ANY(g.permissions) FOR SHARE OF g`, o.RFQ, actor).Scan(&ok)
				if e != nil {
					return domainkit.Change{}, procurementErr(e)
				}
			}
			if action == "cancel" || action == "match" {
				var disputed bool
				if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM vendor_supplier_disputes WHERE order_id=$1 AND resolved_at IS NULL)", id).Scan(&disputed); e != nil {
					return domainkit.Change{}, e
				}
				if disputed {
					return domainkit.Change{}, procurementStale()
				}
			}
			in.Ref = strings.ToUpper(strings.TrimSpace(in.Ref))
			if action != "cancel" && (len(in.Ref) < 2 || len(in.Ref) > 120) {
				return domainkit.Change{}, procurementInput()
			}
			data := map[string]any{"version": in.Version + 1}
			switch action {
			case "cancel":
				if !jobText(in.Note) || in.Amount != 0 || in.Quantity != "" || in.Rejected != "" || in.Ref != "" {
					return domainkit.Change{}, procurementInput()
				}
				e = s.cancelPurchase(ctx, tx, o, in.Note)
				o.State = "CANCELLED"
			case "match":
				if in.Amount != o.Amount || in.Rejected != "" || in.Note != "" || !validStockQuantity(in.Quantity, o.Unit) {
					return domainkit.Change{}, procurementStale()
				}
				// Recompute net receipts from the immutable ledger as well as checking
				// the cached accepted quantity. Never create a payable for rejected goods.
				tag, err := tx.Exec(ctx, `INSERT INTO vendor_invoice_matches(order_id,workspace_id,reference,qty,amount_minor,matched_by)
 SELECT o.id,$2,$3,o.qty,o.amount_minor,$4 FROM vendor_purchase_orders o WHERE o.id=$1 AND o.state='RECEIVED'
 AND o.qty=$5::text::numeric AND o.accepted=o.qty AND o.amount_minor=$6 AND o.qty=(
 SELECT sum(CASE WHEN action='RETURN' THEN -accepted ELSE accepted END) FROM vendor_goods_receipts WHERE order_id=o.id)
 ON CONFLICT DO NOTHING`, id, o.Workspace, in.Ref, actor, in.Quantity, in.Amount)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, procurementStale()
				}
				o.State = "MATCHED"
				_, e = tx.Exec(ctx, "UPDATE vendor_purchase_orders SET state='MATCHED',version=version+1 WHERE id=$1", id)
			case "receive", "return":
				if in.Rejected == "" {
					in.Rejected = "0"
				}
				if in.Amount != 0 || !jobText(in.Note) || in.Quantity != "0" && !validStockQuantity(in.Quantity, o.Unit) || in.Rejected != "0" && !validStockQuantity(in.Rejected, o.Unit) ||
					in.Quantity == "0" && in.Rejected == "0" || action == "return" && in.Rejected != "0" {
					return domainkit.Change{}, procurementInput()
				}
				if action == "receive" {
					if e = receivePurchaseStock(ctx, tx, id, in.Quantity, in.Rejected); e != nil {
						return domainkit.Change{}, e
					}
				}
				signed := in.Quantity
				if action == "return" {
					signed = "-" + in.Quantity
				}
				var net string
				e = tx.QueryRow(ctx, `UPDATE vendor_purchase_orders SET accepted=accepted+$2::text::numeric,version=version+1,
 state=CASE WHEN accepted+$2::text::numeric=qty THEN 'RECEIVED' WHEN accepted+$2::text::numeric=0 THEN 'APPROVED' ELSE 'PARTIALLY_RECEIVED' END
 WHERE id=$1 AND accepted+$2::text::numeric>=0 AND accepted+$2::text::numeric+$3::text::numeric<=qty
 RETURNING state,trim_scale(accepted)::text`, id, signed, in.Rejected).Scan(&o.State, &net)
				if e != nil {
					return domainkit.Change{}, procurementErr(e)
				}
				receipt := ids.New()
				tag, err := tx.Exec(ctx, `INSERT INTO vendor_goods_receipts(id,order_id,reference,action,accepted,rejected,note,recorded_by)
 VALUES($1,$2,$3,$4,$5::text::numeric,$6::text::numeric,$7,$8) ON CONFLICT DO NOTHING`, receipt, id, in.Ref, strings.ToUpper(action), in.Quantity, in.Rejected, in.Note, actor)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, procurementStale()
				}
				data["accepted"] = net
				data["receipt_id"] = receipt
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			data["state"] = o.State
			return procurementChange(action, "purchase_order", id, 200, data), s.purchaseEvent(ctx, tx, id, o.State, o.Version+1)
		})
	}
}

func (s *svc) cancelPurchase(ctx context.Context, tx pgx.Tx, o supplyOrder, reason string) error {
	if e := cancelPurchaseStock(ctx, tx, o.ID); e != nil {
		return e
	}
	var qty string
	err := tx.QueryRow(ctx, `UPDATE vendor_purchase_orders SET state='CANCELLED',version=version+1,cancellation_reason=$2
 WHERE id=$1 AND accepted=0 RETURNING qty::text`, o.ID, reason).Scan(&qty)
	if err != nil {
		return procurementErr(err)
	}
	if _, err = tx.Exec(ctx, "UPDATE vendor_rfq_lines SET awarded=awarded-$2::text::numeric WHERE id=(SELECT line_id FROM vendor_supplier_bids WHERE id=$1)", o.Bid, qty); err != nil {
		return err
	}
	var state string
	var version int64
	err = tx.QueryRow(ctx, `UPDATE vendor_rfqs SET committed=committed-$2,version=version+1,
 state=CASE WHEN state='CANCELLED' THEN state WHEN deadline<=clock_timestamp() THEN 'EXPIRED' WHEN committed=$2 THEN 'OPEN' ELSE 'PARTIALLY_AWARDED' END
 WHERE id=$1 RETURNING state,version`, o.RFQ, o.Amount).Scan(&state, &version)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "UPDATE vendor_supplier_bids SET state='WITHDRAWN' WHERE id=$1", o.Bid); err != nil {
		return err
	}
	if err = s.bidEvent(ctx, tx, o.Bid, "WITHDRAWN", o.BidVersion); err != nil {
		return err
	}
	return s.rfqEvent(ctx, tx, o.RFQ, state, version)
}

func (s *svc) expireProcurement(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		type change struct {
			ID      ids.ID
			Version int64
		}
		for _, batch := range []struct {
			sql, state string
			emit       func(context.Context, pgx.Tx, ids.ID, string, int64) error
		}{
			{`UPDATE vendor_rfqs SET state='EXPIRED',version=version+1 WHERE id IN (SELECT id FROM vendor_rfqs WHERE state IN ('OPEN','PARTIALLY_AWARDED')
 AND deadline<=now() ORDER BY deadline LIMIT 100 FOR UPDATE SKIP LOCKED) RETURNING id,version`, "EXPIRED", s.rfqEvent},
			{`UPDATE vendor_purchase_orders SET overdue_at=clock_timestamp(),version=version+1 WHERE id IN (SELECT id FROM vendor_purchase_orders
 WHERE state IN ('APPROVED','PARTIALLY_RECEIVED') AND overdue_at IS NULL AND due_at<=now() ORDER BY due_at LIMIT 100 FOR UPDATE SKIP LOCKED)
 RETURNING id,version`, "OVERDUE", s.purchaseEvent},
		} {
			rows, e := tx.Query(ctx, batch.sql)
			if e != nil {
				return e
			}
			changes, e := pgx.CollectRows(rows, pgx.RowToStructByPos[change])
			if e != nil {
				return e
			}
			for _, c := range changes {
				if e = batch.emit(ctx, tx, c.ID, batch.state, c.Version); e != nil {
					return e
				}
			}
		}
		return nil
	})
}
