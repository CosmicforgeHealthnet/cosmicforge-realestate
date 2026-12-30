package fees

import "testing"

func TestAvailableOnlyFromConfirmedPaymentLine(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	for _, tc := range []struct {
		name, state              string
		released, reserved, paid *int64
		want                     int64
		confirmed                bool
	}{
		{"missing readback", "AVAILABLE", n(100), nil, n(0), 0, false},
		{"partial reservation", "WITHDRAWAL_RESERVED", n(100), n(70), n(20), 30, true},
		{"fully reserved", "WITHDRAWAL_RESERVED", n(100), n(100), n(20), 0, true},
		{"already paid", "PAID_OUT", n(100), n(100), n(100), 0, true},
		{"over reserved", "AVAILABLE", n(80), n(90), n(0), 0, false},
		{"inconsistent paid", "AVAILABLE", n(80), n(10), n(60), 0, false},
		{"no release", "RELEASED", n(0), n(0), n(0), 0, true},
		{"unavailable", "PROTECTED", n(100), n(0), n(0), 0, false},
		{"available", "AVAILABLE", n(80), n(0), n(0), 80, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := allocationSnapshot{Net: 100, State: tc.state, Released: tc.released, Reserved: tc.reserved, Paid: tc.paid}
			if value, ok := a.available(); value != tc.want || ok != tc.confirmed {
				t.Fatalf("got (%d,%v), want (%d,%v)", value, ok, tc.want, tc.confirmed)
			}
		})
	}
}
