package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// This receipt identifies who can approve the work, without exposing
// counterparties, addresses, financial ceilings or signed source records.
type jobSource struct {
	Request    *ids.ID    `json:"request_id,omitempty"`
	Booking    *ids.ID    `json:"booking_id,omitempty"`
	Service    ids.ID     `json:"service_id"`
	Revision   int64      `json:"service_version"`
	Version    int64      `json:"version"`
	State      string     `json:"state"`
	Source     string     `json:"source"`
	Approval   string     `json:"approval_by"`
	ViaManager bool       `json:"via_property_manager"`
	Deadline   *time.Time `json:"request_deadline,omitempty"`
}

func (s *svc) jobOrigin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	origin, e := s.verifyJobOrigin(r.Context(), id, true)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, origin)
}

func (s *svc) verifyJobOrigin(ctx context.Context, id ids.ID, allowBooking bool) (jobSource, error) {
	actor := domainkit.ActorID(ctx)
	var v jobSource
	var j ids.ID
	var external bool
	var d domainkit.JobDemand
	e := s.rt.Pool.QueryRow(ctx, `SELECT j.id,j.booking_id,j.version,j.state,j.service_id,j.service_version,j.buyer_ref=j.id,j.demand`+providerJobs+`
 AND (j.id=$2 OR ($3 AND j.booking_id=$2))`, actor, id, allowBooking).Scan(&j, &v.Booking, &v.Version, &v.State, &v.Service, &v.Revision, &external, &d)
	if errors.Is(e, pgx.ErrNoRows) && allowBooking {
		// Calendar reservations have no invitation record. Preserve redaction
		// for mixed, property and project bookings even on identifier collisions.
		e = s.rt.Pool.QueryRow(ctx, `SELECT b.id,b.version,b.state,t.service_id,t.service_version,
 CASE WHEN b.contract_id IS NOT NULL THEN 'RECURRING' WHEN EXISTS(SELECT FROM provider_mixed_checkouts mc WHERE mc.booking_id=b.id) THEN 'MIXED' ELSE 'BOOKING' END
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 JOIN artisan_services s ON s.id=t.service_id JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id
 WHERE b.id=$1 AND m.account_id=$2 AND m.membership='OWNER' AND NOT EXISTS(SELECT FROM artisan_job_requests j WHERE j.booking_id=b.id)`, id, actor).Scan(&v.Booking, &v.Version, &v.State, &v.Service, &v.Revision, &v.Source)
		if e == nil {
			v.Approval = "MARKETPLACE_CUSTOMER"
			return v, nil
		}
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return v, missingJob()
	}
	if e != nil {
		return v, e
	}
	v.Request, v.Deadline = &j, &d.Deadline
	if !external {
		v.Source, v.Approval = "MARKETPLACE", "MARKETPLACE_CUSTOMER"
		return v, nil
	}
	if d.Service != v.Service || d.Revision != v.Revision {
		return v, jobChanged()
	}
	var in domainkit.ManagedDispatch
	e = s.rt.Pool.QueryRow(ctx, "SELECT command_id,mandate_source,organisation_id FROM managed_supply_requests WHERE id=$1 AND job_id=$1 AND action='SUPPLY_SERVICE'", j).Scan(&in.Command, &in.Source, &in.Organisation)
	if e == nil {
		grant, e := s.managedGrant(ctx, in)
		if e != nil {
			return v, e
		}
		if grant.Decision != nil && (v.State != "ACCEPTED" || grant.Decision.Action != "ACCEPT_QUOTE") {
			return v, staleManaged()
		}
		source, e := verifiedServiceGrant(ctx, s.rt.Pool, j, d, grant)
		if e != nil {
			return v, e
		}
		v.Source, v.Approval = source, source
		v.ViaManager = grant.Assignment != grant.Command
		return v, nil
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return v, e
	}
	var p projectScope
	e = s.rt.Pool.QueryRow(ctx, `SELECT contract_id,contractor,inspector,digest,item,deadline FROM project_supply_requests
 WHERE id=$1 AND job_id=$1 AND kind='TRADE'`, j).Scan(&p.Contract, &p.Contractor, &p.Inspector, &p.Digest, &p.Item, &p.Deadline)
	if errors.Is(e, pgx.ErrNoRows) {
		return v, missingJob()
	}
	if e != nil {
		return v, e
	}
	schedule, e := s.approvedSchedule(ctx, p.Contract, p.Digest)
	if e != nil {
		return v, e
	}
	if !slices.Contains(schedule.Lines, p.Item) || schedule.Grant.Contractor != p.Contractor || schedule.Grant.Inspector != p.Inspector || p.Item.Specification != d.Description || p.Item.Ceiling != d.Budget || !p.Deadline.Equal(d.Deadline.Truncate(time.Microsecond)) {
		return v, staleProject()
	}
	v.Source, v.Approval = "PROFESSIONAL", "CONTRACTOR"
	return v, nil
}

// Recheck the assignment and approver retained at dispatch, even if a
// previously used service command is returned with its original digest.
func verifiedServiceGrant(ctx context.Context, db querier, id ids.ID, d domainkit.JobDemand, g domainkit.ManagedGrant) (string, error) {
	t := g.Terms
	if g.Action != domainkit.ManagedService || t.Listing != d.Service || t.Revision != d.Revision || t.Amount != d.Budget || t.Currency != "NGN" || t.Scope != d.Description || t.PropertyType != d.Property || t.Region != d.Region || !t.Deadline.Equal(d.Deadline) {
		return "", staleManaged()
	}
	var source string
	e := db.QueryRow(ctx, `SELECT mandate_source FROM managed_supply_requests
 WHERE job_id=$1 AND id=$1 AND command_id=$2 AND assignment_id=$3 AND approval_id=$4
 AND actor_id=$5 AND digest=$6 AND direct_order=($2=$3) AND action='SUPPLY_SERVICE'`, id, g.Command, g.Assignment, g.Approval, g.Actor, g.Digest).Scan(&source)
	return source, managedError(e)
}

// A delegated manager's stale grant cannot be replaced by an old entry
// code. Read the authority before starting a transaction. The originating
// service may have cleared its pending decision after observing acceptance.
func (s *svc) checkManagedEntry(ctx context.Context, booking ids.ID) error {
	var in domainkit.ManagedDispatch
	var job ids.ID
	var d domainkit.JobDemand
	var approved string
	e := s.rt.Pool.QueryRow(ctx, `SELECT p.id,p.command_id,p.mandate_source,p.organisation_id,j.demand,coalesce(b.snapshot->'quote'->>'digest','')
 FROM managed_supply_requests p JOIN artisan_job_requests j ON j.id=p.job_id AND j.buyer_ref=p.id AND j.state='ACCEPTED'
 JOIN artisan_service_bookings b ON b.id=j.booking_id AND b.buyer_ref=p.id AND b.state='CONFIRMED'
 WHERE b.id=$1 AND NOT p.direct_order AND p.action='SUPPLY_SERVICE'`, booking).Scan(&job, &in.Command, &in.Source, &in.Organisation, &d, &approved)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	g, e := s.managedGrant(ctx, in)
	if e != nil {
		return e
	}
	if g.Assignment == g.Command || len(approved) != 64 || g.Decision != nil && (g.Decision.ID.ValidateV7() != nil || g.Decision.Action != "ACCEPT_QUOTE" || g.Decision.Digest != approved) {
		return staleManaged()
	}
	_, e = verifiedServiceGrant(ctx, s.rt.Pool, job, d, g)
	return e
}
