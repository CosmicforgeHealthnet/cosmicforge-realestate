package usecases

import (
	"context"
	"encoding/json"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type posSettlement struct {
	ID, Buyer, Register  ids.ID
	Goods, Amount, Fee   int64
	Digest, Terms, State string
	Intent, Allocation   *ids.ID
	Attempt              int64
	Action               string
	Case                 *ids.ID
	Recorded             bool
	Outcome              string
}

func (a posSettlement) reviewDigest() string {
	raw, _ := json.Marshal([]any{a.ID, a.Terms, a.Action, a.Allocation, a.Amount})
	return security.SHA256Hex(raw)
}

func (s *svc) posReviewOutcome(ctx context.Context, a posSettlement) string {
	if a.Outcome != "" || a.Case == nil || s.admin == nil || a.Allocation == nil {
		return a.Outcome
	}
	var response struct {
		Data struct {
			ID         ids.ID `json:"id"`
			Ref        string `json:"source_reference"`
			Source     string `json:"source_service"`
			Kind       string `json:"kind"`
			State      string `json:"state"`
			Outcome    string `json:"outcome"`
			Proposed   ids.ID `json:"proposed_by"`
			Decided    ids.ID `json:"decided_by"`
			Amount     int64  `json:"amount_minor"`
			Currency   string `json:"currency"`
			Attributes struct {
				Digest     string `json:"digest"`
				Allocation ids.ID `json:"allocation_id"`
				Quote      ids.ID `json:"quote_id"`
			} `json:"attributes"`
		}
	}
	ref := "pos-refund:" + a.ID.String()
	if e := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {"FINANCIAL_REMEDY"}, "reference": {ref}}}, &response); e != nil {
		return ""
	}
	d := response.Data
	if d.ID != *a.Case || d.Ref != ref || d.Source != string(platform.ArtisanService) || d.Kind != "FINANCIAL_REMEDY" || d.State != "DECIDED" ||
		d.Amount != a.Amount || d.Currency != "NGN" || d.Attributes.Digest != a.reviewDigest() || d.Attributes.Allocation != *a.Allocation || d.Attributes.Quote != a.ID ||
		d.Proposed.ValidateV7() != nil || d.Decided.ValidateV7() != nil || d.Decided == d.Proposed || d.Outcome != "APPROVED" && d.Outcome != "DECLINED" {
		return ""
	}
	return d.Outcome
}
func (s *svc) requestPOSReview(ctx context.Context, a posSettlement) error {
	digest := a.reviewDigest()
	ref := "pos-refund:" + a.ID.String()
	body := map[string]any{"kind": "FINANCIAL_REMEDY", "source_reference": ref, "title": "Review electronic register return", "summary": "Verify the approved adjustment, protected funds and prior reversals before authorizing a refund through Payment.", "currency": "NGN", "amount_minor": a.Amount, "attributes": map[string]any{"quote_id": a.ID, "allocation_id": a.Allocation, "agreement_digest": a.Digest, "digest": digest, "action": a.Action}}
	caseID, e := s.requestFinancialReview(ctx, ref, body, a.Amount, digest, a.Allocation)
	if e != nil {
		return e
	}
	_, e = s.rt.Pool.Exec(ctx, "UPDATE vendor_pos_charges SET refund_case=$2 WHERE id=$1 AND refund_case IS NULL", a.ID, caseID)
	return e
}

func (s *svc) syncPOS(ctx context.Context) error {
	// Unaccepted offers have ordinary expiring holds. Pending payments have no
	// time-based release, even if a callback or the provider is unavailable.
	if _, e := s.rt.Pool.Exec(ctx, `UPDATE vendor_pos_charges SET state='EXPIRED',next_check=NULL
 WHERE id IN (SELECT id FROM vendor_pos_charges WHERE state IN ('AWAITING_APPROVAL','READY') AND expires_at<=now()
 ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)`); e != nil {
		return e
	}
	if s.payment == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM vendor_pos_charges WHERE next_check<=now() AND terms_digest IS NOT NULL
 ORDER BY next_check LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_pos_charges c SET attempts=attempts+1,next_check=now()+least(60,attempts+1)*interval '15 seconds'
 FROM due,vendor_pos_shifts st WHERE c.id=due.id AND st.id=c.shift_id
 RETURNING c.id,c.buyer_ref,st.register_id,c.goods_minor,c.amount_minor,c.fee_minor,c.digest,c.terms_digest,c.state,
 c.intent_ref,c.allocation_ref,c.attempts,coalesce(c.refund_action,''),c.refund_case,EXISTS(SELECT FROM vendor_pos_receipts WHERE id=c.id),coalesce(c.review_outcome,'')`)
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, pgx.RowToStructByPos[posSettlement])
	if e != nil {
		return e
	}
	for _, a := range batch {
		d, err := s.readPOSFunding(ctx, a.ID, a.Buyer, a.Goods, a.Amount, a.Digest, a.Terms)
		if err != nil || d.Fee != a.Fee || a.Intent != nil && (d.Intent == nil || *d.Intent != *a.Intent) || a.Allocation != nil && (d.Allocation == nil || *d.Allocation != *a.Allocation) {
			continue
		}
		if a.Action != "" && a.Case == nil && a.Allocation != nil {
			if err = s.requestPOSReview(ctx, a); err != nil {
				continue
			}
		}
		outcome := s.posReviewOutcome(ctx, a)
		next := "PENDING"
		switch {
		case d.Reversed || a.Recorded && !d.Funded:
			next = "REVIEW"
		case d.Refunded == a.Amount && d.Intent != nil:
			next = "REFUNDED"
			if a.Recorded && (a.Action == "" || outcome != "APPROVED") {
				next = "REVIEW"
			}
		case d.Refunded > 0:
			next = "REVIEW"
		case a.Action != "" && outcome != "DECLINED":
			next = "REFUND_PENDING"
		case d.State == "VERIFIED_SUCCESS" && d.Funded && d.Protected && d.Allocation != nil:
			next = "SETTLED"
		case a.Recorded || d.Funded && d.Allocation != nil:
			next = "REVIEW"
		case d.Allocation == nil && (d.State == "EXPIRED" && d.Intent == nil || (d.State == "VERIFIED_FAILURE" || d.State == "CANCELLED") && d.Intent != nil):
			next = "FAILED"
		}
		e = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			// Keep the register -> charge -> lots lock order used by shift close.
			if _, err := tx.Exec(ctx, "SELECT id FROM vendor_pos_registers WHERE id=$1 FOR UPDATE", a.Register); err != nil {
				return err
			}
			released := beneficiaryRelease(d.Lines, d.Goods-d.Fee, next == "SETTLED")
			tag, err := tx.Exec(ctx, `UPDATE vendor_pos_charges SET state=$2,funding_confirmed=$9,reversed=$10,released_minor=$11,review_outcome=nullif($8,''),intent_ref=$3,allocation_ref=$4,refunded_minor=$5,checked_at=clock_timestamp(),
 next_check=CASE WHEN $2='FAILED' OR ($2='REFUNDED' AND NOT EXISTS(SELECT FROM vendor_pos_receipts WHERE id=$1)) THEN NULL WHEN $2='REFUND_PENDING' OR ($2='REVIEW' AND refund_action IS NOT NULL AND coalesce($8,'')<>'DECLINED') THEN now()+interval '15 seconds' WHEN $2='PENDING' THEN next_check ELSE now()+interval '10 minutes' END
 WHERE id=$1 AND attempts=$6 AND state=$7`, a.ID, next, d.Intent, d.Allocation, d.Refunded, a.Attempt, a.State, outcome, d.Funded, d.Reversed, released)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			if !a.Recorded && (next == "SETTLED" || next == "FAILED" || next == "REFUNDED") {
				return s.resolvePOSTender(ctx, tx, a, d, next == "SETTLED")
			}
			if next == "REFUNDED" && a.Recorded {
				tag, err = tx.Exec(ctx, `INSERT INTO vendor_pos_adjustments(receipt_id,action,reason,approved_by,shift_id)
 SELECT id,refund_action,refund_reason,refund_owner,refund_shift FROM vendor_pos_charges WHERE id=$1 ON CONFLICT DO NOTHING`, a.ID)
				if err != nil || tag.RowsAffected() == 0 {
					return err
				}
				if err = restockPOS(ctx, tx, a.ID); err != nil {
					return err
				}
				return s.posEvent(ctx, tx, a.ID, a.Action)
			}
			return nil
		})
		if e != nil {
			return e
		}
	}
	return nil
}

func (s *svc) resolvePOSTender(ctx context.Context, tx pgx.Tx, a posSettlement, d domainkit.POSBacking, sold bool) error {
	var c posCart
	if e := tx.QueryRow(ctx, "SELECT cart FROM vendor_pos_charges WHERE id=$1", a.ID).Scan(&c); e != nil {
		return e
	}
	rows, e := tx.Query(ctx, `SELECT h.id FROM vendor_pos_charge_holds p JOIN vendor_stock_reservations h ON h.id=p.reservation_id
 JOIN vendor_stock_lots l ON l.id=h.lot_id WHERE p.charge_id=$1 AND h.state='HELD' ORDER BY l.id FOR UPDATE OF l,h`, a.ID)
	if e != nil {
		return e
	}
	holds, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if e != nil {
		return e
	}
	if len(holds) != len(c.Items) {
		return posChanged()
	}
	for _, id := range holds {
		if _, e = tx.Exec(ctx, `WITH closed AS(UPDATE vendor_stock_reservations SET state='RELEASED' WHERE id=$1 RETURNING *)
 INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
 SELECT $2,lot_id,id,'RELEASE',qty,created_by FROM closed`, id, ids.New()); e != nil {
			return e
		}
	}
	if !sold {
		return nil
	}
	_, e = tx.Exec(ctx, `WITH n AS(UPDATE vendor_pos_registers SET next_number=next_number+1 WHERE id=$2 RETURNING next_number-1 number)
 INSERT INTO vendor_pos_receipts(id,shift_id,register_id,device_id,local_id,digest,number,mode,occurred_at,amount_minor,currency,lines,discount_minor)
 SELECT c.id,c.shift_id,$2,c.device_id,c.local_id,c.digest,n.number,'ELECTRONIC',$3,$4,'NGN',c.lines,0 FROM vendor_pos_charges c,n WHERE c.id=$1`, a.ID, a.Register, c.Occurred, d.Amount)
	if e != nil {
		return e
	}
	for _, l := range c.Items {
		if _, e = tx.Exec(ctx, `WITH sold AS (UPDATE vendor_stock_lots SET on_hand=on_hand-$2::text::numeric,version=version+1 WHERE id=$1 RETURNING id)
 INSERT INTO vendor_pos_movements(receipt_id,lot_id,action,qty) SELECT $3,id,'SALE',$2::text::numeric FROM sold`, l.Lot, l.Quantity, a.ID); e != nil {
			return e
		}
	}
	return s.posEvent(ctx, tx, a.ID, "RECORDED")
}
