package lifecycle

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type PeriodApproval = domainkit.PeriodApproval
type PeriodCancel = domainkit.PeriodCancel
type PeriodReceipt = domainkit.PeriodReceipt

func periodActor(ctx context.Context) (ids.ID, error) {
	p, e := core.Caller(ctx)
	if e != nil || p.Service != platform.MarketplaceService || p.Delegation.ActorDomain != platform.DomainMarketplace || p.Delegation.ActorID.ValidateV7() != nil {
		return ids.Nil, core.Fail(403, "MARKETPLACE_BUYER_REQUIRED")
	}
	return p.Delegation.ActorID, nil
}
func periodReceipt(in PeriodApproval, state string, allocation *ids.ID) PeriodReceipt {
	return PeriodReceipt{Payment: in.Payment, Booking: in.Booking, Terms: in.Terms, Pool: in.Pool, Amount: in.Amount, Currency: in.Currency, Due: in.Due, Expires: in.Expires, State: state, Allocation: allocation}
}

func (s *Service) ApprovePeriod(ctx context.Context, in PeriodApproval) (PeriodReceipt, error) {
	var empty PeriodReceipt
	buyer, e := periodActor(ctx)
	if e != nil {
		return empty, e
	}
	if !in.Authorize || in.Payment.ValidateV7() != nil || in.Booking.ValidateV7() != nil || !in.Pool.IsZero() && in.Pool.ValidateV7() != nil || in.Wallet.ValidateV7() != nil || in.Currency != "NGN" || len(in.Terms) != 64 || in.Amount <= 0 || !in.Expires.After(in.Due) {
		return empty, fail("EXACT_PERIOD_APPROVAL_REQUIRED")
	}
	in.Due = in.Due.UTC().Truncate(time.Microsecond)
	in.Expires = in.Expires.UTC().Truncate(time.Microsecond)
	if _, e = s.customer(ctx, in.Wallet); e != nil {
		return empty, e
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return empty, e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SELECT quote_id FROM locked_quotes WHERE quote_id=$1 FOR UPDATE", in.Payment); e != nil {
		return empty, e
	}
	var state, fp string
	var allocation *ids.ID
	var pool ids.ID
	e = tx.QueryRow(ctx, "SELECT state,fingerprint,allocation_id,pool_id FROM period_wallet_approvals WHERE quote_id=$1 AND buyer_id=$2", in.Payment, buyer).Scan(&state, &fp, &allocation, &pool)
	if e == nil {
		if in.Pool.IsZero() {
			in.Pool = pool
		}
		if fp != core.Fingerprint(in) {
			return empty, core.Fail(409, "PERIOD_APPROVAL_IMMUTABLE")
		}
		return periodReceipt(in, state, allocation), nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return empty, e
	}
	if !in.Due.After(time.Now()) || !in.Expires.After(in.Due) {
		return empty, fail("UPCOMING_PERIOD_TIME_REQUIRED")
	}
	if in.Pool.IsZero() {
		if in.Pool, e = fundedPool(ctx, tx, in.Wallet); e != nil {
			return empty, e
		}
	}
	if _, _, e = s.periodSpend(ctx, tx, buyer, in); e != nil {
		return empty, e
	}
	tag, e := tx.Exec(ctx, `INSERT INTO period_wallet_approvals(quote_id,buyer_id,booking_id,wallet_id,pool_id,snapshot,fingerprint,due_at,expires_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`, in.Payment, buyer, in.Booking, in.Wallet, in.Pool, raw(in), core.Fingerprint(in), in.Due, in.Expires)
	if e != nil {
		return empty, e
	}
	if tag.RowsAffected() != 1 {
		return empty, core.Fail(409, "PERIOD_ALREADY_AUTHORIZED")
	}
	if e = s.Audit(ctx, tx, "customer.period_scheduled", in.Payment.String(), map[string]any{"booking_id": in.Booking, "due_at": in.Due, "amount_minor": in.Amount}); e != nil {
		return empty, e
	}
	return periodReceipt(in, "SCHEDULED", nil), tx.Commit(ctx)
}

// fundedPool is the open pool that holds most of the wallet's money. Customers
// do not know pools; a wallet without money gets one that it may be funded in.
func fundedPool(ctx context.Context, tx pgx.Tx, wallet ids.ID) (ids.ID, error) {
	var pool ids.ID
	e := tx.QueryRow(ctx, `SELECT p.pool_id FROM wallets w JOIN custody_pools p ON p.legal_entity=w.legal_entity AND p.currency=w.currency AND NOT p.restricted
 LEFT JOIN account_balances b ON b.wallet_id=w.wallet_id AND b.pool_id=p.pool_id AND b.kind='AVAILABLE'
 WHERE w.wallet_id=$1 GROUP BY p.pool_id ORDER BY COALESCE(sum(b.balance_minor),0) DESC,p.pool_id LIMIT 1`, wallet).Scan(&pool)
	if errors.Is(e, pgx.ErrNoRows) {
		return pool, core.Fail(409, "PERIOD_NOT_PAYABLE")
	}
	return pool, e
}

func (s *Service) ReadPeriod(ctx context.Context, id ids.ID, cancel *PeriodCancel) (PeriodReceipt, error) {
	var empty PeriodReceipt
	buyer, e := periodActor(ctx)
	if e != nil {
		return empty, e
	}
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return empty, e
	}
	defer tx.Rollback(ctx)
	var in PeriodApproval
	var state string
	var allocation *ids.ID
	var expired bool
	e = tx.QueryRow(ctx, "SELECT snapshot,state,allocation_id,clock_timestamp()>=expires_at FROM period_wallet_approvals WHERE quote_id=$1 AND buyer_id=$2 FOR UPDATE", id, buyer).Scan(&in, &state, &allocation, &expired)
	if errors.Is(e, pgx.ErrNoRows) {
		return empty, core.Fail(404, "PERIOD_APPROVAL_NOT_FOUND")
	}
	if e != nil {
		return empty, e
	}
	if cancel != nil {
		if cancel.Booking != in.Booking || state != "SCHEDULED" && state != "CANCELLED" {
			return empty, core.Fail(409, "PERIOD_NO_LONGER_CANCELLABLE")
		}
		if state == "SCHEDULED" {
			state = "CANCELLED"
			if expired {
				state = "EXPIRED"
			}
			if e = s.finishPeriod(ctx, tx, id, state, nil); e != nil {
				return empty, e
			}
		}
	}
	return periodReceipt(in, state, allocation), tx.Commit(ctx)
}

// Rebuild the beneficiary lines from the signed quote at approval and debit.
// Payment owns both the funded pool and the current beneficiary authority.
func (s *Service) periodSpend(ctx context.Context, tx pgx.Tx, buyer ids.ID, in PeriodApproval) (WalletSpend, core.Wallet, error) {
	var spend WalletSpend
	w, e := s.OwnWalletWith(ctx, tx, in.Wallet)
	if e != nil {
		return spend, w, e
	}
	if w.Domain != "marketplace" || w.State != "ACTIVE" || w.Role != "CUSTOMER" && w.Role != "TENANT" || w.Currency != in.Currency || s.CheckEnvironmentCapability("WALLET_SPENDING") != nil {
		return spend, w, core.Fail(403, "CUSTOMER_WALLET_REQUIRED")
	}
	var q Quote
	var p Policy
	e = tx.QueryRow(ctx, `SELECT q.snapshot,p.snapshot FROM locked_quotes q JOIN financial_policies p ON p.policy_id=q.policy_id
 JOIN identity_bindings b ON b.identity_id=$3 AND b.account_id=$4 AND b.domain='marketplace'
 JOIN custody_pools c ON c.pool_id=$5 AND c.currency=q.currency AND c.legal_entity=$6 AND NOT c.restricted
 JOIN beneficiary_authorities a ON a.authority_id=q.quote_id AND a.source_service=$7 AND NOT a.revoked AND a.expires_at>=$8
 WHERE q.quote_id=$1 AND q.source_service=$2 AND q.source_domain='marketplace'
 AND p.policy_key='ARTISAN_RECURRING' AND p.contract_type='SERVICE_PERIOD' AND p.product='SERVICE'
 AND p.active AND p.effective_from<=now() AND (p.effective_until IS NULL OR p.effective_until>now())
 AND NOT EXISTS(SELECT FROM policy_deactivations d WHERE d.policy_id=q.policy_id AND d.effective_at<=clock_timestamp())
 AND NOT EXISTS(SELECT FROM payment_intents i WHERE i.locked_quote_id=q.quote_id)
 FOR SHARE OF q,p,b,a`, in.Payment, string(platform.MarketplaceService), w.IdentityID, buyer, in.Pool, w.LegalEntity, string(platform.ArtisanService), in.Expires).Scan(&q, &p)
	if errors.Is(e, pgx.ErrNoRows) {
		return spend, w, core.Fail(409, "PERIOD_NOT_PAYABLE")
	}
	if e != nil {
		return spend, w, e
	}
	if q.ID != in.Payment || q.PayerWalletID != w.WalletID || q.LegalPartyRef != "marketplace:"+buyer.String() || q.PayerType != "CUSTOMER" || q.Schedule != "ONE_TIME" || q.QuoteVersion != in.Terms || q.PayerConsentRef != "visit:"+in.Terms || q.AgreementRef != in.Booking.String() || q.BusinessRef != "booking:"+q.AgreementRef || q.Currency != in.Currency || q.AmountMinor != in.Amount || q.ExpiresAt == nil || q.ExpiresAt.Before(in.Expires) || p.RequiresCustody || !in.Expires.After(time.Now()) {
		return spend, w, fail("PERIOD_APPROVAL_MISMATCH")
	}
	if e = s.currentWallet(ctx, tx, w.WalletID, q.LegalPartyRef); e != nil {
		return spend, w, e
	}
	rp, e := s.remedyPolicy(ctx, tx, p.ID)
	if e != nil {
		return spend, w, e
	}
	if !rp.WalletSpend {
		return spend, w, core.Fail(403, "WALLET_SPEND_POLICY_DISABLED")
	}
	spend = WalletSpend{WalletID: w.WalletID, QuoteID: q.ID, PoolID: in.Pool, ConsentRef: q.PayerConsentRef, QuoteVersion: q.QuoteVersion, AmountMinor: q.AmountMinor, Currency: q.Currency}
	seen := map[string]bool{}
	for _, c := range q.Components {
		if c.Kind == "TAX" {
			continue
		}
		if seen[c.Kind] || c.Kind != "LABOUR" && c.Kind != "MATERIALS" || c.Ref != c.Kind || c.Beneficiary == nil || *c.Beneficiary != in.Payment || c.AmountMinor <= c.FeeMinor {
			return spend, w, fail("PERIOD_COMPONENT_MISMATCH")
		}
		seen[c.Kind] = true
		spend.Lines = append(spend.Lines, LineInput{AuthorityID: in.Payment, ComponentRef: c.Ref, Kind: "BENEFICIARY", AmountMinor: c.AmountMinor - c.FeeMinor, Currency: q.Currency})
	}
	if !seen["LABOUR"] {
		return spend, w, fail("PERIOD_COMPONENT_MISMATCH")
	}
	return spend, w, nil
}

func (s *Service) finishPeriod(ctx context.Context, tx pgx.Tx, id ids.ID, state string, allocation *ids.ID) error {
	tag, e := tx.Exec(ctx, "UPDATE period_wallet_approvals SET state=$2,allocation_id=$3,completed_at=clock_timestamp() WHERE quote_id=$1 AND state='SCHEDULED'", id, state, allocation)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return core.Fail(409, "PERIOD_NO_LONGER_PAYABLE")
	}
	return s.Audit(ctx, tx, "customer.period_resolved", id.String(), map[string]any{"allocation_id": allocation, "state": state})
}

func (s *Service) ProcessPeriods(ctx context.Context) error {
	if e := core.Require(ctx, platform.PaymentService); e != nil {
		return e
	}
	for range 20 {
		done, e := s.processPeriod(ctx)
		if e != nil || done {
			return e
		}
	}
	return nil
}

func (s *Service) processPeriod(ctx context.Context) (bool, error) {
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		return false, e
	}
	defer tx.Rollback(ctx)
	var in PeriodApproval
	var buyer ids.ID
	var expired bool
	e = tx.QueryRow(ctx, `SELECT buyer_id,snapshot,expires_at<=clock_timestamp() FROM period_wallet_approvals WHERE state='SCHEDULED' AND due_at<=clock_timestamp()
 ORDER BY due_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&buyer, &in, &expired)
	if errors.Is(e, pgx.ErrNoRows) {
		return true, nil
	}
	if e != nil {
		return false, e
	}
	state := "EXPIRED"
	var allocation *ids.ID
	if !expired {
		if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('policy:'||p.policy_key||':'||p.jurisdiction||':'||p.contract_type||':'||p.product,0))
 FROM locked_quotes q JOIN financial_policies p USING(policy_id) WHERE q.quote_id=$1`, in.Payment); e != nil {
			return false, e
		}
		if _, e = tx.Exec(ctx, "SELECT quote_id FROM locked_quotes WHERE quote_id=$1 FOR UPDATE", in.Payment); e != nil {
			return false, e
		}
		// Ledger and allocation rows must be created by this top-level
		// transaction. PostgreSQL gives savepoint writes a separate xmin.
		spend, w, e := s.periodSpend(ctx, tx, buyer, in)
		var a Allocation
		if e == nil {
			a, e = s.spendWalletTx(ctx, tx, w, spend, "period-"+in.Payment.String(), true)
		}
		if e == nil && time.Now().Before(in.Expires) {
			state = "DEBITED"
			allocation = &a.ID
		} else {
			if e != nil {
				var app *apperrors.Error
				if !errors.As(e, &app) || app.Status >= 500 {
					return false, e
				}
				state = "DECLINED"
			}
			// A business refusal must never commit a partly produced journal.
			// A cancellation or a concurrent worker may win after rollback.
			if err := tx.Rollback(ctx); err != nil {
				return false, err
			}
			final, err := s.DB.Begin(ctx)
			if err != nil {
				return false, err
			}
			defer final.Rollback(ctx)
			var active bool
			err = final.QueryRow(ctx, `SELECT state='SCHEDULED' AND fingerprint=$2 FROM period_wallet_approvals
 WHERE quote_id=$1 AND buyer_id=$3 FOR UPDATE`, in.Payment, core.Fingerprint(in), buyer).Scan(&active)
			if err != nil || !active {
				return false, err
			}
			if err = s.finishPeriod(ctx, final, in.Payment, state, nil); err != nil {
				return false, err
			}
			return false, final.Commit(ctx)
		}
	}
	if e = s.finishPeriod(ctx, tx, in.Payment, state, allocation); e != nil {
		return false, e
	}
	return false, tx.Commit(ctx)
}
