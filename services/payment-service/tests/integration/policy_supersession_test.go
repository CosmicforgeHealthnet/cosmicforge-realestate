package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestPolicySupersessionIsAtomicIdempotentAndReadable covers the governed
// replacement used by Admin financial-policy activation: the predecessor's
// deactivation is recorded in the same transaction as the new version, a
// retried identical activation is a no-op, a conflicting replay is refused,
// and both records are readable back by id.
func TestPolicySupersessionIsAtomicIdempotentAndReadable(t *testing.T) {
	f := setup(t)
	l := lifecycle.New(f.s)
	user := ctx(platform.BusinessOperationsService, "", ids.Nil)
	v1 := makePolicy("HOTEL")
	v1.Conditions = []string{"CHECK_IN"}
	v1.EvidenceServices = []string{string(platform.BusinessOperationsService)}
	v1.Schedules = []string{"ONE_TIME"}
	v1.EffectiveFrom = time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if _, e := l.PutPolicy(admin(), v1); e != nil {
		t.Fatal(e)
	}
	code := func(e error) string { return apperrors.CodeOf(e) }

	// Non-admin callers can never record or supersede a policy.
	v2 := v1
	v2.ID, v2.Version = ids.New(), "approved-fixture-v2"
	v2.EffectiveFrom = time.Now().UTC().Truncate(time.Second)
	prev := v1.ID
	v2.SupersedesPolicyID = &prev
	if _, e := l.PutPolicy(user, v2); code(e) != "SOURCE_NOT_AUTHORIZED" {
		t.Fatalf("non-admin supersession %v", e)
	}
	// Without supersession the overlapping active window is refused.
	plain := v2
	plain.SupersedesPolicyID = nil
	if _, e := l.PutPolicy(admin(), plain); code(e) != "POLICY_EFFECTIVE_WINDOW_OVERLAP" {
		t.Fatalf("overlap %v", e)
	}
	// Scope mismatch and retroactive replacement are refused.
	bad := v2
	bad.ID, bad.Version, bad.Product = ids.New(), "bad", "OTHER"
	if _, e := l.PutPolicy(admin(), bad); code(e) != "POLICY_SUPERSESSION_INVALID" {
		t.Fatalf("scope mismatch %v", e)
	}
	bad = v2
	bad.ID, bad.Version, bad.EffectiveFrom = ids.New(), "bad2", v1.EffectiveFrom.Add(-time.Minute)
	if _, e := l.PutPolicy(admin(), bad); code(e) != "POLICY_SUPERSESSION_INVALID" {
		t.Fatalf("earlier replacement %v", e)
	}
	got, e := l.PutPolicy(admin(), v2)
	if e != nil || got.SupersedesPolicyID == nil || *got.SupersedesPolicyID != v1.ID {
		t.Fatal(got, e)
	}
	// Identical retry is idempotent (one effect); a different payload under
	// the same id is refused.
	if _, e := l.PutPolicy(admin(), v2); e != nil {
		t.Fatalf("idempotent retry %v", e)
	}
	changed := v2
	changed.WithdrawalLimitMinor++
	if _, e := l.PutPolicy(admin(), changed); code(e) != "POLICY_VERSION_IMMUTABLE" {
		t.Fatalf("immutable %v", e)
	}
	var n int
	if e := f.s.DB.QueryRow(t.Context(), `SELECT count(*) FROM policy_deactivations WHERE policy_id=$1`, v1.ID).Scan(&n); e != nil || n != 1 {
		t.Fatalf("deactivations %d %v", n, e)
	}
	d, e := l.Deactivation(user, v2.ID)
	if e != nil || d.PolicyID != v1.ID || !d.EffectiveAt.Equal(v2.EffectiveFrom) {
		t.Fatalf("deactivation readback %+v %v", d, e)
	}
	if _, e := l.Deactivation(user, ids.New()); code(e) != "FINANCIAL_RECORD_NOT_FOUND" {
		t.Fatalf("unknown deactivation %v", e)
	}
	sel := lifecycle.PolicySelector{Key: v1.Key, Jurisdiction: v1.Jurisdiction, Currency: v1.Currency, ContractType: v1.ContractType, Product: v1.Product, At: time.Now().Add(time.Second)}
	if p, e := l.EffectivePolicy(user, sel); e != nil || p.ID != v2.ID {
		t.Fatalf("effective after supersession %v %v", p.ID, e)
	}
	// A predecessor can be superseded only once.
	v3 := v2
	v3.ID, v3.Version, v3.EffectiveFrom = ids.New(), "approved-fixture-v3", v2.EffectiveFrom.Add(time.Hour)
	v3.SupersedesPolicyID = &prev
	if _, e := l.PutPolicy(admin(), v3); code(e) != "POLICY_ALREADY_DEACTIVATED" {
		t.Fatalf("second supersession %v", e)
	}
}
