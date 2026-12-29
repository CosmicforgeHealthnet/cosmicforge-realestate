package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

// mayTakeWork says whether account $2 may take new artisan work: it owns a
// company whose artisan role and at least one trade are approved now, or it
// still holds the older self-registered role.
const mayTakeWork = `EXISTS(SELECT FROM domain_accounts d WHERE d.id=$2 AND ('ARTISAN'=ANY(d.roles) OR EXISTS(
 SELECT FROM provider_workspaces w JOIN provider_role_grants g ON g.workspace_id=w.id AND g.role='ARTISAN' AND g.state='ACTIVE'
 JOIN provider_category_grants c ON c.role_id=g.id AND c.state='ACTIVE'
 JOIN provider_eligibility_reviews v ON v.category_case_id=c.category_case_id AND v.state='APPROVED' AND v.expires_at>clock_timestamp()
 WHERE w.created_by=d.id AND w.closed_at IS NULL AND NOT EXISTS(SELECT FROM provider_intake_paused p WHERE p.workspace_id=w.id AND p.role=g.role))))`

// holdsWork keeps the records and the unfinished jobs of account $2 open to it
// after its approval has lapsed.
const holdsWork = `(EXISTS(SELECT FROM work_requests q WHERE q.artisan_account_id=$2) OR EXISTS(SELECT FROM quote_requests q WHERE q.artisan_account_id=$2)
 OR EXISTS(SELECT FROM owner_work_requests q WHERE q.provider_ref=$2) OR EXISTS(SELECT FROM owner_work_quotes q WHERE q.artisan_account_id=$2))`

// requireArtisan admits an approved artisan, and one who already holds work.
func (s *svc) requireArtisan(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ok bool
		err := s.rt.Pool.QueryRow(r.Context(), `SELECT $1::text<>'' AND (`+mayTakeWork+` OR `+holdsWork+`)`, Role, domainkit.ActorID(r.Context())).Scan(&ok)
		if err == nil && !ok {
			err = apperrors.PermissionDenied("The account does not hold the required role.")
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// takesWork refuses new work to an artisan whose approval is not current.
func takesWork(ctx context.Context, q querier) error {
	var ok bool
	err := q.QueryRow(ctx, `SELECT $1::text<>'' AND `+mayTakeWork, Role, domainkit.ActorID(ctx)).Scan(&ok)
	if err == nil && !ok {
		err = apperrors.New(http.StatusForbidden, "ARTISAN_APPROVAL_REQUIRED", "Your artisan approval must be active before you take new work.")
	}
	return err
}
