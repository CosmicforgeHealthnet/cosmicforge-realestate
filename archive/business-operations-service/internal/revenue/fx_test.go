package revenue

import "testing"

func TestConvertMinorExactISOMinorUnitsAndRounding(t *testing.T) {
	cases := []struct {
		name               string
		amount             int64
		from, to, rate, rd string
		want               int64
	}{
		{"2dp to 2dp exact", 10000, "USD", "EUR", "0.92", RoundHalfEven, 9200},
		{"2dp to 0dp", 10000, "USD", "JPY", "151.25", RoundHalfEven, 15125},
		{"0dp to 2dp", 15125, "JPY", "USD", "0.0066115", RoundHalfEven, 10000},
		{"2dp to 3dp", 10000, "USD", "KWD", "0.3075", RoundHalfEven, 30750},
		{"3dp to 2dp", 30750, "KWD", "USD", "3.252", RoundHalfEven, 10000},
		{"3dp to 0dp half even down", 1500, "KWD", "JPY", "1", RoundHalfEven, 2}, // 1.5 -> 2 (2 is even)
		{"3dp to 0dp half even 2.5", 2500, "KWD", "JPY", "1", RoundHalfEven, 2},  // 2.5 -> 2
		{"3dp to 0dp half away 2.5", 2500, "KWD", "JPY", "1", RoundHalfAwayFromZero, 3},
		{"just below half", 2499, "KWD", "JPY", "1", RoundHalfAwayFromZero, 2},
		{"just above half", 2501, "KWD", "JPY", "1", RoundHalfEven, 3},
		{"zero amount", 0, "NGN", "USD", "0.00065", RoundHalfEven, 0},
		{"NGN to USD", 2000000, "NGN", "USD", "0.000645", RoundHalfEven, 1290},
		{"long fraction exact", 1, "USD", "USD", "1.000000000001", RoundHalfEven, 1},
	}
	for _, c := range cases {
		got, err := ConvertMinor(c.amount, c.from, c.to, c.rate, c.rd)
		if err != nil || got != c.want {
			t.Errorf("%s: got %d err %v want %d", c.name, got, err, c.want)
		}
	}
}

func TestConvertMinorRejectsUnsafeInputs(t *testing.T) {
	for _, c := range []struct {
		amount             int64
		from, to, rate, rd string
	}{
		{100, "USD", "EUR", "0", RoundHalfEven},
		{100, "USD", "EUR", "-1", RoundHalfEven},
		{100, "USD", "EUR", "1e3", RoundHalfEven},
		{100, "USD", "EUR", "1/3", RoundHalfEven},
		{100, "USD", "EUR", "0.9", "BANKERS"},
		{100, "XXX", "EUR", "1", RoundHalfEven},
		{100, "USD", "usd", "1", RoundHalfEven},
		{-1, "USD", "EUR", "1", RoundHalfEven},
		{1_000_000_000_000_000, "USD", "IDR", "999999999999", RoundHalfEven},
	} {
		if _, err := ConvertMinor(c.amount, c.from, c.to, c.rate, c.rd); err == nil {
			t.Errorf("accepted %+v", c)
		}
	}
}
