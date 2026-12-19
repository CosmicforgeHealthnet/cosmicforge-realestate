package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"net/http"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func queueRequestAlerts(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	_, err := tx.Exec(ctx, `INSERT INTO artisan_request_alerts(request_id,recipient_id,urgent,expires_at)
 SELECT j.id,m.account_id,j.demand ? 'urgent',least((j.demand->>'deadline')::timestamptz,
 now()+CASE WHEN j.demand ? 'urgent' THEN interval '15 minutes' ELSE interval '1 day' END)
 FROM artisan_job_requests j JOIN artisan_services s ON s.id=j.service_id
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id AND m.membership='OWNER'
 JOIN domain_accounts a ON a.id=m.account_id AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 WHERE j.id=$1 ON CONFLICT DO NOTHING`, id)
	return err
}

type alertReceipt struct {
	ID        ids.ID `json:"notification_id"`
	Ref       string `json:"caller_reference"`
	Template  string `json:"template_key"`
	Recipient struct {
		Domain string `json:"recipient_domain"`
		ID     ids.ID `json:"recipient_id"`
	} `json:"recipient"`
	Deliveries []struct {
		Status string `json:"status"`
	} `json:"deliveries"`
	Suppressed []struct{} `json:"suppressed"`
}

// Request acceptance is not end-user delivery. Notification owns provider
// retries, preference suppression and delivery tracking.
func (s *svc) sendRequestAlerts(ctx context.Context) error {
	_, err := s.rt.Pool.Exec(ctx, `UPDATE artisan_request_alerts SET outcome=CASE WHEN expires_at<=now() THEN 'EXPIRED' ELSE 'EXHAUSTED' END
 WHERE (request_id,recipient_id) IN (SELECT request_id,recipient_id FROM artisan_request_alerts WHERE outcome IS NULL AND (expires_at<=now() OR (attempts>=5 AND next_attempt<=now()))
 ORDER BY expires_at,request_id,recipient_id LIMIT 100 FOR UPDATE SKIP LOCKED)`)
	if err != nil || s.alerts == nil {
		return err
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT request_id,recipient_id FROM artisan_request_alerts
 WHERE outcome IS NULL AND next_attempt<=now() AND expires_at>now() AND attempts<5 ORDER BY urgent DESC,next_attempt LIMIT 10 FOR UPDATE SKIP LOCKED)
 UPDATE artisan_request_alerts a SET attempts=attempts+1,next_attempt=now()+interval '60 seconds'
 FROM due d WHERE a.request_id=d.request_id AND a.recipient_id=d.recipient_id RETURNING a.request_id,a.recipient_id,a.urgent,a.attempts`)
	if err != nil {
		return err
	}
	type task struct {
		Job, Recipient ids.ID
		Urgent         bool
		Attempt        int
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[task])
	if err != nil {
		return err
	}
	for _, t := range tasks {
		var email string
		err = s.rt.Pool.QueryRow(ctx, `SELECT a.email FROM artisan_job_requests j JOIN artisan_services s ON s.id=j.service_id
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id AND m.membership='OWNER'
 JOIN domain_accounts a ON a.id=m.account_id AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 JOIN artisan_request_alerts r ON r.request_id=j.id AND r.recipient_id=a.id AND r.expires_at>clock_timestamp()
 WHERE j.id=$1 AND a.id=$2 AND j.state='OPEN' AND s.state='PUBLISHED' AND s.version=j.service_version`, t.Job, t.Recipient).Scan(&email)
		var notification *ids.ID
		outcome := "INACTIVE"
		if err == nil {
			template := "artisan.service_request"
			if t.Urgent {
				template = "artisan.urgent_request"
			}
			key := "job:" + t.Job.String() + ":" + t.Recipient.String()
			body := map[string]any{"recipient": map[string]any{"recipient_domain": platform.DomainArtisan, "recipient_id": t.Recipient}, "template_key": template, "channels": []string{"EMAIL", "PUSH"}, "variables": map[string]string{}, "destinations": map[string]string{"email": email}, "caller_reference": key}
			var out struct{ Data alertReceipt }
			if err = s.alerts.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/notifications", IdempotencyKey: key, Body: body}, &out); err != nil {
				continue
			}
			r := out.Data
			if r.ID.ValidateV7() != nil || r.Template != template || r.Ref != key || r.Recipient.ID != t.Recipient || r.Recipient.Domain != string(platform.DomainArtisan) {
				continue
			}
			notification = &r.ID
			if len(r.Deliveries) > 0 {
				outcome = "ACCEPTED"
			} else if len(r.Suppressed) > 0 {
				outcome = "SUPPRESSED"
			} else {
				continue
			}
		} else if err != pgx.ErrNoRows {
			return err
		}
		_, err = s.rt.Pool.Exec(ctx, "UPDATE artisan_request_alerts SET notification_id=$3,outcome=$4 WHERE request_id=$1 AND recipient_id=$2 AND attempts=$5 AND outcome IS NULL", t.Job, t.Recipient, notification, outcome, t.Attempt)
		if err != nil {
			return err
		}
	}
	return nil
}

// Poll only accepted requests. A SENT result is the channel provider's
// acknowledgement, not evidence that a person opened a message.
func (s *svc) checkRequestAlerts(ctx context.Context) error {
	if s.alerts == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (SELECT notification_id FROM artisan_request_alerts WHERE outcome='ACCEPTED' AND delivery_state IS NULL AND check_after<=now() ORDER BY check_after LIMIT 10 FOR UPDATE SKIP LOCKED)
 UPDATE artisan_request_alerts a SET check_after=now()+interval '60 seconds'
 FROM due d WHERE a.notification_id=d.notification_id RETURNING a.notification_id,a.request_id,a.recipient_id,a.urgent,a.expires_at<now()-interval '1 day'`)
	if err != nil {
		return err
	}
	type task struct {
		ID, Job, Recipient ids.ID
		Urgent, Timeout    bool
	}
	batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[task])
	if err != nil {
		return err
	}
	for _, t := range batch {
		state := "UNKNOWN"
		if !t.Timeout {
			var out struct{ Data alertReceipt }
			if err = s.alerts.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/notifications/" + t.ID.String()}, &out); err != nil {
				continue
			}
			r := out.Data
			template := "artisan.service_request"
			if t.Urgent {
				template = "artisan.urgent_request"
			}
			if r.ID != t.ID || r.Template != template || r.Ref != "job:"+t.Job.String()+":"+t.Recipient.String() || r.Recipient.ID != t.Recipient || r.Recipient.Domain != string(platform.DomainArtisan) {
				continue
			}
			sent, failed := 0, 0
			for _, d := range r.Deliveries {
				switch d.Status {
				case "SENT":
					sent++
				case "FAILED_FINAL":
					failed++
				}
			}
			if sent+failed != len(r.Deliveries) || len(r.Deliveries) == 0 {
				continue
			}
			switch {
			case failed == 0:
				state = "SENT"
			case sent == 0:
				state = "FAILED_FINAL"
			default:
				state = "PARTIAL"
			}
		}
		if _, err = s.rt.Pool.Exec(ctx, "UPDATE artisan_request_alerts SET delivery_state=$2 WHERE notification_id=$1 AND delivery_state IS NULL", t.ID, state); err != nil {
			return err
		}
	}
	return nil
}

func (s *svc) alertStatus(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("scope") == "activity" {
		s.noticeStatus(w, r)
		return
	}
	ctx := r.Context()
	type alert struct {
		Job     ids.ID    `json:"request_id"`
		Urgent  bool      `json:"urgent"`
		Created time.Time `json:"created_at"`
		State   string    `json:"state"`
	}
	rows, err := s.rt.Pool.Query(ctx, `SELECT a.request_id,a.urgent,j.created_at,coalesce(a.delivery_state,a.outcome,CASE WHEN a.expires_at<=now() THEN 'EXPIRED' ELSE 'PENDING' END)
 FROM artisan_request_alerts a JOIN artisan_job_requests j ON j.id=a.request_id
 JOIN artisan_services s ON s.id=j.service_id JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id AND m.account_id=a.recipient_id AND m.membership='OWNER'
 WHERE a.recipient_id=$1 ORDER BY j.created_at DESC LIMIT 50`, domainkit.ActorID(ctx))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[alert])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"items": list})
}
