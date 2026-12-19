package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A former worker keeps access to their own attendance and claims, never
// the customer, the job site or other workers. Use the original supervisor.
const attendanceFrom = ` FROM artisan_crew_assignments ca
 JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id
 JOIN artisan_worker_checks q ON q.id=sh.qualification_id
 JOIN provider_staff g ON g.id=q.membership_id `

func (s *svc) timesheets(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT ca.id,jsonb_build_object('assignment_id',ca.id,'worker_name',q.worker_name,'workspace_id',g.workspace_id,
 'arrived_at',ca.arrived_at,'departed_at',ca.departed_at,'supervisor',ca.assigned_by=$1,
 'sheets',coalesce((SELECT jsonb_agg(jsonb_build_object('id',ts.id,'state',ts.state,'work_note',ts.work_note,
 'amount_minor',ts.amount_minor,'currency',ts.currency,'worked_seconds',ts.worked_seconds,'break_seconds',ts.break_seconds,
 'submitted_at',ts.submitted_at,'reviewed_at',ts.reviewed_at,'reason',ts.decision_note) ORDER BY ts.id DESC)
 FROM artisan_timesheets ts WHERE ts.assignment_id=ca.id),'[]'::jsonb))`+attendanceFrom+`
 WHERE ca.arrived_at IS NOT NULL AND (g.account_id=$1 OR ca.assigned_by=$1) AND ($2::uuid IS NULL OR ca.id<$2)
 ORDER BY ca.id DESC LIMIT 51`)
}

func (s *svc) privatePage(w http.ResponseWriter, r *http.Request, query string, args ...any) {
	var before *ids.ID
	if cursor := r.URL.Query().Get("before"); cursor != "" {
		id, err := ids.ParseV7(cursor)
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid page cursor."))
			return
		}
		before = &id
	}
	ctx := r.Context()
	rows, err := s.rt.Pool.Query(ctx, query, append([]any{domainkit.ActorID(ctx), before}, args...)...)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []json.RawMessage{}
	var last ids.ID
	var next *ids.ID
	for rows.Next() {
		if len(items) == 50 {
			next = &last
			break
		}
		var raw json.RawMessage
		if err = rows.Scan(&last, &raw); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		items = append(items, raw)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"items": items, "next_before": next})
}

func (s *svc) sheetEvent(ctx context.Context, tx pgx.Tx, id, assignment ids.ID, state string, status int) (domainkit.Change, error) {
	b := map[string]any{"id": id, "assignment_id": assignment, "state": state}
	err := s.emit(ctx, tx, "artisan.timesheet.changed.v1", "timesheet", id, b)
	return domainkit.Change{Status: status, Body: b, Audit: &audit.Event{Action: "timesheet." + strings.ToLower(state), TargetType: "timesheet", TargetID: id}}, err
}

func (s *svc) submitTimesheet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Assignment *ids.ID `json:"assignment_id,omitempty"`
		Break      *int64  `json:"break_seconds"`
		Amount     *int64  `json:"amount_minor"`
		Currency   string  `json:"currency"`
		Note       string  `json:"work_note"`
	}
	s.rt.Command(w, r, "timesheet.submit", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !jobText(input.Note) || input.Currency != "NGN" || input.Amount == nil || *input.Amount < 0 || *input.Amount > 9000000000000000 || input.Break == nil || *input.Break < 0 || *input.Break > 86400 {
			return domainkit.Change{}, apperrors.InvalidRequest("Include a work note, break duration and proposed NGN charge.")
		}
		assignment := id
		if strings.Contains(r.URL.Path, "/artisan/jobs/") != (input.Assignment != nil) {
			return domainkit.Change{}, apperrors.InvalidRequest("Identify the attendance entry on the job route.")
		}
		var job *ids.ID
		if input.Assignment != nil {
			assignment = *input.Assignment
			job = &id
		}
		sheet := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO artisan_timesheets(id,assignment_id,submitted_by,work_note,break_seconds,worked_seconds,amount_minor,currency)
 SELECT $1,ca.id,$2,$3,$4,floor(extract(epoch from ca.departed_at-ca.arrived_at))::integer-$4::integer,$5,$6`+attendanceFrom+`
 WHERE ca.id=$7 AND ($8::uuid IS NULL OR ca.booking_id=$8) AND g.account_id=$2 AND ca.departed_at IS NOT NULL AND ca.arrived_at IS NOT NULL
 AND extract(epoch from ca.departed_at-ca.arrived_at)>=$4::integer ON CONFLICT DO NOTHING`, sheet, domainkit.ActorID(ctx), input.Note, *input.Break, *input.Amount, input.Currency, assignment, job)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, visitChanged()
		}
		return s.sheetEvent(ctx, tx, sheet, assignment, "SUBMITTED", 201)
	})
}

func (s *svc) reviewTimesheet(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Decision string `json:"decision"`
		Amount   *int64 `json:"amount_minor"`
		Reason   string `json:"reason"`
	}
	s.rt.Command(w, r, "timesheet.review", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if input.Amount == nil || !jobText(input.Reason) || (input.Decision != "APPROVED" && input.Decision != "RETURNED") {
			return domainkit.Change{}, apperrors.InvalidRequest("Confirm the amount and give a decision with a reason.")
		}
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		var assignment ids.ID
		e := tx.QueryRow(ctx, `UPDATE artisan_timesheets ts SET state=$3,reviewed_at=clock_timestamp(),reviewer=$2,decision_note=$4
 FROM artisan_crew_assignments ca JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id JOIN artisan_worker_checks q ON q.id=sh.qualification_id
 JOIN provider_staff g ON g.id=q.membership_id JOIN provider_workspaces w ON w.id=g.workspace_id
 WHERE ca.id=ts.assignment_id AND ca.assigned_by=$2 AND w.created_by=$2 AND ts.submitted_by<>$2
 AND ts.id=$1 AND ts.state='SUBMITTED' AND ts.amount_minor=$5 RETURNING ca.id`, id, domainkit.ActorID(ctx), input.Decision, input.Reason, *input.Amount).Scan(&assignment)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, visitChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if input.Decision == "APPROVED" && *input.Amount > 0 {
			if _, e = tx.Exec(ctx, "INSERT INTO artisan_labour_obligations(timesheet_id,assignment_id) VALUES($1,$2)", id, assignment); e != nil {
				return domainkit.Change{}, e
			}
		}
		return s.sheetEvent(ctx, tx, id, assignment, input.Decision, 200)
	})
}
