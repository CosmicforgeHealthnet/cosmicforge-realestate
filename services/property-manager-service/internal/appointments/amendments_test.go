package appointments

import (
	"testing"
	"time"
)

func day(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

func TestProrate(t *testing.T) {
	// Monthly billing anchored on the 15th; change on 1 March: the period
	// 15 Feb-15 Mar has 28 days and 14 remain.
	p := prorate(day("2026-01-15"), day("2026-03-01"), "NGN", "MONTHLY", 31_000, "MONTHLY", 62_000)
	if p.Method != "DAILY_PRORATION" || p.Outgoing.PeriodStart != "2026-02-15" || p.Outgoing.PeriodEnd != "2026-03-15" || p.Outgoing.PeriodDays != 28 || p.Outgoing.RemainingDays != 14 {
		t.Fatalf("period %+v", p.Outgoing)
	}
	if p.CreditMinor != 15_500 || p.ChargeMinor != 31_000 || p.AdjustmentMinor != 15_500 {
		t.Fatalf("amounts %+v", p)
	}
	// A reduction is a credit; on the first day of a period the whole price moves.
	p = prorate(day("2026-01-15"), day("2026-02-15"), "NGN", "MONTHLY", 62_000, "MONTHLY", 31_000)
	if p.Outgoing.RemainingDays != p.Outgoing.PeriodDays || p.AdjustmentMinor != -31_000 {
		t.Fatalf("reduction %+v", p)
	}
	// Rounding is half up: 100 over 3 of 30 days is 10.
	p = prorate(day("2026-04-01"), day("2026-04-28"), "NGN", "MONTHLY", 0, "MONTHLY", 100)
	if p.Incoming.RemainingDays != 3 || p.ChargeMinor != 10 {
		t.Fatalf("rounding %+v", p.Incoming)
	}
	// Different intervals are each prorated over their own period.
	p = prorate(day("2026-01-01"), day("2026-02-01"), "NGN", "MONTHLY", 31_000, "QUARTERLY", 90_000)
	if p.Outgoing.PeriodDays != 28 || p.Incoming.PeriodStart != "2026-01-01" || p.Incoming.PeriodDays != 90 || p.Incoming.RemainingDays != 59 || p.ChargeMinor != 59_000 {
		t.Fatalf("mixed intervals %+v %+v", p.Outgoing, p.Incoming)
	}
	// One-time prices are not prorated.
	p = prorate(day("2026-01-01"), day("2026-02-01"), "NGN", "ONE_TIME", 10_000, "ONE_TIME", 20_000)
	if p.Method != "NOT_PRORATED_ONE_TIME" || p.AdjustmentMinor != 0 {
		t.Fatalf("one-time %+v", p)
	}
}
