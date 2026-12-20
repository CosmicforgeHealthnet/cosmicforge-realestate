package integration

import (
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/inventory"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"strings"
	"testing"
	"time"
)

func TestBusinessJourneyRMSUnknownChannelOutcomeNeverSucceeds(t *testing.T) {
	x := newRMSAutomationFixture(t)
	_, client := newCommercialSupplyConsumer(t)
	clock := x.service.Now
	x.service.Now = time.Now
	x.refreshMFA()
	conn := x.connectMarketplace(client)
	// Publish the horizon night that still has stock; real bookings hold the others.
	original := x.dates
	end, _ := time.Parse(time.DateOnly, x.day)
	next := end.AddDate(0, 0, 1).Format(time.DateOnly)
	capacity := 1
	x.must(x.owner, "PUT", "/inventory", businesshttp.CommercialCalendarCommand{PoolID: x.pool.ID, DateFrom: next, DateTo: end.AddDate(0, 0, 2).Format(time.DateOnly), Capacity: &capacity, ExpectedVersions: map[string]int64{next: 0}, Reason: "Open the following physical night for publication"}, 200)
	x.dates = inventory.DateRange{DateFrom: x.day, DateTo: end.AddDate(0, 0, 2).Format(time.DateOnly)}
	x.publishListing(conn) // durably queued, not yet delivered
	x.dates = original
	x.service.Now = clock
	x.refreshMFA()
	org := x.owner.registered.OrganisationID
	p := x.policy("AUTOPILOT_WITH_LIMITS", nil)
	a := x.activate(p, "AUTOPILOT_WITH_LIMITS", rmsTestLimits())
	x.process()
	run := x.runs(a.ID)[0]
	if run.Stage != "APPLIED" {
		t.Fatalf("run %+v", run)
	}
	var state string
	if e := x.db.Pool.QueryRow(t.Context(), `SELECT result->>'state' FROM rms_automation_jobs WHERE recommendation_id=$1 AND kind='RECONCILE_PUBLICATION'`, *run.RecommendationID).Scan(&state); e != nil || state != "UNKNOWN" {
		t.Fatalf("pending delivery must be UNKNOWN, got %q %v", state, e)
	}
	// The provider then times out after a possible commit: the outcome is unknown.
	if _, e := x.db.Pool.Exec(t.Context(), `INSERT INTO channel_sync_jobs(id,organisation_id,property_id,connection_id,kind,canonical_version,payload,payload_hash,idempotency_key,actor_id,state,last_error) VALUES($1,$2,$3,$4,'ARI',1,'{}',$5,$6,$7,'QUARANTINED','provider timeout after commit; outcome unknown')`, ids.New(), org, x.property.ID, conn.ID, strings.Repeat("b", 64), "rms-test-unknown-"+ids.New().String(), x.owner.registered.AccountID); e != nil {
		t.Fatal(e)
	}
	if _, e := x.db.Pool.Exec(t.Context(), `UPDATE rms_automation_jobs SET available_at=$2,version=version+1 WHERE recommendation_id=$1 AND kind='RECONCILE_PUBLICATION'`, *run.RecommendationID, x.service.Now()); e != nil {
		t.Fatal(e)
	}
	x.process()
	var jobState string
	if e := x.db.Pool.QueryRow(t.Context(), `SELECT state,result->>'state' FROM rms_automation_jobs WHERE recommendation_id=$1 AND kind='RECONCILE_PUBLICATION'`, *run.RecommendationID).Scan(&jobState, &state); e != nil || state != "UNKNOWN" || jobState != "QUEUED" {
		t.Fatalf("unknown outcome must keep reconciling: %s/%s %v", jobState, state, e)
	}
	if x.count(`SELECT count(*) FROM rms_monitoring_findings WHERE kind='PUBLICATION_UNKNOWN' AND recommendation_id=$1 AND state='OPEN'`, *run.RecommendationID) != 1 {
		t.Fatal("unknown external outcome was not surfaced")
	}
	if x.count(`SELECT count(*) FROM pricing_decisions WHERE recommendation_id=$1 AND (evidence->>'external_delivery_confirmed')::boolean`, *run.RecommendationID) != 0 {
		t.Fatal("external delivery was claimed")
	}
}
