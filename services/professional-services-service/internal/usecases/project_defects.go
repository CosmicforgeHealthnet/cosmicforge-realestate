package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

type defectReview struct {
	Reference ids.ID `json:"reference"`
	Version   int64  `json:"version"`
	Digest    string `json:"digest"`
	Detail    string `json:"detail"`
	Decision  string `json:"decision,omitempty"`
}

// Closed schedules no longer admit any new orders. The source must confirm
// acceptance and its current authority separately for every defect action.
func (s *svc) defectScope(ctx context.Context, id ids.ID, internal bool) (finalInspection, domainkit.DefectAuthority, error) {
	var f finalInspection
	var out domainkit.DefectAuthority
	e := s.rt.Pool.QueryRow(ctx, `SELECT c.version,b.schedule,h.report FROM professional_supply_contracts c
 JOIN professional_supply_boq b ON b.contract_id=c.id AND b.revision=c.boq_version
 JOIN professional_supply_handovers h ON h.contract_id=c.id AND h.version=c.version AND h.state='APPROVED'
 WHERE c.id=$1 AND c.state='APPROVED' AND c.expires_at>clock_timestamp()`, id).Scan(&f.Version, &f.plan, &f.Report)
	if e != nil {
		return f, out, projectErr(e)
	}
	g := f.plan.Grant
	if !f.plan.Valid(s.rt.Now()) || g.Contract != id || g.Contractor == g.Inspector || f.Report == nil || !f.Report.Approved(f.plan, s.rt.Now()) {
		return f, out, projectDenied()
	}
	actor := domainkit.ActorID(ctx)
	org := ""
	if internal {
		principal, e := domainkit.RequireCaller(ctx, platform.IndividualOwnerService, platform.BusinessOperationsService, platform.PropertyOperationsService)
		if e != nil {
			return f, out, e
		}
		source := domainkit.ProjectSourceOf(principal.Service)
		if source == platform.DomainBusinessOperations {
			if principal.Delegation.OrganizationID.ValidateV7() != nil {
				return f, out, projectDenied()
			}
			org = principal.Delegation.OrganizationID.String()
		} else if !principal.Delegation.OrganizationID.IsZero() {
			return f, out, projectDenied()
		}
		if g.Source != source || principal.Delegation.ActorDomain != source || principal.Delegation.ActorID.ValidateV7() != nil || principal.Delegation.ActorID != actor {
			return f, out, projectDenied()
		}
	} else if actor != g.Contractor && actor != g.Inspector {
		return f, out, projectDenied()
	}
	client, path, e := s.projectSource(g.Source, g.ID)
	if e != nil {
		return f, out, e
	}
	var env struct{ Data domainkit.DefectAuthority }
	if e = client.Do(requestcontext.WithOrganization(requestcontext.WithActor(ctx, requestcontext.Actor{}), ids.Nil), httpx.Request{Method: "GET", Path: path + "/defect-authority"}, &env); e != nil {
		return f, out, httpx.ToAppError(e)
	}
	a := env.Data
	if internal && a.Organization != org || a.Contract != id || a.Grant != g.ID || a.Approval != g.Digest || a.Schedule != f.plan.Digest || a.Handover != f.Report.Digest || a.Acceptance.ValidateV7() != nil {
		return f, out, projectDenied()
	}
	f.proofs, e = s.projectProfiles(ctx, g)
	if e == nil {
		e = f.proofs.check(ctx, s.rt.Pool, g)
	}
	return f, a, e
}

func (s *svc) projectDefects(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		id, e := pathID(r, "id")
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		ctx := r.Context()
		f, a, e := s.defectScope(ctx, id, action == "report" || action == "source")
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		actor, g := domainkit.ActorID(ctx), f.plan.Grant
		if action == "read" || action == "source" {
			v, e := s.readDefects(ctx, a, r.URL.Query().Get("before"))
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			domainkit.Data(w, http.StatusOK, v)
			return
		}
		if action == "repair" && actor != g.Contractor || action == "review" && actor != g.Inspector {
			domainkit.Fail(w, r, projectDenied())
			return
		}
		var in domainkit.ProjectDefectInput
		var step defectReview
		var input any = &step
		if action == "report" {
			input = &in
		}
		s.rt.Command(w, r, "project.defect."+action, input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			var none domainkit.Change
			if err := f.proofs.check(ctx, tx, g); err != nil {
				return none, err
			}
			var ok bool
			err := tx.QueryRow(ctx, `SELECT true FROM professional_supply_contracts WHERE id=$1 AND version=$2 AND state='APPROVED'
    AND grant_digest=$3 AND boq_version=$4 AND expires_at>clock_timestamp() FOR UPDATE`, id, f.Version, g.Digest, f.plan.Version).Scan(&ok)
			if err != nil {
				return none, projectErr(err)
			}
			ref := step.Reference
			if action == "report" {
				if !in.Matches(a) {
					return none, projectChanged()
				}
				ref = in.Reference
			} else if ref.ValidateV7() != nil || step.Version < 1 || len(step.Digest) != 64 || len(strings.TrimSpace(step.Detail)) < 3 || len(step.Detail) > 1500 {
				return none, projectChanged()
			}
			var d domainkit.ProjectDefect
			err = tx.QueryRow(ctx, `SELECT item FROM professional_project_defects WHERE contract_id=$1 AND reference=$2 ORDER BY version DESC LIMIT 1`, id, ref).Scan(&d)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return none, err
			}
			if action == "report" {
				if err == nil && d.Report == in && d.Valid(a) {
					// Sent again: the report that is already there.
					return domainkit.Change{Body: domainkit.ProjectDefects{Scope: a, Items: []domainkit.ProjectDefect{d}}}, nil
				}
				if err == nil {
					return none, projectChanged()
				}
				d = domainkit.ProjectDefect{Report: in, Version: 1, State: "REPORTED"}
			} else {
				if err != nil || !d.Valid(a) || d.Version != step.Version || d.Digest != step.Digest {
					return none, projectChanged()
				}
				switch {
				case action == "repair" && (d.State == "RETURNED" || d.State == "REPORTED") && step.Decision == "":
					d.State, d.Remedy, d.Finding = "REPAIRED", step.Detail, ""
				case action == "review" && d.State == "REPAIRED" && (step.Decision == "RESOLVED" || step.Decision == "RETURNED"):
					d.State, d.Finding = step.Decision, step.Detail
				default:
					return none, projectChanged()
				}
				d.Version++
			}
			d.Digest = d.ComputeDigest(a)
			if _, err = tx.Exec(ctx, `INSERT INTO professional_project_defects(contract_id,reference,acceptance_id,handover_digest,version,actor_id,state,item)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, ref, a.Acceptance, a.Handover, d.Version, actor, d.State, d); err != nil {
				return none, err
			}
			ev, err := s.rt.Event(ctx, "professional.project_defect.changed.v1", "project_defect", ref, map[string]any{"id": ref, "contract_id": id, "version": d.Version, "state": d.State})
			if err != nil {
				return none, err
			}
			return domainkit.Change{Body: domainkit.ProjectDefects{Scope: a, Items: []domainkit.ProjectDefect{d}}, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "project.defect." + action, TargetType: "project_defect", TargetID: ref}}, nil
		})
	}
}

func (s *svc) readDefects(ctx context.Context, a domainkit.DefectAuthority, before string) (domainkit.ProjectDefects, error) {
	v := domainkit.ProjectDefects{Scope: a, Items: []domainkit.ProjectDefect{}}
	var cursor *ids.ID
	if before != "" {
		id, err := ids.ParseV7(before)
		if err != nil {
			return v, projectChanged()
		}
		cursor = &id
	}
	rows, e := s.rt.Pool.Query(ctx, `SELECT DISTINCT ON (reference) item FROM professional_project_defects
 WHERE contract_id=$1 AND ($2::uuid IS NULL OR reference<$2) ORDER BY reference DESC,version DESC LIMIT 100`, a.Contract, cursor)
	if e != nil {
		return v, e
	}
	defer rows.Close()
	for rows.Next() {
		var d domainkit.ProjectDefect
		if e = rows.Scan(&d); e != nil {
			return v, e
		}
		if !d.Valid(a) {
			return v, projectDenied()
		}
		v.Items = append(v.Items, d)
	}
	return v, rows.Err()
}
