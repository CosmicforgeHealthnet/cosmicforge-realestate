package usecases

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type rentalReview struct {
	Return ids.ID `json:"return_id"`
	Rental ids.ID `json:"rental_id"`
	Quote  ids.ID `json:"quote_id"`
	Amount int64  `json:"amount_minor"`
	Digest string `json:"digest"`
	Terms  string `json:"terms_digest"`
}
type rentalDecision struct {
	rentalReview
	Case     *ids.ID `json:"admin_case_id,omitempty"`
	Decision string  `json:"decision,omitempty"`
}

func queueRentalRemedy(ctx context.Context, tx pgx.Tx, b *domainkit.Rental, quote ids.ID, detail string) error {
	if b.State != "DISPUTED" && b.State != "REFUND_DUE" || b.RemedyID != nil && b.RemedyState != "DECLINED" || b.Terms.ContinuationOf != nil {
		return rentalConflict()
	}
	req := rentalReview{Return: ids.New(), Rental: b.ID, Quote: quote, Terms: b.Digest, Amount: b.Terms.Deposit - b.Damage}
	if b.State == "DISPUTED" {
		req.Amount = b.Terms.Deposit
	}
	if req.Amount <= 0 {
		return rentalConflict()
	}
	var facts json.RawMessage
	e := tx.QueryRow(ctx, `SELECT jsonb_build_object('assessment_minor',(agreement->>'damage_minor')::bigint,'finding',detail,'evidence_id',media_id,
 'inspection_version',version,'inspected_at',created_at,'buyer_detail',$2::text,'reviewed_version',$3::bigint,'disputed',$4::boolean)
 FROM vendor_rental_history WHERE rental_id=$1 AND action='inspect' AND media_id IS NOT NULL ORDER BY version DESC LIMIT 1`, b.ID, detail, b.Version, b.State == "DISPUTED").Scan(&facts)
	if e != nil {
		return rentalError(e)
	}
	proof, e := json.Marshal([]any{req, facts})
	if e != nil {
		return e
	}
	req.Digest = security.SHA256Hex(proof)
	_, e = tx.Exec(ctx, "INSERT INTO vendor_rental_remedies(id,rental_id,request,inspection) VALUES($1,$2,$3,$4)", req.Return, b.ID, req, facts)
	if e != nil {
		return e
	}
	b.RemedyID = &req.Return
	b.RemedyState = "QUEUED"
	return nil
}

type rentalReviewWork struct {
	Request    rentalReview
	Inspection json.RawMessage
	Case       *ids.ID
}

// Calls are made outside transactions. Both services must acknowledge the
// identical immutable review before a decision can change the agreement.
func (s *svc) syncRentalRemedies(ctx context.Context) error {
	if s.payment == nil || s.admin == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM vendor_rental_remedies WHERE next_attempt<=now() ORDER BY next_attempt,id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE vendor_rental_remedies d SET next_attempt=now()+interval '60 seconds' FROM due WHERE d.id=due.id RETURNING d.request,d.inspection,d.admin_case`)
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, pgx.RowToStructByPos[rentalReviewWork])
	if e != nil {
		return e
	}
	var problems []error
	for _, work := range batch {
		if err := s.syncRentalRemedy(ctx, work); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

type rentalCaseReceipt struct {
	ID         ids.ID `json:"id"`
	Source     string `json:"source_service"`
	Ref        string `json:"source_reference"`
	Kind       string `json:"kind"`
	Currency   string `json:"currency"`
	Amount     int64  `json:"amount_minor"`
	Attributes struct {
		Digest string `json:"digest"`
	} `json:"attributes"`
}

func (s *svc) syncRentalRemedy(ctx context.Context, work rentalReviewWork) error {
	req := work.Request
	previous, next := "QUEUED", "IN_REVIEW"
	if work.Case == nil {
		d, e := postFinancial[rentalDecision](ctx, s.payment, "rental-return-reviews", "review-"+req.Return.String(), req)
		if e != nil {
			return e
		}
		if d.rentalReview != req {
			return rentalConflict()
		}
		ref := "rental-deposit:" + req.Return.String()
		attrs := map[string]any{"digest": req.Digest, "return_id": req.Return, "rental_id": req.Rental, "quote_id": req.Quote, "terms_digest": req.Terms, "inspection": work.Inspection}
		body := map[string]any{"kind": "FINANCIAL_REMEDY", "source_reference": ref, "title": "Review rental deposit", "summary": "Verify the original rental, return inspection and buyer response before authorizing a deposit refund.", "currency": "NGN", "amount_minor": req.Amount, "attributes": attrs}
		receipt, e := postFinancial[rentalCaseReceipt](ctx, s.admin, "cases", ref, body)
		if e != nil {
			return e
		}
		if receipt.ID.ValidateV7() != nil || receipt.Source != string(platform.ArtisanService) || receipt.Ref != ref || receipt.Kind != "FINANCIAL_REMEDY" || receipt.Currency != "NGN" || receipt.Amount != req.Amount || receipt.Attributes.Digest != req.Digest {
			return rentalConflict()
		}
		work.Case = &receipt.ID
	} else {
		var out struct{ Data rentalDecision }
		if e := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/rental-return-reviews/" + req.Return.String()}, &out); e != nil {
			return e
		}
		d := out.Data
		if d.rentalReview != req {
			return rentalConflict()
		}
		if d.Case == nil && d.Decision == "" {
			return nil
		}
		if d.Case == nil || *d.Case != *work.Case || d.Decision != "APPROVED" && d.Decision != "DECLINED" {
			return rentalConflict()
		}
		previous, next = "IN_REVIEW", d.Decision
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var b domainkit.Rental
		e := tx.QueryRow(ctx, "SELECT agreement FROM vendor_rentals WHERE id=$1 FOR UPDATE", req.Rental).Scan(&b)
		if e != nil {
			return e
		}
		if b.RemedyID == nil || *b.RemedyID != req.Return || b.RemedyState != previous {
			return nil
		}
		if b.Digest != req.Terms {
			return rentalConflict()
		}
		tag, e := tx.Exec(ctx, `UPDATE vendor_rental_remedies SET admin_case=$2,state=$3,next_attempt=CASE WHEN $3='IN_REVIEW' THEN now() END WHERE id=$1 AND state=$4 AND (admin_case IS NULL OR admin_case=$2)`, req.Return, *work.Case, next, previous)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return rentalConflict()
		}
		b.RemedyState = next
		if next == "APPROVED" && b.State == "DISPUTED" {
			if req.Amount != b.Terms.Deposit {
				return rentalConflict()
			}
			b.State = "REFUND_DUE"
			b.Damage = 0
			b.DamageDetail = ""
		}
		b.Version++
		if _, e = tx.Exec(ctx, "UPDATE vendor_rentals SET state=$2,version=$3,agreement=$4,next_payment_check=now() WHERE id=$1", b.ID, b.State, b.Version, b); e != nil {
			return e
		}
		_, e = s.rentalEvent(ctx, tx, b, "remedy_"+next, "SYSTEM", "", nil)
		return e
	})
}

// A matching refund alone cannot resolve an outstanding or rejected referral.
func canCloseRental(b domainkit.Rental, backing domainkit.RentalBacking) bool {
	return b.State == "REFUND_DUE" && (b.RemedyID == nil || b.RemedyState == "APPROVED") &&
		backing.State == "VERIFIED_SUCCESS" && backing.Refund == b.Terms.Deposit-b.Damage
}
