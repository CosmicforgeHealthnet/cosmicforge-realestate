package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

var contactPattern = regexp.MustCompile(`(?i)@|https?:|www\.|\+?[0-9][0-9 .()-]{6,}[0-9]|[[:cntrl:]]|\b[0-9]+[a-z]?\s+.+\b(road|street|avenue|drive|lane|close|rd|st)\b`)

func safeStorefront(d domainkit.StorefrontDetails) bool {
	if d.Capacity < 0 || d.Capacity > 50000 || len(d.Branches) > 12 || d.Contact != "" && d.Contact != "IN_APP" && d.Contact != "REQUEST_QUOTE" && d.Contact != "BOOKING" {
		return false
	}
	branches := map[string]bool{}
	for _, name := range d.Branches {
		key := strings.ToLower(strings.TrimSpace(name))
		if len(key) < 2 || len(key) > 80 || contactPattern.MatchString(name) || branches[key] {
			return false
		}
		branches[key] = true
	}
	if !regionRE.MatchString(d.Region) || len(d.Languages) < 1 || len(d.Languages) > 12 || d.TeamSize < 1 || d.TeamSize > 50000 || d.Experience < 0 || d.Experience > 100 || d.Radius < 0 || d.Radius > 2000 || len(d.Name) > 90 {
		return false
	}
	for _, v := range []string{d.Name, d.Description, d.Hours, d.Accessibility, d.Terms} {
		if !jobText(v) || contactPattern.MatchString(v) {
			return false
		}
	}
	seen := map[string]bool{}
	for _, v := range d.Languages {
		key := strings.ToLower(strings.TrimSpace(v))
		if len(key) < 2 || len(key) > 40 || contactPattern.MatchString(v) || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

const profileListing = ` FROM provider_public_profiles f
 JOIN provider_profile_revisions v ON v.profile_id=f.id AND f.version=v.version
 LEFT JOIN provider_profile_reviews rv ON rv.profile_id=f.id AND rv.version=f.version
 JOIN provider_workspaces w ON w.id=f.workspace_id
 JOIN domain_accounts a ON a.id=w.created_by AND a.status='ACTIVE'`

// Bind the public profile to one exact moderated listing revision. A stale
// eligibility grant or policy cannot be replaced implicitly by a different one.
const visibleListing = ` FROM (
 SELECT p.workspace_id,p.id,p.version,'VENDOR' kind,p.category_type_id type_id,r.category_case_id,r.policy_id
 FROM vendor_products p JOIN vendor_publication_reviews r ON r.product_id=p.id AND r.version=p.version
 WHERE p.state='PUBLISHED' AND p.recall_state='' AND r.decision='KEEP'
 UNION ALL
 SELECT s.workspace_id,s.id,s.version,'ARTISAN',s.service_type_id,r.category_case_id,r.policy_id
 FROM artisan_services s JOIN artisan_service_reviews r ON r.service_id=s.id AND r.version=s.version
 WHERE s.state='PUBLISHED' AND r.decision='KEEP'
 ) item
 JOIN provider_category_grants c ON c.category_case_id=item.category_case_id AND c.workspace_id=item.workspace_id AND c.state='ACTIVE'
 JOIN provider_role_grants g ON g.id=c.role_id AND g.role=item.kind AND g.state='ACTIVE'
 JOIN provider_eligibility_reviews er ON er.category_case_id=c.category_case_id AND er.state='APPROVED' AND er.expires_at>statement_timestamp()
 WHERE NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=g.workspace_id AND ip.role=g.role)
 AND item.policy_id=(SELECT pp.id FROM provider_publication_policies pp WHERE pp.type_id=item.type_id AND pp.effective_at<=statement_timestamp() ORDER BY pp.revision DESC LIMIT 1)
 AND EXISTS(SELECT FROM provider_publication_policies pp WHERE pp.id=item.policy_id AND pp.policy->>'retired'='false') `

func profileConflict() error {
	return apperrors.Conflict("PROFILE_CHANGED", "Check the current profile, eligibility and published listing.")
}
func (s *svc) profileChange(ctx context.Context, tx pgx.Tx, id ids.ID, version int64, state string) (domainkit.Change, error) {
	body := map[string]any{"id": id, "version": version, "state": state}
	err := s.emit(ctx, tx, "artisan.storefront.changed.v1", "public_profile", id, body)
	return domainkit.Change{Body: body, Audit: &audit.Event{Action: "profile.changed", TargetType: "public_profile", TargetID: id, Changes: body}}, err
}

func (s *svc) saveProfile(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Workspace ids.ID         `json:"workspace_id"`
		Role      string         `json:"role"`
		Listing   ids.ID         `json:"listing_id"`
		Version   int64          `json:"version"`
		Details   profileDetails `json:"details"`
	}
	s.rt.Command(w, r, "profile.save", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !safeStorefront(in.Details.StorefrontDetails) || in.Version < 0 {
			return domainkit.Change{}, apperrors.InvalidRequest("Use public profile details without contact data or addresses.")
		}
		if e := in.Details.check(ctx, tx, in.Workspace, in.Role, domainkit.ActorID(ctx)); e != nil {
			return domainkit.Change{}, e
		}
		var listingVersion int64
		var category, policy ids.ID
		err := tx.QueryRow(ctx, `SELECT item.version,item.category_case_id,item.policy_id`+visibleListing+` AND item.workspace_id=$1 AND item.kind=$2 AND item.id=$3
   AND EXISTS(SELECT FROM provider_workspaces w WHERE w.id=item.workspace_id AND w.created_by=$4 AND w.closed_at IS NULL)`, in.Workspace, in.Role, in.Listing, domainkit.ActorID(ctx)).Scan(&listingVersion, &category, &policy)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, profileConflict()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		id := ids.New()
		if in.Version == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO provider_public_profiles(id,workspace_id,role,version) VALUES($1,$2,$3,1) ON CONFLICT DO NOTHING RETURNING id`, id, in.Workspace, in.Role).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `UPDATE provider_public_profiles SET version=version+1,state='DRAFT' WHERE workspace_id=$1 AND role=$2 AND version=$3 AND state NOT IN ('ARCHIVED','UNDER_REVIEW') RETURNING id`, in.Workspace, in.Role, in.Version).Scan(&id)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, profileConflict()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		raw, _ := json.Marshal([]any{in, id, listingVersion, category, policy})
		_, err = tx.Exec(ctx, `INSERT INTO provider_profile_revisions(profile_id,version,listing_id,listing_version,category_case_id,policy_id,attributes,digest)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, in.Version+1, in.Listing, listingVersion, category, policy, in.Details, security.SHA256Hex(raw))
		if err != nil {
			return domainkit.Change{}, err
		}
		return s.profileChange(ctx, tx, id, in.Version+1, "DRAFT")
	})
}

func (s *svc) previewProfile(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	var body json.RawMessage
	if err == nil {
		err = s.rt.Pool.QueryRow(r.Context(), `SELECT jsonb_build_object('id',f.id,'role',f.role,'version',f.version,'state',f.state,'details',v.attributes,'listing_id',v.listing_id)`+profileListing+` WHERE f.id=$1 AND w.created_by=$2`, id, domainkit.ActorID(r.Context())).Scan(&body)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = profileConflict()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, 200, body)
}

const profileAuthority = ` AND EXISTS(SELECT 1 ` + visibleListing + ` AND item.id=v.listing_id AND item.version=v.listing_version
 AND item.workspace_id=f.workspace_id AND item.kind=f.role AND item.category_case_id=v.category_case_id AND item.policy_id=v.policy_id) `

func (s *svc) changeProfile(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in struct {
			Version int64 `json:"version"`
		}
		var scope publicationScope
		var decision moderationCase
		read := `SELECT f.id,f.version,v.policy_id,v.category_case_id,v.digest,v.attributes,f.state,f.role,v.listing_id,f.workspace_id` + profileListing + ` WHERE f.id=$1 AND w.created_by=$2 AND f.version=$3`
		moderate := action == "submit" || action == "publish"
		if moderate {
			read += profileAuthority
		}
		var attrs profileDetails
		var state, role string
		var listing, workspace ids.ID
		pre := func(ctx context.Context) error {
			e := s.rt.Pool.QueryRow(ctx, read, id, domainkit.ActorID(ctx), in.Version).Scan(&scope.Product, &scope.Version, &scope.Policy, &scope.Category, &scope.Digest, &attrs, &state, &role, &listing, &workspace)
			if errors.Is(e, pgx.ErrNoRows) {
				return profileConflict()
			}
			if e != nil {
				return e
			}
			if state == "ARCHIVED" || action == "submit" && state != "DRAFT" || action == "publish" && state != "UNDER_REVIEW" && state != "PAUSED" || action == "pause" && state != "PUBLISHED" {
				return profileConflict()
			}
			if !moderate {
				return nil
			}
			if _, _, e = s.eligibilityProofs(ctx, scope.Category); e != nil {
				return e
			}
			if e = s.checkProfileMedia(ctx, workspace, role, attrs); e != nil {
				return e
			}
			ref := "storefront:" + id.String() + ":" + strconv.FormatInt(in.Version, 10)
			decision, e = s.moderationReview(ctx, ref, "Review public profile", attrs.Name, map[string]any{"scope": scope, "profile": attrs, "role": role, "listing_id": listing}, scope, action == "submit")
			return e
		}
		s.rt.CommandWithPre(w, r, "profile."+action, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			var fresh publicationScope
			var current string
			err := tx.QueryRow(ctx, read+" FOR UPDATE OF f", id, domainkit.ActorID(ctx), in.Version).Scan(&fresh.Product, &fresh.Version, &fresh.Policy, &fresh.Category, &fresh.Digest, &attrs, &current, &role, &listing, &workspace)
			if errors.Is(err, pgx.ErrNoRows) || err == nil && (current != state || fresh != scope) {
				return domainkit.Change{}, profileConflict()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			next := map[string]string{"submit": "UNDER_REVIEW", "publish": "PUBLISHED", "pause": "PAUSED", "archive": "ARCHIVED"}[action]
			if action == "submit" {
				_, err = tx.Exec(ctx, "INSERT INTO provider_profile_reviews(profile_id,version,admin_case) VALUES($1,$2,$3)", id, in.Version, decision.ID)
			} else if action == "publish" {
				if decision.Outcome == "REMOVE" {
					next = "REJECTED"
				}
				var matched ids.ID
				err = tx.QueryRow(ctx, `UPDATE provider_profile_reviews SET decision=$4,published_at=CASE WHEN $4='KEEP' THEN now() END WHERE profile_id=$1 AND version=$2 AND admin_case=$3 RETURNING profile_id`, id, in.Version, decision.ID, decision.Outcome).Scan(&matched)
				if errors.Is(err, pgx.ErrNoRows) {
					return domainkit.Change{}, profileConflict()
				}
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if _, err = tx.Exec(ctx, "UPDATE provider_public_profiles SET state=$2 WHERE id=$1", id, next); err != nil {
				return domainkit.Change{}, err
			}
			return s.profileChange(ctx, tx, id, in.Version, next)
		})
	}
}

const publishedProfile = ` f.state='PUBLISHED' AND rv.decision='KEEP' AND w.closed_at IS NULL
 AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.source_kind='media' AND sig.precedence>=3 AND (
 v.attributes->>'logo_media_id'=sig.source_id::text OR v.attributes->'gallery_media_ids' ? sig.source_id::text OR (f.role='VENDOR' AND EXISTS(SELECT FROM vendor_product_versions pv WHERE pv.product_id=v.listing_id AND pv.version=v.listing_version
 AND (pv.payload->'media_ids' ? sig.source_id::text OR pv.payload->'attributes'->'safety_document_refs' ? sig.source_id::text OR pv.payload->'attributes'->'certification_refs' ? sig.source_id::text)))
 OR (f.role='ARTISAN' AND EXISTS(SELECT FROM artisan_service_versions sv WHERE sv.service_id=v.listing_id AND sv.version=v.listing_version
 AND (sv.payload->'safety_document_refs' ? sig.source_id::text OR sv.payload->'attributes'->'qualification_refs' ? sig.source_id::text OR sv.payload->'attributes'->'insurance_refs' ? sig.source_id::text)))))` + profileAuthority

const directoryProfiles = `SELECT f.id,f.role,cat.category_key,
 jsonb_build_object('id',f.id,'role',f.role,'version',f.version,'details',v.attributes-'logo_media_id'-'gallery_media_ids',
 'has_logo',v.attributes ? 'logo_media_id','gallery_count',coalesce(jsonb_array_length(v.attributes->'gallery_media_ids'),0),
 'verified_rating',score.rating,'review_count',coalesce(score.review_count,0),
 'other_profile_id',CASE WHEN w.legal_type='BUSINESS' AND v.attributes->>'link_other_role'='true' THEN (
    SELECT peer.id FROM (SELECT f.id,f.workspace_id,f.role ` + profileListing + ` WHERE ` + publishedProfile + ` AND v.attributes->>'link_other_role'='true') peer
    WHERE peer.workspace_id=f.workspace_id AND peer.role<>f.role LIMIT 1) END,
 'listing_id',v.listing_id,'listing_version',v.listing_version,
 'category_type_id',d.type_id,'category_key',cat.category_key,'published_at',rv.published_at,'verified_until',er.expires_at)` + profileListing + `
 JOIN provider_category_grants cat ON cat.category_case_id=v.category_case_id
 JOIN provider_eligibility_reviews er ON er.category_case_id=cat.category_case_id
 JOIN searchable d ON d.policy_id=v.policy_id
 LEFT JOIN provider_listing_ratings score ON score.listing_id=v.listing_id AND score.role=f.role
 WHERE ` + publishedProfile + ` AND ($1::uuid IS NULL OR f.id=$1)
 AND ($8='' OR v.attributes->>'region'=$8) AND ($9='' OR f.role=$9)
 AND ($10::integer=0 OR score.rating>=$10)
 AND ($11::integer=0 OR (v.attributes->>'capacity')::integer>=$11)
 AND (d.matches OR strpos(lower(v.attributes->>'name'),lower($4))>0)
`

func (s *svc) profileDirectory(w http.ResponseWriter, r *http.Request) {
	q, e := parseDiscovery(r, 20, "category_type_id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	role := strings.ToUpper(r.URL.Query().Get("role"))
	if q.ID != nil {
		role = ""
	}
	if role != "" && role != "ARTISAN" && role != "VENDOR" {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose Vendor or Artisan."))
		return
	}
	var out domainkit.StorefrontResults
	if e = s.discover(r, q, directoryProfiles, &out.Items, &out.Facets, role, q.MinRating, q.MinCapacity); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if q.ID != nil {
		if len(out.Items) != 1 {
			domainkit.Fail(w, r, apperrors.NotFound("PROFILE_NOT_FOUND", "No published profile."))
			return
		}
		domainkit.Data(w, 200, out.Items[0])
		return
	}
	if len(out.Items) > q.Limit {
		out.Next = out.Items[q.Limit-1].ID.String()
		out.Items = out.Items[:q.Limit]
	}
	domainkit.Data(w, 200, out)
}
