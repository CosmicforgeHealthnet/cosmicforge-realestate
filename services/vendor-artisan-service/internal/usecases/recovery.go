package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func (s *svc) recoveryRead(command bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		var body any
		if command {
			var d domainkit.ReplayDecision
			err = s.rt.Pool.QueryRow(r.Context(), `SELECT command_id,event_id,dead_at,attempts,reason_code,maker,checker FROM provider_replay_receipts WHERE command_id=$1`, id).Scan(&d.Command, &d.Event, &d.Failure, &d.Attempts, &d.Reason, &d.Maker, &d.Checker)
			body = domainkit.ReplayReceipt{Decision: d, State: "REQUEUED"}
		} else {
			var o domainkit.OutboxObservation
			err = s.rt.Pool.QueryRow(r.Context(), `SELECT event_id,event_type,attempts,dead_at,CASE
    WHEN published_at IS NOT NULL THEN 'PUBLISHED' WHEN dead_at IS NOT NULL THEN 'DEAD'
    WHEN lease_expires_at>now() THEN 'LEASED' ELSE 'PENDING' END
   FROM outbox_events WHERE event_id=$1 AND producer=$2`, id, string(platform.ArtisanService)).Scan(&o.Event, &o.Type, &o.Attempts, &o.Failure, &o.State)
			body = o
		}
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.NotFound("RECOVERY_NOT_FOUND", "No matching record.")
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		domainkit.Data(w, 200, body)
	}
}

func (s *svc) recoverEvent(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in domainkit.ReplayDecision
	s.rt.Command(w, r, "provider.recovery", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !in.Valid() || in.Event != id || !in.Failure.Equal(in.Failure.UTC().Truncate(time.Microsecond)) {
			return domainkit.Change{}, apperrors.InvalidRequest("Use the approved decision and exact failure.")
		}
		conflict := apperrors.Conflict("REPLAY_CHANGED", "Check the command receipt and current failure.")
		tag, e := tx.Exec(ctx, `INSERT INTO provider_replay_receipts(command_id,event_id,dead_at,attempts,reason_code,maker,checker)
    VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, in.Command, id, in.Failure, in.Attempts, in.Reason, in.Maker, in.Checker)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, conflict
		}
		tag, e = tx.Exec(ctx, `UPDATE outbox_events SET attempts=0,dead_at=NULL,next_attempt_at=now(),lease_owner=NULL,lease_expires_at=NULL,last_error=NULL
   WHERE event_id=$1 AND producer=$2 AND dead_at=$3 AND attempts=$4 AND published_at IS NULL
   AND (lease_expires_at IS NULL OR lease_expires_at<=now())`, id, string(platform.ArtisanService), in.Failure, in.Attempts)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, conflict
		}
		return domainkit.Change{Body: domainkit.ReplayReceipt{Decision: in, State: "REQUEUED"}, Audit: &audit.Event{Action: "provider.outbox_requeued", TargetType: "outbox_event", TargetID: id, Metadata: map[string]any{"command_id": in.Command, "reason_code": in.Reason, "attempts": in.Attempts}}}, nil
	})
}
