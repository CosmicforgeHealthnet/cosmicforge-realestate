package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Read or link existing maintenance under the owner's current authority. The
// contractor grant itself remains closed and may have expired since acceptance.
func (s *Service) ProjectAftercare(ctx context.Context, subj authz.Subject, id ids.ID, in *domainkit.ProjectAftercareInput) (domainkit.ProjectAftercare, error) {
	var a domainkit.ProjectAftercare
	err := s.InTx(ctx, func(ctx context.Context) error {
		tx := mustTx(ctx)
		owner := accountOf(subj)
		var p ownerProject
		var r domainkit.ProjectReceipt
		sql := `SELECT grant_data,authority_id,authority_version,handover,schedule FROM owner_project_authorizations
 WHERE id=$1 AND owner_id=$2 AND handover IS NOT NULL AND schedule IS NOT NULL`
		if in != nil {
			sql += " FOR UPDATE"
		} else {
			sql += " FOR SHARE"
		}
		e := tx.QueryRow(ctx, sql, id, owner).Scan(&p.Grant, &p.Authority, &p.Revision, &r, &p.Schedule)
		if isNoRows(e) {
			return notFound("project_authorization")
		}
		if e != nil {
			return e
		}
		g := p.Grant
		if _, e = s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), g.Property); e != nil {
			return e
		}
		auth, revision, e := s.projectAuthority(ctx, g.Property, owner)
		if e != nil {
			return e
		}
		if auth != p.Authority || revision != p.Revision {
			return projectChanged()
		}
		maintenance, assets := authz.Read(authz.CapMaintenanceReq), authz.Read(authz.CapAssetsManage)
		if in != nil {
			maintenance, assets = authz.Do(authz.CapMaintenanceReq), authz.Do(authz.CapAssetsManage)
		}
		if _, e = s.authorize(ctx, subj, maintenance, g.Property); e != nil {
			return e
		}
		if _, e = s.authorize(ctx, subj, assets, g.Property); e != nil {
			return e
		}
		if in != nil {
			if !s.stepUpFresh(subj) || !in.Matches(&r) {
				return projectChanged()
			}
			tag, e := tx.Exec(ctx, `WITH eligible AS (
 SELECT c.id AS cleaning,s.id AS schedule FROM maintenance_requests c JOIN preventive_schedules s ON s.property_id=c.property_id
 WHERE c.property_id=$1 AND c.id=$2 AND s.id=$3 AND c.category='CLEANING' AND c.preventive_schedule_id IS NULL
 AND c.status NOT IN ('CANCELLED','DISPUTED') AND s.status='ACTIVE' AND c.created_at >= $4 AND s.created_at >= $4
 FOR SHARE OF c,s)
 INSERT INTO owner_project_aftercare(authorization_id,acceptance_id,digest,cleaning_id,schedule_id,linked_by,linked_at)
 SELECT $5,$6,$7,cleaning,schedule,$8,$9 FROM eligible ON CONFLICT DO NOTHING`,
				g.Property, in.Cleaning, in.Schedule, *r.AcceptedAt, id, in.Acceptance, in.Digest, owner, s.now())
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return projectChanged()
			}
			g.Version += p.Schedule.Version + 2
			if e = s.publishProject(ctx, g, "AFTERCARE_LINKED"); e != nil {
				return e
			}
		}
		e = tx.QueryRow(ctx, `SELECT a.authorization_id,c.property_id,a.linked_at,a.acceptance_id,a.digest,a.cleaning_id,a.schedule_id,
 c.status,s.status,s.interval_days,s.next_due_on::text,o.id,o.due_on::text,o.status
 FROM owner_project_aftercare a
 JOIN maintenance_requests c ON c.id=a.cleaning_id AND c.property_id=$2
 JOIN preventive_schedules s ON s.id=a.schedule_id AND s.property_id=$2
 LEFT JOIN LATERAL (SELECT id,due_on,status FROM maintenance_requests
 WHERE preventive_schedule_id=s.id AND property_id=$2 ORDER BY due_on DESC LIMIT 1) o ON true
 WHERE a.authorization_id=$1`, id, g.Property).Scan(&a.Project, &a.Property, &a.LinkedAt, &a.Work.Acceptance, &a.Work.Digest, &a.Work.Cleaning, &a.Work.Schedule, &a.CleaningState, &a.ScheduleState, &a.IntervalDays, &a.NextDue, &a.Occurrence, &a.DueOn, &a.OccurrenceState)
		if isNoRows(e) {
			return notFound("project_aftercare")
		}
		return e
	})
	return a, err
}
