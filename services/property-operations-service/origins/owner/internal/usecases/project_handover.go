package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Read an existing receipt locally, including after grant expiry. An accepted
// receipt remains historical evidence and does not restore spending power.
func (s *Service) ProjectHandover(ctx context.Context, subj authz.Subject, id ids.ID) (domainkit.ProjectReceipt, error) {
	var result domainkit.ProjectReceipt
	var property ids.ID
	e := s.dbq(ctx).QueryRow(ctx, "SELECT property_id,handover FROM owner_project_authorizations WHERE id=$1 AND owner_id=$2 AND handover IS NOT NULL", id, accountOf(subj)).Scan(&property, &result)
	if e == nil {
		_, e = s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), property)
		return result, e
	}
	if !isNoRows(e) {
		return result, e
	}
	p, e := s.projectSnapshot(ctx, subj, id)
	if e != nil {
		return result, e
	}
	if p.Owner != accountOf(subj) {
		return result, notFound("project_authorization")
	}
	return domainkit.ReadProjectHandover(ctx, s.Projects, p.Schedule, s.now)
}
func (s *Service) ProjectPhoto(ctx context.Context, subj authz.Subject, id ids.ID, in domainkit.ProjectPhoto) (domainkit.VisitLink, error) {
	r, e := s.ProjectHandover(ctx, subj, id)
	if e != nil {
		return domainkit.VisitLink{}, e
	}
	return in.Read(ctx, s.Suppliers, &r, s.now)
}

func (s *Service) AcceptProjectHandover(ctx context.Context, subj authz.Subject, id ids.ID, in ProjectDecision, r domainkit.ProjectReceipt) (domainkit.ProjectReceipt, error) {
	e := s.InTx(ctx, func(ctx context.Context) error {
		p, e := s.loadProject(ctx, subj, id, true, false)
		if e != nil {
			return e
		}
		h := r.Handover
		now := s.now().UTC()
		if r.Acceptance != nil || p.Schedule == nil || p.Schedule.Grant.Digest != p.Grant.Digest || !h.Approved(*p.Schedule, now) || in.Version != h.Version || in.Digest != h.Digest {
			return projectChanged()
		}
		accepted := ids.New()
		r.Acceptance, r.AcceptedAt = &accepted, &now
		tag, e := mustTx(ctx).Exec(ctx, `UPDATE owner_project_authorizations SET handover=$2,handover_by=$3,handover_at=$4 WHERE id=$1 AND state='APPROVED' AND handover IS NULL`, id, r, p.Owner, now)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return projectChanged()
		}
		g := p.Grant
		g.Version += p.Schedule.Version + 1
		return s.publishProject(ctx, g, "HANDOVER_ACCEPTED")
	})
	return r, e
}
