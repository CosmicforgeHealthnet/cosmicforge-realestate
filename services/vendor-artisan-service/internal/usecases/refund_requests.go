package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type refundRequest struct {
	Booking    string `json:"booking_id,omitempty"`
	Return     ids.ID `json:"return_id"`
	Quote      ids.ID `json:"quote_id"`
	Allocation ids.ID `json:"allocation_id"`
	Order      ids.ID `json:"order_id"`
	Variant    ids.ID `json:"variant_id"`
	Digest     string `json:"digest"`
	Amount     int64  `json:"amount_minor"`
}
type refundObservation struct {
	Decision string `json:"decision,omitempty"`
	refundRequest
	State    string `json:"state"`
	Refunded int64  `json:"refunded_minor"`
}

func (s *svc) requestGoodsRefund(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Amount  int64 `json:"amount_minor"`
		Version int64 `json:"version"`
	}
	s.rt.Command(w, r, "goods_return.request_refund", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var shipment ids.ID
		var amount, version int64
		var facts json.RawMessage
		req := refundRequest{Return: id, Amount: input.Amount}
		err := tx.QueryRow(ctx, `SELECT r.shipment_id,r.amount_minor,r.version,o.acceptance_ref,o.id,ol.sku_id,
 jsonb_build_object('policy',r.terms,'ceiling_minor',r.amount_minor,'quantity',r.qty::text,'reason',r.reason,'disposition',r.disposition,
 'batch',(SELECT evidence->>'batch' FROM vendor_return_actions WHERE return_id=r.id AND state='REQUESTED'),
 'findings',(SELECT evidence->>'findings' FROM vendor_return_actions WHERE return_id=r.id AND state='INSPECTED' AND evidence ? 'findings'),
 'inspected_at',(SELECT created_at FROM vendor_return_actions WHERE return_id=r.id AND state='INSPECTED' AND evidence ? 'findings'))`+ownedReturn+" AND r.state='INSPECTED' AND "+noReplacement+" FOR UPDATE OF r", id, actor).Scan(&shipment, &amount, &version, &req.Quote, &req.Order, &req.Variant, &facts)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingReturn()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if version != input.Version || input.Amount <= 0 || input.Amount > amount {
			return domainkit.Change{}, returnConflict()
		}
		err = tx.QueryRow(ctx, `SELECT allocation_ref FROM vendor_payment_operations WHERE quote_ref=$1 AND payment_state='VERIFIED_SUCCESS' AND allocation_ref IS NOT NULL`, req.Quote).Scan(&req.Allocation)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, returnConflict()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		proof, err := json.Marshal([]any{req, actor, facts})
		if err != nil {
			return domainkit.Change{}, err
		}
		req.Digest = security.SHA256Hex(proof)
		_, err = tx.Exec(ctx, `INSERT INTO vendor_refund_requests(return_id,request,requested_by,amount_minor,inspection) VALUES($1,$2,$3,$4,$5)`, id, req, actor, input.Amount, facts)
		if err != nil {
			return domainkit.Change{}, err
		}
		_, err = tx.Exec(ctx, "UPDATE vendor_returns SET version=version+1,state='PENDING_PAYMENT' WHERE id=$1", id)
		if err != nil {
			return domainkit.Change{}, err
		}
		return s.returnChange(ctx, tx, id, shipment, version+1, "PENDING_PAYMENT", map[string]any{"digest": req.Digest, "amount_minor": req.Amount})
	})
}

func (s *svc) syncGoodsRefunds(ctx context.Context) error {
	if s.payment == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT return_id FROM vendor_refund_requests WHERE reconcile_at<=now() ORDER BY reconcile_at LIMIT 30 FOR UPDATE SKIP LOCKED), returns_due AS (
 UPDATE vendor_refund_requests f SET reconcile_at=now()+interval '60 seconds',observation=observation+1 FROM due WHERE f.return_id=due.return_id
 RETURNING f.request,f.inspection,f.observation,f.acknowledged_at IS NOT NULL),
 pending AS (SELECT id FROM vendor_line_cancellations WHERE reconcile_at<=now() ORDER BY reconcile_at LIMIT 15 FOR UPDATE SKIP LOCKED),
 cancellations_due AS (UPDATE vendor_line_cancellations c SET reconcile_at=now()+interval '60 seconds',observation=observation+1
 FROM pending WHERE c.id=pending.id RETURNING c.request,c.facts,c.observation,c.acknowledged_at IS NOT NULL)
 , supply_queue AS (SELECT return_id FROM managed_supply_returns WHERE reconcile_at<=now() ORDER BY reconcile_at LIMIT 15 FOR UPDATE SKIP LOCKED),
 supply_due AS (UPDATE managed_supply_returns r SET reconcile_at=now()+interval '60 seconds',observation=observation+1 FROM supply_queue q
 WHERE r.return_id=q.return_id RETURNING r.request,r.inspection,r.observation,r.acknowledged_at IS NOT NULL)
 , installation_queue AS (SELECT return_id FROM provider_installation_remedies WHERE reconcile_at<=now() ORDER BY reconcile_at LIMIT 15 FOR UPDATE SKIP LOCKED),
 installation_due AS (UPDATE provider_installation_remedies r SET reconcile_at=now()+interval '60 seconds',observation=observation+1 FROM installation_queue q
 WHERE r.return_id=q.return_id RETURNING r.request,r.facts,r.observation,r.acknowledged_at IS NOT NULL)
 SELECT *,false,false FROM returns_due UNION ALL SELECT *,true,false FROM cancellations_due UNION ALL SELECT *,false,true FROM supply_due
 UNION ALL SELECT *,false,false FROM installation_due`)
	if err != nil {
		return err
	}
	type task struct {
		Request      refundRequest
		Inspection   json.RawMessage
		Sequence     int64
		Known        bool
		Cancellation bool
		Supply       bool
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[task])
	if err != nil {
		return err
	}
	var problems []error
	for _, item := range tasks {
		req := item.Request
		var obs refundObservation
		var e error
		if !item.Known {
			obs, e = postFinancial[refundObservation](ctx, s.payment, "goods-return-reviews", "review-"+req.Return.String(), req)
			if e == nil && obs.refundRequest == req {
				if s.admin == nil {
					e = apperrors.Unavailable("Admin review unavailable.")
				} else {
					ref := "goods-return:" + req.Return.String()
					body := map[string]any{"kind": "FINANCIAL_REMEDY", "source_reference": ref, "title": "Review inspected goods return", "summary": "Check the original payment, returned quantity and stock disposition before authorizing a refund.", "currency": "NGN", "amount_minor": req.Amount, "attributes": map[string]any{"digest": req.Digest, "return_id": req.Return, "order_id": req.Order, "variant_id": req.Variant, "allocation_id": req.Allocation}}
					if req.Booking != "" {
						body["title"] = "Review unstarted package work"
						body["summary"] = "Check loss of eligibility and the original labour allocation plus labour tax. Goods and shipping remain independent."
						body["attributes"].(map[string]any)["installation"] = item.Inspection
					} else if item.Cancellation {
						body["title"] = "Review paid line cancellation"
						body["summary"] = "Check the original payment and the untouched line held for cancellation before authorizing a refund."
						body["attributes"].(map[string]any)["cancellation"] = item.Inspection
					} else if len(item.Inspection) > 0 {
						body["attributes"].(map[string]any)["inspection"] = item.Inspection
					}
					var reply struct {
						Data struct {
							Ref        string `json:"source_reference"`
							Amount     int64  `json:"amount_minor"`
							Kind       string `json:"kind"`
							Currency   string `json:"currency"`
							Attributes struct {
								Digest string `json:"digest"`
							} `json:"attributes"`
						}
					}
					e = s.admin.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/cases", IdempotencyKey: ref, Body: body}, &reply)
					d := reply.Data
					if e == nil && (d.Ref != ref || d.Kind != "FINANCIAL_REMEDY" || d.Currency != "NGN" || d.Amount != req.Amount || d.Attributes.Digest != req.Digest) {
						e = returnConflict()
					}
				}
			}
		} else {
			var reply struct{ Data refundObservation }
			e = s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/goods-return-reviews/" + req.Return.String()}, &reply)
			obs = reply.Data
		}
		if e == nil && req.Booking != "" {
			e = s.recordInstallationReview(ctx, req, item.Sequence, obs)
		} else if e == nil && item.Supply {
			e = s.recordSupplyRefund(ctx, req, item.Sequence, obs)
		} else if e == nil && item.Cancellation {
			e = s.recordLineRefund(ctx, req, item.Sequence, obs)
		} else if e == nil {
			e = s.recordGoodsRefund(ctx, req, item.Sequence, obs)
		}
		if e != nil {
			problems = append(problems, e)
		}
	}
	return errors.Join(problems...)
}

func validRefundObservation(req refundRequest, obs refundObservation) bool {
	return obs.refundRequest == req && obs.Refunded >= 0 && obs.Refunded <= req.Amount && (obs.State == "REFUNDED") == (obs.Refunded == req.Amount) &&
		(obs.State == "PENDING_PAYMENT" || obs.State == "FAILED" || obs.State == "DECLINED" || obs.State == "REFUNDED")
}

func (s *svc) recordGoodsRefund(ctx context.Context, req refundRequest, seq int64, obs refundObservation) error {
	if !validRefundObservation(req, obs) {
		return returnConflict()
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var state string
		var shipment ids.ID
		var version, paid int64
		var known bool
		e := tx.QueryRow(ctx, `SELECT r.state,r.shipment_id,r.version,f.refunded_minor,f.acknowledged_at IS NOT NULL
 FROM vendor_returns r JOIN vendor_refund_requests f ON f.return_id=r.id WHERE r.id=$1 AND f.observation=$2 FOR UPDATE OF r,f`, req.Return, seq).Scan(&state, &shipment, &version, &paid, &known)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `UPDATE vendor_refund_requests SET acknowledged_at=coalesce(acknowledged_at,now()),refunded_minor=$2,
 reconcile_at=now()+CASE WHEN $3='PENDING_PAYMENT' THEN interval '1 minute' ELSE interval '1 hour' END WHERE return_id=$1`, req.Return, obs.Refunded, obs.State)
		if e != nil || known && state == obs.State && paid == obs.Refunded {
			return e
		}
		_, e = tx.Exec(ctx, "UPDATE vendor_returns SET version=version+1,state=$2 WHERE id=$1", req.Return, obs.State)
		if e != nil {
			return e
		}
		change, e := s.returnChange(ctx, tx, req.Return, shipment, version+1, obs.State, map[string]any{"digest": req.Digest, "refunded_minor": obs.Refunded, "review_received": true})
		if e != nil {
			return e
		}
		return s.rt.Commit(ctx, tx, change)
	})
}
