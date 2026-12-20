package businesshttp

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/revenue"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/jackc/pgx/v5"
)

// Annex D.37 multi-currency DISPLAY. The authoritative quote is always
// computed (taxes and fees included) in the rate plan's transaction currency.
// A display projection is then derived from that exact amount using only an
// ACTIVE, unexpired, source-backed DISPLAY fx_rate_ref for the direct
// transaction->display pair that the property's currency policy permits.
// Rates are never inverted, chained or invented, and the transaction or
// settlement amount/currency is never converted: FX execution and settlement
// remain Payment Service authority.

func validQuoteCurrencies(in CommercialQuoteCommand) error {
	for _, c := range []string{in.Currency, in.DisplayCurrency} {
		if c == "" {
			continue
		}
		if _, e := money.ParseCurrency(c); e != nil {
			return apperrors.InvalidRequest("currency and display_currency must be active ISO 4217 codes.")
		}
	}
	return nil
}

// checkTransactionCurrency rejects a request whose declared transaction
// currency differs from the rate plan's: prices are never silently converted.
func checkTransactionCurrency(requested string, q revenue.QuoteSnapshot) error {
	if requested != "" && requested != q.Currency {
		return apperrors.Unprocessable("CURRENCY_MISMATCH", "The requested transaction currency differs from the rate plan currency; Business never converts transaction or settlement amounts.")
	}
	return nil
}

func (h *Handler) applyDisplayConversion(ctx context.Context, tx pgx.Tx, t tenant, q *revenue.QuoteSnapshot, display string) error {
	if display == "" || display == q.Currency {
		return nil
	}
	target, e := money.ParseCurrency(display)
	if e != nil {
		return apperrors.InvalidRequest("display_currency must be an active ISO 4217 code.")
	}
	var policyID ids.ID
	var policyVersion int64
	var permitted []string
	var fallback, rounding string
	e = tx.QueryRow(ctx, `SELECT id,version,display_currencies,display_fallback,display_rounding FROM currency_policies WHERE organisation_id=$1 AND property_id=$2 AND currency=$3`, t.Organisation, q.PropertyID, q.Currency).Scan(&policyID, &policyVersion, &permitted, &fallback, &rounding)
	if errors.Is(e, pgx.ErrNoRows) || e == nil && !slices.Contains(permitted, display) {
		return apperrors.Unprocessable("DISPLAY_CURRENCY_NOT_PERMITTED", "The approved currency policy for this transaction currency does not permit this display currency.")
	}
	if e != nil {
		return e
	}
	now := h.Auth.Service.Now().UTC()
	var rateID ids.ID
	var rateVersion int64
	var rate, source string
	var asOf, expires time.Time
	e = tx.QueryRow(ctx, `SELECT id,version,coalesce(attributes->>'rate',''),coalesce(attributes->>'source_reference',''),starts_at,ends_at FROM fx_rate_refs WHERE organisation_id=$1 AND kind='DISPLAY' AND state='ACTIVE' AND attributes->>'base_currency'=$2 AND attributes->>'quote_currency'=$3 AND starts_at<=$4 AND ends_at>$4 ORDER BY starts_at DESC,id DESC LIMIT 1`, t.Organisation, q.Currency, display, now).Scan(&rateID, &rateVersion, &rate, &source, &asOf, &expires)
	if errors.Is(e, pgx.ErrNoRows) || e == nil && (!decimalRate.MatchString(rate) || !opsText(source, 3, 300)) {
		if fallback == "TRANSACTION_CURRENCY" {
			q.DisplayFallback = revenue.DisplayFallbackTransactionCurrency
			return nil
		}
		return apperrors.Unprocessable("FX_RATE_UNAVAILABLE", "No active, unexpired, source-backed DISPLAY rate exists for this currency pair; rates are never invented.")
	}
	if e != nil {
		return e
	}
	conversion := revenue.DisplayConversion{Basis: revenue.DisplayBasis, TransactionCurrency: q.Currency, TransactionAmountMinor: q.AmountMinor, DisplayCurrency: display, DisplayPrecision: target.MinorUnits(), Components: []revenue.ComponentAmount{}, Rate: rate, RateID: rateID, RateVersion: rateVersion, SourceReference: source, AsOf: asOf, ExpiresAt: expires, Rounding: rounding, CurrencyPolicyID: policyID, CurrencyPolicyVersion: policyVersion, ConvertedAt: now}
	// Tax and fees are computed in the transaction currency first; display
	// converts the resulting exact totals. Each figure is converted from its
	// own transaction amount, so display components are informational and
	// the converted total is authoritative for display.
	if conversion.AmountMinor, e = revenue.ConvertMinor(q.AmountMinor, q.Currency, display, rate, rounding); e != nil {
		return apperrors.Unprocessable("FX_CONVERSION_INVALID", "The display conversion cannot be computed exactly for this amount and rate.")
	}
	for _, c := range q.Components {
		amount, e := revenue.ConvertMinor(c.AmountMinor, q.Currency, display, rate, rounding)
		if e != nil {
			return apperrors.Unprocessable("FX_CONVERSION_INVALID", "The display conversion cannot be computed exactly for this amount and rate.")
		}
		conversion.Components = append(conversion.Components, revenue.ComponentAmount{Code: c.Code, AmountMinor: amount, Included: c.Included})
	}
	q.DisplayConversion = &conversion
	if expires.Before(q.ExpiresAt) {
		q.ExpiresAt = expires
	}
	return nil
}

// recordDisplayConversion stores the immutable display snapshot of an
// accepted reservation room alongside the immutable price snapshot.
func recordDisplayConversion(ctx context.Context, tx pgx.Tx, t tenant, reservation, room ids.ID, q revenue.QuoteSnapshot, accepted time.Time) error {
	c := q.DisplayConversion
	if c == nil {
		return nil
	}
	var actor any
	if !t.Account.IsZero() {
		actor = t.Account
	}
	_, e := tx.Exec(ctx, `INSERT INTO reservation_display_conversions(id,organisation_id,property_id,reservation_id,room_id,quote_id,transaction_currency,transaction_amount_minor,display_currency,display_amount_minor,rate,fx_rate_ref_id,source_reference,rate_as_of,rate_expires_at,rounding,snapshot,accepted_at,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`,
		ids.New(), t.Organisation, q.PropertyID, reservation, room, q.QuoteID, c.TransactionCurrency, c.TransactionAmountMinor, c.DisplayCurrency, c.AmountMinor, c.Rate, c.RateID, c.SourceReference, c.AsOf, c.ExpiresAt, c.Rounding, marshalCommercial(c), accepted, actor)
	return e
}
