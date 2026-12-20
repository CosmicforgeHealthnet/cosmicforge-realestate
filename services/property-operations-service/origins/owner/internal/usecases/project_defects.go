package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Defect authority cannot serve as a project grant or reactivate a schedule.
func (s *Service) ProjectDefectAuthority(ctx context.Context, subj authz.Subject, id ids.ID) (domainkit.DefectAuthority, error) {
	var a domainkit.DefectAuthority
	e := s.InTx(ctx, func(ctx context.Context) error {
		p, e := s.loadProjectScope(ctx, subj, id, false, false, true)
		if e != nil {
			return e
		}
		if subj.Kind != authz.KindService {
			if p.Owner != accountOf(subj) {
				return notFound("project_authorization")
			}
			if _, e = s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), p.Grant.Property); e != nil {
				return e
			}
		}
		var r domainkit.ProjectReceipt
		e = mustTx(ctx).QueryRow(ctx, "SELECT handover FROM owner_project_authorizations WHERE id=$1 AND owner_id=$2 AND state='APPROVED' AND handover IS NOT NULL", id, p.Owner).Scan(&r)
		if isNoRows(e) {
			return projectChanged()
		}
		if e != nil {
			return e
		}
		a, e = domainkit.AcceptedProject(p.Grant, p.Schedule, &r, s.now())
		return e
	})
	return a, e
}

func (s *Service) ProjectDefects(ctx context.Context, subj authz.Subject, id ids.ID, in *domainkit.ProjectDefectInput, key, before string) (domainkit.ProjectDefects, error) {
	if subj.Kind == authz.KindService || in != nil && !s.stepUpFresh(subj) {
		return domainkit.ProjectDefects{}, projectChanged()
	}
	a, e := s.ProjectDefectAuthority(ctx, subj, id)
	if e != nil {
		return domainkit.ProjectDefects{}, e
	}
	return a.Defects(withAccountActor(ctx, accountOf(subj)), s.Projects, in, key, before)
}

func (s *Service) BindProjectDefect(ctx context.Context, subj authz.Subject, id ids.ID, v domainkit.ProjectDefects) (domainkit.ProjectDefects, error) {
	a, e := s.ProjectDefectAuthority(ctx, subj, id)
	if e != nil {
		return domainkit.ProjectDefects{}, e
	}
	if a != v.Scope || len(v.Items) != 1 || !v.Items[0].Valid(a) {
		return domainkit.ProjectDefects{}, projectChanged()
	}
	return v, nil
}
