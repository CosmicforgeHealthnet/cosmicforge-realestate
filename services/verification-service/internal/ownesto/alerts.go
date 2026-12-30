package ownesto

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const (
	alertLease   = time.Minute // a second send in between carries the same key
	askSoon      = 15 * time.Second
	alertTries   = 6
	receiptsFor  = 48 * time.Hour // how long a provider may still report a delivery
	checkAgain   = time.Minute
	contactAgain = 6 * time.Hour // a missing contact point may be added
)

var reasonForm = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)

// Alert is one message about a link to one of its sides.
type Alert struct {
	ID         ids.ID          `json:"id"`
	Subject    ids.ID          `json:"subject_id"`
	OwnestoID  string          `json:"ownesto_id"`
	Channel    string          `json:"channel"`
	State      string          `json:"state"`
	Reason     *string         `json:"reason"`
	Action     string          `json:"action"`
	RequestID  ids.ID          `json:"request_id"`
	LinkID     *ids.ID         `json:"link_id"`
	Other      platform.Domain `json:"other_product"`
	OtherID    string          `json:"other_ownesto_id"`
	OccurredAt time.Time       `json:"occurred_at"`
	// Attempts counts the messages that failed. With the id it names one
	// message, so that a worker that stopped half-way sends no second one.
	Attempts int `json:"attempts"`
	// Notification is set once Notification accepted the message; its state
	// is then read back instead of sending again.
	Notification *ids.ID `json:"notification_id"`
}

const alertSelect = `SELECT x.id,me.subject_id,me.ownesto_id,x.channel,x.state,x.reason,e.action,e.request_id,e.link_id,o.product,o.ownesto_id,e.occurred_at,x.attempts,x.notification_id
	FROM ownesto_link_alerts x JOIN ownesto_link_events e ON e.id=x.event_id JOIN ownesto_accounts me ON me.ref_id=x.recipient_ref JOIN ownesto_accounts o ON o.ref_id=x.other_ref`

// Claim hands the service of the recipients the messages that are due. A
// claim runs out, so a worker that stops loses nothing.
func (g *Registry) Claim(ctx context.Context, caller platform.Service, limit int) (out []Alert, err error) {
	if limit < 1 || limit > 100 {
		limit = 50
	}
	err = g.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		now := g.now()
		rows, err := tx.Query(ctx, `SELECT x.id FROM ownesto_link_alerts x JOIN ownesto_accounts me ON me.ref_id=x.recipient_ref WHERE me.product=$1 AND x.next_attempt_at<=$2 ORDER BY x.next_attempt_at LIMIT $3 FOR UPDATE OF x SKIP LOCKED`, products[caller], now, limit)
		if err != nil {
			return err
		}
		due, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
		if err != nil || len(due) == 0 {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE ownesto_link_alerts SET next_attempt_at=$2,updated_at=$3 WHERE id=ANY($1)`, due, now.Add(alertLease), now); err != nil {
			return err
		}
		if rows, err = tx.Query(ctx, alertSelect+` WHERE x.id=ANY($1) ORDER BY x.id`, due); err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Alert])
		return err
	})
	return out, err
}

// Outcome is what the recipient's service learned about a message.
type Outcome struct {
	State        string  `json:"state"`
	Reason       string  `json:"reason,omitempty"`
	Notification *ids.ID `json:"notification_id,omitempty"`
}

var errNoAlert = apperrors.NotFound("ALERT_NOT_FOUND", "There is no such message.")

// Report records an outcome. SENT means that a provider accepted the message
// and is never shown as delivered; only a receipt makes it DELIVERED.
func (g *Registry) Report(ctx context.Context, caller platform.Service, id ids.ID, in Outcome) error {
	if in.Reason != "" && !reasonForm.MatchString(in.Reason) {
		return apperrors.InvalidRequest("reason must be a code.")
	}
	return g.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var state string
		var attempts int
		var created time.Time
		var kept *ids.ID
		err := tx.QueryRow(ctx, `SELECT x.state,x.attempts,x.created_at,x.notification_id FROM ownesto_link_alerts x JOIN ownesto_accounts me ON me.ref_id=x.recipient_ref WHERE x.id=$1 AND me.product=$2 AND x.channel<>'IN_APP' FOR UPDATE OF x`, id, products[caller]).
			Scan(&state, &attempts, &created, &kept)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoAlert
		}
		if err != nil || state == "DELIVERED" {
			return err
		}
		now := g.now()
		var next *time.Time
		in2 := func(d time.Duration) *time.Time { t := now.Add(d); return &t }
		if in.Notification != nil {
			kept = in.Notification
		}
		switch in.State {
		case "QUEUED":
			next = in2(askSoon)
		case "SENT":
			if kept != nil && now.Sub(created) < receiptsFor {
				next = in2(min(max(now.Sub(created)/4, checkAgain), 6*time.Hour))
			}
		case "DELIVERED":
		case "FAILED", "UNAVAILABLE":
			kept = nil // another attempt is another message
			if attempts++; attempts%alertTries != 0 {
				if next = in2(min(time.Minute<<(attempts%alertTries), time.Hour)); in.State == "UNAVAILABLE" {
					next = in2(contactAgain)
				}
			}
		default:
			return apperrors.InvalidRequest("state must be QUEUED, SENT, DELIVERED, FAILED or UNAVAILABLE.")
		}
		_, err = tx.Exec(ctx, `UPDATE ownesto_link_alerts SET state=$2,reason=nullif($3,''),notification_id=$4,next_attempt_at=$5,attempts=$6,updated_at=$7 WHERE id=$1`, id, in.State, in.Reason, kept, next, attempts, now)
		return err
	})
}

// Inbox lists the in-app messages of an account. Showing them to the
// signed-in person is their delivery.
func (g *Registry) Inbox(ctx context.Context, caller platform.Service, subject ids.ID, before ids.ID, limit int) (out []Alert, err error) {
	me, err := g.own(ctx, g.pool, caller, subject)
	if err != nil {
		return nil, err
	}
	err = g.tx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, alertSelect+` WHERE x.recipient_ref=$1 AND x.channel='IN_APP' AND ($2::uuid IS NULL OR x.id<$2) ORDER BY x.id DESC LIMIT $3`, me.Ref, optional(before), limit)
		if err != nil {
			return err
		}
		if out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Alert]); err != nil || len(out) == 0 {
			return err
		}
		shown := make([]ids.ID, len(out))
		for i := range out {
			shown[i], out[i].State = out[i].ID, "DELIVERED"
		}
		_, err = tx.Exec(ctx, `UPDATE ownesto_link_alerts SET state='DELIVERED',updated_at=$2 WHERE id=ANY($1) AND state<>'DELIVERED'`, shown, g.now())
		return err
	})
	return out, err
}

// Retry sends a message again that support found given up. It never touches
// the link.
func (g *Registry) Retry(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	tag, err := tx.Exec(ctx, `UPDATE ownesto_link_alerts SET next_attempt_at=$2,notification_id=NULL,updated_at=$2 WHERE id=$1 AND state IN ('FAILED','UNAVAILABLE')`, id, g.now())
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNoAlert
	}
	_, err = g.audit.Record(ctx, tx, audit.Event{Action: "ownesto.alert_retried", TargetType: "ownesto_alert", TargetID: id})
	return err
}
