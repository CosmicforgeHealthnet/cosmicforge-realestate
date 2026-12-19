package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

const feedbackColumns = `f.id,f.category_case_id,f.kind,f.role,f.detail,jsonb_build_object('id',f.id,'parent',f.parent_id,'role',f.role,'listing',f.listing_id,'category_case',f.category_case_id,
 'kind',f.kind,'source_kind',f.source_kind,'source_id',f.source_id,'dimensions',f.dimensions,'signal',f.signal,'evidence',f.evidence,'provenance',f.provenance,'detail',f.detail),c.admin_case,p.admin_case`

type feedbackTask struct {
	ID, Category       ids.ID
	Kind, Role, Detail string
	Facts              json.RawMessage
	Admin, Parent      *ids.ID
}
type feedbackDecision struct {
	Version    int64   `json:"version"`
	ID         ids.ID  `json:"id"`
	Source     string  `json:"source_service"`
	Reference  string  `json:"source_reference"`
	Kind       string  `json:"kind"`
	State      string  `json:"state"`
	Maker      *ids.ID `json:"proposed_by"`
	Checker    *ids.ID `json:"decided_by"`
	Parent     *ids.ID `json:"parent_case_id"`
	Outcome    string  `json:"outcome"`
	Attributes struct {
		Digest string `json:"digest"`
	} `json:"attributes"`
}

// Persist work before any remote write. Stable source references let a
// sweeper resume even if the response to case creation was lost.
func (s *svc) sweepFeedback(ctx context.Context) error {
	if s.admin == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT feedback_id FROM provider_feedback_cases WHERE decision IS NULL AND next_attempt<=now() ORDER BY next_attempt,feedback_id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE provider_feedback_cases c SET next_attempt=now()+interval '1 minute' FROM due,provider_feedback f LEFT JOIN provider_feedback_cases p ON p.feedback_id=f.parent_id
 WHERE c.feedback_id=due.feedback_id AND f.id=c.feedback_id
 RETURNING `+feedbackColumns)
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, pgx.RowToStructByPos[feedbackTask])
	if e != nil {
		return e
	}
	var failures error
	for _, task := range batch {
		failures = errors.Join(failures, s.readFeedbackCase(ctx, task))
	}
	return failures
}

func (s *svc) readFeedbackCase(ctx context.Context, t feedbackTask) error {
	kind := "MODERATION"
	if t.Kind == "REPORT" {
		kind = "HIGH_RISK"
	}
	ref := "feedback:" + t.ID.String()
	digest := security.SHA256Hex(t.Facts)
	path := "/internal/v1/cases"
	body := map[string]any{"kind": kind, "source_reference": ref, "title": "Provider " + t.Kind, "summary": t.Detail, "attributes": map[string]any{"digest": digest, "facts": t.Facts}}
	if t.Kind == "APPEAL" {
		if t.Parent == nil {
			return feedbackChanged()
		}
		kind = "APPEAL"
		ref = "appeal:" + t.Parent.String()
		path += "/" + t.Parent.String() + "/appeals"
		body = map[string]any{"appellant_reference": "feedback:" + t.ID.String(), "grounds": t.Detail, "digest": digest}
	}
	if t.Admin == nil {
		if e := s.admin.Do(ctx, httpx.Request{Method: "POST", Path: path, Body: body, IdempotencyKey: ref}, nil); e != nil {
			return httpx.ToAppError(e)
		}
	}
	var response struct{ Data feedbackDecision }
	if e := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {kind}, "reference": {ref}}}, &response); e != nil {
		return httpx.ToAppError(e)
	}
	d := response.Data
	if d.ID.ValidateV7() != nil || d.Source != string(platform.ArtisanService) || d.Kind != kind || d.Reference != ref || t.Admin != nil && d.ID != *t.Admin || d.Attributes.Digest != digest || kind == "APPEAL" && (d.Parent == nil || *d.Parent != *t.Parent) {
		return feedbackChanged()
	}
	if d.State != "DECIDED" {
		_, e := s.rt.Pool.Exec(ctx, "UPDATE provider_feedback_cases SET admin_case=$2 WHERE feedback_id=$1 AND admin_case IS NULL", t.ID, d.ID)
		return e
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error { return s.applyFeedback(ctx, tx, t, d) })
}
func (s *svc) applyFeedback(ctx context.Context, tx pgx.Tx, t feedbackTask, d feedbackDecision) error {
	kind := d.Kind
	if d.Maker == nil || d.Checker == nil || *d.Maker == *d.Checker || d.Maker.ValidateV7() != nil || d.Checker.ValidateV7() != nil ||
		kind == "MODERATION" && d.Outcome != "KEEP" && d.Outcome != "REMOVE" || kind == "HIGH_RISK" && d.Outcome != "RESTRICT" && d.Outcome != "CLEARED" || kind == "APPEAL" && d.Outcome != "UPHELD" && d.Outcome != "OVERTURNED" {
		return apperrors.PermissionDenied("Feedback decisions require distinct authorized reviewers and a matching outcome.")
	}
	tag, e := tx.Exec(ctx, `UPDATE provider_feedback_cases SET admin_case=$2,decision=$3,proposed_by=$4,decided_by=$5,decided_at=clock_timestamp()
 WHERE feedback_id=$1 AND decision IS NULL AND (admin_case IS NULL OR admin_case=$2)`, t.ID, d.ID, d.Outcome, d.Maker, d.Checker)
	if e != nil || tag.RowsAffected() == 0 {
		return e
	}
	if t.Kind == "APPEAL" && d.Outcome == "OVERTURNED" {
		if e = s.endSupersededPlan(ctx, tx, t.ID); e != nil {
			return e
		}
	}
	if t.Kind == "REPORT" || t.Kind == "APPEAL" {
		if e = s.feedbackRestriction(ctx, tx, t); e != nil {
			return e
		}
	}
	return s.emit(ctx, tx, "artisan.review.moderated.v1", "feedback", t.ID, map[string]any{"id": t.ID, "kind": t.Kind, "role": t.Role})
}

// A report cannot suspend a category. Only a signed, independently checked
// Admin restriction can. Lifting the final restriction never overrides a
// later grant decision or revives an expired credential.
func (s *svc) feedbackRestriction(ctx context.Context, tx pgx.Tx, t feedbackTask) error {
	var state string
	var version int64
	e := tx.QueryRow(ctx, `SELECT state,version FROM provider_category_grants WHERE category_case_id=$1 FOR UPDATE`, t.Category).Scan(&state, &version)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	var restricted bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_feedback_status f WHERE category_case_id=$1 AND kind='REPORT' AND effective_decision='RESTRICT'
 AND NOT EXISTS(SELECT FROM provider_remediation_cases r WHERE r.report_id=f.id AND r.state='VERIFIED'))`, t.Category).Scan(&restricted); e != nil {
		return e
	}
	if restricted {
		if state != "ACTIVE" {
			return nil
		}
		state = "SUSPENDED"
		_, e = tx.Exec(ctx, "INSERT INTO provider_feedback_restrictions(category_case_id,grant_version) VALUES($1,$2)", t.Category, version+1)
	} else {
		var expected int64
		e = tx.QueryRow(ctx, "DELETE FROM provider_feedback_restrictions WHERE category_case_id=$1 RETURNING grant_version", t.Category).Scan(&expected)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if state != "SUSPENDED" || version != expected {
			return nil
		}
		e = tx.QueryRow(ctx, `SELECT CASE WHEN state='APPROVED' AND expires_at>now() THEN 'ACTIVE' ELSE 'EXPIRED' END FROM provider_eligibility_reviews WHERE category_case_id=$1`, t.Category).Scan(&state)
	}
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "UPDATE provider_category_grants SET state=$2,version=version+1 WHERE category_case_id=$1", t.Category, state); e != nil {
		return e
	}
	return s.emit(ctx, tx, "artisan.restriction.changed.v1", "category_case", t.Category, map[string]any{"id": t.Category, "version": version + 1, "state": state})
}
