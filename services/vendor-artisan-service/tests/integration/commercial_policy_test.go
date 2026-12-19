package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func approvedPreviewTerms(body map[string]any, policy ids.ID, effective time.Time, components map[string]int) {
	body["policy_id"] = policy
	body["version"] = "test-only"
	body["effective_from"] = effective
	body["active"] = true
	body["approval_ref"] = "maker-checker-approval"
	body["refund_policy_ref"] = "refund-guidance"
	body["cancellation_policy_ref"] = "cancellation-guidance"
	body["schedules"] = []string{"ONE_TIME"}
	rules := func(component, bearer string, bps int) map[string]any {
		return map[string]any{"component": component, "base": "COMPONENT_GROSS", "bearer": bearer, "rate": map[string]any{"bps": bps, "rounding": "DOWN"}}
	}
	var fees, taxes []map[string]any
	for name, bps := range components {
		fees = append(fees, rules(name, "BENEFICIARY", bps))
		taxes = append(taxes, rules(name, "PAYER", 50))
	}
	body["component_fees"], body["component_taxes"] = fees, taxes
}

func exercisePolicyUpdates(t *testing.T, k *domaintest.Kit, actor, policy ids.ID, checkFee string, reference any) {
	t.Helper()
	display := func() any {
		t.Helper()
		r := k.Actor(actor, "GET", checkFee, "", nil)
		if r.Status != 200 {
			t.Fatalf("fee %d: %s", r.Status, r.Raw)
		}
		return r.Data()["fee_preview_id"]
	}
	if reference == nil || display() != reference {
		t.Fatal("duplicate observation or missing evidence")
	}
	options := k.Actor(actor, "GET", "/finance/commercial-features", "", nil)
	if options.Status != 200 || len(options.Items()) != 2 {
		t.Fatalf("feature register %s", options.Raw)
	}
	for _, item := range options.Items() {
		v := item.(map[string]any)
		if v["required"] != false || v["purchase_available"] != false || v["state"] != "DISABLED" {
			t.Fatal("unexpected paid access")
		}
	}
	deliver := func(version int, operation, state string) {
		t.Helper()
		ev := domaintest.Envelope(t, platform.AdminService, usecases.FinancialPolicyEvent, "financial_policy", policy, map[string]any{
			"policy_version_id": policy, "payment_policy_id": policy, "policy_key": "VENDOR_GOODS", "version_label": "test-only", "version": version, "state": state, "operation": operation, "jurisdiction": "NG", "currency": "NGN", "contract_type": "READY_STOCK", "product": "GOODS",
		})
		for range 2 {
			if e := k.Deliver(usecases.FinancialPolicyConsumer, usecases.FinancialPolicyHandler, ev); e != nil {
				t.Fatal(e)
			}
		}
	}
	deliver(4, "ACTIVATED", "ACTIVE")
	active := display()
	if active == nil || active == reference {
		t.Fatal("activation must invalidate the old observation")
	}
	deliver(3, "ACTIVATED", "ACTIVE")
	if display() != active {
		t.Fatal("stale policy event invalidated current read")
	}
	deliver(5, "REVOKED", "REVOKED")
	deliver(4, "ACTIVATED", "ACTIVE")
	var state string
	var rows, open int
	if e := k.RT.Pool.QueryRow(t.Context(), `SELECT state,(SELECT count(*) FROM provider_fee_previews WHERE policy_id=$1),
 (SELECT count(*) FROM provider_fee_previews WHERE policy_id=$1 AND invalidated_at IS NULL)
 FROM provider_commercial_policy_refs WHERE policy_id=$1`, policy).Scan(&state, &rows, &open); e != nil || state != "REVOKED" || rows != 2 || open != 0 {
		t.Fatalf("policy %s observations %d open %d: %v", state, rows, open, e)
	}
}
