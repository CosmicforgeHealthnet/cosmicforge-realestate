package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestMaintenanceSharedPayer(t *testing.T) {
	h := newHarness(t, withPayment)
	o := h.register(true)
	h.secure(o)
	h.verifyIdentity(o)
	p := h.createProperty(o, "29 Resident Share Road")
	h.verifyProperty(o, p.ID)
	tenant := customer()
	tpl := h.agreementTemplate("RESIDENTIAL_LEASE")
	now := h.clock.now()
	r := h.post(o, "/agreements", map[string]any{"property_id": p.ID, "agreement_kind": "RESIDENTIAL_LEASE", "template_id": tpl, "terms": map[string]any{"start_date": day(now, -1), "term_months": 12, "currency": "NGN", "rent_minor": 1000, "frequency": "MONTHLY", "due_day": 1, "rent_collection": "OFF_PLATFORM", "deposit_handling": "NONE"}, "tenant": map[string]any{"display_name": "Current Tenant", "customer_ref_id": tenant.ActorID}})
	h.expect(r, 201, "")
	var a usecases.AgreementView
	r.data(t, &a)
	a = h.signOffline(o, tenant, h.prepareDraft(o, a, tpl, nil))
	h.post(o, "/agreements/"+a.ID.String()+"/activate", nil).data(t, &a)
	if a.TenancyID == nil {
		t.Fatal("missing active lease")
	}
	lease := *a.TenancyID
	h.expect(h.post(o, "/tenancies/"+lease.String()+"/move-in", nil), 200, "")
	input := domainkit.ResidentIssue{Reference: ids.New(), Relationship: "TENANT", Category: "PLUMBING", Priority: "HIGH", Description: "Broken bathroom fitting"}
	r = h.do(call{method: "POST", path: internal + "/resident-issues/" + lease.String(), as: platform.MarketplaceService, delegate: tenant, key: key(), body: input})
	h.expect(r, 202, "")
	var receipt domainkit.ResidentIssueReceipt
	r.data(t, &receipt)
	id := receipt.ID
	m := h.maintenance(o, id)
	path := "/maintenance/" + id.String()
	share := path + "/cost-share"
	h.expect(h.write(o, "PATCH", path, m.Version, map[string]any{"priority": "HIGH", "responsibility": "SHARED"}), 200, "")
	h.expect(h.post(o, path+"/request-quotes", map[string]any{"sourcing": "PLATFORM"}), 200, "")
	quote := map[string]any{"external_quote_ref": "resident-shared", "provider_display_name": "Contracted worker", "scope": "Replace damaged fitting", "amount_minor": 10000, "currency": "NGN"}
	h.expect(h.asProvider(artisan(), path+"/provider-quotes", quote), 200, "")
	m = h.maintenance(o, id)
	approve := map[string]any{"decision": "APPROVE", "quote_id": m.Quotes[0].ID, "payment_collection": "PLATFORM"}
	h.expect(h.post(o, path+"/approve", approve), 409, "MAINTENANCE_PAYER_CHANGED")
	propose := func(amount int, want int) domainkit.MaintenanceShare {
		t.Helper()
		r := h.post(o, share, map[string]any{"request_version": m.Version, "quote_id": m.Quotes[0].ID, "owner_minor": amount, "expires_at": h.clock.now().Add(time.Hour)})
		h.expect(r, want, "")
		var v domainkit.MaintenanceShare
		if want == 200 {
			r.data(t, &v)
			if !v.Valid(id) || v.State != "PENDING" || v.Resident != 10000-int64(amount) {
				t.Fatal(v)
			}
		}
		return v
	}
	act := func(who *serviceauth.Delegation, decision, digest string, want int) {
		t.Helper()
		c := call{method: "GET", path: internal + "/resident-issues/" + id.String() + "/cost-share", as: platform.MarketplaceService, delegate: who}
		if decision != "" {
			c.method, c.key, c.body = "POST", key(), domainkit.MaintenanceShareDecision{Decision: decision, Digest: digest}
		}
		r := h.do(c)
		h.expect(r, want, "")
		if want == 200 && (strings.Contains(string(r.body), tenant.ActorID.String()) || strings.Contains(string(r.body), p.ID.String()) || strings.Contains(string(r.body), "Contracted worker")) {
			t.Fatal("private resident or supplier information disclosed")
		}
	}
	propose(10000, 409)
	first := propose(5000, 200)
	act(customer(), "", "", 404)
	act(tenant, "", "", 200)
	act(tenant, "DECLINED", first.Digest, 200)
	approve["owner_fronts_total"], approve["share_digest"] = true, first.Digest
	h.expect(h.post(o, path+"/approve", approve), 409, "MAINTENANCE_PAYER_CHANGED")
	second := propose(6500, 200)
	act(tenant, "ACCEPTED", first.Digest, 409)
	act(tenant, "ACCEPTED", second.Digest, 200)
	h.expect(h.post(o, path+"/approve", approve), 409, "MAINTENANCE_PAYER_CHANGED")
	approve["share_digest"] = second.Digest
	r = h.get(o, share)
	h.expect(r, 200, "")
	var confirmed domainkit.MaintenanceShare
	r.data(t, &confirmed)
	if confirmed.Digest != second.Digest || confirmed.State != "ACCEPTED" {
		t.Fatal("lost agreement")
	}
	h.expect(h.post(o, path+"/approve", approve), 200, "")
	if h.count("SELECT count(*) FROM maintenance_payer_references WHERE request_id=$1 AND state='COMMITTED'", id) != 1 || h.count("SELECT count(*) FROM maintenance_jobs WHERE request_id=$1 AND amount_minor=10000", id) != 1 {
		t.Fatal("incorrect contractor commitment")
	}
}

func TestMaintenanceInsurerReferral(t *testing.T) {
	h := newHarness(t, withPayment)
	o := h.register(true)
	h.secure(o)
	p := h.createProperty(o, "7 Cover Drive")
	today := h.clock.now()
	r := h.post(o, "/insurance/policies", map[string]any{"property_id": p.ID, "product_type": "BUILDING", "insurer_name": "Test Assurance", "policy_ref": "POL-REPAIR", "coverage_minor": 500000, "currency": "NGN", "starts_on": dayN(today, -100), "ends_on": dayN(today, 40), "document_media_id": h.media.put(o.id, "DOCUMENT", "READY")})
	h.expect(r, 201, "")
	var policy usecases.PolicyView
	r.data(t, &policy)
	mgr := h.activeManagerWithGrants(o, p.ID, 100000, 100000, "ACT_WITHIN_LIMIT", "FULL_MANAGEMENT", []string{"property.view", "property.edit"})
	control := h.do(call{method: "GET", path: internal + "/managed/properties/" + p.ID.String() + "/controls?control=POLICY", as: platform.PropertyManagerService, delegate: mgr})
	h.expect(control, 200, "")
	var choices []map[string]any
	control.data(t, &choices)
	if len(choices) != 1 || choices[0]["id"] != policy.ID.String() || choices[0]["policy_ref"] != nil || choices[0]["document_media_id"] != nil {
		t.Fatal("policy projection")
	}
	open := func() usecases.MaintenanceView {
		r := h.post(o, "/maintenance", map[string]any{"property_id": p.ID, "title": "Inspect wall", "description": "Crack in the outer wall", "category": "PLUMBING", "priority": "NORMAL"})
		h.expect(r, 201, "")
		var m usecases.MaintenanceView
		r.data(t, &m)
		return m
	}
	m, other := open(), open()
	r = h.post(o, "/insurance/claims", map[string]any{"policy_id": policy.ID, "incident_date": dayN(today, -2), "description": "Storm damage", "claimed_minor": 20000, "evidence_media_ids": []ids.ID{h.media.put(o.id, "IMAGE", "READY")}, "related_ref_type": "maintenance_request", "related_ref_id": m.ID})
	h.expect(r, 201, "")
	var c usecases.InsuranceClaimView
	r.data(t, &c)
	body := map[string]any{"priority": "NORMAL", "responsibility": "INSURER", "insurance_claim_id": c.ID}
	h.expect(h.write(o, "PATCH", "/maintenance/"+other.ID.String(), other.Version, body), 409, "MAINTENANCE_PAYER_CHANGED")
	path := "/maintenance/" + m.ID.String()
	h.expect(h.write(o, "PATCH", path, m.Version, body), 200, "")
	h.expect(h.post(o, path+"/request-quotes", map[string]any{"sourcing": "PLATFORM"}), 409, "NOT_OWNER_RESPONSIBILITY")
	if h.count("SELECT count(*) FROM maintenance_payer_references WHERE request_id=$1 AND claim_id=$2 AND state='CLAIM_RECORDED'", m.ID, c.ID) != 1 {
		t.Fatal("missing referral")
	}
	m = h.maintenance(o, m.ID)
	h.expect(h.write(o, "PATCH", path, m.Version, map[string]any{"priority": "NORMAL", "responsibility": "OWNER"}), 200, "")
	h.expect(h.post(o, path+"/request-quotes", map[string]any{"sourcing": "PLATFORM"}), 200, "")
	if h.count("SELECT count(*) FROM maintenance_payer_references WHERE request_id=$1 AND state='SUPERSEDED'", m.ID) != 1 {
		t.Fatal("stale insurance referral")
	}
}
