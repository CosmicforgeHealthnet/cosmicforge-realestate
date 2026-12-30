// Package communication keeps CF Meet communication context references for
// a mandate (spec §16): who may take part, granted and revoked explicitly,
// and nothing of the conversation itself. CF Meet activation is external:
// until it is configured a context stays PENDING_EXTERNAL and no join link is
// issued (fail closed). Participants lose access when the mandate ends.
package communication

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const tag = "12 Communication contexts"

// Module is the communication bounded context.
type Module struct{ rt *domainkit.Runtime }

// New builds the module.
func New(rt *domainkit.Runtime) *Module { return &Module{rt: rt} }

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	a := func(method, path string, status int, req any, h http.HandlerFunc, summary string, q ...api.Param) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Actor, Tag: tag, Status: status, Req: req, Handler: h, Summary: summary, Query: q}
	}
	g, p := http.MethodGet, http.MethodPost
	return []api.Route{
		a(g, "/communication-contexts", 200, nil, m.list, "Communication contexts of a mandate the actor may act on.",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "limit", Description: "Page size from 1 to 200."}, api.Param{Name: "cursor", Description: "Continue from next_cursor on the same assignment."}),
		a(p, "/communication-contexts", 201, contextInput{}, m.create, "Open a CF Meet context for a live mandate (PENDING_EXTERNAL until CF Meet is activated; no join link before)."),
		a(g, "/communication-contexts/{context_id}", 200, nil, m.get, "One context with its participants and join availability."),
		a(p, "/communication-contexts/{context_id}/participants", 201, participantInput{}, m.grant, "Grant a participant (live mandate only); one active grant per participant."),
		a(p, "/communication-contexts/{context_id}/participants/{participant_id}/revoke", 200, reasonInput{}, m.revoke, "Revoke a participant now."),
		a(p, "/communication-contexts/{context_id}/close", 200, reasonInput{}, m.close, "Close the context; every participant is revoked."),
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{
		{Type: "property_manager.context.updated.v1", Aggregate: "communication_context", Payload: map[string]any{"context_id": api.UUID, "mandate_source": api.Enum("OWNER", "BUSINESS"),
			"mandate_id": api.UUID, "property_id": api.UUID, "state": api.Str, "participants": map[string]any{"type": "integer"}},
			Required: []string{"context_id", "mandate_source", "mandate_id", "property_id", "state"}},
	}
}

var (
	domains = []string{"individual-owner", "property-manager", "marketplace", "artisan", "professional-services", "business-operations"}
	roles   = []string{"OWNER", "MANAGER", "STAFF", "TENANT", "GUEST", "PROVIDER", "PROFESSIONAL", "ORGANISATION"}
)

type contextInput struct {
	MandateSource string `json:"mandate_source" schema:"required,enum=OWNER|BUSINESS"`
	MandateID     ids.ID `json:"mandate_id" schema:"required"`
	Purpose       string `json:"purpose" schema:"required,enum=GENERAL|MAINTENANCE|VIEWING|TENANCY|INSPECTION|INCIDENT|HANDOVER|BOOKING"`
	SubjectRef    string `json:"subject_ref,omitempty" schema:"max=128"`
	Title         string `json:"title" schema:"required,min=3,max=200"`
}

type participantInput struct {
	Domain string `json:"participant_domain" schema:"required,enum=individual-owner|property-manager|marketplace|artisan|professional-services|business-operations"`
	Ref    ids.ID `json:"participant_ref" schema:"required"`
	Role   string `json:"role" schema:"required,enum=OWNER|MANAGER|STAFF|TENANT|GUEST|PROVIDER|PROFESSIONAL|ORGANISATION"`
}

type reasonInput struct {
	Reason string `json:"reason,omitempty" schema:"max=200"`
}

type Participant struct {
	ID            ids.ID     `json:"id"`
	Domain        string     `json:"participant_domain"`
	Ref           ids.ID     `json:"participant_ref"`
	Role          string     `json:"role"`
	GrantedAt     time.Time  `json:"granted_at"`
	RevokedAt     *time.Time `json:"revoked_at"`
	RevokedReason *string    `json:"revoked_reason"`
}

// Context is a communication context reference.
type Context struct {
	ID            ids.ID        `json:"id"`
	MandateSource string        `json:"mandate_source"`
	MandateID     ids.ID        `json:"mandate_id"`
	PropertyID    ids.ID        `json:"property_id"`
	Purpose       string        `json:"purpose"`
	SubjectRef    *string       `json:"subject_ref"`
	Title         string        `json:"title"`
	ExternalRef   *string       `json:"external_ref"`
	State         string        `json:"state"`
	Version       int64         `json:"version"`
	Participants  []Participant `json:"participants"`
	// Join is never available before CF Meet is activated.
	JoinAvailable bool   `json:"join_available"`
	JoinReason    string `json:"join_reason,omitempty"`
}

const cols = `id,mandate_source,mandate_id,property_id,purpose,subject_ref,title,external_ref,state,version`

func (m *Module) load(ctx context.Context, q commands.Querier, id ids.ID, lock bool) (Context, error) {
	sql := `SELECT ` + cols + ` FROM communication_contexts WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	var c Context
	err := q.QueryRow(ctx, sql, id).Scan(&c.ID, &c.MandateSource, &c.MandateID, &c.PropertyID, &c.Purpose, &c.SubjectRef, &c.Title, &c.ExternalRef, &c.State, &c.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperrors.NotFound("CONTEXT_NOT_FOUND", "Communication context not found.")
	}
	if err != nil {
		return c, err
	}
	var raw []byte
	if err = q.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('id',id,'participant_domain',participant_domain,'participant_ref',participant_ref,'role',role,
		'granted_at',granted_at,'revoked_at',revoked_at,'revoked_reason',revoked_reason) ORDER BY granted_at),'[]'::jsonb) FROM context_participants WHERE context_id=$1`, id).Scan(&raw); err != nil {
		return c, err
	}
	if err = json.Unmarshal(raw, &c.Participants); err != nil {
		return c, err
	}
	// CF Meet activation is external; without it no join link exists.
	c.JoinAvailable, c.JoinReason = false, "CF_MEET_NOT_ACTIVATED"
	return c, nil
}

func (m *Module) current(md commands.Mandate) error {
	if !md.Live {
		return apperrors.PermissionDenied(md.NotLiveReason)
	}
	if m.rt.Now().Sub(md.SyncedAt) > commands.FreshFor {
		return apperrors.Conflict("MANDATE_STALE", "Refresh the assignment before managing conversations.")
	}
	return nil
}

// access loads the context and checks the actor may act on its mandate.
func (m *Module) access(ctx context.Context, q commands.Querier, id ids.ID, lock bool) (Context, commands.Mandate, error) {
	c, err := m.load(ctx, q, id, lock)
	if err != nil {
		return c, commands.Mandate{}, err
	}
	md, err := commands.ResolveMandate(ctx, m.rt, q, c.MandateSource, c.MandateID, firms.CapReport)
	if err != nil {
		return c, md, apperrors.NotFound("CONTEXT_NOT_FOUND", "Communication context not found.")
	}
	if c.PropertyID != md.PropertyID || !md.Live {
		return c, md, apperrors.NotFound("CONTEXT_NOT_FOUND", "Communication context not found.")
	}
	if err = m.current(md); err != nil {
		return c, md, err
	}
	return c, md, nil
}

func (m *Module) event(ctx context.Context, q commands.Querier, c Context) (events.Envelope, error) {
	var active int
	if err := q.QueryRow(ctx, `SELECT count(*) FROM context_participants WHERE context_id=$1 AND revoked_at IS NULL`, c.ID).Scan(&active); err != nil {
		return events.Envelope{}, err
	}
	return m.rt.Event(ctx, "property_manager.context.updated.v1", "communication_context", c.ID, map[string]any{"context_id": c.ID, "mandate_source": c.MandateSource,
		"mandate_id": c.MandateID, "property_id": c.PropertyID, "state": c.State, "participants": active})
}

func pathID(r *http.Request, key string) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, key))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical " + key + " is required.")
	}
	return id, nil
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, err := ids.ParseV7(q.Get("mandate_id"))
	source := q.Get("mandate_source")
	if err != nil || (source != "OWNER" && source != "BUSINESS") {
		domainkit.Fail(w, r, apperrors.InvalidRequest("mandate_source (OWNER or BUSINESS) and a canonical mandate_id are required."))
		return
	}
	ctx := r.Context()
	md, err := commands.ResolveMandate(ctx, m.rt, m.rt.Pool, source, id, firms.CapReport)
	if err == nil {
		err = m.current(md)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	limit, before, last, err := api.BeforePage(q, 200)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	// One statement keeps each participant list consistent with its context.
	rows, err := m.rt.Pool.Query(ctx, `SELECT `+cols+`,created_at,
 (SELECT coalesce(jsonb_agg(jsonb_build_object('id',p.id,'participant_domain',p.participant_domain,'participant_ref',p.participant_ref,
 'role',p.role,'granted_at',p.granted_at,'revoked_at',p.revoked_at,'revoked_reason',p.revoked_reason) ORDER BY p.granted_at,p.id),'[]'::jsonb)
 FROM context_participants p WHERE p.context_id=c.id)
 FROM communication_contexts c WHERE mandate_source=$1 AND mandate_id=$2 AND property_id=$3
 AND ($4::timestamptz IS NULL OR (created_at,id)<($4,$5::uuid))
 ORDER BY created_at DESC,id DESC LIMIT $6`, source, id, md.PropertyID, before, last, limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	var next *string
	var at time.Time
	out := []Context{}
	for rows.Next() {
		if len(out) == limit {
			next = api.BeforeCursor(at, out[len(out)-1].ID)
			break
		}
		var c Context
		var raw []byte
		if err = rows.Scan(&c.ID, &c.MandateSource, &c.MandateID, &c.PropertyID, &c.Purpose, &c.SubjectRef, &c.Title, &c.ExternalRef, &c.State, &c.Version, &at, &raw); err == nil {
			err = json.Unmarshal(raw, &c.Participants)
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		c.JoinAvailable, c.JoinReason = false, "CF_MEET_NOT_ACTIVATED"
		out = append(out, c)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "next_cursor": next})
}

func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	var in contextInput
	m.rt.Command(w, r, "communication.context.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		md, err := commands.ResolveMandate(ctx, m.rt, tx, in.MandateSource, in.MandateID, firms.CapReport)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = m.current(md); err != nil {
			return domainkit.Change{}, err
		}
		var subject *string
		if s := strings.TrimSpace(in.SubjectRef); s != "" {
			subject = &s
		}
		id, actor := ids.New(), domainkit.ActorID(ctx)
		if _, err = tx.Exec(ctx, `INSERT INTO communication_contexts(id,mandate_source,mandate_id,property_id,purpose,subject_ref,title,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			id, md.Source, md.ID, md.PropertyID, in.Purpose, subject, strings.TrimSpace(in.Title), actor); err != nil {
			return domainkit.Change{}, err
		}
		// The manager is the first participant.
		if _, err = tx.Exec(ctx, `INSERT INTO context_participants(id,context_id,participant_domain,participant_ref,role,granted_by) VALUES($1,$2,'property-manager',$3,'MANAGER',$3)`,
			ids.New(), id, actor); err != nil {
			return domainkit.Change{}, err
		}
		c, err := m.load(ctx, tx, id, false)
		if err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.event(ctx, tx, c)
		return domainkit.Change{Status: http.StatusCreated, Body: c, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "communication.context_opened", TargetType: "communication_context", TargetID: id, Metadata: map[string]any{"purpose": in.Purpose}}}, err
	})
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "context_id")
	var c Context
	if err == nil {
		c, _, err = m.access(r.Context(), m.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, c)
}

func (m *Module) grant(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "context_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in participantInput
	m.rt.Command(w, r, "communication.participant.grant", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		c, _, err := m.access(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		switch {
		case c.State == "CLOSED":
			return domainkit.Change{}, apperrors.Conflict("CONTEXT_CLOSED", "The context is closed.")
		case !contains(domains, in.Domain) || !contains(roles, in.Role) || !domainRole(in.Domain, in.Role):
			return domainkit.Change{}, apperrors.InvalidRequest("participant_domain and role must be known values.")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO context_participants(id,context_id,participant_domain,participant_ref,role,granted_by) VALUES($1,$2,$3,$4,$5,$6)
			ON CONFLICT (context_id,participant_domain,participant_ref) WHERE revoked_at IS NULL DO NOTHING`, ids.New(), id, in.Domain, in.Ref, in.Role, domainkit.ActorID(ctx))
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.Conflict("ALREADY_PARTICIPANT", "This participant already has access.")
		}
		return m.changed(ctx, tx, id, http.StatusCreated, "communication.participant_granted", map[string]any{"participant_domain": in.Domain, "participant_ref": in.Ref, "role": in.Role})
	})
}

func (m *Module) revoke(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "context_id")
	var pid ids.ID
	if err == nil {
		pid, err = pathID(r, "participant_id")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in reasonInput
	m.rt.Command(w, r, "communication.participant.revoke", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, _, err := m.access(ctx, tx, id, true); err != nil {
			return domainkit.Change{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE context_participants SET revoked_at=now(),revoked_reason=$3 WHERE id=$1 AND context_id=$2 AND revoked_at IS NULL`, pid, id, nullStr(in.Reason))
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.NotFound("PARTICIPANT_NOT_FOUND", "No active participant with this id.")
		}
		return m.changed(ctx, tx, id, http.StatusOK, "communication.participant_revoked", map[string]any{"participant_id": pid})
	})
}

func (m *Module) close(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "context_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in reasonInput
	m.rt.Command(w, r, "communication.context.close", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		c, _, err := m.access(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if c.State == "CLOSED" {
			return domainkit.Change{}, apperrors.Conflict("CONTEXT_CLOSED", "The context is already closed.")
		}
		reason := nullStr(in.Reason)
		if reason == nil {
			r := "CONTEXT_CLOSED"
			reason = &r
		}
		if _, err = tx.Exec(ctx, `UPDATE context_participants SET revoked_at=now(),revoked_reason=$2 WHERE context_id=$1 AND revoked_at IS NULL`, id, *reason); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE communication_contexts SET state='CLOSED',closed_at=now() WHERE id=$1`, id); err != nil {
			return domainkit.Change{}, err
		}
		return m.changed(ctx, tx, id, http.StatusOK, "communication.context_closed", nil)
	})
}

func (m *Module) changed(ctx context.Context, tx pgx.Tx, id ids.ID, status int, action string, md map[string]any) (domainkit.Change, error) {
	if _, err := tx.Exec(ctx, `UPDATE communication_contexts SET version=version+1,updated_at=now() WHERE id=$1`, id); err != nil {
		return domainkit.Change{}, err
	}
	c, err := m.load(ctx, tx, id, false)
	if err != nil {
		return domainkit.Change{}, err
	}
	ev, err := m.event(ctx, tx, c)
	return domainkit.Change{Status: status, Body: c, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: action, TargetType: "communication_context", TargetID: id, Metadata: md}}, err
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func nullStr(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

// A role describes a reference in the corresponding service. An identifier
// from one service cannot be interpreted as a principal in a different one.
func domainRole(domain, role string) bool {
	switch domain {
	case "individual-owner":
		return role == "OWNER"
	case "business-operations":
		return role == "ORGANISATION" || role == "STAFF"
	case "property-manager":
		return role == "MANAGER" || role == "STAFF"
	case "marketplace":
		return role == "TENANT" || role == "GUEST"
	case "artisan":
		return role == "PROVIDER"
	case "professional-services":
		return role == "PROFESSIONAL" || role == "PROVIDER"
	}
	return false
}
