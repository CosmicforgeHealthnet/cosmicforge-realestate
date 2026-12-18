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

type RentalReturnReview struct {
	Return ids.ID `json:"return_id"`
	Rental ids.ID `json:"rental_id"`
	Quote  ids.ID `json:"quote_id"`
	Amount int64  `json:"amount_minor"`
	Digest string `json:"digest"`
	Terms  string `json:"terms_digest"`
}
type RentalReturnStatus struct {
	RentalReturnReview
	Case     *ids.ID `json:"admin_case_id,omitempty"`
	Decision string  `json:"decision,omitempty"`
}

func (in RentalReturnReview) authority() string {
	return "rental-deposit:" + in.Return.String() + ":" + in.Digest
}

// The signed request references the original quote. Only Payment can
// choose the actual protected deposit line, never rent, tax or fees.
func (s *Service) ReviewRentalReturn(ctx context.Context, in RentalReturnReview) (RentalReturnStatus, error) {
	var out RentalReturnStatus
	if e := core.Require(ctx, platform.ArtisanService); e != nil {
		return out, e
	}
	if digest, e := hex.DecodeString(in.Digest); e != nil || len(digest) != 32 || in.Return.ValidateV7() != nil || in.Rental.ValidateV7() != nil || in.Quote.ValidateV7() != nil || in.Amount < 1 || in.Terms == "" {
		return out, fail("INVALID_RETURN_AUTHORIZATION")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	if e = lock(ctx, tx, "rental-deposit:"+in.Quote.String()); e != nil {
		return out, e
	}
	var fp string
	e = tx.QueryRow(ctx, "SELECT fingerprint FROM rental_return_reviews WHERE return_id=$1", in.Return).Scan(&fp)
	if e == nil {
		if fp != core.Fingerprint(in) {
			return out, core.Fail(409, "RETURN_IMMUTABLE")
		}
		if e = tx.Commit(ctx); e != nil {
			return out, e
		}
		return s.RentalReturnStatus(ctx, in.Return)
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return out, e
	}
	var allocation, line ids.ID
	e = tx.QueryRow(ctx, `SELECT a.allocation_id,l.line_id FROM locked_quotes q
 JOIN financial_policies p ON p.policy_id=q.policy_id AND p.policy_key='VENDOR_RENTAL'
 JOIN payment_intents i ON i.locked_quote_id=q.quote_id AND i.state='VERIFIED_SUCCESS'
 JOIN allocation_snapshots a ON a.intent_id=i.intent_id
 JOIN allocation_lines l ON l.allocation_id=a.allocation_id AND l.snapshot->>'kind'='DEPOSIT'
 WHERE q.quote_id=$1 AND q.business_ref=$2 AND q.source_service=$3 AND q.source_domain='marketplace'
 AND q.snapshot->>'quote_version'=$4 AND l.amount_minor>=$5 AND l.state='PROTECTED'
 AND l.reserved_minor=0 AND l.released_minor=0 AND l.paid_minor=0
 AND EXISTS(SELECT FROM transaction_funding f WHERE f.intent_id=i.intent_id)
 AND NOT EXISTS(SELECT FROM allocation_snapshots n WHERE n.intent_id=i.intent_id AND n.version>a.version)
 AND NOT EXISTS(SELECT FROM financial_reversals v WHERE v.intent_id=i.intent_id)
 AND NOT EXISTS(SELECT FROM refund_attempts r WHERE r.line_id=l.line_id AND r.state NOT IN ('CONFIRMED_FAILED','CANCELLED'))
 AND NOT EXISTS(SELECT FROM financial_cases f WHERE f.line_id=l.line_id AND f.state<>'CLOSED')
 FOR UPDATE OF l`, in.Quote, "rental:"+in.Rental.String(), string(platform.MarketplaceService), in.Terms, in.Amount).Scan(&allocation, &line)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, fail("RENTAL_DEPOSIT_MISMATCH")
	}
	if e != nil {
		return out, e
	}
	tag, e := tx.Exec(ctx, `INSERT INTO rental_return_reviews(return_id,quote_id,allocation_id,line_id,fingerprint,snapshot)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, in.Return, in.Quote, allocation, line, core.Fingerprint(in), raw(in))
	if e != nil {
		return out, e
	}
	if tag.RowsAffected() != 1 {
		return out, core.Fail(409, "RETURN_IMMUTABLE")
	}
	if e = s.Audit(ctx, tx, "rental.return_requested", in.Return.String(), in); e != nil {
		return out, e
	}
	if e = tx.Commit(ctx); e != nil {
		return out, e
	}
	return s.RentalReturnStatus(ctx, in.Return)
}

func (s *Service) RentalReturnStatus(ctx context.Context, id ids.ID) (RentalReturnStatus, error) {
	var out RentalReturnStatus
	if e := core.Require(ctx, platform.ArtisanService); e != nil && core.Require(ctx, platform.AdminService) != nil {
		return out, e
	}
	e := s.DB.QueryRow(ctx, "SELECT snapshot,admin_case,coalesce(decision,'') FROM rental_return_reviews WHERE return_id=$1", id).Scan(&out.RentalReturnReview, &out.Case, &out.Decision)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, core.Fail(404, "RETURN_REVIEW_NOT_FOUND")
	}
	return out, e
}

func (s *Service) DecideRentalReturn(ctx context.Context, in GoodsReturnDecision) (RentalReturnStatus, error) {
	var out RentalReturnStatus
	if e := core.Require(ctx, platform.AdminService); e != nil {
		return out, e
	}
	if in.Case.ValidateV7() != nil || in.Reviewer.ValidateV7() != nil || in.Supervisor.ValidateV7() != nil || in.Reviewer == in.Supervisor || !has([]string{"APPROVED", "DECLINED"}, in.Decision) {
		return out, fail("INDEPENDENT_RETURN_DECISION_REQUIRED")
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	var review RentalReturnReview
	var fp string
	e = tx.QueryRow(ctx, "SELECT snapshot,coalesce(decision_fingerprint,'') FROM rental_return_reviews WHERE return_id=$1 FOR UPDATE", in.Return).Scan(&review, &fp)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, core.Fail(404, "RETURN_REVIEW_NOT_FOUND")
	}
	if e != nil {
		return out, e
	}
	if in.Digest != review.Digest || in.Amount != review.Amount || fp != "" && fp != core.Fingerprint(in) {
		return out, core.Fail(409, "RETURN_DECISION_IMMUTABLE")
	}
	if fp == "" {
		if _, e = tx.Exec(ctx, `UPDATE rental_return_reviews SET decision=$2,admin_case=$3,decision_fingerprint=$4,decision_snapshot=$5,decided_at=now() WHERE return_id=$1`, in.Return, in.Decision, in.Case, core.Fingerprint(in), raw(in)); e != nil {
			return out, e
		}
		if e = s.Audit(ctx, tx, "rental.return_decided", in.Return.String(), in); e != nil {
			return out, e
		}
	}
	if e = tx.Commit(ctx); e != nil {
		return out, e
	}
	return s.RentalReturnStatus(ctx, in.Return)
}

// Once referred, the signed two-person review is mandatory for this
// deposit. Existing case evidence, approvals and rail controls still apply.
func validateRentalReturnRefund(ctx context.Context, tx pgx.Tx, a Allocation, c FinancialCase, in RefundRequest, opening bool) error {
	prefix := strings.HasPrefix(in.AuthorityRef, "rental-deposit:") || strings.HasPrefix(c.AuthorityRef, "rental-deposit:")
	deposit := false
	for _, l := range a.Lines {
		if l.ID == in.LineID && l.Kind == "DEPOSIT" {
			deposit = true
		}
	}
	if !deposit {
		if prefix {
			return fail("RETURN_COMPONENT_MISMATCH")
		}
		return nil
	}
	if e := lock(ctx, tx, "rental-deposit:"+a.QuoteID.String()); e != nil {
		return e
	}
	var req RentalReturnReview
	var approved bool
	var line, allocation ids.ID
	e := tx.QueryRow(ctx, `SELECT snapshot,coalesce(decision='APPROVED',false),line_id,allocation_id FROM rental_return_reviews
 WHERE quote_id=$1 ORDER BY decision IS DISTINCT FROM 'DECLINED' DESC,created_at DESC LIMIT 1`, a.QuoteID).Scan(&req, &approved, &line, &allocation)
	if errors.Is(e, pgx.ErrNoRows) {
		if prefix {
			return fail("RETURN_AUTHORITY_REQUIRED")
		}
		return nil
	}
	if e != nil {
		return e
	}
	if !approved {
		return core.Fail(403, "RETURN_APPROVAL_REQUIRED")
	}
	if line != in.LineID || allocation != a.ID || in.AmountMinor != req.Amount || req.authority() != in.AuthorityRef || c.AuthorityRef != in.AuthorityRef || c.Kind != "REFUND_REVIEW" {
		return fail("RETURN_AUTHORITY_REQUIRED")
	}
	if e = core.Require(ctx, platform.AdminService); e != nil {
		return e
	}
	var used bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM refund_attempts WHERE line_id=$1 AND state NOT IN ('CONFIRMED_FAILED','CANCELLED'))
 OR ($2::boolean AND EXISTS(SELECT FROM financial_cases WHERE snapshot->>'authority_ref'=$3))`, line, opening, in.AuthorityRef).Scan(&used)
	if e != nil {
		return e
	}
	if used {
		return core.Fail(409, "REFUND_CAP_EXCEEDED")
	}
	return nil
}
