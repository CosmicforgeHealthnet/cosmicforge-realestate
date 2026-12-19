package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
)

func policySelection(values, allowed []string) bool {
	for i, value := range values {
		if !slices.Contains(allowed, value) || slices.Contains(values[:i], value) {
			return false
		}
	}
	return true
}

func validatePublication(ctx context.Context, db querier, p domainkit.ProviderPolicy, lock bool) error {
	if p.TypeID.Version() != 5 || p.Version < 1 || p.SchemaVersion < 1 || p.EffectiveAt.IsZero() {
		return apperrors.InvalidRequest("Choose a catalogue type, schema version, policy revision and effective date.")
	}
	query := `SELECT publication_policy FROM provider_taxonomy_schema_drafts WHERE node_id=$1 AND role=$2 AND version=$3`
	if lock {
		query += " FOR UPDATE"
	}
	var candidate struct {
		Modes []string `json:"candidate_listing_modes"`
	}
	err := db.QueryRow(ctx, query, p.TypeID, p.Role, p.SchemaVersion).Scan(&candidate)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.Unprocessable("POLICY_SCHEMA_REQUIRED", "Choose an imported canonical schema for this role.")
	}
	if err != nil {
		return err
	}
	var next int64
	var current bool
	err = db.QueryRow(ctx, `SELECT coalesce(max(revision),0)+1,coalesce(max(effective_at)<=$2,true)
		FROM provider_publication_policies WHERE type_id=$1`, p.TypeID, p.EffectiveAt).Scan(&next, &current)
	if err != nil {
		return err
	}
	if next != p.Version || !current || p.Retired && next == 1 {
		return apperrors.Conflict("POLICY_REVISION_CHANGED", "Use the next revision and a nondecreasing effective date.")
	}
	if !validLabels(p.Aliases) || !validLabels(p.Brands) || !validLabels(p.Collections) || p.Role != vendorRole && len(p.Brands) > 0 {
		return apperrors.InvalidRequest("Use distinct aliases and collections. Brands require a product type.")
	}
	if p.Request != nil {
		var ok bool
		if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_category_requests q JOIN provider_taxonomy_nodes leaf ON leaf.id=$1 JOIN provider_taxonomy_nodes parent ON parent.id=leaf.parent_id
 WHERE q.id=$2 AND q.resolution_id IS NULL AND q.parent_id IN(leaf.parent_id,parent.parent_id) AND lower(q.label) IN(SELECT lower(unnest($3::text[]))))`, p.TypeID, p.Request, p.Aliases).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return apperrors.Conflict("CATEGORY_MAPPING_CHANGED", "Use an open request under this type's parent and include its label as an alias.")
		}
	}
	if p.Retired {
		if p.Display != nil || p.RiskTier != "" || len(p.Regions)+len(p.Units)+len(p.Grades)+len(p.Modes)+len(p.Conditions)+len(p.RequiredProofs)+len(p.RequiredCover)+len(p.Aliases)+len(p.Collections)+len(p.Brands) > 0 || p.Request != nil {
			return apperrors.InvalidRequest("Retirement must contain no permissions.")
		}
		return nil
	}
	if p.Display != nil && !validCategoryDisplay(p.Display) {
		return apperrors.InvalidRequest("Choose a catalogue icon, display order and localized labels.")
	}
	if err := validateListingRestrictions(p); err != nil {
		return err
	}
	if len(p.Modes) == 0 || !policySelection(p.Modes, candidate.Modes) {
		return apperrors.InvalidRequest("Choose distinct listing modes supported by the schema.")
	}
	if p.Role == vendorRole && (len(p.Conditions) == 0 || !policySelection(p.Conditions, []string{"NEW", "USED", "REFURBISHED", "OPEN_BOX"})) || p.Role == Role && len(p.Conditions) > 0 {
		return apperrors.InvalidRequest("Choose supported product conditions for Vendor types only.")
	}
	if !policySelection(p.RequiredCover, coverKinds(p.Role)) {
		return apperrors.InvalidRequest("Choose supported coverage for this role.")
	}
	if !policySelection(p.RequiredProofs, []string{"LEGAL", "CATEGORY", "CERTIFICATION", "SAFETY", "INSPECTION"}) ||
		!slices.Contains(p.RequiredProofs, "LEGAL") || !slices.Contains(p.RequiredProofs, "CATEGORY") {
		return apperrors.InvalidRequest("Legal and category proof are mandatory.")
	}
	return nil
}

func (s *svc) checkPublication(w http.ResponseWriter, r *http.Request) {
	var p domainkit.ProviderPolicy
	if err := httpx.DecodeJSON(w, r, &p, 16384); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if err := validatePublication(r.Context(), s.rt.Pool, p, false); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]bool{"valid": true})
}

func (s *svc) applyPublication(w http.ResponseWriter, r *http.Request) {
	var in domainkit.ProviderPolicyCommand
	s.rt.Command(w, r, "provider.publication.apply", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		p := in.Policy
		digest, err := p.Digest()
		if err != nil {
			return domainkit.Change{}, err
		}
		if digest != in.Digest || in.ID.ValidateV7() != nil || in.Maker.ValidateV7() != nil || in.Checker.ValidateV7() != nil || in.Maker == in.Checker {
			return domainkit.Change{}, apperrors.PermissionDenied("A matching digest and two distinct Admin approvals are required.")
		}
		var applied bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM provider_publication_policies WHERE id=$1 AND digest=$2 AND maker_id=$3 AND checker_id=$4)`, in.ID, digest, in.Maker, in.Checker).Scan(&applied)
		if err != nil {
			return domainkit.Change{}, err
		}
		if applied {
			return domainkit.Change{Body: in}, nil
		}
		if err := validatePublication(ctx, tx, p, true); err != nil {
			return domainkit.Change{}, err
		}
		_, err = tx.Exec(ctx, `INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, in.ID, p.TypeID, p.SchemaVersion, p.Version, p.EffectiveAt, p, digest, in.Maker, in.Checker)
		if err != nil {
			return domainkit.Change{}, err
		}
		if p.Request != nil {
			tag, e := tx.Exec(ctx, "UPDATE provider_category_requests SET resolution_id=$1 WHERE id=$2 AND resolution_id IS NULL", in.ID, p.Request)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, apperrors.Conflict("CATEGORY_MAPPING_CHANGED", "The request was already mapped.")
			}
		}
		_, err = tx.Exec(ctx, "INSERT INTO provider_policy_activations(policy_id,due_at) VALUES($1,$2)", in.ID, p.EffectiveAt)
		if err == nil {
			err = s.emit(ctx, tx, "artisan.taxonomy.applied.v1", "publication_policy", in.ID, map[string]any{
				"id": in.ID, "type_id": p.TypeID, "schema_version": p.SchemaVersion, "revision": p.Version, "effective_at": p.EffectiveAt, "retired": p.Retired, "digest": digest,
			})
		}
		return domainkit.Change{Body: in, Audit: &audit.Event{Action: "provider.policy.applied", TargetType: "publication_policy", TargetID: in.ID}}, err
	})
}

func (s *svc) effectivePolicy(w http.ResponseWriter, r *http.Request) {
	seed, err := catalogue.Open()
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	node, err := taxonomyNode(seed, chi.URLParam(r, "id"), "")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var policy json.RawMessage
	err = s.rt.Pool.QueryRow(r.Context(), `SELECT policy FROM provider_publication_policies
		WHERE type_id=$1 AND effective_at<=now() ORDER BY revision DESC LIMIT 1`, node.ID).Scan(&policy)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("POLICY_NOT_EFFECTIVE", "No approved policy is effective for this type.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, policy)
}
