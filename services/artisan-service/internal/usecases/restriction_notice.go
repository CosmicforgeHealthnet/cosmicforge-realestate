package usecases

import (
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func (s *svc) restrictionRecipients(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	caller, err := domainkit.RequireCaller(r.Context(), platform.MarketplaceService)
	if err != nil || caller.Delegation.HasActor() {
		domainkit.Fail(w, r, feedbackMissing())
		return
	}
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in domainkit.RestrictionLookup
	if err = httpx.DecodeJSON(w, r, &in, 1024); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if in.After != nil && (in.After.ValidateV7() != nil || in.Target != nil) || in.Target != nil && in.Target.ValidateV7() != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a single recipient or the previous page cursor."))
		return
	}
	var result domainkit.RestrictionRecipients
	err = s.rt.Pool.QueryRow(r.Context(), `WITH active AS (`+activeMarketplaceObligations+`)
 SELECT n.event_id,n.category_case_id,n.grant_version,n.expires_at,
 ARRAY(SELECT DISTINCT a.buyer_ref FROM active a WHERE a.category_case_id=n.category_case_id
 AND ($2::uuid IS NULL OR a.buyer_ref>$2) AND ($3::uuid IS NULL OR a.buyer_ref=$3)
 ORDER BY a.buyer_ref LIMIT 50)
 FROM provider_restriction_notices n JOIN provider_feedback_restrictions f USING(category_case_id,grant_version)
 JOIN provider_category_grants g ON g.category_case_id=n.category_case_id AND g.version=n.grant_version
 WHERE n.event_id=$1 AND n.expires_at>now() AND g.state='SUSPENDED'`, id, in.After, in.Target).Scan(&result.Event, &result.Category, &result.Version, &result.Until, &result.Buyers)
	if errors.Is(err, pgx.ErrNoRows) {
		err = feedbackMissing()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, 200, result)
}
