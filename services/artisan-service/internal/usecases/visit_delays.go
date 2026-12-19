package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A stale estimate must not follow a replacement lead, altered schedule,
// new booking version, check-in or arrival report.
const delayProjection = `(SELECT jsonb_build_object('version',d.booking_version,'revision',d.revision,'reason',d.reason,
 'estimated_arrival',d.estimated_arrival,'reported_at',d.reported_at)
 FROM artisan_visit_delays d WHERE d.booking_id=b.id AND d.slot_id=t.id AND d.booking_version=b.version
 AND b.state='CONFIRMED' AND b.visit_state='SCHEDULED' AND t.closed_at IS NULL AND t.ends_at>clock_timestamp()
 AND d.reported_by=` + currentLead + ` AND NOT EXISTS(SELECT FROM artisan_arrival_reports ar WHERE ar.booking_id=b.id AND ar.slot_id=t.id AND ar.worker_id=d.reported_by)
 ORDER BY d.revision DESC LIMIT 1)`

func (s *svc) reportDelay(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Version  int64     `json:"version"`
		Expected int64     `json:"expected_revision"`
		Reason   string    `json:"reason"`
		ETA      time.Time `json:"estimated_arrival"`
	}
	var grant fieldProof
	pre := func(ctx context.Context) error {
		if input.Version < 1 || input.Expected < 0 || input.ETA.IsZero() || !slices.Contains([]string{"TRAFFIC", "PREVIOUS_JOB", "WEATHER", "TRANSPORT"}, input.Reason) {
			return apperrors.InvalidRequest("Choose a supported reason, expected revision and arrival estimate.")
		}
		grant, err = s.fieldProof(ctx, id)
		return err
	}
	s.rt.CommandWithPre(w, r, "visit.delay", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		access, e := grant.lock(ctx, tx, id)
		if e != nil {
			return domainkit.Change{}, e
		}
		if !access.Lead {
			return domainkit.Change{}, missingBooking()
		}
		if access.Version != input.Version || access.State != "SCHEDULED" {
			return domainkit.Change{}, visitChanged()
		}
		actor, ref := domainkit.ActorID(ctx), ids.New()
		var out domainkit.VisitDelay
		e = tx.QueryRow(ctx, `INSERT INTO artisan_visit_delays(id,booking_id,slot_id,booking_version,revision,reported_by,assignment_id,reason,estimated_arrival)
 SELECT $1,$2,t.id,$4,$5::bigint+1,$6,$7,$8,$9 FROM artisan_service_slots t
 WHERE t.id=$3 AND t.closed_at IS NULL AND $9::timestamptz>greatest(clock_timestamp(),t.starts_at) AND $9<t.ends_at
 AND NOT EXISTS(SELECT FROM artisan_arrival_reports ar WHERE ar.booking_id=$2 AND ar.slot_id=t.id AND ar.worker_id=$6)
 AND $5=coalesce((SELECT max(d.revision) FROM artisan_visit_delays d WHERE d.booking_id=$2 AND d.slot_id=t.id AND d.booking_version=$4),0)
 ON CONFLICT DO NOTHING RETURNING booking_version,revision,reason,estimated_arrival,reported_at`,
			ref, id, access.Slot, input.Version, input.Expected, actor, access.Assignment, input.Reason, input.ETA).Scan(&out.Version, &out.Revision, &out.Reason, &out.ETA, &out.Reported)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, visitChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		ev, e := s.rt.Event(ctx, "artisan.field.changed.v1", "field_record", ref, map[string]any{"id": ref, "action": "DELAYED"})
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = s.rt.Outbox.Add(ctx, tx, ev); e != nil {
			return domainkit.Change{}, e
		}
		if access.Owner != actor {
			_, e = tx.Exec(ctx, `INSERT INTO provider_activity_notices(event_id,recipient_id,workspace_id,template_key,category,expires_at)
   VALUES($1,$2,$3,'artisan.provider_job','TRANSACTIONAL',$4) ON CONFLICT DO NOTHING`, ev.EventID, access.Owner, access.Workspace, access.End)
		}
		return domainkit.Change{Body: out, Audit: &audit.Event{Action: "visit.delay", TargetType: "service_booking", TargetID: id}}, e
	})
}
