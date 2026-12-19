package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

// A case can be escalated before a supervisor is available. Additional
// recipients must hold the role and a confirmed factor and cannot be makers.
const independentSupervisor = `a.status='ACTIVE' AND 'SUPERVISOR'=ANY(a.roles)
 AND EXISTS(SELECT FROM admin_mfa f WHERE f.account_id=a.id AND f.confirmed_at IS NOT NULL)
 AND a.id IS DISTINCT FROM c.assignee_id AND a.id IS DISTINCT FROM c.proposed_by`

func (s *svc) escalateProviderCases(ctx context.Context) error {
	err := database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, providerTriage+`
  INSERT INTO admin_provider_escalations(case_id,opened_version,due_at)
  SELECT c.id,c.version,c.due_at FROM timed c JOIN review_cases base ON base.id=c.id AND base.version=c.version
  WHERE c.state NOT IN ('DECIDED','WITHDRAWN') AND now()>c.due_at
  AND NOT EXISTS(SELECT FROM admin_provider_escalations x WHERE x.case_id=c.id)
  ORDER BY c.due_at,c.id LIMIT 50 FOR UPDATE OF base SKIP LOCKED
  ON CONFLICT(case_id) DO NOTHING RETURNING case_id,opened_version`)
		if e != nil {
			return e
		}
		type scope struct {
			Case    ids.ID
			Version int64
		}
		alerts, e := pgx.CollectRows(rows, pgx.RowToStructByPos[scope])
		if e != nil {
			return e
		}
		for _, alert := range alerts {
			ev, e := s.escalationEvent(ctx, alert.Case, alert.Version, "OPEN")
			if e != nil {
				return e
			}
			if e = s.rt.Outbox.Add(ctx, tx, ev); e != nil {
				return e
			}
		}
		rows, e = tx.Query(ctx, `SELECT c.id,a.id FROM admin_provider_escalations x JOIN review_cases c ON c.id=x.case_id
  JOIN domain_accounts a ON `+independentSupervisor+`
  WHERE x.acknowledged_at IS NULL AND c.state NOT IN ('DECIDED','WITHDRAWN') AND
  NOT EXISTS(SELECT FROM admin_provider_alerts n WHERE n.case_id=c.id AND n.recipient_id=a.id)
  ORDER BY x.due_at,c.id,a.id LIMIT 100`)
		if e != nil {
			return e
		}
		type target struct{ Case, Recipient ids.ID }
		targets, e := pgx.CollectRows(rows, pgx.RowToStructByPos[target])
		if e != nil {
			return e
		}
		for _, n := range targets {
			if _, e = tx.Exec(ctx, "INSERT INTO admin_provider_alerts(id,case_id,recipient_id) VALUES($1,$2,$3) ON CONFLICT(case_id,recipient_id) DO NOTHING", ids.New(), n.Case, n.Recipient); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.sendProviderEscalations(ctx)
}

func (s *svc) escalationEvent(ctx context.Context, id ids.ID, version int64, state string) (events.Envelope, error) {
	return s.rt.Event(ctx, "admin.provider_escalation.changed.v1", "review_case", id, map[string]any{"case_id": id, "version": version, "state": state})
}

func (s *svc) sendProviderEscalations(ctx context.Context) error {
	_, e := s.rt.Pool.Exec(ctx, `UPDATE admin_provider_alerts n SET next_attempt=NULL,
 state=CASE WHEN n.state='ACCEPTED' THEN 'UNKNOWN' WHEN n.attempts>=6 THEN 'EXHAUSTED' ELSE 'INACTIVE' END
 WHERE (n.state='ACCEPTED' AND n.polls>=30 AND n.next_attempt<=now()) OR (n.state='PENDING' AND
 ((n.attempts>=6 AND n.next_attempt<=now()) OR NOT EXISTS(
  SELECT FROM review_cases c JOIN admin_provider_escalations x ON x.case_id=c.id
  JOIN domain_accounts a ON a.id=n.recipient_id AND `+independentSupervisor+`
  WHERE c.id=n.case_id AND c.state NOT IN ('DECIDED','WITHDRAWN') AND x.acknowledged_at IS NULL)))`)
	if e != nil || s.deps.Notifications == nil {
		return e
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM admin_provider_alerts WHERE next_attempt<=now()
 ORDER BY next_attempt,id LIMIT 10 FOR UPDATE SKIP LOCKED)
 UPDATE admin_provider_alerts n SET next_attempt=now()+CASE WHEN n.state='PENDING' THEN interval '1 minute'*power(2,n.attempts)
 ELSE interval '1 minute' END,attempts=attempts+(n.state='PENDING')::int,polls=polls+(n.state='ACCEPTED')::int
 FROM due WHERE n.id=due.id RETURNING n.id,n.recipient_id,n.notification_id,n.state,n.attempts,n.polls`)
	if e != nil {
		return e
	}
	type lease struct {
		ID, Recipient   ids.ID
		Previous        *ids.ID
		State           string
		Attempts, Polls int
	}
	leased, e := pgx.CollectRows(rows, pgx.RowToStructByPos[lease])
	if e != nil {
		return e
	}
	for _, task := range leased {
		if task.Previous == nil {
			var current bool
			e = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM admin_provider_alerts n
   JOIN review_cases c ON c.id=n.case_id JOIN admin_provider_escalations x ON x.case_id=c.id
   JOIN domain_accounts a ON a.id=n.recipient_id AND `+independentSupervisor+`
   WHERE n.id=$1 AND n.state='PENDING' AND n.attempts=$2 AND x.acknowledged_at IS NULL AND c.state NOT IN ('DECIDED','WITHDRAWN'))`, task.ID, task.Attempts).Scan(&current)
			if e != nil {
				return e
			}
			if !current {
				continue
			}
		}
		state, id := domainkit.PushReceipt(requestcontext.WithRequestID(ctx, ids.New().String()), s.deps.Notifications, platform.AdminService, task.Recipient, "case-alert:"+task.ID.String(), "admin.provider_escalation", "TRANSACTIONAL", task.Previous)
		if state == "" {
			continue
		}
		_, e = s.rt.Pool.Exec(ctx, `UPDATE admin_provider_alerts SET state=$5,notification_id=$6,
  next_attempt=CASE WHEN state='PENDING' AND $5='ACCEPTED' THEN now() WHEN $5='ACCEPTED' THEN next_attempt END
  WHERE id=$1 AND state=$2 AND attempts=$3 AND polls=$4`, task.ID, task.State, task.Attempts, task.Polls, state, id)
		if e != nil {
			return e
		}
	}
	return nil
}

func (s *svc) listEscalations(w http.ResponseWriter, r *http.Request) {
	var before *ids.ID
	if raw := r.URL.Query().Get("before"); raw != "" {
		id, e := ids.ParseV7(raw)
		if e != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid case cursor."))
			return
		}
		before = &id
	}
	rows, e := s.rt.Pool.Query(r.Context(), providerTriage+`
 SELECT jsonb_build_object('case_id',c.id,'version',c.version,'queue',c.queue,'severity',c.severity,'case_state',c.state,
 'opened_at',x.opened_at,'due_at',x.due_at,'acknowledged_at',x.acknowledged_at,'delivery',n.state,
 'state',CASE WHEN c.state IN ('DECIDED','WITHDRAWN') THEN 'RESOLVED' WHEN x.acknowledged_at IS NULL THEN 'OPEN' ELSE 'ACKNOWLEDGED' END)
 FROM timed c JOIN admin_provider_escalations x ON x.case_id=c.id JOIN domain_accounts a ON a.id=$1 AND `+independentSupervisor+`
 LEFT JOIN admin_provider_alerts n ON n.case_id=c.id AND n.recipient_id=a.id
 WHERE ($2::uuid IS NULL OR c.id<$2) ORDER BY c.id DESC LIMIT 50`, domainkit.ActorID(r.Context()), before)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"items": list})
}

func (s *svc) acknowledgeEscalation(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r, "id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Version int64 `json:"version"`
	}
	s.rt.Command(w, r, "admin.escalation.acknowledge", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var version int64
		err := tx.QueryRow(ctx, `SELECT c.version FROM review_cases c JOIN admin_provider_escalations x ON x.case_id=c.id
   JOIN domain_accounts a ON a.id=$2 AND `+independentSupervisor+`
   WHERE c.id=$1 AND c.version=$3 AND c.state NOT IN ('DECIDED','WITHDRAWN') AND x.acknowledged_at IS NULL
   FOR UPDATE OF c,x FOR SHARE OF a`, id, actor, input.Version).Scan(&version)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.Conflict("ESCALATION_CHANGED", "Refresh the escalation and case assignment.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if _, err = s.verifyCode(ctx, tx, actor, r.Header.Get(HeaderMFA), true); err != nil {
			return domainkit.Change{}, err
		}
		_, err = tx.Exec(ctx, "UPDATE admin_provider_escalations SET acknowledged_at=now(),acknowledged_by=$2,acknowledged_version=$3 WHERE case_id=$1", id, actor, version)
		if err != nil {
			return domainkit.Change{}, err
		}
		ev, err := s.escalationEvent(ctx, id, version, "ACKNOWLEDGED")
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: map[string]any{"case_id": id, "version": version, "state": "ACKNOWLEDGED"}, Audit: &audit.Event{Action: "provider.escalation_acknowledged", TargetType: "review_case", TargetID: id}, Events: []events.Envelope{ev}}, nil
	})
}

// Count cases by their intake date and report current decision and delivery
// state. No claimant, reviewer, source reference or evidence is projected.
func (s *svc) providerQueueReport(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, a := time.Parse(time.RFC3339, q.Get("from"))
	until, b := time.Parse(time.RFC3339, q.Get("until"))
	if a != nil || b != nil || !from.Before(until) || until.Sub(from) > 93*24*time.Hour {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a positive intake interval up to 93 days."))
		return
	}
	rows, e := s.rt.Pool.Query(r.Context(), providerTriage+`
 SELECT jsonb_build_object('queue',c.queue,'severity',CASE WHEN c.severity='URGENT' THEN 'URGENT' ELSE 'STANDARD' END,
 'received',count(*),'claimed',count(c.assignee_id),'awaiting_decision',count(*) FILTER(WHERE c.state='PROPOSED'),
 'overdue',count(*) FILTER(WHERE c.state NOT IN ('DECIDED','WITHDRAWN') AND now()>c.due_at),
 'escalated',count(x.opened_at),'acknowledged',count(x.acknowledged_at),
 'decided',count(*) FILTER(WHERE c.state='DECIDED'),'withdrawn',count(*) FILTER(WHERE c.state='WITHDRAWN'),
 'late_decisions',count(*) FILTER(WHERE c.decided_at>c.due_at),'enforcement_due',count(d.case_id) FILTER(WHERE d.confirmed_at IS NULL),
 'enforcement_confirmed',count(d.confirmed_at),'alerted',count(*) FILTER(WHERE EXISTS(SELECT FROM admin_provider_alerts n WHERE n.case_id=c.id AND n.state IN ('SENT','PARTIAL'))))
 FROM timed c LEFT JOIN admin_provider_escalations x ON x.case_id=c.id LEFT JOIN admin_provider_enforcement d ON d.case_id=c.id
 WHERE c.created_at>=$1 AND c.created_at<$2 GROUP BY c.queue,c.severity='URGENT' ORDER BY c.queue,c.severity='URGENT' DESC`, from, until)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	list, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, map[string]any{"items": list, "from": from, "until": until})
}
