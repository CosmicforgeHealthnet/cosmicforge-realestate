package workers

import (
	"context"

	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/notification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Recheck before every attempt. A stale request is consumed and audited
// atomically. A database failure is retryable and never authorizes delivery.
func (w *Notifications) suppressApproval(ctx context.Context, event events.Envelope, r notification.SendRequest) (bool, error) {
	if !businesshttp.ApprovalNotice(r) {
		return false, nil
	}
	var allowed bool
	opts := database.TxOptions{TxOptions: pgx.TxOptions{IsoLevel: pgx.RepeatableRead}}
	err := database.WithTx(ctx, w.Pool, opts, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		allowed, err = businesshttp.ApprovalNoticeAllowed(ctx, tx, r, event.OccurredAt)
		if err != nil || allowed {
			return err
		}
		fresh, err := events.MarkProcessed(ctx, tx, NotificationConsumer, event)
		if err != nil || !fresh {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO security_events(id,account_id,event_type,target_id,context) VALUES($1,$2,'APPROVAL_NOTIFICATION_SUPPRESSED',$3,'{"reason":"APPROVAL_OR_RECIPIENT_NO_LONGER_CURRENT"}')`, ids.New(), r.Recipient.ID, event.AggregateID)
		return err
	})
	return !allowed, err
}
