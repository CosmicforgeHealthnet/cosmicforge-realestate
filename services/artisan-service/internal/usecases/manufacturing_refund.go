package usecases

import (
	"context"
	"errors"
	"net/url"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A full Payment refund is a financial fact. Closing a cancellation also
// requires the signed, source-bound decision for this order and allocation.
func (s *svc) factoryRefundApproved(ctx context.Context, a factoryAdvance) bool {
	if a.RefundCase == nil || a.Allocation == nil {
		return false
	}
	var approved bool
	match := []any{a.Payment, a.RefundCase, a.Allocation, a.Amount, a.Order, a.Version}
	e := s.rt.Pool.QueryRow(ctx, `SELECT d.outcome='APPROVED' FROM vendor_factory_refund_decisions d
 JOIN vendor_manufacturing_history h ON h.order_id=$5 AND h.version=$6 AND h.state='REFUND_PENDING'
 WHERE d.payment_id=$1 AND d.case_id=$2 AND d.allocation_id=$3 AND d.amount_minor=$4 AND d.cancellation_digest=h.digest`, match...).Scan(&approved)
	if e == nil {
		return approved
	}
	if !errors.Is(e, pgx.ErrNoRows) || s.admin == nil {
		return false
	}
	var result struct {
		Data struct {
			Case                           ids.ID `json:"id"`
			Source                         string `json:"source_service"`
			Ref                            string `json:"source_reference"`
			Kind, State, Outcome, Currency string
			Amount                         int64  `json:"amount_minor"`
			Proposed                       ids.ID `json:"proposed_by"`
			Decided                        ids.ID `json:"decided_by"`
			Attributes                     struct {
				Digest     string `json:"digest"`
				Agreement  string `json:"agreement_digest"`
				Order      ids.ID `json:"order_id"`
				Quote      ids.ID `json:"quote_id"`
				Allocation ids.ID `json:"allocation_id"`
			} `json:"attributes"`
		}
	}
	ref := "manufacturing-refund:" + a.Payment.String()
	if e := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {"FINANCIAL_REMEDY"}, "reference": {ref}}}, &result); e != nil {
		return false
	}
	d := result.Data
	if d.Case != *a.RefundCase || d.Source != string(platform.ArtisanService) || d.Ref != ref || d.Kind != "FINANCIAL_REMEDY" || d.State != "DECIDED" ||
		d.Amount != a.Amount || d.Currency != "NGN" || d.Attributes.Order != a.Order || d.Attributes.Quote != a.Payment || d.Attributes.Allocation != *a.Allocation ||
		d.Attributes.Agreement != a.Agreement || len(d.Attributes.Digest) != 64 || d.Proposed.ValidateV7() != nil || d.Decided.ValidateV7() != nil || d.Proposed == d.Decided || d.Outcome != "APPROVED" && d.Outcome != "DECLINED" {
		return false
	}
	tag, e := s.rt.Pool.Exec(ctx, `INSERT INTO vendor_factory_refund_decisions(payment_id,case_id,allocation_id,amount_minor,cancellation_digest,proposed_by,decided_by,outcome)
 SELECT a.payment_id,a.refund_case,a.allocation_ref,a.amount_minor,h.digest,$8,$9,$10
 FROM vendor_factory_advances a JOIN vendor_custom_orders o ON o.id=a.order_id
 JOIN vendor_manufacturing_history h ON h.order_id=o.id AND h.version=o.version
 WHERE a.payment_id=$1 AND a.refund_case=$2 AND a.allocation_ref=$3 AND a.amount_minor=$4
 AND o.id=$5 AND o.version=$6 AND o.state='REFUND_PENDING' AND h.state=o.state AND h.digest=$7
 AND a.retired_at IS NULL ON CONFLICT DO NOTHING`, append(match, d.Attributes.Digest, d.Proposed, d.Decided, d.Outcome)...)
	return e == nil && tag.RowsAffected() == 1 && d.Outcome == "APPROVED"
}
