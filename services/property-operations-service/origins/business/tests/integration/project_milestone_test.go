package integration

import (
	"testing"
	"time"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestBusinessProjectCertifiedMilestone(t *testing.T) { exerciseBusinessProject(t, true, true) }

func exerciseMilestone(c *commercialHarness, final string, g domainkit.ProjectGrant, budget ids.ID, total int64, decision businesshttp.ProjectAuthorityDecision) {
	t := c.t
	c.grant(c.approver, "projects:write")
	dev := c.inventoryNode(c.owner, "/projects", map[string]any{"branch_id": c.property.BranchID, "code": "WORKS-DEV", "name": "Garage development"})
	org := c.owner.registered.OrganisationID
	base := "/projects/" + dev.ID.String()
	due := time.Now().UTC().Add(24 * time.Hour)
	ms := opsRec(c, c.owner, "POST", base+"/milestones", businesshttp.OpsRecordCreate{Kind: "HANDOVER_READY", Title: "Garage handover", EndsAt: &due, Reason: "Plan handover"}, 201)
	ms = opsMove(c, c.owner, base+"/milestones", ms, businesshttp.OpsRecordTransition{Action: "START"}, 200)
	ms = opsMove(c, c.owner, base+"/milestones", ms, businesshttp.OpsRecordTransition{Action: "REQUEST_CERTIFICATION", EvidenceRefs: evidence()}, 200)
	prof := &partner{c: c, signer: c.supplySigner(platform.ProfessionalServicesService), org: org}
	certify := func(account ids.ID, partnerReported bool) businesshttp.OpsRecord {
		t.Helper()
		ref := businesshttp.PartnerReference(platform.ProfessionalServicesService, account)
		rec := opsRec(c, c.owner, "POST", base+"/progress-certifications", businesshttp.OpsRecordCreate{Kind: "FINAL", Title: "Garage inspection", CounterpartyReference: ref, Attributes: map[string]any{"milestone_id": ms.ID.String(), "percent_complete": 100}, Reason: "Request certification"}, 201)
		if !partnerReported {
			// A local workflow can attach matching fields and evidence. It
			// cannot establish the signed Professional transition.
			path := base + "/progress-certifications"
			rec = opsMove(c, c.owner, path, rec, businesshttp.OpsRecordTransition{Action: "START_REVIEW", ExternalReference: "local-review"}, 200)
			return opsMove(c, c.approver, path, rec, businesshttp.OpsRecordTransition{
				Action: "CERTIFY", ExternalReference: "local-certificate", EvidenceRefs: evidence(),
				Attributes: map[string]any{"reported_by_service": string(platform.ProfessionalServicesService), "reported_by_account": account.String(), "professional_verification_reference": "verified:" + account.String()},
			}, 200)
		}
		path := "/partner-records/progress_certification/" + rec.ID.String() + "/transitions"
		prof.post(path, businesshttp.PartnerTransition{AccountID: account, Action: "START_REVIEW", ExternalReference: "review-" + rec.ID.String(), Reason: "Start review"}, 200)
		result := prof.post(path, businesshttp.PartnerTransition{AccountID: account, Action: "CERTIFY", ExternalReference: "certificate-" + rec.ID.String(), EvidenceRefs: evidence(), Attributes: map[string]any{"professional_verification_reference": "verified:" + account.String()}, Reason: "Inspection complete"}, 200)
		return commercialData[businesshttp.PartnerRecord](t, result).Record
	}
	wrong := certify(g.Contractor, true)
	local := certify(g.Inspector, false)
	cert := certify(g.Inspector, true)
	ms = opsMove(c, c.approver, base+"/milestones", ms, businesshttp.OpsRecordTransition{Action: "CERTIFY", EvidenceRefs: evidence()}, 200)
	if ms.State != "CERTIFIED" || cert.State != "CERTIFIED" {
		t.Fatal("missing certification")
	}
	// Adopt the existing property into the synthetic development in this isolated
	// schema. The organisation and branch are still checked by the graph trigger.
	if err := c.db.Pool.QueryRow(t.Context(), `UPDATE inventory_nodes SET state='ACTIVE',activated_at=now(),version=version+1 WHERE organisation_id=$1 AND id=$2 RETURNING version`, org, dev.ID).Scan(&dev.Version); err != nil {
		t.Fatal(err)
	}
	link := businesshttp.DevelopmentMilestone{Development: dev.ID, DevelopmentVersion: dev.Version, Milestone: ms.ID, MilestoneVersion: ms.Version, Certification: cert.ID, CertificationVersion: cert.Version}
	in := businesshttp.BusinessHandoverDecision{ProjectAuthorityDecision: decision, Development: &link}
	in.Approval = c.companyApproval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", &total, "NGN", map[string]any{"project_authorization_id": g.ID, "digest": decision.Digest, "budget_id": budget, "budget_line_no": 1, "decision": "handover", "development_milestone": link})
	c.must(c.owner, "POST", final, in, 409)
	if _, err := c.db.Pool.Exec(t.Context(), `INSERT INTO inventory_edges(id,organisation_id,parent_id,child_id,relation,created_by) VALUES($1,$2,$3,$4,'CONTAINS',$5)`, ids.New(), org, dev.ID, g.Property, c.owner.registered.AccountID); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*businesshttp.DevelopmentMilestone){
		func(m *businesshttp.DevelopmentMilestone) {
			m.Certification, m.CertificationVersion = local.ID, local.Version
		},
		func(m *businesshttp.DevelopmentMilestone) {
			m.Certification, m.CertificationVersion = wrong.ID, wrong.Version
		},
		func(m *businesshttp.DevelopmentMilestone) { m.Milestone = ids.New() },
		func(m *businesshttp.DevelopmentMilestone) { m.MilestoneVersion-- },
		func(m *businesshttp.DevelopmentMilestone) { m.CertificationVersion-- },
		func(m *businesshttp.DevelopmentMilestone) { m.DevelopmentVersion-- },
		func(m *businesshttp.DevelopmentMilestone) { m.Certification = ids.Nil },
	} {
		bad, altered := in, link
		change(&altered)
		bad.Development = &altered
		c.must(c.owner, "POST", final, bad, 409)
	}
	// Neither the old approval nor stripping the link can authorize the other.
	c.must(c.owner, "POST", final, businesshttp.BusinessHandoverDecision{ProjectAuthorityDecision: decision, Development: &link}, 403)
	c.must(c.owner, "POST", final, in.ProjectAuthorityDecision, 403)
	var unspent bool
	if err := c.db.Pool.QueryRow(t.Context(), `SELECT a.consumed_at IS NULL AND p.handover IS NULL FROM approval_requests a JOIN business_project_authorizations p ON p.organisation_id=a.organisation_id WHERE a.id=$1 AND p.id=$2`, in.Approval, g.ID).Scan(&unspent); err != nil || !unspent {
		t.Fatal("failed handover consumed approval", err)
	}
	headers := map[string]string{"Idempotency-Key": "handover-" + ids.New().String()}
	check := func(raw []byte) {
		t.Helper()
		got := commercialData[businesshttp.BusinessHandoverReceipt](t, raw)
		if got.Acceptance == nil || *got.Acceptance != in.Approval || got.Development == nil || *got.Development != link || got.Handover.Digest != in.Digest || got.Handover.Outcome.Total != total {
			t.Fatal("mismatched milestone receipt")
		}
	}
	for range 2 {
		status, raw := c.call(c.owner, "POST", final, in, headers)
		if status != 200 {
			t.Fatalf("acceptance %d %s", status, raw)
		}
		check(raw)
	}
	check(c.must(c.owner, "GET", final, nil, 200))
	c.must(c.owner, "POST", final, in, 409)
	var accepted int
	if err := c.db.Pool.QueryRow(t.Context(), `SELECT count(*) FROM operations_history h
 JOIN business_project_authorizations p ON p.organisation_id=h.organisation_id AND p.id=h.entity_id
 JOIN approval_requests a ON a.organisation_id=p.organisation_id AND a.id=p.handover_approval_id
 JOIN business_project_commitments b ON b.grant_id=p.id
 WHERE p.id=$1 AND h.entity_type='project_authorization' AND h.action='DECISION' AND h.to_state='HANDOVER_ACCEPTED'
 AND a.id=$2 AND a.consumed_at IS NOT NULL AND b.released_at IS NULL`, g.ID, in.Approval).Scan(&accepted); err != nil || accepted != 1 {
		t.Fatal("expected one approval and no release after replay", err, accepted)
	}
	c.grant(c.approver, "finance:read")
	c.grant(c.approver, "projects:read")
	check(c.must(c.approver, "GET", final, nil, 200))
	if _, err := c.db.Pool.Exec(t.Context(), `INSERT INTO staff_scope_grants(id,organisation_id,membership_id,capability,scope_kind,scope_id,deny,effective_at)
 SELECT $1,organisation_id,id,'projects:read','DEVELOPMENT',$2,true,now() FROM staff_memberships WHERE organisation_id=$3 AND account_id=$4`,
		ids.New(), dev.ID, org, c.approver.registered.AccountID); err != nil {
		t.Fatal(err)
	}
	c.must(c.approver, "GET", final, nil, 403)
}
