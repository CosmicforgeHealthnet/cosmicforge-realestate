package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const bookedCrew = "SELECT " + workerCols + crewFrom + ` JOIN artisan_service_bookings b ON b.id=ca.booking_id AND b.slot_id=ca.slot_id
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 WHERE b.id=$1 AND g.workspace_id=s.workspace_id AND sh.starts_at<=t.starts_at AND sh.ends_at>=t.ends_at AND v.expires_at>t.ends_at ORDER BY ca.id`

func (s *svc) liveCrew(ctx context.Context, id ids.ID) ([]workerCheck, error) {
	var end time.Time
	var count int
	err := s.rt.Pool.QueryRow(ctx, `SELECT t.ends_at,(SELECT count(*) FROM artisan_crew_assignments ca WHERE ca.booking_id=b.id AND ca.slot_id=t.id AND ca.released_at IS NULL)
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id WHERE b.id=$1`, id).Scan(&end, &count)
	if err == nil && count == 0 {
		return nil, s.crewCover(ctx, id, nil, end)
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.rt.Pool.Query(ctx, bookedCrew, id)
	if err != nil {
		return nil, err
	}
	crew, err := pgx.CollectRows(rows, pgx.RowToStructByPos[workerCheck])
	if err != nil {
		return nil, err
	}
	if len(crew) != count {
		return nil, workerChanged()
	}
	for _, q := range crew {
		if _, err = s.verifyWorker(ctx, q, end); err != nil {
			return nil, err
		}
	}
	return crew, s.crewCover(ctx, id, crew, end)
}
func lockCrew(ctx context.Context, tx pgx.Tx, id ids.ID, expected []workerCheck) error {
	rows, err := tx.Query(ctx, bookedCrew+" FOR SHARE OF g,sh,v,c,r,ca,a", id)
	if err != nil {
		return err
	}
	crew, err := pgx.CollectRows(rows, pgx.RowToStructByPos[workerCheck])
	if err != nil {
		return err
	}
	if !slices.Equal(expected, crew) {
		return workerChanged()
	}
	return nil
}

// The appointment code admits the lead first. Other workers can clock in
// only after that check-in, and never acquire the lead's evidence permissions.
func (s *svc) teamAttendance(arrive bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input struct {
			Version int64 `json:"version"`
		}
		var booking ids.ID
		var checks []workerCheck
		var scopes saleChecks
		action := "depart"
		if arrive {
			action = "arrive"
		}
		pre := func(ctx context.Context) error {
			e := s.rt.Pool.QueryRow(ctx, "SELECT ca.booking_id"+crewFrom+" WHERE ca.id=$1 AND g.account_id=$2 AND NOT ca.lead_worker", id, domainkit.ActorID(ctx)).Scan(&booking)
			if errors.Is(e, pgx.ErrNoRows) {
				return missingBooking()
			}
			if e != nil || !arrive {
				return e
			}
			checks, e = s.liveCrew(ctx, booking)
			if e != nil {
				return e
			}
			v, e := visitProof(ctx, s.rt.Pool, booking, false)
			if e != nil {
				return e
			}
			scopes, e = s.verifyScopes(ctx, saleChecks{[]saleScope{v}, s.rt.Now().AddDate(10, 0, 0)}, Role)
			return e
		}
		s.rt.CommandWithPre(w, r, "crew."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			var version int64
			e := tx.QueryRow(ctx, `SELECT b.version FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 WHERE b.id=$1 AND b.state='CONFIRMED' AND b.visit_state IN ('CHECKED_IN','WORKING','PAUSED') AND (NOT $2 OR (t.starts_at<=clock_timestamp() AND t.ends_at>clock_timestamp())) FOR UPDATE OF b`, booking, arrive).Scan(&version)
			if errors.Is(e, pgx.ErrNoRows) || e == nil && version != input.Version {
				return domainkit.Change{}, visitChanged()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			field, guard := "departed_at", "arrived_at IS NOT NULL AND departed_at IS NULL"
			if arrive {
				if e = requireClearance(ctx, tx, booking, "arrive"); e != nil {
					return domainkit.Change{}, e
				}
				if e = lockCrew(ctx, tx, booking, checks); e != nil {
					return domainkit.Change{}, e
				}
				v, e := visitProof(ctx, tx, booking, true)
				if e != nil {
					return domainkit.Change{}, e
				}
				if v != scopes.scopes[0] || !s.rt.Now().Before(scopes.validUntil) {
					return domainkit.Change{}, workerChanged()
				}
				field, guard = "arrived_at", "arrived_at IS NULL"
			}
			var at time.Time
			e = tx.QueryRow(ctx, "UPDATE artisan_crew_assignments SET "+field+"=clock_timestamp() WHERE id=$1 AND booking_id=$2 AND released_at IS NULL AND "+guard+" RETURNING "+field, id, booking).Scan(&at)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, visitChanged()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			kind := "CHECK_OUT"
			if arrive {
				kind = "CHECK_IN"
			}
			if e = s.matchAttendance(ctx, tx, booking, &id, kind); e != nil {
				return domainkit.Change{}, e
			}
			body := map[string]any{"id": id, "action": action, "at": at}
			if e = s.emit(ctx, tx, "artisan.attendance.recorded.v1", "crew_assignment", id, body); e != nil {
				return domainkit.Change{}, e
			}
			return domainkit.Change{Body: body, Audit: &audit.Event{Action: "crew." + action, TargetType: "crew_assignment", TargetID: id}}, nil
		})
	}
}
