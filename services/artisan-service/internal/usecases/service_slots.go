package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"
	_ "time/tzdata"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func slotChanged() error {
	return apperrors.Conflict("SLOT_UNAVAILABLE", "Check the current service, time and availability.")
}
func missingBooking() error { return apperrors.NotFound("BOOKING_NOT_FOUND", "Booking not found.") }

const availableSlots = ` FROM artisan_service_slots t JOIN artisan_services s ON s.id=t.service_id AND s.version=t.service_version
 JOIN artisan_service_reviews rev ON rev.service_id=s.id AND rev.version=s.version
 JOIN provider_eligibility_reviews e ON e.category_case_id=rev.category_case_id AND e.expires_at>t.ends_at AND e.state='APPROVED'
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id AND m.account_id=t.worker_id AND m.membership='OWNER'
 JOIN domain_accounts a ON a.id=t.worker_id AND a.status='ACTIVE'
 WHERE t.closed_at IS NULL AND s.state='PUBLISHED' AND t.starts_at>clock_timestamp() `

func (s *svc) addServiceSlot(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Roster  [][]ids.ID            `json:"shift_roster,omitempty"`
		Repeat  *domainkit.RepeatRule `json:"repeat,omitempty"`
		Version int64                 `json:"version"`
		Start   time.Time             `json:"starts_at"`
		Region  string                `json:"region"`
		Zone    string                `json:"time_zone"`
	}
	s.rt.Command(w, r, "service.slot", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		if _, e := time.LoadLocation(input.Zone); e != nil || input.Zone == "" || input.Zone == "Local" || len(input.Zone) > 64 {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose an IANA time zone.")
		}
		var worker ids.ID
		// One calendar per worker across all workspaces. Re-read overlaps after the lock.
		if e := tx.QueryRow(ctx, "SELECT id FROM domain_accounts WHERE id=$1 AND status='ACTIVE' FOR UPDATE", actor).Scan(&worker); e != nil {
			return domainkit.Change{}, e
		}
		o, e := scanOffering(tx.QueryRow(ctx, ownOffering+" AND s.id=$2 FOR SHARE OF s,m", actor, id))
		if e != nil {
			return domainkit.Change{}, e
		}
		if o.State != "PUBLISHED" || o.Version != input.Version || !slices.Contains(o.Areas, input.Region) {
			return domainkit.Change{}, slotChanged()
		}
		var service domainkit.PublicService
		rows, e := tx.Query(ctx, publicOfferings+" AND s.id=$1 AND (NOT $2::boolean OR p.policy->'listing_modes' ? 'RECURRING') FOR SHARE OF s,g,cg,r,l,c,w,a,draft", id, input.Repeat != nil)
		if e != nil {
			return domainkit.Change{}, e
		}
		service, e = pgx.CollectExactlyOneRow(rows, scanPublicService)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, slotChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if !fixedVisit(service, input.Repeat != nil) {
			return domainkit.Change{}, slotChanged()
		}
		start := input.Start.UTC().Truncate(time.Microsecond)
		slot := domainkit.ServiceSlot{ID: ids.New(), Region: input.Region, Zone: input.Zone, Start: start, End: start.Add(time.Duration(service.Duration) * time.Minute)}
		dates := []time.Time{start}
		if input.Repeat != nil {
			if string(o.Attributes["recurring_available"]) != "true" {
				return domainkit.Change{}, slotChanged()
			}
			slot.Schedule, e = repeatSchedule(*input.Repeat, start, input.Zone, service.Rate)
			if e != nil {
				return domainkit.Change{}, e
			}
			dates = slot.Schedule.Dates
		}
		if service.Crew > 1 {
			if len(input.Roster) != len(dates) {
				return domainkit.Change{}, workerChanged()
			}
			if e = requireStaffStepUp(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
		} else if len(input.Roster) > 0 {
			return domainkit.Change{}, workerChanged()
		}
		for index, date := range dates {
			current := slot
			var group, sequence any
			if slot.Schedule != nil {
				group, sequence = slot.ID, index+1
			}
			if index > 0 {
				current.ID = ids.New()
				current.Start = date
				current.End = date.Add(slot.End.Sub(slot.Start))
			}
			tag, e := tx.Exec(ctx, `INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at,series_id,occurrence,schedule)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11 FROM artisan_service_reviews v JOIN provider_eligibility_reviews er ON er.category_case_id=v.category_case_id
 WHERE v.service_id=$2 AND v.version=$3 AND er.expires_at>$8 AND $7::timestamptz>clock_timestamp()
 AND NOT EXISTS(SELECT FROM artisan_worker_shifts sh JOIN artisan_worker_checks wc ON wc.id=sh.qualification_id JOIN provider_staff ps ON ps.id=wc.membership_id
 WHERE ps.account_id=$4 AND ps.state='ACTIVE' AND sh.withdrawn_at IS NULL AND sh.starts_at<$8 AND sh.ends_at>$7)
 AND NOT EXISTS(SELECT FROM artisan_worker_leave WHERE worker_id=$4 AND cancelled_at IS NULL AND starts_at<$8 AND ends_at>$7)
 AND NOT EXISTS(SELECT FROM artisan_service_slots WHERE worker_id=$4 AND closed_at IS NULL AND starts_at<$8 AND ends_at>$7)`,
				current.ID, id, o.Version, actor, slot.Region, slot.Zone, current.Start, current.End, group, sequence, slot.Schedule)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, slotChanged()
			}
			if e = s.slotEvent(ctx, tx, current.ID, id, "LISTED"); e != nil {
				return domainkit.Change{}, e
			}
			if service.Crew > 1 {
				if e = recordSlotRoster(ctx, tx, current, service, o.Workspace, input.Roster[index]); e != nil {
					return domainkit.Change{}, e
				}
			}
		}
		return domainkit.Change{Body: slot, Status: 201, Audit: &audit.Event{Action: "service.slot_added", TargetType: "service_slot", TargetID: slot.ID}}, nil
	})
}

func (s *svc) closeServiceSlot(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	s.rt.Command(w, r, "service.close_slot", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var actor, group, service ids.ID
		e := tx.QueryRow(ctx, "SELECT worker_id,coalesce(series_id,id),service_id FROM artisan_service_slots WHERE id=$1 AND worker_id=$2 AND closed_at IS NULL", id, domainkit.ActorID(ctx)).Scan(&actor, &group, &service)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, slotChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		rows, e := tx.Query(ctx, "SELECT id FROM artisan_service_slots WHERE (id=$1 OR series_id=$1) AND closed_at IS NULL AND worker_id=$2 ORDER BY starts_at FOR UPDATE", group, actor)
		if e != nil {
			return domainkit.Change{}, e
		}
		slots, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
		if e != nil {
			return domainkit.Change{}, e
		}
		if len(slots) == 0 {
			return domainkit.Change{}, slotChanged()
		}
		for _, key := range slots {
			tag, e := tx.Exec(ctx, `UPDATE artisan_service_slots SET closed_at=now() WHERE id=$1 AND NOT EXISTS(SELECT FROM artisan_service_bookings WHERE slot_id=$1 AND (state='CONFIRMED' OR (state='HELD' AND expires_at>clock_timestamp())))`, key)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, slotChanged()
			}
			if e = s.slotEvent(ctx, tx, key, service, "CLOSED"); e != nil {
				return domainkit.Change{}, e
			}
		}
		return domainkit.Change{Body: map[string]any{"id": id, "closed": true}, Audit: &audit.Event{Action: "service.slot_closed", TargetType: "service_slot", TargetID: id}}, nil
	})
}

func (s *svc) serviceAvailability(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	rows, e := s.rt.Pool.Query(r.Context(), `SELECT t.schedule,t.id,t.starts_at,t.ends_at,t.region,t.zone`+availableSlots+
		`AND (t.series_id IS NULL OR t.occurrence=1) AND t.service_id=$1 AND EXISTS(SELECT 1 FROM (`+publicOfferings+` AND s.id=$1) live)
 AND NOT EXISTS (SELECT FROM artisan_service_bookings b WHERE b.slot_id=t.id AND (b.state='CONFIRMED' OR (b.state='HELD' AND b.expires_at>clock_timestamp())))
 ORDER BY t.starts_at,t.id LIMIT 100`, id)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	slots, e := pgx.CollectRows(rows, pgx.RowToStructByPos[domainkit.ServiceSlot])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, 200, map[string]any{"items": slots})
}

func (s *svc) workerCalendar(w http.ResponseWriter, r *http.Request) {
	workspace, e := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if e != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	ctx := r.Context()
	rows, e := s.rt.Pool.Query(ctx, `SELECT t.schedule,t.id,t.starts_at,t.ends_at,t.region,t.zone,t.service_id,t.service_version,coalesce(b.state,'OPEN')
 FROM artisan_service_slots t JOIN artisan_services s ON s.id=t.service_id JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id
 LEFT JOIN artisan_service_bookings b ON b.slot_id=t.id AND (b.state='CONFIRMED' OR (b.state='HELD' AND b.expires_at>clock_timestamp()))
 WHERE t.worker_id=$1 AND m.account_id=t.worker_id AND m.membership='OWNER' AND s.workspace_id=$2 AND t.closed_at IS NULL AND t.ends_at>now() ORDER BY t.starts_at LIMIT 100`, domainkit.ActorID(ctx), workspace)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	type entry struct {
		domainkit.ServiceSlot
		Service  ids.ID `json:"service_id"`
		Revision int64  `json:"service_version"`
		State    string `json:"state"`
	}
	list, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (entry, error) {
		var item entry
		e := row.Scan(&item.Schedule, &item.ID, &item.Start, &item.End, &item.Region, &item.Zone, &item.Service, &item.Revision, &item.State)
		return item, e
	})
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, 200, map[string]any{"items": list})
}
