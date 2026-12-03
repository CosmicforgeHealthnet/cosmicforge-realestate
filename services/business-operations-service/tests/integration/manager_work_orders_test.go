package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/approvals"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestBusinessDelegatedWorkOrders covers the Business side of PM-08
// maintenance (S11-04): on a work order of its property the manager
// requests quotes, recommends a vendor quote (advice), assigns the approved
// work, completes it with evidence and sends it back for rework, through
// the work-order lifecycle; approval and change orders (spend) stay with the
// organisation; the vendor quotes are readable for comparison.
func TestBusinessDelegatedWorkOrders(t *testing.T) {
	c := newCommercialHTTP(t)
	c.grant(c.approver, "maintenance:approve")
	c.grant(c.approver, "maintenance:write")
	c.grant(c.approver, "maintenance:read")
	mgr := ids.New()
	ends := time.Now().UTC().Add(72 * time.Hour)
	a := opsRec(c, c.owner, "POST", "/manager-assignments", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, Kind: "PROPERTY_MANAGER", Title: "Managed maintenance",
		CounterpartyReference: businesshttp.PartnerReference(platform.PropertyManagerService, mgr), EndsAt: &ends,
		Attributes: map[string]any{"capabilities": []string{"maintenance:write"}, "mandate_reference": "pm-maint-1"}, Reason: "Appoint the manager"}, 201)
	approval := c.approval(approvals.ActionExternalManagerAccess, "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": a.ID, "action": "ACTIVATE", "version": a.Version})
	a = opsMove(c, c.owner, "/manager-assignments", a, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: []ids.ID{ids.New()}}, 200)
	token, err := c.supplySigner(platform.PropertyManagerService).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
	if err != nil {
		t.Fatal(err)
	}
	auth := map[string]string{"Authorization": "Bearer " + token}
	send := func(action string, payload map[string]any) (int, []byte) {
		return c.rootCall("/internal/v1/business-supply/delegated-commands", map[string]any{"command_id": ids.New(), "account_id": mgr, "assignment_id": a.ID, "property_id": c.property.ID,
			"action": action, "capability": "maintenance:write", "payload": payload, "digest": commandDigest(action, a.ID, payload)}, auth)
	}
	state := func(id ids.ID) string { return opsState(c, "work_orders", id) }
	expect := func(action string, payload map[string]any, status int, code string) {
		t.Helper()
		if st, raw := send(action, payload); st != status || code != "" && commercialErrorCode(raw) != code {
			t.Fatalf("%s: want %d %s, got %d %s", action, status, code, st, raw)
		}
	}
	wo := opsRec(c, c.owner, "POST", "/work-orders", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, SubjectID: &c.unit.ID, Kind: "REPAIR", Title: "Replace water heater", Attributes: map[string]any{"warranty_days": 30}, Reason: "Guest report"}, 201)
	expect("MAINTENANCE_QUOTE_REQUEST", map[string]any{"request_id": wo.ID.String()}, 201, "")
	if state(wo.ID) != "QUOTE_REQUESTED" {
		t.Fatal(state(wo.ID))
	}
	quote := opsRec(c, c.owner, "POST", "/work-orders/"+wo.ID.String()+"/quotes", businesshttp.OpsRecordCreate{Kind: "FIXED_PRICE", Title: "Heater replacement quote", CounterpartyReference: "vendor:heatco", Reason: "Vendor quote"}, 201)
	qp := "/work-orders/" + wo.ID.String() + "/quotes"
	quote = opsMove(c, c.owner, qp, quote, businesshttp.OpsRecordTransition{Action: "RECORD_QUOTE", AmountMinor: ptr64(85000), Currency: "NGN", ExternalReference: "vendor-quote-1", EvidenceRefs: []ids.ID{ids.New()}}, 200)
	expect("MAINTENANCE_QUOTE_RECOMMEND", map[string]any{"request_id": wo.ID.String(), "quote_id": quote.ID.String(), "note": "Best warranty"}, 201, "")
	opsMove(c, c.approver, qp, quote, businesshttp.OpsRecordTransition{Action: "ACCEPT"}, 200)
	expect("MAINTENANCE_QUOTE_RECOMMEND", map[string]any{"request_id": wo.ID.String(), "quote_id": ids.New().String()}, 404, "")
	cur := commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/work-orders/"+wo.ID.String(), nil, 200)).Record
	amount := int64(85000)
	cur = opsMove(c, c.owner, "/work-orders", cur, businesshttp.OpsRecordTransition{Action: "RECORD_QUOTE", AmountMinor: &amount, Currency: "NGN", ExternalReference: "vendor-quote-1", EvidenceRefs: []ids.ID{ids.New()}}, 200)
	expect("MAINTENANCE_APPROVE", map[string]any{"request_id": wo.ID.String()}, 422, "ACTION_RESERVED_TO_ORGANISATION")
	expect("MAINTENANCE_CHANGE_ORDER", map[string]any{"request_id": wo.ID.String(), "amount_minor": 10000, "currency": "NGN", "reason": "Extra valve"}, 422, "ACTION_RESERVED_TO_ORGANISATION")
	woApproval := c.approval("COMMERCIAL_WORK_ORDER", "maintenance:approve", "", &amount, "NGN", map[string]any{"domain": "work_order", "record_id": cur.ID, "action": "APPROVE", "version": cur.Version})
	opsRec(c, c.owner, "POST", "/work-orders/"+cur.ID.String()+"/approve", businesshttp.OpsRecordTransition{Version: cur.Version, ApprovalID: woApproval, Reason: "Independently approved quote"}, 200)
	expect("MAINTENANCE_ASSIGN", map[string]any{"request_id": wo.ID.String(), "provider_id": ids.New().String()}, 201, "")
	cur = commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/work-orders/"+wo.ID.String(), nil, 200)).Record
	opsMove(c, c.owner, "/work-orders", cur, businesshttp.OpsRecordTransition{Action: "START"}, 200)
	expect("MAINTENANCE_COMPLETE", map[string]any{"request_id": wo.ID.String()}, 400, "")
	expect("MAINTENANCE_COMPLETE", map[string]any{"request_id": wo.ID.String(), "evidence_refs": []string{ids.New().String()}}, 201, "")
	expect("MAINTENANCE_REWORK", map[string]any{"request_id": wo.ID.String(), "evidence_refs": []string{ids.New().String()}}, 201, "")
	if state(wo.ID) != "REWORK" {
		t.Fatal(state(wo.ID))
	}
	st, raw := c.rootGet("/internal/v1/business-supply/manager-records/"+a.ID.String()+"?kind=vendor-quotes&account_id="+mgr.String(), auth)
	if items, _ := commercialData[map[string]any](t, raw)["items"].([]any); st != 200 || len(items) != 1 {
		t.Fatalf("vendor quotes for comparison %d %s", st, raw)
	}
}

func ptr64(v int64) *int64 { return &v }
