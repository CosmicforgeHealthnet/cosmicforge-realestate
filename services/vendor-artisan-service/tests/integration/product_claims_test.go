package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"
)

func checkProductReminder(t *testing.T, k *domaintest.Kit, id ids.ID, version int) {
	t.Helper()
	ctx := t.Context()
	tag, e := k.RT.Pool.Exec(ctx, `UPDATE vendor_warranty_claims SET response_due=now()-interval '1 minute'
 WHERE id=$1 AND version=$2 AND response_due>now() AND escalated_at IS NULL`, id, version)
	if e != nil || tag.RowsAffected() != 1 {
		t.Fatal("missing response target", e)
	}
	for range 2 {
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	e = k.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events e JOIN provider_activity_notices n ON n.event_id=e.event_id
 JOIN vendor_product_claim_escalations x ON x.claim_id=e.aggregate_id AND x.version=$2
 WHERE e.event_type='artisan.product_claim.changed.v1' AND e.aggregate_id=$1
 AND e.payload->>'response_overdue'='true' AND (e.payload->>'version')::bigint=$2
 AND n.template_key='artisan.provider_warranty'`, id, version).Scan(&n)
	if e != nil || n != 1 {
		t.Fatal("missing or duplicate product reminder", n, e)
	}
}
