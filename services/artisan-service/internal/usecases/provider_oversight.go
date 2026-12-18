package usecases

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Resolve only credentials in the scope of the Admin eligibility case.
// Reviewers use Verification for the actual decision on each referenced file.
func (s *svc) providerOversight(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var before *ids.ID
	if raw := r.URL.Query().Get("before"); raw != "" {
		cursor, e := ids.ParseV7(raw)
		if e != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid page cursor."))
			return
		}
		before = &cursor
	}
	var scope json.RawMessage
	e = s.rt.Pool.QueryRow(r.Context(), `SELECT jsonb_build_object(
 'case_id',v.admin_case_id,'version',v.admin_version,'category_case_id',c.id,'role',c.provider_role,'category_key',c.category_key,'workspace_id',w.id,'legal_type',w.legal_type,
 'legal_verification_id',v.legal_verification_id,'category_verification_id',v.category_verification_id,'review_state',v.state,'expires_at',v.expires_at,
 'role_state',g.state,'category_state',cg.state,'category_version',cg.version,
 'cover',coalesce((SELECT jsonb_agg(z.record) FROM (SELECT jsonb_build_object('kind',p.kind,'verification_id',p.verification_id,'checked_at',h.checked_at,
 'status',CASE WHEN p.ends_at<=now() OR h.valid_until<=now() THEN 'EXPIRED' WHEN h.status='VERIFIED' AND p.starts_at>now() THEN 'FUTURE' ELSE h.status END,'valid_until',h.valid_until) record
 FROM provider_cover_versions p JOIN provider_cover_checks h ON h.policy_id=p.id WHERE p.category_case_id=c.id AND p.membership_id IS NULL ORDER BY p.id DESC LIMIT 50)z),'[]'::jsonb),
 'workers',coalesce((SELECT jsonb_agg(z.record ORDER BY z.id DESC) FROM (
 SELECT q.id,jsonb_build_object('id',q.id,'membership_id',m.id,'membership_state',m.state,'identity_verification_id',q.identity_case,'credential_verification_id',q.trade_case,
 'employee_cover',(SELECT jsonb_build_object('verification_id',p.verification_id,'status',CASE WHEN p.ends_at<=now() OR h.valid_until<=now() THEN 'EXPIRED' WHEN h.status='VERIFIED' AND p.starts_at>now() THEN 'FUTURE' ELSE h.status END,'valid_until',h.valid_until,'checked_at',h.checked_at)
 FROM provider_cover_versions p JOIN provider_cover_checks h ON h.policy_id=p.id WHERE p.category_case_id=c.id AND p.membership_id=m.id ORDER BY p.id DESC LIMIT 1)) record
 FROM artisan_worker_checks q JOIN provider_staff m ON m.id=q.membership_id WHERE c.provider_role='ARTISAN' AND m.workspace_id=c.workspace_id AND q.category_key=c.category_key
 AND ($2::uuid IS NULL OR q.id<$2) ORDER BY q.id DESC LIMIT 50)z),'[]'::jsonb))
 FROM provider_eligibility_reviews v JOIN provider_category_verification_cases c ON c.id=v.category_case_id AND c.verification_id=v.category_verification_id
 JOIN provider_workspaces w ON w.id=c.workspace_id LEFT JOIN provider_category_grants cg ON cg.category_case_id=c.id
 LEFT JOIN provider_role_grants g ON g.id=cg.role_id WHERE v.admin_case_id=$1`, id, before).Scan(&scope)
	if errors.Is(e, pgx.ErrNoRows) {
		e = feedbackMissing()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, scope)
}
