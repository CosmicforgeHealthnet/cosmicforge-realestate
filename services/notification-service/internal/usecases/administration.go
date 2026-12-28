package usecases

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/notification-service/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// AdministrationReason says why an administrator acted.
type AdministrationReason struct {
	Reason string `json:"reason"`
}

func administrator(p Principal, in AdministrationReason) error {
	if p.Service != platform.AdminService || p.ActorDomain != string(platform.DomainAdmin) || p.ActorID.IsZero() {
		return apperrors.PermissionDenied("Only a named administrator may do this.")
	}
	if len(in.Reason) < 5 || len(in.Reason) > 1000 {
		return apperrors.InvalidRequest("A reason of 5 to 1000 characters is required.")
	}
	return nil
}

// Administered is what an administrative action changed.
type Administered struct {
	ID     ids.ID `json:"id"`
	Status string `json:"status"`
}

// RetryDeliveryTx queues a finally failed delivery once more. Its text is kept
// only for a while, and a message that has expired is never sent late.
func (s *Service) RetryDeliveryTx(ctx context.Context, tx pgx.Tx, p Principal, id ids.ID, in AdministrationReason) (Administered, error) {
	if err := administrator(p, in); err != nil {
		return Administered{}, err
	}
	var status string
	var live bool
	err := tx.QueryRow(ctx, `SELECT status,body<>'' AND expires_at>$2 FROM notification_deliveries WHERE delivery_id=$1 FOR UPDATE`, id, s.now()).Scan(&status, &live)
	if errors.Is(err, pgx.ErrNoRows) {
		return Administered{}, apperrors.NotFound("DELIVERY_NOT_FOUND", "There is no such delivery.")
	}
	if err != nil {
		return Administered{}, err
	}
	if status != string(domain.StatusFailedFinal) || !live {
		return Administered{}, apperrors.Conflict("DELIVERY_NOT_RETRYABLE", "Only a failed message that is still valid can be sent again.")
	}
	if _, err = tx.Exec(ctx, `UPDATE notification_deliveries SET status='QUEUED',max_attempts=attempts+1,next_attempt_at=$2,failed_at=NULL,lease_owner=NULL,lease_expires_at=NULL,updated_at=$2 WHERE delivery_id=$1`, id, s.now()); err != nil {
		return Administered{}, err
	}
	_, err = s.audit.Record(ctx, tx, audit.Event{Action: "notification.delivery_retried", TargetType: "notification_delivery", TargetID: id, Metadata: map[string]any{"reason": in.Reason}})
	return Administered{id, string(domain.StatusQueued)}, err
}

// RetireTemplateTx withdraws one version. The version before it is used again;
// the last one in use cannot be retired, or its messages would stop.
func (s *Service) RetireTemplateTx(ctx context.Context, tx pgx.Tx, p Principal, id ids.ID, in AdministrationReason) (Administered, error) {
	if err := administrator(p, in); err != nil {
		return Administered{}, err
	}
	var key, locale string
	err := tx.QueryRow(ctx, `SELECT template_key,locale FROM notification_templates WHERE template_id=$1`, id).Scan(&key, &locale)
	if errors.Is(err, pgx.ErrNoRows) {
		return Administered{}, apperrors.NotFound(domain.CodeTemplateNotFound, "Template not found.")
	}
	if err != nil {
		return Administered{}, err
	}
	rows, err := tx.Query(ctx, `SELECT template_id FROM notification_templates WHERE template_key=$1 AND locale=$2 AND status='ACTIVE' ORDER BY template_id FOR UPDATE`, key, locale)
	if err != nil {
		return Administered{}, err
	}
	active, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
	if err != nil {
		return Administered{}, err
	}
	found := false
	for _, a := range active {
		found = found || a == id
	}
	if !found || len(active) < 2 {
		return Administered{}, apperrors.Conflict("TEMPLATE_NOT_RETIRABLE", "Publish another version before you retire the one in use.")
	}
	if _, err = tx.Exec(ctx, `UPDATE notification_templates SET status='RETIRED' WHERE template_id=$1`, id); err != nil {
		return Administered{}, err
	}
	_, err = s.audit.Record(ctx, tx, audit.Event{Action: "notification.template_retired", TargetType: "notification_template", TargetID: id, Metadata: map[string]any{"reason": in.Reason, "template_key": key, "locale": locale}})
	return Administered{id, "RETIRED"}, err
}
