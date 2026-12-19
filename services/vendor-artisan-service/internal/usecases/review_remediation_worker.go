package usecases

import (
	"context"
	"errors"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type pendingRemediation struct {
	Plan domainkit.CorrectivePlan
	Case *ids.ID
}

func (s *svc) sweepRemediations(ctx context.Context) error {
	if s.admin == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM provider_remediation_cases WHERE next_attempt<=now() ORDER BY next_attempt,id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE provider_remediation_cases c SET next_attempt=now()+interval '1 minute' FROM due, provider_remediations p
 WHERE c.id=due.id AND c.id=p.id RETURNING p.facts,c.admin_case`)
	if err != nil {
		return err
	}
	batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[pendingRemediation])
	if err != nil {
		return err
	}
	var problems error
	for _, item := range batch {
		problems = errors.Join(problems, s.verifyRemediation(ctx, item))
	}
	return problems
}

func (s *svc) verifyRemediation(ctx context.Context, item pendingRemediation) error {
	p := item.Plan
	if !p.Valid() {
		return feedbackChanged()
	}
	const kind = "PROVIDER_REMEDIATION"
	ref := "remediation:" + p.ID.String()
	digest := p.Digest()
	if item.Case == nil {
		body := map[string]any{"kind": kind, "title": "Corrective action for restricted listing", "source_reference": ref, "attributes": map[string]any{"digest": digest, "facts": p}}
		if err := s.admin.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/cases", IdempotencyKey: ref, Body: body}, nil); err != nil {
			return httpx.ToAppError(err)
		}
	}
	var out struct{ Data feedbackDecision }
	if err := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {kind}, "reference": {ref}}}, &out); err != nil {
		return httpx.ToAppError(err)
	}
	d := out.Data
	if d.ID.ValidateV7() != nil || d.Version < 1 || d.Kind != kind || d.Source != string(platform.ArtisanService) || d.Reference != ref || d.Attributes.Digest != digest || item.Case != nil && d.ID != *item.Case {
		return feedbackChanged()
	}
	if d.State != "DECIDED" {
		_, err := s.rt.Pool.Exec(ctx, `UPDATE provider_remediation_cases SET admin_case=$2 WHERE id=$1 AND admin_case IS NULL AND state='PENDING'`, p.ID, d.ID)
		return err
	}
	if d.Maker == nil || d.Checker == nil || d.Maker.ValidateV7() != nil || d.Checker.ValidateV7() != nil || *d.Maker == *d.Checker || d.Outcome != "VERIFIED" && d.Outcome != "REJECTED" {
		return feedbackChanged()
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var category ids.ID
		var openAppeal, restricted bool
		err := tx.QueryRow(ctx, `SELECT f.category_case_id,f.effective_decision='RESTRICT',
 EXISTS(SELECT FROM provider_feedback_cases a WHERE a.feedback_id=f.appeal_id AND a.decision IS NULL)
 FROM provider_remediation_cases r JOIN provider_feedback_status f ON f.id=r.report_id
 JOIN provider_feedback_cases c ON f.id=c.feedback_id
 WHERE r.id=$1 AND r.state='PENDING' AND f.id=$2 AND f.admin_case=$3 AND (r.admin_case IS NULL OR r.admin_case=$4)
 FOR UPDATE OF r,c`, p.ID, p.Report, p.SourceCase, d.ID).Scan(&category, &restricted, &openAppeal)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		state := d.Outcome
		if state == "VERIFIED" {
			if openAppeal {
				return nil
			}
			old, draft, e := correctionDraft(ctx, tx, p)
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
			if !restricted || e != nil || p.Previous != old || p.Current != draft {
				state = "SUPERSEDED"
			}
		}
		_, err = tx.Exec(ctx, `UPDATE provider_remediation_cases SET state=$2,admin_case=$3,admin_version=$4,maker=$5,checker=$6,
 decided_at=now(),next_attempt=NULL WHERE id=$1`, p.ID, state, d.ID, d.Version, d.Maker, d.Checker)
		if err != nil {
			return err
		}
		if state == "VERIFIED" {
			if err = s.feedbackRestriction(ctx, tx, feedbackTask{Category: category}); err != nil {
				return err
			}
		}
		return s.remediationEvent(ctx, tx, p, state)
	})
}

// An overturned report ends any pending correction in the same transaction.
// Otherwise a case awaiting intake can keep closure blocked after the source
// finding ceases to authorize a review.
func (s *svc) endSupersededPlan(ctx context.Context, tx pgx.Tx, appeal ids.ID) error {
	var plan domainkit.CorrectivePlan
	e := tx.QueryRow(ctx, `UPDATE provider_remediation_cases c SET state='SUPERSEDED',decided_at=now(),next_attempt=NULL
 FROM provider_feedback_status f,provider_remediations p
 WHERE f.appeal_id=$1 AND f.kind='REPORT' AND f.effective_decision='CLEARED' AND c.report_id=f.id
 AND p.id=c.id AND c.state='PENDING' RETURNING p.facts`, appeal).Scan(&plan)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	return s.remediationEvent(ctx, tx, plan, "SUPERSEDED")
}
