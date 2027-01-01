package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestPMJ08BusinessTenancyRenewalRealProcess certifies the Business half of
// J08 with real processes (gateway, Business, property-manager, media,
// verification, notification): the organisation lets the unit (offer,
// tenancy, signed agreement, approved activation); the manager on the
// Business mandate cannot activate a move-in (reserved to the
// organisation), prepares a draft agreement amendment, offers renewed terms
// only with the organisation's approval of that exact offer, and reads the
// tenancy and its rent obligations live through property-manager-service.
func TestPMJ08BusinessTenancyRenewalRealProcess(t *testing.T) {
	p := startCrossPlatform(t)
	b := onboardBusiness(t, p)
	b.supplyBusiness()
	m := delegateToManager(t, p, b, "j08b@manager.cross", []string{"residential:write"})
	doc := func(name string) []ids.ID {
		return []ids.ID{p.upload(b.owner.access, "DOCUMENT", name+".pdf", "application/pdf", pdf(name), map[string]any{"document_type": "AGREEMENT"})}
	}

	// The organisation lets the unit.
	tenant := "tenant:" + ids.New().String()[24:]
	app := b.opsCreate(b.owner, "/rental-applications", map[string]any{"scope_id": b.property, "subject_id": b.unit, "kind": "RESIDENTIAL_LONG_TERM", "title": "Application unit 101",
		"counterparty_reference": tenant, "reason": "Application received"})
	app = b.opsMove(b.owner, "/rental-applications", app, map[string]any{"action": "SCREEN", "external_reference": "screening-j08"})
	b.opsMove(b.approver, "/rental-applications", app, map[string]any{"action": "APPROVE"})
	offerPath := "/rental-applications/" + app.ID.String() + "/offers"
	rent := int64(300000)
	offer := b.opsCreate(b.owner, offerPath, map[string]any{"kind": "STANDARD", "title": "Offer unit 101", "amount_minor": rent, "currency": "NGN", "ends_at": time.Now().UTC().Add(7 * 24 * time.Hour), "reason": "Make offer"})
	offer = b.opsMove(b.owner, offerPath, offer, map[string]any{"action": "ISSUE"})
	b.opsMove(b.owner, offerPath, offer, map[string]any{"action": "RECORD_ACCEPTANCE", "evidence_refs": doc("offer acceptance")})
	start := time.Now().UTC().Add(-20 * 24 * time.Hour)
	ten := b.opsCreate(b.owner, "/tenancies", map[string]any{"scope_id": b.property, "subject_id": b.unit, "kind": "FIXED_TERM", "title": "Tenancy unit 101", "counterparty_reference": tenant,
		"amount_minor": rent, "currency": "NGN", "starts_at": start, "ends_at": start.AddDate(1, 0, 0),
		"attributes": map[string]any{"application_id": app.ID.String(), "offer_id": offer.ID.String(), "rent_frequency": "MONTHLY", "grace_days": 5}, "reason": "Tenancy from accepted offer"})
	ten = b.opsMove(b.owner, "/tenancies", ten, map[string]any{"action": "SEND_FOR_SIGNATURE"})
	ag := b.opsCreate(b.owner, "/agreements", map[string]any{"scope_id": b.property, "subject_id": ten.ID, "kind": "RESIDENTIAL_TENANCY", "title": "Tenancy agreement", "counterparty_reference": tenant, "reason": "Draft agreement version"})
	ag = b.opsMove(b.owner, "/agreements", ag, map[string]any{"action": "ISSUE", "evidence_refs": doc("agreement")})
	b.opsMove(b.approver, "/agreements", ag, map[string]any{"action": "RECORD_SIGNATURE", "evidence_refs": doc("signatures"), "external_reference": "esign-j08"})
	approval := b.approval("COMMERCIAL_TENANCY", "residential:write", "", &rent, "NGN", map[string]any{"domain": "tenancy", "record_id": ten.ID, "action": "ACTIVATE", "version": ten.Version}, "PROPERTY", b.property)
	ten = b.opsMove(b.owner, "/tenancies", ten, map[string]any{"action": "ACTIVATE", "approval_id": approval, "evidence_refs": doc("activation")})
	if ten.State != "ACTIVE" {
		t.Fatalf("tenancy %+v", ten)
	}

	// Move-in activation stays with the organisation.
	if st, rc := m.command(t, "TENANCY_MOVE_IN", map[string]any{"tenancy_id": ten.ID.String()}, ""); st == 201 && rc.State == "COMMITTED" {
		t.Fatal("a manager activated a Business move-in")
	}
	// A draft amendment by the manager (issuing and signing stay with the organisation).
	m.committed(t, "AGREEMENT_PREPARE", map[string]any{"tenancy_id": ten.ID.String(), "agreement_kind": "AMENDMENT", "title": "Pet clause amendment"}, "")
	// Renewal only with the organisation's approval of the exact offer.
	renew := map[string]any{"tenancy_id": ten.ID.String(), "amount_minor": 330000, "currency": "NGN", "ends_at": time.Now().UTC().Add(14 * 24 * time.Hour).Format(time.RFC3339), "terms": "12 months at the reviewed rent"}
	m.stepUp(t) // a renewal offer is a step-up action
	if st, rc := m.command(t, "TENANCY_RENEW", renew, ""); st != 409 || rc.State == "COMMITTED" {
		t.Fatalf("a renewal offer without the organisation's approval: %d %+v", st, rc)
	}
	// A superseded request is withdrawn by the manager at Business first.
	var spare struct {
		ID ids.ID `json:"id"`
	}
	mustStatus(t, p.as(m.tok, "POST", "/api/v1/property-manager/approval-requests", map[string]any{"mandate_source": "BUSINESS", "mandate_id": m.mandate, "action": "TENANCY_RENEW",
		"payload": map[string]any{"tenancy_id": ten.ID.String(), "amount_minor": 340000, "currency": "NGN", "ends_at": time.Now().UTC().Add(14 * 24 * time.Hour).Format(time.RFC3339), "terms": "Alternative"},
		"summary": "Alternative renewal"}), 201).data(t, &spare)
	if r := p.as(m.tok, "POST", "/api/v1/property-manager/approval-requests/"+spare.ID.String()+"/cancel", map[string]any{"reason": "Superseded"}); r.status != 200 || !strings.Contains(string(r.body), `"WITHDRAWN"`) {
		t.Fatalf("withdrawal %d %s", r.status, r.body)
	}
	if r := b.call(b.owner, "GET", "/manager-approval-requests?property_id="+b.property.String(), nil); !strings.Contains(string(r.body), `"WITHDRAWN"`) {
		t.Fatalf("Business holds the withdrawal: %s", r.body)
	}
	approvalID := m.approved(t, "TENANCY_RENEW", renew, "Renew at 330,000 for 12 months")
	checkRenewalApproval(t, m, approvalID, renew, "APPROVED")
	altered := maps.Clone(renew)
	altered["amount_minor"] = 330001
	refused := p.as(m.tok, "POST", "/api/v1/property-manager/delegated-commands", map[string]any{
		"mandate_source": "BUSINESS", "mandate_id": m.mandate, "action": "TENANCY_RENEW", "payload": altered, "approval_request_id": approvalID,
	})
	if refused.status != 409 || !strings.Contains(string(refused.body), "APPROVAL_DIGEST_MISMATCH") {
		t.Fatalf("changed renewal amount was not rejected by digest: %d %s", refused.status, refused.body)
	}
	checkRenewalApproval(t, m, approvalID, renew, "APPROVED")
	offered := m.committed(t, "TENANCY_RENEW", renew, approvalID)
	renewalID, ok := offered["id"].(string)
	if !ok || renewalID == "" || offered["state"] != "OFFERED" {
		t.Fatalf("renewal not offered: %v", offered)
	}
	checkRenewalApproval(t, m, approvalID, renew, "USED")
	source := businessTenancyRecord(t, b, "/renewals/"+renewalID)
	if source.ID.String() != renewalID || source.State != "OFFERED" || source.Property != b.property || source.Subject != ten.ID ||
		source.Amount != 330000 || source.Currency != "NGN" || source.Attributes.Assignment != m.assignment.ID ||
		source.Attributes.Manager != m.id || source.Attributes.Command.IsZero() {
		t.Fatalf("source did not hold the approved delegated offer: %+v", source)
	}
	if r := b.call(b.owner, "GET", "/tenancies/"+ten.ID.String(), nil); r.status != 200 {
		t.Fatalf("tenancy read %d", r.status)
	}

	// The manager reads the tenancy and its rent obligations live through PM.
	q := "?mandate_source=BUSINESS&mandate_id=" + m.mandate.String()
	if r := p.as(m.tok, "GET", "/api/v1/property-manager/tenancies"+q, nil); r.status != 200 || !strings.Contains(string(r.body), ten.ID.String()) {
		t.Fatalf("manager reads the tenancy: %d %s", r.status, r.body)
	}
	checkBusinessRent(t, m, q, ten.ID, rent)
	if r := p.as(m.tok, "GET", "/api/v1/property-manager/maintenance"+q, nil); r.status != 403 && r.status != 404 {
		t.Fatalf("a record kind the delegation does not grant: %d", r.status)
	}
	cur := b.opsGet("/manager-assignments/" + m.assignment.ID.String())
	b.must(b.owner, "POST", "/manager-assignments/"+m.assignment.ID.String()+"/revoke", map[string]any{"version": cur.Version, "reason": "Tenancy management ended"}, 200)
	for _, kind := range []string{"tenancies", "rent-obligations"} {
		denied := p.as(m.tok, "GET", "/api/v1/property-manager/"+kind+q, nil)
		if (denied.status != 403 && denied.status != 404) || strings.Contains(string(denied.body), ten.ID.String()) {
			t.Fatalf("revoked mandate read %s: %d %s", kind, denied.status, denied.body)
		}
	}
}

func checkRenewalApproval(t *testing.T, m *businessManager, id string, payload map[string]any, want string) {
	t.Helper()
	// The wire payload contains only text and an integer amount. Hash the
	// exact action, Business assignment and submitted terms independently.
	raw, err := json.Marshal(map[string]any{"assignment_id": m.assignment.ID.String(), "action": "TENANCY_RENEW", "payload": payload})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	list := dataOf[struct {
		Items []map[string]any `json:"items"`
	}](t, m.b.must(m.b.owner, "GET", "/manager-approval-requests?property_id="+m.b.property.String(), nil, 200))
	for _, item := range list.Items {
		if item["id"] != id {
			continue
		}
		if item["action"] != "TENANCY_RENEW" || item["state"] != want || item["assignment_id"] != m.assignment.ID.String() ||
			item["property_id"] != m.b.property.String() || item["manager_account_id"] != m.id.String() || item["digest"] != hex.EncodeToString(sum[:]) {
			t.Fatalf("source approval did not bind the exact %s terms: %+v", want, item)
		}
		return
	}
	t.Fatalf("source omitted %s approval", want)
}

type tenancySourceRecord struct {
	ID         ids.ID `json:"id"`
	Property   ids.ID `json:"property_id"`
	Subject    ids.ID `json:"subject_id"`
	Kind       string `json:"kind"`
	State      string `json:"state"`
	Amount     int64  `json:"amount_minor"`
	Currency   string `json:"currency"`
	Attributes struct {
		Assignment ids.ID `json:"delegated_by_assignment"`
		Manager    ids.ID `json:"manager_account"`
		Command    ids.ID `json:"pm_command_id"`
	} `json:"attributes"`
}

func businessTenancyRecord(t *testing.T, b *bizEnv, path string) tenancySourceRecord {
	t.Helper()
	return dataOf[struct {
		Record tenancySourceRecord `json:"record"`
	}](t, b.must(b.owner, "GET", path, nil, 200)).Record
}

func checkBusinessRent(t *testing.T, m *businessManager, q string, tenancy ids.ID, rent int64) {
	t.Helper()
	read := mustStatus(t, m.p.as(m.tok, "GET", "/api/v1/property-manager/rent-obligations"+q, nil), 200)
	for _, row := range dataOf[struct{ Items []map[string]any }](t, read).Items {
		for _, name := range []string{"counterparty_reference", "external_reference", "assigned_to", "attributes", "evidence_refs", "approval_id"} {
			if _, present := row[name]; present {
				t.Fatalf("unnecessary Business field %s", name)
			}
		}
	}
	view := dataOf[struct {
		Mandate  ids.ID                `json:"mandate_id"`
		Property ids.ID                `json:"property_id"`
		Source   string                `json:"source"`
		ReadAt   time.Time             `json:"read_at"`
		Items    []tenancySourceRecord `json:"items"`
	}](t, read)
	if len(view.Items) == 0 || view.Source != "business-operations-service" || view.Mandate != m.mandate || view.Property != m.b.property || view.ReadAt.IsZero() {
		t.Fatalf("missing live rent schedule for Business mandate: %+v", view)
	}
	for _, item := range view.Items {
		if item.ID.IsZero() || item.Property != m.b.property || item.Subject != tenancy || item.Kind != "RENT" || item.Amount != rent || item.Currency != "NGN" {
			t.Fatalf("manager received an obligation outside the active tenancy: %+v", item)
		}
	}
	// The scheduled rent is unchanged until an offer is actually accepted.
	item := view.Items[0]
	source := businessTenancyRecord(t, m.b, "/rent-obligations/"+item.ID.String())
	if source.ID != item.ID || source.Subject != item.Subject || source.Property != item.Property || source.Amount != item.Amount || source.Currency != item.Currency {
		t.Fatalf("manager and source disagree on obligation: %+v %+v", item, source)
	}
}
