package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

const serviceAccess = ` FROM provider_role_grants g
 JOIN provider_category_grants cg ON cg.role_id=g.id AND cg.workspace_id=g.workspace_id AND cg.state='ACTIVE'
 JOIN provider_eligibility_reviews r ON r.category_case_id=cg.category_case_id AND r.state='APPROVED' AND r.expires_at>clock_timestamp()
 JOIN provider_category_verification_cases c ON c.id=r.category_case_id AND c.workspace_id=g.workspace_id
 AND c.provider_role='ARTISAN' AND c.category_key=cg.category_key AND c.verification_id=r.category_verification_id
 JOIN provider_workspace_verification_cases l ON l.id=r.legal_case_id AND l.workspace_id=g.workspace_id AND l.verification_id=r.legal_verification_id
 JOIN provider_workspaces w ON w.id=g.workspace_id JOIN domain_accounts a ON a.id=w.created_by AND a.status='ACTIVE'
 JOIN provider_taxonomy_nodes n ON starts_with(n.key,cg.category_key||'/')
 JOIN provider_taxonomy_schema_drafts draft ON draft.node_id=n.id AND draft.role='ARTISAN'
 JOIN provider_publication_policies p ON p.type_id=n.id AND p.schema_version=draft.version AND p.policy->>'retired'='false'
 AND p.id=(SELECT id FROM provider_publication_policies WHERE type_id=n.id AND effective_at<=statement_timestamp() ORDER BY revision DESC LIMIT 1) `

func offeringAccess(ctx context.Context, db querier, o offering, lock bool) (publicationScope, error) {
	scope := publicationScope{Product: o.ID, Version: o.Version}
	if lock {
		var typ ids.ID
		if e := db.QueryRow(ctx, "SELECT node_id FROM provider_taxonomy_schema_drafts WHERE node_id=$1 FOR SHARE", o.Type).Scan(&typ); e != nil {
			return scope, e
		}
	}
	sql := "SELECT p.id,p.policy,c.id" + serviceAccess + ` WHERE g.role='ARTISAN' AND g.state='ACTIVE' AND NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=g.workspace_id AND ip.role=g.role) AND g.workspace_id=$1 AND n.id=$2 AND draft.version=$3`
	if lock {
		sql += " FOR SHARE OF g,cg,c,l,r,w,a"
	}
	var rule domainkit.ProviderPolicy
	err := db.QueryRow(ctx, sql, o.Workspace, o.Type, o.Schema).Scan(&scope.Policy, &rule, &scope.Category)
	if errors.Is(err, pgx.ErrNoRows) {
		return scope, apperrors.PermissionDenied("An active Artisan trade grant and effective publication policy are required.")
	}
	if err != nil {
		return scope, err
	}
	var refs []ids.ID
	if rule.Role != Role || !slices.Contains(rule.Modes, o.Mode) || slices.Contains(rule.RequiredProofs, "SAFETY") && len(o.Safety) == 0 ||
		slices.Contains(rule.RequiredProofs, "CERTIFICATION") && (json.Unmarshal(o.Attributes["qualification_refs"], &refs) != nil || len(refs) == 0) {
		return scope, apperrors.Unprocessable("SERVICE_POLICY", "Check approved modes, safety and qualification requirements.")
	}
	b, err := json.Marshal(o.offeringDraft)
	scope.Digest = security.SHA256Hex(b)
	return scope, err
}

func (s *svc) transitionOffering(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input struct {
			Version int64 `json:"version"`
		}
		var o offering
		var scope publicationScope
		var d moderationCase
		pre := func(ctx context.Context) error {
			var e error
			o, e = scanOffering(s.rt.Pool.QueryRow(ctx, ownOffering+" AND s.id=$2", domainkit.ActorID(ctx), id))
			if e != nil {
				return e
			}
			if o.Version != input.Version {
				return changedService()
			}
			if action == "pause" {
				if o.State != "UNDER_REVIEW" && o.State != "PUBLISHED" {
					return changedService()
				}
				return nil
			}
			if action == "submit" && o.State != "DRAFT" || action == "publish" && o.State != "UNDER_REVIEW" && o.State != "PAUSED" {
				return changedService()
			}
			scope, e = offeringAccess(ctx, s.rt.Pool, o, false)
			if e != nil {
				return e
			}
			if _, _, e = s.eligibilityProofs(ctx, scope.Category); e != nil {
				return e
			}
			if e = s.checkServiceFiles(ctx, o.offeringDraft); e != nil {
				return e
			}
			ref := "artisan-service:" + id.String() + ":" + strconv.FormatInt(o.Version, 10) + ":" + scope.Policy.String()
			d, e = s.moderationReview(ctx, ref, "Review Artisan service", o.Scope, map[string]any{"scope": scope, "service": o.offeringDraft}, scope, action == "submit")
			return e
		}
		s.rt.CommandWithPre(w, r, "service."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			current, e := scanOffering(tx.QueryRow(ctx, ownOffering+" AND s.id=$2 FOR UPDATE OF s FOR SHARE OF m", domainkit.ActorID(ctx), id))
			if e != nil {
				return domainkit.Change{}, e
			}
			if current.Version != o.Version || current.State != o.State {
				return domainkit.Change{}, changedService()
			}
			next := "PAUSED"
			if action != "pause" {
				verified, e := offeringAccess(ctx, tx, current, true)
				if e != nil {
					return domainkit.Change{}, e
				}
				if verified != scope {
					return domainkit.Change{}, changedService()
				}
				if action == "submit" {
					next = "UNDER_REVIEW"
					_, e = tx.Exec(ctx, `INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,admin_case,digest) VALUES($1,$2,$3,$4,$5,$6)`, id, o.Version, scope.Policy, scope.Category, d.ID, scope.Digest)
					if e != nil {
						return domainkit.Change{}, e
					}
				} else {
					next = "PUBLISHED"
					if d.Outcome == "REMOVE" {
						next = "REJECTED"
					}
					tag, e := tx.Exec(ctx, `UPDATE artisan_service_reviews SET decision=$1 WHERE service_id=$2 AND version=$3 AND admin_case=$4 AND digest=$5 AND policy_id=$6 AND category_case_id=$7`, d.Outcome, id, o.Version, d.ID, scope.Digest, scope.Policy, scope.Category)
					if e != nil {
						return domainkit.Change{}, e
					}
					if tag.RowsAffected() != 1 {
						return domainkit.Change{}, changedService()
					}
				}
			}
			if _, e = tx.Exec(ctx, "UPDATE artisan_services SET state=$2,updated_at=now() WHERE id=$1", id, next); e != nil {
				return domainkit.Change{}, e
			}
			current.State = next
			if next == "PUBLISHED" || next == "PAUSED" {
				event := "artisan.service.published.v1"
				if next == "PAUSED" {
					event = "artisan.service.withdrawn.v1"
				}
				if e = s.emit(ctx, tx, event, "service_offering", id, map[string]any{"id": id, "version": o.Version, "service_type_id": o.Type}); e != nil {
					return domainkit.Change{}, e
				}
			}
			return domainkit.Change{Body: current, Audit: &audit.Event{Action: "service." + action, TargetType: "service", TargetID: id}}, nil
		})
	}
}

const publishedServiceAccess = serviceAccess + `
 JOIN artisan_services s ON s.workspace_id=g.workspace_id AND s.service_type_id=n.id AND s.state='PUBLISHED'
 JOIN artisan_service_versions v ON v.service_id=s.id AND v.version=s.version
 JOIN artisan_service_reviews rev ON rev.service_id=s.id AND rev.version=s.version AND rev.policy_id=p.id AND rev.category_case_id=c.id AND rev.decision='KEEP'
 WHERE g.role='ARTISAN' AND g.state='ACTIVE' AND NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=g.workspace_id AND ip.role=g.role) `

const publicOfferings = `SELECT s.id,s.version,n.label,cg.category_key,v.payload ` + publishedServiceAccess

func scanPublicService(row pgx.CollectableRow) (domainkit.PublicService, error) {
	var item domainkit.PublicService
	var draft offeringDraft
	if err := row.Scan(&item.ID, &item.Version, &item.Name, &item.Category, &draft); err != nil {
		return item, err
	}
	item.ServiceTerms = draft.ServiceTerms
	if item.Mode == "EMERGENCY" && item.Model == "CALLOUT" && item.Rate > 0 && string(draft.Attributes["emergency_available"]) == "true" {
		item.Incident = incidentType(item)
	}
	for key, target := range map[string]any{"property_type": &item.PropertyTypes, "scope_unit": &item.Unit, "materials_included": &item.Included, "crew_size": &item.Crew, "duration_minutes": &item.Duration, "assessment_required": &item.Assessment, "warranty_days": &item.WarrantyDays} {
		if raw, ok := draft.Attributes[key]; ok {
			if err := json.Unmarshal(raw, target); err != nil {
				return item, err
			}
		}
	}
	return item, nil
}
func (s *svc) publicServices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	var cursor, id ids.ID
	var e error
	if chi.URLParam(r, "id") != "" {
		id, e = pathID(r)
	} else if q.Get("cursor") != "" {
		cursor, e = ids.ParseV7(q.Get("cursor"))
	}
	region := strings.ToUpper(q.Get("region"))
	if e != nil || len(q.Get("q")) > 100 || region != "" && !regionRE.MatchString(region) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Check the service search filters."))
		return
	}
	rows, e := s.rt.Pool.Query(ctx, publicOfferings+` AND ($1::uuid IS NULL OR s.id=$1) AND ($2::uuid IS NULL OR s.id>$2)
 AND ($3='' OR v.payload->'service_areas' ? $3) AND ($4='' OR cg.category_key=$4)
 AND ($5='' OR strpos(lower(n.label||' '||(v.payload->>'scope')),lower($5))>0)
 AND ($6='' OR v.payload->>'mode'=$6) ORDER BY s.id LIMIT 26`, id, cursor, region, q.Get("category_key"), strings.TrimSpace(q.Get("q")), q.Get("mode"))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, scanPublicService)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if !id.IsZero() {
		if len(list) != 1 {
			domainkit.Fail(w, r, missingService())
			return
		}
		domainkit.Data(w, 200, list[0])
		return
	}
	out := domainkit.ServiceResults{Items: list}
	if len(list) > 25 {
		out.Next = &list[24].ID
		out.Items = list[:25]
	}
	domainkit.Data(w, 200, out)
}
