package usecases

import (
	"context"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type ProjectProposal struct {
	Company           *ids.ID   `json:"contractor_company_id,omitempty"`
	DesignAppointment *ids.ID   `json:"design_appointment_id,omitempty"`
	DesignReport      *ids.ID   `json:"design_report_id,omitempty"`
	Property          ids.ID    `json:"property_id" v:"required"`
	Contractor        ids.ID    `json:"contractor_account_id" v:"required"`
	Inspector         ids.ID    `json:"inspector_account_id" v:"required"`
	Scope             string    `json:"scope" v:"required,max=1500"`
	Currency          string    `json:"currency" v:"required,enum=NGN"`
	Budget            int64     `json:"budget_minor" v:"required,min=1"`
	Expires           time.Time `json:"expires_at" v:"required"`
}
type ProjectDecision struct {
	Version int64  `json:"version" v:"required,min=1"`
	Digest  string `json:"digest" v:"required"`
	Reason  string `json:"reason,omitempty" v:"max=1000"`
}
type ProjectChange struct {
	ID      ids.ID `json:"id"`
	Version int64  `json:"version"`
	State   string `json:"state"`
}

func init() {
	produces("owner.project_authorization.changed.v1", "project_authorization", "Property project authorization or schedule decision changed.", "Professional Services", ProjectChange{})
}

func projectChanged() error {
	return conflict("PROJECT_AUTHORITY_CHANGED", "Refresh the property, consent, spending limit and exact project version.")
}
func (s *Service) publishProject(ctx context.Context, g domainkit.ProjectGrant, state string) error {
	if e := s.record(ctx, "project.authority.changed", "project_authorization", g.ID, map[string]any{"version": g.Version, "state": state}, nil); e != nil {
		return e
	}
	return s.publish(ctx, "owner.project_authorization.changed.v1", "project_authorization", g.ID, ProjectChange{g.ID, g.Version, state})
}

type ownerProject struct {
	Grant            domainkit.ProjectGrant
	Authority, Owner ids.ID
	Revision         int64
	Schedule         *domainkit.ProjectSchedule
}

// Both the confirmed ownership record and the primary owner's identity must
// remain current. A transfer or replacement claim cannot inherit approval.
func (s *Service) projectAuthority(ctx context.Context, property, owner ids.ID) (ids.ID, int64, error) {
	var authority ids.ID
	var revision int64
	e := s.dbq(ctx).QueryRow(ctx, `SELECT r.id,r.version FROM properties p JOIN owner_accounts a ON a.account_id=p.owner_account_id
 JOIN ownership_records r ON r.property_id=p.id AND r.is_primary AND r.claimant_account_id=a.account_id
 WHERE p.id=$1 AND a.account_id=$2 AND p.status='ACTIVE' AND a.status='ACTIVE' AND r.status='VERIFIED'
 AND (r.expires_at IS NULL OR r.expires_at>$3) AND EXISTS(SELECT FROM verification_links v WHERE v.verification_type='IDENTITY'
 AND v.account_id=a.account_id AND v.status='VERIFIED' AND (v.expires_at IS NULL OR v.expires_at>$3) FOR SHARE OF v)
 FOR SHARE OF p,r,a`, property, owner, s.now()).Scan(&authority, &revision)
	if isNoRows(e) {
		e = projectChanged()
	}
	return authority, revision, e
}

func (s *Service) ProposeProject(ctx context.Context, subj authz.Subject, in ProjectProposal) (domainkit.ProjectGrant, error) {
	g := domainkit.ProjectGrant{ID: ids.New(), Source: platform.DomainIndividualOwner, Property: in.Property, Project: ids.New(), Approval: ids.New(), Contract: ids.New(), Company: in.Company, Contractor: in.Contractor, Inspector: in.Inspector, Version: 1, Scope: strings.TrimSpace(in.Scope), Currency: in.Currency, Budget: in.Budget, Expires: in.Expires.UTC().Truncate(time.Microsecond), State: "APPROVED"}
	if !g.BindDesign(in.DesignAppointment, in.DesignReport) {
		return domainkit.ProjectGrant{}, apperrors.InvalidRequest("Design appointment and report identifiers must be provided together.")
	}
	g.Digest = g.ComputeDigest()
	if !g.Valid(s.now()) {
		return domainkit.ProjectGrant{}, apperrors.InvalidRequest("Choose a scope, NGN ceiling, future expiry and distinct contractor and inspector.")
	}
	g.State = "PENDING"
	g.Digest = g.ComputeDigest()
	e := s.InTx(ctx, func(ctx context.Context) error {
		if _, e := s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), g.Property); e != nil {
			return e
		}
		if !s.stepUpFresh(subj) {
			return apperrors.PermissionDenied("Reauthenticate to propose a project.")
		}
		owner := accountOf(subj)
		authority, revision, e := s.projectAuthority(ctx, g.Property, owner)
		if e != nil {
			return e
		}
		if e = s.checkProjectDesign(ctx, owner, g); e != nil {
			return e
		}
		tx := mustTx(ctx)
		_, e = tx.Exec(ctx, `INSERT INTO owner_project_authorizations(id,owner_id,property_id,authority_id,authority_version,project_id,contract_id,approval_id,grant_data,state,created_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'PENDING',$10)`, g.ID, owner, g.Property, authority, revision, g.Project, g.Contract, g.Approval, g, s.now())
		if e != nil {
			return e
		}
		parties, e := s.q.ActivePrincipalParties(ctx, tx, g.Property)
		if e != nil {
			return e
		}
		for _, p := range parties {
			if p.AccountID == nil || *p.AccountID == owner {
				continue
			}
			_, e = s.q.InsertOwnershipConsent(ctx, tx, db.InsertOwnershipConsentParams{ID: ids.New(), PropertyID: g.Property, PartyID: p.ID, ActionType: "PROJECT_SUPPLY", TargetType: "project_authorization", TargetID: g.ID, RequestedByAccount: owner, ExpiresAt: s.now().Add(s.Policy.Domain.ConsentTTL), CreatedAt: s.now()})
			if e != nil {
				return e
			}
		}
		return s.publishProject(ctx, g, g.State)
	})
	return g, e
}

// Only an accepted signed report from an existing property engagement can
// support the design reference. Professional Services also checks its author.
func (s *Service) checkProjectDesign(ctx context.Context, owner ids.ID, g domainkit.ProjectGrant) error {
	if g.DesignAppointment == nil {
		return nil
	}
	var report ids.ID
	e := s.dbq(ctx).QueryRow(ctx, `SELECT report_media_id FROM professional_appointments
 WHERE id=$1 AND owner_account_id=$2 AND property_id=$3 AND sale_id IS NULL AND status='ACCEPTED'
 AND report_signed AND report_media_id IS NOT NULL AND purpose IN ('OTHER','SURVEY') FOR SHARE`, *g.DesignAppointment, owner, g.Property).Scan(&report)
	if isNoRows(e) {
		return projectChanged()
	}
	if e != nil {
		return e
	}
	if !g.MatchesDesign(report) {
		return projectChanged()
	}
	return nil
}

func (s *Service) loadProject(ctx context.Context, subj authz.Subject, id ids.ID, write, revoking bool) (ownerProject, error) {
	return s.loadProjectScope(ctx, subj, id, write, revoking, false)
}
func (s *Service) loadProjectScope(ctx context.Context, subj authz.Subject, id ids.ID, write, revoking, defects bool) (ownerProject, error) {
	var p ownerProject
	internal := subj.Kind == authz.KindService
	if internal && (subj.Service != platform.ProfessionalServicesService || write) {
		return p, apperrors.PermissionDenied("Signed Professional Services authorization required.")
	}
	var closed bool
	sql := `SELECT grant_data,authority_id,owner_id,authority_version,schedule,handover IS NOT NULL FROM owner_project_authorizations WHERE id=$1`
	if write {
		sql += " FOR UPDATE"
	} else {
		sql += " FOR SHARE"
	}
	e := s.dbq(ctx).QueryRow(ctx, sql, id).Scan(&p.Grant, &p.Authority, &p.Owner, &p.Revision, &p.Schedule, &closed)
	if isNoRows(e) {
		return p, notFound("project_authorization")
	}
	if e != nil {
		return p, e
	}
	g := p.Grant
	if internal && closed != defects || defects && !closed {
		return p, projectChanged()
	}
	if !internal {
		if accountOf(subj) != p.Owner {
			if write {
				return p, notFound("project_authorization")
			}
			var coowner bool
			e = s.dbq(ctx).QueryRow(ctx, `SELECT EXISTS(SELECT FROM ownership_consents c JOIN ownership_parties op ON op.id=c.party_id AND op.status='ACTIVE'
 WHERE c.action_type='PROJECT_SUPPLY' AND c.target_id=$1 AND c.expires_at>$2 AND op.account_id=$3)`, id, s.now(), accountOf(subj)).Scan(&coowner)
			if e != nil {
				return p, e
			}
			if !coowner {
				return p, notFound("project_authorization")
			}
		}
		if write && closed {
			return p, projectChanged()
		}
		if write && !s.stepUpFresh(subj) {
			return p, apperrors.PermissionDenied("Reauthenticate before changing project authority.")
		}
		if revoking {
			return p, nil
		}
	}
	authority, revision, e := s.projectAuthority(ctx, g.Property, p.Owner)
	if e != nil {
		return p, e
	}
	if authority != p.Authority || revision != p.Revision || g.Digest != g.ComputeDigest() || !g.Expires.After(s.now()) {
		return p, projectChanged()
	}
	if e = s.checkProjectDesign(ctx, p.Owner, g); e != nil {
		return p, e
	}
	if internal || g.State == "APPROVED" || write {
		ok, _, e := s.consentSatisfied(ctx, g.Property, "PROJECT_SUPPLY", id, p.Owner)
		if e != nil {
			return p, e
		}
		if !ok {
			return p, projectChanged()
		}
	}
	if g.State == "APPROVED" {
		var committed bool
		err := s.dbq(ctx).QueryRow(ctx, "SELECT EXISTS(SELECT FROM owner_project_commitments WHERE grant_id=$1 AND digest=$2 AND amount_minor=$3 AND currency=$4 FOR SHARE)", g.ID, g.Digest, g.Budget, g.Currency).Scan(&committed)
		if err != nil {
			return p, err
		}
		if !committed {
			return p, projectChanged()
		}
	}
	if internal && !g.Valid(s.now()) {
		return p, projectChanged()
	}
	return p, nil
}

// Hold the project row across all local authority checks, then release it
// before contacting Professional Services.
func (s *Service) projectSnapshot(ctx context.Context, subj authz.Subject, id ids.ID) (ownerProject, error) {
	var p ownerProject
	e := s.InTx(ctx, func(ctx context.Context) error {
		var err error
		p, err = s.loadProject(ctx, subj, id, false, false)
		return err
	})
	return p, e
}

func (s *Service) ReadProject(ctx context.Context, subj authz.Subject, id ids.ID) (domainkit.ProjectGrant, error) {
	p, e := s.projectSnapshot(ctx, subj, id)
	return p.Grant, e
}

func (s *Service) DecideProject(ctx context.Context, subj authz.Subject, id ids.ID, in ProjectDecision, revoke bool) (domainkit.ProjectGrant, error) {
	var g domainkit.ProjectGrant
	e := s.InTx(ctx, func(ctx context.Context) error {
		p, e := s.loadProject(ctx, subj, id, true, revoke)
		if e != nil {
			return e
		}
		g = p.Grant
		if g.Version != in.Version || g.Digest != in.Digest || g.State == "REVOKED" {
			return projectChanged()
		}
		tx := mustTx(ctx)
		var reason *string
		g.Version++
		if revoke {
			if len(strings.TrimSpace(in.Reason)) < 3 || len(in.Reason) > 1000 {
				return apperrors.InvalidRequest("Include a revocation reason.")
			}
			reason = &in.Reason
			g.State = "REVOKED"
		} else {
			if g.State != "PENDING" {
				return projectChanged()
			}
			g.State = "APPROVED"
		}
		g.Digest = g.ComputeDigest()
		if !revoke {
			if !g.Valid(s.now()) {
				return projectChanged()
			}
			_, e = tx.Exec(ctx, "INSERT INTO owner_project_commitments(grant_id,digest,amount_minor,currency,committed_at) VALUES($1,$2,$3,$4,$5)", id, g.Digest, g.Budget, g.Currency, s.now())
			if e != nil {
				return e
			}
		}
		_, e = tx.Exec(ctx, "UPDATE owner_project_authorizations SET grant_data=$2,state=$3,revoked_reason=$4 WHERE id=$1", id, g, g.State, reason)
		if e != nil {
			return e
		}
		event := g
		if p.Schedule != nil {
			event.Version += p.Schedule.Version
		}
		return s.publishProject(ctx, event, g.State)
	})
	return g, e
}

// The signed source reads the inspector-reviewed schedule by contract. A
// merchant cannot supply substitute lines or ask the owner to sign raw JSON.
func (s *Service) ProjectSchedule(ctx context.Context, subj authz.Subject, id ids.ID, digest string) (domainkit.ProjectSchedule, error) {
	var out domainkit.ProjectSchedule
	p, e := s.projectSnapshot(ctx, subj, id)
	if e != nil {
		return out, e
	}
	if !p.Grant.Valid(s.now()) {
		return out, projectChanged()
	}
	if p.Schedule != nil && (subj.Kind == authz.KindService || digest == "" || digest == p.Schedule.Digest) {
		out = *p.Schedule
	} else {
		if subj.Kind == authz.KindService || accountOf(subj) != p.Owner {
			return out, projectChanged()
		}
		if s.Projects == nil {
			return out, unavailable("Project review", "professional-services-service")
		}
		var env struct{ Data domainkit.ProjectSchedule }
		e = s.Projects.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/professionals/project-contracts/" + p.Grant.Contract.String() + "/schedule"}, &env)
		if e != nil {
			return out, httpx.ToAppError(e)
		}
		out = env.Data
	}
	if !out.Valid(s.now()) || out.Grant.Digest != p.Grant.Digest || ((subj.Kind == authz.KindService || digest != "") && digest != out.Digest) {
		return out, projectChanged()
	}
	return out, nil
}

func (s *Service) ApproveSchedule(ctx context.Context, subj authz.Subject, id ids.ID, in ProjectDecision, schedule domainkit.ProjectSchedule) (domainkit.ProjectSchedule, error) {
	e := s.InTx(ctx, func(ctx context.Context) error {
		p, e := s.loadProject(ctx, subj, id, true, false)
		if e != nil {
			return e
		}
		if !schedule.Replaces(p.Schedule) || !schedule.Valid(s.now()) || schedule.Grant.Digest != p.Grant.Digest || in.Version != schedule.Version || in.Digest != schedule.Digest {
			return projectChanged()
		}
		if p.Schedule != nil {
			if _, e = mustTx(ctx).Exec(ctx, `INSERT INTO owner_project_schedule_history(grant_id,revision,schedule,replaced_by)
 SELECT id,$2,schedule,$3 FROM owner_project_authorizations WHERE id=$1`, id, p.Schedule.Version, schedule.Digest); e != nil {
				return e
			}
		}
		_, e = mustTx(ctx).Exec(ctx, "UPDATE owner_project_authorizations SET schedule=$2 WHERE id=$1", id, schedule)
		if e != nil {
			return e
		}
		event := p.Grant
		event.Version += schedule.Version
		return s.publishProject(ctx, event, "SCHEDULE_APPROVED")
	})
	return schedule, e
}
