package usecases

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const eligibilityKind = "PROVIDER_ELIGIBILITY"

type eligibilityScope struct {
	Workspace     ids.ID `json:"workspace_id"`
	Role          string `json:"role"`
	Category      string `json:"category_key"`
	LegalProof    ids.ID `json:"legal_verification_id"`
	CategoryProof ids.ID `json:"category_verification_id"`
}

type eligibilityDecision struct {
	ID        ids.ID           `json:"id"`
	Kind      string           `json:"kind"`
	Source    string           `json:"source_service"`
	Reference string           `json:"source_reference"`
	Scope     eligibilityScope `json:"attributes"`
	State     string           `json:"state"`
	Version   int64            `json:"version"`
	Outcome   string           `json:"outcome"`
	Maker     ids.ID           `json:"proposed_by"`
	Checker   ids.ID           `json:"decided_by"`
}

func (s *svc) eligibilityProofs(ctx context.Context, id ids.ID) (workspaceVerification, workspaceVerification, error) {
	category, err := s.ownedWorkspaceVerification(ctx, id)
	var legal workspaceVerification
	if err != nil {
		return category, legal, err
	}
	if category.Requirement != categoryEligibility {
		return category, legal, apperrors.InvalidRequest("Choose a category verification case.")
	}
	err = s.rt.Pool.QueryRow(ctx, `SELECT id FROM provider_workspace_verification_cases WHERE workspace_id=$1 AND superseded_by IS NULL`, category.WorkspaceID).Scan(&legal.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return category, legal, apperrors.Unprocessable("LEGAL_PROOF_REQUIRED", "Complete legal verification first.")
	}
	if err != nil {
		return category, legal, err
	}
	legal, err = s.ownedWorkspaceVerification(ctx, legal.ID)
	if err != nil {
		return category, legal, err
	}
	for _, proof := range []*workspaceVerification{&legal, &category} {
		if proof.VerificationID != nil {
			if err := s.readWorkspaceVerification(ctx, proof); err != nil {
				return category, legal, err
			}
		}
		if proof.Status != "VERIFIED" || proof.ExpiresAt == nil || proof.Requirement == "BUSINESS_REGISTRATION" && proof.RegistryStatus != "REGISTERED" {
			return category, legal, apperrors.Unprocessable("CURRENT_PROOF_REQUIRED", "Complete both legal and category verification before requesting review.")
		}
	}
	return category, legal, nil
}

// Admin owns the decision. Repeating intake after an interrupted request returns
// the same case by source reference. Always read its current state independently.
func (s *svc) adminEligibility(ctx context.Context, id ids.ID, scope eligibilityScope, legalType string) (eligibilityDecision, error) {
	var response struct{ Data eligibilityDecision }
	if s.admin == nil {
		return response.Data, apperrors.Unavailable("The Admin service is unavailable.")
	}
	ref := "provider-category:" + id.String()
	// Legal type is an admission-time queue hint. The existing proof identifiers
	// remain authoritative and older cases without this metadata remain valid.
	attributes := struct {
		eligibilityScope
		LegalType string `json:"legal_type"`
	}{scope, legalType}
	body := map[string]any{"kind": eligibilityKind, "source_reference": ref, "title": "Review " + scope.Role + " category eligibility",
		"summary": scope.Category, "attributes": attributes}
	if err := s.admin.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/cases", IdempotencyKey: "v2:" + ref, Body: body}, nil); err != nil {
		return response.Data, httpx.ToAppError(err)
	}
	query := url.Values{"kind": {eligibilityKind}, "reference": {ref}}
	if err := s.admin.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/cases/by-source", Query: query}, &response); err != nil {
		return response.Data, httpx.ToAppError(err)
	}
	d := response.Data
	if d.ID.ValidateV7() != nil || d.Kind != eligibilityKind || d.Source != string(platform.ArtisanService) || d.Reference != ref || d.Scope != scope || d.Version < 1 {
		return d, apperrors.PermissionDenied("The Admin case does not match the requested eligibility scope.")
	}
	switch d.State {
	case "OPEN", "IN_REVIEW", "PROPOSED":
		d.Outcome = "UNDER_REVIEW"
	case "DECIDED":
		if d.Maker.ValidateV7() != nil || d.Checker.ValidateV7() != nil || d.Maker == d.Checker || (d.Outcome != "APPROVED" && d.Outcome != "REJECTED") {
			return d, apperrors.PermissionDenied("A separate reviewer and supervisor must confirm eligibility.")
		}
	default:
		return d, apperrors.Conflict("REVIEW_UNAVAILABLE", "This case is no longer available for review.")
	}
	return d, nil
}

func (s *svc) reviewEligibility(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var decision eligibilityDecision
	var legalID ids.ID
	var expiry time.Time
	pre := func(ctx context.Context) error {
		category, legal, err := s.eligibilityProofs(ctx, id)
		if err != nil {
			return err
		}
		legalID = legal.ID
		expiry = *legal.ExpiresAt
		if category.ExpiresAt.Before(expiry) {
			expiry = *category.ExpiresAt
		}
		scope := eligibilityScope{Workspace: category.WorkspaceID, Role: category.Role, Category: category.Category, LegalProof: *legal.VerificationID, CategoryProof: *category.VerificationID}
		decision, err = s.adminEligibility(ctx, id, scope, legal.legalType)
		return err
	}
	s.rt.CommandWithPre(w, r, "provider.eligibility.review", nil, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, err := tx.Exec(ctx, `INSERT INTO provider_eligibility_reviews AS existing
			(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
			SELECT c.id,l.id,$3,l.verification_id,c.verification_id,$6,$7,$8
			FROM provider_category_verification_cases c JOIN provider_workspace_verification_cases l ON l.workspace_id=c.workspace_id
			WHERE c.id=$1 AND l.id=$2 AND l.superseded_by IS NULL AND c.superseded_by IS NULL AND l.verification_id=$4 AND c.verification_id=$5 AND $8>now()
			ON CONFLICT (category_case_id) DO UPDATE SET state=excluded.state,admin_version=excluded.admin_version,
			expires_at=excluded.expires_at,updated_at=now()
			WHERE existing.admin_case_id=excluded.admin_case_id AND existing.admin_version<=excluded.admin_version
			AND (existing.state='UNDER_REVIEW' OR existing.state=excluded.state)`,
			id, legalID, decision.ID, decision.Scope.LegalProof, decision.Scope.CategoryProof, decision.Outcome, decision.Version, expiry)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("REVIEW_CHANGED", "Reload the current verification case and review.")
		}
		var current bool
		if err = tx.QueryRow(ctx, "SELECT expires_at>clock_timestamp() FROM provider_eligibility_reviews WHERE category_case_id=$1", id).Scan(&current); err != nil {
			return domainkit.Change{}, err
		}
		if !current {
			return domainkit.Change{}, apperrors.Conflict("PROOF_CHANGED", "Refresh the case before continuing.")
		}
		result := map[string]any{"category_case_id": id, "review_state": decision.Outcome, "expires_at": expiry}
		changes, err := s.reconcileGrant(ctx, tx, id, decision)
		return domainkit.Change{Body: result, Events: changes, Audit: &audit.Event{Action: "provider.eligibility.reviewed", TargetType: "verification_case", TargetID: id, Changes: result}}, err
	})
}

func (s *svc) workspaceRoles(w http.ResponseWriter, r *http.Request) {
	workspace, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	if _, err := s.ownedWorkspaceLegalType(ctx, workspace); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := s.rt.Pool.Query(ctx, `SELECT a.role,requested.key,c.id,
		CASE WHEN a.state='DRAFT' THEN 'DRAFT' WHEN review.expires_at<=now() THEN 'EXPIRED'
		ELSE coalesce(review.state,'EVIDENCE_REQUIRED') END
		FROM provider_onboarding_flows f JOIN provider_role_applications a ON a.flow_id=f.id
		CROSS JOIN LATERAL jsonb_array_elements_text(nullif(a.details->'categories','null'::jsonb)) requested(key)
		LEFT JOIN provider_category_verification_cases c ON c.application_flow_id=f.id AND c.superseded_by IS NULL AND c.provider_role=a.role AND c.category_key=requested.key
		LEFT JOIN provider_eligibility_reviews review ON review.category_case_id=c.id
		WHERE f.workspace_id=$1 AND f.account_id=$2 ORDER BY a.role,requested.key`, workspace, domainkit.ActorID(ctx))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	type categoryReview struct {
		Role     string  `json:"role"`
		Category string  `json:"category_key"`
		Case     *ids.ID `json:"category_case_id,omitempty"`
		State    string  `json:"review_state"`
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (categoryReview, error) {
		var item categoryReview
		err := row.Scan(&item.Role, &item.Category, &item.Case, &item.State)
		return item, err
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"workspace_id": workspace, "items": items})
}
