package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func (s *svc) projectEvent(ctx context.Context, id ids.ID, state string, version int64, status int) (domainkit.Change, error) {
	body := map[string]any{"id": id, "version": version, "state": state}
	ev, e := s.rt.Event(ctx, "professional.project_supply.changed.v1", "project_supply", id, body)
	if e != nil {
		return domainkit.Change{}, e
	}
	return domainkit.Change{Status: status, Body: body, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "project." + strings.ToLower(state), TargetType: "project_supply", TargetID: id}}, nil
}

func (s *svc) acceptProject(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Source platform.Domain `json:"source_domain"`
		Grant  ids.ID          `json:"grant_id"`
		Digest string          `json:"digest"`
	}
	var g domainkit.ProjectGrant
	var proofs projectProofs
	pre := func(ctx context.Context) error {
		var e error
		g, e = s.projectGrant(ctx, input.Source, input.Grant)
		if e != nil {
			return e
		}
		if g.Contractor != domainkit.ActorID(ctx) || input.Digest != g.Digest {
			return projectDenied()
		}
		proofs, e = s.projectProfiles(ctx, g)
		return e
	}
	s.rt.CommandWithPre(w, r, "project.accept", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := proofs.check(ctx, tx, g); e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `INSERT INTO professional_supply_contracts(id,source_domain,grant_id,project_id,property_id,contractor,inspector,grant_terms,grant_digest,expires_at,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'ACCEPTED') ON CONFLICT DO NOTHING`, g.Contract, g.Source, g.ID, g.Project, g.Property, g.Contractor, g.Inspector, g, g.Digest, g.Expires)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, projectChanged()
		}
		return s.projectEvent(ctx, g.Contract, "ACCEPTED", 1, 201)
	})
}

func (s *svc) projectContracts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var before *ids.ID
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		v, e := ids.ParseV7(cursor)
		if e != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid project cursor."))
			return
		}
		before = &v
	}
	rows, e := s.rt.Pool.Query(ctx, `SELECT jsonb_build_object('id',c.id,'version',c.version,'state',c.state,'grant',c.grant_terms,'schedule',b.schedule,'decision',v.decision,'reason',v.reason,
 'supply_status',CASE WHEN c.state='APPROVED' AND q.id IS NOT NULL THEN jsonb_build_object('state',q.state,
 'version',q.version,'observed_at',q.observed_at,'stale',q.observed_at IS NULL OR q.observed_at<clock_timestamp()-interval '5 minutes',
 'lines',CASE WHEN q.observed_at>=clock_timestamp()-interval '5 minutes' THEN q.progress->'lines' END) END,
 'role',CASE WHEN c.contractor=$1 THEN 'CONTRACTOR' ELSE 'INSPECTOR' END)
 FROM professional_supply_contracts c LEFT JOIN professional_supply_boq b ON b.contract_id=c.id AND b.revision=c.boq_version
 LEFT JOIN professional_supply_observations q ON q.contract_id=c.id AND q.revision=c.boq_version
 LEFT JOIN professional_supply_reviews v ON v.contract_id=c.id AND v.revision=c.boq_version
 WHERE (c.contractor=$1 OR c.inspector=$1) AND ($2::uuid IS NULL OR c.id<$2) ORDER BY c.id DESC LIMIT 50`, domainkit.ActorID(ctx), before)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"items": list})
}

type projectBOQInput struct {
	Version   int64                       `json:"version"`
	Lines     []domainkit.ProjectLine     `json:"lines"`
	Digest    string                      `json:"digest"`
	Decision  string                      `json:"decision"`
	Reason    string                      `json:"reason"`
	Variation *domainkit.ProjectVariation `json:"variation,omitempty"`
}

func (s *svc) projectAction(review bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r, "id")
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var input projectBOQInput
		var candidate domainkit.ProjectSchedule
		var g domainkit.ProjectGrant
		var proofs projectProofs
		action := "propose"
		if review {
			action = "review"
		}
		pre := func(ctx context.Context) error {
			var saved domainkit.ProjectGrant
			e := s.rt.Pool.QueryRow(ctx, `SELECT grant_terms FROM professional_supply_contracts WHERE id=$1 AND
 (CASE WHEN $3 THEN inspector ELSE contractor END)=$2`, id, domainkit.ActorID(ctx), review).Scan(&saved)
			if e != nil {
				return projectErr(e)
			}
			g, e = s.projectGrant(ctx, saved.Source, saved.ID)
			if e != nil {
				return e
			}
			if saved.Digest != g.Digest || g.Contract != id {
				return projectChanged()
			}
			proofs, e = s.projectProfiles(ctx, g)
			if e != nil || review {
				return e
			}
			if input.Variation != nil {
				if e = proofs.check(ctx, s.rt.Pool, g); e != nil {
					return e
				}
			}
			candidate, e = s.prepareProjectSchedule(ctx, g, input)
			return e
		}
		s.rt.CommandWithPre(w, r, "project."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if e := proofs.check(ctx, tx, g); e != nil {
				return domainkit.Change{}, e
			}
			var state string
			var rev int64
			e := tx.QueryRow(ctx, "SELECT state,boq_version FROM professional_supply_contracts WHERE id=$1 AND version=$2 AND grant_digest=$3 FOR UPDATE", id, input.Version, g.Digest).Scan(&state, &rev)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, projectChanged()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if review {
				if state != "PROPOSED" || input.Variation != nil || input.Lines != nil || input.Decision != "APPROVED" && input.Decision != "RETURNED" || len(strings.TrimSpace(input.Reason)) < 3 || len(input.Reason) > 1500 {
					return domainkit.Change{}, projectChanged()
				}
				tag, e := tx.Exec(ctx, `INSERT INTO professional_supply_reviews(contract_id,revision,reviewer,decision,reason)
 SELECT contract_id,revision,$3,$4,$5 FROM professional_supply_boq WHERE contract_id=$1 AND revision=$2 AND digest=$6`, id, rev, g.Inspector, input.Decision, input.Reason, input.Digest)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, projectChanged()
				}
				state = input.Decision
			} else {
				rev++
				p := candidate
				if p.Version != rev || !p.Valid(s.rt.Now()) {
					return domainkit.Change{}, projectChanged()
				}
				if _, e = tx.Exec(ctx, "INSERT INTO professional_supply_boq(contract_id,revision,schedule,digest) VALUES($1,$2,$3,$4)", id, rev, p, p.Digest); e != nil {
					return domainkit.Change{}, e
				}
				state = "PROPOSED"
			}
			if _, e = tx.Exec(ctx, "UPDATE professional_supply_contracts SET state=$2,boq_version=$3,version=version+1 WHERE id=$1", id, state, rev); e != nil {
				return domainkit.Change{}, e
			}
			if state == "APPROVED" {
				if _, e = tx.Exec(ctx, "INSERT INTO professional_supply_observations(id,contract_id,revision) VALUES($1,$2,$3)", ids.New(), id, rev); e != nil {
					return domainkit.Change{}, e
				}
			}
			return s.projectEvent(ctx, id, state, input.Version+1, 200)
		})
	}
}
