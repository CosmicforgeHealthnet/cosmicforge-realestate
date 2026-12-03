package usecases

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Property Manager governance. property-manager-service raises the cases
// (complaints about a manager, fee disputes, payout requests, ratings to
// moderate); admin-service decides them under maker-checker with TOTP
// step-up; the decision takes effect in the owning service before it is
// committed here:
//
//   - MANAGER_COMPLAINT (manager_complaint:<id>): PM upholds (optionally
//     restricting the manager's public profile) or dismisses; an APPEAL of
//     it is decided in PM (overturning lifts the restriction).
//   - MODERATION of a rating (manager_rating:<id>): REMOVE hides it in PM.
//   - FEE_DISPUTE (fee_obligation:<id>): WAIVE cancels an uncollected fee,
//     RELEASE_HOLD makes it payable (or re-readable) again, REFUND keeps it
//     held while payment-service executes the refund (Admin moves no money).
//   - PAYOUT_APPROVAL (fee_payout:<id>): APPROVED records the withdrawal
//     approval at payment-service (step-up reference, both approvers) and
//     then tells PM, which asks payment-service to pay; DECLINED rejects.

var pmKinds = []string{"MANAGER_COMPLAINT", "FEE_DISPUTE", "PAYOUT_APPROVAL", "PRIVACY_REQUEST"}

func (s *svc) pm() (*httpx.Client, error) {
	c := s.deps.Subjects[platform.PropertyManagerService]
	if c == nil {
		return nil, apperrors.Unavailable("property-manager-service is not configured.")
	}
	return c, nil
}

func pmRef(ref, prefix string) (string, bool) {
	id, ok := strings.CutPrefix(ref, prefix+":")
	if !ok {
		return "", false
	}
	if _, err := ids.ParseV7(id); err != nil {
		return "", false
	}
	return id, true
}

func (s *svc) pmPost(ctx context.Context, path, key string, body any) error {
	c, err := s.pm()
	if err != nil {
		return err
	}
	if err := c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1" + path, IdempotencyKey: key, Body: body}, nil); err != nil {
		return httpx.ToAppError(err)
	}
	return nil
}

// enforcePM applies a Property Manager case decision in the owning services.
// handled reports whether the case is a Property Manager case.
func (s *svc) enforcePM(ctx context.Context, c Case, outcome, rationale string, step int64, decider ids.ID) (bool, error) {
	if c.SourceService != string(platform.PropertyManagerService) {
		return false, nil
	}
	key := "admin-case:" + c.ID.String()
	switch c.Kind {
	case "MANAGER_COMPLAINT":
		id, ok := pmRef(c.SourceReference, "manager_complaint")
		if !ok {
			return true, apperrors.Conflict("CASE_SOURCE_INVALID", "The complaint reference is invalid.")
		}
		decision := map[string]string{"UPHELD": "UPHELD", "UPHELD_RESTRICT": "UPHELD", "DISMISSED": "DISMISSED"}[outcome]
		return true, s.pmPost(ctx, "/admin/manager-complaints/"+id+"/decision", key, map[string]any{"decision": decision, "restrict": outcome == "UPHELD_RESTRICT", "note": rationale})
	case "APPEAL":
		if c.ParentCaseID == nil {
			return false, nil
		}
		parent, err := s.loadCase(ctx, s.rt.Pool, *c.ParentCaseID, false)
		if err != nil {
			return true, err
		}
		if parent.Kind != "MANAGER_COMPLAINT" {
			return false, nil
		}
		id, ok := pmRef(parent.SourceReference, "manager_complaint")
		if !ok {
			return true, apperrors.Conflict("CASE_SOURCE_INVALID", "The complaint reference is invalid.")
		}
		return true, s.pmPost(ctx, "/admin/manager-complaints/"+id+"/appeal-decision", key, map[string]any{"decision": outcome, "note": rationale})
	case "PRIVACY_REQUEST":
		id, ok := pmRef(c.SourceReference, "privacy_request")
		if !ok {
			return true, apperrors.Conflict("CASE_SOURCE_INVALID", "The privacy request reference is invalid.")
		}
		return true, s.pmPost(ctx, "/admin/privacy-requests/"+id+"/decision", key, map[string]any{"decision": outcome, "note": rationale})
	case "MODERATION":
		id, ok := pmRef(c.SourceReference, "manager_rating")
		if !ok {
			return false, nil
		}
		if outcome != "REMOVE" {
			return true, nil
		}
		return true, s.pmPost(ctx, "/admin/manager-ratings/"+id+"/hide", key, map[string]any{"note": rationale})
	case "FEE_DISPUTE":
		id, ok := pmRef(c.SourceReference, "fee_obligation")
		if !ok {
			return true, apperrors.Conflict("CASE_SOURCE_INVALID", "The fee reference is invalid.")
		}
		action := map[string]string{"WAIVE": "WAIVE", "RELEASE_HOLD": "RELEASE_HOLD", "REFUND": "HOLD"}[outcome]
		err := s.pmPost(ctx, "/fee-obligations/"+id+"/remedy", key, map[string]any{"action": action, "reason_code": "ADMIN_" + outcome, "case_ref": "admin-case:" + c.ID.String()})
		if apperrors.CodeOf(err) == "REMEDY_NOT_APPLICABLE" && outcome == "REFUND" {
			return true, nil // already held
		}
		return true, err
	case "PAYOUT_APPROVAL":
		id, ok := pmRef(c.SourceReference, "fee_payout")
		if !ok {
			return true, apperrors.Conflict("CASE_SOURCE_INVALID", "The payout reference is invalid.")
		}
		if outcome == "DECLINED" {
			return true, s.pmPost(ctx, "/fee-payouts/"+id+"/decision", key, map[string]any{"decision": "REJECT", "reason_code": "ADMIN_DECLINED"})
		}
		if s.deps.Payment == nil {
			return true, apperrors.Unavailable("payment-service is not configured.")
		}
		attr := func(k string) string { v, _ := c.Attributes[k].(string); return v }
		if attr("line_id") == "" || attr("wallet_id") == "" || attr("payout_account_id") == "" || c.AmountMinor == nil || c.ProposedBy == nil {
			return true, apperrors.Conflict("CASE_SOURCE_INVALID", "The payout case lacks its payment references.")
		}
		// The approval id is the case id: a retried decision records the same approval.
		approval := map[string]any{"approval_id": c.ID, "line_id": attr("line_id"), "wallet_id": attr("wallet_id"), "payout_account_id": attr("payout_account_id"),
			"amount_minor": *c.AmountMinor, "step_up_ref": fmt.Sprintf("admin-totp:%s:%d", decider, step), "risk_ref": "admin-case:" + c.ID.String(),
			"approvers": []string{c.ProposedBy.String(), decider.String()}, "expires_at": c.CreatedAt.UTC().Add(30 * 24 * time.Hour).Truncate(time.Second)}
		if err := s.deps.Payment.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/withdrawal-approvals", IdempotencyKey: key, Body: approval}, nil); err != nil {
			return true, httpx.ToAppError(err)
		}
		return true, s.pmPost(ctx, "/fee-payouts/"+id+"/decision", key, map[string]any{"decision": "APPROVE", "approval_id": c.ID, "reason_code": "ADMIN_APPROVED"})
	}
	return false, nil
}
