package usecases

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/notification-service/internal/channels"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// What happened to one report.
const (
	ReceiptApplied   = "APPLIED"
	ReceiptRecorded  = "RECORDED" // a later stage was already known
	ReceiptDuplicate = "DUPLICATE"
	ReceiptIgnored   = "IGNORED"
)

const (
	softBounces       = 2
	softBounceWindow  = 7 * 24 * time.Hour
	receiptRetention  = 30 * 24 * time.Hour
	SuppressedAddress = "ADDRESS_SUPPRESSED"
)

// receiptOrder lists the stages from weakest to strongest. Reports can arrive
// in any order, and an earlier stage never replaces a later one.
var receiptOrder = []string{"NONE", "DELAYED", "DELIVERED", "READ", "FAILED", "BOUNCED", "COMPLAINED"}

// Receipt records an authenticated provider report. A message that this
// database does not know belongs to another environment of the same account.
func (s *Service) Receipt(ctx context.Context, provider string, in channels.Receipt) (string, error) {
	if in.Status == "" {
		return ReceiptIgnored, nil
	}
	result := ReceiptIgnored
	err := database.WithTx(ctx, s.db, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var id ids.ID
		var address, known string
		err := tx.QueryRow(ctx, `SELECT delivery_id,lower(destination),receipt_status FROM notification_deliveries
 WHERE provider=$1 AND channel='EMAIL' AND (provider_message_id=$2 OR delivery_id=$3) ORDER BY provider_message_id=$2 DESC NULLS LAST LIMIT 1 FOR UPDATE`,
			provider, in.ProviderMessageID, in.DeliveryID).Scan(&id, &address, &known)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		now := s.now()
		tag, err := tx.Exec(ctx, `INSERT INTO delivery_receipts(provider,event_id,delivery_id,event_type,receipt_status,permanent,occurred_at,received_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`, provider, in.EventID, id, in.Type, in.Status, in.Permanent, in.At, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			result = ReceiptDuplicate
			return nil
		}
		result = ReceiptRecorded
		if slices.Index(receiptOrder, in.Status) > slices.Index(receiptOrder, known) {
			if _, err = tx.Exec(ctx, `UPDATE notification_deliveries SET receipt_status=$2,receipt_at=$3 WHERE delivery_id=$1`, id, in.Status, in.At); err != nil {
				return err
			}
			result = ReceiptApplied
		}
		return s.suppress(ctx, tx, id, address, in, now)
	})
	return result, err
}

// suppress keeps the list of addresses that get no optional mail. Codes and
// security notices are always tried.
func (s *Service) suppress(ctx context.Context, tx pgx.Tx, id ids.ID, address string, in channels.Receipt, now time.Time) error {
	reason := ""
	switch {
	case in.Status == "COMPLAINED":
		reason = "COMPLAINED"
	case in.Status == "BOUNCED" && in.Permanent:
		reason = "BOUNCED"
	case in.Status == "BOUNCED":
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(DISTINCT r.delivery_id) FROM delivery_receipts r JOIN notification_deliveries d USING(delivery_id)
 WHERE r.receipt_status='BOUNCED' AND lower(d.destination)=$1 AND r.received_at>$2`, address, now.Add(-softBounceWindow)).Scan(&n); err != nil {
			return err
		}
		if n >= softBounces {
			reason = "BOUNCED"
		}
	case in.Status == "DELIVERED":
		// The mailbox works again. A complaint stays: that was the person's choice.
		tag, err := tx.Exec(ctx, `DELETE FROM email_suppressions WHERE address=$1 AND reason='BOUNCED' AND created_at<$2`, address, in.At)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return s.suppressionAudit(ctx, tx, "notification.email_released", id, "DELIVERED")
	}
	if reason == "" {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO email_suppressions(address,reason,delivery_id,created_at) VALUES($1,$2,$3,$4)
 ON CONFLICT(address) DO UPDATE SET reason=excluded.reason,delivery_id=excluded.delivery_id,created_at=excluded.created_at
 WHERE email_suppressions.reason='BOUNCED'`, address, reason, id, now); err != nil {
		return err
	}
	return s.suppressionAudit(ctx, tx, "notification.email_suppressed", id, reason)
}

func (s *Service) suppressionAudit(ctx context.Context, tx pgx.Tx, action string, id ids.ID, reason string) error {
	_, err := s.audit.Record(ctx, tx, audit.Event{Action: action, ActorType: audit.ActorSystem, TargetType: "notification_delivery", TargetID: id,
		Metadata: map[string]any{"reason": reason}})
	return err
}

func (s *Service) emailSuppressed(ctx context.Context, tx pgx.Tx, address string) (bool, error) {
	var found bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM email_suppressions WHERE address=$1)`, strings.ToLower(address)).Scan(&found)
	return found, err
}

// releaseEmail ends the suppression of a person's own addresses. Turning email
// on in the settings is a new decision to receive it.
func (s *Service) releaseEmail(ctx context.Context, tx pgx.Tx, r Recipient) error {
	_, err := tx.Exec(ctx, `DELETE FROM email_suppressions WHERE address IN (SELECT lower(d.destination) FROM notification_requests n
 JOIN notification_deliveries d USING(notification_id) WHERE n.recipient_domain=$1 AND n.recipient_id=$2 AND d.channel='EMAIL')`, string(r.Domain), r.ID)
	return err
}

// PurgeReceipts forgets old reports. The newest stage stays on the delivery.
func (s *Service) PurgeReceipts(ctx context.Context) (int64, error) {
	tag, err := s.db.Exec(ctx, `DELETE FROM delivery_receipts WHERE received_at<$1`, s.now().Add(-receiptRetention))
	return tag.RowsAffected(), err
}

// Now is the service's clock, for the age check of a signed report.
func (s *Service) Now() time.Time { return s.now() }
