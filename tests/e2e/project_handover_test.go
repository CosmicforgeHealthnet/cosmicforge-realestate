package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Continue with the same verified Business property but a distinct project,
// budget, inventory lot, contractor and inspector. No seeded authority.
func exerciseProjectHandover(t *testing.T, p *crossEnv, b *bizEnv, seller, warehouse, product, variant string) {
	t.Helper()
	const professional = "/api/v1/professional-services"
	const vendor = platform.VendorArtisanAPIPrefix + "/vendor"
	for _, env := range []map[string]string{p.apiEnv[platform.ProfessionalServicesService], p.env[platform.ProfessionalServicesService]} {
		env["VENDOR_ARTISAN_SERVICE_URL"] = p.internal[platform.ArtisanService]
	}
	p.startAPI(platform.ProfessionalServicesService)
	person := func(email, role, licence string) (string, ids.ID) {
		t.Helper()
		token, id := p.domainUser(platform.DomainProfessionalServices, email)
		mustStatus(t, p.as(token, "PUT", professional+"/profile", map[string]any{"profession": role, "license_number": licence}), 200)
		file := p.upload(token, "VERIFICATION_DOCUMENT", "licence.pdf", "application/pdf", pdf(role+" licence"), map[string]any{"document_type": "PROFESSIONAL_LICENSE"})
		mustStatus(t, p.as(token, "POST", professional+"/profile/verification", map[string]any{"media_id": file}), 202)
		eventually(t, 60*time.Second, "verified "+role, func() bool {
			r := p.as(token, "POST", professional+"/profile/verification/refresh", nil)
			return r.status == 200 && strings.Contains(string(r.body), `"VERIFIED"`)
		})
		return token, id
	}
	principal, principalID := person("build@projects.cross", "PRINCIPAL_CONTRACTOR", "PC-NG-8391")
	inspector, inspectorID := person("inspect@projects.cross", "INSPECTOR", "IN-NG-5721")
	b.stepUp(b.owner)
	b.stepUp(b.approver)
	now := time.Now().UTC()
	type reference struct {
		ID      ids.ID `json:"id"`
		Version int64  `json:"version"`
	}
	create := func(path string, body any) reference {
		t.Helper()
		return dataOf[reference](t, b.must(b.owner, "POST", path, body, 201))
	}
	centre := create("/cost-centres", map[string]any{"property_id": b.property, "code": "WORKS", "name": "Building works", "reason": "Approved construction"})
	period := create("/fiscal-periods", map[string]any{"code": "WORKS", "starts_on": now.AddDate(0, 0, -1).Format(time.DateOnly), "ends_on": now.AddDate(0, 1, 0).Format(time.DateOnly), "reason": "Project period"})
	amount := int64(850000)
	budget := create("/budgets", map[string]any{"cost_centre_id": centre.ID, "fiscal_period_id": period.ID, "currency": "NGN", "reason": "Property repairs", "lines": []map[string]any{{"line_no": 1, "category": "CAPEX", "amount_minor": amount, "approval_threshold_minor": 10000}}})
	approve := func(action string, operation any) ids.ID {
		t.Helper()
		return b.approval(action, "finance:approve", "", &amount, "NGN", operation, "COMPANY", b.owner.org)
	}
	activation := approve("COMMERCIAL_BUDGET_ACTIVATION", map[string]any{"budget_id": budget.ID, "budget_version": 1})
	b.must(b.owner, "POST", "/budgets/"+budget.ID.String()+"/activate", map[string]any{"version": budget.Version, "approval_id": activation, "reason": "Approved capital budget"}, 200)
	input := map[string]any{"property_id": b.property, "budget_id": budget.ID, "budget_line_no": 1, "contractor_account_id": principalID, "inspector_account_id": inspectorID, "scope": "Repair garden wall", "currency": "NGN", "budget_minor": amount, "expires_at": now.Add(24 * time.Hour)}
	pending := dataOf[domainkit.ProjectGrant](t, b.must(b.owner, "POST", "/project-authorizations", input, 201))
	source := "/project-authorizations/" + pending.ID.String()
	authorize := func(action, digest string, version int64) response {
		t.Helper()
		approval := approve("COMMERCIAL_EXPENSE_APPROVAL", map[string]any{"project_authorization_id": pending.ID, "digest": digest, "budget_id": budget.ID, "budget_line_no": 1, "decision": action})
		return b.must(b.owner, "POST", source+"/"+action, map[string]any{"approval_id": approval, "version": version, "digest": digest, "reason": "Independent project review"}, 200)
	}
	grant := dataOf[domainkit.ProjectGrant](t, authorize("approve", pending.Digest, pending.Version))
	pro := func(token, method, path string, body any, want int) response {
		t.Helper()
		return mustStatus(t, p.as(token, method, professional+path, body), want)
	}
	terms := map[string]any{"source_domain": grant.Source, "grant_id": grant.ID, "digest": grant.Digest}
	pro(inspector, "POST", "/project-contracts", terms, 403)
	pro(principal, "POST", "/project-contracts", terms, 201)
	contract := "/project-contracts/" + grant.Contract.String()
	line := domainkit.ProjectLine{ID: ids.New(), Kind: "MATERIAL", Type: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Specification: "Sealed Portland cement bag", Unit: "BAG", Quantity: "1", Ceiling: amount}
	plan := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: []domainkit.ProjectLine{line}}
	plan.Digest = plan.ComputeDigest()
	pro(principal, "POST", contract+"/boq", map[string]any{"version": 1, "lines": plan.Lines}, 200)
	review := map[string]any{"version": 2, "decision": "APPROVED", "digest": plan.Digest, "reason": "Specification checked against site requirements"}
	pro(principal, "POST", contract+"/review", review, 403)
	pro(inspector, "POST", contract+"/review", review, 200)
	authorize("schedule", plan.Digest, plan.Version)
	supply := "/project-supply"
	request := domainkit.ProjectRequest{Line: line.ID, Contract: grant.Contract, Digest: plan.Digest, Listings: []ids.ID{ids.MustParse(product)}, Deadline: now.Add(12 * time.Minute)}
	orderRequest := dataOf[reference](t, pro(principal, "POST", supply+"/requests", request, 201))
	path := supply + "/" + orderRequest.ID.String()
	sell := func(path string, body any, want int) response {
		t.Helper()
		return mustStatus(t, p.as(seller, "POST", vendor+path, body), want)
	}
	lot := dataOf[struct {
		ID ids.ID `json:"lot_id"`
	}](t, sell("/inventory/receive", map[string]any{"warehouse_id": warehouse, "sku_id": variant, "batch": "SITE-REPAIR", "qty": "1", "unit": "BAG", "owner_ref": "VENDOR"}, 201))
	offer := dataOf[reference](t, sell(path+"/bids", map[string]any{"listing_id": product, "listing_version": 1, "variant_id": variant, "lot_id": lot.ID, "quantity": "1", "amount_minor": amount, "expires_at": now.Add(10 * time.Minute), "terms": "Same day delivery"}, 201))
	award := dataOf[reference](t, pro(principal, "POST", path+"/awards", map[string]any{"version": 1, "offer_id": offer.ID, "amount_minor": amount}, 201))
	sell(path+"/dispatch", map[string]any{"version": 1, "order_id": award.ID}, 200)
	handover := contract + "/handover"
	pro(principal, "GET", handover, nil, 409)
	for i, step := range []string{"receipts", "usage"} {
		pro(principal, "POST", path+"/"+step, map[string]any{"order_id": award.ID, "version": i + 2, "reference": ids.New(), "action": []string{"RECEIVE", "CONSUME"}[i], "quantity": "1", "reason": "Site wall repair"}, 200)
	}
	current := dataOf[struct {
		Version int64                    `json:"version"`
		Outcome domainkit.ProjectOutcome `json:"outcome"`
	}](t, pro(principal, "GET", handover, nil, 200))
	if !current.Outcome.Valid(plan, time.Now().UTC()) || current.Outcome.Total != amount {
		t.Fatal("unreconciled project evidence")
	}
	submission := dataOf[domainkit.ProjectHandover](t, pro(principal, "POST", handover, map[string]any{"version": current.Version, "digest": current.Outcome.Digest, "reason": "Wall repair completed"}, 200))
	review["version"], review["digest"], review["reason"] = submission.Version, submission.Digest, "Independent material usage and site inspection completed"
	pro(principal, "POST", handover+"/review", review, 403)
	approved := dataOf[domainkit.ProjectHandover](t, pro(inspector, "POST", handover+"/review", review, 200))
	receipt := dataOf[domainkit.ProjectReceipt](t, authorize("handover", approved.Digest, approved.Version))
	saved := dataOf[domainkit.ProjectReceipt](t, b.must(b.owner, "GET", source+"/handover", nil, 200))
	if receipt.Acceptance == nil || saved.Acceptance == nil || *saved.Acceptance != *receipt.Acceptance || saved.Handover.Digest != approved.Digest || !saved.Handover.Approved(plan, time.Now().UTC()) {
		t.Fatal("handover did not bind the exact approved project")
	}
}
