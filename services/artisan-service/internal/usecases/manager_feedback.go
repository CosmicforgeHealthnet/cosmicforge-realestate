package usecases

import (
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A delegated manager never receives an Owner or Business credential. Both
// the signed manager actor and a fresh source grant must name this command.
func (s *svc) managerFeedback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	cmd, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	caller, err := domainkit.RequireCaller(ctx, platform.PropertyManagerService)
	actor := caller.Delegation
	if err != nil || actor.ActorDomain != platform.DomainPropertyManager || actor.ActorID.ValidateV7() != nil {
		domainkit.Fail(w, r, feedbackMissing())
		return
	}
	var v domainkit.SupplyVisit
	var assignment, approval ids.ID
	in := domainkit.ManagedDispatch{Command: cmd}
	err = s.rt.Pool.QueryRow(ctx, `SELECT p.id,p.command_id,p.digest,b.id,b.version,b.visit_state,coalesce(h.digest,''),p.mandate_source,p.organisation_id,p.assignment_id,p.approval_id
 FROM managed_supply_requests p JOIN artisan_job_requests j ON j.id=p.job_id AND j.buyer_ref=p.id AND j.state='ACCEPTED'
 JOIN artisan_service_bookings b ON b.id=j.booking_id AND b.state='CONFIRMED' AND b.buyer_ref=p.id
 LEFT JOIN artisan_visit_history h ON h.booking_id=b.id AND h.action='submit' AND h.digest=b.report_digest AND b.visit_state IN ('SUBMITTED','COMPLETED','REWORK')
 WHERE p.command_id=$1 AND p.actor_id=$2 AND p.action='SUPPLY_SERVICE' AND NOT p.direct_order`, cmd, actor.ActorID).Scan(&v.Request, &v.Command, &v.SourceDigest, &v.Booking, &v.Version, &v.State, &v.Report, &in.Source, &in.Organisation, &assignment, &approval)
	if errors.Is(err, pgx.ErrNoRows) {
		err = feedbackMissing()
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	grant, err := s.managedGrant(ctx, in)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if grant.Actor != actor.ActorID || grant.Command != cmd || grant.Digest != v.SourceDigest || grant.Approval != approval || grant.Assignment != assignment || grant.Action != domainkit.ManagedService {
		domainkit.Fail(w, r, feedbackMissing())
		return
	}
	s.applyVisitFeedback(w, r, v, string(platform.DomainPropertyManager))
}
