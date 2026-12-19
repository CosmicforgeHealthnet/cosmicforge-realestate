package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// Managed and project jobs use the request ID for buyer_ref. Even if a
// Marketplace identity collides, its service cannot access these bookings.
const marketplaceBooking = " AND NOT EXISTS(SELECT FROM artisan_job_requests j WHERE j.booking_id=b.id AND j.buyer_ref=j.id) "

// A supplier visit belongs to an accepted job, not to the Marketplace actor
// namespace. Check the trusted source, organisation and immutable booking link.
func (s *svc) managedVisit(ctx context.Context, id ids.ID) (domainkit.SupplyVisit, string, error) {
	var v domainkit.SupplyVisit
	caller, e := domainkit.RequireCaller(ctx, platform.IndividualOwnerService, platform.BusinessOperationsService)
	source, _ := platform.DomainForService(caller.Service)
	d := caller.Delegation
	if e != nil || !d.HasActor() || d.ActorDomain != source || d.ActorID.ValidateV7() != nil {
		return v, "", missingBooking()
	}
	kind := "OWNER"
	var org *ids.ID
	if caller.Service == platform.BusinessOperationsService {
		if d.OrganizationID.ValidateV7() != nil {
			return v, "", missingBooking()
		}
		kind, org = "BUSINESS", &d.OrganizationID
	}
	e = s.rt.Pool.QueryRow(ctx, `SELECT p.command_id,p.id,p.digest,b.id,b.version,b.visit_state,t.starts_at,t.ends_at,`+delayProjection+`,
 coalesce(h.digest,''),coalesce(h.detail,''),
 (SELECT count(*) FROM artisan_visit_evidence e WHERE e.booking_id=b.id AND e.version=(SELECT max(a.version) FROM artisan_visit_history a WHERE a.booking_id=b.id AND a.action='start' AND a.version<h.version)),
 (SELECT count(*) FROM artisan_visit_evidence e WHERE e.booking_id=b.id AND e.version=h.version)
 FROM managed_supply_requests p JOIN artisan_job_requests j ON j.id=p.job_id AND j.buyer_ref=p.id AND j.state='ACCEPTED'
 JOIN artisan_service_bookings b ON b.id=j.booking_id AND b.buyer_ref=p.id AND b.state='CONFIRMED'
 JOIN artisan_service_slots t ON t.id=b.slot_id
 LEFT JOIN artisan_visit_history h ON h.booking_id=b.id AND h.action='submit' AND h.digest=b.report_digest AND b.visit_state IN ('SUBMITTED','COMPLETED','REWORK')
 WHERE b.id=$1 AND p.action='SUPPLY_SERVICE' AND p.mandate_source=$2 AND p.organisation_id IS NOT DISTINCT FROM $3::uuid`, id, kind, org).Scan(&v.Command, &v.Request, &v.SourceDigest, &v.Booking, &v.Version, &v.State, &v.Starts, &v.Ends, &v.Delay, &v.Report, &v.Detail, &v.Before, &v.After)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingBooking()
	}
	return v, string(source), e
}

func (s *svc) managedVisitStatus(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	v, _, e := s.managedVisit(r.Context(), id)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, v)
}

func (s *svc) managedVisitPhoto(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var p domainkit.SupplyVisitPhoto
	if e = httpx.DecodeJSON(w, r, &p, 2048); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	v, source, e := s.managedVisit(ctx, id)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if !p.Valid() || v.Report != p.Digest {
		domainkit.Fail(w, r, missingBooking())
		return
	}
	var media ids.ID
	e = s.rt.Pool.QueryRow(ctx, `SELECT e.media_id FROM artisan_service_bookings b
 JOIN artisan_visit_history h ON h.booking_id=b.id AND h.action='submit' AND h.digest=b.report_digest
 JOIN artisan_visit_evidence e ON e.booking_id=b.id AND e.version=CASE WHEN $3::text='AFTER' THEN h.version ELSE
 (SELECT max(a.version) FROM artisan_visit_history a WHERE a.booking_id=b.id AND a.action='start' AND a.version<h.version) END
 JOIN vendor_product_uploads u ON u.booking_id=b.id AND u.media_id=e.media_id AND u.purpose='SERVICE_'||$3
 WHERE b.id=$1 AND b.report_digest=$2 AND b.version=$4 AND b.state='CONFIRMED'
 ORDER BY e.media_id LIMIT 1 OFFSET $5`, id, p.Digest, p.Phase, v.Version, p.Index).Scan(&media)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingBooking()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	receipt := ids.New()
	caller, _ := platform.ServiceForDomain(platform.Domain(source))
	link, e := s.visitLink(ctx, media, "MANAGED "+id.String()+" "+receipt.String())
	if e == nil {
		e = s.recordVisitRead(ctx, visitRead{scope: "MANAGED", caller: caller, booking: id, media: media, actor: domainkit.ActorID(ctx), grant: v.Command, version: v.Version, index: p.Index, report: p.Digest}, receipt, link)
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"photo": p, "booking_id": id, "link": link})
}
