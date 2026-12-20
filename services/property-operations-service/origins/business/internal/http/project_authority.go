package businesshttp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

type ProjectAuthorityProposal struct {
	Company           *ids.ID   `json:"contractor_company_id,omitempty"`
	DesignAppointment *ids.ID   `json:"design_appointment_id,omitempty"`
	DesignReport      *ids.ID   `json:"design_report_id,omitempty"`
	Property          ids.ID    `json:"property_id"`
	Budget            ids.ID    `json:"budget_id"`
	Line              int       `json:"budget_line_no"`
	Contractor        ids.ID    `json:"contractor_account_id"`
	Inspector         ids.ID    `json:"inspector_account_id"`
	Scope             string    `json:"scope"`
	Currency          string    `json:"currency"`
	Amount            int64     `json:"budget_minor"`
	Expires           time.Time `json:"expires_at"`
}
type ProjectAuthorityDecision struct {
	Version  int64  `json:"version"`
	Digest   string `json:"digest"`
	Approval ids.ID `json:"approval_id,omitempty"`
	Reason   string `json:"reason"`
}
type businessProject struct {
	Receipt              *domainkit.ProjectReceipt
	Organisation, Budget ids.ID
	Line                 int
	Grant                domainkit.ProjectGrant
	Schedule             *domainkit.ProjectSchedule
}

func projectConflict() error {
	return apperrors.Conflict("PROJECT_AUTHORITY_CHANGED", "Refresh property authority, budget, approvals and exact project version.")
}
func projectMissing() error {
	return apperrors.NotFound("PROJECT_NOT_FOUND", "No accessible project authority.")
}
func (h *Handler) projectEvent(ctx context.Context, tx pgx.Tx, t tenant, g domainkit.ProjectGrant, from, state string, version int64) error {
	return h.opsCommit(ctx, tx, t, g.Property, g.ID, "project_authorization", "DECISION", from, state, "project.authorization.changed.v1", version, map[string]any{"grant_version": g.Version, "digest": g.Digest})
}

// Budget and cost centre must both belong to the same organisation, and
// the cost centre must name the exact property. The organisation lock also
// serializes ordinary expenses against these commitments.
func (h *Handler) checkProjectScope(ctx context.Context, tx pgx.Tx, t tenant, p businessProject, commit bool) error {
	if e := h.commercialGate(ctx, tx, t, p.Grant.Property); e != nil {
		return e
	}
	if p.Grant.DesignAppointment != nil {
		var reports []ids.ID
		e := tx.QueryRow(ctx, `SELECT evidence_refs FROM professional_appointments WHERE organisation_id=$1 AND id=$2 AND property_id=$3
 AND state='COMPLETED' AND kind IN ('ARCHITECT','ENGINEER') FOR SHARE`, t.Organisation, *p.Grant.DesignAppointment, p.Grant.Property).Scan(&reports)
		if errors.Is(e, pgx.ErrNoRows) {
			return projectConflict()
		}
		if e != nil {
			return e
		}
		found := false
		for _, id := range reports {
			if p.Grant.MatchesDesign(id) {
				found = true
				break
			}
		}
		if !found {
			return projectConflict()
		}
	}
	var ok bool
	e := tx.QueryRow(ctx, `SELECT true FROM budgets b JOIN cost_centres c ON c.id=b.cost_centre_id
 JOIN budget_lines l ON l.budget_id=b.id JOIN fiscal_periods f ON f.id=b.fiscal_period_id
 WHERE b.organisation_id=$1 AND b.id=$2 AND b.state='ACTIVE' AND l.line_no=$3 AND c.property_id=$4 AND c.state='ACTIVE'
 AND b.currency=$5 AND l.category IN ('CAPEX','MAINTENANCE','PROFESSIONAL_SERVICES')
 AND f.state='OPEN' AND f.starts_on<=$6::timestamptz::date AND f.ends_on>=$7::timestamptz::date
 AND EXISTS(SELECT FROM verification_links v WHERE v.organisation_id=$1 AND v.purpose='KYB'
 AND v.provider_status='VERIFIED' AND (v.expires_at IS NULL OR v.expires_at>$6) FOR SHARE OF v)
 FOR SHARE OF b,c,f`, t.Organisation, p.Budget, p.Line, p.Grant.Property, p.Grant.Currency, h.Auth.Service.Now().UTC(), p.Grant.Expires).Scan(&ok)
	if errors.Is(e, pgx.ErrNoRows) {
		return projectConflict()
	}
	if e != nil {
		return e
	}
	if commit {
		ceiling, _, used, e := budgetUsage(ctx, tx, t.Organisation, p.Budget, p.Line)
		if e != nil {
			return e
		}
		if p.Grant.Budget > ceiling-used {
			return apperrors.Conflict("BUDGET_EXCEEDED", "The approved line no longer covers the project.")
		}
	}
	return nil
}

func (h *Handler) projectPropose(w http.ResponseWriter, r *http.Request) {
	var in ProjectAuthorityProposal
	if !decode(w, r, &in) {
		return
	}
	h.financeCommand(w, r, "project-propose", "finance:write", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		if _, _, e := h.authorize(ctx, tx, "projects:write", "PROPERTY", in.Property, true); e != nil {
			return 0, nil, e
		}
		g := domainkit.ProjectGrant{ID: ids.New(), Source: platform.DomainBusinessOperations, Property: in.Property, Project: ids.New(), Approval: ids.New(), Contract: ids.New(), Company: in.Company, Contractor: in.Contractor, Inspector: in.Inspector, Version: 1, Scope: strings.TrimSpace(in.Scope), Currency: in.Currency, Budget: in.Amount, Expires: in.Expires.UTC().Truncate(time.Microsecond), State: "APPROVED"}
		if !g.BindDesign(in.DesignAppointment, in.DesignReport) {
			return 0, nil, apperrors.InvalidRequest("Design appointment and report identifiers must be provided together.")
		}
		g.Digest = g.ComputeDigest()
		if !g.Valid(h.Auth.Service.Now()) || in.Budget.ValidateV7() != nil || in.Line <= 0 {
			return 0, nil, apperrors.InvalidRequest("Choose a property, budget line, scope, NGN ceiling, distinct professionals and future expiry.")
		}
		g.State = "PENDING"
		g.Approval = ids.Nil
		g.Digest = g.ComputeDigest()
		p := businessProject{Organisation: t.Organisation, Budget: in.Budget, Line: in.Line, Grant: g}
		if e := h.checkProjectScope(ctx, tx, t, p, true); e != nil {
			return 0, nil, e
		}
		_, e := tx.Exec(ctx, `INSERT INTO business_project_authorizations(id,organisation_id,property_id,created_by,budget_id,budget_line_no,project_id,contract_id,grant_data,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'PENDING')`, g.ID, t.Organisation, g.Property, t.Account, p.Budget, p.Line, g.Project, g.Contract, g)
		if e != nil {
			return 0, nil, e
		}
		return 201, g, h.projectEvent(ctx, tx, t, g, "", "PENDING", 1)
	})
}

func projectLookup(ctx context.Context, tx pgx.Tx, id, org ids.ID, write bool) (businessProject, error) {
	var p businessProject
	sql := `SELECT organisation_id,budget_id,budget_line_no,grant_data,schedule,handover FROM business_project_authorizations
 WHERE id=$1 AND organisation_id=$2`
	if write {
		sql += " FOR UPDATE"
	} else {
		sql += " FOR SHARE"
	}
	e := tx.QueryRow(ctx, sql, id, org).Scan(&p.Organisation, &p.Budget, &p.Line, &p.Grant, &p.Schedule, &p.Receipt)
	if errors.Is(e, pgx.ErrNoRows) {
		return p, projectMissing()
	}
	if e == nil && (p.Grant.ID != id || p.Grant.Digest != p.Grant.ComputeDigest()) {
		return p, projectConflict()
	}
	return p, e
}

func (h *Handler) projectSnapshot(ctx context.Context, id ids.ID, internal bool) (businessProject, error) {
	return h.projectSnapshotFor(ctx, id, internal, false)
}
func (h *Handler) projectSnapshotFor(ctx context.Context, id ids.ID, internal, defects bool) (businessProject, error) {
	var p businessProject
	e := database.WithTx(ctx, h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var t tenant
		var err error
		if internal {
			principal, ok := serviceauth.PrincipalFrom(ctx)
			if !ok || principal.Service != platform.ProfessionalServicesService {
				return apperrors.PermissionDenied("Signed Professional Services authorization required.")
			}
			err = tx.QueryRow(ctx, `SELECT o.id,o.state FROM organisations o JOIN business_project_authorizations a ON a.organisation_id=o.id
 WHERE a.id=$1 FOR SHARE OF o`, id).Scan(&t.Organisation, &t.State)
			if errors.Is(err, pgx.ErrNoRows) {
				return projectMissing()
			}
			if err != nil {
				return err
			}
			if scope := principal.Delegation.OrganizationID; !scope.IsZero() && scope != t.Organisation {
				return projectMissing()
			}
		} else {
			t, _, err = h.authorize(ctx, tx, "finance:read", "COMPANY", ids.Nil, false)
			if err != nil {
				return err
			}
		}
		p, err = projectLookup(ctx, tx, id, t.Organisation, false)
		if err != nil {
			return err
		}
		if !internal {
			if _, _, err = h.authorize(ctx, tx, "projects:read", "PROPERTY", p.Grant.Property, false); err != nil {
				return err
			}
		}
		if internal && !defects && p.Receipt != nil || defects && p.Receipt == nil {
			return projectConflict()
		}
		if defects {
			var approved bool
			if err = tx.QueryRow(ctx, `SELECT true FROM business_project_authorizations p JOIN approval_requests a ON a.id=p.handover_approval_id AND a.organisation_id=p.organisation_id
 WHERE p.id=$1 AND p.organisation_id=$2 AND p.state='APPROVED' AND a.state='APPROVED' AND a.consumed_at IS NOT NULL AND a.id=$3 FOR SHARE OF a`, id, t.Organisation, p.Receipt.Acceptance).Scan(&approved); errors.Is(err, pgx.ErrNoRows) {
				return projectConflict()
			} else if err != nil {
				return err
			}
		}
		if internal || p.Grant.State == "APPROVED" {
			return h.checkApprovedProject(ctx, tx, t, p)
		}
		return nil
	})
	return p, e
}

func (h *Handler) projectSchedule(ctx context.Context, p businessProject, internal bool, digest string) (domainkit.ProjectSchedule, error) {
	var out domainkit.ProjectSchedule
	if !p.Grant.Valid(h.Auth.Service.Now()) {
		return out, projectConflict()
	}
	if p.Schedule != nil && (internal || digest == "" || digest == p.Schedule.Digest) {
		out = *p.Schedule
	} else {
		if internal {
			return out, projectConflict()
		}
		if h.Projects == nil {
			return out, apperrors.Unavailable("Professional schedule review unavailable.")
		}
		var env struct{ Data domainkit.ProjectSchedule }
		if e := h.Projects.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/professionals/project-contracts/" + p.Grant.Contract.String() + "/schedule"}, &env); e != nil {
			return out, httpx.ToAppError(e)
		}
		out = env.Data
	}
	if !out.Valid(h.Auth.Service.Now()) || out.Grant.Digest != p.Grant.Digest || ((internal || digest != "") && digest != out.Digest) {
		return out, projectConflict()
	}
	return out, nil
}

func (h *Handler) projectRead(internal, schedule bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathCommercialID(r)
		if e != nil {
			reply(w, r, 0, nil, e)
			return
		}
		p, e := h.projectSnapshot(r.Context(), id, internal)
		if e != nil {
			reply(w, r, 0, nil, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if schedule {
			out, e := h.projectSchedule(r.Context(), p, internal, r.URL.Query().Get("digest"))
			reply(w, r, 200, out, e)
			return
		}
		reply(w, r, 200, p.Grant, nil)
	}
}

func (h *Handler) decideProject(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathCommercialID(r)
		if e != nil {
			reply(w, r, 0, nil, e)
			return
		}
		var input ProjectAuthorityDecision
		if !decode(w, r, &input) {
			return
		}
		if !validStaffReason(input.Reason) || input.Version < 1 || len(input.Digest) != 64 {
			reply(w, r, 0, nil, apperrors.InvalidRequest("Version, exact digest and decision reason required."))
			return
		}
		var schedule domainkit.ProjectSchedule
		if action == "schedule" {
			p, e := h.projectSnapshot(r.Context(), id, false)
			if e != nil {
				reply(w, r, 0, nil, e)
				return
			}
			schedule, e = h.projectSchedule(r.Context(), p, false, input.Digest)
			if e != nil {
				reply(w, r, 0, nil, e)
				return
			}
		}
		h.financeCommand(w, r, "project-"+action+":"+id.String(), "finance:approve", true, input, func(ctx context.Context, tx pgx.Tx, t tenant, target workforce.Target) (int, any, error) {
			p, e := projectLookup(ctx, tx, id, t.Organisation, true)
			if e != nil {
				return 0, nil, e
			}
			g := p.Grant
			if _, _, e = h.authorize(ctx, tx, "projects:write", "PROPERTY", g.Property, true); e != nil {
				return 0, nil, e
			}
			if p.Receipt != nil || g.State == "REVOKED" || action != "schedule" && (input.Version != g.Version || input.Digest != g.Digest) {
				return 0, nil, projectConflict()
			}
			if action == "revoke" {
				from := g.State
				g.State = "REVOKED"
				g.Version++
				g.Digest = g.ComputeDigest()
				if _, e = tx.Exec(ctx, `UPDATE business_project_authorizations SET grant_data=$2,state='REVOKED',revoked_reason=$3 WHERE id=$1`, id, g, input.Reason); e != nil {
					return 0, nil, e
				}
				// An approved schedule may already have outstanding supply obligations.
				// Preserve that reservation pending independent reconciliation.
				if p.Schedule == nil {
					if _, e = tx.Exec(ctx, "UPDATE business_project_commitments SET released_at=clock_timestamp() WHERE grant_id=$1 AND released_at IS NULL", id); e != nil {
						return 0, nil, e
					}
				}
				eventVersion := g.Version
				if p.Schedule != nil {
					eventVersion += p.Schedule.Version
				}
				return 200, g, h.projectEvent(ctx, tx, t, g, from, g.State, eventVersion)
			}
			if e = h.checkProjectScope(ctx, tx, t, p, action == "approve"); e != nil {
				return 0, nil, e
			}
			operation := map[string]any{"project_authorization_id": id, "digest": input.Digest, "budget_id": p.Budget, "budget_line_no": p.Line, "decision": action}
			if e = h.requireCommercialApproval(ctx, tx, t, "COMMERCIAL_EXPENSE_APPROVAL", target.Scope, input.Approval, operation, "", &g.Budget, g.Currency); e != nil {
				return 0, nil, e
			}
			if action == "schedule" {
				if !schedule.Replaces(p.Schedule) || !schedule.Valid(h.Auth.Service.Now()) || schedule.Grant.Digest != g.Digest || input.Version != schedule.Version {
					return 0, nil, projectConflict()
				}
				if p.Schedule != nil {
					if _, e = tx.Exec(ctx, `INSERT INTO business_project_schedule_history(grant_id,revision,schedule,approval_id,replaced_by)
 SELECT id,$2,schedule,schedule_approval_id,$3 FROM business_project_authorizations WHERE id=$1`, id, p.Schedule.Version, schedule.Digest); e != nil {
						return 0, nil, e
					}
				}
				if _, e = tx.Exec(ctx, "UPDATE business_project_authorizations SET schedule=$2,schedule_approval_id=$3 WHERE id=$1", id, schedule, input.Approval); e != nil {
					return 0, nil, e
				}
				return 200, schedule, h.projectEvent(ctx, tx, t, g, g.State, "SCHEDULE_APPROVED", g.Version+schedule.Version)
			}
			if g.State != "PENDING" {
				return 0, nil, projectConflict()
			}
			g.State = "APPROVED"
			g.Approval = input.Approval
			g.Version++
			g.Digest = g.ComputeDigest()
			if !g.Valid(h.Auth.Service.Now()) {
				return 0, nil, projectConflict()
			}
			if _, e = tx.Exec(ctx, "UPDATE business_project_authorizations SET grant_data=$2,state='APPROVED',approval_id=$3 WHERE id=$1", id, g, input.Approval); e != nil {
				return 0, nil, e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO business_project_commitments(grant_id,organisation_id,budget_id,budget_line_no,amount_minor,digest)
 VALUES($1,$2,$3,$4,$5,$6)`, id, t.Organisation, p.Budget, p.Line, g.Budget, g.Digest); e != nil {
				return 0, nil, e
			}
			return 200, g, h.projectEvent(ctx, tx, t, g, "PENDING", "APPROVED", g.Version)
		})
	}
}

func (h *Handler) checkApprovedProject(ctx context.Context, tx pgx.Tx, t tenant, p businessProject) error {
	if !p.Grant.Valid(h.Auth.Service.Now()) {
		return projectConflict()
	}
	if err := h.checkProjectScope(ctx, tx, t, p, false); err != nil {
		return err
	}
	var ok bool
	err := tx.QueryRow(ctx, `SELECT true FROM business_project_commitments c JOIN approval_requests a ON a.organisation_id=c.organisation_id
 WHERE c.grant_id=$1 AND c.amount_minor=$2 AND c.digest=$3 AND c.released_at IS NULL AND a.id=$4 AND a.state='APPROVED' AND a.consumed_at IS NOT NULL
 AND EXISTS(SELECT FROM business_project_authorizations p WHERE p.id=c.grant_id AND p.approval_id=a.id AND
 (p.schedule IS NULL OR EXISTS(SELECT FROM approval_requests sa WHERE sa.id=p.schedule_approval_id AND sa.organisation_id=p.organisation_id AND sa.state='APPROVED' AND sa.consumed_at IS NOT NULL FOR SHARE OF sa)))
 FOR SHARE OF c,a`,
		p.Grant.ID, p.Grant.Budget, p.Grant.Digest, p.Grant.Approval).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return projectConflict()
	}
	return err
}
