package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

type publicationScope struct {
	Product  ids.ID `json:"product_id"`
	Version  int64  `json:"product_version"`
	Policy   ids.ID `json:"policy_id"`
	Category ids.ID `json:"category_case_id"`
	Digest   string `json:"digest"`
}
type moderationCase struct {
	ID         ids.ID `json:"id"`
	Kind       string `json:"kind"`
	Source     string `json:"source_service"`
	Reference  string `json:"source_reference"`
	State      string `json:"state"`
	Outcome    string `json:"outcome"`
	Maker      ids.ID `json:"proposed_by"`
	Checker    ids.ID `json:"decided_by"`
	Attributes struct {
		Recall recallScope      `json:"recall"`
		Scope  publicationScope `json:"scope"`
	} `json:"attributes"`
}

func publicationRequirements(p productView, rule domainkit.ProviderPolicy) error {
	if (slices.Contains(p.Modes, "PREORDER") || slices.Contains(p.Modes, "MADE_TO_ORDER")) && (p.Supply == nil || p.Supply.LeadDays < 1) {
		return apperrors.Unprocessable("LEAD_TIME_REQUIRED", "Supply an estimated lead time for future production.")
	}
	var condition, brand string
	if len(rule.Brands) > 0 && (json.Unmarshal(p.Attributes["brand"], &brand) != nil || !slices.Contains(rule.Brands, brand)) {
		return apperrors.Unprocessable("BRAND_RESTRICTED", "Choose a permitted brand for this type.")
	}
	if rule.Retired || rule.TypeID != p.Type || rule.Role != vendorRole || rule.SchemaVersion != p.SchemaVersion ||
		json.Unmarshal(p.Attributes["condition"], &condition) != nil || !slices.Contains(rule.Conditions, condition) || !policySelection(p.Modes, rule.Modes) {
		return apperrors.Unprocessable("PUBLICATION_RESTRICTED", "Check the effective condition, listing modes and schema for this product type.")
	}
	if len(p.MediaIDs) == 0 || p.Region == "" || strings.TrimSpace(p.Description) == "" || strings.TrimSpace(p.Delivery) == "" || strings.TrimSpace(p.Returns) == "" || strings.TrimSpace(p.Warranty) == "" {
		return apperrors.Unprocessable("PRODUCT_INCOMPLETE", "Add a photograph, description, region and delivery, return and warranty terms.")
	}
	for proof, key := range map[string]string{"SAFETY": "safety_document_refs", "CERTIFICATION": "certification_refs"} {
		var refs []ids.ID
		if slices.Contains(rule.RequiredProofs, proof) && (json.Unmarshal(p.Attributes[key], &refs) != nil || len(refs) == 0) {
			return apperrors.Unprocessable("PRODUCT_PROOF_REQUIRED", "Attach the category's required safety documents and certificates.")
		}
	}
	return nil
}

func publicationAccess(ctx context.Context, db querier, p productView, lock bool) (publicationScope, error) {
	scope := publicationScope{Product: p.ID, Version: p.Version}
	if lock {
		var typ ids.ID
		if err := db.QueryRow(ctx, `SELECT node_id FROM provider_taxonomy_schema_drafts WHERE node_id=$1 AND version=$2 FOR SHARE`, p.Type, p.SchemaVersion).Scan(&typ); err != nil {
			return scope, err
		}
	}
	query := `SELECT policy.id,policy.policy,c.category_case_id FROM provider_role_grants g
 JOIN provider_workspace_memberships m ON m.workspace_id=g.workspace_id AND m.account_id=$1 AND m.membership='OWNER'
 JOIN provider_category_grants c ON c.role_id=g.id
 JOIN provider_eligibility_reviews r ON r.category_case_id=c.category_case_id AND r.state='APPROVED' AND r.expires_at>now()
 JOIN provider_taxonomy_nodes n ON n.id=$2 AND starts_with(n.key,c.category_key||'/')
 JOIN provider_publication_policies policy ON policy.type_id=n.id AND policy.effective_at<=now()
 WHERE g.workspace_id=$3 AND g.role='VENDOR' AND g.state='ACTIVE' AND c.state='ACTIVE'
 ORDER BY policy.revision DESC LIMIT 1`
	if lock {
		query += " FOR SHARE OF g,c,r,m"
	}
	var rule domainkit.ProviderPolicy
	err := db.QueryRow(ctx, query, domainkit.ActorID(ctx), p.Type, p.Workspace).Scan(&scope.Policy, &rule, &scope.Category)
	if errors.Is(err, pgx.ErrNoRows) {
		return scope, apperrors.PermissionDenied("Publication requires an active Vendor grant, current category proof and approved policy.")
	}
	if err != nil {
		return scope, err
	}
	if err = publicationRequirements(p, rule); err != nil {
		return scope, err
	}
	b, err := json.Marshal(p.productDraft)
	scope.Digest = security.SHA256Hex(b)
	return scope, err
}

func (s *svc) moderateProduct(ctx context.Context, p productView, scope publicationScope, submit bool) (moderationCase, error) {
	ref := "vendor-product:" + p.ID.String() + ":" + strconv.FormatInt(p.Version, 10) + ":" + scope.Policy.String()
	return s.moderationReview(ctx, ref, "Review Vendor product", p.Title, map[string]any{"scope": scope, "product": p.productDraft}, scope, submit)
}
func (s *svc) moderationReview(ctx context.Context, ref, title, summary string, attributes map[string]any, scope publicationScope, submit bool) (moderationCase, error) {
	var response struct{ Data moderationCase }
	if s.admin == nil {
		return response.Data, apperrors.Unavailable("Admin is unavailable.")
	}
	if submit {
		body := map[string]any{"kind": "MODERATION", "source_reference": ref, "title": title, "summary": summary, "attributes": attributes}
		if err := s.admin.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/cases", IdempotencyKey: ref, Body: body}, nil); err != nil {
			return response.Data, httpx.ToAppError(err)
		}
	}
	if err := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {"MODERATION"}, "reference": {ref}}}, &response); err != nil {
		return response.Data, httpx.ToAppError(err)
	}
	d := response.Data
	if d.ID.ValidateV7() != nil || d.Reference != ref || d.Source != string(platform.ArtisanService) || d.Kind != "MODERATION" || d.Attributes.Scope != scope {
		return d, apperrors.PermissionDenied("The moderation decision does not match this listing version.")
	}
	if !submit && (d.State != "DECIDED" || d.Checker.ValidateV7() != nil || d.Maker.ValidateV7() != nil || d.Maker == d.Checker || (d.Outcome != "KEEP" && d.Outcome != "REMOVE")) {
		return d, apperrors.Conflict("MODERATION_PENDING", "A separate reviewer and supervisor must complete moderation.")
	}
	return d, nil
}

func (s *svc) productTransition(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input struct {
			Version int64 `json:"version"`
		}
		var p productView
		var scope publicationScope
		var d moderationCase
		var target string
		changed := apperrors.Conflict("PRODUCT_CHANGED", "Reload the product and check its version and state.")
		pre := func(ctx context.Context) error {
			var e error
			p, e = scanProduct(s.rt.Pool.QueryRow(ctx, productQuery+" AND p.id=$2", domainkit.ActorID(ctx), id))
			if e != nil {
				return e
			}
			if p.Version != input.Version {
				return changed
			}
			switch {
			case action == "archive" && p.State != "ARCHIVED":
				target = "ARCHIVED"
				return nil
			case action == "pause" && (p.State == "PUBLISHED" || p.State == "UNDER_REVIEW"):
				target = "PAUSED"
				return nil
			case action == "submit" && p.State == "DRAFT":
				target = "UNDER_REVIEW"
			case action == "publish" && (p.State == "UNDER_REVIEW" || p.State == "PAUSED"):
				target = "PUBLISHED"
			default:
				return changed
			}
			scope, e = publicationAccess(ctx, s.rt.Pool, p, false)
			if e != nil {
				return e
			}
			if _, _, e = s.eligibilityProofs(ctx, scope.Category); e != nil {
				return e
			}
			if e = s.validateProductMedia(ctx, p.productDraft); e != nil {
				return e
			}
			if action == "publish" {
				var match bool
				if e = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendor_publication_reviews WHERE product_id=$1 AND version=$2 AND policy_id=$3 AND category_case_id=$4 AND digest=$5)`, id, p.Version, scope.Policy, scope.Category, scope.Digest).Scan(&match); e != nil {
					return e
				}
				if !match {
					return apperrors.Conflict("REVIEW_STALE", "Pause and save a new version for review under the current policy.")
				}
			}
			d, e = s.moderateProduct(ctx, p, scope, action == "submit")
			if e == nil && action == "publish" && d.Outcome == "REMOVE" {
				target = "REJECTED"
			}
			return e
		}
		s.rt.CommandWithPre(w, r, "vendor.product."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			current, err := scanProduct(tx.QueryRow(ctx, productQuery+" AND p.id=$2 FOR UPDATE OF p", domainkit.ActorID(ctx), id))
			if err != nil {
				return domainkit.Change{}, err
			}
			if current.Recall != "" && (action == "submit" || action == "publish") || current.Version != p.Version || current.State != p.State {
				return domainkit.Change{}, changed
			}
			if action == "submit" || action == "publish" {
				confirmed, err := publicationAccess(ctx, tx, current, true)
				if err != nil {
					return domainkit.Change{}, err
				}
				if scope != confirmed {
					return domainkit.Change{}, changed
				}
				if action == "submit" {
					_, err = tx.Exec(ctx, `INSERT INTO vendor_publication_reviews(product_id,version,policy_id,category_case_id,digest,admin_case_id) VALUES($1,$2,$3,$4,$5,$6)`, id, p.Version, scope.Policy, scope.Category, scope.Digest, d.ID)
					if err != nil {
						return domainkit.Change{}, err
					}
				} else {
					tag, err := tx.Exec(ctx, `UPDATE vendor_publication_reviews SET decision=$1,decided_at=coalesce(decided_at,now()) WHERE product_id=$2 AND version=$3 AND admin_case_id=$4 AND digest=$5`, d.Outcome, id, p.Version, d.ID, scope.Digest)
					if err != nil {
						return domainkit.Change{}, err
					}
					if tag.RowsAffected() != 1 {
						return domainkit.Change{}, changed
					}
				}
			}
			_, err = tx.Exec(ctx, `UPDATE vendor_products SET state=$2,updated_at=now() WHERE id=$1`, id, target)
			p.State = target
			if err == nil {
				err = s.productChanged(ctx, tx, p)
			}
			return domainkit.Change{Body: p, Audit: &audit.Event{Action: "vendor.product." + action, TargetType: "product", TargetID: id, Changes: map[string]any{"state": target, "version": p.Version}}}, err
		})
	}
}
