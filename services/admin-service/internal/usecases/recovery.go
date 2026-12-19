package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

const recoveryPath = "/internal/v1/vendor-artisan/reconciliation/"

func (s *svc) inspectFailure(ctx context.Context, id ids.ID) (domainkit.OutboxObservation, error) {
	var response struct{ Data domainkit.OutboxObservation }
	c := s.deps.Subjects[platform.ArtisanService]
	if c == nil {
		return response.Data, apperrors.Unavailable("Provider unavailable.")
	}
	if e := c.Do(ctx, httpx.Request{Method: "GET", Path: recoveryPath + id.String()}, &response); e != nil {
		return response.Data, httpx.ToAppError(e)
	}
	if response.Data.Event != id || response.Data.Type == "" {
		return response.Data, apperrors.Unavailable("Event readback mismatch.")
	}
	return response.Data, nil
}

func (s *svc) workerObservations(w http.ResponseWriter, r *http.Request) {
	upstream := s.deps.Subjects[platform.ArtisanService]
	if upstream == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Provider unavailable."))
		return
	}
	var env struct {
		Data struct {
			Items []domainkit.SweepObservation `json:"items"`
		}
	}
	if e := upstream.Do(r.Context(), httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/worker-observations"}, &env); e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	if env.Data.Items == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Worker observations unavailable."))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, env.Data)
}

func (s *svc) replayStatus(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r, "id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	obs, e := s.inspectFailure(r.Context(), id)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var history json.RawMessage
	e = s.rt.Pool.QueryRow(r.Context(), `SELECT coalesce(jsonb_agg(x ORDER BY created_at DESC),'[]') FROM
  (SELECT id,state,reason_code,created_at,decided_at,confirmed_at,tries FROM admin_provider_replays WHERE event_id=$1 ORDER BY created_at DESC LIMIT 20) x`, id).Scan(&history)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"event": obs, "commands": history})
}

func (s *svc) proposeReplay(w http.ResponseWriter, r *http.Request) {
	event, e := pathID(r, "id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Reason string    `json:"reason_code"`
		Failed time.Time `json:"dead_at"`
	}
	var observed domainkit.OutboxObservation
	pre := func(ctx context.Context) error {
		if in.Reason != "BROKER_RECOVERED" && in.Reason != "CONTRACT_REPAIRED" && in.Reason != "ACL_RESTORED" {
			return apperrors.InvalidRequest("Specify the corrected failure.")
		}
		var err error
		observed, err = s.inspectFailure(ctx, event)
		if err != nil {
			return err
		}
		if observed.State != "DEAD" || observed.Failure == nil || !observed.Failure.Equal(in.Failed) || observed.Attempts < 1 {
			return apperrors.Conflict("FAILURE_CHANGED", "Refresh the event failure.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "replay.propose", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO admin_provider_replays(id,event_id,dead_at,attempts,reason_code,maker) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, id, event, in.Failed, observed.Attempts, in.Reason, domainkit.ActorID(ctx))
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("ALREADY_PROPOSED", "An existing proposal covers this failure.")
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "state": "PROPOSED"}, Audit: &audit.Event{Action: "provider.replay_proposed", TargetType: "replay", TargetID: id, Metadata: map[string]any{"event_id": event, "reason_code": in.Reason}}}, nil
	})
}

func (s *svc) decideReplay(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r, "id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Approve *bool `json:"approve"`
	}
	pre := func(ctx context.Context) error {
		if in.Approve == nil {
			return apperrors.InvalidRequest("Choose whether to replay this event.")
		}
		return s.stepUp(ctx, r)
	}
	s.rt.CommandWithPre(w, r, "replay.decide", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var state string
		err := tx.QueryRow(ctx, `UPDATE admin_provider_replays SET state=CASE WHEN $3 THEN 'QUEUED' ELSE 'REJECTED' END,
   checker=$2,decided_at=now(),next_attempt=CASE WHEN $3 THEN now() END
   WHERE id=$1 AND maker<>$2 AND state='PROPOSED' AND (NOT $3 OR created_at>now()-interval '24 hours')
   RETURNING state`, id, domainkit.ActorID(ctx), *in.Approve).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.Conflict("REPLAY_CHANGED", "Check proposal age, status and independent reviewer.")
		}
		return domainkit.Change{Body: map[string]any{"id": id, "state": state}, Audit: &audit.Event{Action: "provider.replay_decided", TargetType: "replay", TargetID: id, Changes: map[string]any{"state": state}}}, err
	})
}

// Reconcile the original command before retrying. Never manufacture a new
// event or replay the business action that produced it.
func (s *svc) sendReplays(ctx context.Context) error {
	c := s.deps.Subjects[platform.ArtisanService]
	if c == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM admin_provider_replays WHERE state='QUEUED' AND next_attempt<=now() ORDER BY next_attempt,id LIMIT 10 FOR UPDATE SKIP LOCKED)
 UPDATE admin_provider_replays r SET tries=tries+1,next_attempt=now()+least(60,tries+1)*interval '1 minute'
 FROM due WHERE r.id=due.id RETURNING r.id,event_id,dead_at,attempts,reason_code,maker,checker,tries`)
	if e != nil {
		return e
	}
	type task struct {
		Decision domainkit.ReplayDecision
		Tries    int
	}
	tasks, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (task, error) {
		var t task
		d := &t.Decision
		err := row.Scan(&d.Command, &d.Event, &d.Failure, &d.Attempts, &d.Reason, &d.Maker, &d.Checker, &t.Tries)
		return t, err
	})
	if e != nil {
		return e
	}
	var problems error
	for _, task := range tasks {
		d := task.Decision
		var result struct{ Data domainkit.ReplayReceipt }
		bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
		if task.Tries > 1 {
			e = c.Do(bounded, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/commands/" + d.Command.String()}, &result)
		}
		if task.Tries == 1 || e != nil || result.Data.State == "" {
			e = c.Do(bounded, httpx.Request{Method: "POST", Path: recoveryPath + d.Event.String() + "/replay", Body: d, IdempotencyKey: "requeue:" + d.Command.String()}, &result)
		}
		cancel()
		if e == nil {
			got := result.Data.Decision
			got.Failure = got.Failure.UTC()
			d.Failure = d.Failure.UTC()
			if result.Data.State != "REQUEUED" || got != d {
				e = apperrors.Unavailable("Replay receipt did not match.")
			}
		}
		if e != nil {
			problems = errors.Join(problems, e)
			if task.Tries < 10 {
				continue
			}
		}
		_, err := s.rt.Pool.Exec(ctx, `UPDATE admin_provider_replays SET state=CASE WHEN $2 THEN 'CONFIRMED' ELSE 'BLOCKED' END,
   confirmed_at=CASE WHEN $2 THEN now() END,next_attempt=NULL WHERE id=$1 AND state='QUEUED' AND tries=$3`, d.Command, e == nil, task.Tries)
		problems = errors.Join(problems, err)
	}
	return problems
}
