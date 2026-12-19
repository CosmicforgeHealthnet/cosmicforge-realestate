package usecases

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// A signed command cannot substitute a different target, version or outcome
// for the case. Polling and delivery converge on the same local transaction.
func (s *svc) adminDecision(w http.ResponseWriter, r *http.Request) {
	var in domainkit.ProviderDecision
	var task feedbackTask
	var env struct{ Data feedbackDecision }
	pre := func(ctx context.Context) error {
		if in.Feedback.ValidateV7() != nil || in.Case.ValidateV7() != nil || in.Version < 1 || in.Maker == in.Checker || in.Maker.ValidateV7() != nil || in.Checker.ValidateV7() != nil {
			return feedbackChanged()
		}
		if s.admin == nil {
			return apperrors.Unavailable("Admin is unavailable.")
		}
		rows, e := s.rt.Pool.Query(ctx, "SELECT "+feedbackColumns+` FROM provider_feedback f JOIN provider_feedback_cases c ON c.feedback_id=f.id
  LEFT JOIN provider_feedback_cases p ON p.feedback_id=f.parent_id WHERE f.id=$1`, in.Feedback)
		if e != nil {
			return e
		}
		task, e = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[feedbackTask])
		if errors.Is(e, pgx.ErrNoRows) {
			return feedbackMissing()
		}
		if e != nil {
			return e
		}
		ref := "feedback:" + task.ID.String()
		kind := "MODERATION"
		if task.Kind == "REPORT" {
			kind = "HIGH_RISK"
		}
		if task.Kind == "APPEAL" {
			if task.Parent == nil {
				return feedbackChanged()
			}
			ref, kind = "appeal:"+task.Parent.String(), "APPEAL"
		}
		if ref != in.Reference || in.Kind != kind || in.Digest != security.SHA256Hex(task.Facts) || task.Admin != nil && *task.Admin != in.Case {
			return feedbackChanged()
		}
		if e = s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {kind}, "reference": {ref}}}, &env); e != nil {
			return httpx.ToAppError(e)
		}
		d := env.Data
		if d.ID != in.Case || d.State != "DECIDED" || d.Kind != kind || d.Source != string(platform.ArtisanService) || d.Reference != ref || d.Version != in.Version ||
			d.Attributes.Digest != in.Digest || d.Maker == nil || *d.Maker != in.Maker || d.Checker == nil || *d.Checker != in.Checker || d.Outcome != in.Outcome ||
			kind == "APPEAL" && (d.Parent == nil || *d.Parent != *task.Parent) {
			return feedbackChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "admin.enforce", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := s.applyFeedback(ctx, tx, task, env.Data); e != nil {
			return domainkit.Change{}, e
		}
		out := domainkit.ProviderEnforcement{Decision: in, State: "APPLIED"}
		e := tx.QueryRow(ctx, `SELECT g.state,g.version FROM provider_feedback_cases c JOIN provider_category_grants g ON g.category_case_id=$1
   WHERE c.feedback_id=$2 AND c.admin_case=$3 AND c.decision=$4 AND c.proposed_by=$5 AND c.decided_by=$6 FOR SHARE OF g`, task.Category, in.Feedback, in.Case, in.Outcome, in.Maker, in.Checker).Scan(&out.CategoryState, &out.CategoryVersion)
		if errors.Is(e, pgx.ErrNoRows) {
			e = feedbackChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Body: out, Audit: &audit.Event{Action: "admin.enforced", TargetType: "feedback", TargetID: task.ID, Metadata: map[string]any{"case_id": in.Case, "version": in.Version, "category_case_id": task.Category}}}, nil
	})
}
