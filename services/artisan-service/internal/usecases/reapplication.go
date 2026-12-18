package usecases

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A fresh local case gives Verification and Admin separate idempotency
// and moderation identities. It cannot change the prior decision.
func (s *svc) replaceEvidence(w http.ResponseWriter, r *http.Request) {
	s.newProofDraft(w, r, "replace")
}

func (s *svc) renewEvidence(w http.ResponseWriter, r *http.Request) {
	s.newProofDraft(w, r, "renew")
}

func (s *svc) changeRepresentatives(w http.ResponseWriter, r *http.Request) {
	s.newProofDraft(w, r, "representatives")
}

func (s *svc) newProofDraft(w http.ResponseWriter, r *http.Request, intent string) {
	command, action := "provider.verification.replace", "provider.verification.resubmission"
	if intent == "representatives" {
		command, action = "provider.verification.representatives", "provider.verification.representatives_changed"
	} else if intent == "renew" {
		command, action = "provider.verification.renew", "provider.verification.renewal"
	}
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Proof      ids.ID   `json:"verification_id"`
		Media      []ids.ID `json:"media_ids"`
		Reason     string   `json:"reason"`
		ProofTypes []string `json:"evidence_types"`
	}
	var previous, next workspaceVerification
	stale := apperrors.Conflict("PROOF_CHANGED", "Reload the current verification case before submitting replacement evidence.")
	pre := func(ctx context.Context) error {
		var e error
		previous, e = s.ownedWorkspaceVerification(ctx, id)
		if e != nil {
			return e
		}
		if previous.VerificationID == nil || *previous.VerificationID != input.Proof {
			return stale
		}
		if !jobText(input.Reason) || len(input.Reason) > 500 {
			return apperrors.InvalidRequest("Explain the reason for the new application.")
		}
		if e = s.readWorkspaceVerification(ctx, &previous); e != nil {
			return e
		}
		if (intent == "renew" && previous.Status != "EXPIRED") || !slices.Contains([]string{"REJECTED", "EXPIRED", "VERIFIED"}, previous.Status) {
			return stale
		}
		if intent == "representatives" {
			// A change concerns the same registered entity. It never grants access
			// to any named person or makes a new account the workspace owner.
			if previous.Requirement != "BUSINESS_REGISTRATION" || previous.Status != "VERIFIED" || previous.RegistryStatus != "REGISTERED" {
				return stale
			}
			if len(input.ProofTypes) != len(input.Media) {
				return apperrors.InvalidRequest("Classify each document in the updated business dossier.")
			}
			for _, label := range []string{"AUTHORIZED_REPRESENTATIVES", "SIGNATORY_AUTHORITY"} {
				i := slices.Index(input.ProofTypes, label)
				if i < 0 || slices.Contains(input.ProofTypes[i+1:], label) || slices.Contains(previous.evidence, input.Media[i]) {
					return apperrors.Unprocessable("FRESH_EVIDENCE_REQUIRED", "Supply updated representative and signing authority documents.")
				}
			}
		}
		next = previous
		next.ID = ids.New()
		next.VerificationID = nil
		next.RegistryStatus = ""
		next.ExpiresAt = nil
		next.Status = "DRAFT"
		next.evidence = input.Media
		if len(previous.proofTypes) > 0 && len(input.ProofTypes) == 0 {
			return apperrors.Unprocessable("LEGAL_EVIDENCE_INCOMPLETE", "Classify the replacement documents.")
		}
		next.proofTypes = input.ProofTypes
		if next.Requirement == categoryEligibility {
			next.subjectID = next.ID
		}
		var fresh bool
		for _, m := range input.Media {
			if !slices.Contains(previous.evidence, m) {
				fresh = true
			}
		}
		if !fresh {
			return apperrors.Unprocessable("FRESH_EVIDENCE_REQUIRED", "Add new evidence to support the application.")
		}
		return s.verifyWorkspaceEvidence(ctx, next)
	}
	s.rt.CommandWithPre(w, r, command, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		var current bool
		if e := tx.QueryRow(ctx, `SELECT closed_at IS NULL AND created_by=$2 FROM provider_workspaces WHERE id=$1 FOR UPDATE`, previous.WorkspaceID, domainkit.ActorID(ctx)).Scan(&current); e != nil {
			return domainkit.Change{}, e
		}
		if !current {
			return domainkit.Change{}, stale
		}
		// An Admin category refusal is independent of the Verification result.
		// Expiring or replacing the document cannot bypass it.
		var denied, overturned bool
		e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_eligibility_reviews WHERE category_case_id=$1 AND state='REJECTED'),
         EXISTS(SELECT FROM provider_proof_appeals a JOIN provider_eligibility_reviews r ON a.parent_case=r.admin_case_id AND a.category_case_id=r.category_case_id
         WHERE r.category_case_id=$1 AND r.state='REJECTED' AND a.outcome='OVERTURNED' AND a.proof_id=$2)`, id, input.Proof).Scan(&denied, &overturned)
		if e != nil {
			return domainkit.Change{}, e
		}
		if denied && !overturned {
			return domainkit.Change{}, stale
		}
		if previous.Status == "VERIFIED" && !overturned && intent != "representatives" {
			// Only an expired review or lost evidence justifies replacing a
			// still-verified proof. Active category denials require Admin review.
			var invalid bool
			e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_eligibility_reviews WHERE category_case_id=$1 AND expires_at<=now() AND state<>'REJECTED')
 OR EXISTS(SELECT FROM provider_evidence_signals WHERE source_kind='media' AND source_id=ANY($2::uuid[]) AND precedence>=3)`, id, previous.evidence).Scan(&invalid)
			if e != nil {
				return domainkit.Change{}, e
			}
			if !invalid {
				return domainkit.Change{}, stale
			}
		}
		if intent == "representatives" {
			// Older superseded dossiers also contain retired signatories.
			var retired bool
			err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_workspace_verification_cases
 WHERE workspace_id=$1 AND evidence_media_ids && $2::uuid[])`, previous.WorkspaceID, []ids.ID{
				input.Media[slices.Index(input.ProofTypes, "AUTHORIZED_REPRESENTATIVES")],
				input.Media[slices.Index(input.ProofTypes, "SIGNATORY_AUTHORITY")],
			}).Scan(&retired)
			if err != nil {
				return domainkit.Change{}, err
			}
			if retired {
				return domainkit.Change{}, stale
			}
		}
		sql := "UPDATE provider_workspace_verification_cases SET superseded_by=$1 WHERE id=$2 AND verification_id=$3 AND superseded_by IS NULL"
		if previous.Requirement == categoryEligibility {
			sql = "UPDATE provider_category_verification_cases SET superseded_by=$1 WHERE id=$2 AND verification_id=$3 AND superseded_by IS NULL"
		}
		tag, e := tx.Exec(ctx, sql, next.ID, id, input.Proof)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, stale
		}
		if _, e = tx.Exec(ctx, "UPDATE provider_eligibility_reviews SET expires_at=least(expires_at,clock_timestamp()) WHERE legal_case_id=$1 OR category_case_id=$1", id); e != nil {
			return domainkit.Change{}, e
		}
		if previous.Requirement == categoryEligibility {
			if _, e = s.openCategoryVerification(ctx, tx, next); e != nil {
				return domainkit.Change{}, e
			}
		} else {
			if _, e = tx.Exec(ctx, `INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,evidence_media_ids,evidence_types)
 VALUES($1,$2,$3,$4,$5,$6,coalesce($7::text[],ARRAY[]::text[]))`, next.ID, next.WorkspaceID, next.Requirement, next.subjectID, next.openedBy, next.evidence, next.proofTypes); e != nil {
				return domainkit.Change{}, e
			}
		}
		return domainkit.Change{Status: http.StatusCreated, Body: next, Audit: &audit.Event{Action: action, TargetType: "verification_case", TargetID: next.ID, Changes: map[string]any{"previous_case": id, "reason": strings.TrimSpace(input.Reason)}}}, nil
	})
}
