package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Mail only tells the recipient how to find the invitation. All access
// decisions use the verified account and current grant inside the app.
func (s *svc) sendStaffInvitations(ctx context.Context) error {
	if s.alerts == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (
		SELECT id FROM provider_staff WHERE state='INVITED' AND notification_id IS NULL
		AND notification_attempts<5 AND notify_after<=now() AND expires_at>now()
		ORDER BY notify_after LIMIT 10 FOR UPDATE SKIP LOCKED)
		UPDATE provider_staff g SET notification_attempts=notification_attempts+1, notify_after=now()+interval '1 minute'
		FROM due WHERE g.id=due.id RETURNING g.id,g.notification_recipient,g.notification_attempts`)
	if err != nil {
		return err
	}
	type invitation struct {
		ID, Recipient ids.ID
		Attempt       int
	}
	batch, err := pgx.CollectRows(rows, pgx.RowToStructByPos[invitation])
	if err != nil {
		return err
	}
	for _, task := range batch {
		var email string
		err = s.rt.Pool.QueryRow(ctx, `SELECT g.invitee_email FROM provider_staff g
			JOIN domain_accounts a ON a.id=g.invited_by AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
			WHERE g.id=$1 AND g.notification_attempts=$2 AND g.state='INVITED' AND g.expires_at>clock_timestamp()
			AND NOT EXISTS (SELECT FROM domain_accounts WHERE email=g.invitee_email AND status<>'ACTIVE')`, task.ID, task.Attempt).Scan(&email)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		const template = "artisan.staff_invitation"
		key := "staff-invite:" + task.ID.String()
		body := map[string]any{
			"recipient":    map[string]any{"recipient_domain": platform.DomainArtisan, "recipient_id": task.Recipient},
			"template_key": template, "channels": []string{"EMAIL"}, "variables": map[string]string{},
			"destinations": map[string]string{"email": email}, "caller_reference": key,
		}
		var out struct{ Data alertReceipt }
		if err = s.alerts.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/notifications", IdempotencyKey: key, Body: body}, &out); err != nil {
			continue
		}
		r := out.Data
		if r.ID.ValidateV7() != nil || r.Template != template || r.Ref != key || r.Recipient.ID != task.Recipient || r.Recipient.Domain != string(platform.DomainArtisan) || len(r.Deliveries)+len(r.Suppressed) == 0 {
			continue
		}
		_, err = s.rt.Pool.Exec(ctx, `UPDATE provider_staff SET notification_id=$2 WHERE id=$1 AND notification_attempts=$3 AND notification_id IS NULL`, task.ID, r.ID, task.Attempt)
		if err != nil {
			return err
		}
	}
	return nil
}
