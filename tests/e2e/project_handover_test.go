package e2e

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Start while the published trade service is active. Continue with the same
// approved schedule and property when the seller's goods are published.
func beginSupplyProject(t *testing.T, p *crossEnv, seller, service, category string, upload func(string, string, string) ids.ID) (*bizEnv, func(string, string, string, string, string, projectDelivery) func(ids.ID)) {
	t.Helper()
	var development *ids.ID
	if consolidatePropertyOperations() {
		development = new(ids.ID)
	}
	b := supplyPropertyAt(t, p, development)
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
	architect, architectID := person("design@projects.cross", "ARCHITECT", "AR-NG-7591")
	b.stepUp(b.owner)
	b.stepUp(b.approver)
	appointment := b.opsCreate(b.owner, "/professional-appointments", map[string]any{"scope_id": b.property, "kind": "ARCHITECT", "title": "Wall reconstruction and furnishing plans", "counterparty_reference": "professional-services-service:account:" + architectID.String(), "attributes": map[string]any{"purpose": "Site design for approved project"}})
	designPath := professional + "/appointments"
	var designID string
	checkAppointment := func(want string) bool {
		var page struct {
			Items []struct {
				ID          string `json:"id"`
				Appointment ids.ID `json:"business_appointment_id"`
				State       string `json:"state"`
			}
		}
		p.as(architect, "GET", designPath, nil).data(t, &page)
		for _, item := range page.Items {
			if item.Appointment == appointment.ID && item.State == want {
				designID = item.ID
				return true
			}
		}
		return false
	}
	eventually(t, 60*time.Second, "Professional design appointment", func() bool { return checkAppointment("OFFERED") })
	for _, step := range []string{"accept", "start"} {
		mustStatus(t, p.as(architect, "POST", designPath+"/"+designID+"/"+step, map[string]any{}), 200)
	}
	design := p.upload(architect, "DOCUMENT", "design.pdf", "application/pdf", pdf("Architectural survey, wall reconstruction and furniture layout"), map[string]any{"document_type": "SURVEY_REPORT"})
	mustStatus(t, p.as(architect, "POST", designPath+"/"+designID+"/report", map[string]any{"report_reference": design}), 200)
	businessPath := "/professional-appointments"
	submitted := b.opsGet(businessPath + "/" + appointment.ID.String())
	b.opsMove(b.approver, businessPath, submitted, map[string]any{"action": "COMPLETE"})
	eventually(t, 60*time.Second, "Business acceptance of Professional design", func() bool { return checkAppointment("COMPLETED") })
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
	const materials int64 = 850000 * 1000
	amount := materials + 150000 + projectCabinetPrice
	budget := create("/budgets", map[string]any{"cost_centre_id": centre.ID, "fiscal_period_id": period.ID, "currency": "NGN", "reason": "Property repairs", "lines": []map[string]any{{"line_no": 1, "category": "CAPEX", "amount_minor": amount, "approval_threshold_minor": 10000}}})
	approve := func(action string, operation any) ids.ID {
		t.Helper()
		return b.approval(action, "finance:approve", "", &amount, "NGN", operation, "COMPANY", b.owner.org)
	}
	activation := approve("COMMERCIAL_BUDGET_ACTIVATION", map[string]any{"budget_id": budget.ID, "budget_version": 1})
	b.must(b.owner, "POST", "/budgets/"+budget.ID.String()+"/activate", map[string]any{"version": budget.Version, "approval_id": activation, "reason": "Approved capital budget"}, 200)
	input := map[string]any{"property_id": b.property, "budget_id": budget.ID, "budget_line_no": 1, "contractor_account_id": principalID, "inspector_account_id": inspectorID, "scope": "Repair garden wall and furnish living room", "currency": "NGN", "budget_minor": amount, "expires_at": now.Add(24 * time.Hour)}
	input["design_appointment_id"], input["design_report_id"] = appointment.ID, ids.New()
	b.must(b.owner, "POST", "/project-authorizations", input, 409)
	input["design_report_id"] = design
	pending := dataOf[domainkit.ProjectGrant](t, b.must(b.owner, "POST", "/project-authorizations", input, 201))
	source := "/project-authorizations/" + pending.ID.String()
	authorize := func(action, digest string, version int64) response {
		t.Helper()
		approval := approve("COMMERCIAL_EXPENSE_APPROVAL", map[string]any{"project_authorization_id": pending.ID, "digest": digest, "budget_id": budget.ID, "budget_line_no": 1, "decision": action})
		return b.must(b.owner, "POST", source+"/"+action, map[string]any{"approval_id": approval, "version": version, "digest": digest, "reason": "Independent project review"}, 200)
	}
	grant := dataOf[domainkit.ProjectGrant](t, authorize("approve", pending.Digest, pending.Version))
	if !grant.MatchesDesign(design) || grant.DesignAppointment == nil || *grant.DesignAppointment != appointment.ID {
		t.Fatal("unbound source design")
	}
	pro := func(token, method, path string, body any, want int) response {
		t.Helper()
		return mustStatus(t, p.as(token, method, professional+path, body), want)
	}
	terms := map[string]any{"source_domain": grant.Source, "grant_id": grant.ID, "digest": grant.Digest}
	denied := pro(seller, "POST", "/project-contracts", terms, 403)
	if !strings.Contains(string(denied.body), `"PERMISSION_DENIED"`) {
		t.Fatal("cross-domain contractor credential did not receive a gateway permission denial")
	}
	pro(inspector, "POST", "/project-contracts", terms, 403)
	pro(principal, "POST", "/project-contracts", terms, 201)
	contract := "/project-contracts/" + grant.Contract.String()
	line := domainkit.ProjectLine{ID: ids.New(), Kind: "MATERIAL", Type: ids.MustParse("0b274e69-abc0-55ce-bb9f-bb9fee0863bf"), Specification: "Sealed Portland cement bag", Unit: "BAG", Quantity: "1000", Ceiling: materials, InvoiceRequired: true}
	trade := domainkit.ProjectLine{ID: ids.New(), Kind: "TRADE", Type: ids.MustParse(category), Specification: "Repair garden wall", Unit: "HOUR", Quantity: "2", Ceiling: 150000}
	cabinet := domainkit.ProjectLine{ID: ids.New(), Kind: "MATERIAL", Type: ids.MustParse(projectCabinetType), Specification: "Living room display cabinet", Unit: "PIECE", Quantity: "1", Ceiling: projectCabinetPrice, InvoiceRequired: true}
	plan := domainkit.ProjectSchedule{Grant: grant, Version: 1, Lines: []domainkit.ProjectLine{line, trade, cabinet}}
	plan.Digest = plan.ComputeDigest()
	pro(principal, "POST", contract+"/boq", map[string]any{"version": 1, "lines": plan.Lines}, 200)
	review := map[string]any{"version": 2, "decision": "APPROVED", "digest": plan.Digest, "reason": "Specification checked against site requirements"}
	pro(principal, "POST", contract+"/review", review, 403)
	pro(inspector, "POST", contract+"/review", review, 200)
	authorize("schedule", plan.Digest, plan.Version)
	t.Log("J35 and J41 verified schedule variation before the first invitation")
	previous := plan.Digest
	plan.Version++
	line.Specification = "Sealed 50 kg Portland cement bag grade 42.5"
	plan.Lines[0] = line
	plan.Variation = &domainkit.ProjectVariation{Previous: previous, Reason: "Replace discontinued grade before materials sourcing"}
	plan.Digest = plan.ComputeDigest()
	updated := map[string]any{"version": 3, "lines": plan.Lines, "variation": plan.Variation}
	plan.Lines[0].Quantity = "2"
	pro(principal, "POST", contract+"/boq", updated, 409)
	plan.Lines[0].Quantity = line.Quantity
	pro(principal, "POST", contract+"/boq", updated, 200)
	review["version"] = 4
	pro(inspector, "POST", contract+"/review", review, 409)
	review["digest"], review["reason"] = plan.Digest, "Replacement specification preserves scope and quantity"
	pro(principal, "POST", contract+"/review", review, 403)
	pro(inspector, "POST", contract+"/review", review, 200)
	currentPlan := dataOf[domainkit.ProjectSchedule](t, b.must(b.owner, "GET", source+"/schedule?digest="+plan.Digest, nil, 200))
	if currentPlan.Digest != plan.Digest || currentPlan.Variation == nil || *currentPlan.Variation != *plan.Variation {
		t.Fatal("commercial source received stale variation")
	}
	b.must(b.owner, "POST", source+"/schedule", map[string]any{"version": plan.Version, "digest": plan.Digest, "reason": "No approval supplied"}, 403)
	revised := dataOf[domainkit.ProjectSchedule](t, authorize("schedule", plan.Digest, plan.Version))
	if revised.Digest != plan.Digest || revised.Grant.Digest != grant.Digest {
		t.Fatal("variation changed the grant or approved digest")
	}
	photo := exerciseProjectTrade(t, p, plan, service, seller, principal, inspector, upload)
	return b, func(warehouse, cement, cementSKU, furniture, furnitureSKU string, additional projectDelivery) func(ids.ID) {
		t.Helper()
		b.stepUp(b.owner)
		b.stepUp(b.approver)
		now := time.Now().UTC()
		supply := "/project-supply"
		handover := contract + "/handover"
		deliver := func(line domainkit.ProjectLine, deliveries ...projectDelivery) {
			t.Helper()
			var listings []ids.ID
			for _, d := range deliveries {
				listings = append(listings, ids.MustParse(d.product))
			}
			request := domainkit.ProjectRequest{Line: line.ID, Contract: grant.Contract, Digest: plan.Digest, Listings: listings, Deadline: now.Add(12 * time.Minute)}
			orderRequest := dataOf[reference](t, pro(principal, "POST", supply+"/requests", request, 201))
			path := supply + "/" + orderRequest.ID.String()
			sell := func(path string, body any, want int) response {
				t.Helper()
				return mustStatus(t, p.as(seller, "POST", vendor+path, body), want)
			}
			for idx, d := range deliveries {
				product, variant, batch := d.product, d.sku, d.batch
				lot := dataOf[struct {
					ID ids.ID `json:"lot_id"`
				}](t, sell("/inventory/receive", map[string]any{"warehouse_id": warehouse, "sku_id": variant, "batch": batch, "qty": d.quantity, "unit": line.Unit, "owner_ref": "VENDOR"}, 201))
				offer := dataOf[reference](t, sell(path+"/bids", map[string]any{"listing_id": product, "listing_version": 1, "variant_id": variant, "lot_id": lot.ID, "quantity": d.quantity, "amount_minor": d.price, "expires_at": now.Add(10 * time.Minute), "terms": "Same day delivery"}, 201))
				if idx > 0 {
					pro(principal, "POST", path+"/awards", map[string]any{"version": idx, "offer_id": offer.ID, "amount_minor": d.price}, 409)
				}
				award := dataOf[reference](t, pro(principal, "POST", path+"/awards", map[string]any{"version": idx + 1, "offer_id": offer.ID, "amount_minor": d.price}, 201))
				sell(path+"/dispatch", map[string]any{"version": 1, "order_id": award.ID}, 200)

				pro(principal, "GET", handover, nil, 409)
				invoiceInput := map[string]any{"order_id": award.ID, "version": 2, "reference": ids.New(), "quantity": d.quantity, "amount_minor": d.price + 1}
				sell(path+"/invoices", invoiceInput, 404)
				invoiceInput["amount_minor"] = d.price
				invoice := dataOf[domainkit.ProjectMatchInput](t, sell(path+"/invoices", invoiceInput, 201))
				invoice.Order = award.ID
				pro(principal, "POST", path+"/match-invoice", invoice, 409)
				if len(deliveries) > 1 {
					pro(principal, "POST", path+"/receipts", map[string]any{"order_id": award.ID, "version": 3, "reference": ids.New(), "action": "RECEIVE", "quantity": line.Quantity, "reason": "Reject quantity above this purchase order"}, 409)
				}
				for i, step := range []string{"receipts", "usage"} {
					pro(principal, "POST", path+"/"+step, map[string]any{"order_id": award.ID, "version": i + 3, "reference": ids.New(), "action": []string{"RECEIVE", "CONSUME"}[i], "quantity": d.quantity, "reason": line.Specification}, 200)
				}
				pro(principal, "GET", handover, nil, 409)
				invoice.Version = 5
				pro(inspector, "POST", path+"/match-invoice", invoice, 404)
				pro(principal, "POST", path+"/match-invoice", invoice, 200)
			}
		}
		deliver(line, projectDelivery{product: cement, sku: cementSKU, batch: "SITE-REPAIR", quantity: "600", price: 600 * 850000}, additional)
		pro(principal, "GET", handover, nil, 409)
		deliver(cabinet, projectDelivery{product: furniture, sku: furnitureSKU, batch: "FURNISHING", quantity: "1", price: projectCabinetPrice})
		current := dataOf[struct {
			Version int64                    `json:"version"`
			Outcome domainkit.ProjectOutcome `json:"outcome"`
		}](t, pro(principal, "GET", handover, nil, 200))
		if !current.Outcome.Valid(plan, time.Now().UTC()) || current.Outcome.Total != amount {
			t.Fatal("unreconciled project evidence")
		}
		first := current.Outcome.Lines[0]
		if first.Line != line.ID || first.Orders != 2 || len(first.Invoices) != 2 || first.Invoices[0].Order == first.Invoices[1].Order || first.Invoices[0].Invoice == first.Invoices[1].Invoice || first.Amount != materials {
			t.Fatal("split purchase lost an order or matched invoice")
		}
		t.Log("J16 approved 1000 bags in two awards, checked each delivery and matched both invoices")
		submission := dataOf[domainkit.ProjectHandover](t, pro(principal, "POST", handover, map[string]any{"version": current.Version, "digest": current.Outcome.Digest, "reason": "Wall repaired and cabinet delivered to site"}, 200))
		review["version"], review["digest"], review["reason"] = submission.Version, submission.Digest, "Independent material usage and site inspection completed"
		pro(principal, "POST", handover+"/review", review, 403)
		approved := dataOf[domainkit.ProjectHandover](t, pro(inspector, "POST", handover+"/review", review, 200))
		evidence := source + "/handover/evidence"
		wrong := photo
		wrong.Request = ids.New()
		b.must(b.owner, "POST", evidence, wrong, 404)
		link := dataOf[domainkit.VisitLink](t, b.must(b.owner, "POST", evidence, photo, 200))
		if !link.Valid(time.Now().UTC()) {
			t.Fatal("missing source evidence access")
		}
		var receipt domainkit.ProjectReceipt
		if development != nil {
			if approved.Outcome.Total != amount {
				t.Fatal("unexpected project bill total")
			}
			milestone := certifyHandover(t, b, *development, grant, inspector, approved)
			receipt = acceptProjectMilestone(t, b, source+"/handover", grant, budget.ID, approved, milestone)
		} else {
			receipt = dataOf[domainkit.ProjectReceipt](t, authorize("handover", approved.Digest, approved.Version))
		}
		b.must(b.owner, "POST", evidence, photo, 404)
		saved := dataOf[domainkit.ProjectReceipt](t, b.must(b.owner, "GET", source+"/handover", nil, 200))
		if receipt.Acceptance == nil || saved.Acceptance == nil || *saved.Acceptance != *receipt.Acceptance || saved.Handover.Digest != approved.Digest || !saved.Handover.Approved(plan, time.Now().UTC()) {
			t.Fatal("handover did not bind the exact approved project")
		}
		exerciseProjectAftercare(t, b, source, receipt)
		if development == nil {
			return nil
		}
		// Keep this exact accepted source evidence until the local VENDOR_GOODS policy is active.
		return func(policy ids.ID) {
			exerciseProjectInstalment(t, p, b, seller, source, plan, receipt, policy)
		}
	}
}

type projectDelivery struct {
	product, sku, batch, quantity string
	price                         int64
}

// The project needs two individually moderated products, each with a
// separate batch and purchase order. Service tests also
// exercise an award split across two independent seller accounts.
func secondCementListing(t *testing.T, p *crossEnv, owner string, source map[string]any, upload func(string, string, string) ids.ID, decide func(string, string)) projectDelivery {
	t.Helper()
	draft := maps.Clone(source)
	draft["title"] = "Portland cement second production line"
	draft["description"] = "Sealed 50 kg bags for the finishing phase"
	draft["media_ids"] = []ids.ID{upload("portland-second.png", "IMAGE", "")}
	draft["variants"] = []map[string]any{{"sku": "CEMENT-FINISH-50", "label": "Finishing phase 50 kg bag", "price_minor": 850000}}
	const products = platform.VendorArtisanAPIPrefix + "/vendor/products"
	var product struct{ ID string }
	mustStatus(t, p.as(owner, "POST", products, draft), 201).data(t, &product)
	path := products + "/" + product.ID
	mustStatus(t, p.as(owner, "POST", path+"/submit", map[string]int{"version": 1}), 200)
	decide("MODERATION", "KEEP")
	mustStatus(t, p.as(owner, "POST", path+"/publish", map[string]int{"version": 1}), 200)
	var detail struct{ Variants []struct{ ID string } }
	mustStatus(t, p.as("", "GET", "/api/v1/marketplace/catalogue/products/"+product.ID, nil), 200).data(t, &detail)
	if len(detail.Variants) != 1 || detail.Variants[0].ID == "" {
		t.Fatal("missing second cement supply option")
	}
	return projectDelivery{product: product.ID, sku: detail.Variants[0].ID, batch: "SITE-FINISH", quantity: "400", price: 400 * 850000}
}
