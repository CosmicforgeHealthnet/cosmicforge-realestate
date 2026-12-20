package businesshttp

import (
	"context"
	"errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A development milestone is optional Business acceptance evidence. It does
// not change the original grant, Professional report or payment authority.
type DevelopmentMilestone struct {
	Development          ids.ID `json:"development_id"`
	DevelopmentVersion   int64  `json:"development_version"`
	Milestone            ids.ID `json:"milestone_id"`
	MilestoneVersion     int64  `json:"milestone_version"`
	Certification        ids.ID `json:"certification_id"`
	CertificationVersion int64  `json:"certification_version"`
}
type BusinessHandoverDecision struct {
	ProjectAuthorityDecision
	Development *DevelopmentMilestone `json:"development_milestone,omitempty"`
}
type BusinessHandoverReceipt struct {
	domainkit.ProjectReceipt
	Development *DevelopmentMilestone `json:"development_milestone,omitempty"`
}

func (m DevelopmentMilestone) valid() bool {
	return m.Development.ValidateV7() == nil && m.Milestone.ValidateV7() == nil && m.Certification.ValidateV7() == nil &&
		m.DevelopmentVersion > 0 && m.MilestoneVersion > 0 && m.CertificationVersion > 0
}

// Follow the unique physical parent under row locks. Portfolio memberships,
// associations, inactive intermediate nodes and unrelated developments cannot
// establish authority. A phase and a parcel are the longest valid path.
func (m DevelopmentMilestone) containsProperty(ctx context.Context, tx pgx.Tx, org, property ids.ID) error {
	child := property
	for depth := 0; depth < 3; depth++ {
		var parent ids.ID
		var kind string
		var version int64
		err := tx.QueryRow(ctx, `SELECT p.id,p.kind,p.version FROM inventory_nodes n
 JOIN inventory_edges e ON e.organisation_id=n.organisation_id AND e.child_id=n.id AND e.relation='CONTAINS'
 JOIN inventory_nodes p ON p.organisation_id=e.organisation_id AND p.id=e.parent_id
 JOIN inventory_edge_rules r ON r.parent_kind=p.kind AND r.child_kind=n.kind AND r.relation=e.relation
 WHERE n.organisation_id=$1 AND n.id=$2 AND n.state='ACTIVE' AND p.state='ACTIVE'
 AND ($3 OR n.kind='PROPERTY') FOR SHARE OF n,e,p`, org, child, depth > 0).Scan(&parent, &kind, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return projectConflict()
		}
		if err != nil {
			return err
		}
		if kind == "DEVELOPMENT" && parent == m.Development && version == m.DevelopmentVersion {
			return nil
		}
		if kind != "DEVELOPMENT_PHASE" && kind != "PARCEL" {
			return projectConflict()
		}
		child = parent
	}
	return projectConflict()
}

// execute serializes handovers on the organisation before this check. Require
// the signed partner transition in immutable history as well as the current
// records. A Business user's self-reported attributes cannot certify work.
func (h *Handler) bindMilestone(ctx context.Context, tx pgx.Tx, t tenant, g domainkit.ProjectGrant, m DevelopmentMilestone) error {
	if _, _, err := h.authorize(ctx, tx, "projects:write", "DEVELOPMENT", m.Development, true); err != nil {
		return err
	}
	if err := m.containsProperty(ctx, tx, t.Organisation, g.Property); err != nil {
		return err
	}
	var certified bool
	err := tx.QueryRow(ctx, `SELECT true FROM construction_milestones m
 JOIN progress_certifications c ON c.organisation_id=m.organisation_id AND c.scope_id=m.scope_id
 JOIN operations_history h ON h.organisation_id=c.organisation_id AND h.entity_type='progress_certification'
 AND h.entity_id=c.id AND h.entity_version=c.version AND h.action='CERTIFY'
 AND h.from_state='PROFESSIONAL_REVIEW' AND h.to_state='CERTIFIED'
 AND h.actor_id IS NULL AND h.actor_service='business-operations-service'
 AND starts_with(h.details->>'reason','partner:'||$8||':')
 AND h.details->>'counterparty_reference'=c.counterparty_reference
 JOIN operations_history initial ON initial.organisation_id=c.organisation_id AND initial.entity_type=h.entity_type
 AND initial.entity_id=c.id AND initial.action='CREATED' AND initial.entity_version=1
 AND initial.details->'attributes'->>'milestone_id'=m.id::text
 WHERE m.organisation_id=$1 AND m.scope_kind='DEVELOPMENT' AND m.scope_id=$2
 AND m.id=$3 AND m.version=$4 AND m.state='CERTIFIED' AND m.last_action='CERTIFY'
 AND jsonb_array_length(m.evidence_refs)>0 AND c.scope_kind='DEVELOPMENT'
 AND c.id=$5 AND c.version=$6 AND c.state='CERTIFIED' AND c.last_action='CERTIFY' AND c.last_actor_id IS NULL
 AND c.counterparty_reference=$7 AND c.attributes->>'reported_by_service'=$8
 AND c.attributes->>'reported_by_account'=$9 AND c.attributes->>'milestone_id'=m.id::text
 AND length(btrim(c.attributes->>'professional_verification_reference'))>=3
 AND jsonb_array_length(c.evidence_refs)>0
 AND NOT EXISTS (SELECT 1 FROM business_project_authorizations a
 WHERE a.organisation_id=m.organisation_id AND a.handover->'development_milestone'->>'milestone_id'=m.id::text)
 FOR SHARE OF m,c`, t.Organisation, m.Development, m.Milestone, m.MilestoneVersion, m.Certification, m.CertificationVersion,
		PartnerReference(platform.ProfessionalServicesService, g.Inspector), string(platform.ProfessionalServicesService), g.Inspector.String()).Scan(&certified)
	if errors.Is(err, pgx.ErrNoRows) {
		return projectConflict()
	}
	return err
}
