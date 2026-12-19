package usecases

import (
	"context"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type contractorInvitation struct {
	Source platform.Domain `json:"source_domain"`
	Grant  ids.ID          `json:"grant_id"`
	Digest string          `json:"digest"`
}

// This is a private invitation to the principal already named in the property
// source's grant. An invitation does not transfer budget or inspection rights.
func (s *svc) constructionTender(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input contractorInvitation
		var g domainkit.ProjectGrant
		var proofs projectProofs
		pre := func(ctx context.Context) error {
			var e error
			if input.Grant.ValidateV7() != nil || len(input.Digest) != 64 {
				return projectDenied()
			}
			g, e = s.projectGrant(ctx, input.Source, input.Grant)
			if e != nil {
				return e
			}
			if g.Contractor != domainkit.ActorID(ctx) || input.Digest != g.Digest {
				return projectDenied()
			}
			if action == "ACCEPTED" || action == "DECLINED" {
				id, e := pathID(r, "id")
				if e != nil || id != g.Contract {
					return projectDenied()
				}
			}
			if action == "DIRECT" && g.Company != nil {
				return projectChanged()
			}
			proofs, e = s.projectProfiles(ctx, g)
			return e
		}
		operation := "construction_tender." + strings.ToLower(action)
		if action == "DIRECT" {
			operation = "project.accept"
		}
		s.rt.CommandWithPre(w, r, operation, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			var zero domainkit.Change
			if e := proofs.check(ctx, tx, g); e != nil {
				return zero, e
			}
			if action == "OPEN" || action == "DIRECT" {
				tag, e := tx.Exec(ctx, `INSERT INTO professional_construction_tenders(id,source_domain,grant_id,contractor,company_id,grant_digest,expires_at)
     SELECT $1,$2,$3,$4,$5,$6,$7 WHERE NOT EXISTS(SELECT FROM professional_supply_contracts WHERE id=$1 OR (source_domain=$2 AND grant_id=$3))
     ON CONFLICT DO NOTHING`, g.Contract, g.Source, g.ID, g.Contractor, g.Company, g.Digest, g.Expires)
				if e != nil {
					return zero, e
				}
				if tag.RowsAffected() != 1 {
					return zero, projectChanged()
				}
			}
			state := action
			if state == "DIRECT" {
				state = "ACCEPTED"
			}
			version := 1
			if state != "OPEN" {
				version = 2
				var company *ids.ID
				if g.Company != nil {
					company = &proofs.company.ID
				}
				tag, e := tx.Exec(ctx, `INSERT INTO professional_tender_decisions(tender_id,decision,verified_principal,verified_company)
      SELECT id,$2,$3,$4 FROM professional_construction_tenders WHERE id=$1 AND source_domain=$5 AND grant_id=$6
      AND contractor=$7 AND grant_digest=$8 AND company_id IS NOT DISTINCT FROM $9::uuid AND expires_at>clock_timestamp()
      ON CONFLICT DO NOTHING`, g.Contract, state, proofs.contractor, company, g.Source, g.ID, g.Contractor, g.Digest, g.Company)
				if e != nil {
					return zero, e
				}
				if tag.RowsAffected() != 1 {
					return zero, projectChanged()
				}
			}
			body := map[string]any{"id": g.Contract, "state": state, "version": version}
			event, e := s.rt.Event(ctx, "professional.contractor_engagement.changed.v1", "contractor_engagement", g.Contract, body)
			if e != nil {
				return zero, e
			}
			if state == "ACCEPTED" {
				tag, e := tx.Exec(ctx, `INSERT INTO professional_supply_contracts(id,source_domain,grant_id,project_id,property_id,contractor,inspector,grant_terms,grant_digest,expires_at,state)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'ACCEPTED') ON CONFLICT DO NOTHING`, g.Contract, g.Source, g.ID, g.Project, g.Property, g.Contractor, g.Inspector, g, g.Digest, g.Expires)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, projectChanged()
				}
				change, e := s.projectEvent(ctx, g.Contract, "ACCEPTED", 1, 201)
				if e != nil {
					return zero, e
				}
				change.Events = append(change.Events, event)
				return change, nil
			}
			status := http.StatusCreated
			if state == "DECLINED" {
				status = http.StatusOK
			}
			return domainkit.Change{Status: status, Body: body, Events: []events.Envelope{event}, Audit: &audit.Event{Action: operation, TargetType: "construction_tender", TargetID: g.Contract}}, nil
		})
	}
}

func (s *svc) readTender(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r, "id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	var in contractorInvitation
	var state string
	e = s.rt.Pool.QueryRow(ctx, `SELECT t.source_domain,t.grant_id,t.grant_digest,coalesce(d.decision,'OPEN')
 FROM professional_construction_tenders t LEFT JOIN professional_tender_decisions d ON d.tender_id=t.id
 WHERE t.id=$1 AND t.contractor=$2`, id, domainkit.ActorID(ctx)).Scan(&in.Source, &in.Grant, &in.Digest, &state)
	if e != nil {
		domainkit.Fail(w, r, projectErr(e))
		return
	}
	g, e := s.projectGrant(ctx, in.Source, in.Grant)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if g.Contract != id || g.Digest != in.Digest || g.Contractor != domainkit.ActorID(ctx) {
		domainkit.Fail(w, r, projectDenied())
		return
	}
	proofs, e := s.projectProfiles(ctx, g)
	if e == nil {
		e = proofs.check(ctx, s.rt.Pool, g)
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"id": id, "state": state, "grant": g})
}
