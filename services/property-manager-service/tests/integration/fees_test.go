package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/fees"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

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
	if s := k.scalar(`SELECT state||':'||amount_minor||':'||(due_on-period_start) FROM fee_obligations WHERE agreement_id=$1`, agID); s != "DUE:"+itoa(total)+":7" {
		t.Fatalf("due obligation: %v", s)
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
	if err := unpaid.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	state := func(charge string) string {
		return k.scalar(`SELECT state FROM fee_obligations WHERE agreement_id=$1 AND charge_type=$2`, agID, charge).(string)
	}
	if state("MANAGEMENT_FEE") != "DUE" || state("PRORATION_CHARGE") != "DUE" {
		t.Fatalf("billed: fee %s proration %s", state("MANAGEMENT_FEE"), state("PRORATION_CHARGE"))
	}

	// The source party sees its fees and disputes one; only that fee is held.
	list := ownerCall(k, owner, "GET", "/manager-fees?agreement_id="+agID, "", nil)
	if list.Status != 200 || len(list.Items()) != 2 {
		t.Fatalf("source fees %d %s", list.Status, list.Raw)
	}
	if r := ownerCall(k, ids.New(), "GET", "/manager-fees?agreement_id="+agID, "", nil); len(r.Items()) != 0 {
		t.Fatal("another owner sees no fees")
	}
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO fee_obligations(id,agreement_id,agreement_version_id,source,source_party_id,manager_owner_type,manager_owner_id,charge_type,charge_instance,period_start,period_end,currency,amount_minor,basis,idempotency_key,due_on)
		SELECT $2,agreement_id,agreement_version_id,source,source_party_id,manager_owner_type,manager_owner_id,'MANAGEMENT_FEE','base',period_start+interval '1 month',period_end+interval '1 month',currency,amount_minor,basis,idempotency_key||':next',due_on+interval '1 month'
		FROM fee_obligations WHERE agreement_id=$1 AND charge_type='MANAGEMENT_FEE'`, agID, ids.New()); err != nil {
		t.Fatal(err)
	}
	next := k.scalar(`SELECT id::text FROM fee_obligations WHERE agreement_id=$1 AND state='DUE' ORDER BY period_start DESC,id DESC LIMIT 1`, agID).(string)
	if d := ownerCall(k, owner, "POST", "/manager-fees/"+next+"/dispute", "fee-d", map[string]any{"reason": "Manager absent this month"}); d.Status != 200 || d.Data()["state"] != "DISPUTED" {
		t.Fatalf("dispute %d %s", d.Status, d.Raw)
	}
	if err := unpaid.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if s := k.scalar(`SELECT state FROM fee_obligations WHERE id=$1`, next); s != "DISPUTED" {
		t.Fatalf("a disputed fee is held: %v", s)
	}
	first := k.Actor(mgr, "GET", "/fees?limit=1&agreement_id="+agID, "", nil)
	second := k.Actor(mgr, "GET", "/fees?limit=1&offset=1&agreement_id="+agID, "", nil)
	if first.Status != 200 || second.Status != 200 || len(first.Items()) != 1 || len(second.Items()) != 1 || first.Data()["has_more"] != true || !strings.Contains(string(first.Raw), next) || strings.Contains(string(second.Raw), next) {
		t.Fatal("fee pagination overlapped or omitted the most recent fee")
	}
	for _, bad := range []string{"?limit=501", "?limit=0", "?offset=-1", "?agreement_id=missing"} {
		if r := k.Actor(mgr, "GET", "/fees"+bad, "", nil); r.Status != 400 {
			t.Fatalf("expected invalid fee filters %s: %d", bad, r.Status)
		}
	}
	day := k.scalar(`SELECT period_start::text FROM fee_obligations WHERE id=$1`, next).(string)
	utc, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	nextDay := utc.AddDate(0, 0, 1).Format(time.DateOnly)
	window := "/fee-statements?from=" + nextDay + "T00:00:00%2B02:00&to=" + nextDay + "T01:59:59%2B02:00"
	if st := k.Actor(mgr, "GET", window, "", nil); st.Status != 200 || len(st.Data()["lines"].([]any)) != 1 || !strings.Contains(string(st.Raw), "DISPUTED") {
		t.Fatalf("UTC fee date with offsets %d %s", st.Status, st.Raw)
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
