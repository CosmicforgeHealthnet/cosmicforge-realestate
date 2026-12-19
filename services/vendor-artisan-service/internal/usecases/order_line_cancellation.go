package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func lineChanged() error {
	return apperrors.Conflict("ORDER_LINE_CHANGED", "Review the order version, unpicked quantity, cancellation status and original paid amount.")
}

// The same seller order lock serializes picking, requests and decisions.
// The financial references come exclusively from the verified original sale.
const paidLine = ` FROM vendor_seller_orders o JOIN vendor_order_lines l ON l.order_id=o.id
 JOIN vendor_checkout_holds h ON h.id=o.hold_id AND h.state='PAID'
 JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 JOIN vendor_payment_operations pay ON pay.hold_id=h.id AND pay.quote_ref=o.acceptance_ref AND pay.terms_digest=o.terms_digest
 AND pay.payment_state='VERIFIED_SUCCESS' AND pay.intent_ref IS NOT NULL AND pay.allocation_ref IS NOT NULL `

func unpickedLine(ctx context.Context, tx pgx.Tx, line ids.ID) error {
	var ready bool
	e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM vendor_shipments s WHERE s.line_id=l.id AND s.state<>'CANCELLED')
 AND NOT EXISTS(SELECT FROM provider_mixed_checkouts m WHERE m.hold_id=o.hold_id)
 AND (l.snapshot->>'quantity')::numeric=coalesce((SELECT sum(r.qty) FROM vendor_stock_reservations r
 JOIN vendor_stock_lots t ON t.id=r.lot_id WHERE r.commerce_hold=o.hold_id AND t.sku_id=l.sku_id
 AND t.workspace_id=o.workspace_id AND r.state='HELD'),0)
 FROM vendor_order_lines l JOIN vendor_seller_orders o ON o.id=l.order_id WHERE l.id=$1`, line).Scan(&ready)
	if e == nil && !ready {
		return lineChanged()
	}
	return e
}

func (s *svc) requestLineCancellation(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerLineCancellation
	s.rt.Command(w, r, "order_line.request_cancellation", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !signedBuyer(ctx, in.Buyer) {
			return domainkit.Change{}, missingOrder()
		}
		switch in.Reason {
		case "ORDERED_IN_ERROR", "NO_LONGER_NEEDED", "DELIVERY_DELAY", "SAFETY":
		default:
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a cancellation reason.")
		}
		var version, amount int64
		var state string
		err := tx.QueryRow(ctx, `SELECT o.version,o.state,(l.snapshot->>'subtotal_minor')::bigint+l.tax_minor`+paidLine+`
  WHERE o.id=$1 AND l.id=$2 AND q.buyer_ref=$3 AND q.checkout_ref=$4 AND q.id=$5 AND q.digest=$6
  FOR UPDATE OF o FOR SHARE OF l,pay`, in.Order, in.Line, in.Buyer, in.Checkout, in.Quote, in.Digest).Scan(&version, &state, &amount)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingOrder()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if version != in.Version || amount != in.Amount || amount <= 0 || state != "PAID" && state != "PARTIAL" {
			return domainkit.Change{}, lineChanged()
		}
		if err = unpickedLine(ctx, tx, in.Line); err != nil {
			return domainkit.Change{}, err
		}
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_line_cancellations(id,line_id,buyer_ref,reason,amount_minor,state)
  VALUES($1,$2,$3,$4,$5,'REQUESTED') ON CONFLICT(line_id) DO NOTHING`, id, in.Line, in.Buyer, in.Reason, amount)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, lineChanged()
		}
		return s.lineCancellationChange(ctx, tx, in.Order, in.Line, in.Checkout, "requested", false)
	})
}

func (s *svc) decideLineCancellation(w http.ResponseWriter, r *http.Request) {
	order, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		ID       ids.ID `json:"cancellation_id"`
		Version  int64  `json:"order_version"`
		Amount   int64  `json:"amount_minor"`
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	s.rt.Command(w, r, "order_line.decide_cancellation", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := requireStaffStepUp(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		refer := in.Decision == "REFER" && in.Reason == "BUYER_REQUEST"
		decline := in.Decision == "DECLINE" && (in.Reason == "FULFILMENT_REQUIRED" || in.Reason == "TERMS_EXCLUDE_CANCELLATION")
		if !refer && !decline {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose the decision and its matching reason.")
		}
		actor := domainkit.ActorID(ctx)
		var line, checkout ids.ID
		var version int64
		var request, facts json.RawMessage
		req := refundRequest{Return: in.ID, Order: order}
		err := tx.QueryRow(ctx, `SELECT l.id,q.checkout_ref,o.version,pay.quote_ref,pay.allocation_ref,l.sku_id,c.amount_minor,
  jsonb_build_object('kind','UNPICKED_CANCELLATION','reason',c.reason,'line_id',l.id,'quantity',l.snapshot->>'quantity',
    'amount_minor',c.amount_minor,'terms_digest',o.terms_digest,'tax_minor',l.tax_minor,'intent_id',pay.intent_ref)`+paidLine+`
  JOIN vendor_line_cancellations c ON c.line_id=l.id AND c.buyer_ref=q.buyer_ref
  JOIN provider_workspace_memberships m ON m.workspace_id=o.workspace_id AND m.membership='OWNER'
  WHERE o.id=$1 AND c.id=$2 AND m.account_id=$3 AND c.state='REQUESTED'
  AND c.amount_minor=(l.snapshot->>'subtotal_minor')::bigint+l.tax_minor FOR UPDATE OF o,c FOR SHARE OF l,pay`, order, in.ID, actor).Scan(
			&line, &checkout, &version, &req.Quote, &req.Allocation, &req.Variant, &req.Amount, &facts)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingOrder()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if version != in.Version || req.Amount != in.Amount {
			return domainkit.Change{}, lineChanged()
		}
		if err = unpickedLine(ctx, tx, line); err != nil {
			return domainkit.Change{}, err
		}
		state := "DECLINED"
		if refer {
			raw, err := json.Marshal([]any{req, actor, facts})
			if err != nil {
				return domainkit.Change{}, err
			}
			req.Digest = security.SHA256Hex(raw)
			request, err = json.Marshal(req)
			if err != nil {
				return domainkit.Change{}, err
			}
			state = "PENDING_PAYMENT"
		} else {
			facts = nil
		}
		_, err = tx.Exec(ctx, `UPDATE vendor_line_cancellations SET decided_by=$2,decision=$3,state=$4,
  request=$5,facts=$6,reconcile_at=CASE WHEN $4='PENDING_PAYMENT' THEN now() END,version=version+1 WHERE id=$1`, in.ID, actor, in.Reason, state, request, facts)
		if err != nil {
			return domainkit.Change{}, err
		}
		return s.lineCancellationChange(ctx, tx, order, line, checkout, "decided", false)
	})
}

func (s *svc) lineCancellationChange(ctx context.Context, tx pgx.Tx, order, line, checkout ids.ID, action string, released bool) (domainkit.Change, error) {
	var version int64
	var state string
	err := tx.QueryRow(ctx, `UPDATE vendor_seller_orders o SET version=version+1,state=CASE
 WHEN NOT $2 OR state='EXCEPTION' OR EXISTS(SELECT FROM vendor_stock_reservations r JOIN vendor_stock_lots t ON t.id=r.lot_id
 WHERE r.commerce_hold=o.hold_id AND t.workspace_id=o.workspace_id AND r.state='HELD') THEN state
 WHEN EXISTS(SELECT FROM vendor_shipments s WHERE s.order_id=o.id AND s.state='ACCEPTED') THEN 'COLLECTED'
 ELSE 'CANCELLED' END WHERE id=$1 RETURNING version,state`, order, released).Scan(&version, &state)
	if err != nil {
		return domainkit.Change{}, err
	}
	if err = s.orderEvent(ctx, tx, order, checkout, state, version); err != nil {
		return domainkit.Change{}, err
	}
	var out domainkit.LineCancellation
	if err = tx.QueryRow(ctx, "SELECT cancellation FROM vendor_order_line_progress WHERE id=$1", line).Scan(&out); err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: out, Audit: &audit.Event{Action: "order_line.cancellation_" + action, TargetType: "order_line", TargetID: line, Changes: map[string]any{"cancellation_id": out.ID, "state": out.State, "version": out.Version}}}, nil
}

// Emit progress for the complete seller scope at each version, including
// siblings unchanged in a partial dispatch. No buyer or payment identifiers.
func (s *svc) orderLineEvents(ctx context.Context, tx pgx.Tx, order ids.ID, version int64) error {
	rows, e := tx.Query(ctx, `SELECT l.id,p.state,coalesce(p.cancellation->>'state','') FROM vendor_order_lines l
 JOIN vendor_order_line_progress p ON p.id=l.id WHERE l.order_id=$1 ORDER BY l.id`, order)
	if e != nil {
		return e
	}
	type progress struct {
		Line                ids.ID
		State, Cancellation string
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[progress])
	if e != nil {
		return e
	}
	for _, item := range items {
		body := map[string]any{"order_id": order, "state": item.State, "version": version}
		if item.Cancellation != "" {
			body["cancellation"] = item.Cancellation
		}
		if e = s.emit(ctx, tx, "artisan.order_line.changed.v1", "order_line", item.Line, body); e != nil {
			return e
		}
	}
	return nil
}
