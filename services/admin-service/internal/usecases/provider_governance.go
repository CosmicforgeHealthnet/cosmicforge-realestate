package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func queueProviderDecision(ctx context.Context, tx pgx.Tx, c Case) error {
	if c.SourceService != string(platform.ArtisanService) {
		return nil
	}
	target := c.SourceReference
	if c.Kind == "APPEAL" {
		target, _ = c.Attributes["appellant_reference"].(string)
	}
	if !strings.HasPrefix(target, "feedback:") {
		return nil
	}
	id, err := ids.ParseV7(strings.TrimPrefix(target, "feedback:"))
	digest, _ := c.Attributes["digest"].(string)
	if err != nil || len(digest) != 64 || c.ProposedBy == nil || c.DecidedBy == nil || *c.ProposedBy == *c.DecidedBy || c.Outcome == nil {
		return apperrors.InvalidRequest("Provider enforcement requires an evidence-bound case with two distinct reviewers.")
	}
	d := domainkit.ProviderDecision{Case: c.ID, Feedback: id, Kind: c.Kind, Version: c.Version, Reference: c.SourceReference, Digest: digest, Outcome: *c.Outcome, Maker: *c.ProposedBy, Checker: *c.DecidedBy}
	_, err = tx.Exec(ctx, "INSERT INTO admin_provider_enforcement(case_id,payload) VALUES($1,$2)", c.ID, d)
	return err
}

func (s *svc) deliverProviderDecisions(ctx context.Context) error {
	upstream := s.deps.Subjects[platform.ArtisanService]
	if upstream == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT case_id FROM admin_provider_enforcement WHERE next_attempt<=now() ORDER BY next_attempt,case_id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE admin_provider_enforcement d SET attempts=d.attempts+1,next_attempt=now()+least(d.attempts+1,60)*interval '1 minute'
 FROM due WHERE d.case_id=due.case_id RETURNING d.payload`)
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, pgx.RowTo[domainkit.ProviderDecision])
	if e != nil {
		return e
	}
	var problems error
	for _, d := range batch {
		var result struct{ Data domainkit.ProviderEnforcement }
		err := upstream.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/admin/decisions", IdempotencyKey: "provider-enforce:" + d.Case.String(), Body: d}, &result)
		if err == nil {
			receipt := result.Data
			if receipt.Decision != d || receipt.State != "APPLIED" || receipt.CategoryVersion < 1 || receipt.CategoryState == "" {
				err = apperrors.Unavailable("Provider enforcement confirmation does not match the decision.")
			} else {
				_, err = s.rt.Pool.Exec(ctx, "UPDATE admin_provider_enforcement SET confirmed_at=now(),receipt=$2,next_attempt=NULL WHERE case_id=$1 AND receipt IS NULL", d.Case, receipt)
			}
		}
		problems = errors.Join(problems, err)
	}
	return problems
}

// Queues expose triage metadata only. Evidence and reasoning are available
// on the access-controlled review case, never through an account directory.
func (s *svc) providerQueue(group string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var before *ids.ID
		if raw := q.Get("before"); raw != "" {
			id, e := ids.ParseV7(raw)
			if e != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid page cursor."))
				return
			}
			before = &id
		}
		rows, e := s.rt.Pool.Query(r.Context(), `WITH cases AS(
 SELECT c.*,coalesce(c.attributes#>>'{facts,provenance,severity}',CASE WHEN c.source_reference LIKE 'vendor-recall:%' THEN 'URGENT' ELSE 'STANDARD' END) AS severity,
 coalesce(c.attributes->>'role',c.attributes#>>'{facts,role}',CASE WHEN c.source_reference LIKE 'vendor-%' THEN 'VENDOR' WHEN c.source_reference LIKE 'artisan-service:%' THEN 'ARTISAN' END) AS role,
 CASE WHEN c.kind='APPEAL' THEN 'appeals' WHEN c.source_reference LIKE 'vendor-recall:%' THEN 'recalls'
 WHEN c.source_reference LIKE 'vendor-product:%' OR c.source_reference LIKE 'artisan-service:%' THEN 'listings'
 WHEN c.kind='PROVIDER_ELIGIBILITY' THEN 'roles' WHEN c.kind='PRIVACY_REQUEST' THEN 'privacy' WHEN c.subject_service='artisan-service' THEN 'accounts' ELSE 'complaints' END AS queue,
 coalesce(nullif(c.attributes#>>'{facts,signal}',''),c.attributes#>>'{facts,kind}',c.attributes->>'action',c.kind) AS reason
 FROM review_cases c WHERE c.source_service='artisan-service' OR c.subject_service='artisan-service'
 ), timed AS (SELECT *,created_at+CASE severity WHEN 'URGENT' THEN interval '4 hours' ELSE interval '3 days' END AS due_at FROM cases)
 SELECT jsonb_build_object('id',c.id,'version',c.version,'queue',c.queue,'kind',c.kind,'state',c.state,'role',c.role,'reason',c.reason,'source_kind',c.attributes#>>'{facts,source_kind}',
 'severity',c.severity,'created_at',c.created_at,'due_at',c.due_at,'overdue',c.state NOT IN ('DECIDED','WITHDRAWN') AND now()>c.due_at,
 'assignee_id',c.assignee_id,'outcome',c.outcome,'attempts',d.attempts,'confirmed_at',d.confirmed_at,'enforcement',d.receipt->>'state',
 'category_state',d.receipt->>'category_state','category_version',d.receipt->'category_version')
 FROM timed c LEFT JOIN admin_provider_enforcement d ON d.case_id=c.id WHERE c.queue=$1 AND ($2::uuid IS NULL OR c.id<$2)
 AND ($3='' OR c.state=$3) AND ($4='' OR c.role=$4) AND ($5='' OR c.reason=$5) AND ($6='' OR c.attributes#>>'{facts,source_kind}'=$6)
 ORDER BY c.id DESC LIMIT 50`, group, before, q.Get("state"), q.Get("role"), q.Get("reason"), q.Get("source_kind"))
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		list, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, map[string]any{"items": list})
	}
}

func (s *svc) providerOversight(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r, "id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	c, e := s.loadCase(r.Context(), s.rt.Pool, id, false)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if c.Kind != "PROVIDER_ELIGIBILITY" || c.SourceService != string(platform.ArtisanService) {
		domainkit.Fail(w, r, apperrors.NotFound("CASE_NOT_FOUND", "No matching eligibility case."))
		return
	}
	upstream := s.deps.Subjects[platform.ArtisanService]
	if upstream == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Provider oversight unavailable."))
		return
	}
	var env struct{ Data map[string]any }
	if e = upstream.Do(r.Context(), httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/admin/roles/" + id.String() + "/oversight", Query: url.Values{"before": {r.URL.Query().Get("before")}}}, &env); e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	if env.Data["case_id"] != id.String() || env.Data["category_case_id"] != strings.TrimPrefix(c.SourceReference, "provider-category:") {
		domainkit.Fail(w, r, apperrors.Unavailable("Provider case mismatch."))
		return
	}
	for _, k := range []string{"role", "workspace_id", "category_key", "legal_verification_id", "category_verification_id"} {
		value, ok := c.Attributes[k].(string)
		if !ok || value == "" || env.Data[k] != value {
			domainkit.Fail(w, r, apperrors.Unavailable("Provider verification scope mismatch."))
			return
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, env.Data)
}
