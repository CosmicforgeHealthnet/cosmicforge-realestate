package e2e

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Set the physical parent before verifying the property's title. A portfolio
// membership or a second property in the same company cannot supply this link.
func activateSupplyDevelopment(b *bizEnv, branch ids.ID) ids.ID {
	b.t.Helper()
	dev := dataOf[bizNode](b.t, b.must(b.owner, "POST", "/projects", map[string]any{
		"branch_id": branch, "code": "LEKKI-WORKS", "name": "Lekki Suites development", "capacity_code": "HOSPITALITY",
	}, 201))
	b.must(b.owner, "POST", "/inventory-nodes/"+dev.ID.String()+"/lifecycle", map[string]any{
		"version": dev.Version, "tree_version": dev.TreeVersion, "state": "ACTIVE", "reason": "Activate hotel development",
	}, 200)
	return dev.ID
}

type handoverMilestone struct {
	Development          ids.ID `json:"development_id"`
	DevelopmentVersion   int64  `json:"development_version"`
	Milestone            ids.ID `json:"milestone_id"`
	MilestoneVersion     int64  `json:"milestone_version"`
	Certification        ids.ID `json:"certification_id"`
	CertificationVersion int64  `json:"certification_version"`
}

func checkProjectProperty(t *testing.T, b *bizEnv, grant domainkit.ProjectGrant) {
	t.Helper()
	const prefix = "/api/v1/property-operations"
	type token struct {
		Access string `json:"access_token"`
	}
	post := func(auth, path string, body any) response {
		t.Helper()
		return mustStatus(t, b.p.as(auth, "POST", prefix+path, body), 200)
	}
	b.stepUp(b.owner)
	identity := dataOf[token](t, post("", "/auth/exchange", map[string]any{"origin": "BUSINESS", "access_token": b.owner.access, "create_account": true}))
	ws := dataOf[struct {
		ID         ids.ID
		Kind, Role string
	}](t, post(identity.Access, "/workspaces/import-origin", map[string]string{"origin": "BUSINESS"}))
	if ws.Kind != "BUSINESS" || ws.Role != "REPRESENTATIVE" || ws.ID == b.owner.org || grant.Source != platform.DomainBusinessOperations || grant.Property != b.property {
		t.Fatal("project and Business representative scope diverged")
	}
	workspace := "/workspaces/" + ws.ID.String()
	scoped := dataOf[token](t, post(identity.Access, workspace+"/switch", nil))
	prop := dataOf[bizNode](t, post(scoped.Access, workspace+"/properties/import-origin", map[string]any{"origin": "BUSINESS", "source_property_id": grant.Property}))
	if prop.ID.ValidateV7() != nil || prop.ID == grant.Property || prop.State != "VERIFIED" {
		t.Fatal("missing verified canonical property")
	}
	properties := prefix + "/business/properties/"
	mustStatus(t, b.p.as(scoped.Access, "GET", properties+grant.Property.String(), nil), 404)
	translated := mustStatus(t, b.p.as(scoped.Access, "GET", properties+prop.ID.String(), nil), 200)
	got := dataOf[bizNode](t, translated)
	if got.ID != grant.Property || got != b.node(grant.Property) || translated.header.Get("X-Canonical-Property-ID") != prop.ID.String() {
		t.Fatal("canonical property did not resolve the construction grant's exact Business property")
	}
}

// The same inspector who approved the material and trade outcome must certify
// this milestone. The company separately confirms progress and accepts the
// handover. Neither action attests to a project payment.
func certifyHandover(t *testing.T, b *bizEnv, development ids.ID, grant domainkit.ProjectGrant, inspector string, approved domainkit.ProjectHandover) handoverMilestone {
	t.Helper()
	if approved.Inspector == nil || *approved.Inspector != grant.Inspector || approved.Contractor != grant.Contractor || grant.Contractor == grant.Inspector {
		t.Fatal("handover inspector is not independent")
	}
	checkProjectProperty(t, b, grant)
	dev := dataOf[bizNode](t, b.must(b.owner, "GET", "/developments/"+development.String(), nil, 200))
	if dev.ID != development || dev.State != "ACTIVE" {
		t.Fatal("inactive project development")
	}
	project := "/projects/" + dev.ID.String()
	msPath, certPath := project+"/milestones", project+"/progress-certifications"
	evidence := []ids.ID{b.p.upload(b.owner.access, "DOCUMENT", "progress.pdf", "application/pdf", pdf("Completed wall and cabinet handover "+approved.Digest), map[string]any{"document_type": "PROGRESS_REPORT"})}
	ms := b.opsCreate(b.owner, msPath, map[string]any{"kind": "HANDOVER_READY", "title": "Wall repair and cabinet delivery", "ends_at": time.Now().UTC().Add(24 * time.Hour)})
	ms = b.opsMove(b.owner, msPath, ms, map[string]any{"action": "START"})
	ms = b.opsMove(b.owner, msPath, ms, map[string]any{"action": "REQUEST_CERTIFICATION", "evidence_refs": evidence})
	cert := b.opsCreate(b.owner, certPath, map[string]any{"kind": "FINAL", "title": "Final inspection of wall and cabinet", "counterparty_reference": "professional-services-service:account:" + grant.Inspector.String(), "attributes": map[string]any{"milestone_id": ms.ID.String(), "percent_complete": 100}})
	const path = "/api/v1/professional-services/certifications"
	var request ids.ID
	eventually(t, 60*time.Second, "same inspector receives this Business progress certification", func() bool {
		var page struct {
			Items []struct {
				ID           ids.ID
				Source       ids.ID `json:"business_certification_id"`
				Organisation ids.ID `json:"organisation_id"`
				Development  ids.ID `json:"development_id"`
				Milestone    ids.ID `json:"milestone_id"`
				State        string
			}
		}
		mustStatus(t, b.p.as(inspector, "GET", path, nil), 200).data(t, &page)
		for _, item := range page.Items {
			if item.Source == cert.ID {
				if item.Organisation != b.owner.org || item.Development != dev.ID || item.Milestone != ms.ID || item.State != "REQUESTED" {
					t.Fatalf("misbound certification request %+v", item)
				}
				request = item.ID
				return true
			}
		}
		return false
	})
	record := path + "/" + request.String()
	mustStatus(t, b.p.as(inspector, "POST", record+"/review", map[string]any{}), 200)
	proof := b.p.upload(inspector, "DOCUMENT", "inspection.pdf", "application/pdf", pdf("Inspected handover "+approved.Digest), map[string]any{"document_type": "SURVEY_REPORT"})
	mustStatus(t, b.p.as(inspector, "POST", record+"/certify", map[string]any{"certificate_reference": "FINAL-" + approved.ID.String(), "evidence_refs": []ids.ID{proof}}), 200)
	current := b.opsGet(certPath + "/" + cert.ID.String())
	if current.ID != cert.ID || current.State != "CERTIFIED" || current.Version <= cert.Version {
		t.Fatalf("missing source certification %+v", current)
	}
	ms = b.opsMove(b.approver, msPath, ms, map[string]any{"action": "CERTIFY", "evidence_refs": evidence})
	if ms.State != "CERTIFIED" {
		t.Fatalf("milestone %+v", ms)
	}
	return handoverMilestone{Development: dev.ID, DevelopmentVersion: dev.Version, Milestone: ms.ID, MilestoneVersion: ms.Version, Certification: current.ID, CertificationVersion: current.Version}
}

func acceptProjectMilestone(t *testing.T, b *bizEnv, path string, grant domainkit.ProjectGrant, budget ids.ID, approved domainkit.ProjectHandover, link handoverMilestone) domainkit.ProjectReceipt {
	t.Helper()
	operation := map[string]any{"project_authorization_id": grant.ID, "digest": approved.Digest, "budget_id": budget, "budget_line_no": 1, "decision": "handover", "development_milestone": link}
	approval := b.approval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", "", &approved.Outcome.Total, grant.Currency, operation, "COMPANY", b.owner.org)
	body := map[string]any{"approval_id": approval, "version": approved.Version, "digest": approved.Digest, "reason": "Independent project review"}
	// Neither stripping the link nor substituting an older certification
	// consumes the approval for this exact independently reviewed outcome.
	b.must(b.owner, "POST", path, body, 403)
	stale := link
	stale.CertificationVersion--
	body["development_milestone"] = stale
	b.must(b.owner, "POST", path, body, 409)
	body["development_milestone"] = link
	check := func(r response) domainkit.ProjectReceipt {
		t.Helper()
		got := dataOf[struct {
			domainkit.ProjectReceipt
			Development handoverMilestone `json:"development_milestone"`
		}](t, r)
		if got.Development != link || got.Acceptance == nil || *got.Acceptance != approval || got.Handover.Digest != approved.Digest || got.Handover.ID != approved.ID {
			t.Fatal("acceptance lost the exact milestone, certification or handover")
		}
		return got.ProjectReceipt
	}
	receipt := check(b.must(b.owner, "POST", path, body, 200))
	check(b.must(b.owner, "GET", path, nil, 200))
	t.Log("POJ-40 same verified property and Inspector, certified development milestone and exact Business handover acceptance")
	return receipt
}
