package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type fieldProof struct {
	Crew   []workerCheck
	Sale   saleChecks
	Access siteAccess
}

func (s *svc) fieldProof(ctx context.Context, id ids.ID) (fieldProof, error) {
	var p fieldProof
	var e error
	p.Access, e = fieldAccess(ctx, s.rt.Pool, id, false)
	if e != nil {
		return p, e
	}
	if !p.Access.Lead && p.Access.Assignment == nil {
		return p, missingBooking()
	}
	if p.Access.Stopped {
		return p, safetyBlocked()
	}
	if _, e = s.checkProjectVisit(ctx, id, "offline", false); e != nil {
		return p, e
	}
	if e = s.checkManagedEntry(ctx, id); e != nil {
		return p, e
	}
	if p.Crew, e = s.liveCrew(ctx, id); e != nil {
		return p, e
	}
	scope, e := visitProof(ctx, s.rt.Pool, id, false)
	if e != nil {
		return p, e
	}
	p.Sale, e = s.verifyScopes(ctx, saleChecks{[]saleScope{scope}, p.Access.End}, Role)
	return p, e
}

func (p fieldProof) lock(ctx context.Context, tx pgx.Tx, id ids.ID) (siteAccess, error) {
	f, e := fieldAccess(ctx, tx, id, true)
	if e != nil {
		return f, e
	}
	if f.Slot != p.Access.Slot || (!f.Lead && f.Assignment == nil) || !f.End.After(time.Now()) || !slices.Contains([]string{"SCHEDULED", "CHECKED_IN", "WORKING", "PAUSED", "REWORK"}, f.State) {
		return f, visitChanged()
	}
	if e = requireClearance(ctx, tx, id, "sync"); e != nil {
		return f, e
	}
	if e = lockCrew(ctx, tx, id, p.Crew); e != nil {
		return f, e
	}
	scope, e := visitProof(ctx, tx, id, true)
	if e != nil {
		return f, e
	}
	if scope != p.Sale.scopes[0] || !p.Sale.validUntil.After(time.Now()) {
		return f, visitChanged()
	}
	return f, nil
}

func (s *svc) issueFieldGrant(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Device  ids.ID `json:"device_id"`
		Version int64  `json:"version"`
	}
	if e = s.readFieldDevice(w, r, id, &input, &input.Device); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var proof fieldProof
	pre := func(ctx context.Context) error {
		var e error
		proof, e = s.fieldProof(ctx, id)
		return e
	}
	s.rt.CommandWithPre(w, r, "field.grant", nil, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		f, e := proof.lock(ctx, tx, id)
		if e != nil {
			return domainkit.Change{}, e
		}
		if input.Version != f.Version {
			return domainkit.Change{}, visitChanged()
		}
		grant, actor := ids.New(), domainkit.ActorID(ctx)
		if e = lockFieldDevice(ctx, tx, f.Workspace, actor, input.Device); e != nil {
			return domainkit.Change{}, e
		}
		if e = checkFieldDevice(ctx, tx, f.Workspace, actor, input.Device); e != nil {
			return domainkit.Change{}, e
		}
		if _, e = tx.Exec(ctx, "UPDATE artisan_field_grants SET revoked_at=now() WHERE actor_id=$1 AND booking_id=$2 AND revoked_at IS NULL", actor, id); e != nil {
			return domainkit.Change{}, e
		}
		var expires time.Time
		e = tx.QueryRow(ctx, `INSERT INTO artisan_field_grants(id,booking_id,slot_id,actor_id,assignment_id,version,device_id,expires_at)
 SELECT $1,$2,$3,$4,$5,$6,$7,least(clock_timestamp()+interval '2 hours',$8::timestamptz) WHERE $8::timestamptz>clock_timestamp()+interval '1 second' RETURNING expires_at`, grant, id, f.Slot, actor, f.Assignment, f.Version, input.Device, proof.Sale.validUntil).Scan(&expires)
		if errors.Is(e, pgx.ErrNoRows) {
			e = visitChanged()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": grant, "booking_id": id, "version": f.Version, "region": f.Region, "state": f.State, "expires_at": expires, "checklist": []string{"PPE", "HAZARDS", "PERMITS"}}, Audit: &audit.Event{Action: "field.device", TargetType: "field_grant", TargetID: grant}}, e
	})
}

type fieldNote struct {
	Grant     ids.ID    `json:"grant_id"`
	Device    ids.ID    `json:"device_id"`
	Operation ids.ID    `json:"operation_id"`
	Version   int64     `json:"version"`
	Observed  time.Time `json:"observed_at"`
	Kind      string    `json:"kind"`
	Detail    string    `json:"detail"`
	Media     *ids.ID   `json:"media_id,omitempty"`
}

func (s *svc) syncField(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in fieldNote
	if e = s.readFieldDevice(w, r, id, &in, &in.Device); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var proof fieldProof
	pre := func(ctx context.Context) error {
		if attendanceNote(in.Kind) {
			// Keep only an attendance type and timestamp. Never collect location
			// or access information through an offline attendance note.
			if in.Detail != "" || in.Media != nil {
				return apperrors.InvalidRequest("Offline attendance uses a timestamp only.")
			}
		} else if !jobText(in.Detail) {
			return apperrors.InvalidRequest("Supply an observation.")
		}
		if in.Operation.ValidateV7() != nil || in.Grant.ValidateV7() != nil || !slices.Contains([]string{"PROGRESS", "TIME", "CHECKLIST", "EVIDENCE", "CHECK_IN", "CHECK_OUT"}, in.Kind) || (in.Kind == "EVIDENCE") != (in.Media != nil) {
			return apperrors.InvalidRequest("Choose a device operation and record type with an observation.")
		}
		var e error
		proof, e = s.fieldProof(ctx, id)
		if e != nil {
			return e
		}
		if in.Media != nil {
			var purpose string
			e = s.rt.Pool.QueryRow(ctx, "SELECT purpose FROM vendor_product_uploads WHERE media_id=$1 AND booking_id=$2 AND coalesce(field_actor,created_by)=$3", in.Media, id, domainkit.ActorID(ctx)).Scan(&purpose)
			if errors.Is(e, pgx.ErrNoRows) {
				return missingBooking()
			}
			if e != nil {
				return e
			}
			action := map[string]string{"SERVICE_BEFORE": "start", "SERVICE_DURING": "progress", "SERVICE_AFTER": "submit", "SERVICE_CHANGE": "propose-change"}[purpose]
			if !proof.Access.Lead || action == "" {
				return missingBooking()
			}
			return s.visitPhotos(ctx, id, proof.Access.Workspace, action, []ids.ID{*in.Media})
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "field.sync", nil, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		f, e := proof.lock(ctx, tx, id)
		if e != nil {
			return domainkit.Change{}, e
		}
		actor := domainkit.ActorID(ctx)
		var ok bool
		e = tx.QueryRow(ctx, `SELECT true FROM artisan_field_grants WHERE id=$1 AND device_id=$2 AND booking_id=$3 AND actor_id=$4 AND slot_id=$5 AND assignment_id IS NOT DISTINCT FROM $6::uuid
 AND version=$7 AND revoked_at IS NULL AND expires_at>clock_timestamp() AND $8 BETWEEN issued_at AND clock_timestamp() FOR UPDATE`, in.Grant, in.Device, id, actor, f.Slot, f.Assignment, in.Version, in.Observed).Scan(&ok)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, visitChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		raw, _ := json.Marshal(in)
		digest := security.SHA256Hex(raw)
		record, state, status := ids.New(), "RECORDED", 201
		detail := in.Detail
		if attendanceNote(in.Kind) {
			detail = in.Kind
			state, status = "PENDING", 202
			if f.Version == in.Version {
				if e = allowObservation(ctx, tx, f, in.Kind, in.Observed); e != nil {
					return domainkit.Change{}, e
				}
			}
		}
		if f.Version != in.Version {
			state, status = "CONFLICT", 202
		}
		var received time.Time
		e = tx.QueryRow(ctx, `INSERT INTO artisan_field_records(id,grant_id,device_id,actor_id,operation_id,digest,observed_at,kind,detail,media_id,status)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT DO NOTHING RETURNING created_at`, record, in.Grant, in.Device, actor, in.Operation, digest, in.Observed, in.Kind, detail, in.Media, state).Scan(&received)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, e
		}
		var event *audit.Event
		if errors.Is(e, pgx.ErrNoRows) {
			e = tx.QueryRow(ctx, "SELECT id,status,created_at FROM artisan_field_records WHERE actor_id=$1 AND device_id=$2 AND operation_id=$3 AND digest=$4", actor, in.Device, in.Operation, digest).Scan(&record, &state, &received)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, visitChanged()
			}
			status = 200
		} else {
			e = s.fieldEvent(ctx, tx, record, state)
			event = &audit.Event{Action: "field.record", TargetType: "field_record", TargetID: record}
		}
		return domainkit.Change{Status: status, Body: map[string]any{"id": record, "status": state, "observed_at": in.Observed, "received_at": received}, Audit: event}, e
	})
}

func (s *svc) fieldReview(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Record   ids.ID `json:"record_id"`
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	s.rt.Command(w, r, "field.review", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !slices.Contains([]string{"ACKNOWLEDGED", "DISMISSED"}, in.Decision) || !jobText(in.Reason) {
			return domainkit.Change{}, visitChanged()
		}
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `UPDATE artisan_field_records r SET status=$3,reason=$4,reconciled_by=$5,decided_at=clock_timestamp() FROM artisan_field_grants g JOIN artisan_service_slots t ON t.id=g.slot_id
 WHERE r.id=$1 AND r.grant_id=g.id AND g.booking_id=$2 AND t.worker_id=$5 AND r.status='CONFLICT' AND (r.kind NOT IN ('CHECK_IN','CHECK_OUT') OR $3='DISMISSED')`, in.Record, id, in.Decision, in.Reason, domainkit.ActorID(ctx))
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, visitChanged()
		}
		return domainkit.Change{Body: map[string]any{"id": in.Record, "status": in.Decision}, Audit: &audit.Event{Action: "field.review", TargetType: "field_record", TargetID: in.Record}}, s.fieldEvent(ctx, tx, in.Record, in.Decision)
	})
}

func (s *svc) expireField(ctx context.Context) error {
	_, e := s.rt.Pool.Exec(ctx, `UPDATE artisan_field_grants SET revoked_at=now()
 WHERE id IN (SELECT id FROM artisan_field_grants g WHERE revoked_at IS NULL AND
 (expires_at<=now() OR EXISTS(SELECT FROM artisan_crew_assignments ca WHERE ca.id=g.assignment_id AND (ca.released_at IS NOT NULL OR ca.departed_at IS NOT NULL))
 OR EXISTS(SELECT FROM artisan_service_bookings b WHERE b.id=g.booking_id AND (b.state<>'CONFIRMED' OR b.slot_id<>g.slot_id OR b.visit_state IN ('COMPLETED','SUBMITTED','NO_SHOW','ACCESS_DENIED'))))
 ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)`)
	if e != nil {
		return e
	}
	return s.dismissAttendance(ctx)
}
