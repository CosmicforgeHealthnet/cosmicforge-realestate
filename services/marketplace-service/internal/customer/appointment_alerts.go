package customer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const AppointmentConsumer = "marketplace-appointment-alerts"

var appointmentTopics = []string{"artisan.crew.changed.v1", "artisan.visit.changed.v1", "artisan.occurrence.alert.v1", "artisan.field.changed.v1", "artisan.product_recall.changed.v1", "artisan.restriction.changed.v1", "artisan.claim.changed.v1"}

// A broker message nominates a source event. It can never choose a buyer,
// destination, template or message body.
func AppointmentHandler() domainkit.Handler {
	return domainkit.UpstreamHandler(platform.ArtisanService, appointmentTopics, func(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
		if e.EventType == "artisan.claim.changed.v1" {
			return queueClaim(ctx, tx, e)
		}
		if e.EventType == "artisan.restriction.changed.v1" {
			return queueRestriction(ctx, tx, e)
		}
		if e.EventType == "artisan.product_recall.changed.v1" {
			return queueCustomerRecall(ctx, tx, e)
		}
		var p struct {
			ID                  ids.ID `json:"id"`
			Kind, Action, State string
		}
		if e.EventID.ValidateV7() != nil || e.AggregateID.ValidateV7() != nil || e.OccurredAt.IsZero() || e.DecodePayload(&p) != nil || p.ID != e.AggregateID {
			return events.Permanent(errors.New("invalid appointment hint"))
		}
		var kind string
		switch e.EventType {
		case "artisan.crew.changed.v1":
			if e.AggregateType == "service_booking" && slices.Contains([]string{"ASSIGNED", "REPLACED", "RELEASED"}, p.Action) {
				kind = p.Action
			}
		case "artisan.visit.changed.v1":
			if e.AggregateType == "service_visit" && slices.Contains([]string{"CHECKED_IN", "NO_SHOW", "ACCESS_DENIED", "SUBMITTED"}, p.State) {
				kind = p.State
			}
		case "artisan.occurrence.alert.v1":
			if e.AggregateType == "service_booking" && slices.Contains([]string{"DUE", "MISSED", "SUSPENDED"}, p.Kind) {
				kind = p.Kind
			}
		case "artisan.field.changed.v1":
			if e.AggregateType == "field_record" && p.Action == "DELAYED" {
				kind = p.Action
			}
		}
		if kind == "" {
			return nil
		}
		_, err := tx.Exec(ctx, `INSERT INTO customer_provider_alerts(event_id,resource_id,event_type,kind,expires_at)
 SELECT $1,$2,$3,$4,least(now(),$5::timestamptz)+interval '24 hours' WHERE $5::timestamptz>now()-interval '24 hours'
 AND $5::timestamptz<now()+interval '1 minute' ON CONFLICT(event_id) DO NOTHING`, e.EventID, e.AggregateID, e.EventType, kind, e.OccurredAt)
		return err
	})
}

type appointmentTask struct {
	Event, Resource     ids.ID
	Topic, Kind, State  string
	Attempts, Polls     int
	Buyer, Notification *ids.ID
	ClaimVersion        *int64
	ClaimState          *string
}

func (s *svc) sweepAppointmentAlerts(ctx context.Context) error {
	if _, e := s.rt.Pool.Exec(ctx, `UPDATE customer_provider_alerts SET next_attempt=NULL,
 state=CASE WHEN state='ACCEPTED' THEN 'UNKNOWN' WHEN expires_at<=now() THEN 'EXPIRED' ELSE 'EXHAUSTED' END
 WHERE next_attempt<=now() AND ((state='PENDING' AND (expires_at<=now() OR attempts>=6))
 OR (state='ACCEPTED' AND (expires_at+interval '1 day'<=now() OR polls>=30)))`); e != nil {
		return e
	}
	if s.deps.Artisans == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT event_id FROM customer_provider_alerts WHERE next_attempt<=now()
 ORDER BY next_attempt,event_id LIMIT 10 FOR UPDATE SKIP LOCKED)
 UPDATE customer_provider_alerts a SET attempts=attempts+(state='PENDING')::int,polls=polls+(state='ACCEPTED')::int,
 next_attempt=now()+CASE WHEN state='ACCEPTED' THEN interval '60 seconds'
 ELSE interval '1 minute'*power(2,attempts) END FROM due WHERE a.event_id=due.event_id
 RETURNING a.event_id,resource_id,event_type,kind,state,attempts,polls,buyer_id,notification_id,claim_version,claim_state`)
	if e != nil {
		return e
	}
	tasks, e := pgx.CollectRows(rows, pgx.RowToStructByPos[appointmentTask])
	if e != nil {
		return e
	}
	for _, task := range tasks {
		if err := s.deliverAppointment(requestcontext.WithRequestID(ctx, ids.New().String()), task); err != nil {
			return err
		}
	}
	return nil
}

func (s *svc) appointmentDecision(ctx context.Context, t appointmentTask, state string, id *ids.ID) error {
	_, err := s.rt.Pool.Exec(ctx, `UPDATE customer_provider_alerts SET state=$5,notification_id=$6,
 next_attempt=CASE WHEN $5='ACCEPTED' AND state='PENDING' THEN now() WHEN $5='ACCEPTED' THEN next_attempt END
 WHERE event_id=$1 AND state=$2 AND attempts=$3 AND polls=$4`, t.Event, t.State, t.Attempts, t.Polls, state, id)
	return err
}

func (s *svc) deliverAppointment(ctx context.Context, t appointmentTask) error {
	if t.State == "PENDING" && t.Kind == "CLAIM" {
		return s.deliverClaim(ctx, t)
	} else if t.State == "PENDING" && t.Kind == "RECALLED" {
		var active bool
		if e := s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM customer_provider_alerts a JOIN domain_accounts d ON d.id=a.buyer_id
   JOIN customer_recall_sources r ON r.event_id=a.recall_event_id AND r.recall_id=a.resource_id
   WHERE a.event_id=$1 AND a.buyer_id=$2 AND a.state='PENDING' AND d.status='ACTIVE' AND r.verified_at IS NOT NULL
   AND a.expires_at>now() AND r.expires_at>now())`, t.Event, t.Buyer).Scan(&active); e != nil {
			return e
		}
		if !active {
			return s.appointmentDecision(ctx, t, "INACTIVE", nil)
		}
	} else if t.State == "PENDING" {
		var check struct{ Data domainkit.AppointmentAlert }
		if err := s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/booking-activity/" + t.Event.String()}, &check); err != nil {
			var remote *httpx.RemoteError
			if errors.As(err, &remote) && remote.Status == 404 && remote.Code == "BOOKING_NOT_FOUND" {
				return s.appointmentDecision(ctx, t, "INACTIVE", nil)
			}
			return nil
		}
		v := check.Data
		if v.Event != t.Event || v.Resource != t.Resource || v.Topic != t.Topic || v.Kind != t.Kind || v.Buyer.ValidateV7() != nil || v.Booking.ValidateV7() != nil || v.Slot.ValidateV7() != nil ||
			t.Topic != "artisan.field.changed.v1" && v.Booking != t.Resource || !v.Until.After(s.rt.Now()) || v.Until.After(s.rt.Now().Add(24*time.Hour)) {
			return nil
		}
		tag, err := s.rt.Pool.Exec(ctx, `UPDATE customer_provider_alerts SET buyer_id=$3,booking_id=$4,slot_id=$5,expires_at=least(expires_at,$6)
   WHERE event_id=$1 AND state='PENDING' AND attempts=$2 AND least(expires_at,$6)>clock_timestamp()
   AND (buyer_id IS NULL OR (buyer_id=$3 AND booking_id=$4 AND slot_id=$5))
   AND EXISTS(SELECT FROM domain_accounts WHERE id=$3 AND status='ACTIVE')`, t.Event, t.Attempts, v.Buyer, v.Booking, v.Slot, v.Until)
		var pg *pgconn.PgError
		if (errors.As(err, &pg) && pg.ConstraintName == "customer_appointment_occurrence") || err == nil && tag.RowsAffected() != 1 {
			return s.appointmentDecision(ctx, t, "INACTIVE", nil)
		}
		if err != nil {
			return err
		}
		t.Buyer = &v.Buyer
	}
	if t.Buyer == nil || s.deps.Notifications == nil {
		return nil
	}
	return s.sendAppointment(ctx, t)
}

func (s *svc) appointmentHistory(w http.ResponseWriter, r *http.Request) {
	rows, e := s.rt.Pool.Query(r.Context(), `SELECT jsonb_build_object('booking_id',booking_id,'kind',kind,'state',state,
 'created_at',created_at,'expires_at',expires_at) FROM customer_provider_alerts
 WHERE buyer_id=$1 AND kind NOT IN ('RECALLED','CLAIM') AND state NOT IN ('INACTIVE','EXPIRED') AND created_at>=now()-interval '30 days'
 ORDER BY event_id DESC LIMIT 100`, domainkit.ActorID(r.Context()))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"items": list})
}
