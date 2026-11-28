package integration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/approvals"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func commandDigest(action string, assignment ids.ID, payload map[string]any) string {
	raw, _ := json.Marshal(map[string]any{"action": action, "assignment_id": assignment.String(), "payload": payload})
	var generic any
	_ = json.Unmarshal(raw, &generic)
	canonical, _ := json.Marshal(generic)
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// TestBusinessDelegatedCommandsReAuthorizedAtTheSource covers the Business
// side of PM-05: the signed receiver re-authorizes each command against the
// live manager_assignment naming the manager account (state, term, property,
// delegated capability); one receipt per command id (replay, reuse refused,
// refusals read back); unimplemented actions refused explicitly; digest-bound
// approval requests decided only by organisation staff with recent MFA; and
// revocation stops commands at once.
func TestBusinessDelegatedCommandsReAuthorizedAtTheSource(t *testing.T) {
	c := newCommercialHTTP(t)
	mgr, other := ids.New(), ids.New()
	ends := time.Now().UTC().Add(72 * time.Hour)
	a := opsRec(c, c.owner, "POST", "/manager-assignments", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, Kind: "PROPERTY_MANAGER", Title: "Managed letting",
		CounterpartyReference: businesshttp.PartnerReference(platform.PropertyManagerService, mgr), EndsAt: &ends,
		Attributes: map[string]any{"capabilities": []string{"maintenance:write", "listings:read"}, "mandate_reference": "pm-agreement-1"}, Reason: "Appoint the manager"}, 201)
	approval := c.approval(approvals.ActionExternalManagerAccess, "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": a.ID, "action": "ACTIVATE", "version": a.Version})
	a = opsMove(c, c.owner, "/manager-assignments", a, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: []ids.ID{ids.New()}}, 200)
	token, err := c.supplySigner(platform.PropertyManagerService).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
	if err != nil {
		t.Fatal(err)
	}
	auth := map[string]string{"Authorization": "Bearer " + token}
	envelope := func(account ids.ID, action, capability string, payload map[string]any) map[string]any {
		return map[string]any{"command_id": ids.New(), "account_id": account, "assignment_id": a.ID, "property_id": c.property.ID, "action": action, "capability": capability,
			"payload": payload, "digest": commandDigest(action, a.ID, payload), "performed_by": ids.New()}
	}
	send := func(body map[string]any) (int, []byte) {
		return c.rootCall("/internal/v1/business-supply/delegated-commands", body, auth)
	}
	expect := func(body map[string]any, status int, code string) []byte {
		t.Helper()
		got, raw := send(body)
		if got != status || code != "" && commercialErrorCode(raw) != code {
			t.Fatalf("%v: got %d %s", body["action"], got, raw)
		}
		return raw
	}

	leak := envelope(mgr, "MAINTENANCE_CREATE", "maintenance:write", map[string]any{"kind": "CORRECTIVE", "title": "Lift stuck on floor 3"})
	rc := commercialData[businesshttp.ManagerCommandReceipt](t, expect(leak, 201, ""))
	var record businesshttp.OpsRecord
	_ = json.Unmarshal(rc.Result, &record)
	if rc.State != "COMMITTED" || record.State != "OPEN" || record.Kind != "CORRECTIVE" || pmCount(c, `SELECT count(*) FROM maintenance_requests WHERE id=$1 AND external_reference=$2`, record.ID, "pm-command:"+leak["command_id"].(ids.ID).String()) != 1 {
		t.Fatalf("maintenance committed %+v", rc)
	}
	expect(leak, 201, "") // a resend replays the receipt
	if n := pmCount(c, `SELECT count(*) FROM maintenance_requests WHERE property_id=$1`, c.property.ID); n != 1 {
		t.Fatalf("applied once, got %d", n)
	}
	reused := envelope(mgr, "MAINTENANCE_CREATE", "maintenance:write", map[string]any{"kind": "SAFETY", "title": "Different"})
	reused["command_id"] = leak["command_id"]
	expect(reused, 409, "COMMAND_ID_REUSED")
	forged := envelope(mgr, "MAINTENANCE_CREATE", "maintenance:write", map[string]any{"kind": "CORRECTIVE", "title": "Forged"})
	forged["digest"] = commandDigest("MAINTENANCE_CREATE", a.ID, map[string]any{"title": "Other"})
	expect(forged, 400, "")
	expect(envelope(other, "MAINTENANCE_CREATE", "maintenance:write", map[string]any{"kind": "CORRECTIVE", "title": "Not my delegation"}), 404, "")
	expect(envelope(mgr, "HOTEL_ROOM_ASSIGN", "pms:write", map[string]any{"room_id": ids.New().String()}), 422, "ACTION_NOT_SUPPORTED_BY_SOURCE")
	wrongCap := envelope(mgr, "MAINTENANCE_CREATE", "listings:read", map[string]any{"kind": "CORRECTIVE", "title": "Wrong capability"})
	expect(wrongCap, 403, "")
	status, raw := c.rootGet("/internal/v1/business-supply/delegated-commands/"+wrongCap["command_id"].(ids.ID).String()+"?account_id="+mgr.String(), auth)
	if status != 200 || commercialData[businesshttp.ManagerCommandReceipt](t, raw).State != "DENIED" {
		t.Fatalf("refusal read back %d %s", status, raw)
	}
	if status, _ = c.rootGet("/internal/v1/business-supply/delegated-commands/"+wrongCap["command_id"].(ids.ID).String()+"?account_id="+other.String(), auth); status != 404 {
		t.Fatalf("another manager's receipt: %d", status)
	}
	artisan, _ := c.supplySigner(platform.ArtisanService).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
	if status, _ = c.rootCall("/internal/v1/business-supply/delegated-commands", leak, map[string]string{"Authorization": "Bearer " + artisan}); status != 403 {
		t.Fatalf("caller allow-list: %d", status)
	}

	// Approval requests: created by the manager, decided by organisation staff.
	payload := map[string]any{"amount_minor": 2500000, "currency": "NGN", "work": "Replace lift motor"}
	approvalID := ids.New()
	status, raw = c.rootCall("/internal/v1/business-supply/manager-approval-requests", map[string]any{"approval_request_id": approvalID, "account_id": mgr, "assignment_id": a.ID,
		"property_id": c.property.ID, "action": "MAINTENANCE_APPROVE", "payload": payload, "digest": commandDigest("MAINTENANCE_APPROVE", a.ID, payload), "amount_minor": 2500000,
		"currency": "NGN", "summary": "Lift motor replacement above my limit"}, auth)
	if status != 201 || commercialData[businesshttp.ManagerApprovalRequest](t, raw).State != "PENDING" {
		t.Fatalf("approval request %d %s", status, raw)
	}
	list := commercialData[struct {
		Items []businesshttp.ManagerApprovalRequest `json:"items"`
	}](t, c.must(c.owner, "GET", "/manager-approval-requests?property_id="+c.property.ID.String(), nil, 200))
	if len(list.Items) != 1 || list.Items[0].AmountMinor == nil || *list.Items[0].AmountMinor != 2500000 {
		t.Fatalf("organisation sees it %+v", list)
	}
	decided := commercialData[businesshttp.ManagerApprovalRequest](t, c.must(c.owner, "POST", "/manager-approval-requests/"+approvalID.String()+"/decision",
		businesshttp.ManagerApprovalDecision{Decision: "APPROVE", Version: list.Items[0].Version}, 200))
	if decided.State != "APPROVED" {
		t.Fatal(decided.State)
	}
	c.must(c.owner, "POST", "/manager-approval-requests/"+approvalID.String()+"/decision", businesshttp.ManagerApprovalDecision{Decision: "REJECT", Version: decided.Version}, 409)
	status, raw = c.rootGet("/internal/v1/business-supply/manager-approval-requests/"+approvalID.String()+"?account_id="+mgr.String(), auth)
	if status != 200 || commercialData[businesshttp.ManagerApprovalRequest](t, raw).State != "APPROVED" {
		t.Fatalf("manager readback %d %s", status, raw)
	}

	// Revocation stops commands at once.
	current := commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", "/manager-assignments/"+a.ID.String(), nil, 200)).Record
	c.must(c.owner, "POST", "/manager-assignments/"+a.ID.String()+"/revoke", businesshttp.OpsRecordTransition{Version: current.Version, Reason: "Mandate ended"}, 200)
	expect(envelope(mgr, "MAINTENANCE_CREATE", "maintenance:write", map[string]any{"kind": "CORRECTIVE", "title": "After revocation"}), 403, "")
}

func commercialErrorCode(raw []byte) string {
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &body)
	return body.Error.Code
}

// TestBusinessDelegatedResidentialCommands covers the Business side of
// PM-07: residential commands run the governed transitions with the same
// rules as staff (allowed states, references), a recommendation is recorded
// without deciding, and the decision needs an organisation approval of the
// exact digest, consumed by one command.
func TestBusinessDelegatedResidentialCommands(t *testing.T) {
	c := newCommercialHTTP(t)
	mgr := ids.New()
	ends := time.Now().UTC().Add(72 * time.Hour)
	a := opsRec(c, c.owner, "POST", "/manager-assignments", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, Kind: "PROPERTY_MANAGER", Title: "Managed letting",
		CounterpartyReference: businesshttp.PartnerReference(platform.PropertyManagerService, mgr), EndsAt: &ends,
		Attributes: map[string]any{"capabilities": []string{"residential:write"}, "mandate_reference": "pm-agreement-7"}, Reason: "Appoint the manager"}, 201)
	approval := c.approval(approvals.ActionExternalManagerAccess, "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": a.ID, "action": "ACTIVATE", "version": a.Version})
	a = opsMove(c, c.owner, "/manager-assignments", a, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: []ids.ID{ids.New()}}, 200)
	token, err := c.supplySigner(platform.PropertyManagerService).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
	if err != nil {
		t.Fatal(err)
	}
	auth := map[string]string{"Authorization": "Bearer " + token}
	app := opsRec(c, c.owner, "POST", "/rental-applications", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, SubjectID: &c.unit.ID, Kind: "RESIDENTIAL_LONG_TERM", Title: "Applicant Ade",
		CounterpartyReference: "applicant:ade", Reason: "Application received"}, 201)
	send := func(action string, payload map[string]any, approval *ids.ID) (int, []byte) {
		body := map[string]any{"command_id": ids.New(), "account_id": mgr, "assignment_id": a.ID, "property_id": c.property.ID, "action": action, "capability": "residential:write",
			"payload": payload, "digest": commandDigest(action, a.ID, payload)}
		if approval != nil {
			body["approval_request_id"] = *approval
		}
		return c.rootCall("/internal/v1/business-supply/delegated-commands", body, auth)
	}
	state := func() string {
		var s string
		if err := c.db.Pool.QueryRow(t.Context(), `SELECT state FROM rental_applications WHERE id=$1`, app.ID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if st, raw := send("APPLICATION_REVIEW", map[string]any{"application_id": app.ID.String()}, nil); st != 201 || state() != "SCREENING" {
		t.Fatalf("review %d %s", st, raw)
	}
	if st, raw := send("APPLICATION_RECOMMEND", map[string]any{"application_id": app.ID.String(), "criterion": "income", "outcome": "MEETS"}, nil); st != 201 ||
		pmCount(c, `SELECT count(*) FROM rental_applications WHERE id=$1 AND attributes->'manager_recommendation'->>'outcome'='MEETS' AND state='SCREENING'`, app.ID) != 1 {
		t.Fatalf("recommendation %d %s", st, raw)
	}
	decide := map[string]any{"application_id": app.ID.String(), "decision": "APPROVE"}
	if st, raw := send("APPLICATION_DECIDE", decide, nil); st != 409 || commercialErrorCode(raw) != "APPROVAL_REQUIRED" {
		t.Fatalf("approval required %d %s", st, raw)
	}
	approvalID := ids.New()
	st, raw := c.rootCall("/internal/v1/business-supply/manager-approval-requests", map[string]any{"approval_request_id": approvalID, "account_id": mgr, "assignment_id": a.ID,
		"property_id": c.property.ID, "action": "APPLICATION_DECIDE", "payload": decide, "digest": commandDigest("APPLICATION_DECIDE", a.ID, decide), "summary": "Approve applicant Ade"}, auth)
	if st != 201 {
		t.Fatalf("approval request %d %s", st, raw)
	}
	c.must(c.owner, "POST", "/manager-approval-requests/"+approvalID.String()+"/decision", businesshttp.ManagerApprovalDecision{Decision: "APPROVE", Version: 1}, 200)
	if st, raw := send("APPLICATION_DECIDE", decide, &approvalID); st != 201 || state() != "APPROVED" {
		t.Fatalf("approved decision %d %s", st, raw)
	}
	if st, raw := send("APPLICATION_DECIDE", map[string]any{"application_id": app.ID.String(), "decision": "APPROVE"}, &approvalID); st != 409 || commercialErrorCode(raw) != "APPROVAL_NOT_APPROVED" {
		t.Fatalf("an approval is used once: %d %s", st, raw)
	}
}
