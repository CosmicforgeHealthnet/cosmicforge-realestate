// Package notify sends operational notifications to managers through
// notification-service after the manager's own preferences are applied
// (spec §16): a channel the manager turned off suppresses the notification
// with a reason, quiet hours defer it, and the delivery state is read back.
// Requests are deduplicated by reference, so a redelivered event notifies
// once.
package notify

import (
	"context"
	"encoding/json"
	"errors"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Templates (notification-service template keys).
const (
	TemplateMandateUpdated = "manager.mandate_updated" // variables: property_ref, status
	TemplateHandoverOpened = "manager.handover_opened" // variables: agreement_ref, due_at
)

// Enqueue records a notification for account in tx (one per reference).
func Enqueue(ctx context.Context, tx pgx.Tx, account ids.ID, template string, vars map[string]string, reference string) error {
	raw, _ := json.Marshal(vars)
	_, err := tx.Exec(ctx, `INSERT INTO notification_requests(id,account_id,template_key,variables,reference) VALUES($1,$2,$3,$4,$5) ON CONFLICT (reference) DO NOTHING`,
		ids.New(), account, template, raw, reference)
	return err
}

// statuser reads a sent notification back (NotificationMailer implements it).
type statuser interface {
	Status(ctx context.Context, id ids.ID) (string, error)
}

// Module sends queued notifications and reads deliveries back.
type Module struct {
	rt     *domainkit.Runtime
	mailer identity.Mailer
}

// New builds the module (mailer may be nil: requests stay QUEUED).
func New(rt *domainkit.Runtime, mailer identity.Mailer) *Module {
	return &Module{rt: rt, mailer: mailer}
}

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	return []api.Route{{Method: http.MethodGet, Path: "/notification-status", Audience: api.Actor, Tag: "11 Handover, Keys & Privacy", Status: 200, Handler: m.status,
		Query:   []api.Param{{Name: "limit", Description: "Page size from 1 to 100."}, {Name: "cursor", Description: "Use next_cursor from the previous page with the same delivery state."}, {Name: "delivery_state", Description: "Email delivery status."}},
		Summary: "Personal operational email history, newest first. Suppression and deferral include reason codes."}}
}

// Events declares the event types the module produces (none).
func (m *Module) Events() []api.Event { return nil }

type request struct {
	id       ids.ID
	account  ids.ID
	template string
	vars     map[string]string
	state    string
	nid      *ids.ID
	attempts int
	ref      string
	updated  time.Time
}

// Sweep sends due requests and reads sent ones back (worker).
func (m *Module) Sweep(ctx context.Context) error {
	if m.mailer == nil {
		return nil
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT id,account_id,template_key,variables,state,notification_id,attempts,reference,updated_at FROM notification_requests
		WHERE state IN ('QUEUED','SENT') AND next_attempt_at<=now() ORDER BY next_attempt_at LIMIT 50`)
	if err != nil {
		return err
	}
	var due []request
	for rows.Next() {
		var r request
		var raw []byte
		if err = rows.Scan(&r.id, &r.account, &r.template, &raw, &r.state, &r.nid, &r.attempts, &r.ref, &r.updated); err != nil {
			rows.Close()
			return err
		}
		_ = json.Unmarshal(raw, &r.vars)
		due = append(due, r)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	var errs []error
	for _, r := range due {
		if r.state == "SENT" {
			errs = append(errs, m.readBack(ctx, r))
			continue
		}
		errs = append(errs, m.send(ctx, r))
	}
	return errors.Join(errs...)
}

// Do not let a late provider response undo a newer delivery readback.
func (m *Module) set(ctx context.Context, r request, state, reason string, nid *ids.ID, next time.Time, attempts int) error {
	var rc *string
	if reason != "" {
		rc = &reason
	}
	_, err := m.rt.Pool.Exec(ctx, `UPDATE notification_requests SET state=$2,reason_code=$3,notification_id=coalesce($4,notification_id),next_attempt_at=$5,attempts=$6,updated_at=now() WHERE id=$1 AND state=$7 AND attempts=$8 AND updated_at=$9`,
		r.id, state, rc, nid, next, attempts, r.state, r.attempts, r.updated)
	return err
}

func (m *Module) send(ctx context.Context, r request) error {
	var email, tz string
	var channels []string
	var quiet []byte
	err := m.rt.Pool.QueryRow(ctx, `SELECT a.email,coalesce(p.timezone,'Africa/Lagos'),coalesce(p.channels,ARRAY['EMAIL','IN_APP']),p.quiet_hours
		FROM domain_accounts a LEFT JOIN account_preferences p ON p.account_id=a.id WHERE a.id=$1`, r.account).Scan(&email, &tz, &channels, &quiet)
	if err != nil {
		return err
	}
	now := m.rt.Now()
	if !slices.Contains(channels, "EMAIL") {
		return m.set(ctx, r, "SUPPRESSED", "CHANNEL_DISABLED", nil, now, r.attempts)
	}
	if until, ok := quietUntil(quiet, tz, now); ok {
		return m.set(ctx, r, "QUEUED", "QUIET_HOURS", nil, until, r.attempts)
	}
	nid, err := m.mailer.Send(ctx, identity.Mail{AccountID: r.account, Channel: "EMAIL", Destination: email, Template: r.template, Variables: r.vars, Reference: r.ref, Key: "pm-notify:" + r.id.String()})
	switch {
	case err == nil:
		return m.set(ctx, r, "SENT", "", &nid, now.Add(30*time.Second), r.attempts+1)
	case errors.Is(err, identity.ErrDefinite) || r.attempts+1 >= 8:
		return m.set(ctx, r, "FAILED", "NOT_ACCEPTED", nil, now, r.attempts+1)
	default:
		return m.set(ctx, r, "QUEUED", "RETRY", nil, now.Add(time.Duration(r.attempts+1)*time.Minute), r.attempts+1)
	}
}

func (m *Module) readBack(ctx context.Context, r request) error {
	s, ok := m.mailer.(statuser)
	if !ok || r.nid == nil {
		return m.set(ctx, r, "SENT", "", nil, m.rt.Now().Add(24*time.Hour*365), r.attempts)
	}
	state, err := s.Status(ctx, *r.nid)
	if err != nil {
		return m.set(ctx, r, "SENT", "", nil, m.rt.Now().Add(time.Minute), r.attempts)
	}
	switch state {
	case "DELIVERED":
		return m.set(ctx, r, "DELIVERED", "", nil, m.rt.Now(), r.attempts)
	case "FAILED":
		return m.set(ctx, r, "FAILED", "DELIVERY_FAILED", nil, m.rt.Now(), r.attempts)
	}
	return m.set(ctx, r, "SENT", "", nil, m.rt.Now().Add(time.Minute), r.attempts)
}

// quietUntil reports whether now falls in the account's quiet hours
// ({"start":"22:00","end":"07:00"} in its timezone) and when they end.
func quietUntil(raw []byte, tz string, now time.Time) (time.Time, bool) {
	var q struct {
		Start string `json:"start"`
		End   string `json:"end"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &q) != nil {
		return time.Time{}, false
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.Time{}, false
	}
	start, e1 := time.Parse("15:04", q.Start)
	end, e2 := time.Parse("15:04", q.End)
	if e1 != nil || e2 != nil || q.Start == q.End {
		return time.Time{}, false
	}
	local := now.In(loc)
	mins := local.Hour()*60 + local.Minute()
	s, e := start.Hour()*60+start.Minute(), end.Hour()*60+end.Minute()
	inQuiet := (s < e && mins >= s && mins < e) || (s > e && (mins >= s || mins < e))
	if !inQuiet {
		return time.Time{}, false
	}
	until := time.Date(local.Year(), local.Month(), local.Day(), end.Hour(), end.Minute(), 0, 0, loc)
	if !until.After(local) {
		until = until.AddDate(0, 0, 1)
	}
	return until.UTC(), true
}

func (m *Module) status(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	state := q.Get("delivery_state")
	limit := 100
	var err error
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
	}
	if err != nil || limit < 1 || limit > 100 || q.Has("delivery_state") && !slices.Contains([]string{"QUEUED", "SENT", "DELIVERED", "SUPPRESSED", "FAILED"}, state) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid email delivery state and a page size from 1 to 100."))
		return
	}
	var before *time.Time
	var last *ids.ID
	if q.Has("cursor") {
		stamp, id, ok := strings.Cut(q.Get("cursor"), "|")
		at, e := time.Parse(time.RFC3339Nano, stamp)
		v, x := ids.ParseV7(id)
		if !ok || e != nil || x != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid notification cursor."))
			return
		}
		before, last = &at, &v
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT created_at,id,jsonb_build_object('id',id,'template_key',template_key,'state',state,'reason_code',reason_code,'notification_id',notification_id,
 'attempts',attempts,'created_at',created_at,'updated_at',updated_at,'next_attempt_at',CASE WHEN state='QUEUED' THEN next_attempt_at END)
 FROM notification_requests WHERE account_id=$1 AND ($2='' OR state=$2) AND ($3::timestamptz IS NULL OR (created_at,id)<($3,$4::uuid))
 ORDER BY created_at DESC,id DESC LIMIT $5`, domainkit.ActorID(r.Context()), state, before, last, limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []json.RawMessage{}
	var at time.Time
	var id ids.ID
	var next *string
	for rows.Next() {
		if len(out) == limit {
			cursor := at.UTC().Format(time.RFC3339Nano) + "|" + id.String()
			next = &cursor
			break
		}
		var raw []byte
		if err = rows.Scan(&at, &id, &raw); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, raw)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "next_cursor": next})
}
