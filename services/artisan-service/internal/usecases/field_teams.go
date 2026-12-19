package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const shiftFrom = workerFrom + ` JOIN artisan_worker_shifts sh ON sh.qualification_id=q.id AND sh.withdrawn_at IS NULL AND sh.eligible_until>=sh.ends_at `
const crewFrom = shiftFrom + ` JOIN artisan_crew_assignments ca ON ca.shift_id=sh.id AND ca.released_at IS NULL `

// A slot keeps the company's supervising owner reserved. Field authority can
// move to a crew lead, but can never convert a staff grant into an owner grant.
const currentLead = `coalesce((SELECT g.account_id ` + crewFrom + ` WHERE ca.booking_id=b.id AND ca.slot_id=t.id AND ca.lead_worker AND sh.ends_at>clock_timestamp()),
 CASE WHEN coalesce((b.snapshot->'service'->>'crew_size')::int,0)<=1 AND NOT EXISTS(SELECT FROM artisan_crew_assignments acl WHERE acl.booking_id=b.id AND acl.slot_id=t.id AND acl.released_at IS NULL) THEN t.worker_id END)`

func (s *svc) teamCalendar(owner bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		ctx := r.Context()
		actor := domainkit.ActorID(ctx)
		where := "g.id=$1 AND g.account_id=$2"
		if owner {
			if err = businessOwner(ctx, s.rt.Pool, id, actor); err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			where = "g.workspace_id=$1 AND g.invited_by=$2"
		}
		rows, err := s.rt.Pool.Query(ctx, `SELECT jsonb_build_object('id',sh.id,'membership_id',g.id,'worker_name',q.worker_name,
 'starts_at',sh.starts_at,'ends_at',sh.ends_at,'region',sh.region,'category_key',q.category_key,
 'assignments',coalesce((SELECT jsonb_agg(jsonb_build_object('id',ca.id,'booking_id',b.id,'lead',ca.lead_worker,
 'version',b.version,'state',b.visit_state,'starts_at',t.starts_at,'ends_at',t.ends_at,'arrived_at',ca.arrived_at,'departed_at',ca.departed_at) ORDER BY t.starts_at)
 FROM artisan_crew_assignments ca JOIN artisan_service_bookings b ON b.id=ca.booking_id AND b.state='CONFIRMED' AND b.slot_id=ca.slot_id
 JOIN artisan_service_slots t ON t.id=b.slot_id WHERE ca.shift_id=sh.id AND ca.released_at IS NULL),'[]'::jsonb))`+shiftFrom+
			" WHERE "+where+" AND sh.ends_at>now() ORDER BY sh.starts_at,sh.id LIMIT 500", id, actor)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		list, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, map[string]any{"items": list})
	}
}

func (s *svc) withdrawShift(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.rt.Command(w, r, "worker.shift_withdraw", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var ref ids.ID
		err := tx.QueryRow(ctx, "SELECT sh.id"+shiftFrom+" WHERE sh.id=$1 AND g.account_id=$2 FOR UPDATE OF sh", id, domainkit.ActorID(ctx)).Scan(&ref)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingStaff()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE artisan_worker_shifts SET withdrawn_at=clock_timestamp() WHERE id=$1 AND ends_at>clock_timestamp()
 AND NOT EXISTS(SELECT FROM artisan_crew_assignments ca JOIN artisan_service_bookings b ON b.id=ca.booking_id AND b.slot_id=ca.slot_id
 WHERE ca.shift_id=$1 AND ca.released_at IS NULL AND (b.state='CONFIRMED' OR b.state='HELD' AND b.expires_at>clock_timestamp()) AND b.visit_state<>'COMPLETED')`, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, workerChanged()
		}
		return domainkit.Change{Body: map[string]any{"id": id, "withdrawn": true}, Audit: &audit.Event{Action: "worker.shift_withdrawn", TargetType: "worker_shift", TargetID: id}}, nil
	})
}

type crewJob struct {
	Slot, Workspace  ids.ID
	Region, Category string
	Start, End       time.Time
	Version          int64
	Required         int
}

func crewBooking(ctx context.Context, db querier, id ids.ID, lock bool) (crewJob, error) {
	sql := `SELECT t.id,s.workspace_id,t.region,c.category_key,t.starts_at,t.ends_at,b.version,coalesce((b.snapshot->'service'->>'crew_size')::int,0)
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id AND t.closed_at IS NULL
 JOIN artisan_services s ON s.id=t.service_id JOIN provider_workspaces w ON w.id=s.workspace_id AND w.legal_type='BUSINESS'
 JOIN artisan_service_reviews v ON v.service_id=t.service_id AND v.version=t.service_version
 JOIN provider_category_verification_cases c ON c.id=v.category_case_id
 WHERE b.id=$1 AND w.created_by=$2 AND b.state='CONFIRMED' AND b.visit_state='SCHEDULED' AND t.ends_at>clock_timestamp()`
	if lock {
		sql += " FOR UPDATE OF b FOR SHARE OF t,w"
	}
	var j crewJob
	err := db.QueryRow(ctx, sql, id, domainkit.ActorID(ctx)).Scan(&j.Slot, &j.Workspace, &j.Region, &j.Category, &j.Start, &j.End, &j.Version, &j.Required)
	if errors.Is(err, pgx.ErrNoRows) {
		return j, missingBooking()
	}
	return j, err
}

func crewCandidates(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, shifts []ids.ID, j crewJob, lock bool) ([]workerCheck, error) {
	sql := "SELECT " + workerCols + shiftFrom + ` WHERE sh.id=ANY($1::uuid[]) AND g.workspace_id=$2 AND sh.region=$3 AND q.category_key=$4
 AND sh.starts_at<=$5 AND sh.ends_at>=$6 AND v.expires_at>$6 ORDER BY a.id`
	if lock {
		sql += " FOR UPDATE OF sh FOR SHARE OF g,c,r,v,a"
	}
	rows, err := db.Query(ctx, sql, shifts, j.Workspace, j.Region, j.Category, j.Start, j.End)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[workerCheck])
	if err != nil {
		return nil, err
	}
	if len(list) != len(shifts) {
		return nil, workerChanged()
	}
	return list, nil
}

func (s *svc) setCrew(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Version  int64    `json:"version"`
		Shifts   []ids.ID `json:"shift_ids"`
		Reason   string   `json:"reason"`
		Replaces *ids.ID  `json:"replaces_assignment_id,omitempty"`
	}
	var job crewJob
	var workers []workerCheck
	var checks saleChecks
	pre := func(ctx context.Context) error {
		if strings.HasSuffix(r.URL.Path, "/replace-worker") != (input.Replaces != nil) {
			return apperrors.InvalidRequest("Identify the replaced assignment on the replacement route.")
		}
		if input.Shifts == nil || len(input.Shifts) > 20 || !jobText(input.Reason) {
			return apperrors.InvalidRequest("Specify up to 20 shifts, lead first, and a reason.")
		}
		var e error
		job, e = crewBooking(ctx, s.rt.Pool, id, false)
		if e != nil {
			return e
		}
		if job.Version != input.Version || job.Required > 1 && len(input.Shifts) != job.Required {
			return visitChanged()
		}
		if e = requireStaffStepUp(ctx, s.rt.Pool); e != nil {
			return e
		}
		if len(input.Shifts) == 0 {
			return nil
		}
		v, e := visitProof(ctx, s.rt.Pool, id, false)
		if e != nil {
			return e
		}
		checks, e = s.verifyScopes(ctx, saleChecks{[]saleScope{v}, s.rt.Now().AddDate(10, 0, 0)}, Role)
		if e != nil {
			return e
		}
		if !checks.validUntil.After(job.End) {
			return workerChanged()
		}
		workers, e = crewCandidates(ctx, s.rt.Pool, input.Shifts, job, false)
		if e != nil {
			return e
		}
		if e = s.crewCover(ctx, id, workers, job.End); e != nil {
			return e
		}
		for _, q := range workers {
			if _, e = s.verifyWorker(ctx, q, job.End); e != nil {
				return e
			}
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "crew.assign", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		current, e := crewBooking(ctx, tx, id, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		if current != job {
			return domainkit.Change{}, visitChanged()
		}
		if len(input.Shifts) > 0 {
			v, e := visitProof(ctx, tx, id, true)
			if e != nil {
				return domainkit.Change{}, e
			}
			if v != checks.scopes[0] {
				return domainkit.Change{}, workerChanged()
			}
			locked, e := crewCandidates(ctx, tx, input.Shifts, job, true)
			if e != nil {
				return domainkit.Change{}, e
			}
			for i, q := range locked {
				if q != workers[i] {
					return domainkit.Change{}, workerChanged()
				}
			}
		}
		if len(input.Shifts) == 0 {
			if err := checkOperatorAvailability(ctx, tx, id, nil, nil); err != nil {
				return domainkit.Change{}, err
			}
		}
		if input.Replaces != nil {
			if err := checkReplacement(ctx, tx, id, job.Slot, *input.Replaces, input.Shifts); err != nil {
				return domainkit.Change{}, err
			}
		}
		if err := releaseCrew(ctx, tx, id, input.Reason); err != nil {
			return domainkit.Change{}, err
		}
		if err := insertCrew(ctx, tx, id, domainkit.ActorID(ctx), job, input.Shifts); err != nil {
			return domainkit.Change{}, err
		}
		body, e := s.crewChanged(ctx, tx, id, len(input.Shifts), input.Replaces != nil)
		return domainkit.Change{Body: body, Audit: &audit.Event{Action: "crew.assigned", TargetType: "service_booking", TargetID: id}}, e
	})
}

func releaseCrew(ctx context.Context, tx pgx.Tx, id ids.ID, reason string) error {
	_, err := tx.Exec(ctx, `UPDATE artisan_crew_assignments SET released_at=clock_timestamp(),release_reason=$2,
 departed_at=CASE WHEN arrived_at IS NOT NULL THEN coalesce(departed_at,clock_timestamp()) END
 WHERE booking_id=$1 AND released_at IS NULL`, id, reason)
	if err != nil {
		return err
	}
	// A prior owner's device grant must not become usable again when a
	// later assignment ends and the company takes back responsibility.
	if _, err = tx.Exec(ctx, "UPDATE artisan_field_grants SET revoked_at=clock_timestamp() WHERE booking_id=$1 AND revoked_at IS NULL", id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "UPDATE artisan_visit_codes SET revoked_at=clock_timestamp() WHERE booking_id=$1 AND used_at IS NULL AND revoked_at IS NULL", id)
	return err
}
func (s *svc) crewChanged(ctx context.Context, tx pgx.Tx, id ids.ID, n int, replaced bool) (map[string]any, error) {
	var v int64
	err := tx.QueryRow(ctx, "UPDATE artisan_service_bookings SET version=version+1 WHERE id=$1 RETURNING version", id).Scan(&v)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		if err := syncOccurrenceCrew(ctx, tx, id, "DUE"); err != nil {
			return nil, err
		}
	}
	action := "ASSIGNED"
	if n == 0 {
		action = "RELEASED"
	} else if replaced {
		action = "REPLACED"
	}
	body := map[string]any{"id": id, "version": v, "crew_size": n, "action": action}
	return body, s.emit(ctx, tx, "artisan.crew.changed.v1", "service_booking", id, body)
}

// Revoke the whole visit grant on departure. The company retains responsibility
// for the original appointment, and the buyer must authorize any new check-in.
func (s *svc) handoverWorker(ctx context.Context, tx pgx.Tx, member ids.ID) error {
	rows, err := tx.Query(ctx, `SELECT b.id FROM artisan_service_bookings b WHERE b.state='CONFIRMED' AND b.visit_state<>'COMPLETED' AND EXISTS(
 SELECT FROM artisan_crew_assignments ca JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id JOIN artisan_worker_checks q ON q.id=sh.qualification_id
 WHERE ca.booking_id=b.id AND ca.slot_id=b.slot_id AND ca.released_at IS NULL AND q.membership_id=$1)
 ORDER BY b.id FOR UPDATE OF b`, member)
	if err != nil {
		return err
	}
	jobs, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return err
	}
	for _, id := range jobs {
		if err = releaseCrew(ctx, tx, id, "STAFF_REVOKED"); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE artisan_service_bookings SET visit_state='SCHEDULED' WHERE id=$1 AND visit_state IN ('CHECKED_IN','WORKING','PAUSED')`, id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE artisan_job_changes SET state='WITHDRAWN',decision_at=clock_timestamp(),decision_note='Staff handover' WHERE booking_id=$1 AND state='PENDING'`, id); err != nil {
			return err
		}
		if _, err = s.crewChanged(ctx, tx, id, 0, false); err != nil {
			return err
		}
	}
	return nil
}

func insertCrew(ctx context.Context, tx pgx.Tx, id, owner ids.ID, job crewJob, shifts []ids.ID) error {
	for i, shift := range shifts {
		tag, err := tx.Exec(ctx, `INSERT INTO artisan_crew_assignments(id,booking_id,slot_id,shift_id,lead_worker,assigned_by)
 SELECT $1,$2,$3,$4,$5,$6 WHERE NOT EXISTS(
 SELECT FROM artisan_crew_assignments ca JOIN artisan_service_bookings b ON b.id=ca.booking_id AND b.slot_id=ca.slot_id AND (b.state='CONFIRMED' OR b.state='HELD' AND b.expires_at>clock_timestamp())
 JOIN artisan_service_slots t ON t.id=ca.slot_id
 WHERE ca.shift_id=$4 AND ca.released_at IS NULL AND t.starts_at<$7 AND t.ends_at>$8)`, ids.New(), id, job.Slot, shift, i == 0, owner, job.End, job.Start)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return slotChanged()
		}
	}
	return nil
}
