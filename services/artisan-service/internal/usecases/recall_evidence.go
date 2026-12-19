package usecases

import (
	"context"
	"errors"
	"net/http"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) syncRecallEvidence(ctx context.Context) error {
	if s.rt.Media == nil {
		return nil
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (
 SELECT e.recall_id,e.media_id FROM vendor_recall_evidence e JOIN vendor_recall_cases c ON c.id=e.recall_id
 WHERE e.released_at IS NULL AND (e.retained_at IS NULL OR c.state='CLEARED') AND e.due_at<=clock_timestamp()
 ORDER BY e.due_at,e.recall_id,e.media_id LIMIT 20 FOR UPDATE OF e SKIP LOCKED)
 UPDATE vendor_recall_evidence e SET due_at=clock_timestamp()+interval '60 seconds',attempts=attempts+1
 FROM due WHERE e.recall_id=due.recall_id AND e.media_id=due.media_id
 RETURNING e.recall_id,e.media_id,CASE WHEN e.retained_at IS NULL THEN 'PLACE' ELSE 'RELEASE' END`)
	if err != nil {
		return err
	}
	type task struct {
		Case, Media ids.ID
		Action      string
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[task])
	if err != nil {
		return err
	}
	var joined error
	for _, job := range tasks {
		var reply struct {
			Data struct {
				Case   ids.ID `json:"case_id"`
				Action string `json:"action"`
				Media  ids.ID `json:"media_id"`
			}
		}
		err = s.rt.Media.Do(ctx, httpx.Request{Method: http.MethodPost,
			Path:           "/internal/v1/media/" + job.Media.String() + "/case-holds",
			Body:           map[string]any{"case_id": job.Case, "action": job.Action},
			IdempotencyKey: "recall:" + job.Case.String() + ":" + job.Media.String() + ":" + job.Action}, &reply)
		if err == nil && (reply.Data.Case != job.Case || reply.Data.Action != job.Action || reply.Data.Media != job.Media) {
			err = errors.New("mismatched recall hold receipt")
		}
		if err == nil {
			_, err = s.rt.Pool.Exec(ctx, `UPDATE vendor_recall_evidence SET
 retained_at=coalesce(retained_at,clock_timestamp()),due_at=clock_timestamp(),
 released_at=CASE WHEN $3='RELEASE' THEN clock_timestamp() ELSE released_at END
 WHERE recall_id=$1 AND media_id=$2 AND released_at IS NULL AND (retained_at IS NULL)=($3='PLACE')`, job.Case, job.Media, job.Action)
		}
		joined = errors.Join(joined, err)
	}
	return joined
}
