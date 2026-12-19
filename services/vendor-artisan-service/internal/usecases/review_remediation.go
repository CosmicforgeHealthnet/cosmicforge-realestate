package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type remediationScope struct {
	Case      ids.ID
	Role      string
	Listing   ids.ID
	Original  int64
	Category  ids.ID
	Decision  string
	Appealing bool
}

const remediationReport = ` SELECT f.admin_case,f.role,f.listing_id,coalesce((f.provenance->>'service_version')::bigint,
 (f.provenance->>'product_version')::bigint,0) original_version,f.category_case_id,f.effective_decision,
 EXISTS(SELECT FROM provider_feedback_cases a WHERE a.feedback_id=f.appeal_id AND a.decision IS NULL)
 FROM provider_feedback_status f JOIN provider_workspace_memberships m ON f.workspace_id=m.workspace_id
 JOIN provider_feedback_cases c ON c.feedback_id=f.id JOIN provider_workspaces w ON w.id=f.workspace_id AND w.closed_at IS NULL
 WHERE f.id=$1 AND f.kind='REPORT' AND m.account_id=$2 AND m.membership='OWNER'
 AND (f.effective_decision='RESTRICT' OR EXISTS(SELECT FROM provider_remediations p WHERE p.report_id=f.id))`

func (s *svc) remediation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	report, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	actor := domainkit.ActorID(r.Context())
	if r.Method == http.MethodGet {
		rows, err := s.rt.Pool.Query(r.Context(), `WITH subject AS (`+remediationReport+`)
 SELECT jsonb_build_object('report_id',$1::uuid,'role',s.role,'listing_id',s.listing_id,'source_case_id',s.admin_case,
 'decision',s.effective_decision,'original_version',s.original_version,'actions',coalesce((
 SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object('id',p.id,'version',p.listing_version,'state',c.state,'admin_case_id',c.admin_case,
 'created_at',p.created_at,'decided_at',c.decided_at)) ORDER BY p.id DESC)
 FROM provider_remediations p JOIN provider_remediation_cases c USING(id) WHERE p.report_id=$1),'[]'::jsonb)) FROM subject s`, report, actor)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out, err := pgx.CollectExactlyOneRow(rows, pgx.RowTo[map[string]any])
		if errors.Is(err, pgx.ErrNoRows) {
			err = feedbackMissing()
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		domainkit.Data(w, http.StatusOK, out)
		return
	}
	var in struct {
		Version    int64  `json:"listing_version"`
		Source     ids.ID `json:"source_case_id"`
		Cause      string `json:"cause"`
		Correction string `json:"correction"`
		Prevention string `json:"prevention"`
	}
	s.rt.Command(w, r, "feedback.remediation."+report.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		rows, err := tx.Query(ctx, remediationReport+" FOR UPDATE OF c FOR SHARE OF m,w", report, actor)
		if err != nil {
			return domainkit.Change{}, err
		}
		scope, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[remediationScope])
		if errors.Is(err, pgx.ErrNoRows) {
			err = feedbackMissing()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if scope.Decision != "RESTRICT" || scope.Appealing || scope.Case != in.Source || scope.Original < 1 || in.Version <= scope.Original {
			return domainkit.Change{}, feedbackChanged()
		}
		plan := domainkit.CorrectivePlan{ID: ids.New(), Report: report, SourceCase: scope.Case, Role: scope.Role, Listing: scope.Listing, Original: scope.Original, Revised: in.Version, Cause: strings.TrimSpace(in.Cause), Correction: strings.TrimSpace(in.Correction), Prevention: strings.TrimSpace(in.Prevention)}
		plan.Previous, plan.Current, err = correctionDraft(ctx, tx, plan)
		if errors.Is(err, pgx.ErrNoRows) {
			err = feedbackChanged()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if !plan.Valid() {
			return domainkit.Change{}, apperrors.InvalidRequest("Describe the cause, correction and preventive controls and provide a changed draft.")
		}
		tag, err := tx.Exec(ctx, `WITH opened AS (INSERT INTO provider_remediations(id,report_id,facts,source_case_id,proposed_by,listing_version,listing_digest)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING RETURNING id,report_id)
 INSERT INTO provider_remediation_cases(id,report_id,state) SELECT id,report_id,'PENDING' FROM opened ON CONFLICT DO NOTHING`,
			plan.ID, report, plan, in.Source, actor, plan.Revised, plan.Current)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, feedbackChanged()
		}
		if err = s.remediationEvent(ctx, tx, plan, "PENDING"); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: 202, Body: map[string]any{"id": plan.ID, "state": "PENDING"}, Audit: &audit.Event{Action: "feedback.remediation", TargetType: "remediation", TargetID: plan.ID}}, nil
	})
}

func correctionDraft(ctx context.Context, tx pgx.Tx, p domainkit.CorrectivePlan) (string, string, error) {
	q := `SELECT original.payload::text,draft.payload::text FROM vendor_products l
 JOIN vendor_product_versions original ON original.product_id=l.id AND original.version=$2
 JOIN vendor_product_versions draft ON draft.product_id=l.id AND draft.version=l.version
 WHERE l.id=$1 AND l.state='DRAFT' AND l.version=$3 FOR SHARE OF l`
	if p.Role == "ARTISAN" {
		q = `SELECT original.payload::text,draft.payload::text FROM artisan_services l
 JOIN artisan_service_versions original ON original.service_id=l.id AND original.version=$2
 JOIN artisan_service_versions draft ON draft.service_id=l.id AND draft.version=l.version
 WHERE l.id=$1 AND l.state='DRAFT' AND l.version=$3 FOR SHARE OF l`
	}
	var original, draft string
	err := tx.QueryRow(ctx, q, p.Listing, p.Original, p.Revised).Scan(&original, &draft)
	return security.SHA256Hex([]byte(original)), security.SHA256Hex([]byte(draft)), err
}

func (s *svc) remediationEvent(ctx context.Context, tx pgx.Tx, p domainkit.CorrectivePlan, state string) error {
	return s.emit(ctx, tx, "artisan.remediation.changed.v1", "remediation", p.ID, map[string]any{"id": p.ID, "role": p.Role, "state": state})
}
