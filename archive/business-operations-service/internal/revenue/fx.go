package revenue

import (
	"errors"
	"math/big"
	"regexp"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
)

// Display rounding modes. HALF_EVEN (banker's rounding) is the default for
// display conversions: it has no systematic bias across many converted lines.
const (
	RoundHalfEven         = "HALF_EVEN"
	RoundHalfAwayFromZero = "HALF_AWAY_FROM_ZERO"
	// DisplayBasis states that a conversion is presentation only. The
	// transaction/settlement amount and currency are never converted; FX
	// execution and settlement belong to Payment Service.
	DisplayBasis = "DISPLAY_ONLY_NOT_SETTLEMENT"
	// DisplayFallbackTransactionCurrency marks a quote that, per policy,
	// fell back to transaction-currency display because no active,
	// unexpired, source-backed DISPLAY rate existed. No rate is invented.
	DisplayFallbackTransactionCurrency = "FX_RATE_UNAVAILABLE_TRANSACTION_CURRENCY_ONLY"
)

var (
	ErrFXInput   = errors.New("invalid exact FX conversion input")
	decimalRateR = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,12})?$`)
)

// DisplayConversion is the provenance-bearing display projection of a quote.
// AmountMinor and Components are in DisplayCurrency minor units; the
// authoritative figures remain TransactionAmountMinor/TransactionCurrency.
type DisplayConversion struct {
	Basis                  string            `json:"basis"`
	TransactionCurrency    string            `json:"transaction_currency"`
	TransactionAmountMinor int64             `json:"transaction_amount_minor"`
	DisplayCurrency        string            `json:"display_currency"`
	DisplayPrecision       int               `json:"display_precision"`
	AmountMinor            int64             `json:"amount_minor"`
	Components             []ComponentAmount `json:"components"`
	Rate                   string            `json:"rate"`
	RateID                 ids.ID            `json:"rate_id"`
	RateVersion            int64             `json:"rate_version"`
	SourceReference        string            `json:"source_reference"`
	AsOf                   time.Time         `json:"as_of"`
	ExpiresAt              time.Time         `json:"expires_at"`
	Rounding               string            `json:"rounding"`
	CurrencyPolicyID       ids.ID            `json:"currency_policy_id"`
	CurrencyPolicyVersion  int64             `json:"currency_policy_version"`
	ConvertedAt            time.Time         `json:"converted_at"`
}

// ConvertMinor converts an exact non-negative amount in from-currency minor
// units into to-currency minor units at rate (one unit of from = rate units
// of to). ISO 4217 minor-unit exponents come from the shared currency table.
// Arithmetic is exact (big.Rat); only the final integer is rounded.
func ConvertMinor(amountMinor int64, from, to, rate, rounding string) (int64, error) {
	fc, e := money.ParseCurrency(from)
	if e != nil {
		return 0, ErrFXInput
	}
	tc, e := money.ParseCurrency(to)
	if e != nil || amountMinor < 0 || !decimalRateR.MatchString(rate) || (rounding != RoundHalfEven && rounding != RoundHalfAwayFromZero) {
		return 0, ErrFXInput
	}
	r, ok := new(big.Rat).SetString(rate)
	if !ok || r.Sign() <= 0 {
		return 0, ErrFXInput
	}
	value := new(big.Rat).Mul(new(big.Rat).SetInt64(amountMinor), r)
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(tc.MinorUnits())), nil)
	unscale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(fc.MinorUnits())), nil)
	value.Mul(value, new(big.Rat).SetFrac(scale, unscale))
	num, den := value.Num(), value.Denom()
	q, rem := new(big.Int).QuoRem(num, den, new(big.Int))
	twice := new(big.Int).Lsh(rem, 1)
	switch twice.Cmp(den) {
	case 1:
		q.Add(q, big.NewInt(1))
	case 0:
		if rounding == RoundHalfAwayFromZero || q.Bit(0) == 1 {
			q.Add(q, big.NewInt(1))
		}
	}
	if !q.IsInt64() || q.Int64() > 1_000_000_000_000_000 {
		return 0, ErrFXInput
	}
	return q.Int64(), nil
}
