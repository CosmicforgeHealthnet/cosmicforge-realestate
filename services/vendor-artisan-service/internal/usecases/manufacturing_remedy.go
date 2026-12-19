package usecases

import (
	"context"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func renewFactoryBalance(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	tag, e := tx.Exec(ctx, `WITH retired AS (
 UPDATE vendor_factory_advances SET retired_at=now(),next_check=NULL WHERE order_id=$1 AND phase='BALANCE' AND retired_at IS NULL AND allocation_ref IS NULL RETURNING payment_id)
 UPDATE vendor_custom_orders o SET balance_id=$2 FROM retired WHERE o.id=$1 AND o.balance_id=retired.payment_id`, id, ids.New())
	if e == nil && tag.RowsAffected() != 1 {
		return factoryConflict()
	}
	return e
}

func (a factoryAdvance) reviewRef() string {
	if a.ReturnDigest != "" {
		return "manufacturing-return:" + a.Payment.String()
	}
	return "manufacturing-refund:" + a.Payment.String()
}

func (s *svc) requestFactoryRemedy(ctx context.Context, a factoryAdvance) error {
	if s.admin == nil {
		return apperrors.Unavailable("Admin review unavailable.")
	}
	ref := a.reviewRef()
	// Share only the immutable references and upper bound. Customer measurements,
	// designs, production records and the customer's private reason stay here.
	var digest string
	if e := s.rt.Pool.QueryRow(ctx, "SELECT digest FROM vendor_manufacturing_history WHERE order_id=$1 AND version=$2 AND state='REFUND_PENDING'", a.Order, a.Version).Scan(&digest); e != nil {
		return e
	}
	body := map[string]any{"kind": "FINANCIAL_REMEDY", "source_reference": ref, "title": "Review cancelled production order", "summary": "Verify the accepted quote, advance and cancellation before approving a refund through Payment.", "currency": "NGN", "amount_minor": a.Amount, "attributes": map[string]any{"order_id": a.Order, "quote_id": a.Payment, "allocation_id": a.Allocation, "agreement_digest": a.Agreement, "digest": digest}}
	if a.ReturnDigest != "" {
		if digest != a.ReturnDigest {
			return factoryConflict()
		}
		body["title"] = "Review returned custom order installment"
		body["summary"] = "Check the buyer filing, factory receipt and original installment before considering a refund through Payment."
	}
	caseID, e := s.requestFinancialReview(ctx, ref, body, a.Amount, digest, a.Allocation)
	if e != nil {
		return e
	}
	_, e = s.rt.Pool.Exec(ctx, "UPDATE vendor_factory_advances SET refund_case=$2 WHERE payment_id=$1 AND refund_case IS NULL", a.Payment, caseID)
	return e
}

func (s *svc) requestFinancialReview(ctx context.Context, ref string, body map[string]any, amount int64, digest string, allocation *ids.ID) (ids.ID, error) {
	if s.admin == nil {
		return ids.ID{}, apperrors.Unavailable("Admin review unavailable.")
	}
	type review struct {
		ID         ids.ID `json:"id"`
		Ref        string `json:"source_reference"`
		Amount     int64  `json:"amount_minor"`
		Currency   string `json:"currency"`
		Kind       string `json:"kind"`
		Attributes struct {
			Digest     string `json:"digest"`
			Allocation ids.ID `json:"allocation_id"`
		} `json:"attributes"`
	}
	d, e := postFinancial[review](ctx, s.admin, "cases", ref, body)
	if e != nil {
		return ids.ID{}, e
	}
	if d.ID.ValidateV7() != nil || d.Ref != ref || d.Kind != "FINANCIAL_REMEDY" || d.Amount != amount || d.Currency != "NGN" || d.Attributes.Digest != digest || allocation == nil || d.Attributes.Allocation != *allocation {
		return ids.ID{}, apperrors.Unavailable("Admin review could not be verified.")
	}
	return d.ID, nil
}
