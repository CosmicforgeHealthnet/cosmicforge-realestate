package integration

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/fees"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// fakePayment scripts Payment's answers per charge type.
type fakePayment struct {
	mu       sync.Mutex
	collect  map[string]func() (string, string, error)
	readback func() (string, error)
	keys     []string
}

func (f *fakePayment) Collect(_ context.Context, o fees.Obligation) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = append(f.keys, o.IdempotencyKey)
	if fn := f.collect[o.ChargeType]; fn != nil {
		return fn()
	}
	return "", "", apperrors.Unavailable("down")
}
func (f *fakePayment) Readback(context.Context, fees.Obligation) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readback == nil {
		return "", apperrors.Unavailable("down")
	}
	return f.readback()
}

// TestFeeObligationsOncePerPeriodPaymentAuthorityAndDisputes covers PM-11:
// obligations from the agreement version in force (and the disclosed
// proration of an effective amendment) exactly once per agreement + period
// + charge; without Payment they stay DUE; Payment alone settles; unknown
// outcomes are read back; the source party sees and disputes its own fees
// (only that fee is held); terms are immutable.
func TestFeeObligationsOncePerPeriodPaymentAuthorityAndDisputes(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, book, _ := publishedManager(t, k, fake, "fees@pm.test")
	owner := ids.New()
	p1, p2 := scopedProperty{ids.New(), units(3)}, scopedProperty{ids.New(), units(2)}
	agID, _, _ := activeAgreement(t, k, mgr, owner, profile, book, "fee", p1)
	ctx := context.Background()
	unpaid := fees.New(k.RT, nil)
	if err := unpaid.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if err := unpaid.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if n := k.scalar(`SELECT count(*) FROM fee_obligations WHERE agreement_id=$1 AND charge_type='MANAGEMENT_FEE'`, agID).(int64); n != 1 {
		t.Fatalf("one obligation per period, got %d", n)
	}
	total := k.scalar(`SELECT q.total_minor FROM agreement_versions v JOIN fee_quotes q ON q.id=v.quote_id WHERE v.agreement_id=$1 AND v.number=1`, agID).(int64)
	if s := k.scalar(`SELECT state||':'||coalesce(reason_code,'')||':'||amount_minor FROM fee_obligations WHERE agreement_id=$1`, agID); s != "DUE:PAYMENT_NOT_CONFIGURED:"+itoa(total) {
		t.Fatalf("fail closed without Payment: %v", s)
	}
	if _, err := k.RT.Pool.Exec(ctx, `UPDATE fee_obligations SET amount_minor=1 WHERE agreement_id=$1`, agID); err == nil {
		t.Fatal("obligation terms are immutable")
	}
	// One obligation with its history, visible only to its manager.
	fid := k.scalar(`SELECT id::text FROM fee_obligations WHERE agreement_id=$1`, agID).(string)
	one := k.Actor(mgr, "GET", "/fees/"+fid, "", nil)
	if one.Status != 200 || one.Data()["obligation"].(map[string]any)["state"] != "DUE" || len(one.Data()["history"].([]any)) == 0 {
		t.Fatalf("single fee read %d %s", one.Status, one.Raw)
	}
	if r := k.Actor(k.Account("nosy@pm.test"), "GET", "/fees/"+fid, "", nil); r.Status != 404 {
		t.Fatalf("another manager reads the fee: %d", r.Status)
	}

	// An effective amendment adds its disclosed proration once.
	today := time.Now().UTC().Format("2006-01-02")
	am := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/amendments", "fee-am", map[string]any{"scope": scopeOf(p1, p2), "term_months": 12, "effective_on": today, "reason": "Second unit block"})
	if am.Status != 201 {
		t.Fatalf("amendment %d %s", am.Status, am.Raw)
	}
	amID, digest := am.Data()["id"].(string), am.Data()["digest"].(string)
	k.Actor(mgr, "POST", "/agreements/"+agID+"/amendments/"+amID+"/accept", "fee-ma", map[string]any{"digest": digest})
	ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/amendments/"+amID+"/accept", "fee-oa", map[string]any{"digest": digest})
	ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/bindings", "fee-b2", map[string]any{"source_assignment_id": ids.New(), "property_id": p2.id, "permission_version": 1, "status": "ACTIVE"})
	if r := ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/amendments/"+amID+"/effective", "fee-eff", nil); r.Data()["state"] != "EFFECTIVE" {
		t.Fatalf("effective %s", r.Raw)
	}
	pay := &fakePayment{collect: map[string]func() (string, string, error){
		"MANAGEMENT_FEE":   func() (string, string, error) { return "pay-collection-1", "COLLECTION_PENDING", nil },
		"PRORATION_CHARGE": func() (string, string, error) { return "", "", apperrors.Unavailable("Payment did not respond") },
	}}
	paid := fees.New(k.RT, pay)
	if _, err := k.RT.Pool.Exec(ctx, `UPDATE fee_obligations SET next_attempt_at=now()`); err != nil {
		t.Fatal(err)
	}
	if err := paid.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	state := func(charge string) string {
		return k.scalar(`SELECT state FROM fee_obligations WHERE agreement_id=$1 AND charge_type=$2`, agID, charge).(string)
	}
	if state("MANAGEMENT_FEE") != "COLLECTION_PENDING" || state("PRORATION_CHARGE") != "PENDING_READBACK" {
		t.Fatalf("collection: fee %s proration %s", state("MANAGEMENT_FEE"), state("PRORATION_CHARGE"))
	}
	if k.scalar(`SELECT payment_ref FROM fee_obligations WHERE agreement_id=$1 AND charge_type='MANAGEMENT_FEE'`, agID) != "pay-collection-1" {
		t.Fatal("payment reference kept")
	}
	// Payment readback settles; the proration is refused by Payment.
	pay.readback = func() (string, error) { return "SETTLED", nil }
	pay.collect["PRORATION_CHARGE"] = func() (string, string, error) { return "", "", nil }
	if _, err := k.RT.Pool.Exec(ctx, `UPDATE fee_obligations SET next_attempt_at=now()`); err != nil {
		t.Fatal(err)
	}
	if err := paid.Collect(ctx); err != nil {
		t.Fatal(err)
	}
	if state("MANAGEMENT_FEE") != "SETTLED" || state("PRORATION_CHARGE") != "SETTLED" {
		t.Fatalf("readback: fee %s proration %s", state("MANAGEMENT_FEE"), state("PRORATION_CHARGE"))
	}
	if n := k.scalar(`SELECT count(*) FROM fee_obligation_history h JOIN fee_obligations o ON o.id=h.obligation_id WHERE o.agreement_id=$1`, agID).(int64); n < 5 {
		t.Fatalf("history %d", n)
	}

	// The source party sees its fees and disputes one; only that fee is held.
	list := ownerCall(k, owner, "GET", "/manager-fees?agreement_id="+agID, "", nil)
	if list.Status != 200 || len(list.Items()) != 2 {
		t.Fatalf("source fees %d %s", list.Status, list.Raw)
	}
	if r := ownerCall(k, ids.New(), "GET", "/manager-fees?agreement_id="+agID, "", nil); len(r.Items()) != 0 {
		t.Fatal("another owner sees no fees")
	}
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO fee_obligations(id,agreement_id,agreement_version_id,source,source_party_id,manager_owner_type,manager_owner_id,charge_type,charge_instance,period_start,period_end,currency,amount_minor,basis,idempotency_key)
		SELECT $2,agreement_id,agreement_version_id,source,source_party_id,manager_owner_type,manager_owner_id,'MANAGEMENT_FEE','base',period_start+interval '1 month',period_end+interval '1 month',currency,amount_minor,basis,idempotency_key||':next'
		FROM fee_obligations WHERE agreement_id=$1 AND charge_type='MANAGEMENT_FEE'`, agID, ids.New()); err != nil {
		t.Fatal(err)
	}
	next := k.scalar(`SELECT id::text FROM fee_obligations WHERE agreement_id=$1 AND state='DUE'`, agID).(string)
	if d := ownerCall(k, owner, "POST", "/manager-fees/"+next+"/dispute", "fee-d", map[string]any{"reason": "Manager absent this month"}); d.Status != 200 || d.Data()["state"] != "DISPUTED" {
		t.Fatalf("dispute %d %s", d.Status, d.Raw)
	}
	if err := paid.Collect(ctx); err != nil {
		t.Fatal(err)
	}
	if s := k.scalar(`SELECT state FROM fee_obligations WHERE id=$1`, next); s != "DISPUTED" {
		t.Fatalf("a disputed fee is held: %v", s)
	}
	if st := k.Actor(mgr, "GET", "/fee-statements?from="+time.Now().UTC().AddDate(0, -1, 0).Format(time.RFC3339)+"&to="+time.Now().UTC().AddDate(0, 2, 0).Format(time.RFC3339), "", nil); st.Status != 200 || len(st.Data()["lines"].([]any)) < 2 {
		t.Fatalf("statement %d %s", st.Status, st.Raw)
	}
}

func itoa(n int64) string {
	b := []byte{}
	if n == 0 {
		return "0"
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
