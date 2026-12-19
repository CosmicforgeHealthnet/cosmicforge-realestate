package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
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
	if lock {
		if err = requireIntake(ctx, db, Role, o.Workspace); err != nil {
			return scope, err
		}
	}
	if !servicePolicyAllows(o, rule) {
		return scope, apperrors.Unprocessable("SERVICE_POLICY", "Check approved modes, service areas, safety and qualification requirements.")
	}
	b, err := json.Marshal(o.offeringDraft)
	scope.Digest = security.SHA256Hex(b)
	return scope, err
}

// A booking with a repeat option needs explicit permission for both modes.
// Category verification does not substitute for required listing evidence.
func servicePolicyAllows(o offering, rule domainkit.ProviderPolicy) bool {
	if rule.Retired || rule.Role != Role || rule.TypeID != o.Type || rule.SchemaVersion != o.Schema ||
		!slices.Contains(rule.Modes, o.Mode) || !dispatchPolicy(o, rule) ||
		len(rule.Regions) > 0 && (len(o.Areas) == 0 || !policySelection(o.Areas, rule.Regions)) {
		return false
	}
	if (o.Mode == "RECURRING" || o.Mode == "BOOKING" && string(o.Attributes["recurring_available"]) == "true") &&
		(!slices.Contains(rule.Modes, "RECURRING") || string(o.Attributes["recurring_available"]) != "true") {
		return false
	}
	if slices.Contains(rule.RequiredProofs, "SAFETY") && len(o.Safety) == 0 {
		return false
	}
	if slices.Contains(rule.RequiredProofs, "CERTIFICATION") {
		var refs []ids.ID
		if json.Unmarshal(o.Attributes["qualification_refs"], &refs) != nil || len(refs) == 0 {
			return false
		}
		for _, ref := range refs {
			if ref.ValidateV7() != nil {
				return false
			}
		}
	}
	return true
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

const publishedServiceJoins = serviceAccess + `
 JOIN artisan_services s ON s.workspace_id=g.workspace_id AND s.service_type_id=n.id AND s.state='PUBLISHED'
 JOIN artisan_service_versions v ON v.service_id=s.id AND v.version=s.version
 JOIN artisan_service_reviews rev ON rev.service_id=s.id AND rev.version=s.version AND rev.policy_id=p.id AND rev.category_case_id=c.id AND rev.decision='KEEP' `
const publishedServiceChecks = ` WHERE g.role='ARTISAN' AND g.state='ACTIVE' AND NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=g.workspace_id AND ip.role=g.role)
 AND (v.payload->>'mode' IS DISTINCT FROM 'EMERGENCY' OR cg.category_key='` + plumbingTrade + `' OR
 (p.policy->'required_proofs' ?& ARRAY['SAFETY','CERTIFICATION'] AND v.payload->'safety_document_refs'->0 IS NOT NULL AND v.payload->'attributes'->'qualification_refs'->0 IS NOT NULL))
 AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.source_kind='media' AND sig.precedence>=3 AND
 (v.payload->'safety_document_refs' ? sig.source_id::text OR v.payload->'attributes'->'qualification_refs' ? sig.source_id::text)) `

const publishedServiceAccess = publishedServiceJoins + publishedServiceChecks
const publicOfferings = `SELECT s.id,s.version,n.label,cg.category_key,v.payload ` + publishedServiceAccess

func scanPublicService(row pgx.CollectableRow) (domainkit.PublicService, error) {
	var item domainkit.PublicService
	var draft offeringDraft
	if err := row.Scan(&item.ID, &item.Version, &item.Name, &item.Category, &draft); err != nil {
		return item, err
	}
	return publicServiceDetails(item, draft)
}

func publicServiceDetails(item domainkit.PublicService, draft offeringDraft) (domainkit.PublicService, error) {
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
	if raw, ok := draft.Attributes["headcount"]; ok {
		var headcount int
		if json.Unmarshal(raw, &headcount) != nil || headcount < 1 || item.Crew != 0 && headcount != item.Crew {
			return item, changedService()
		}
		item.Crew = headcount
	}
	return item, nil
}

const directoryServices = `SELECT s.id,'ARTISAN'::text,cg.category_key,
 jsonb_build_object('id',s.id,'version',s.version,'name',n.label,'category_key',cg.category_key,
 'dispatch_area_required',dispatch.radius_km IS NOT NULL,
 'approximate_distance_km',ceil(artisan_area_metres(dispatch.centre_lat_e1,dispatch.centre_lon_e1,$16::integer,$17::integer)/1000.0),
 'draft',CASE WHEN dispatch.service_id IS NULL THEN v.payload ELSE v.payload || jsonb_build_object('service_areas',dispatch.regions) END)` + publishedServiceJoins + `
 LEFT JOIN artisan_dispatch_current dispatch ON dispatch.service_id=s.id AND v.payload->>'mode'='EMERGENCY'` + publishedServiceChecks + `
 AND (dispatch.service_id IS NULL OR (dispatch.state='AVAILABLE' AND dispatch.service_version=s.version
 AND dispatch.starts_at<=now() AND dispatch.ends_at>now() AND ($8='' OR $8=ANY(dispatch.regions))))
 AND ($1::uuid IS NULL OR s.id=$1)
 AND ($19::uuid IS NULL OR s.id<>$19)
 AND ($23::jsonb IS NULL OR v.payload->'attributes' @> $23::jsonb)
 AND ($18='' OR v.payload->'attributes'->'property_type' ? $18)
 AND (dispatch.radius_km IS NULL OR ($16::integer IS NULL AND NOT $10) OR
 artisan_area_metres(dispatch.centre_lat_e1,dispatch.centre_lon_e1,$16,$17)<=dispatch.radius_km*1000)
 AND (NOT $22::boolean OR v.payload->>'mode'<>'EMERGENCY' OR
 (SELECT count(*) FROM artisan_job_requests j WHERE j.service_id=s.id AND j.state IN ('OPEN','ASSESSED','QUOTED')
 AND (j.demand->>'deadline')::timestamptz>now()) < (v.payload->>'capacity')::int)
 AND EXISTS(SELECT FROM searchable d WHERE d.policy_id=p.id AND d.type_id=s.service_type_id
 AND (d.matches OR strpos(lower(v.payload->>'scope'),lower($4))>0))
 AND ($8='' OR v.payload->'service_areas' ? $8)
 AND ($9='' OR v.payload->>'mode'=$9)
 AND ($11::bigint=0 AND $12::bigint=0 OR (
   (v.payload->>'rate_minor')::bigint>0 AND (v.payload->>'rate_minor')::bigint>=$11
   AND ($12=0 OR (v.payload->>'rate_minor')::bigint<=$12)))
 AND ($13::integer=0 OR EXISTS(SELECT FROM provider_listing_ratings rt WHERE rt.role='ARTISAN' AND rt.listing_id=s.id AND rt.rating >= $13))
 AND ($14::integer=0 OR (v.payload->>'capacity')::integer >= $14)
 AND ($15='' OR strpos(lower(n.label),lower($15))>0 OR strpos(lower(cg.category_key),lower($15))>0 OR strpos(lower(v.payload->>'scope'),lower($15))>0)
 AND (NOT $10 OR (dispatch.service_id IS NOT NULL AND ($20::timestamptz IS NULL OR
 (dispatch.ends_at>$20 AND dispatch.starts_at<$21::timestamptz AND now()<$21))) OR s.id IN(SELECT t.service_id` + availableSlots + `
 AND (t.series_id IS NULL OR t.occurrence=1) AND ($8='' OR t.region=$8)
 AND ($20::timestamptz IS NULL OR (t.starts_at>=$20 AND t.starts_at<$21))
 AND NOT EXISTS(SELECT FROM artisan_service_bookings b WHERE b.slot_id=t.id AND (b.state='CONFIRMED' OR (b.state='HELD' AND b.expires_at>clock_timestamp())))))`

func (s *svc) publicServices(w http.ResponseWriter, r *http.Request) {
	q, e := parseDiscovery(r, 25, "service_type_id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	available := r.URL.Query().Get("available")
	if q.ID != nil {
		available = ""
	}
	if len(q.Text) > 100 || available != "" && available != "true" && available != "false" {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Check the service search filters."))
		return
	}
	var list []struct {
		domainkit.PublicService
		Draft offeringDraft `json:"draft"`
	}
	var out domainkit.ServiceResults
	pref, e := servicePreferences(r, q)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	filters, e := q.attributeFilter(r, Role, "service_type_id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	open := available == "true" || pref.ranked || pref.start != nil
	args := []any{q.ID, q.Cursor, q.Limit + 1, q.Text, q.Category, q.Type, q.Collection, q.Region, q.Mode, open, q.MinPrice, q.MaxPrice, q.MinRating, q.MinCapacity, q.Skill, pref.lat, pref.lon, pref.property, pref.exclude, pref.start, pref.end, pref.ranked, filters}
	suffix := directoryResults
	if pref.ranked {
		suffix = rankedDirectoryResults
		args[2] = q.Limit
		args = append(args, pref.preferred)
	}
	if e = s.rt.Pool.QueryRow(r.Context(), directoryTypes+directoryServices+suffix, args...).Scan(&list, &out.Facets); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	out.Items = make([]domainkit.PublicService, 0, len(list))
	for _, record := range list {
		item, e := publicServiceDetails(record.PublicService, record.Draft)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if item.Incident != "" {
			item.EmergencyGuidance = publicEmergencyGuidance
			item.ResponseMinutes = 15
		}
		out.Items = append(out.Items, item)
	}
	if q.ID != nil {
		if len(out.Items) != 1 {
			domainkit.Fail(w, r, missingService())
			return
		}
		domainkit.Data(w, 200, out.Items[0])
		return
	}
	if len(out.Items) > q.Limit {
		out.Next = &out.Items[q.Limit-1].ID
		out.Items = out.Items[:q.Limit]
	}
	domainkit.Data(w, 200, out)
}
