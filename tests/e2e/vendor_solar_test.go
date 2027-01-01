package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const solarGoods = "vendor/electrical-energy-lighting-security/solar-renewable-energy"
const solarTrade = "artisan/electrical-energy-mechanical-services/solar-backup-power"
const kitType = "2f0658bf-f175-5dce-8043-91b9d619b44d"
const installerType = "bb171893-6883-5c6a-846c-5ca3b55cd73d"

type solarCompany struct {
	*providerJourney
	product, sku, warehouse, lot, service string
}

func (j *providerJourney) solarRules(role string) string {
	j.t.Helper()
	const prefix = "/vendor-artisan/categories/"
	typ, modes, conditions := kitType, []string{"READY_STOCK"}, []string{"NEW"}
	if role == "ARTISAN" {
		typ, modes, conditions = installerType, []string{"BOOKING", "QUOTE"}, []string{}
	}
	rule := j.admin(false, prefix+"drafts", map[string]any{
		"category_type_id": typ, "role": role, "schema_version": 1, "version": 1, "effective_at": time.Now().UTC().Add(-time.Minute),
		"listing_modes": modes, "conditions": conditions, "required_proofs": []string{"LEGAL", "CATEGORY", "CERTIFICATION"},
	}, 201)
	id := rule["id"].(string)
	j.admin(false, prefix+id+"/submit", map[string]any{"digest": rule["digest"]}, 200)
	j.admin(true, prefix+id+"/approve", map[string]any{"digest": rule["digest"], "rationale": "Reviewed the solar category documents"}, 200)
	mustStatus(j.t, adminRequest(j.t, j.gateway, j.supervisor, "POST", prefix+id+"/publish", nil, "", ids.New().String()), 200)
	return id
}

func (j *providerJourney) solarCompany(name, vendorPolicy, tradePolicy string) solarCompany {
	t := j.t
	t.Helper()
	workspace := providerPrefix + "/workspaces/" + j.workspace
	j.request(j.owner, "PATCH", workspace, map[string]any{"expected_version": 1, "legal_name": name + " Energy Limited", "registration_country": "NG", "registration_registry": "CAC", "registration_number": "RC-" + name + "-9881"}, 200)
	cert := j.workspaceDocument(name+".pdf", "", "", "")
	id, _ := j.submitProof(map[string]any{"requirement_key": "BUSINESS_REGISTRATION", "media_ids": []string{cert}})
	cases := providerPrefix + "/verification-cases/"
	if j.request(j.owner, "POST", cases+id+"/refresh", nil, 200)["registry_status"] != "REGISTERED" {
		t.Fatal("company registration missing")
	}
	flow := providerPrefix + "/onboarding/" + j.flow
	role := func(key string, details map[string]any) {
		t.Helper()
		j.request(j.owner, "PUT", flow+"/role-details/"+key, map[string]any{"expected_version": 1, "details": details}, 200)
	}
	role("VENDOR", map[string]any{"merchant_models": []string{"RETAIL"}, "categories": []string{solarGoods}})
	if tradePolicy != "" {
		role("ARTISAN", map[string]any{"regions": []string{"NG-LA"}, "categories": []string{solarTrade}})
	}
	j.request(j.owner, "POST", flow+"/submit", nil, 202)
	approve := func(role, key string) {
		t.Helper()
		doc := j.workspaceDocument(name+role+".pdf", "CATEGORY_ELIGIBILITY", role, key)
		check, _ := j.submitProof(map[string]any{"requirement_key": "CATEGORY_ELIGIBILITY", "role": role, "category_key": key, "media_ids": []string{doc}})
		path := cases + check + "/eligibility-review"
		j.request(j.owner, "POST", path, nil, 200)
		j.decideCase(j.openCase("PROVIDER_ELIGIBILITY", "provider-category:"+check), "APPROVED")
		j.request(j.owner, "POST", path, nil, 200)
	}
	approve("VENDOR", solarGoods)
	if tradePolicy != "" {
		approve("ARTISAN", solarTrade)
	}
	publish := func(path, ref, policy string) {
		t.Helper()
		v := map[string]int{"version": 1}
		j.request(j.owner, "POST", path+"/submit", v, 200)
		j.decideCase(j.openCase("MODERATION", ref+":1:"+policy), "KEEP")
		j.request(j.owner, "POST", path+"/publish", v, 200)
	}
	v := solarCompany{providerJourney: j}
	vendor := providerPrefix + "/vendor/"
	proof := j.workspaceDocument(name+"-safety.pdf", "CERTIFICATION", "", "")
	image := j.workspaceDocument(name+".png", "IMAGE", "", "")
	kit := j.request(j.owner, "POST", vendor+"products", map[string]any{
		"workspace_id": j.workspace, "category_type_id": kitType, "schema_version": 1,
		"title": name + " solar kit", "description": "Solar panels and inverter", "currency": "NGN", "listing_modes": []string{"READY_STOCK"}, "media_ids": []string{image},
		"attributes": map[string]any{"brand": name, "unit_of_sale": "PIECE", "condition": "NEW", "certification_refs": []string{proof}},
		"variants":   []map[string]any{{"sku": name + "-KIT", "label": "Solar starter kit", "price_minor": 100000}},
		"region":     "NG-LA", "delivery_terms": "Pickup only", "return_terms": "Return unopened panels within 14 days", "return_window_days": 14,
		"warranty_terms": "Manufacturer defects for 30 days", "warranty_days": 30, "warranty_issuer": name, "allow_warranty_transfer": true, "allow_warranty_handover": true,
	}, 201)
	v.product = kit["id"].(string)
	v.sku = kit["variants"].([]any)[0].(map[string]any)["id"].(string)
	publish(vendor+"products/"+v.product, "vendor-product:"+v.product, vendorPolicy)
	v.warehouse = j.request(j.owner, "POST", vendor+"warehouses", map[string]any{"workspace_id": j.workspace, "name": name + " store", "region": "NG-LA", "address": "Local solar depot"}, 201)["id"].(string)
	lot := map[string]any{"warehouse_id": v.warehouse, "sku_id": v.sku, "batch": "SUN-1", "qty": "6", "unit": "PIECE", "owner_ref": "VENDOR"}
	if tradePolicy == "" {
		lot["qty"], lot["serial"], lot["unit_cost_minor"], lot["cost_currency"] = "1", "KIT-201", 72000, "NGN"
	}
	v.lot = j.request(j.owner, "POST", vendor+"inventory/receive", lot, 201)["lot_id"].(string)
	if tradePolicy == "" {
		return v
	}
	license := j.workspaceDocument("solar-qualification.pdf", "SERVICE_QUALIFICATION", "", "")
	service := providerPrefix + "/artisan/services"
	v.service = j.request(j.owner, "POST", service, map[string]any{
		"workspace_id": j.workspace, "service_type_id": installerType, "schema_version": 1, "scope": "Fit and commission solar kit", "exclusions": "Roof repairs",
		"materials": "Labour only", "booking_conditions": "Clear roof access", "warranty_terms": "Workmanship for 30 days", "price_model": "FIXED", "rate_minor": 50000, "currency": "NGN", "capacity": 1, "service_areas": []string{"NG-LA"}, "mode": "BOOKING",
		"attributes": map[string]any{"property_type": []string{"RESIDENTIAL"}, "pricing_model": "FIXED", "duration_minutes": 120, "crew_size": 1, "materials_included": false, "emergency_available": false, "recurring_available": false, "warranty_days": 30, "qualification_refs": []string{license}},
	}, 201)["id"].(string)
	publish(service+"/"+v.service, "artisan-service:"+v.service, tradePolicy)
	return v
}

func (j *providerJourney) authorizePackage() ids.ID {
	j.t.Helper()
	a := j.policyAdmins()
	policy := hotelPolicyDraft("solar-v1", time.Now().UTC().Add(-time.Hour))
	policy["policy_key"], policy["contract_type"], policy["product"] = "MIXED_GOODS_SERVICES", "SUPPLY_AND_INSTALL", "PACKAGE"
	policy["release_conditions"] = []string{"ACCEPTANCE"}
	policy["evidence_services"] = []string{string(platform.MarketplaceService)}
	rule := func(component, bearer string, bps int) any {
		return map[string]any{"component": component, "bearer": bearer, "base": "COMPONENT_GROSS", "contract_ref": "solar-fixture", "rate": map[string]any{"bps": bps, "rounding": "DOWN"}}
	}
	policy["component_fees"] = []any{rule("GOODS", "BENEFICIARY", 200), rule("LABOUR", "BENEFICIARY", 300)}
	policy["component_taxes"] = []any{rule("GOODS", "PAYER", 100), rule("LABOUR", "PAYER", 200)}
	id, version := a.draftAndSubmit(j.crossEnv, policy)
	a.approve(j.crossEnv, a.approver, a.approverMFA, id, version)
	mustStatus(j.t, a.call(j.crossEnv, a.author, "POST", "/financial-policies/"+id.String()+"/activate", map[string]any{}, ""), 200)
	return id
}

func TestCombinedCheckoutRealProcess(t *testing.T) {
	j := startProviderTest(t, []string{"VENDOR", "ARTISAN"}, "MIXED_GOODS_SERVICES", "VENDOR_GOODS")
	if consolidatePropertyOperations() {
		for _, env := range []map[string]string{j.apiEnv[platform.PaymentService], j.env[platform.PaymentService]} {
			env["PAYMENT_PROVIDER_CONFIG"] = originalInstrumentRefundConfig(j.paystack, env["PAYMENT_PROVIDER_CONFIG"], "test-only-combined-checkout")
		}
		j.startAPI(platform.PaymentService)
		j.restartWorker(platform.PaymentService)
	}
	buyer, _ := j.domainUser(platform.DomainMarketplace, "solar-buyer@example.test")
	other, _ := j.domainUser(platform.DomainMarketplace, "other-solar-buyer@example.test")
	vendorRule := j.solarRules("VENDOR")
	first := j.solarCompany("DAWN", vendorRule, j.solarRules("ARTISAN"))
	mixed := j.authorizePackage()
	t.Log("J36 approved solar goods and installer for one company")
	packagePurchase := first.exercisePackage(buyer, other, mixed)
	t.Log("J19 adding another independent solar vendor")
	second := j.newProvider("second-supplier@example.test", []string{"VENDOR"}).solarCompany("WEST", vendorRule, "")
	providerTestPolicy(t, j.crossEnv, "VENDOR_GOODS", "READY_STOCK", "GOODS", "GOODS")
	sellerPurchase := first.exerciseSellers(second, buyer, other)
	packagePurchase.releaseInstallation(&sellerPurchase)
	sellerPurchase.exercisePaidDispute(first.sku)
}
