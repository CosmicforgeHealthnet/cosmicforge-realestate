package usecases

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A single-subject durable lets the broker enforce each approved filter.
// A multi-subject create command would also allow an unfiltered finance feed.
var paymentSignals = map[string]string{
	"finance.payment.collected.v1":          "artisan-service-payment-collected",
	"finance.allocation_created.v1":         "artisan-service-allocation-created",
	"finance.wallet_spent.v1":               "artisan-service-wallet-spent",
	"finance.allocation_released.v1":        "artisan-service-allocation-released",
	"finance.case_opened.v1":                "artisan-service-case-opened",
	"finance.case_decided.v1":               "artisan-service-case-decided",
	"finance.refund_reserved.v1":            "artisan-service-refund-reserved",
	"finance.refund_state_changed.v1":       "artisan-service-refund-state-changed",
	"finance.payout_initiated.v1":           "artisan-service-payout-initiated",
	"finance.payout_confirmed.v1":           "artisan-service-payout-confirmed",
	"finance.payout_failed.v1":              "artisan-service-payout-failed",
	"finance.payout_resolution_required.v1": "artisan-service-payout-resolution-required",
	"finance.financial_reversed.v1":         "artisan-service-financial-reversed",
}

func PaymentConsumer(eventType string) string { return paymentSignals[eventType] }

type paymentSignal struct {
	Intent     ids.ID `json:"intent_id"`
	Quote      ids.ID `json:"quote_id"`
	Allocation ids.ID `json:"allocation_id"`
	Line       ids.ID `json:"line_id"`
	Refund     ids.ID `json:"refund_id"`
	Payout     ids.ID `json:"payout_id"`
	Case       ids.ID `json:"case_id"`
	Wallet     ids.ID `json:"wallet_id"`
	Reversal   ids.ID `json:"reversal_id"`
}

// PaymentHandler runs in the processed_events transaction. Events may
// expedite a read, never declare money paid or change an allocation.
func PaymentHandler(ctx context.Context, tx pgx.Tx, ev events.Envelope) error {
	var r paymentSignal
	bad := func() error { return events.Permanent(errors.New("invalid Payment outcome reference")) }
	if ev.Producer != string(platform.PaymentService) || ev.EventID.ValidateV7() != nil || json.Unmarshal(ev.Payload, &r) != nil {
		return bad()
	}
	var kind, lookup string
	var id, related ids.ID
	switch ev.EventType {
	case "finance.payment.collected.v1":
		kind, id = "payment_intent", r.Intent
	case "finance.allocation_created.v1", "finance.wallet_spent.v1":
		kind, id = "allocation", r.Allocation
		if r.Quote.ValidateV7() != nil || r.Intent.ValidateV7() != nil {
			return bad()
		}
	case "finance.allocation_released.v1":
		kind, id = "allocation_line", r.Line
	case "finance.case_opened.v1":
		kind, id = "financial_case", r.Case
		if r.Line.ValidateV7() != nil || r.Intent.ValidateV7() != nil {
			return bad()
		}
	case "finance.case_decided.v1":
		kind, id, lookup, related = "financial_case", r.Case, "financial_case", r.Case
	case "finance.refund_reserved.v1", "finance.refund_state_changed.v1":
		kind, id = "refund", r.Refund
		if r.Intent.ValidateV7() != nil || r.Line.ValidateV7() != nil {
			return bad()
		}
	case "finance.payout_initiated.v1", "finance.payout_confirmed.v1", "finance.payout_failed.v1", "finance.payout_resolution_required.v1":
		kind, id = "payout", r.Payout
		if r.Line.ValidateV7() != nil || r.Wallet.ValidateV7() != nil {
			return bad()
		}
	case "finance.financial_reversed.v1":
		kind, id = "reversal", r.Reversal
		switch {
		case !r.Intent.IsZero() && r.Payout.IsZero() && r.Refund.IsZero():
			if r.Intent.ValidateV7() != nil {
				return bad()
			}
		case !r.Payout.IsZero() && r.Refund.IsZero() && r.Intent.IsZero():
			lookup, related = "payout", r.Payout
		case !r.Refund.IsZero() && r.Payout.IsZero() && r.Intent.IsZero():
			lookup, related = "refund", r.Refund
		default:
			return bad()
		}
	default:
		return bad()
	}
	if ev.AggregateType != kind || ev.AggregateID != id || id.ValidateV7() != nil || lookup != "" && related.ValidateV7() != nil {
		return bad()
	}

	// Only a locally known quote and intent, a prior signed allocation line,
	// or a previously bound remedy reference can identify the workspace.
	bind := "r.intent_ref=$1"
	args := []any{r.Intent}
	switch {
	case lookup != "":
		bind = "EXISTS(SELECT FROM provider_payment_correlations c WHERE c.authority_id=r.authority_id AND c.kind=$1 AND c.aggregate_id=$2)"
		args = []any{lookup, related}
	case kind == "allocation":
		bind = "r.quote_ref=$1 AND (r.intent_ref IS NULL OR r.intent_ref=$2)"
		args = []any{r.Quote, r.Intent}
	case kind == "allocation_line" || kind == "payout":
		bind = "old.snapshot->'lines' @> jsonb_build_array(jsonb_build_object('line_id',$1::uuid))"
		args = []any{r.Line}
		if kind == "payout" {
			bind += " AND r.wallet_ref=$2"
			args = append(args, r.Wallet)
		}
	case kind == "refund" || kind == "financial_case":
		bind += " AND (old.snapshot IS NULL OR old.snapshot->'lines' @> jsonb_build_array(jsonb_build_object('line_id',$2::uuid)))"
		args = append(args, r.Line)
	}
	rows, e := tx.Query(ctx, `INSERT INTO provider_earning_outcomes AS p(authority_id,generation)
 SELECT r.authority_id,1 FROM provider_earning_references r
 LEFT JOIN provider_earning_outcomes old USING(authority_id)
 WHERE `+bind+` ORDER BY r.authority_id
 ON CONFLICT(authority_id) DO UPDATE SET next_check=now(),generation=p.generation+1 RETURNING authority_id`, args...)
	if e != nil {
		return e
	}
	affected, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if e != nil {
		return e
	}
	if lookup == "" && (kind == "payout" || kind == "refund" || kind == "financial_case") {
		for _, a := range affected {
			if _, e = tx.Exec(ctx, "INSERT INTO provider_payment_correlations(kind,aggregate_id,authority_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", kind, id, a); e != nil {
				return e
			}
		}
	}
	return nil
}
