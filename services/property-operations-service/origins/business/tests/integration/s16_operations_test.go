package integration

import (
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"io"
	"net/http"
	"testing"
)

func opsRec(c *commercialHarness, u *businessUser, method, path string, body any, status int) businesshttp.OpsRecord {
	c.t.Helper()
	return commercialData[businesshttp.OpsRecord](c.t, c.must(u, method, path, body, status))
}

func opsMove(c *commercialHarness, u *businessUser, path string, rec businesshttp.OpsRecord, cmd businesshttp.OpsRecordTransition, status int) businesshttp.OpsRecord {
	c.t.Helper()
	cmd.Version = rec.Version
	if cmd.Reason == "" {
		cmd.Reason = "Governed operational transition"
	}
	if status != 200 {
		c.must(u, "POST", path+"/"+rec.ID.String()+"/transitions", cmd, status)
		return rec
	}
	return opsRec(c, u, "POST", path+"/"+rec.ID.String()+"/transitions", cmd, 200)
}

func TestBusinessHousekeepingRoomReadyGateInspectionSeparationAndMaintenanceBlock(t *testing.T) {
	c := newCommercialHTTP(t)
	cleaner := c.user()
	c.join(cleaner, c.owner, []string{"housekeeping:read", "housekeeping:write"})
	c.grant(c.approver, "room_status:inspect")
	c.grant(c.approver, "housekeeping:write")
	c.grant(c.approver, "housekeeping:read")
	task := opsRec(c, c.owner, "POST", "/housekeeping/tasks", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, SubjectID: &c.unit.ID, Kind: "TURNOVER", Title: "Turnover apartment 101", Reason: "Checkout turnover"}, 201)
	c.must(c.owner, "POST", "/housekeeping/tasks", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, SubjectID: &c.unit.ID, Kind: "TURNOVER", Title: "Duplicate live task", Reason: "Duplicate"}, 409)
	task = opsMove(c, c.owner, "/housekeeping/tasks", task, businesshttp.OpsRecordTransition{Action: "ASSIGN", AssigneeID: &cleaner.registered.AccountID}, 200)
	task = opsMove(c, cleaner, "/housekeeping/tasks", task, businesshttp.OpsRecordTransition{Action: "START"}, 200)
	opsMove(c, cleaner, "/housekeeping/tasks", task, businesshttp.OpsRecordTransition{Action: "SUBMIT_INSPECTION"}, 400)
	task = opsMove(c, cleaner, "/housekeeping/tasks", task, businesshttp.OpsRecordTransition{Action: "SUBMIT_INSPECTION", EvidenceRefs: []ids.ID{ids.New()}}, 200)
	opsMove(c, cleaner, "/housekeeping/tasks", task, businesshttp.OpsRecordTransition{Action: "PASS"}, 403)
	// A room-blocking work order prevents release.
	wo := opsRec(c, c.owner, "POST", "/work-orders", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, SubjectID: &c.unit.ID, Kind: "REPAIR", Title: "Leaking tap", Attributes: map[string]any{"blocks_room": true, "warranty_days": 0}, Reason: "Found during cleaning"}, 201)
	opsMove(c, c.approver, "/housekeeping/tasks", task, businesshttp.OpsRecordTransition{Action: "PASS"}, 409)
	opsMove(c, c.owner, "/work-orders", wo, businesshttp.OpsRecordTransition{Action: "CANCEL"}, 200)
	task = opsMove(c, c.approver, "/housekeeping/tasks", task, businesshttp.OpsRecordTransition{Action: "PASS"}, 200)
	if task.State != "DONE" || task.ClosedAt == nil {
		t.Fatalf("task %+v", task)
	}
	if _, err := c.db.Pool.Exec(t.Context(), `UPDATE housekeeping_tasks SET state='PLANNED',version=version+1 WHERE id=$1`, task.ID); err == nil {
		t.Fatal("terminal housekeeping task reopened")
	}
	other := c.user()
	if status, _ := c.call(other, "GET", "/housekeeping/tasks/"+task.ID.String(), nil, nil); status != 403 && status != 404 {
		t.Fatalf("cross-tenant %d", status)
	}
}

func TestBusinessWorkOrderQuoteApprovalEvidenceVerificationAndWarrantyRework(t *testing.T) {
	c := newCommercialHTTP(t)
	c.grant(c.approver, "maintenance:approve")
	c.grant(c.approver, "maintenance:write")
	c.grant(c.approver, "maintenance:read")
	wo := opsRec(c, c.owner, "POST", "/work-orders", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, SubjectID: &c.unit.ID, Kind: "REPAIR", Title: "Replace water heater", Attributes: map[string]any{"warranty_days": 30}, Reason: "Guest report"}, 201)
	wo = opsMove(c, c.owner, "/work-orders", wo, businesshttp.OpsRecordTransition{Action: "REQUEST_QUOTE", ExternalReference: "artisan-request-77"}, 200)
	amount := int64(85000)
	wo = opsMove(c, c.owner, "/work-orders", wo, businesshttp.OpsRecordTransition{Action: "RECORD_QUOTE", AmountMinor: &amount, Currency: "NGN", ExternalReference: "artisan-quote-77", EvidenceRefs: []ids.ID{ids.New()}}, 200)
	c.must(c.owner, "POST", "/work-orders/"+wo.ID.String()+"/approve", businesshttp.OpsRecordTransition{Version: wo.Version, Reason: "Approve without independent approval"}, 403)
	approval := c.approval("COMMERCIAL_WORK_ORDER", "maintenance:approve", "", &amount, "NGN", map[string]any{"domain": "work_order", "record_id": wo.ID, "action": "APPROVE", "version": wo.Version})
	wo = opsRec(c, c.owner, "POST", "/work-orders/"+wo.ID.String()+"/approve", businesshttp.OpsRecordTransition{Version: wo.Version, ApprovalID: approval, Reason: "Independently approved quote"}, 200)
	wo = opsMove(c, c.owner, "/work-orders", wo, businesshttp.OpsRecordTransition{Action: "ASSIGN", ExternalReference: "artisan-job-77"}, 200)
	wo = opsMove(c, c.owner, "/work-orders", wo, businesshttp.OpsRecordTransition{Action: "START"}, 200)
	wo = opsMove(c, c.owner, "/work-orders", wo, businesshttp.OpsRecordTransition{Action: "COMPLETE", EvidenceRefs: []ids.ID{ids.New()}}, 200)
	opsMove(c, c.owner, "/work-orders", wo, businesshttp.OpsRecordTransition{Action: "VERIFY", EvidenceRefs: []ids.ID{ids.New()}}, 403)
	wo = opsMove(c, c.approver, "/work-orders", wo, businesshttp.OpsRecordTransition{Action: "VERIFY", EvidenceRefs: []ids.ID{ids.New()}}, 200)
	wo = opsMove(c, c.owner, "/work-orders", wo, businesshttp.OpsRecordTransition{Action: "REWORK", EvidenceRefs: []ids.ID{ids.New()}}, 200)
	if wo.State != "REWORK" {
		t.Fatal(wo.State)
	}
	var events int
	if err := c.db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM outbox_events WHERE event_type='maintenance.work_order.updated.v1' AND aggregate_id=$1`, wo.ID).Scan(&events); err != nil || events < 8 {
		t.Fatalf("work order events %d %v", events, err)
	}
}

func (c *commercialHarness) rootGet(path string, headers map[string]string) (int, []byte) {
	c.t.Helper()
	request, e := http.NewRequest("GET", c.server.URL+path, nil)
	if e != nil {
		c.t.Fatal(e)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, e := http.DefaultClient.Do(request)
	if e != nil {
		c.t.Fatal(e)
	}
	defer response.Body.Close()
	result, e := io.ReadAll(response.Body)
	if e != nil {
		c.t.Fatal(e)
	}
	return response.StatusCode, result
}
