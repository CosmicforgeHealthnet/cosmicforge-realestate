package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/shared/onboarding"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

type correctionScope struct {
	Workspace ids.ID `json:"workspace_id"`
	Proof     ids.ID `json:"legal_verification_id"`
	Digest    string `json:"proposal_digest"`
}
type correctionDecision struct {
	ID         ids.ID          `json:"id"`
	Kind       string          `json:"kind"`
	Ref        string          `json:"source_reference"`
	Source     string          `json:"source_service"`
	State      string          `json:"state"`
	Outcome    string          `json:"outcome"`
	Version    int64           `json:"version"`
	Reviewer   ids.ID          `json:"proposed_by"`
	Supervisor ids.ID          `json:"decided_by"`
	Scope      correctionScope `json:"attributes"`
}

// Bind the Admin decision to a single proposal. No registry numbers, files
// or information about the incumbent workspace leave Provider for this review.
func (s *svc) reviewCorrection(ctx context.Context, scope correctionScope) (correctionDecision, error) {
	var response struct{ Data correctionDecision }
	if s.admin == nil {
		return response.Data, apperrors.Unavailable("Registration review unavailable.")
	}
	ref := "registry-correction:" + scope.Digest
	body := map[string]any{"kind": "HIGH_RISK", "source_reference": ref, "title": "Review duplicate registration correction", "summary": "A verified registration collided with an existing claim. Decide whether this applicant may start fresh verification with corrected details. Original ownership stays unchanged.", "attributes": scope}
	if err := s.admin.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/cases", IdempotencyKey: ref, Body: body}, nil); err != nil {
		return response.Data, httpx.ToAppError(err)
	}
	if err := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {"HIGH_RISK"}, "reference": {ref}}}, &response); err != nil {
		return response.Data, httpx.ToAppError(err)
	}
	d := response.Data
	if d.Kind != "HIGH_RISK" || d.Ref != ref || d.Source != string(platform.ArtisanService) || d.Scope != scope || d.ID.ValidateV7() != nil || d.Version < 1 {
		return d, apperrors.PermissionDenied("Registration review details did not match.")
	}
	switch d.State {
	case "OPEN", "IN_REVIEW", "PROPOSED":
		d.Outcome = "UNDER_REVIEW"
	case "DECIDED":
		if d.Reviewer.ValidateV7() != nil || d.Supervisor.ValidateV7() != nil || d.Reviewer == d.Supervisor || d.Outcome != "CLEARED" && d.Outcome != "RESTRICT" {
			return d, apperrors.PermissionDenied("A separate reviewer and supervisor must confirm the decision.")
		}
	default:
		return d, apperrors.Conflict("REVIEW_UNAVAILABLE", "This registration review is unavailable.")
	}
	return d, nil
}

func (s *svc) correctRegistration(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Proof    ids.ID   `json:"verification_id"`
		Expected int64    `json:"expected_version"`
		Number   string   `json:"registration_number"`
		Media    []ids.ID `json:"media_ids"`
		Types    []string `json:"evidence_types"`
	}
	var next workspaceVerification
	var decision correctionDecision
	stale := apperrors.Conflict("REGISTRATION_CHANGED", "Only a conflicting, unregistered workspace without linked category proofs may restart business verification.")
	eligible := func(ctx context.Context, db querier) error {
		var ok bool
		e := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_workspaces w
 JOIN provider_workspace_verification_cases c ON c.workspace_id=w.id AND c.id=$2 AND c.verification_id=$3 AND c.superseded_by IS NULL
 JOIN provider_verified_business_registrations reg ON reg.country=w.registration_country AND reg.registry=w.registration_registry
 AND reg.registration_no=w.registration_number AND reg.workspace_id<>w.id
 WHERE w.id=$1 AND w.created_by=$4 AND w.closed_at IS NULL AND w.version=$5 AND w.registration_number<>$6
 AND NOT EXISTS(SELECT FROM provider_category_verification_cases WHERE workspace_id=w.id)
 AND NOT EXISTS(SELECT FROM provider_verified_business_registrations b WHERE b.workspace_id=w.id OR
 (b.country=w.registration_country AND b.registry=w.registration_registry AND b.registration_no=$6)))`, next.WorkspaceID, id, input.Proof, domainkit.ActorID(ctx), input.Expected, input.Number).Scan(&ok)
		if e != nil {
			return e
		}
		if !ok {
			return stale
		}
		return nil
	}
	pre := func(ctx context.Context) error {
		if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
			return e
		}
		previous, e := s.ownedWorkspaceVerification(ctx, id)
		if e != nil {
			return e
		}
		if previous.Requirement != "BUSINESS_REGISTRATION" || previous.VerificationID == nil || *previous.VerificationID != input.Proof {
			return stale
		}
		var validNumber bool
		input.Number, validNumber = onboarding.NormalizeNumber(input.Number)
		if !validNumber || len(input.Types) == 0 {
			return apperrors.InvalidRequest("Provide a corrected registration number and a fresh classified dossier.")
		}
		for _, media := range input.Media {
			if slices.Contains(previous.evidence, media) {
				return apperrors.InvalidRequest("Choose new documents for this registration.")
			}
		}
		next = previous
		next.ID = ids.New()
		next.VerificationID = nil
		next.Status = "DRAFT"
		next.evidence, next.proofTypes = input.Media, input.Types
		if e = eligible(ctx, s.rt.Pool); e != nil {
			return e
		}
		if e = s.readWorkspaceVerification(ctx, &previous); e != nil {
			return e
		}
		if previous.Status != "VERIFIED" || previous.RegistryStatus != "REGISTRATION_CONFLICT" {
			return stale
		}
		if e = s.verifyWorkspaceEvidence(ctx, next); e != nil {
			return e
		}
		b, e := json.Marshal(input)
		if e != nil {
			return e
		}
		decision, e = s.reviewCorrection(ctx, correctionScope{next.WorkspaceID, input.Proof, security.SHA256Hex(b)})
		return e
	}
	s.rt.CommandWithPre(w, r, "provider.verification.registration_correction", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if _, e := readWorkspaceLegalDetails(tx.QueryRow(ctx, ownedWorkspaceLegalDetails+" FOR UPDATE OF w", next.WorkspaceID, domainkit.ActorID(ctx))); e != nil {
			return domainkit.Change{}, e
		}
		if e := eligible(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if decision.Outcome != "CLEARED" {
			return domainkit.Change{Body: map[string]any{"review_id": decision.ID, "status": decision.Outcome}}, nil
		}
		tag, e := tx.Exec(ctx, "UPDATE provider_workspace_verification_cases SET superseded_by=$1 WHERE id=$2 AND superseded_by IS NULL AND verification_id=$3", next.ID, id, input.Proof)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, stale
		}
		if _, e = tx.Exec(ctx, "UPDATE provider_workspaces SET registration_number=$2,version=version+1 WHERE id=$1", next.WorkspaceID, input.Number); e != nil {
			return domainkit.Change{}, e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,evidence_media_ids,evidence_types)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,$5)`, next.ID, next.WorkspaceID, next.openedBy, next.evidence, next.proofTypes); e != nil {
			return domainkit.Change{}, e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO provider_registration_corrections(previous_case,replacement_case,applicant,admin_case,decision_version,reviewer,supervisor,proposal_digest)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, next.ID, next.openedBy, decision.ID, decision.Version, decision.Reviewer, decision.Supervisor, decision.Scope.Digest); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Body: next, Audit: &audit.Event{Action: "provider.registration.corrected", TargetType: "verification_case", TargetID: next.ID, Changes: map[string]any{"review_id": decision.ID, "previous_case": id}}}, nil
	})
}
