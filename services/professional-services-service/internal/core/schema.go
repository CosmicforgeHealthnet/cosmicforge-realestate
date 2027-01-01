package core

import (
	"math/big"
	"reflect"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/apischema"
)

// Date is a calendar date (YYYY-MM-DD).
type Date = string

// Format reports whether s has the named format.
func Format(name, s string) bool { return apischema.Format(name, s) }

// Validate checks v against its schema tags.
func Validate(v any) error { return apischema.Validate(v) }

// Schema is the JSON Schema of t, from the same tags Validate enforces.
func Schema(t reflect.Type) map[string]any { return apischema.Schema(t) }

// AnswerSchema is the JSON Schema of t as the service writes it.
func AnswerSchema(t reflect.Type) map[string]any { return apischema.AnswerSchema(t) }

// Rat parses a controlled decimal exactly.
func Rat(s string) (*big.Rat, error) {
	r, ok := new(big.Rat).SetString(s)
	if !Format("decimal", s) || !ok {
		return nil, Bad("INVALID_QUANTITY", "%q is not a decimal quantity.", s)
	}
	return r, nil
}

// Round converts an exact amount to minor units, half away from zero.
func Round(r *big.Rat) (int64, error) {
	num, den := new(big.Int).Abs(r.Num()), r.Denom()
	q, m := new(big.Int).QuoRem(num, den, new(big.Int))
	if m.Lsh(m, 1).Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if !q.IsInt64() || q.Int64() > 9_000_000_000_000_000 {
		return 0, Bad("AMOUNT_OUT_OF_RANGE", "The amount is out of range.")
	}
	n := q.Int64()
	if r.Sign() < 0 {
		n = -n
	}
	return n, nil
}

// BPS returns amount × basis points / 10000, rounded half away from zero.
func BPS(amount, bps int64) (int64, error) {
	return Round(new(big.Rat).SetFrac(new(big.Int).Mul(big.NewInt(amount), big.NewInt(bps)), big.NewInt(10000)))
}

// Whole is n as an exact number.
func Whole(n int64) *big.Rat { return new(big.Rat).SetInt64(n) }

// Day parses a validated optional date.
func Day(d Date) *time.Time {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return nil
	}
	return &t
}
