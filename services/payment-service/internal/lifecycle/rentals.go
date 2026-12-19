package lifecycle

import (
	"context"
	"errors"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type RentalBacking struct {
	Source     string  `json:"source_domain,omitempty"`
	Consent    string  `json:"payer_consent_ref,omitempty"`
	Agreement  string  `json:"agreement_digest,omitempty"`
	Intent     *ids.ID `json:"intent_id,omitempty"`
	Allocation *ids.ID `json:"allocation_id,omitempty"`
	State      string  `json:"state"`
	Quote      ids.ID  `json:"quote_id"`
	Business   string  `json:"business_ref"`
	Digest     string  `json:"terms_digest"`
	Buyer      ids.ID  `json:"buyer_ref"`
	Currency   string  `json:"currency"`
	Rent       int64   `json:"rent_minor"`
	Deposit    int64   `json:"deposit_minor"`
	Refund     int64   `json:"refunded_deposit_minor"`
	Protected  bool    `json:"protected"`
}

// RentalBacking exposes no wallet, rail, evidence or counterparty details.
// The refundable amount is only the net confirmed refund on the deposit
// line. Refunding rent can never discharge a deposit obligation.
func (s *Service) RentalBacking(ctx context.Context, id ids.ID) (RentalBacking, error) {
	var out RentalBacking
	if e := core.Require(ctx, platform.ArtisanService); e != nil {
		return out, e
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return out, e
	}
	defer tx.Rollback(ctx)
	// Same lock as CreateIntent. Once EXPIRED has been observed, no new
	// charge can start, and no in-flight initialization was overlooked.
	var q Quote
	e = tx.QueryRow(ctx, `SELECT q.snapshot FROM locked_quotes q JOIN financial_policies p ON p.policy_id=q.policy_id AND p.policy_key='VENDOR_RENTAL'
 WHERE q.quote_id=$1 AND ((q.source_service=$2 AND q.source_domain='marketplace' AND q.business_ref LIKE 'rental:%')
 OR (q.source_service=$3 AND q.source_domain='individual-owner' OR q.source_service=$4 AND q.source_domain='business-operations') AND q.business_ref LIKE 'property-rental:%')
 FOR UPDATE OF q`, id, string(platform.MarketplaceService), string(platform.IndividualOwnerService), string(platform.BusinessOperationsService)).Scan(&q)
	if errors.Is(e, pgx.ErrNoRows) {
		return out, core.Fail(404, "RENTAL_BACKING_NOT_FOUND")
	}
	if e != nil {
		return out, e
	}
	prefix, payer := "rental:", "CUSTOMER"
	managed := strings.HasPrefix(q.BusinessRef, "property-rental:")
	if managed {
		prefix = "property-rental:"
		payer = map[string]string{"individual-owner": "OWNER", "business-operations": "BUSINESS"}[q.Domain]
		out.Source, out.Consent, out.Agreement = q.Domain, q.PayerConsentRef, q.AgreementVersion
	}
	rental, e := ids.ParseV7(strings.TrimPrefix(q.BusinessRef, prefix))
	if e != nil || !strings.HasPrefix(q.BusinessRef, prefix) || q.ID != id || payer == "" || q.PayerType != payer || q.Currency != "NGN" || managed && q.AgreementRef != rental.String() {
		return out, fail("RENTAL_QUOTE_MISMATCH")
	}
	out.Quote = id
	out.Business = q.BusinessRef
	out.Digest = q.QuoteVersion
	out.Currency = q.Currency
	for _, c := range q.Components {
		switch c.Kind {
		case "TAX":
			continue
		case "RENTAL":
			if c.Beneficiary == nil || *c.Beneficiary != rental || out.Rent != 0 || c.AmountMinor <= 0 {
				return out, fail("RENTAL_QUOTE_MISMATCH")
			}
			out.Rent = c.AmountMinor
		case "DEPOSIT":
			if out.Deposit != 0 || c.AmountMinor <= 0 || c.FeeMinor != 0 || c.Recurrence != "REFUNDABLE_DEPOSIT" {
				return out, fail("RENTAL_QUOTE_MISMATCH")
			}
			out.Deposit = c.AmountMinor
		default:
			return out, fail("RENTAL_QUOTE_MISMATCH")
		}
	}
	if out.Rent == 0 {
		return out, fail("RENTAL_QUOTE_MISMATCH")
	}
	// Read collection, allocation, outstanding claims and deposit refunds
	// in one snapshot. A reversal must never count as a successful refund.
	e = tx.QueryRow(ctx, `SELECT b.account_id,i.intent_id,a.allocation_id,
 coalesce(i.state,CASE WHEN (q.snapshot->>'expires_at')::timestamptz<=clock_timestamp() THEN 'EXPIRED' ELSE 'UNATTEMPTED' END),
 coalesce(i.state='VERIFIED_SUCCESS' AND EXISTS(SELECT FROM transaction_funding f WHERE f.intent_id=i.intent_id)
 AND NOT EXISTS(SELECT FROM financial_reversals r WHERE r.intent_id=i.intent_id)
 AND NOT EXISTS(SELECT FROM refund_attempts r WHERE r.intent_id=i.intent_id AND r.state NOT IN ('CONFIRMED_FAILED','CANCELLED'))
 AND NOT EXISTS(SELECT FROM financial_cases f JOIN allocation_lines l ON l.line_id=f.line_id WHERE l.allocation_id=a.allocation_id AND f.state<>'CLOSED')
 AND (SELECT bool_and(state='PROTECTED' AND reserved_minor=0 AND released_minor=0 AND paid_minor=0)
 AND coalesce(sum(amount_minor) FILTER(WHERE snapshot->>'kind'='DEPOSIT'),0)=$2
 FROM allocation_lines WHERE allocation_id=a.allocation_id),false),
 (SELECT coalesce(sum(r.amount_minor),0) FROM refund_attempts r JOIN allocation_lines l ON l.line_id=r.line_id
 WHERE r.intent_id=i.intent_id AND l.allocation_id=a.allocation_id AND l.snapshot->>'kind'='DEPOSIT'
 AND r.state='CONFIRMED_REFUNDED' AND NOT EXISTS(SELECT FROM financial_reversals v WHERE v.refund_id=r.refund_id))
 FROM locked_quotes q JOIN wallets w ON w.wallet_id=q.payer_wallet_id JOIN identity_bindings b ON b.identity_id=w.identity_id AND b.domain=w.domain
 LEFT JOIN payment_intents i ON i.locked_quote_id=q.quote_id
 LEFT JOIN allocation_snapshots a ON a.intent_id=i.intent_id
 WHERE q.quote_id=$1 ORDER BY a.version DESC LIMIT 1`, id, out.Deposit).Scan(&out.Buyer, &out.Intent, &out.Allocation, &out.State, &out.Protected, &out.Refund)
	if e != nil {
		return out, e
	}
	if !managed {
		out.Intent, out.Allocation = nil, nil
	} else if q.LegalPartyRef != q.Domain+":"+out.Buyer.String() {
		return RentalBacking{}, fail("RENTAL_QUOTE_MISMATCH")
	}
	return out, tx.Commit(ctx)
}
