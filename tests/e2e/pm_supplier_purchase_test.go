package e2e

import (
	"bytes"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Exercise a distinct stock batch before the Marketplace fixture receives
// its lots. Only public APIs are used to establish and fulfil this order.
func supplyBusinessProperty(t *testing.T, p *crossEnv) *bizEnv {
	t.Helper()
	return supplyPropertyAt(t, p, nil)
}

func supplyPropertyAt(t *testing.T, p *crossEnv, development *ids.ID) *bizEnv {
	t.Helper()
	source := processService(platform.BusinessOperationsService)
	prefix := ""
	if source == platform.PropertyOperationsService {
		prefix = "PROPERTY_OPERATIONS_BUSINESS_"
	}
	for _, env := range []map[string]string{p.apiEnv[source], p.env[source]} {
		env[prefix+"VENDOR_ARTISAN_SERVICE_URL"] = p.internal[platform.ArtisanService]
		env[prefix+"PROFESSIONAL_SERVICES_SERVICE_URL"] = p.internal[platform.ProfessionalServicesService]
	}
	p.startAPI(platform.BusinessOperationsService)
	p.restartWorker(platform.BusinessOperationsService)
	b := onboardBusinessAs(t, p, "Supply House", "RC6321800", "room_status:inspect")
	b.supplyBusinessSite(nil, development)
	return b
}

type managerPurchase struct {
	id      ids.ID
	manager *businessManager
}

func (m *businessManager) supplyRequest(t *testing.T) func(string, string, any, int) response {
	t.Helper()
	return func(method, path string, body any, want int) response {
		t.Helper()
		return mustStatus(t, m.p.as(m.tok, method, "/api/v1/property-manager"+path, body), want)
	}
}

func newSupplyManager(t *testing.T, p *crossEnv, b *bizEnv, email string, limit int64, hire bool) *businessManager {
	t.Helper()
	b.stepUp(b.owner)
	b.stepUp(b.approver)
	label, title, purpose := "supply-mandate", "Maintenance material requisition", "Materials management"
	if hire {
		label, title, purpose = "hire-mandate", "Inspected equipment hire", "Grounds maintenance equipment"
	}
	m := &businessManager{p: p, b: b, email: email}
	m.tok, m.id = p.domainUser(platform.DomainPropertyManager, m.email)
	evidence := p.upload(b.owner.access, "DOCUMENT", label+".pdf", "application/pdf", pdf(title), map[string]any{"document_type": "MANAGEMENT_AGREEMENT"})
	assignment := b.opsCreate(b.owner, "/manager-assignments", map[string]any{"scope_id": b.property, "kind": "PROPERTY_MANAGER", "title": purpose, "counterparty_reference": "property-manager-service:account:" + m.id.String(), "ends_at": time.Now().UTC().AddDate(0, 0, 30), "attributes": map[string]any{"capabilities": []string{"maintenance:write"}, "mandate_reference": "supplies", "supply_limit_minor": limit}})
	approval := b.approval("EXTERNAL_MANAGER_ACCESS", "approvals:decide", "", nil, "", map[string]any{"domain": "manager_assignment", "record_id": assignment.ID, "action": "ACTIVATE", "version": assignment.Version}, "PROPERTY", b.property)
	m.assignment = b.opsMove(b.owner, "/manager-assignments", assignment, map[string]any{"action": "ACTIVATE", "approval_id": approval, "evidence_refs": []ids.ID{evidence}})
	pm := m.supplyRequest(t)
	eventually(t, 60*time.Second, "manager material mandate", func() bool {
		var list struct{ Items []struct{ ID ids.ID } }
		pm("GET", "/mandates", nil, 200).data(t, &list)
		if len(list.Items) == 1 {
			m.mandate = list.Items[0].ID
		}
		return !m.mandate.IsZero()
	})
	mandate := "/mandates/" + m.mandate.String()
	pm("POST", mandate+"/accept", map[string]any{}, 200)
	m.stepUp(t)
	return m
}

func exerciseManagerPurchase(t *testing.T, p *crossEnv, b *bizEnv, seller, warehouse, product, variant string) managerPurchase {
	t.Helper()
	m := newSupplyManager(t, p, b, "materials@manager.cross", 858500, false)
	pm := m.supplyRequest(t)
	mandate := "/mandates/" + m.mandate.String()
	const vendor = platform.VendorArtisanAPIPrefix + "/vendor"
	mustStatus(t, p.as(seller, "POST", vendor+"/inventory/receive", map[string]any{"warehouse_id": warehouse, "sku_id": variant, "batch": "PM-SUPPLY", "qty": "1", "unit": "BAG", "owner_ref": "VENDOR"}), 201)
	catalogue := pm("GET", "/supply-offers?mandate_source=BUSINESS&mandate_id="+m.mandate.String()+"&kind=GOODS", nil, 200)
	var offers struct {
		Version int64 `json:"source_version"`
	}
	catalogue.data(t, &offers)
	if offers.Version != m.assignment.Version || !bytes.Contains(catalogue.body, []byte(product)) {
		t.Fatalf("catalogue %s", catalogue.body)
	}
	terms := map[string]any{"listing_id": product, "listing_version": 1, "variant_id": variant, "unit": "BAG", "quantity": "1", "source_version": offers.Version, "amount_minor": 858500, "goods_tax_minor": 8500, "currency": "NGN", "deadline": time.Now().UTC().Add(10 * time.Minute)}
	var ap struct{ ID ids.ID }
	pm("POST", "/approval-requests", map[string]any{"mandate_source": "BUSINESS", "mandate_id": m.mandate, "action": "SUPPLY_PURCHASE", "payload": terms, "amount_minor": 858500, "currency": "NGN", "summary": "Repair materials"}, 201).data(t, &ap)
	b.stepUp(b.owner)
	b.must(b.owner, "POST", "/manager-approval-requests/"+ap.ID.String()+"/decision", map[string]any{"decision": "APPROVE", "version": 1}, 200)
	eventually(t, 30*time.Second, "single-use purchase approval", func() bool {
		var state struct{ State string }
		pm("GET", "/approval-requests/"+ap.ID.String(), nil, 200).data(t, &state)
		return state.State == "APPROVED"
	})
	rc := dataOf[pmReceipt](t, pm("POST", mandate+"/purchase-requests", map[string]any{"mandate_source": "BUSINESS", "approval_request_id": ap.ID, "payload": terms}, 201))
	if rc.State != "COMMITTED" {
		t.Fatalf("source command %+v", rc)
	}
	read := func(want string) domainkit.ManagedResult {
		t.Helper()
		r := pm("GET", mandate+"/supply-commands/"+rc.ID.String(), nil, 200)
		var v struct{ Provider domainkit.ManagedResult }
		r.data(t, &v)
		if v.Provider.State != want {
			t.Fatalf("PM expected %s, received %s", want, r.body)
		}
		return v.Provider
	}
	reserved := read("RESERVED")
	mustStatus(t, p.as(seller, "POST", vendor+"/managed-supply/"+reserved.ID.String()+"/dispatch", map[string]any{"version": reserved.Version, "quantity": "1", "reference": "REPAIR-234"}), 200)
	read("DISPATCHED")
	orderPath := "/supply/orders/" + rc.ID.String()
	reconcile := func(version int64) domainkit.SupplyOrder {
		t.Helper()
		return dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "POST", orderPath+"/reconcile", map[string]any{"version": version}, 200))
	}
	order := reconcile(1)
	if order.State != "DISPATCHED" || order.Provider == nil || len(order.Provider.Deliveries) != 1 {
		t.Fatal("missing delivery")
	}
	mustStatus(t, p.as(seller, "POST", vendor+"/managed-supply/"+reserved.ID.String()+"/invoice", map[string]any{"version": order.Provider.Version}), 409)
	decision := dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "POST", orderPath+"/approve", map[string]any{"version": order.Version, "action": "ACCEPT", "digest": order.Provider.Deliveries[0].Digest}, 200))
	received := reconcile(decision.Version)
	if received.State != "ACCEPTED" || received.Pending != nil || received.Provider.Deliveries[0].Decision != "ACCEPT" {
		t.Fatal("missing accepted receipt")
	}
	read("ACCEPTED")
	return managerPurchase{id: rc.ID, manager: m}
}
