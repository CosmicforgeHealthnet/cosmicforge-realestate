package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func safetyBlocked() error {
	return apperrors.Conflict("SITE_SAFETY_REQUIRED", "Resolve open hazards and complete the current safety check before working.")
}

type siteAccess struct {
	Slot, Owner, Workspace  ids.ID
	Assignment              *ids.ID
	Version                 int64
	Lead, Required, Stopped bool
	State, Region           string
	End                     time.Time
}

// A field grant applies only to the current assignment. The owner can
// supervise the roster but cannot perform an assigned worker's checks.
func fieldAccess(ctx context.Context, db querier, id ids.ID, lock bool) (siteAccess, error) {
	var f siteAccess
	query := `SELECT t.id,t.worker_id,s.workspace_id,
 (SELECT ca.id ` + crewFrom + ` WHERE ca.booking_id=b.id AND ca.slot_id=t.id AND g.account_id=$2 AND ca.departed_at IS NULL AND sh.ends_at>now() LIMIT 1),
 b.version,coalesce(` + currentLead + `=$2,false),
 EXISTS(SELECT FROM artisan_service_reviews v JOIN provider_publication_policies p ON p.id=v.policy_id
 WHERE v.service_id=t.service_id AND v.version=t.service_version AND p.policy->'required_proofs' ? 'SAFETY'),
 EXISTS(SELECT FROM artisan_work_stops WHERE booking_id=b.id AND cleared_at IS NULL),
 b.visit_state,t.region,t.ends_at` + visitScope + `(t.worker_id=$2 OR EXISTS(SELECT ca.id ` + crewFrom + ` WHERE ca.booking_id=b.id AND ca.slot_id=t.id AND g.account_id=$2 AND ca.departed_at IS NULL AND sh.ends_at>now()))`
	if lock {
		query += " FOR UPDATE OF b"
	}
	e := db.QueryRow(ctx, query, id, domainkit.ActorID(ctx)).Scan(&f.Slot, &f.Owner, &f.Workspace, &f.Assignment, &f.Version, &f.Lead, &f.Required, &f.Stopped, &f.State, &f.Region, &f.End)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingBooking()
	}
	return f, e
}
func (s *svc) fieldEvent(ctx context.Context, tx pgx.Tx, id ids.ID, action string) error {
	return s.emit(ctx, tx, "artisan.field.changed.v1", "field_record", id, map[string]any{"id": id, "action": action})
}

func (s *svc) stopField(ctx context.Context, tx pgx.Tx, booking ids.ID, reason string, incident *ids.ID) (ids.ID, error) {
	id := ids.New()
	var version int64
	e := tx.QueryRow(ctx, `UPDATE artisan_service_bookings SET visit_state=CASE WHEN visit_state='WORKING' THEN 'PAUSED' ELSE visit_state END,version=version+1
 WHERE id=$1 AND state='CONFIRMED' AND visit_state NOT IN ('COMPLETED','NO_SHOW','ACCESS_DENIED') RETURNING version`, booking).Scan(&version)
	if errors.Is(e, pgx.ErrNoRows) && incident != nil {
		return ids.Nil, nil
	}
	if errors.Is(e, pgx.ErrNoRows) {
		return ids.Nil, visitChanged()
	}
	if e != nil {
		return ids.Nil, e
	}
	if _, e = tx.Exec(ctx, "INSERT INTO artisan_work_stops(id,booking_id,incident_id,actor_id,reason) VALUES($1,$2,$3,$4,$5)", id, booking, incident, domainkit.ActorID(ctx), reason); e != nil {
		return ids.Nil, e
	}
	if _, e = tx.Exec(ctx, "UPDATE artisan_visit_codes SET revoked_at=now() WHERE booking_id=$1 AND used_at IS NULL AND revoked_at IS NULL", booking); e != nil {
		return ids.Nil, e
	}
	if _, e = tx.Exec(ctx, "UPDATE artisan_field_grants SET revoked_at=now() WHERE booking_id=$1 AND revoked_at IS NULL", booking); e != nil {
		return ids.Nil, e
	}
	return id, s.fieldEvent(ctx, tx, id, "STOPPED")
}

func requireClearance(ctx context.Context, tx pgx.Tx, booking ids.ID, action string) error {
	var allowed bool
	e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM artisan_work_stops WHERE booking_id=$1 AND cleared_at IS NULL)
 AND (NOT $2 OR NOT EXISTS(
 SELECT FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 JOIN artisan_service_reviews v ON v.service_id=t.service_id AND v.version=t.service_version
 JOIN provider_publication_policies p ON p.id=v.policy_id
 WHERE b.id=$1 AND (p.policy->'required_proofs' ? 'SAFETY' OR EXISTS(SELECT FROM artisan_work_stops WHERE booking_id=b.id))
 AND NOT EXISTS(SELECT FROM artisan_safety_checks c WHERE c.booking_id=b.id AND c.slot_id=t.id AND c.version=b.version AND c.actor_id=$3)))`, booking, action == "start" || action == "resume", domainkit.ActorID(ctx)).Scan(&allowed)
	if e == nil && !allowed {
		return safetyBlocked()
	}
	return e
}

func (s *svc) fieldStatus(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	f, e := fieldAccess(ctx, s.rt.Pool, id, false)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var raw json.RawMessage
	e = s.rt.Pool.QueryRow(ctx, `SELECT jsonb_build_object('booking_id',$1::uuid,'version',$2::bigint,'check_required',$3 OR EXISTS(SELECT FROM artisan_work_stops WHERE booking_id=$1),
 'open_stops',coalesce((SELECT jsonb_agg(jsonb_build_object('id',id,'reason',reason,'reported_at',reported_at) ORDER BY reported_at)
 FROM artisan_work_stops WHERE booking_id=$1 AND cleared_at IS NULL),'[]'::jsonb),
 'offline_grants',coalesce((SELECT jsonb_agg(jsonb_build_object('id',g.id,'assignment_id',g.assignment_id,'expires_at',g.expires_at) ORDER BY g.id)
 FROM artisan_field_grants g WHERE g.booking_id=$1 AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp() AND ($4 OR g.actor_id=$5)),'[]'::jsonb),
 'records',coalesce((SELECT jsonb_agg(row) FROM (SELECT jsonb_build_object('id',r.id,'kind',r.kind,'observed_at',r.observed_at,'received_at',r.created_at,'decided_at',r.decided_at,'detail',r.detail,'status',r.status,'reason',r.reason) AS row
 FROM artisan_field_records r JOIN artisan_field_grants g ON g.id=r.grant_id WHERE g.booking_id=$1 AND ($4 OR r.actor_id=$5) ORDER BY r.id DESC LIMIT 50) rows),'[]'::jsonb))`, id, f.Version, f.Required, f.Owner == domainkit.ActorID(ctx), domainkit.ActorID(ctx)).Scan(&raw)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, raw)
}

func (s *svc) safetyAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var input struct {
			Version   int64  `json:"version"`
			PPE       bool   `json:"ppe_checked"`
			Isolated  bool   `json:"hazards_controlled"`
			Permitted bool   `json:"permits_checked"`
			Reason    string `json:"reason"`
			Stop      ids.ID `json:"stop_id"`
		}
		s.rt.Command(w, r, "field."+action, &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			f, e := fieldAccess(ctx, tx, id, true)
			if e != nil {
				return domainkit.Change{}, e
			}
			actor := domainkit.ActorID(ctx)
			if f.Version != input.Version && action != "stop" {
				return domainkit.Change{}, visitChanged()
			}
			ref := ids.New()
			switch action {
			case "stop":
				if !jobText(input.Reason) {
					return domainkit.Change{}, apperrors.InvalidRequest("Report the hazard.")
				}
				ref, e = s.stopField(ctx, tx, id, input.Reason, nil)
				f.Version++
			case "clear":
				if actor != f.Owner || !jobText(input.Reason) {
					return domainkit.Change{}, safetyBlocked()
				}
				if e = requireStaffStepUp(ctx, tx); e != nil {
					return domainkit.Change{}, e
				}
				ref = input.Stop
				tag, err := tx.Exec(ctx, `UPDATE artisan_work_stops SET cleared_at=clock_timestamp(),resolution=$3,reviewed_by=$4 WHERE id=$1 AND booking_id=$2 AND cleared_at IS NULL`, ref, id, input.Reason, actor)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, safetyBlocked()
				}
				_, e = tx.Exec(ctx, "UPDATE artisan_service_bookings SET version=version+1 WHERE id=$1", id)
				f.Version++
			case "check":
				if !f.Lead || f.Stopped || !f.End.After(s.rt.Now()) || !input.PPE || !input.Isolated || !input.Permitted || f.State != "CHECKED_IN" && f.State != "PAUSED" && f.State != "REWORK" {
					return domainkit.Change{}, safetyBlocked()
				}
				tag, err := tx.Exec(ctx, `INSERT INTO artisan_safety_checks(id,booking_id,slot_id,actor_id,version,ppe,isolated,permitted) VALUES($1,$2,$3,$4,$5,true,true,true) ON CONFLICT DO NOTHING`, ref, id, f.Slot, actor, f.Version)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, safetyBlocked()
				}
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if action != "stop" {
				e = s.fieldEvent(ctx, tx, ref, action)
			}
			return domainkit.Change{Body: map[string]any{"id": ref, "version": f.Version}, Audit: &audit.Event{Action: "field." + action, TargetType: "field_record", TargetID: ref}}, e
		})
	}
}
