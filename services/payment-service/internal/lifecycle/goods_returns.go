package lifecycle

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type GoodsReturnReview struct {
	Booking    string `json:"booking_id,omitempty"`
	Return     ids.ID `json:"return_id"`
	Quote      ids.ID `json:"quote_id"`
	Allocation ids.ID `json:"allocation_id"`
	Order      ids.ID `json:"order_id"`
	Variant    ids.ID `json:"variant_id"`
	Digest     string `json:"digest"`
	Amount     int64  `json:"amount_minor"`
}

type GoodsReturnDecision struct {
	Return     ids.ID `json:"return_id"`
	Case       ids.ID `json:"admin_case_id"`
	Digest     string `json:"digest"`
	Amount     int64  `json:"amount_minor"`
	Reviewer   ids.ID `json:"reviewer_id"`
	Supervisor ids.ID `json:"supervisor_id"`
	Decision   string `json:"decision"`
}
type GoodsRefundStatus struct {
	Decision string `json:"decision,omitempty"`
	GoodsReturnReview
	State    string `json:"state"`
	Refunded int64  `json:"refunded_minor"`
}

func (in GoodsReturnReview) authority() string {
	return "goods-return:" + in.Return.String() + ":" + in.Digest
}

// The seller's request supplies an upper bound only. Payment's independent
// case decision, evidence, approval and rail controls still apply per share.
func (s *Service) ReviewGoodsReturn(ctx context.Context, in GoodsReturnReview) (GoodsRefundStatus, error) {
	var out GoodsRefundStatus
	if e := core.Require(ctx, platform.ArtisanService); e != nil {
		return out, e
	}
	if digest, e := hex.DecodeString(in.Digest); e != nil || len(digest) != 32 || in.Amount <= 0 || in.Return.ValidateV7() != nil || in.Variant.ValidateV7() != nil {
		return out, fail("INVALID_RETURN_AUTHORIZATION")
	}
	// A worker can lose its acknowledgement after the independent review
	// or refund has completed. Return the existing projection without
	// asking the now-depleted allocation for fresh authority.
	fp := core.Fingerprint(in)
	var existing bool
	err := s.DB.QueryRow(ctx, "SELECT fingerprint=$2 FROM goods_refund_reviews WHERE return_id=$1", in.Return, fp).Scan(&existing)
	if err == nil {
		if !existing {
			return out, core.Fail(409, "RETURN_IMMUTABLE")
		}
		return s.GoodsReturnStatus(ctx, in.Return)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	q, managed, e := s.returnQuote(ctx, tx, in)
	if e != nil {
		return out, e
	}
	var valid bool
	if !managed {
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM allocation_snapshots a JOIN payment_intents i USING(intent_id)
 JOIN goods_commitments g ON g.quote_id=i.locked_quote_id
 WHERE a.allocation_id=$1 AND g.quote_id=$2 AND i.state='VERIFIED_SUCCESS'
 AND NOT EXISTS(SELECT FROM allocation_snapshots newer WHERE newer.intent_id=a.intent_id AND newer.version>a.version))`, in.Allocation, in.Quote).Scan(&valid)
		if e != nil {
			return out, e
		}
		if !valid {
			return out, fail("RETURN_REQUIRES_ACTIVE_ALLOCATION")
		}
	}
	ref := in.Variant.String()
	if managed {
		ref = "goods"
	}
	kind, beneficiary := "GOODS", in.Order
	if in.Booking != "" {
		id, err := ids.ParseV7(in.Booking)
		if managed || err != nil || id.String() != in.Booking {
			return out, fail("RETURN_COMPONENT_MISMATCH")
		}
		sameOrder := false
		for _, c := range q.Components {
			if c.Kind == "GOODS" && c.Ref == in.Variant.String() && c.Beneficiary != nil && *c.Beneficiary == in.Order {
				sameOrder = true
			}
		}
		if !sameOrder {
			return out, fail("RETURN_COMPONENT_MISMATCH")
		}
		ref, kind, beneficiary = "labour-"+in.Booking, "LABOUR", id
	}
	var goods, tax int64
	for _, c := range q.Components {
		if c.Ref == ref && c.Kind == kind && c.Beneficiary != nil && *c.Beneficiary == beneficiary {
			goods = c.AmountMinor
		}
		if c.Kind == "TAX" && c.TaxBaseRef == ref {
			tax += c.AmountMinor
		}
	}
	if goods <= 0 || in.Amount > goods+tax || in.Booking != "" && in.Amount != goods+tax {
		return out, fail("RETURN_COMPONENT_MISMATCH")
	}
	if in.Booking != "" {
		// Serialize this unstarted-work review with any release. A review
		// cannot unwind an earned or previously released payment.
		var released int64
		e = tx.QueryRow(ctx, `SELECT released_minor FROM allocation_lines WHERE allocation_id=$1 AND authority_id=$2
 AND snapshot->>'component_ref'=$3 AND snapshot->>'kind'='BENEFICIARY' FOR UPDATE`, in.Allocation, beneficiary, ref).Scan(&released)
		if errors.Is(e, pgx.ErrNoRows) || e == nil && released != 0 {
			return out, core.Fail(409, "INSTALLATION_REVIEW_UNAVAILABLE")
		}
		if e != nil {
			return out, e
		}
	}
	tag, e := tx.Exec(ctx, `INSERT INTO goods_refund_reviews(return_id,quote_id,allocation_id,component_ref,amount_minor,fingerprint,snapshot)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, in.Return, in.Quote, in.Allocation, ref, in.Amount, fp, raw(in))
	if e != nil {
		return out, e
	}
	if tag.RowsAffected() == 0 {
		var same bool
		if e = tx.QueryRow(ctx, "SELECT fingerprint=$2 FROM goods_refund_reviews WHERE return_id=$1", in.Return, fp).Scan(&same); e != nil {
			if errors.Is(e, pgx.ErrNoRows) {
				return out, core.Fail(409, "RETURN_IMMUTABLE")
			}
			return out, e
		}
		if !same {
			return out, core.Fail(409, "RETURN_IMMUTABLE")
		}
	} else {
		var within bool
		if e = tx.QueryRow(ctx, `SELECT sum(amount_minor)<=$3::bigint FROM goods_refund_reviews WHERE quote_id=$1 AND component_ref=$2`, in.Quote, ref, goods+tax).Scan(&within); e != nil {
			return out, e
		}
		if !within {
			return out, core.Fail(409, "REFUND_CAP_EXCEEDED")
		}
		if e = s.Audit(ctx, tx, "goods.return_requested", in.Return.String(), in); e != nil {
			return out, e
		}
	}
	if e = tx.Commit(ctx); e != nil {
		return out, e
	}
	return s.GoodsReturnStatus(ctx, in.Return)
}

// Called while the original intent is locked. Other refund types retain
// their own authority paths and cannot contribute to this return's total.
func validateReturnRefund(ctx context.Context, tx pgx.Tx, a Allocation, c FinancialCase, in RefundRequest) error {
	if !strings.HasPrefix(in.AuthorityRef, "goods-return:") && !strings.HasPrefix(c.AuthorityRef, "goods-return:") {
		if c.Kind == "REFUND_REVIEW" {
			var goods bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM goods_commitments WHERE quote_id=$1 UNION ALL SELECT FROM locked_quotes WHERE quote_id=$1 AND snapshot->>'business_ref' LIKE 'property-supply:%')", a.QuoteID).Scan(&goods); err != nil {
				return err
			}
			if goods {
				return fail("RETURN_AUTHORITY_REQUIRED")
			}
		}
		return nil
	}
	parts := strings.Split(in.AuthorityRef, ":")
	if len(parts) != 3 || c.AuthorityRef != in.AuthorityRef || c.Kind != "REFUND_REVIEW" {
		return fail("RETURN_AUTHORITY_REQUIRED")
	}
	id, err := ids.ParseV7(parts[1])
	if err != nil {
		return fail("RETURN_AUTHORITY_REQUIRED")
	}
	var review GoodsReturnReview
	if err = load(ctx, tx, "SELECT snapshot FROM goods_refund_reviews WHERE return_id=$1", id, &review); err != nil {
		return err
	}
	var approved bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM goods_refund_decisions WHERE return_id=$1 AND decision='APPROVED')", id).Scan(&approved); err != nil {
		return err
	}
	if !approved {
		return core.Fail(403, "RETURN_APPROVAL_REQUIRED")
	}
	if review.Allocation != a.ID || review.authority() != in.AuthorityRef {
		return fail("RETURN_AUTHORITY_REQUIRED")
	}
	var component string
	if err = tx.QueryRow(ctx, "SELECT component_ref FROM goods_refund_reviews WHERE return_id=$1", id).Scan(&component); err != nil {
		return err
	}
	tax := "tax-" + review.Variant.String()
	if review.Booking != "" {
		if component != "labour-"+review.Booking {
			return fail("RETURN_COMPONENT_MISMATCH")
		}
		tax = "tax-" + component
	} else if component == "goods" {
		tax = "tax"
	} else if component != review.Variant.String() {
		return fail("RETURN_COMPONENT_MISMATCH")
	}
	matched := false
	for _, l := range a.Lines {
		if l.ID == in.LineID && (l.ComponentRef == component || l.Kind == "TAX" && l.ComponentRef == tax) {
			matched = true
		}
	}
	if !matched {
		return fail("RETURN_COMPONENT_MISMATCH")
	}
	var used int64
	if err = tx.QueryRow(ctx, `SELECT coalesce(sum(amount_minor),0) FROM refund_attempts WHERE intent_id=$1 AND snapshot->>'authority_ref'=$2 AND state NOT IN ('CONFIRMED_FAILED','CANCELLED')`, a.IntentID, in.AuthorityRef).Scan(&used); err != nil {
		return err
	}
	if in.AmountMinor > review.Amount-used {
		return core.Fail(409, "REFUND_CAP_EXCEEDED")
	}
	return nil
}

func (s *Service) GoodsReturnStatus(ctx context.Context, id ids.ID) (GoodsRefundStatus, error) {
	var out GoodsRefundStatus
	if e := core.Require(ctx, platform.ArtisanService); e != nil && core.Require(ctx, platform.AdminService) != nil {
		return out, e
	}
	e := s.DB.QueryRow(ctx, "SELECT r.snapshot,coalesce(d.decision,'') FROM goods_refund_reviews r LEFT JOIN goods_refund_decisions d USING(return_id) WHERE return_id=$1", id).Scan(&out.GoodsReturnReview, &out.Decision)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, core.Fail(404, "RETURN_REVIEW_NOT_FOUND")
	}
	if e != nil {
		return out, e
	}
	var failed, pending bool
	// A confirmed retry can resolve a failed attempt while other components
	// are still pending. Never use another line's refund to clear the error.
	e = s.DB.QueryRow(ctx, `WITH attempts AS (
 SELECT r.refund_id,r.case_id,r.created_at,r.state,r.amount_minor,
 EXISTS(SELECT FROM financial_reversals v WHERE v.refund_id=r.refund_id) reversed
 FROM refund_attempts r JOIN allocation_lines l ON l.line_id=r.line_id WHERE l.allocation_id=$1 AND r.snapshot->>'authority_ref'=$2
 ), outcomes AS (
 SELECT *,coalesce(sum(amount_minor) FILTER(WHERE state='CONFIRMED_REFUNDED' AND NOT reversed)
 OVER(PARTITION BY case_id ORDER BY created_at,refund_id ROWS BETWEEN 1 FOLLOWING AND UNBOUNDED FOLLOWING),0) recovered
 FROM attempts)
 SELECT coalesce(sum(amount_minor) FILTER(WHERE state='CONFIRMED_REFUNDED' AND NOT reversed),0),
 coalesce(bool_or(reversed OR state IN ('CONFIRMED_FAILED','CANCELLED') AND recovered<amount_minor),false),
 coalesce(bool_or(state NOT IN ('CONFIRMED_FAILED','CANCELLED','CONFIRMED_REFUNDED')),false)
 FROM outcomes`, out.Allocation, out.authority()).Scan(&out.Refunded, &failed, &pending)
	if e != nil {
		return out, e
	}
	out.State = "PENDING_PAYMENT"
	if out.Refunded == out.Amount {
		out.State = "REFUNDED"
	} else if out.Decision == "DECLINED" {
		out.State = "DECLINED"
	} else if failed && !pending {
		out.State = "FAILED"
	}
	return out, nil
}

func (s *Service) DecideGoodsReturn(ctx context.Context, in GoodsReturnDecision) (GoodsRefundStatus, error) {
	var out GoodsRefundStatus
	if err := core.Require(ctx, platform.AdminService); err != nil {
		return out, err
	}
	if in.Case.ValidateV7() != nil || in.Reviewer.ValidateV7() != nil || in.Supervisor.ValidateV7() != nil || in.Reviewer == in.Supervisor || !has([]string{"APPROVED", "DECLINED"}, in.Decision) {
		return out, fail("INDEPENDENT_RETURN_DECISION_REQUIRED")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	var review GoodsReturnReview
	if e = load(ctx, tx, "SELECT snapshot FROM goods_refund_reviews WHERE return_id=$1 FOR UPDATE", in.Return, &review); e != nil {
		return out, e
	}
	if review.Digest != in.Digest || review.Amount != in.Amount {
		return out, core.Fail(409, "RETURN_IMMUTABLE")
	}
	fp := core.Fingerprint(in)
	tag, e := tx.Exec(ctx, "INSERT INTO goods_refund_decisions(return_id,admin_case,decision,fingerprint,snapshot) VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING", in.Return, in.Case, in.Decision, fp, raw(in))
	if e != nil {
		return out, e
	}
	if tag.RowsAffected() == 0 {
		var same bool
		if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM goods_refund_decisions WHERE return_id=$1 AND fingerprint=$2)", in.Return, fp).Scan(&same); e != nil {
			return out, e
		}
		if !same {
			return out, core.Fail(409, "RETURN_DECISION_IMMUTABLE")
		}
	} else if e = s.Audit(ctx, tx, "goods.return_decided", in.Return.String(), in); e != nil {
		return out, e
	}
	if e = tx.Commit(ctx); e != nil {
		return out, e
	}
	return s.GoodsReturnStatus(ctx, in.Return)
}
