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

// TestBusinessDelegatedRenewalAndRecordReads covers the Business side of
// J08: on a live tenancy the manager offers renewed terms only with the
// organisation's approval of that exact offer (one live renewal per
// tenancy); activation (move-in) stays with the organisation; and the
// manager reads the property's tenancies and rent/deposit obligations live,
// with the payment states Business holds, under its delegation only.
func TestBusinessDelegatedRenewalAndRecordReads(t *testing.T) {
	a := newAnnexD(t)
	c := a.commercialHarness
	app := opsRec(c, c.owner, "POST", "/rental-applications", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, SubjectID: &c.unit.ID, Kind: "RESIDENTIAL_LONG_TERM", Title: "Application unit 101", CounterpartyReference: "applicant:ngozi", Reason: "Application received"}, 201)
	offerPath := "/rental-applications/" + app.ID.String() + "/offers"
	rent := int64(300000)
	expires := time.Now().UTC().Add(7 * 24 * time.Hour)
	app = opsMove(c, c.owner, "/rental-applications", app, businesshttp.OpsRecordTransition{Action: "SCREEN", ExternalReference: "screening-77"}, 200)
	opsMove(c, c.approver, "/rental-applications", app, businesshttp.OpsRecordTransition{Action: "APPROVE"}, 200)
	offer := opsRec(c, c.owner, "POST", offerPath, businesshttp.OpsRecordCreate{Kind: "STANDARD", Title: "Offer unit 101", AmountMinor: &rent, Currency: "NGN", EndsAt: &expires, Reason: "Make offer"}, 201)
	offer = opsMove(c, c.owner, offerPath, offer, businesshttp.OpsRecordTransition{Action: "ISSUE"}, 200)
	opsMove(c, c.owner, offerPath, offer, businesshttp.OpsRecordTransition{Action: "RECORD_ACCEPTANCE", EvidenceRefs: evidence()}, 200)
	start := time.Now().UTC().Add(-20 * 24 * time.Hour)
	end := start.AddDate(1, 0, 0)
	ten := opsRec(c, c.owner, "POST", "/tenancies", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, SubjectID: &c.unit.ID, Kind: "FIXED_TERM", Title: "Tenancy unit 101", CounterpartyReference: "tenant:ngozi", AmountMinor: &rent, Currency: "NGN", StartsAt: &start, EndsAt: &end, Attributes: map[string]any{"application_id": app.ID.String(), "offer_id": offer.ID.String(), "rent_frequency": "MONTHLY", "grace_days": 5}, Reason: "Tenancy from accepted offer"}, 201)
	ten = opsMove(c, c.owner, "/tenancies", ten, businesshttp.OpsRecordTransition{Action: "SEND_FOR_SIGNATURE"}, 200)
	activation := c.approval("COMMERCIAL_TENANCY", "residential:write", "", &rent, "NGN", map[string]any{"domain": "tenancy", "record_id": ten.ID, "action": "ACTIVATE", "version": ten.Version})
	signAgreement(c, ten.ID, "RESIDENTIAL_TENANCY", "tenant:ngozi")
	ten = opsMove(c, c.owner, "/tenancies", ten, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: activation, EvidenceRefs: evidence()}, 200)

	mgr := ids.New()
	ends := time.Now().UTC().Add(72 * time.Hour)
	as := opsRec(c, c.owner, "POST", "/manager-assignments", businesshttp.OpsRecordCreate{ScopeID: &c.property.ID, Kind: "PROPERTY_MANAGER", Title: "Managed letting",
		CounterpartyReference: businesshttp.PartnerReference(platform.PropertyManagerService, mgr), EndsAt: &ends,
		Attributes: map[string]any{"capabilities": []string{"residential:write"}, "mandate_reference": "pm-tenancy-1"}, Reason: "Appoint the manager"}, 201)
	approval := c.approval(approvals.ActionExternalManagerAccess, "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": as.ID, "action": "ACTIVATE", "version": as.Version})
	as = opsMove(c, c.owner, "/manager-assignments", as, businesshttp.OpsRecordTransition{Action: "ACTIVATE", ApprovalID: approval, EvidenceRefs: []ids.ID{ids.New()}}, 200)
	token, err := c.supplySigner(platform.PropertyManagerService).TokenFor(string(platform.BusinessOperationsService), serviceauth.Delegation{OrganizationID: c.owner.registered.OrganisationID})
	if err != nil {
		t.Fatal(err)
	}
	auth := map[string]string{"Authorization": "Bearer " + token}
	send := func(action string, payload map[string]any, approvalID *ids.ID) (int, []byte) {
		body := map[string]any{"command_id": ids.New(), "account_id": mgr, "assignment_id": as.ID, "property_id": c.property.ID, "action": action, "capability": "residential:write",
			"payload": payload, "digest": commandDigest(action, as.ID, payload)}
		if approvalID != nil {
			body["approval_request_id"] = *approvalID
		}
		return c.rootCall("/internal/v1/business-supply/delegated-commands", body, auth)
	}
	if st, raw := send("TENANCY_MOVE_IN", map[string]any{"tenancy_id": ten.ID.String()}, nil); st != 422 || commercialErrorCode(raw) != "ACTION_RESERVED_TO_ORGANISATION" {
		t.Fatalf("activation stays with the organisation: %d %s", st, raw)
	}
	renew := map[string]any{"tenancy_id": ten.ID.String(), "amount_minor": 330000, "currency": "NGN", "ends_at": time.Now().UTC().Add(14 * 24 * time.Hour).Format(time.RFC3339), "terms": "12 months at the reviewed rent"}
	if st, raw := send("TENANCY_RENEW", renew, nil); st != 409 || commercialErrorCode(raw) != "APPROVAL_REQUIRED" {
		t.Fatalf("a renewal offer needs the organisation's approval: %d %s", st, raw)
	}
	approvalID := ids.New()
	if st, raw := c.rootCall("/internal/v1/business-supply/manager-approval-requests", map[string]any{"approval_request_id": approvalID, "account_id": mgr, "assignment_id": as.ID,
		"property_id": c.property.ID, "action": "TENANCY_RENEW", "payload": renew, "digest": commandDigest("TENANCY_RENEW", as.ID, renew), "amount_minor": 330000, "currency": "NGN",
		"summary": "Renew at 330,000 for 12 months"}, auth); st != 201 {
		t.Fatalf("approval request %d %s", st, raw)
	}
	// A second request the manager withdraws: the organisation can no longer decide it.
	spare := ids.New()
	spareOffer := map[string]any{"tenancy_id": ten.ID.String(), "amount_minor": 340000, "currency": "NGN", "ends_at": time.Now().UTC().Add(14 * 24 * time.Hour).Format(time.RFC3339), "terms": "An alternative offer"}
	if st, raw := c.rootCall("/internal/v1/business-supply/manager-approval-requests", map[string]any{"approval_request_id": spare, "account_id": mgr, "assignment_id": as.ID,
		"property_id": c.property.ID, "action": "TENANCY_RENEW", "payload": spareOffer, "digest": commandDigest("TENANCY_RENEW", as.ID, spareOffer), "summary": "Alternative renewal"}, auth); st != 201 {
		t.Fatalf("spare approval request %d %s", st, raw)
	}
	withdraw := func(id ids.ID, account ids.ID) (int, []byte) {
		return c.rootCall("/internal/v1/business-supply/manager-approval-requests/"+id.String()+"/withdraw", map[string]any{"account_id": account, "reason": "Superseded"}, auth)
	}
	if st, raw := withdraw(spare, ids.New()); st != 404 {
		t.Fatalf("another manager withdrew the request: %d %s", st, raw)
	}
	for range 2 {
		if st, raw := withdraw(spare, mgr); st != 200 || commercialData[businesshttp.ManagerApprovalRequest](t, raw).State != "WITHDRAWN" {
			t.Fatalf("withdrawal %d %s", st, raw)
		}
	}
	c.must(c.owner, "POST", "/manager-approval-requests/"+spare.String()+"/decision", businesshttp.ManagerApprovalDecision{Decision: "APPROVE", Version: 2}, 409)
	c.must(c.owner, "POST", "/manager-approval-requests/"+approvalID.String()+"/decision", businesshttp.ManagerApprovalDecision{Decision: "APPROVE", Version: 1}, 200)
	if st, raw := withdraw(approvalID, mgr); st != 409 || commercialErrorCode(raw) != "APPROVAL_DECIDED" {
		t.Fatalf("an approved request cannot be withdrawn: %d %s", st, raw)
	}
	st, raw := send("TENANCY_RENEW", renew, &approvalID)
	rc := commercialData[businesshttp.ManagerCommandReceipt](t, raw)
	if st != 201 || rc.State != "COMMITTED" || pmCount(c, `SELECT count(*) FROM renewal_cases WHERE subject_id=$1 AND state='OFFERED' AND amount_minor=330000`, ten.ID) != 1 {
		t.Fatalf("renewal offered %d %s", st, raw)
	}

	// The manager prepares a draft agreement for the tenancy (issuing and
	// signing stay with the organisation's agreement lifecycle).
	if st, raw := send("AGREEMENT_PREPARE", map[string]any{"tenancy_id": ten.ID.String(), "agreement_kind": "AMENDMENT", "title": "Pet clause amendment"}, nil); st != 201 ||
		pmCount(c, `SELECT count(*) FROM agreements WHERE subject_id=$1 AND state='DRAFT' AND kind='AMENDMENT'`, ten.ID) != 1 {
		t.Fatalf("draft agreement %d %s", st, raw)
	}

	read := func(kind, account string) (int, []any) {
		st, raw := c.rootGet("/internal/v1/business-supply/manager-records/"+as.ID.String()+"?kind="+kind+"&account_id="+account, auth)
		out := commercialData[map[string]any](t, raw)
		items, _ := out["items"].([]any)
		return st, items
	}
	if st, items := read("tenancies", mgr.String()); st != 200 || len(items) != 1 {
		t.Fatalf("tenancies %d %v", st, items)
	}
	if st, _ := read("rent-obligations", mgr.String()); st != 200 {
		t.Fatalf("rent obligations %d", st)
	}
	if st, _ := read("maintenance", mgr.String()); st != 403 {
		t.Fatalf("a kind the delegation does not grant: %d", st)
	}
	if st, _ := read("tenancies", ids.New().String()); st != 404 {
		t.Fatalf("another manager: %d", st)
	}
}
