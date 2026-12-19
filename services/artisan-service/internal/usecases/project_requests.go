package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"math/big"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func staleProject() error {
	return apperrors.Conflict("PROJECT_SUPPLY_CHANGED", "Check the project authorization, schedule version, approved quantity and remaining budget.")
}
func missingProject() error {
	return apperrors.NotFound("PROJECT_SUPPLY_NOT_FOUND", "No matching project supply request.")
}
func projectError(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return missingProject()
	}
	return e
}
func contractorActor(ctx context.Context) ids.ID {
	principal, e := domainkit.RequireCaller(ctx, platform.ProfessionalServicesService)
	actor := requestcontext.From(ctx).Actor
	if e != nil || principal.Service != platform.ProfessionalServicesService || actor.Domain != string(platform.DomainProfessionalServices) {
		return ids.Nil
	}
	return actor.ID
}
func (s *svc) approvedSchedule(ctx context.Context, id ids.ID, digest string) (domainkit.ProjectSchedule, error) {
	var env struct{ Data domainkit.ProjectSchedule }
	if s.professional == nil {
		return env.Data, apperrors.Unavailable("Professional project authority is unavailable.")
	}
	if id.ValidateV7() != nil || len(digest) != 64 {
		return env.Data, staleProject()
	}
	e := s.professional.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/professionals/project-contracts/" + id.String() + "/schedule"}, &env)
	if e != nil {
		return env.Data, httpx.ToAppError(e)
	}
	p := env.Data
	if !p.Valid(s.rt.Now()) || p.Grant.Contract != id || p.Digest != digest {
		return p, staleProject()
	}
	return p, nil
}
func (s *svc) supplyEvent(ctx context.Context, tx pgx.Tx, id ids.ID, action string, version int64) error {
	return s.emit(ctx, tx, "artisan.project_supply.changed.v1", "project_supply", id, map[string]any{"id": id, "action": action, "version": version})
}

// Lock both the pre-procurement variation and the first invitation on the
// same contract. No signed request read before a seal may pass afterwards.
func lockProjectSchedule(ctx context.Context, tx pgx.Tx, contract ids.ID) error {
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 139))", "project-supply/"+contract.String())
	return err
}
func (s *svc) sealProjectSchedule(w http.ResponseWriter, r *http.Request) {
	var in domainkit.ProjectSeal
	var p domainkit.ProjectSchedule
	pre := func(ctx context.Context) error {
		var e error
		p, e = s.approvedSchedule(ctx, in.Contract, in.Digest)
		if e != nil {
			return e
		}
		if p.Grant.Contractor != contractorActor(ctx) {
			return missingProject()
		}
		if p.Version != in.Revision {
			return staleProject()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "project.seal", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := lockProjectSchedule(ctx, tx, in.Contract); e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `INSERT INTO project_schedule_seals(contract_id,revision,digest,contractor,grant_id)
 SELECT $1,$2,$3,$4,$5 WHERE NOT EXISTS(SELECT 1 FROM project_supply_requests WHERE contract_id=$1) AND NOT EXISTS(SELECT 1 FROM project_equipment_hires WHERE contract_id=$1)
 ON CONFLICT DO NOTHING`, in.Contract, in.Revision, in.Digest, p.Grant.Contractor, p.Grant.ID)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			var same bool
			if e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM project_schedule_seals WHERE contract_id=$1 AND revision=$2 AND digest=$3 AND contractor=$4 AND grant_id=$5)", in.Contract, in.Revision, in.Digest, p.Grant.Contractor, p.Grant.ID).Scan(&same); e != nil {
				return domainkit.Change{}, e
			}
			if !same {
				return domainkit.Change{}, staleProject()
			}
		} else if e = s.supplyEvent(ctx, tx, in.Contract, "schedule_sealed", in.Revision); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Status: 200, Body: in, Audit: &audit.Event{Action: "project.schedule_sealed", TargetType: "project_supply", TargetID: in.Contract}}, nil
	})
}

func (s *svc) requestProject(trade bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in domainkit.ProjectRequest
		var p domainkit.ProjectSchedule
		var line domainkit.ProjectLine
		pre := func(ctx context.Context) error {
			var e error
			p, e = s.approvedSchedule(ctx, in.Contract, in.Digest)
			if e != nil {
				return e
			}
			if p.Grant.Contractor != contractorActor(ctx) {
				return missingProject()
			}
			for _, v := range p.Lines {
				if v.ID == in.Line {
					line = v
					break
				}
			}
			if line.ID.IsZero() || line.Kind == "EQUIPMENT" || trade != (line.Kind == "TRADE") || len(in.Listings) == 0 || len(in.Listings) > 20 || in.Deadline.After(p.Grant.Expires) || !in.Deadline.After(s.rt.Now()) {
				return staleProject()
			}
			if trade && (len(in.Listings) != 1 || !jobText(in.Access) || !regionRE.MatchString(in.Region)) {
				return staleProject()
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "project.request", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if e := lockProjectSchedule(ctx, tx, in.Contract); e != nil {
				return domainkit.Change{}, e
			}
			var sealed bool
			if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM project_schedule_seals WHERE contract_id=$1 AND revision >= $2)", in.Contract, p.Version).Scan(&sealed); e != nil {
				return domainkit.Change{}, e
			}
			if sealed {
				return domainkit.Change{}, staleProject()
			}
			id := ids.New()
			var job *ids.ID
			if trade {
				var revision int64
				e := tx.QueryRow(ctx, `SELECT version FROM artisan_services WHERE id=$1 AND service_type_id=$2 AND state='PUBLISHED' FOR SHARE`, in.Listings[0], line.Type).Scan(&revision)
				if e != nil {
					return domainkit.Change{}, projectError(e)
				}
				demand := domainkit.JobDemand{Service: in.Listings[0], Revision: revision, Region: in.Region, Property: in.PropertyType, Access: in.Access, Deadline: in.Deadline, Budget: line.Ceiling, Description: line.Specification}
				if _, e = liveJobService(ctx, tx, demand); e != nil {
					return domainkit.Change{}, e
				}
				// The request itself is the buyer reference. A marketplace account cannot act as this principal.
				_, e = tx.Exec(ctx, "INSERT INTO artisan_job_requests(id,buyer_ref,service_id,service_version,demand,state) VALUES($1,$1,$2,$3,$4,'OPEN')", id, demand.Service, revision, demand)
				if e != nil {
					return domainkit.Change{}, e
				}
				if e = queueRequestAlerts(ctx, tx, id); e != nil {
					return domainkit.Change{}, e
				}
				if e = s.jobEvent(ctx, tx, id, "OPEN", 1); e != nil {
					return domainkit.Change{}, e
				}
				job = &id
			}
			g := p.Grant
			tag, e := tx.Exec(ctx, `INSERT INTO project_supply_requests(id,contract_id,line_id,source_domain,grant_id,contractor,inspector,digest,boq_version,item,kind,type_id,unit,qty,ceiling,deadline,job_id)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::text::numeric,$15,$16,$17 WHERE $16::timestamptz>clock_timestamp() ON CONFLICT DO NOTHING`,
				id, g.Contract, line.ID, g.Source, g.ID, g.Contractor, g.Inspector, p.Digest, p.Version, line, line.Kind, line.Type, line.Unit, line.Quantity, line.Ceiling, in.Deadline, job)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, staleProject()
			}
			if !trade {
				tag, e = tx.Exec(ctx, `INSERT INTO project_supply_invites(request_id,listing_id,workspace_id,listing_version)
 SELECT $1,p.id,p.workspace_id,p.version FROM vendor_products p JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
 WHERE p.id=ANY($2::uuid[]) AND p.category_type_id=$3 AND p.state='PUBLISHED' AND p.recall_state='' AND v.payload->'attributes'->>'unit_of_sale'=$4
 AND v.payload->'listing_modes' ? 'READY_STOCK' FOR SHARE OF p`, id, in.Listings, line.Type, line.Unit)
				if e != nil {
					return domainkit.Change{}, e
				}
				if int(tag.RowsAffected()) != len(in.Listings) {
					return domainkit.Change{}, staleProject()
				}
			}
			e = s.supplyEvent(ctx, tx, id, "requested", 1)
			return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "version": 1, "kind": line.Kind, "job_id": job}, Audit: &audit.Event{Action: "project.requested", TargetType: "project_supply", TargetID: id}}, e
		})
	}
}

type projectScope struct {
	Contract, Contractor, Inspector ids.ID
	Digest                          string
	Item                            domainkit.ProjectLine
	Deadline                        time.Time
}

func (s *svc) projectScope(ctx context.Context, id ids.ID, supplier bool, inspect ...bool) (projectScope, error) {
	allowInspector := len(inspect) > 0 && inspect[0]
	var v projectScope
	e := s.rt.Pool.QueryRow(ctx, `SELECT contract_id,contractor,inspector,digest,item,deadline FROM project_supply_requests p
 WHERE p.id=$1 AND (CASE WHEN $2 THEN EXISTS(SELECT FROM project_supply_invites i JOIN provider_workspaces w ON w.id=i.workspace_id
 WHERE i.request_id=p.id AND w.created_by=$3) ELSE p.contractor=$4 OR (p.kind='TRADE' AND p.inspector=$4 AND $5) END)`, id, supplier, domainkit.ActorID(ctx), contractorActor(ctx), allowInspector).Scan(&v.Contract, &v.Contractor, &v.Inspector, &v.Digest, &v.Item, &v.Deadline)
	if e != nil {
		return v, projectError(e)
	}
	p, e := s.approvedSchedule(ctx, v.Contract, v.Digest)
	if e != nil {
		return v, e
	}
	if p.Grant.Contractor != v.Contractor || p.Grant.Inspector != v.Inspector {
		return v, staleProject()
	}
	for _, item := range p.Lines {
		if item == v.Item {
			return v, nil
		}
	}
	return v, staleProject()
}

// A trade package commits the complete approved line. Its quantity cannot be
// replaced with a cheaper unit or hidden in an additional labour line.
func tradeMatches(line domainkit.ProjectLine, estimate domainkit.JobEstimate, total int64, deadline time.Time) bool {
	if total > line.Ceiling || estimate.Scope != line.Specification || estimate.Start.Add(time.Duration(estimate.Duration)*time.Minute).After(deadline) {
		return false
	}
	quantity, ok := new(big.Rat).SetString(line.Quantity)
	if !ok {
		return false
	}
	for _, part := range estimate.Lines {
		if part.Kind != "LABOUR" {
			continue
		}
		if part.Unit != line.Unit {
			return false
		}
		quantity.Sub(quantity, new(big.Rat).SetInt64(part.Quantity))
	}
	return quantity.Sign() == 0
}
