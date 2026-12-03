package integration

import (
	"regexp"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/observability"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestOperationalSnapshotIsBoundedAndReferenceFree covers S26-02: the
// operational snapshot reads outbox lag, mandate freshness, delegated command
// outcomes, quotes, capacity, delivery, fees, payouts, handovers and denials
// from PM's own rows, and no label carries an identifier or email.
func TestOperationalSnapshotIsBoundedAndReferenceFree(t *testing.T) {
	k := newKit(t)
	mgr := k.Account("ops@pm.test")
	assignment, property := ids.New(), ids.New()
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, assignmentPayload(assignment, property, mgr, "ACTIVE", 1, time.Now().UTC().Add(48*time.Hour)))); err != nil {
		t.Fatal(err)
	}
	snap, err := observability.Snapshot(t.Context(), k.RT.Pool)
	if err != nil {
		t.Fatal(err)
	}
	families := map[string]bool{}
	identifier := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-|@`)
	for _, o := range snap {
		families[o.Family+"/"+o.Kind] = true
		if identifier.MatchString(o.Family + o.Kind + o.State) {
			t.Fatalf("an identifier in a metric label: %+v", o)
		}
	}
	for _, want := range []string{"events/oldest_pending_age_seconds", "freshness/owner_mandate_oldest_sync_age_seconds", "freshness/stale_mandates", "commerce/quotes_expiring_1h",
		"commerce/capacity_rules_exhausted", "fees/reconciliation_oldest_age_seconds", "handover/overdue", "security/audit_denials"} {
		if !families[want] {
			t.Fatalf("missing %s in %v", want, families)
		}
	}
}
