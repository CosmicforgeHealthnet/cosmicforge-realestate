package integration

import (
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"testing"
)

func checkMaintenanceRework(t *testing.T, c *commercialHarness, art *partner, pa, order businesshttp.OpsRecord, actor, other ids.ID) (businesshttp.OpsRecord, ids.ID) {
	t.Helper()
	base := "/work-orders/" + order.ID.String() + "/provider-assignments"
	correction := businesshttp.OpsRecordCreate{Kind: "ARTISAN", Title: "Replace remaining seal", CounterpartyReference: businesshttp.PartnerReference(platform.ArtisanService, actor), Reason: "Inspection failed", Attributes: map[string]any{"scope_of_work": "Replace inlet seal", "rework_of": pa.ID.String()}}
	c.must(c.owner, "POST", base, correction, 409)
	order = opsMove(c, c.owner, "/work-orders", order, businesshttp.OpsRecordTransition{Action: "REWORK", EvidenceRefs: evidence()}, 200)
	wrong := correction
	wrong.CounterpartyReference = businesshttp.PartnerReference(platform.ArtisanService, other)
	c.must(c.owner, "POST", base, wrong, 409)
	wrong = correction
	wrong.Attributes = map[string]any{"rework_of": ids.New().String()}
	c.must(c.owner, "POST", base, wrong, 409)
	wrong = correction
	amount := int64(10000)
	wrong.AmountMinor, wrong.Currency = &amount, "NGN"
	c.must(c.owner, "POST", base, wrong, 409)
	task := opsRec(c, c.owner, "POST", base, correction, 201)
	if _, err := c.db.Pool.Exec(t.Context(), "DELETE FROM business_maintenance_rework WHERE assignment_id=$1", task.ID); err == nil {
		t.Fatal("rework receipt erased")
	}
	order = opsMove(c, c.owner, "/work-orders", order, businesshttp.OpsRecordTransition{Action: "START"}, 200)
	opsMove(c, c.owner, "/work-orders", order, businesshttp.OpsRecordTransition{Action: "COMPLETE", EvidenceRefs: evidence()}, 409)
	path := "/partner-records/provider_assignment/" + task.ID.String() + "/transitions"
	accept := businesshttp.PartnerTransition{AccountID: actor, Action: "RECORD_ACCEPTANCE", ExternalReference: "artisan-wr-2", Reason: "Rework accepted"}
	art.post(path, accept, 200)
	art.post(path, businesshttp.PartnerTransition{AccountID: actor, Action: "RECORD_ARRIVAL", EvidenceRefs: evidence(), Reason: "Check inlet"}, 200)
	art.post(path, businesshttp.PartnerTransition{AccountID: actor, Action: "RECORD_COMPLETION", EvidenceRefs: evidence(), Reason: "Inlet confirmed", Attributes: map[string]any{"warranty_days": 0}}, 200)
	order = opsMove(c, c.owner, "/work-orders", order, businesshttp.OpsRecordTransition{Action: "COMPLETE", EvidenceRefs: evidence()}, 200)
	return order, task.ID
}
