package usecases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/centraladmin"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// The connection to CosmicForge Centralized Admin, off unless an operator
// enrols this product (docs/architecture/CENTRALIZED_ADMIN.md). Central staff
// get no power of their own: a command runs as the Real Estate staff account
// the person is linked to, through the same route, with the same permissions.

const centralBody = 64 << 10

type centralRequest struct {
	id, correlation string
	delegation      *centraladmin.Delegation
	body            []byte
	params          url.Values
}

func (s *svc) centralRoutes(r chi.Router) {
	if s.deps.Central == nil {
		return
	}
	r.Route(centraladmin.BasePath, func(r chi.Router) {
		r.Get("/health/live", func(w http.ResponseWriter, _ *http.Request) {
			domainkit.Data(w, http.StatusOK, map[string]string{"status": "LIVE"})
		})
		r.Get("/health/ready", func(w http.ResponseWriter, r *http.Request) {
			if s.rt.Pool.Ping(r.Context()) != nil {
				domainkit.Fail(w, r, apperrors.Unavailable("The database does not answer."))
				return
			}
			domainkit.Data(w, http.StatusOK, map[string]string{"status": "READY"})
		})
		r.Get("/manifest", s.central("manifest", false, s.centralManifest))
		r.Get("/capabilities", s.central("capabilities", false, func(*http.Request, centralRequest) (centraladmin.Answer, error) {
			return centraladmin.Answer{Result: map[string]any{"capabilities": s.deps.Central.Capabilities()}}, nil
		}))
		r.Get("/datasets", s.central("datasets", false, func(*http.Request, centralRequest) (centraladmin.Answer, error) {
			d, err := centraladmin.Datasets()
			return centraladmin.Answer{Result: map[string]any{"datasets": d}}, err
		}))
		r.Get("/datasets/{id}/snapshots", s.central("snapshots", false, s.centralSnapshot))
		r.Get("/events", s.central("events", false, s.centralEvents))
		r.Post("/events/ack", s.central("events.ack", false, s.centralAck))
		r.Get("/sync/status", s.central("sync.status", false, s.centralSync))
		r.Post("/operations", s.central("operations.submit", true, s.centralSubmit))
		r.Get("/operations/{id}", s.central("operations.read", false, s.centralOperation))
		r.Get("/audit/{id}", s.central("audit.read", false, s.centralAudit))
	})
}

// central authenticates the calling service and the person it acts for, and
// writes the audit record before the endpoint runs. No audit, no answer.
func (s *svc) central(endpoint string, person bool, serve func(*http.Request, centralRequest) (centraladmin.Answer, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := centralRequest{id: ids.New().String()}
		q.correlation = centraladmin.Correlation(r.Header.Get("X-Correlation-Id"), q.id)
		answer, err := func() (centraladmin.Answer, error) {
			var err error
			if q.body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, centralBody)); err != nil {
				return centraladmin.Answer{}, centraladmin.Refuse("PAYLOAD_TOO_LARGE", "BODY_TOO_LARGE")
			}
			if err = s.centralCaller(r, &q, person); err != nil {
				return centraladmin.Answer{}, err
			}
			q.params = r.URL.Query()
			meta := map[string]any{"endpoint": endpoint, "correlation": q.correlation}
			if q.delegation != nil {
				meta["staff_ref"], meta["requested_action"] = q.delegation.Subject, q.delegation.Action
			}
			if _, err = s.rt.Audit.Record(r.Context(), s.rt.Pool, audit.Event{Action: "central.accessed", ActorType: audit.ActorService, TargetType: "centralized_admin", TargetID: ids.MustParse(q.id), Metadata: meta}); err != nil {
				return centraladmin.Answer{}, centraladmin.Refuse("UNAVAILABLE", "AUDIT_UNAVAILABLE")
			}
			return serve(r, q)
		}()
		var refusal *centraladmin.Error
		if err != nil && !errors.As(err, &refusal) {
			s.rt.Log.ErrorContext(r.Context(), "centralized admin request failed", "endpoint", endpoint, "error", err)
			refusal = centraladmin.Refuse("INTERNAL", "INTERNAL_ERROR")
		}
		out, err := centraladmin.Envelope(q.correlation, answer, refusal)
		if err != nil {
			refusal = centraladmin.Refuse("INTERNAL", "INTERNAL_ERROR")
			out, _ = centraladmin.Envelope(q.correlation, answer, refusal)
		}
		status := http.StatusOK
		if refusal != nil {
			status = refusal.Status()
		}
		h := w.Header()
		h.Set("Content-Type", "application/json; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Correlation-Id", q.correlation)
		w.WriteHeader(status)
		_, _ = w.Write(out)
	}
}

func (s *svc) centralCaller(r *http.Request, q *centralRequest, person bool) error {
	c, now := s.deps.Central, s.rt.Now()
	caller, err := centraladmin.VerifyRequest(r.Header, r.Method, r.RequestURI, q.body, c.ServiceKeys, now)
	if err != nil {
		s.rt.Log.WarnContext(r.Context(), "centralized admin caller refused", "reason", err.Error())
		return centraladmin.Refuse("UNAUTHENTICATED", "SERVICE_AUTH_FAILED")
	}
	if err = s.once(r.Context(), "REQUEST", caller.Nonce, caller.NonceUntil, "UNAUTHENTICATED", "SERVICE_AUTH_FAILED"); err != nil {
		return err
	}
	if r.Method == http.MethodPost && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return centraladmin.Refuse("INVALID_REQUEST", "CONTENT_TYPE_REQUIRED")
	}
	tokens := r.Header.Values("X-Cf-Delegation")
	switch {
	case len(tokens) == 0 && !person:
		return nil
	case len(tokens) != 1:
		return centraladmin.Refuse("FORBIDDEN", "DELEGATION_REQUIRED")
	}
	d, err := centraladmin.VerifyDelegation(tokens[0], c.InstanceID, r.Method, r.RequestURI, q.body, c.Delegations, now)
	if err != nil {
		s.rt.Log.WarnContext(r.Context(), "centralized admin delegation refused", "reason", err.Error())
		return centraladmin.Refuse("FORBIDDEN", "DELEGATION_INVALID")
	}
	q.delegation = &d
	return s.once(r.Context(), "DELEGATION", d.ID, time.Unix(d.Expires, 0), "FORBIDDEN", "DELEGATION_INVALID")
}

// once claims a nonce for good; a second use is a replay.
func (s *svc) once(ctx context.Context, kind, value string, until time.Time, code, reason string) error {
	tag, err := s.rt.Pool.Exec(ctx, `INSERT INTO central_nonces(kind,nonce,expires_at) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, kind, value, until)
	if err != nil {
		return centraladmin.Refuse("UNAVAILABLE", "REPLAY_STORE_UNAVAILABLE")
	}
	if tag.RowsAffected() == 0 {
		return centraladmin.Refuse(code, reason)
	}
	return nil
}

func (s *svc) centralManifest(*http.Request, centralRequest) (centraladmin.Answer, error) {
	m, err := s.deps.Central.Manifest(s.rt.Now())
	return centraladmin.Answer{Result: m}, err
}

// --- Totals ------------------------------------------------------------------

// countForCentral counts every list once an hour. What cannot be counted is
// reported as not observed, never as nothing.
func (s *svc) countForCentral(ctx context.Context) error {
	c := s.deps.Central
	if c == nil {
		return nil
	}
	now := s.rt.Now().UTC()
	hour := now.Truncate(time.Hour)
	if _, err := s.rt.Pool.Exec(ctx, `DELETE FROM central_nonces WHERE expires_at<$1`, now.Add(-time.Hour)); err != nil {
		return err
	}
	if _, err := s.rt.Pool.Exec(ctx, `DELETE FROM central_events e USING central_acknowledgements a WHERE a.dataset_id=e.dataset_id AND a.partition_key=e.partition_key AND e.sequence<a.sequence AND e.hour<$1`, now.AddDate(0, 0, -90)); err != nil {
		return err
	}
	rows, err := s.rt.Pool.Query(ctx, `SELECT metric_id FROM central_events WHERE hour=$1 AND partition_key=$2`, hour, c.Market)
	if err != nil {
		return err
	}
	have, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	var due []catalogue.View
	for _, v := range catalogue.Views {
		if !slices.Contains(have, centraladmin.MetricID(v)) {
			due = append(due, v)
		}
	}
	if len(due) == 0 {
		return nil
	}
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(platform.DomainAdmin), ID: c.Collector})
	totals := make([]*int64, len(due))
	each(len(due), func(i int) {
		raw, err := s.fetch(ctx, due[i].Service, viewPath(due[i])+"/summary", nil)
		var summary struct {
			Items []struct{ Count int64 } `json:"items"`
		}
		if err != nil || json.Unmarshal(raw, &summary) != nil {
			return
		}
		var total int64
		for _, x := range summary.Items {
			total += x.Count
		}
		totals[i] = &total
	})
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('central_events'))`); err != nil {
			return err
		}
		for i, v := range due {
			dataset := centraladmin.DatasetID(v.Module)
			var next int64
			if err := tx.QueryRow(ctx, `SELECT greatest((SELECT max(sequence) FROM central_events WHERE dataset_id=$1 AND partition_key=$2),(SELECT sequence FROM central_acknowledgements WHERE dataset_id=$1 AND partition_key=$2),0)+1`, dataset, c.Market).Scan(&next); err != nil {
				return err
			}
			event, err := c.Event(v, ids.New(), next, hour, now, centraladmin.Observation(v, hour, now, totals[i]))
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO central_events(dataset_id,partition_key,sequence,metric_id,hour,observed,event) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, dataset, c.Market, next, centraladmin.MetricID(v), hour, totals[i] != nil, event); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *svc) centralDataset(id string) error {
	if !slices.ContainsFunc(centraladmin.Modules(), func(m string) bool { return centraladmin.DatasetID(m) == id }) {
		return centraladmin.Refuse("NOT_FOUND", "UNKNOWN_DATASET")
	}
	return nil
}

func freshness(now, at time.Time) string {
	if now.Sub(at) <= 2*time.Hour {
		return "FRESH"
	}
	return "STALE"
}

func (s *svc) centralSnapshot(r *http.Request, q centralRequest) (centraladmin.Answer, error) {
	id := chi.URLParam(r, "id")
	if err := centraladmin.Known(q.params); err != nil {
		return centraladmin.Answer{}, err
	}
	if err := s.centralDataset(id); err != nil {
		return centraladmin.Answer{}, err
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT DISTINCT ON (metric_id) sequence,hour,observed,event FROM central_events WHERE dataset_id=$1 AND partition_key=$2 ORDER BY metric_id,sequence DESC`, id, s.deps.Central.Market)
	if err != nil {
		return centraladmin.Answer{}, err
	}
	records, head, coverage := []any{}, int64(0), "COMPLETE"
	var oldest time.Time
	var sequence int64
	var hour time.Time
	var observed bool
	var event map[string]json.RawMessage
	if _, err = pgx.ForEachRow(rows, []any{&sequence, &hour, &observed, &event}, func() error {
		head = max(head, sequence)
		var at time.Time
		if err := json.Unmarshal(event["occurred_at"], &at); err != nil {
			return err
		}
		if oldest.IsZero() || at.Before(oldest) {
			oldest = at
		}
		if !observed {
			coverage = "PARTIAL"
		}
		records = append(records, map[string]any{"entity": event["entity"], "scope": event["scope"], "payload": event["payload"]})
		event = nil
		return nil
	}); err != nil {
		return centraladmin.Answer{}, err
	}
	if len(records) == 0 {
		return centraladmin.Answer{}, centraladmin.Refuse("UNAVAILABLE", "NO_SOURCE_OBSERVATION")
	}
	return centraladmin.Answer{AsOf: &oldest, Freshness: freshness(s.rt.Now(), oldest), Coverage: coverage, Result: map[string]any{
		"snapshot_id": id + ":" + strconv.FormatInt(head, 10), "dataset_id": id, "dataset_version": "1.0.0", "partitions": []any{map[string]any{"partition_key": s.deps.Central.Market, "through_sequence": head}}, "records": records, "complete": true}}, nil
}

func (s *svc) heads(ctx context.Context, dataset string) (int64, error) {
	var head int64
	return head, s.rt.Pool.QueryRow(ctx, `SELECT coalesce(max(sequence),0) FROM central_events WHERE dataset_id=$1 AND partition_key=$2`, dataset, s.deps.Central.Market).Scan(&head)
}

func (s *svc) centralEvents(r *http.Request, q centralRequest) (centraladmin.Answer, error) {
	if err := centraladmin.Known(q.params, "dataset_id", "partition_key", "after_sequence", "limit"); err != nil {
		return centraladmin.Answer{}, err
	}
	dataset, partition := q.params.Get("dataset_id"), q.params.Get("partition_key")
	if err := s.centralDataset(dataset); err != nil {
		return centraladmin.Answer{}, err
	}
	after, limit := int64(0), int64(50)
	for name, to := range map[string]*int64{"after_sequence": &after, "limit": &limit} {
		if raw := q.params.Get(name); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 || name == "limit" && (n < 1 || n > 100) {
				return centraladmin.Answer{}, centraladmin.Refuse("INVALID_REQUEST", "INVALID_PARAMETER")
			}
			*to = n
		}
	}
	if partition != s.deps.Central.Market {
		return centraladmin.Answer{}, centraladmin.Refuse("NOT_FOUND", "UNKNOWN_PARTITION")
	}
	head, err := s.heads(r.Context(), dataset)
	if err != nil {
		return centraladmin.Answer{}, err
	}
	if head == 0 {
		return centraladmin.Answer{}, centraladmin.Refuse("UNAVAILABLE", "NO_SOURCE_OBSERVATION")
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT event FROM central_events WHERE dataset_id=$1 AND partition_key=$2 AND sequence>$3 ORDER BY sequence LIMIT $4`, dataset, partition, after, limit)
	if err != nil {
		return centraladmin.Answer{}, err
	}
	events, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		return centraladmin.Answer{}, err
	}
	return s.observed(r.Context(), dataset, map[string]any{"dataset_id": dataset, "partition_key": partition, "events": append([]json.RawMessage{}, events...), "head_sequence": head})
}

// observed dates an answer with the last count of a dataset, or of any.
func (s *svc) observed(ctx context.Context, dataset string, result any) (centraladmin.Answer, error) {
	var at *time.Time
	var all bool
	if err := s.rt.Pool.QueryRow(ctx, `SELECT max((event->>'occurred_at')::timestamptz),coalesce(bool_and(observed) FILTER (WHERE hour=(SELECT max(hour) FROM central_events)),false) FROM central_events WHERE $1='' OR dataset_id=$1`, dataset).Scan(&at, &all); err != nil {
		return centraladmin.Answer{}, err
	}
	a := centraladmin.Answer{Coverage: "NONE", Result: result}
	if at != nil {
		a.AsOf, a.Freshness, a.Coverage = at, freshness(s.rt.Now(), *at), "PARTIAL"
		if all {
			a.Coverage = "COMPLETE"
		}
	}
	return a, nil
}

func (s *svc) centralAck(r *http.Request, q centralRequest) (centraladmin.Answer, error) {
	var in struct {
		DatasetID    string `json:"dataset_id"`
		PartitionKey string `json:"partition_key"`
		Sequence     int64  `json:"sequence"`
	}
	if centraladmin.Strict(q.body, &in) != nil || in.Sequence < 1 || in.PartitionKey != s.deps.Central.Market {
		return centraladmin.Answer{}, centraladmin.Refuse("INVALID_REQUEST", "INVALID_ACKNOWLEDGEMENT")
	}
	if err := s.centralDataset(in.DatasetID); err != nil {
		return centraladmin.Answer{}, err
	}
	head, err := s.heads(r.Context(), in.DatasetID)
	if err != nil {
		return centraladmin.Answer{}, err
	}
	if in.Sequence > head {
		return centraladmin.Answer{}, centraladmin.Refuse("CONFLICT", "SEQUENCE_NOT_ISSUED")
	}
	var acked int64
	if err = s.rt.Pool.QueryRow(r.Context(), `INSERT INTO central_acknowledgements(dataset_id,partition_key,sequence) VALUES($1,$2,$3)
		ON CONFLICT (dataset_id,partition_key) DO UPDATE SET sequence=greatest(central_acknowledgements.sequence,EXCLUDED.sequence),updated_at=now() RETURNING sequence`, in.DatasetID, in.PartitionKey, in.Sequence).Scan(&acked); err != nil {
		return centraladmin.Answer{}, err
	}
	return centraladmin.Answer{Result: map[string]any{"dataset_id": in.DatasetID, "partition_key": in.PartitionKey, "acknowledged_sequence": acked}}, nil
}

func (s *svc) centralSync(r *http.Request, _ centralRequest) (centraladmin.Answer, error) {
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT dataset_id,partition_key,max(sequence) FROM central_events GROUP BY 1,2 ORDER BY 1,2`)
	if err != nil {
		return centraladmin.Answer{}, err
	}
	partitions, datasets := []any{}, []any{}
	var dataset, partition string
	var head int64
	if _, err = pgx.ForEachRow(rows, []any{&dataset, &partition, &head}, func() error {
		partitions = append(partitions, map[string]any{"dataset_id": dataset, "partition_key": partition, "head_sequence": head})
		return nil
	}); err != nil {
		return centraladmin.Answer{}, err
	}
	for _, m := range centraladmin.Modules() {
		datasets = append(datasets, map[string]any{"dataset_id": centraladmin.DatasetID(m), "readiness": "CERTIFIED_BY_PRODUCT", "blockers": []any{}})
	}
	result := map[string]any{"event_source": "CERTIFIED", "partitions": partitions, "datasets": datasets, "last_source_observation": nil}
	a, err := s.observed(r.Context(), "", result)
	if a.AsOf != nil {
		result["last_source_observation"] = centraladmin.Time(*a.AsOf)
	}
	return a, err
}

// --- Commands ----------------------------------------------------------------

var (
	commandKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{15,127}$`)
	reasonCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,63}$`)
	pathParam  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
)

type centralCommand struct {
	CommandID      string `json:"command_id"`
	IdempotencyKey string `json:"idempotency_key"`
	CapabilityID   string `json:"capability_id"`
	Target         struct {
		Type            string `json:"type"`
		ID              string `json:"id"`
		ExpectedVersion *int64 `json:"expected_version"`
	} `json:"target"`
	Params        map[string]json.RawMessage `json:"params"`
	ReasonCode    string                     `json:"reason_code"`
	CaseReference *string                    `json:"case_reference"`
	Scope         map[string][]string        `json:"scope"`
}

// provenElsewhere marks a request whose person proved a second factor to
// Centralized Admin moments ago; only this file sets it, after checking.
type provenElsewhere struct{}

func (s *svc) centralSubmit(r *http.Request, q centralRequest) (centraladmin.Answer, error) {
	c, d, ctx := s.deps.Central, q.delegation, r.Context()
	var in centralCommand
	if centraladmin.Strict(q.body, &in) != nil {
		return centraladmin.Answer{}, centraladmin.Refuse("INVALID_REQUEST", "COMMAND_INVALID")
	}
	command, err := ids.Parse(in.CommandID)
	if err != nil || !commandKey.MatchString(in.IdempotencyKey) || !reasonCode.MatchString(in.ReasonCode) || !pathParam.MatchString(in.Target.ID) || in.Params == nil || in.Scope == nil || in.CaseReference != nil && !pathParam.MatchString(*in.CaseReference) {
		return centraladmin.Answer{}, centraladmin.Refuse("INVALID_REQUEST", "COMMAND_INVALID")
	}
	digest, err := centraladmin.Digest(json.RawMessage(q.body))
	if err != nil {
		return centraladmin.Answer{}, err
	}
	op := ids.New()
	account, roles, refusal, err := s.centralCheck(ctx, c, d, in)
	if err != nil {
		return centraladmin.Answer{}, err
	}
	state, outcome := "RECEIVED", (*string)(nil)
	var person *ids.ID
	if !account.IsZero() {
		person = &account
	}
	if refusal != nil {
		state, outcome = "REJECTED", &refusal.Reason
	}
	if _, err = s.rt.Pool.Exec(ctx, `INSERT INTO central_operations(id,command_id,idempotency_key,capability,target_id,digest,staff_ref,account_id,reason_code,case_reference,state,outcome) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT (idempotency_key) DO NOTHING`,
		op, command, in.IdempotencyKey, in.CapabilityID, in.Target.ID, digest, d.Subject, person, in.ReasonCode, in.CaseReference, state, outcome); err != nil {
		return centraladmin.Answer{}, err
	}
	var stored, by string
	if err = s.rt.Pool.QueryRow(ctx, `SELECT id,digest,staff_ref,state,outcome FROM central_operations WHERE idempotency_key=$1`, in.IdempotencyKey).Scan(&op, &stored, &by, &state, &outcome); err != nil {
		return centraladmin.Answer{}, err
	}
	refuse := func(code, reason string) (centraladmin.Answer, error) {
		e := centraladmin.Refuse(code, reason)
		e.OperationID = op.String()
		return centraladmin.Answer{}, e
	}
	switch {
	case stored != digest || by != d.Subject:
		return centraladmin.Answer{}, centraladmin.Refuse("CONFLICT", "IDEMPOTENCY_KEY_REUSED")
	case refusal != nil:
		return refuse(refusal.Code, refusal.Reason)
	case state != "RECEIVED":
		return s.centralResult(ctx, op)
	}
	// One attempt at a time; an attempt whose outcome is unknown may be
	// repeated, because the owner of the record knows the operation by its key.
	tag, err := s.rt.Pool.Exec(ctx, `UPDATE central_operations SET attempted_at=now(),updated_at=now(),version=version+1 WHERE id=$1 AND state='RECEIVED' AND (attempted_at IS NULL OR attempted_at<now()-interval '1 minute')`, op)
	if err != nil {
		return centraladmin.Answer{}, err
	}
	if tag.RowsAffected() == 0 {
		return refuse("UNAVAILABLE", "OPERATION_IN_PROGRESS")
	}
	status, code := s.runCentral(ctx, op, account, roles, in)
	if status >= 500 {
		if _, err = s.rt.Pool.Exec(ctx, `UPDATE central_operations SET attempted_at=NULL,updated_at=now(),version=version+1 WHERE id=$1 AND state='RECEIVED'`, op); err != nil {
			return centraladmin.Answer{}, err
		}
		return refuse("UNAVAILABLE", "OUTCOME_UNKNOWN")
	}
	state = "FAILED"
	if status < 300 {
		state = "SUCCEEDED"
	}
	if _, err = s.rt.Pool.Exec(ctx, `UPDATE central_operations SET state=$2,outcome=$3,updated_at=now(),version=version+1 WHERE id=$1 AND state='RECEIVED'`, op, state, code); err != nil {
		return centraladmin.Answer{}, err
	}
	return s.centralResult(ctx, op)
}

// centralCheck decides whether a command may be tried at all, and as whom.
func (s *svc) centralCheck(ctx context.Context, c *centraladmin.Config, d *centraladmin.Delegation, in centralCommand) (account ids.ID, roles []string, refusal *centraladmin.Error, err error) {
	o, refusal := c.Command(in.CapabilityID)
	if refusal != nil {
		return
	}
	if d.Action != "operation.submit" && d.Action != in.CapabilityID {
		return account, nil, centraladmin.Refuse("FORBIDDEN", "ACTION_NOT_DELEGATED"), nil
	}
	if !d.Fresh(s.rt.Now()) {
		return account, nil, centraladmin.Refuse("FORBIDDEN", "RECENT_MFA_REQUIRED"), nil
	}
	if in.Target.Type != o.Module || in.Target.ExpectedVersion != nil && !centraladmin.HasVersion(o.ID) {
		return account, nil, centraladmin.Refuse("INVALID_REQUEST", "TARGET_INVALID"), nil
	}
	if in.Target.ExpectedVersion != nil {
		in.Params["version"], _ = json.Marshal(*in.Target.ExpectedVersion)
	}
	err = s.rt.Pool.QueryRow(ctx, `SELECT a.id,a.roles FROM central_staff c JOIN domain_accounts a ON a.id=c.account_id WHERE c.staff_ref=$1 AND a.status='ACTIVE'`, d.Subject).Scan(&account, &roles)
	if errors.Is(err, pgx.ErrNoRows) {
		return ids.Nil, nil, centraladmin.Refuse("FORBIDDEN", "STAFF_NOT_LINKED"), nil
	}
	return account, roles, nil, err
}

// runCentral sends the command through the ordinary administration route as
// the linked member of staff. Permissions, rules and the audit history are
// exactly those of a request that person makes here.
func (s *svc) runCentral(ctx context.Context, op, account ids.ID, roles []string, in centralCommand) (int, string) {
	o, _ := catalogue.Find(in.CapabilityID)
	path := o.Path
	if before, rest, ok := strings.Cut(path, "{"); ok {
		_, after, _ := strings.Cut(rest, "}")
		path = before + in.Target.ID + after
	}
	var body io.Reader = http.NoBody
	if !o.NoBody {
		raw, err := json.Marshal(in.Params)
		if err != nil {
			return http.StatusBadRequest, "INVALID_REQUEST"
		}
		body = bytes.NewReader(raw)
	}
	ctx = context.WithValue(ctx, provenElsewhere{}, true)
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(platform.DomainAdmin), ID: account})
	ctx = requestcontext.WithIdempotencyKey(ctx, "central:"+op.String())
	ctx = domainkit.WithAccount(ctx, domainkit.Account{ID: account, Roles: roles, Status: "ACTIVE"})
	ctx = context.WithValue(ctx, chi.RouteCtxKey, nil)
	r, err := http.NewRequestWithContext(ctx, o.Method, path, body)
	if err != nil {
		return http.StatusBadRequest, "INVALID_REQUEST"
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", "central:"+op.String())
	w := httptest.NewRecorder()
	routes := chi.NewRouter()
	s.administration(routes)
	routes.ServeHTTP(w, r)
	var out struct {
		Error struct{ Code string } `json:"error"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	if out.Error.Code == "" {
		out.Error.Code = "DONE"
		if o.TwoPeople {
			out.Error.Code = "PROPOSED_FOR_APPROVAL"
		}
	}
	return w.Code, out.Error.Code
}

func (s *svc) centralResult(ctx context.Context, op ids.ID) (centraladmin.Answer, error) {
	var state, capability string
	var outcome *string
	var created, updated time.Time
	err := s.rt.Pool.QueryRow(ctx, `SELECT state,capability,outcome,created_at,updated_at FROM central_operations WHERE id=$1`, op).Scan(&state, &capability, &outcome, &created, &updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return centraladmin.Answer{}, centraladmin.Refuse("NOT_FOUND", "UNKNOWN_OPERATION")
	}
	return centraladmin.Answer{Result: map[string]any{"operation_id": op, "capability_id": capability, "state": state, "outcome": outcome, "created_at": centraladmin.Time(created), "updated_at": centraladmin.Time(updated)}}, err
}

func centralID(r *http.Request) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		return id, centraladmin.Refuse("INVALID_REQUEST", "PATH_PARAMETER_INVALID")
	}
	return id, nil
}

func (s *svc) centralOperation(r *http.Request, _ centralRequest) (centraladmin.Answer, error) {
	id, err := centralID(r)
	if err != nil {
		return centraladmin.Answer{}, err
	}
	return s.centralResult(r.Context(), id)
}

// centralAudit tells what was asked, by whom and how it ended. The full
// history of the record stays in Real Estate administration.
func (s *svc) centralAudit(r *http.Request, _ centralRequest) (centraladmin.Answer, error) {
	id, err := centralID(r)
	if err != nil {
		return centraladmin.Answer{}, err
	}
	a, err := s.centralResult(r.Context(), id)
	if err != nil {
		return a, err
	}
	out := a.Result.(map[string]any)
	var staff, reason, digest string
	var reference *string
	if err = s.rt.Pool.QueryRow(r.Context(), `SELECT staff_ref,reason_code,digest,case_reference FROM central_operations WHERE id=$1`, id).Scan(&staff, &reason, &digest, &reference); err != nil {
		return a, err
	}
	out["staff_ref"], out["reason_code"], out["command_digest"], out["case_reference"] = staff, reason, digest, reference
	return a, nil
}

// --- Linking staff ------------------------------------------------------------

var staffRef = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@-]{0,127}$`)

// linkCentral says which person of Centralized Admin a member of staff is. An
// empty reference ends the link.
func (s *svc) linkCentral(w http.ResponseWriter, r *http.Request) {
	var in struct {
		StaffRef string `json:"staff_ref"`
		Reason   string `json:"reason"`
	}
	check := func() error {
		if in.StaffRef != "" && !staffRef.MatchString(in.StaffRef) {
			return apperrors.InvalidRequest("staff_ref is the person's reference in Centralized Admin.")
		}
		return nil
	}
	s.staffCommand(w, r, "staff.central_identity", &in, &in.Reason, check, func(ctx context.Context, tx pgx.Tx, me []string, x Staff) (string, map[string]any, error) {
		if in.StaffRef == "" {
			_, err := tx.Exec(ctx, `DELETE FROM central_staff WHERE account_id=$1`, x.ID)
			return "staff.central_identity_removed", nil, err
		}
		if lacks(me, x.Permissions) {
			return "", nil, beyond()
		}
		_, err := tx.Exec(ctx, `INSERT INTO central_staff(account_id,staff_ref,linked_by,linked_at) VALUES($1,$2,$3,$4) ON CONFLICT (account_id) DO UPDATE SET staff_ref=EXCLUDED.staff_ref,linked_by=EXCLUDED.linked_by,linked_at=EXCLUDED.linked_at`, x.ID, in.StaffRef, domainkit.ActorID(ctx), s.rt.Now())
		if database.IsUniqueViolation(err, "") {
			err = apperrors.Conflict("CENTRAL_IDENTITY_TAKEN", "Another member of staff is linked to this person.")
		}
		return "staff.central_identity_set", map[string]any{"staff_ref": in.StaffRef}, err
	})
}
