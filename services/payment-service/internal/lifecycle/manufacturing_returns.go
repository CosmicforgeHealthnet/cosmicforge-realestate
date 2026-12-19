package lifecycle

import (
	"context"
	"encoding/hex"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type ManufacturingReturnDecision struct {
	Quote      ids.ID `json:"return_id"`
	Order      ids.ID `json:"order_id"`
	Allocation ids.ID `json:"allocation_id"`
	Agreement  string `json:"agreement_digest"`
	Case       ids.ID `json:"admin_case_id"`
	Digest     string `json:"digest"`
	Amount     int64  `json:"amount_minor"`
	Reviewer   ids.ID `json:"reviewer_id"`
	Supervisor ids.ID `json:"supervisor_id"`
	Decision   string `json:"decision"`
}

const factoryReturnPrefix = "manufacturing-return:"

func (d ManufacturingReturnDecision) authority() string {
	return factoryReturnPrefix + d.Quote.String() + ":" + d.Digest
}

// The signed decision fixes the upper bound. Only the existing Payment
// remedy, case, evidence and refund paths may move any portion of it.
func (s *Service) DecideManufacturingReturn(ctx context.Context, d ManufacturingReturnDecision) (ManufacturingReturnDecision, error) {
	var out ManufacturingReturnDecision
	if err := core.Require(ctx, platform.AdminService); err != nil {
		return out, err
	}
	hash, err := hex.DecodeString(d.Digest)
	if err != nil || len(hash) != 32 || d.Amount <= 0 || d.Order.ValidateV7() != nil || d.Quote.ValidateV7() != nil || d.Allocation.ValidateV7() != nil || d.Case.ValidateV7() != nil || d.Reviewer.ValidateV7() != nil || d.Supervisor.ValidateV7() != nil || d.Supervisor == d.Reviewer || !has([]string{"APPROVED", "DECLINED"}, d.Decision) {
		return out, fail("INDEPENDENT_RETURN_DECISION_REQUIRED")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	fp := core.Fingerprint(d)
	// Lock the original charge before checking which allocation is current.
	var intent ids.ID
	err = tx.QueryRow(ctx, `SELECT i.intent_id FROM payment_intents i
 JOIN locked_quotes q ON q.quote_id=i.locked_quote_id
 JOIN financial_policies p ON p.policy_id=q.policy_id
 JOIN allocation_snapshots a ON a.intent_id=i.intent_id AND a.allocation_id=$2
 WHERE q.quote_id=$1 AND q.source_service=$3 AND q.source_domain='marketplace'
 AND p.policy_key='VENDOR_MANUFACTURING' AND p.product='MANUFACTURING' AND p.contract_type='MADE_TO_ORDER'
 AND q.snapshot->>'agreement_ref'=$4 AND q.snapshot->>'business_ref'='manufacturing:'||$4
 AND q.snapshot->>'agreement_version'=$5 AND q.snapshot->>'payer_type'='CUSTOMER'
 AND q.snapshot->>'currency'='NGN' AND q.snapshot->>'schedule'='ONE_TIME'
 AND i.amount_minor=$6 AND i.state='VERIFIED_SUCCESS'
 AND EXISTS(SELECT FROM transaction_funding f WHERE f.intent_id=i.intent_id)
 AND EXISTS(SELECT FROM allocation_lines l WHERE l.allocation_id=a.allocation_id AND l.authority_id=q.quote_id)
 FOR UPDATE OF i`, d.Quote, d.Allocation, string(platform.MarketplaceService), d.Order.String(), d.Agreement, d.Amount).Scan(&intent)
	if err == pgx.ErrNoRows {
		return out, fail("MANUFACTURING_RETURN_MISMATCH")
	}
	if err != nil {
		return out, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO manufacturing_return_decisions(quote_id,allocation_id,admin_case,decision,authority_ref,amount_minor,fingerprint,snapshot)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8
 WHERE NOT EXISTS(SELECT FROM allocation_snapshots a WHERE a.intent_id=$9 AND a.version>(SELECT version FROM allocation_snapshots WHERE allocation_id=$2))
 AND NOT EXISTS(SELECT FROM financial_reversals WHERE intent_id=$9)
 ON CONFLICT DO NOTHING`, d.Quote, d.Allocation, d.Case, d.Decision, d.authority(), d.Amount, fp, raw(d), intent)
	if err != nil {
		return out, err
	}
	if tag.RowsAffected() == 0 {
		var same bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM manufacturing_return_decisions WHERE quote_id=$1 AND fingerprint=$2)`, d.Quote, fp).Scan(&same)
		if err != nil {
			return out, err
		}
		if !same {
			return out, core.Fail(409, "RETURN_DECISION_IMMUTABLE")
		}
	} else if err = s.Audit(ctx, tx, "manufacturing.return_decided", d.Quote.String(), d); err != nil {
		return out, err
	}
	return d, tx.Commit(ctx)
}

func validateManufacturingRefund(ctx context.Context, tx pgx.Tx, a Allocation, c FinancialCase, in RefundRequest, opening bool) error {
	authorized := strings.HasPrefix(c.AuthorityRef, factoryReturnPrefix) || strings.HasPrefix(in.AuthorityRef, factoryReturnPrefix)
	if !authorized {
		if c.Kind != "REFUND_REVIEW" {
			return nil
		}
		var custom bool
		if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM financial_policies WHERE policy_id=$1 AND policy_key='VENDOR_MANUFACTURING')", a.PolicyID).Scan(&custom); e != nil {
			return e
		}
		if custom {
			return fail("RETURN_AUTHORITY_REQUIRED")
		}
		return nil
	}
	if e := core.Require(ctx, platform.AdminService); e != nil {
		return e
	}
	if c.Kind != "REFUND_REVIEW" || c.AuthorityRef != in.AuthorityRef {
		return fail("RETURN_AUTHORITY_REQUIRED")
	}
	if opening {
		if e := lock(ctx, tx, "factory-review:"+in.AuthorityRef); e != nil {
			return e
		}
	}
	var valid bool
	// Review is per allocation. Each line is also capped by its own remaining
	// balance in the case and refund transactions.
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM manufacturing_return_decisions d
 JOIN allocation_lines l ON l.allocation_id=d.allocation_id
 WHERE l.line_id=$1 AND d.quote_id=$2 AND d.authority_ref=$3 AND d.decision='APPROVED'
 AND NOT EXISTS(SELECT FROM financial_reversals WHERE intent_id=$6)
 AND NOT EXISTS(SELECT FROM allocation_snapshots newer JOIN allocation_snapshots orig ON orig.allocation_id=d.allocation_id WHERE newer.intent_id=$6 AND newer.version>orig.version)
 AND $4::bigint+CASE WHEN $5::boolean THEN (SELECT coalesce(sum(contested_minor),0) FROM financial_cases WHERE snapshot->>'authority_ref'=$3)
 ELSE (SELECT coalesce(sum(amount_minor),0) FROM refund_attempts WHERE intent_id=$6 AND state NOT IN ('CONFIRMED_FAILED','CANCELLED') AND snapshot->>'authority_ref'=$3) END <=d.amount_minor)`, in.LineID, a.QuoteID, in.AuthorityRef, in.AmountMinor, opening, a.IntentID).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return fail("MANUFACTURING_RETURN_NOT_APPROVED")
	}
	return nil
}
