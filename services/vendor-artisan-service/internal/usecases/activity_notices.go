package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type noticeTask struct {
	Event, Recipient          ids.ID
	Template, Category, State string
	Notification              *ids.ID
	Attempt, Generation, Poll int
}
type noticeReceipt struct {
	ID        ids.ID `json:"notification_id"`
	Ref       string `json:"caller_reference"`
	Template  string `json:"template_key"`
	Category  string `json:"category"`
	Critical  bool   `json:"critical"`
	Caller    string `json:"requested_by_service"`
	Recipient struct {
		ID     ids.ID `json:"recipient_id"`
		Domain string `json:"recipient_domain"`
	} `json:"recipient"`
	Deliveries []struct {
		Channel string `json:"channel"`
		Status  string `json:"status"`
	} `json:"deliveries"`
	Suppressed []struct {
		Channel string `json:"channel"`
		Reason  string `json:"reason"`
	} `json:"suppressed"`
}

func (t noticeTask) key() string { return "activity:" + t.Event.String() + ":" + t.Recipient.String() }

func (t noticeTask) match(d noticeReceipt) bool {
	return d.ID.ValidateV7() == nil && (t.Notification == nil || d.ID == *t.Notification) && d.Template == t.Template && d.Ref == t.key() && d.Recipient.ID == t.Recipient && d.Recipient.Domain == string(platform.DomainArtisan) && d.Caller == string(platform.ArtisanService) && d.Category == t.Category && d.Critical == (t.Category == "SECURITY")
}

// Notification owns channel routing, consent switches, quiet hours, provider
// retry and receipts. This lease retries only the idempotent request or read.
func (s *svc) sweepNotices(ctx context.Context) error {
	return errors.Join(s.queueRenewals(ctx), s.deliverNotices(ctx))
}

func (s *svc) deliverNotices(ctx context.Context) error {
	_, e := s.rt.Pool.Exec(ctx, `WITH due AS(SELECT event_id,recipient_id FROM provider_activity_notices WHERE next_attempt<=now() AND (
  state='PENDING' AND (attempts>=5 OR expires_at<=now()) OR state='ACCEPTED' AND expires_at+interval '1 day'<=now())
  ORDER BY next_attempt,event_id LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE provider_activity_notices n SET next_attempt=NULL,state=CASE WHEN state='ACCEPTED' THEN 'UNKNOWN' WHEN expires_at<=now() THEN 'EXPIRED' ELSE 'EXHAUSTED' END
 FROM due WHERE n.event_id=due.event_id AND n.recipient_id=due.recipient_id`)
	if e != nil || s.alerts == nil {
		return e
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT event_id,recipient_id FROM provider_activity_notices
 WHERE next_attempt<=now() AND (state='PENDING' AND attempts<5 AND expires_at>now() OR state='ACCEPTED' AND expires_at+interval '1 day'>now())
 ORDER BY (category='SECURITY') DESC,next_attempt,event_id LIMIT 15 FOR UPDATE SKIP LOCKED)
 UPDATE provider_activity_notices n SET attempts=attempts+(state='PENDING')::int,polls=polls+(state='ACCEPTED')::int,
 next_attempt=now()+CASE WHEN state='PENDING' THEN interval '1 minute'*(1<<attempts) ELSE interval '1 minute'*(1<<least(4,polls)) END
 FROM due WHERE n.event_id=due.event_id AND n.recipient_id=due.recipient_id
 RETURNING n.event_id,n.recipient_id,n.template_key,n.category,n.state,n.notification_id,n.attempts,n.generation,n.polls`)
	if e != nil {
		return e
	}
	tasks, e := pgx.CollectRows(rows, pgx.RowToStructByPos[noticeTask])
	if e != nil {
		return e
	}
	var problems []error
	for _, task := range tasks {
		if err := s.advanceNotice(ctx, task); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

func (s *svc) advanceNotice(ctx context.Context, t noticeTask) error {
	var out struct{ Data noticeReceipt }
	var req httpx.Request
	if t.State == "PENDING" {
		var email string
		var restricted, consent bool
		e := s.rt.Pool.QueryRow(ctx, `SELECT a.email,coalesce(p.restricted,false),coalesce(p.consent,false)
 FROM provider_activity_notices n JOIN domain_accounts a ON a.id=n.recipient_id LEFT JOIN provider_privacy_preferences p ON p.account_id=a.id
 WHERE n.event_id=$1 AND n.recipient_id=$2 AND n.expires_at>clock_timestamp() AND n.state='PENDING'
 AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL`+noticeAuthority+workforceNoticeAuthority+renewalNoticeAuthority, t.Event, t.Recipient).Scan(&email, &restricted, &consent)
		if errors.Is(e, pgx.ErrNoRows) {
			return s.noticeDecision(ctx, t, nil, "INACTIVE", "RECIPIENT_UNAVAILABLE")
		}
		if e != nil {
			return e
		}
		if restricted && t.Category != "SECURITY" && t.Template != "artisan.provider_privacy" {
			return s.noticeDecision(ctx, t, nil, "SUPPRESSED", "PRIVACY_RESTRICTED")
		}
		if !consent && t.Category == "ACTIVITY" {
			return s.noticeDecision(ctx, t, nil, "SUPPRESSED", "NO_OPTIONAL_CONSENT")
		}
		channels := []string{"EMAIL", "PUSH"}
		if t.Category != "SECURITY" && !restricted {
			channels = append(channels, "WHATSAPP")
		}
		body := map[string]any{"recipient": map[string]any{"recipient_domain": platform.DomainArtisan, "recipient_id": t.Recipient}, "template_key": t.Template, "channels": channels, "variables": map[string]string{}, "destinations": map[string]string{"email": email}, "caller_reference": t.key()}
		req = httpx.Request{Method: "POST", Path: "/internal/v1/notifications", IdempotencyKey: t.key(), Body: body}
	} else {
		req = httpx.Request{Method: "GET", Path: "/internal/v1/notifications/" + t.Notification.String()}
	}
	if e := s.alerts.Do(ctx, req, &out); e != nil {
		return s.noticeDecision(ctx, t, t.Notification, t.State, "RETRY_PENDING")
	}
	d := out.Data
	if !t.match(d) || len(d.Deliveries)+len(d.Suppressed) == 0 {
		return s.noticeDecision(ctx, t, t.Notification, t.State, "RECEIPT_MISMATCH")
	}
	if len(d.Deliveries) == 0 {
		if t.Notification != nil {
			return s.noticeDecision(ctx, t, t.Notification, t.State, "RECEIPT_MISMATCH")
		}
		return s.noticeDecision(ctx, t, &d.ID, "SUPPRESSED", "CHANNEL_POLICY")
	}
	if t.Notification == nil {
		return s.noticeDecision(ctx, t, &d.ID, "ACCEPTED", "QUEUED")
	}
	sent, failed := 0, 0
	for _, r := range d.Deliveries {
		if r.Channel != "EMAIL" && r.Channel != "PUSH" && (r.Channel != "WHATSAPP" || t.Category == "SECURITY") {
			return s.noticeDecision(ctx, t, t.Notification, t.State, "RECEIPT_MISMATCH")
		}
		switch r.Status {
		case "SENT":
			sent++
		case "FAILED_FINAL":
			failed++
		}
	}
	if sent+failed != len(d.Deliveries) {
		return s.noticeDecision(ctx, t, &d.ID, "ACCEPTED", "AWAITING_CHANNEL")
	}
	state := "PARTIAL"
	if failed == 0 {
		state = "SENT"
	} else if sent == 0 {
		state = "FAILED_FINAL"
	}
	return s.noticeDecision(ctx, t, &d.ID, state, "CHANNEL_RECEIPT")
}

func (s *svc) noticeDecision(ctx context.Context, t noticeTask, id *ids.ID, state, reason string) error {
	_, e := s.rt.Pool.Exec(ctx, `UPDATE provider_activity_notices SET state=$3,decision=$4,notification_id=$5,
 next_attempt=CASE WHEN $3='ACCEPTED' AND state='PENDING' THEN now() WHEN $3 IN ('ACCEPTED','PENDING') THEN next_attempt END
 WHERE event_id=$1 AND recipient_id=$2 AND state=$6 AND attempts=$7 AND generation=$8 AND polls=$9`, t.Event, t.Recipient, state, reason, id, t.State, t.Attempt, t.Generation, t.Poll)
	return e
}
func (s *svc) noticeStatus(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT event_id,jsonb_build_object('id',event_id,'template_key',template_key,'category',category,'state',state,
 'decision',decision,'attempts',attempts,'generation',generation,'created_at',created_at,'expires_at',expires_at)
 FROM provider_activity_notices WHERE recipient_id=$1 AND ($2::uuid IS NULL OR event_id<$2) ORDER BY event_id DESC LIMIT 51`)
}

func (s *svc) retryNotice(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Generation int `json:"generation"`
	}
	s.rt.Command(w, r, "notice.retry", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, e := tx.Exec(ctx, `UPDATE provider_activity_notices SET state='PENDING',next_attempt=now(),attempts=0,generation=generation+1,decision='RETRY_REQUESTED'
 WHERE recipient_id=$1 AND event_id=$2 AND state='EXHAUSTED' AND generation=$3 AND generation<3 AND expires_at>clock_timestamp() AND notification_id IS NULL`, domainkit.ActorID(ctx), id, input.Generation)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("NOTICE_CHANGED", "No eligible undelivered notification for this account and generation.")
		}
		return domainkit.Change{Body: map[string]any{"id": id, "state": "PENDING", "generation": input.Generation + 1}, Audit: &audit.Event{Action: "notice.retry", TargetType: "notification", TargetID: id}}, nil
	})
}
