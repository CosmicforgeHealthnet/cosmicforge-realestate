package usecases

import (
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A report identifies only the last submitted visit. Resolve before photos
// from that visit's latest start, never a prior rejected submission.
func (s *svc) projectPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in domainkit.ProjectPhotoScope
	if e := httpx.DecodeJSON(w, r, &in, 2048); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	p := in.Photo
	caller, e := domainkit.RequireCaller(ctx, platform.ProfessionalServicesService, platform.IndividualOwnerService, platform.BusinessOperationsService, platform.PropertyOperationsService)
	source := domainkit.ProjectSourceOf(caller.Service)
	inspect := caller.Service == platform.ProfessionalServicesService
	if e != nil || !p.Valid() || inspect != (in.Grant == nil) || inspect && in.Accepted {
		domainkit.Fail(w, r, missingProject())
		return
	}
	var contract, grant, inspector, media ids.ID
	var digest string
	var version int64
	e = s.rt.Pool.QueryRow(ctx, `SELECT p.contract_id,p.grant_id,p.inspector,p.digest,e.media_id,e.version
 FROM project_supply_requests p JOIN artisan_job_requests j ON j.id=p.job_id
 JOIN artisan_service_bookings b ON b.id=j.booking_id AND b.buyer_ref=p.id
 JOIN artisan_visit_history h ON h.booking_id=b.id AND h.action='submit' AND h.digest=b.report_digest
 JOIN artisan_visit_evidence e ON e.booking_id=b.id AND e.version=CASE WHEN $4::text='AFTER' THEN h.version ELSE
 (SELECT max(a.version) FROM artisan_visit_history a WHERE a.booking_id=b.id AND a.action='start' AND a.version<h.version) END
 JOIN vendor_product_uploads u ON u.booking_id=b.id AND u.media_id=e.media_id AND u.purpose='SERVICE_'||$4
 WHERE p.id=$1 AND p.kind='TRADE' AND b.id=$2 AND b.state='CONFIRMED' AND b.report_digest=$3
 AND (($5 AND p.inspector=$6 AND b.visit_state IN ('SUBMITTED','COMPLETED'))
 OR (NOT $5 AND p.source_domain=$7 AND p.grant_id=$8 AND b.visit_state='COMPLETED'))
 ORDER BY e.media_id LIMIT 1 OFFSET $9`, p.Request, p.Booking, p.Digest, p.Phase, inspect, contractorActor(ctx), source, in.Grant, p.Index).Scan(&contract, &grant, &inspector, &digest, &media, &version)
	if e != nil {
		domainkit.Fail(w, r, projectError(e))
		return
	}
	// The row above binds the photograph to this grant of this source. Until
	// the source accepted the works, their contract must also still stand.
	var until time.Time
	if !in.Accepted {
		plan, e := s.approvedSchedule(ctx, contract, digest)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if plan.Grant.ID != grant || plan.Grant.Inspector != inspector || (!inspect && plan.Grant.Source != source) {
			domainkit.Fail(w, r, staleProject())
			return
		}
		until = plan.Grant.Expires
	}
	scope := "PROJECT_SOURCE"
	if inspect {
		scope = "INSPECTOR"
	}
	receipt := ids.New()
	link, e := s.visitLink(ctx, media, scope+" "+p.Booking.String()+" "+receipt.String())
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if !in.Accepted && link.Expires.After(until) {
		domainkit.Fail(w, r, staleProject())
		return
	}
	if e = s.recordVisitRead(ctx, visitRead{scope: scope, caller: caller.Service, booking: p.Booking, media: media, actor: contractorActor(ctx), grant: grant, version: version, index: p.Index, report: p.Digest}, receipt, link); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"photo": p, "link": link})
}
