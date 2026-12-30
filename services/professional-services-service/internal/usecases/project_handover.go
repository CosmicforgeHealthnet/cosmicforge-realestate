package usecases

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type finalInspection struct {
	Version  int64                      `json:"version"`
	Evidence domainkit.ProjectOutcome   `json:"outcome"`
	Report   *domainkit.ProjectHandover `json:"handover,omitempty"`
	plan     domainkit.ProjectSchedule
	proofs   projectProofs
}

func (s *svc) inspectSupply(ctx context.Context, id ids.ID, internal bool) (finalInspection, error) {
	var f finalInspection
	e := s.rt.Pool.QueryRow(ctx, `SELECT c.version,b.schedule,h.report FROM professional_supply_contracts c
 JOIN professional_supply_boq b ON b.contract_id=c.id AND b.revision=c.boq_version
 LEFT JOIN professional_supply_handovers h ON h.contract_id=c.id AND h.version=c.version
 WHERE c.id=$1 AND c.state='APPROVED' AND c.expires_at>clock_timestamp()`, id).Scan(&f.Version, &f.plan, &f.Report)
	if e != nil {
		return f, projectErr(e)
	}
	g := f.plan.Grant
	if !f.plan.Valid(s.rt.Now()) || g.Contract != id {
		return f, projectChanged()
	}
	if internal {
		principal, e := domainkit.RequireCaller(ctx, platform.IndividualOwnerService, platform.BusinessOperationsService, platform.PropertyOperationsService)
		if e != nil {
			return f, e
		}
		domain := domainkit.ProjectSourceOf(principal.Service)
		if domain != g.Source || f.Report == nil || !f.Report.Approved(f.plan, s.rt.Now()) {
			return f, projectDenied()
		}
	} else if actor := domainkit.ActorID(ctx); actor != g.Contractor && actor != g.Inspector {
		return f, projectDenied()
	}

	client, path, e := s.projectSource(g.Source, g.ID)
	if e != nil {
		return f, e
	}
	var checked struct{ Data domainkit.ProjectSchedule }
	if e = client.Do(ctx, httpx.Request{Method: "GET", Path: path + "/schedule", Query: url.Values{"digest": {f.plan.Digest}}}, &checked); e != nil {
		return f, httpx.ToAppError(e)
	}
	if !checked.Data.Valid(s.rt.Now()) || checked.Data.Digest != f.plan.Digest {
		return f, projectDenied()
	}
	f.proofs, e = s.projectProfiles(ctx, g)
	if e != nil {
		return f, e
	}
	if e = f.proofs.check(ctx, s.rt.Pool, g); e != nil {
		return f, e
	}
	// Provider independently rechecks the approved schedule with this service.
	// Never keep a local transaction open across the signed request.
	if s.provider == nil {
		return f, projectDenied()
	}
	var env struct{ Data domainkit.ProjectOutcome }
	if e = s.provider.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/project-supply/contracts/" + id.String() + "/completion", Query: url.Values{"digest": {f.plan.Digest}}}, &env); e != nil {
		return f, httpx.ToAppError(e)
	}
	if !env.Data.Valid(f.plan, s.rt.Now()) || internal && env.Data.Digest != f.Report.Outcome.Digest {
		return f, projectChanged()
	}
	f.Evidence = env.Data
	return f, nil
}

func (s *svc) readInspection(internal bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r, "id")
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		f, e := s.inspectSupply(r.Context(), id, internal)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if internal {
			domainkit.Data(w, http.StatusOK, f.Report)
			return
		}
		domainkit.Data(w, http.StatusOK, f)
	}
}
func (s *svc) handoverProject(review bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r, "id")
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var input struct {
			Version  int64  `json:"version"`
			Digest   string `json:"digest"`
			Reason   string `json:"reason"`
			Decision string `json:"decision,omitempty"`
		}
		var f finalInspection
		var h domainkit.ProjectHandover
		action := "propose"
		if review {
			action = "inspect"
		}
		pre := func(ctx context.Context) error {
			var e error
			f, e = s.inspectSupply(ctx, id, false)
			if e != nil {
				return e
			}
			g := f.plan.Grant
			actor := domainkit.ActorID(ctx)
			if review && actor != g.Inspector || !review && actor != g.Contractor {
				return projectDenied()
			}
			if f.Version != input.Version || len(strings.TrimSpace(input.Reason)) < 3 || len(input.Reason) > 1500 {
				return projectChanged()
			}
			if review {
				if f.Report == nil || f.Report.State != "PROPOSED" || f.Report.Digest != input.Digest || f.Report.Digest != f.Report.ComputeDigest() || f.Report.Outcome.Digest != f.Evidence.Digest || input.Decision != "APPROVED" && input.Decision != "RETURNED" {
					return projectChanged()
				}
				h = *f.Report
				h.State, h.Inspector, h.Finding = input.Decision, &actor, input.Reason
			} else {
				if f.Report != nil && f.Report.State != "RETURNED" || input.Decision != "" || input.Digest != f.Evidence.Digest {
					return projectChanged()
				}
				h = domainkit.ProjectHandover{ID: ids.New(), State: "PROPOSED", Contractor: g.Contractor, Summary: input.Reason, Outcome: f.Evidence}
			}
			h.Version = f.Version + 1
			h.Digest = h.ComputeDigest()
			return nil
		}
		s.rt.CommandWithPre(w, r, "project.handover."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if e := f.proofs.check(ctx, tx, f.plan.Grant); e != nil {
				return domainkit.Change{}, e
			}
			tag, e := tx.Exec(ctx, `UPDATE professional_supply_contracts SET version=version+1
 WHERE id=$1 AND version=$2 AND state='APPROVED' AND grant_digest=$3 AND boq_version=$4 AND expires_at>clock_timestamp()`, id, f.Version, f.plan.Grant.Digest, f.plan.Version)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, projectChanged()
			}
			if _, e = tx.Exec(ctx, `INSERT INTO professional_supply_handovers(contract_id,version,actor_id,state,digest,report) VALUES($1,$2,$3,$4,$5,$6)`, id, h.Version, domainkit.ActorID(ctx), h.State, h.Digest, h); e != nil {
				return domainkit.Change{}, e
			}
			ev, e := s.rt.Event(ctx, "professional.project_handover.changed.v1", "project_handover", id, map[string]any{"id": id, "version": h.Version, "report_id": h.ID, "state": h.State})
			if e != nil {
				return domainkit.Change{}, e
			}
			return domainkit.Change{Body: h, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "project.handover." + action, TargetType: "project_handover", TargetID: h.ID}}, nil
		})
	}
}
