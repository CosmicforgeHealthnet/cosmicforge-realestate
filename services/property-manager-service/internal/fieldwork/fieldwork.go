// Package fieldwork is the PM-06 manager workspace (spec §§9, 11, 16): field
// tasks, inspections on versioned checklists, evidence references, the
// portfolio and dashboard read models, and offline sync with reconciliation.
// The source owns the property, the mandate and every authoritative decision;
// Media owns evidence bytes. A task is planned on a mandate the actor may act
// on (the manager named on it, or firm staff within effective scope), and
// nothing is mutated on a mandate that is not live or whose projection is
// stale until it is verified live at the source again.
package fieldwork

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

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

const (
	tag = "08 Fieldwork & Portfolio"
	// FreshFor is how long a mandate projection counts as fresh after PM
	// last heard from or verified the source; older ones need a live
	// readback before they drive a mutation.
	FreshFor = commands.FreshFor
)

// Module is the fieldwork bounded context.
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
		a(g, "/inspection-templates", 200, nil, m.listTemplates, "Inspection templates of the manager and their firms, with their latest checklist version."),
		a(p, "/inspection-templates", 201, templateInput{}, m.createTemplate, "Create an inspection template with checklist version 1 (independent manager, or firm.manage in the firm)."),
		a(p, "/inspection-templates/{template_id}/versions", 201, versionInput{}, m.createVersion, "Publish a new immutable checklist version."),
		a(p, "/field-tasks", 201, taskInput{}, m.createTask, "Plan a field task on a live, fresh mandate the actor may act on (kind decides the firm capability); optional assignee within scope."),
		a(g, "/field-tasks", 200, nil, m.listTasks, "Field tasks visible to the actor (own mandates, firm mandates, or assigned).",
			api.Param{Name: "state"}, api.Param{Name: "mandate_id"}, api.Param{Name: "limit"}, api.Param{Name: "offset"}, api.Param{Name: "firm_id"}, api.Param{Name: "assignee_id"}, api.Param{Name: "activity", Description: "CREATED or COMPLETED with activity_day."}, api.Param{Name: "activity_day", Description: "UTC calendar date, required with activity."}, api.Param{Name: "open", Description: "only = exclude completed and cancelled tasks before pagination"}, api.Param{Name: "overdue", Description: "only = past due and still open"}, api.Param{Name: "assigned", Description: "me = tasks assigned to the actor, unassigned = no assignee"}),
		a(g, "/field-tasks/{task_id}", 200, nil, m.getTask, "One task with history, evidence and inspection."),
		a(p, "/field-tasks/{task_id}/assign", 200, assignInput{}, m.assignTask, "Assign (or reassign) to an account within scope on the mandate."),
		a(p, "/field-tasks/{task_id}/start", 200, versionOnly{}, m.startTask, "The assignee starts work (mandate must be live)."),
		a(p, "/field-tasks/{task_id}/evidence", 201, evidenceInput{}, m.addEvidence, "Attach a Media evidence reference with its capture time (assignee, while in progress)."),
		a(p, "/field-tasks/{task_id}/submit", 200, versionOnly{}, m.submitTask, "Submit evidence for review (inspections need every required checklist item)."),
		a(p, "/field-tasks/{task_id}/review-start", 200, versionOnly{}, m.reviewStart, "Take the task into review (a different person from the assignee)."),
		a(p, "/field-tasks/{task_id}/review", 200, reviewInput{}, m.review, "Complete or send back for rework; prior evidence is kept."),
		a(p, "/field-tasks/{task_id}/block", 200, reasonInput{}, m.block, "Block with a reason (e.g. no access)."),
		a(p, "/field-tasks/{task_id}/unblock", 200, versionOnly{}, m.unblock, "Resume a blocked task where it was."),
		a(p, "/field-tasks/{task_id}/cancel", 200, reasonInput{}, m.cancel, "Cancel with a reason."),
		a(p, "/field-tasks/{task_id}/inspection", 201, inspectionInput{}, m.startInspection, "Start the inspection on the task's checklist version; location only with explicit consent."),
		a(p, "/field-tasks/{task_id}/inspection/responses", 200, responseInput{}, m.recordResponse, "Record one checklist item (result, severity, value, note, evidence)."),
		a(p, "/field-tasks/{task_id}/inspection/finish", 200, nil, m.finishInspection, "Finish the inspection; overall severity is the highest recorded."),
		a(g, "/portfolio", 200, nil, m.portfolio, "Mandates the actor works on with source id, version, last sync and freshness.",
			api.Param{Name: "limit"}, api.Param{Name: "offset"}, api.Param{Name: "freshness"}, api.Param{Name: "q", Description: "Partial property or mandate reference, up to 36 characters."}, api.Param{Name: "firm_id"}, api.Param{Name: "source"}, api.Param{Name: "property_id"}, api.Param{Name: "state"}),
		a(p, "/portfolio/{mandate_source}/{mandate_id}/refresh", 200, nil, m.refresh, "Verify a mandate live at its source; a live answer makes the projection fresh again."),
		a(g, "/dashboard", 200, nil, m.dashboard, "Current counts, schedule, workload, quick actions and 60 full UTC days of task creations and completions in current scope.",
			api.Param{Name: "from"}, api.Param{Name: "to"}, api.Param{Name: "firm_id"},
			api.Param{Name: "calendar_limit", Description: "Visit page size, 1–500."}, api.Param{Name: "calendar_after", Description: "Continue within the same schedule window and workspace."}, api.Param{Name: "calendar_zone", Description: "IANA zone for day totals. Defaults to UTC."}),
		a(p, "/offline-sync", 200, offlineInput{}, m.offlineSync, "Replay offline field operations with client operation ids and expected versions; stale or unauthorised ones become reconciliation tasks."),
		a(g, "/reconciliation-tasks", 200, nil, m.listReconciliation, "The actor's reconciliation tasks, with submission details only for visible current assignments.", api.Param{Name: "state"}, api.Param{Name: "firm_id"}, api.Param{Name: "limit"}, api.Param{Name: "cursor"}),
		a(p, "/reconciliation-tasks/{reconciliation_id}/resolve", 200, resolveInput{}, m.resolveReconciliation, "Resolve (after re-applying online) or discard a reconciliation task."),
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{{Type: "property_manager.task.updated.v1", Aggregate: "field_task", Payload: map[string]any{"task_id": api.UUID, "mandate_source": api.Enum("OWNER", "BUSINESS"),
		"mandate_id": api.UUID, "property_id": api.UUID, "kind": api.Str, "state": api.Str, "assignee_id": map[string]any{"type": []any{"string", "null"}, "format": "uuid"}, "version": api.Int},
		Required: []string{"task_id", "mandate_source", "mandate_id", "property_id", "kind", "state"}}}
}

// kindCapability is the firm capability a task kind needs on the mandate.
var kindCapability = map[string]string{
	"INSPECTION": firms.CapInspection, "METER_READING": firms.CapInspection, "CLEANING_CHECK": firms.CapInspection, "SECURITY_CHECK": firms.CapInspection,
	"WASTE_CHECK": firms.CapInspection, "KEY_HANDOVER": firms.CapInspection, "VIEWING_OPENING": firms.CapViewing, "PROVIDER_ACCESS": firms.CapMaintenance,
	"MAINTENANCE_FOLLOW_UP": firms.CapMaintenance, "GENERAL": firms.CapReport,
}

func pathID(r *http.Request, name string) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, name))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical " + name + " is required.")
	}
	return id, nil
}

// canAct reports whether account may act with capability on the mandate.
func (m *Module) canAct(ctx context.Context, q commands.Querier, md commands.Mandate, account ids.ID, capability string) (bool, string, error) {
	if md.FirmID == nil && account == md.ManagerAccountID {
		return true, "MANAGER", nil
	}
	if md.FirmID == nil {
		return false, "NOT_IN_SCOPE", nil
	}
	d, err := firms.Authorize(ctx, q, *md.FirmID, account, capability, &firms.MandateRef{Source: md.Source, ID: md.ID}, m.rt.Now())
	if err != nil {
		return false, "", err
	}
	return d.Allowed, d.Reason, nil
}

// usable checks the mandate is live and fresh enough to drive a mutation.
func (m *Module) usable(md commands.Mandate) error {
	if !md.Live {
		return apperrors.PermissionDenied(md.NotLiveReason)
	}
	if m.rt.Now().Sub(md.SyncedAt) > FreshFor {
		return apperrors.Conflict("MANDATE_STALE", "The mandate has not been verified at its source recently; refresh it (POST /portfolio/{source}/{id}/refresh) before changing work on it.")
	}
	return nil
}

// ---- templates ----

// ChecklistItem is one checklist question.
type ChecklistItem struct {
	Key      string `json:"key" schema:"required,pattern=^[a-z][a-z0-9_]{1,63}$"`
	Label    string `json:"label" schema:"required,min=3,max=200"`
	Type     string `json:"type" schema:"required,enum=PASS_FAIL|READING|TEXT|PHOTO"`
	Required bool   `json:"required"`
}

type templateInput struct {
	FirmID *ids.ID         `json:"firm_id,omitempty"`
	Key    string          `json:"key" schema:"required,pattern=^[A-Z][A-Z0-9_]{2,63}$"`
	Name   string          `json:"name" schema:"required,min=3,max=120"`
	Kind   string          `json:"kind" schema:"required,enum=ROUTINE|MOVE_IN|MOVE_OUT|COMMON_AREA|UTILITY|SAFETY|CLEANING|SECURITY|CONDITION"`
	Items  []ChecklistItem `json:"items" schema:"required,maxItems=200"`
}

type versionInput struct {
	BaseVersionID *ids.ID         `json:"base_version_id,omitempty"`
	Items         []ChecklistItem `json:"items" schema:"required,maxItems=200"`
}

// Template is an inspection template with its latest version.
type Template struct {
	ID        ids.ID          `json:"id"`
	OwnerType string          `json:"owner_type"`
	OwnerID   ids.ID          `json:"owner_id"`
	Key       string          `json:"key"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	VersionID ids.ID          `json:"version_id"`
	Number    int             `json:"version_number"`
	Items     []ChecklistItem `json:"items"`
}

func validItems(items []ChecklistItem) error {
	if len(items) == 0 || len(items) > 200 {
		return apperrors.InvalidRequest("A checklist needs 1-200 items.")
	}
	seen := map[string]bool{}
	for _, it := range items {
		if it.Key == "" || seen[it.Key] || len(it.Label) < 3 || !slices.Contains([]string{"PASS_FAIL", "READING", "TEXT", "PHOTO"}, it.Type) {
			return apperrors.InvalidRequest("Each checklist item needs a unique key, a label and a type (PASS_FAIL, READING, TEXT, PHOTO).")
		}
		seen[it.Key] = true
	}
	return nil
}

// templateOwner resolves who owns a template the actor manages.
func (m *Module) templateOwner(ctx context.Context, q commands.Querier, firm *ids.ID) (string, ids.ID, error) {
	actor := domainkit.ActorID(ctx)
	if firm == nil {
		return "ACCOUNT", actor, nil
	}
	mem, err := firms.LiveMember(ctx, q, *firm, actor, m.rt.Now())
	if errors.Is(err, firms.ErrNotMember) {
		return "", ids.Nil, apperrors.NotFound("FIRM_NOT_FOUND", "Firm not found.")
	}
	if err != nil {
		return "", ids.Nil, err
	}
	if !mem.Has(firms.CapFirmManage) {
		return "", ids.Nil, apperrors.PermissionDenied("Managing firm templates needs firm.manage.")
	}
	return "FIRM", *firm, nil
}

func (m *Module) loadTemplate(ctx context.Context, q commands.Querier, id ids.ID) (Template, error) {
	var t Template
	err := q.QueryRow(ctx, `SELECT t.id,t.owner_type,t.owner_id,t.key,t.name,t.kind,v.id,v.number,v.items FROM inspection_templates t
		JOIN checklist_versions v ON v.template_id=t.id WHERE t.id=$1 ORDER BY v.number DESC LIMIT 1`, id).Scan(&t.ID, &t.OwnerType, &t.OwnerID, &t.Key, &t.Name, &t.Kind, &t.VersionID, &t.Number, &t.Items)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, apperrors.NotFound("TEMPLATE_NOT_FOUND", "Inspection template not found.")
	}
	return t, err
}

func (m *Module) createTemplate(w http.ResponseWriter, r *http.Request) {
	var in templateInput
	m.rt.Command(w, r, "fieldwork.template.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := validItems(in.Items); err != nil {
			return domainkit.Change{}, err
		}
		ownerType, ownerID, err := m.templateOwner(ctx, tx, in.FirmID)
		if err != nil {
			return domainkit.Change{}, err
		}
		id, vid := ids.New(), ids.New()
		raw, _ := json.Marshal(in.Items)
		if _, err = tx.Exec(ctx, `INSERT INTO inspection_templates(id,owner_type,owner_id,key,name,kind,created_by) VALUES($1,$2,$3,$4,$5,$6,$7)`, id, ownerType, ownerID, in.Key, strings.TrimSpace(in.Name), in.Kind, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, uniqueAs(err, "TEMPLATE_KEY_TAKEN", "A template with this key exists.")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO checklist_versions(id,template_id,number,items,created_by) VALUES($1,$2,1,$3,$4)`, vid, id, raw, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		t, err := m.loadTemplate(ctx, tx, id)
		return domainkit.Change{Status: http.StatusCreated, Body: t, Audit: &audit.Event{Action: "fieldwork.template_created", TargetType: "inspection_template", TargetID: id}}, err
	})
}

func (m *Module) createVersion(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "template_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in versionInput
	m.rt.Command(w, r, "fieldwork.template.version", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := validItems(in.Items); err != nil {
			return domainkit.Change{}, err
		}
		t, err := m.loadTemplate(ctx, tx, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		var firm *ids.ID
		if t.OwnerType == "FIRM" {
			firm = &t.OwnerID
		}
		ownerType, ownerID, err := m.templateOwner(ctx, tx, firm)
		if err != nil || ownerType != t.OwnerType || ownerID != t.OwnerID {
			return domainkit.Change{}, apperrors.NotFound("TEMPLATE_NOT_FOUND", "Inspection template not found.")
		}
		if in.BaseVersionID != nil && *in.BaseVersionID != t.VersionID {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The checklist changed. Reload before publishing a revision.")
		}
		raw, _ := json.Marshal(in.Items)
		if _, err = tx.Exec(ctx, `INSERT INTO checklist_versions(id,template_id,number,items,created_by) VALUES($1,$2,$3,$4,$5)`, ids.New(), id, t.Number+1, raw, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, uniqueAs(err, "VERSION_CONFLICT", "The checklist changed. Reload before publishing.")
		}
		t, err = m.loadTemplate(ctx, tx, id)
		return domainkit.Change{Status: http.StatusCreated, Body: t, Audit: &audit.Event{Action: "fieldwork.template_versioned", TargetType: "inspection_template", TargetID: id, Metadata: map[string]any{"number": t.Number}}}, err
	})
}

func (m *Module) listTemplates(w http.ResponseWriter, r *http.Request) {
	actor := domainkit.ActorID(r.Context())
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT t.id,t.owner_type,t.owner_id,t.key,t.name,t.kind,v.id,v.number,v.items
 FROM inspection_templates t JOIN LATERAL (
 SELECT id,number,items FROM checklist_versions WHERE template_id=t.id ORDER BY number DESC LIMIT 1
 ) v ON true WHERE (t.owner_type='ACCOUNT' AND t.owner_id=$1)
 OR (t.owner_type='FIRM' AND t.owner_id IN (SELECT firm_id FROM staff_memberships WHERE account_id=$1 AND state='ACTIVE' AND effective_from<=$2 AND (effective_to IS NULL OR effective_to>$2))) ORDER BY t.created_at DESC,t.id LIMIT 200`, actor, m.rt.Now())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Template{}
	for rows.Next() {
		var t Template
		if err = rows.Scan(&t.ID, &t.OwnerType, &t.OwnerID, &t.Key, &t.Name, &t.Kind, &t.VersionID, &t.Number, &t.Items); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, t)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

func uniqueAs(err error, code, msg string) error {
	if err != nil && strings.Contains(err.Error(), "23505") {
		return apperrors.Conflict(code, msg)
	}
	return err
}

// ---- tasks ----

// Task is a field task.
type Task struct {
	FirmID            *ids.ID         `json:"firm_id"`
	ID                ids.ID          `json:"id"`
	MandateSource     string          `json:"mandate_source"`
	MandateID         ids.ID          `json:"mandate_id"`
	PropertyID        ids.ID          `json:"property_id"`
	UnitID            *ids.ID         `json:"unit_id"`
	Kind              string          `json:"kind"`
	Capability        string          `json:"capability"`
	Title             string          `json:"title"`
	Description       string          `json:"description"`
	Priority          string          `json:"priority"`
	State             string          `json:"state"`
	AssigneeID        *ids.ID         `json:"assignee_id"`
	ReviewerID        *ids.ID         `json:"reviewer_id"`
	ScheduledStart    *time.Time      `json:"scheduled_start"`
	DurationMinutes   *int            `json:"duration_minutes"`
	Timezone          string          `json:"timezone"`
	DueAt             *time.Time      `json:"due_at"`
	StartedAt         *time.Time      `json:"started_at"`
	CompletedAt       *time.Time      `json:"completed_at"`
	TemplateVersionID *ids.ID         `json:"template_version_id"`
	BlockedReason     *string         `json:"blocked_reason"`
	CreatedBy         ids.ID          `json:"created_by"`
	Version           int64           `json:"version"`
	CreatedAt         time.Time       `json:"created_at"`
	History           []TaskEvent     `json:"history,omitempty"`
	Evidence          []Evidence      `json:"evidence,omitempty"`
	Inspection        json.RawMessage `json:"inspection,omitempty"`
	ownerType         string
	ownerID           ids.ID
}

// TaskEvent is one state change.
type TaskEvent struct {
	From      *string   `json:"from_state"`
	To        string    `json:"to_state"`
	Reason    *string   `json:"reason"`
	ActorID   *ids.ID   `json:"actor_id"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
}

// Evidence is an evidence reference.
type Evidence struct {
	MediaID     ids.ID    `json:"media_id"`
	Kind        string    `json:"kind"`
	CapturedAt  time.Time `json:"captured_at"`
	Note        *string   `json:"note"`
	SubmittedBy ids.ID    `json:"submitted_by"`
}

const taskCols = `id,mandate_source,mandate_id,property_id,unit_id,kind,capability,title,description,priority,state,assignee_id,reviewer_id,scheduled_start,duration_minutes,timezone,
	due_at,started_at,completed_at,template_version_id,blocked_reason,created_by,version,created_at,manager_owner_type,manager_owner_id`

func scanTask(row pgx.Row) (Task, error) {
	var t Task
	err := row.Scan(&t.ID, &t.MandateSource, &t.MandateID, &t.PropertyID, &t.UnitID, &t.Kind, &t.Capability, &t.Title, &t.Description, &t.Priority, &t.State, &t.AssigneeID, &t.ReviewerID,
		&t.ScheduledStart, &t.DurationMinutes, &t.Timezone, &t.DueAt, &t.StartedAt, &t.CompletedAt, &t.TemplateVersionID, &t.BlockedReason, &t.CreatedBy, &t.Version, &t.CreatedAt, &t.ownerType, &t.ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, apperrors.NotFound("TASK_NOT_FOUND", "Task not found.")
	}
	if err == nil && t.ownerType == "FIRM" {
		t.FirmID = &t.ownerID
	}
	return t, err
}

type taskInput struct {
	MandateSource     string     `json:"mandate_source" schema:"required,enum=OWNER|BUSINESS"`
	MandateID         ids.ID     `json:"mandate_id" schema:"required"`
	Kind              string     `json:"kind" schema:"required,enum=INSPECTION|METER_READING|CLEANING_CHECK|SECURITY_CHECK|WASTE_CHECK|VIEWING_OPENING|PROVIDER_ACCESS|KEY_HANDOVER|MAINTENANCE_FOLLOW_UP|GENERAL"`
	Title             string     `json:"title" schema:"required,min=3,max=200"`
	Description       string     `json:"description,omitempty" schema:"max=4000"`
	Priority          string     `json:"priority,omitempty" schema:"enum=LOW|NORMAL|HIGH|URGENT"`
	UnitID            *ids.ID    `json:"unit_id,omitempty"`
	ScheduledStart    *time.Time `json:"scheduled_start,omitempty"`
	DurationMinutes   *int       `json:"duration_minutes,omitempty" schema:"min=5,max=1440"`
	Timezone          string     `json:"timezone,omitempty" schema:"max=64"`
	DueAt             *time.Time `json:"due_at,omitempty"`
	AssigneeID        *ids.ID    `json:"assignee_id,omitempty"`
	TemplateVersionID *ids.ID    `json:"template_version_id,omitempty"`
}

type versionOnly struct {
	Version int64 `json:"version" schema:"required"`
}

type assignInput struct {
	AssigneeID ids.ID `json:"assignee_id" schema:"required"`
	Version    int64  `json:"version" schema:"required"`
}

type reasonInput struct {
	Version int64  `json:"version" schema:"required"`
	Reason  string `json:"reason" schema:"required,min=3,max=500"`
}

type reviewInput struct {
	Version  int64  `json:"version" schema:"required"`
	Decision string `json:"decision" schema:"required,enum=COMPLETE|REWORK"`
	Note     string `json:"note,omitempty" schema:"max=1000"`
}

type evidenceInput struct {
	MediaID    ids.ID    `json:"media_id" schema:"required"`
	Kind       string    `json:"kind" schema:"required,enum=PHOTO|VIDEO|DOCUMENT|READING"`
	CapturedAt time.Time `json:"captured_at" schema:"required"`
	Note       string    `json:"note,omitempty" schema:"max=500"`
}

func (m *Module) taskEvent(ctx context.Context, t Task) (events.Envelope, error) {
	return m.rt.Event(ctx, "property_manager.task.updated.v1", "field_task", t.ID, map[string]any{"task_id": t.ID, "mandate_source": t.MandateSource, "mandate_id": t.MandateID,
		"property_id": t.PropertyID, "kind": t.Kind, "state": t.State, "assignee_id": t.AssigneeID, "version": t.Version})
}

func (m *Module) history(ctx context.Context, tx pgx.Tx, task ids.ID, from, to, reason, source string) error {
	var f, rs *string
	if from != "" {
		f = &from
	}
	if reason != "" {
		rs = &reason
	}
	actor := domainkit.ActorID(ctx)
	var a *ids.ID
	if !actor.IsZero() {
		a = &actor
	}
	_, err := tx.Exec(ctx, `INSERT INTO field_task_history(id,task_id,from_state,to_state,reason,actor_id,source) VALUES($1,$2,$3,$4,$5,$6,$7)`, ids.New(), task, f, to, rs, a, source)
	return err
}

func (m *Module) createTask(w http.ResponseWriter, r *http.Request) {
	var in taskInput
	m.rt.Command(w, r, "fieldwork.task.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		capability, ok := kindCapability[in.Kind]
		if !ok {
			return domainkit.Change{}, apperrors.InvalidRequest("Unknown task kind.")
		}
		md, err := commands.ResolveMandate(ctx, m.rt, tx, in.MandateSource, in.MandateID, capability)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = m.usable(md); err != nil {
			return domainkit.Change{}, err
		}
		if in.Kind == "INSPECTION" && in.TemplateVersionID == nil {
			return domainkit.Change{}, apperrors.InvalidRequest("An inspection task needs template_version_id.")
		}
		if in.AssigneeID != nil && *in.AssigneeID != domainkit.ActorID(ctx) && md.FirmID != nil {
			if _, err = commands.ResolveMandate(ctx, m.rt, tx, md.Source, md.ID, firms.CapDispatch); err != nil {
				return domainkit.Change{}, err
			}
		}
		if in.TemplateVersionID != nil {
			var exists bool
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM checklist_versions v JOIN inspection_templates t ON t.id=v.template_id WHERE v.id=$1
				AND ((t.owner_type='ACCOUNT' AND t.owner_id=$2) OR (t.owner_type='FIRM' AND t.owner_id=$3)))`, *in.TemplateVersionID, md.ManagerAccountID, md.FirmID).Scan(&exists); err != nil {
				return domainkit.Change{}, err
			}
			if !exists {
				return domainkit.Change{}, apperrors.NotFound("TEMPLATE_NOT_FOUND", "The checklist version is not one of this manager's templates.")
			}
		}
		if in.Timezone == "" {
			in.Timezone = "Africa/Lagos"
		}
		if _, err = time.LoadLocation(in.Timezone); err != nil {
			return domainkit.Change{}, apperrors.InvalidRequest("timezone must be an IANA zone such as Africa/Lagos.")
		}
		if in.Priority == "" {
			in.Priority = "NORMAL"
		}
		state := "PLANNED"
		if in.AssigneeID != nil {
			ok, reason, err := m.canAct(ctx, tx, md, *in.AssigneeID, capability)
			if err != nil {
				return domainkit.Change{}, err
			}
			if !ok {
				return domainkit.Change{}, apperrors.Unprocessable("ASSIGNEE_NOT_IN_SCOPE", "The assignee cannot do "+capability+" on this mandate ("+reason+").")
			}
			state = "ASSIGNED"
		}
		ownerType, ownerID := "ACCOUNT", md.ManagerAccountID
		if md.FirmID != nil {
			ownerType, ownerID = "FIRM", *md.FirmID
		}
		id := ids.New()
		if _, err = tx.Exec(ctx, `INSERT INTO field_tasks(id,mandate_source,mandate_id,manager_owner_type,manager_owner_id,property_id,unit_id,kind,capability,title,description,priority,state,assignee_id,
				scheduled_start,duration_minutes,timezone,due_at,template_version_id,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)`,
			id, md.Source, md.ID, ownerType, ownerID, md.PropertyID, in.UnitID, in.Kind, capability, strings.TrimSpace(in.Title), in.Description, in.Priority, state, in.AssigneeID,
			in.ScheduledStart, in.DurationMinutes, in.Timezone, in.DueAt, in.TemplateVersionID, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.history(ctx, tx, id, "", state, "", "ONLINE"); err != nil {
			return domainkit.Change{}, err
		}
		t, err := m.loadTask(ctx, tx, id, false)
		if err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.taskEvent(ctx, t)
		return domainkit.Change{Status: http.StatusCreated, Body: t, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "fieldwork.task_created", TargetType: "field_task", TargetID: id, Metadata: map[string]any{"mandate_id": md.ID, "kind": in.Kind}}}, err
	})
}

func (m *Module) loadTask(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id ids.ID, lock bool) (Task, error) {
	sql := `SELECT ` + taskCols + ` FROM field_tasks WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	t, err := scanTask(q.QueryRow(ctx, sql, id))
	if err != nil {
		return t, err
	}
	rows, err := q.Query(ctx, `SELECT from_state,to_state,reason,actor_id,source,created_at FROM field_task_history WHERE task_id=$1 ORDER BY created_at,id`, id)
	if err != nil {
		return t, err
	}
	t.History = []TaskEvent{}
	for rows.Next() {
		var e TaskEvent
		if err = rows.Scan(&e.From, &e.To, &e.Reason, &e.ActorID, &e.Source, &e.CreatedAt); err != nil {
			rows.Close()
			return t, err
		}
		t.History = append(t.History, e)
	}
	rows.Close()
	rows, err = q.Query(ctx, `SELECT media_id,kind,captured_at,note,submitted_by FROM task_evidence WHERE task_id=$1 ORDER BY created_at,id`, id)
	if err != nil {
		return t, err
	}
	t.Evidence = []Evidence{}
	for rows.Next() {
		var e Evidence
		if err = rows.Scan(&e.MediaID, &e.Kind, &e.CapturedAt, &e.Note, &e.SubmittedBy); err != nil {
			rows.Close()
			return t, err
		}
		t.Evidence = append(t.Evidence, e)
	}
	rows.Close()
	var raw []byte
	err = q.QueryRow(ctx, `SELECT jsonb_build_object('id',i.id,'checklist_version_id',i.checklist_version_id,'inspector_id',i.inspector_id,'started_at',i.started_at,'finished_at',i.finished_at,
		'items',v.items,'location_consented',i.location_consented,'overall_severity',i.overall_severity,'responses',coalesce((SELECT jsonb_agg(jsonb_build_object('item_key',r.item_key,'result',r.result,'severity',r.severity,
		'value',r.value,'note',r.note,'evidence_media',r.evidence_media,'recorded_at',r.recorded_at) ORDER BY r.item_key) FROM checklist_responses r WHERE r.inspection_id=i.id),'[]'::jsonb))
		FROM inspections i JOIN checklist_versions v ON v.id=i.checklist_version_id WHERE i.task_id=$1`, id).Scan(&raw)
	if err == nil {
		t.Inspection = raw
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return t, err
	}
	return t, nil
}

// visible reports whether the actor may see the task (and act when act).
func (m *Module) access(ctx context.Context, tx pgx.Tx, t Task) (commands.Mandate, error) {
	md, err := commands.ResolveMandate(ctx, m.rt, tx, t.MandateSource, t.MandateID, t.Capability)
	if err != nil {
		return md, apperrors.NotFound("TASK_NOT_FOUND", "Task not found.")
	}
	return md, nil
}

func (m *Module) getTask(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "task_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	t, err := m.loadTask(ctx, m.rt.Pool, id, false)
	if err == nil {
		_, err = commands.ResolveMandate(ctx, m.rt, m.rt.Pool, t.MandateSource, t.MandateID, firms.CapReport)
		if err != nil {
			_, err = commands.ResolveMandate(ctx, m.rt, m.rt.Pool, t.MandateSource, t.MandateID, firms.CapDispatch)
		}
		if err != nil && t.AssigneeID != nil && *t.AssigneeID == domainkit.ActorID(ctx) {
			_, err = commands.ResolveMandate(ctx, m.rt, m.rt.Pool, t.MandateSource, t.MandateID, t.Capability)
		}
		if err != nil {
			err = apperrors.NotFound("TASK_NOT_FOUND", "Task not found.")
		}
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, t)
}

// Lists and dashboard totals must use the same time-bound staff scope.
const openTasks = " AND t.state NOT IN ('COMPLETED','CANCELLED')"

const taskVisibility = `((t.manager_owner_type='ACCOUNT' AND t.manager_owner_id=$1)
 OR (t.manager_owner_type='FIRM' AND EXISTS(
 SELECT 1 FROM staff_memberships s JOIN firm_roles ro ON ro.id=s.role_id JOIN manager_firms f ON f.id=s.firm_id
 WHERE s.account_id=$1 AND s.firm_id=t.manager_owner_id AND s.state='ACTIVE' AND f.state='ACTIVE'
 AND s.effective_from<=now() AND (s.effective_to IS NULL OR s.effective_to>now())
 AND ( (ro.all_mandates AND (t.capability=ANY(ro.capabilities) OR 'dispatch.assign'=ANY(ro.capabilities) OR 'report.submit'=ANY(ro.capabilities)))
 OR EXISTS(SELECT 1 FROM staff_scope_grants g WHERE g.membership_id=s.id AND g.state='ACTIVE'
 AND g.mandate_source=t.mandate_source AND g.mandate_id=t.mandate_id
 AND g.effective_from<=now() AND (g.effective_to IS NULL OR g.effective_to>now())
 AND ((t.assignee_id=$1 AND t.capability=ANY(ro.capabilities) AND t.capability=ANY(g.capabilities))
 OR ('dispatch.assign'=ANY(ro.capabilities) AND 'dispatch.assign'=ANY(g.capabilities))))))))`

func (m *Module) listTasks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	q := r.URL.Query()
	args := []any{actor}
	limit, offset, err := pageBounds(q)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	where := taskVisibility
	if q.Has("activity") || q.Has("activity_day") {
		day, err := time.Parse(time.DateOnly, q.Get("activity_day"))
		col := map[string]string{"CREATED": "created_at", "COMPLETED": "completed_at"}[q.Get("activity")]
		if err != nil || col == "" {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose CREATED or COMPLETED and a valid UTC activity_day."))
			return
		}
		where += " AND t." + col + ">=$2 AND t." + col + "<$3"
		args = append(args, day, day.AddDate(0, 0, 1))
	}
	if q.Has("open") {
		if len(q["open"]) != 1 || q.Get("open") != "only" || q.Get("state") == "COMPLETED" || q.Get("state") == "CANCELLED" || q.Get("activity") == "COMPLETED" {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose open=only without a terminal state or completion date."))
			return
		}
		where += openTasks
	}
	if only := q.Get("overdue"); only != "" {
		if only != "only" {
			domainkit.Fail(w, r, apperrors.InvalidRequest("overdue must be only."))
			return
		}
		where += ` AND t.due_at<now()` + openTasks
	}
	if q.Get("assigned") == "unassigned" && !q.Has("assignee_id") && len(q["assigned"]) == 1 {
		where += " AND t.assignee_id IS NULL"
	} else if (q.Get("assigned") != "" && q.Get("assigned") != "me") || len(q["assigned"]) > 1 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose assigned=me or unassigned without an assignee id."))
		return
	}
	for _, filter := range []string{"firm_id", "assignee_id"} {
		if value := q.Get(filter); value != "" {
			id, err := ids.ParseV7(value)
			if err != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest(filter+" must be a canonical id."))
				return
			}
			args = append(args, id)
			if filter == "firm_id" {
				where += ` AND t.manager_owner_type='FIRM' AND t.manager_owner_id=$`
			} else {
				where += ` AND t.assignee_id=$`
			}
			where += itoa(len(args))
		}
	}
	if q.Get("assigned") == "me" {
		where += ` AND t.assignee_id=$1`
	}
	if s := q.Get("state"); s != "" {
		args = append(args, s)
		where += ` AND t.state=$` + itoa(len(args))
	}
	if s := q.Get("mandate_id"); s != "" {
		id, err := ids.ParseV7(s)
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("mandate_id must be a canonical id."))
			return
		}
		args = append(args, id)
		where += ` AND t.mandate_id=$` + itoa(len(args))
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT `+prefixed(taskCols, "t.")+` FROM field_tasks t WHERE `+where+` ORDER BY coalesce(t.scheduled_start,t.created_at),t.id LIMIT `+strconv.Itoa(limit+1)+" OFFSET "+strconv.Itoa(offset), args...)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, t)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out[:min(limit, len(out))], "has_more": len(out) > limit})
}

func itoa(n int) string { return strconv.Itoa(n) }

func prefixed(cols, p string) string {
	parts := strings.Split(strings.ReplaceAll(cols, "\n", ""), ",")
	for i, c := range parts {
		parts[i] = p + strings.TrimSpace(c)
	}
	return strings.Join(parts, ",")
}

// transition is one task state change by the actor, in tx.
type transition struct {
	from    []string
	to      string
	check   func(ctx context.Context, tx pgx.Tx, t *Task, md commands.Mandate) error
	set     string // extra SET clause; $3 binds setArg
	setArg  any
	reason  string
	action  string
	offline bool
}

// move applies tr to the task (version-checked).
func (m *Module) move(ctx context.Context, tx pgx.Tx, id ids.ID, version int64, tr transition) (Task, events.Envelope, error) {
	t, err := m.loadTask(ctx, tx, id, true)
	if err != nil {
		return t, events.Envelope{}, err
	}
	required := t.Capability
	switch tr.action {
	case "task_assigned", "task_cancelled":
		required = firms.CapDispatch
	case "task_review_started", "task_reviewed":
		required = firms.CapReport
	case "task_blocked", "task_unblocked":
		if t.AssigneeID == nil || *t.AssigneeID != domainkit.ActorID(ctx) {
			required = firms.CapDispatch
		}
	}
	md, err := commands.ResolveMandate(ctx, m.rt, tx, t.MandateSource, t.MandateID, required)
	if err != nil {
		return t, events.Envelope{}, err
	}
	if tr.action != "task_cancelled" {
		if err = m.usable(md); err != nil {
			return t, events.Envelope{}, err
		}
	}
	switch {
	case t.Version != version:
		return t, events.Envelope{}, apperrors.Conflict("VERSION_CONFLICT", "The task changed; reload and retry.")
	case !slices.Contains(tr.from, t.State):
		return t, events.Envelope{}, apperrors.Conflict("INVALID_TRANSITION", "The task is "+t.State+".")
	}
	if tr.check != nil {
		if err = tr.check(ctx, tx, &t, md); err != nil {
			return t, events.Envelope{}, err
		}
	}
	set := `state=$2`
	args := []any{id, tr.to}
	if tr.set != "" {
		set += `,` + tr.set
		if strings.Contains(tr.set, "$3") {
			args = append(args, tr.setArg)
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE field_tasks SET `+set+`,version=version+1,updated_at=now() WHERE id=$1`, args...); err != nil {
		return t, events.Envelope{}, err
	}
	source := "ONLINE"
	if tr.offline {
		source = "OFFLINE_SYNC"
	}
	if err = m.history(ctx, tx, id, t.State, tr.to, tr.reason, source); err != nil {
		return t, events.Envelope{}, err
	}
	if t, err = m.loadTask(ctx, tx, id, false); err != nil {
		return t, events.Envelope{}, err
	}
	ev, err := m.taskEvent(ctx, t)
	return t, ev, err
}

func (v *versionOnly) vp() int64 { return v.Version }
func (v *assignInput) vp() int64 { return v.Version }
func (v *reasonInput) vp() int64 { return v.Version }
func (v *reviewInput) vp() int64 { return v.Version }

type ptrVer interface{ vp() int64 }

func (m *Module) cmd(w http.ResponseWriter, r *http.Request, scope string, in ptrVer, build func(ctx context.Context) transition) {
	id, err := pathID(r, "task_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, scope, in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tr := build(ctx)
		t, ev, err := m.move(ctx, tx, id, in.vp(), tr)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: t, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "fieldwork." + tr.action, TargetType: "field_task", TargetID: id, Metadata: map[string]any{"state": t.State}}}, nil
	})
}

func assigneeOnly(ctx context.Context, t *Task) error {
	if t.AssigneeID == nil || *t.AssigneeID != domainkit.ActorID(ctx) {
		return apperrors.PermissionDenied("Only the assignee does this.")
	}
	return nil
}

func (m *Module) assignTask(w http.ResponseWriter, r *http.Request) {
	var in assignInput
	m.cmd(w, r, "fieldwork.task.assign", &in, func(ctx context.Context) transition {
		return transition{from: []string{"PLANNED", "ASSIGNED", "REWORK", "BLOCKED"}, to: "ASSIGNED", action: "task_assigned", set: `assignee_id=$3,blocked_reason=NULL,reviewer_id=NULL`, setArg: in.AssigneeID,
			check: func(ctx context.Context, tx pgx.Tx, t *Task, md commands.Mandate) error {
				if err := m.usable(md); err != nil {
					return err
				}
				ok, reason, err := m.canAct(ctx, tx, md, in.AssigneeID, t.Capability)
				if err != nil {
					return err
				}
				if !ok {
					return apperrors.Unprocessable("ASSIGNEE_NOT_IN_SCOPE", "The assignee cannot do "+t.Capability+" on this mandate ("+reason+").")
				}
				return nil
			}}
	})
}

func (m *Module) startTask(w http.ResponseWriter, r *http.Request) {
	var in versionOnly
	m.cmd(w, r, "fieldwork.task.start", &in, func(ctx context.Context) transition {
		return transition{from: []string{"ASSIGNED", "REWORK"}, to: "IN_PROGRESS", action: "task_started", set: `started_at=coalesce(started_at,$3)`, setArg: m.rt.Now(),
			check: func(ctx context.Context, tx pgx.Tx, t *Task, md commands.Mandate) error {
				if err := assigneeOnly(ctx, t); err != nil {
					return err
				}
				return m.usable(md)
			}}
	})
}

func (m *Module) addEvidence(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "task_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in evidenceInput
	m.rt.Command(w, r, "fieldwork.task.evidence", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		t, err := m.loadTask(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if _, err = m.access(ctx, tx, t); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.attachEvidence(ctx, tx, t, in); err != nil {
			return domainkit.Change{}, err
		}
		t, err = m.loadTask(ctx, tx, id, false)
		return domainkit.Change{Status: http.StatusCreated, Body: t, Audit: &audit.Event{Action: "fieldwork.evidence_added", TargetType: "field_task", TargetID: id, Metadata: map[string]any{"media_id": in.MediaID}}}, err
	})
}

// attachEvidence records an evidence reference (no fabricated capture time).
func (m *Module) attachEvidence(ctx context.Context, tx pgx.Tx, t Task, in evidenceInput) error {
	if err := assigneeOnly(ctx, &t); err != nil {
		return err
	}
	switch {
	case t.State != "IN_PROGRESS" && t.State != "REWORK":
		return apperrors.Conflict("INVALID_TRANSITION", "Evidence is added while the task is in progress.")
	case in.MediaID.IsZero() || !slices.Contains([]string{"PHOTO", "VIDEO", "DOCUMENT", "READING"}, in.Kind):
		return apperrors.InvalidRequest("A Media evidence id and kind (PHOTO, VIDEO, DOCUMENT, READING) are required.")
	case in.CapturedAt.IsZero() || in.CapturedAt.After(m.rt.Now().Add(5*time.Minute)) || t.StartedAt != nil && in.CapturedAt.Before(t.StartedAt.Add(-24*time.Hour)):
		return apperrors.InvalidRequest("captured_at must be the real capture time, during the task.")
	}
	if err := m.rt.VerifyScannedEvidence(ctx, domainkit.ActorID(ctx), []ids.ID{in.MediaID}); err != nil {
		return err
	}
	var note *string
	if n := strings.TrimSpace(in.Note); n != "" {
		note = &n
	}
	_, err := tx.Exec(ctx, `INSERT INTO task_evidence(id,task_id,media_id,kind,captured_at,note,submitted_by) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (task_id,media_id) DO NOTHING`,
		ids.New(), t.ID, in.MediaID, in.Kind, in.CapturedAt, note, domainkit.ActorID(ctx))
	return err
}

func (m *Module) submitTask(w http.ResponseWriter, r *http.Request) {
	var in versionOnly
	m.cmd(w, r, "fieldwork.task.submit", &in, func(ctx context.Context) transition {
		return transition{from: []string{"IN_PROGRESS"}, to: "EVIDENCE_SUBMITTED", action: "task_submitted", check: func(ctx context.Context, tx pgx.Tx, t *Task, md commands.Mandate) error {
			if err := assigneeOnly(ctx, t); err != nil {
				return err
			}
			return m.readyForReview(ctx, tx, *t)
		}}
	})
}

// readyForReview requires evidence, and for inspections a finished
// inspection answering every required item.
func (m *Module) readyForReview(ctx context.Context, tx pgx.Tx, t Task) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM task_evidence WHERE task_id=$1`, t.ID).Scan(&n); err != nil {
		return err
	}
	if t.Kind == "INSPECTION" {
		return checkInspection(ctx, tx, t.ID, true)
	} else if n == 0 {
		return apperrors.Unprocessable("EVIDENCE_REQUIRED", "Attach at least one evidence reference before submitting.")
	}
	return nil
}

func checkInspection(ctx context.Context, tx pgx.Tx, task ids.ID, requireFinish bool) error {
	var finished bool
	var missing int
	err := tx.QueryRow(ctx, `SELECT i.finished_at IS NOT NULL, (SELECT count(*) FROM jsonb_array_elements(v.items) it WHERE (it->>'required')::boolean
			AND NOT EXISTS(SELECT 1 FROM checklist_responses r WHERE r.inspection_id=i.id AND r.item_key=it->>'key'))
			FROM inspections i JOIN checklist_versions v ON v.id=i.checklist_version_id WHERE i.task_id=$1`, task).Scan(&finished, &missing)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (requireFinish && !finished || missing > 0) {
		return apperrors.Unprocessable("INSPECTION_INCOMPLETE", "Finish the inspection with every required checklist item before submitting.")
	}
	if err != nil {
		return err
	}
	return nil
}

func (m *Module) reviewStart(w http.ResponseWriter, r *http.Request) {
	var in versionOnly
	m.cmd(w, r, "fieldwork.task.review_start", &in, func(ctx context.Context) transition {
		return transition{from: []string{"EVIDENCE_SUBMITTED"}, to: "REVIEW", action: "task_review_started", set: `reviewer_id=$3`, setArg: domainkit.ActorID(ctx),
			check: func(ctx context.Context, tx pgx.Tx, t *Task, md commands.Mandate) error {
				if t.AssigneeID != nil && *t.AssigneeID == domainkit.ActorID(ctx) {
					return apperrors.PermissionDenied("Separation of duties: a different person reviews the work.")
				}
				ok, reason, err := m.canAct(ctx, tx, md, domainkit.ActorID(ctx), firms.CapReport)
				if err != nil {
					return err
				}
				if !ok {
					return apperrors.PermissionDenied("Reviewing needs report.submit on this mandate (" + reason + ").")
				}
				return nil
			}}
	})
}

func (m *Module) review(w http.ResponseWriter, r *http.Request) {
	var in reviewInput
	m.cmd(w, r, "fieldwork.task.review", &in, func(ctx context.Context) transition {
		to, set := "COMPLETED", `completed_at=$3`
		var arg any = m.rt.Now()
		if in.Decision == "REWORK" {
			to, set, arg = "REWORK", `completed_at=NULL,reviewer_id=coalesce(reviewer_id,$3)`, domainkit.ActorID(ctx)
		}
		return transition{from: []string{"REVIEW"}, to: to, action: "task_reviewed", set: set, setArg: arg, reason: strings.TrimSpace(in.Note),
			check: func(ctx context.Context, tx pgx.Tx, t *Task, md commands.Mandate) error {
				if t.ReviewerID == nil || *t.ReviewerID != domainkit.ActorID(ctx) {
					return apperrors.PermissionDenied("Only the reviewer decides.")
				}
				if in.Decision != "COMPLETE" && in.Decision != "REWORK" {
					return apperrors.InvalidRequest("Choose completion or rework.")
				}
				if in.Decision == "REWORK" && len(strings.TrimSpace(in.Note)) < 3 {
					return apperrors.InvalidRequest("Rework needs a note explaining what to redo.")
				}
				return nil
			}}
	})
}

func (m *Module) block(w http.ResponseWriter, r *http.Request) {
	var in reasonInput
	m.cmd(w, r, "fieldwork.task.block", &in, func(ctx context.Context) transition {
		return transition{from: []string{"PLANNED", "ASSIGNED", "IN_PROGRESS", "REWORK"}, to: "BLOCKED", action: "task_blocked", set: `blocked_reason=$3`, setArg: strings.TrimSpace(in.Reason), reason: in.Reason}
	})
}

func (m *Module) unblock(w http.ResponseWriter, r *http.Request) {
	var in versionOnly
	m.cmd(w, r, "fieldwork.task.unblock", &in, func(ctx context.Context) transition {
		return transition{from: []string{"BLOCKED"}, to: "ASSIGNED", action: "task_unblocked", set: `blocked_reason=NULL`,
			check: func(ctx context.Context, tx pgx.Tx, t *Task, md commands.Mandate) error {
				if t.AssigneeID == nil {
					return apperrors.Conflict("ASSIGNEE_REQUIRED", "Assign the task to resume it.")
				}
				return m.usable(md)
			}}
	})
}

func (m *Module) cancel(w http.ResponseWriter, r *http.Request) {
	var in reasonInput
	m.cmd(w, r, "fieldwork.task.cancel", &in, func(ctx context.Context) transition {
		return transition{from: []string{"PLANNED", "ASSIGNED", "IN_PROGRESS", "EVIDENCE_SUBMITTED", "REVIEW", "REWORK", "BLOCKED"}, to: "CANCELLED", action: "task_cancelled", reason: in.Reason}
	})
}

// ---- inspections ----

type inspectionInput struct {
	LocationConsented bool     `json:"location_consented"`
	Latitude          *float64 `json:"latitude,omitempty" schema:"min=-90,max=90"`
	Longitude         *float64 `json:"longitude,omitempty" schema:"min=-180,max=180"`
}

type responseInput struct {
	ItemKey       string     `json:"item_key" schema:"required,max=64"`
	Result        string     `json:"result" schema:"required,enum=PASS|FAIL|NOT_APPLICABLE|OBSERVATION"`
	Severity      string     `json:"severity,omitempty" schema:"enum=NONE|LOW|MEDIUM|HIGH|CRITICAL"`
	Value         string     `json:"value,omitempty" schema:"max=200"`
	Note          string     `json:"note,omitempty" schema:"max=1000"`
	EvidenceMedia []ids.ID   `json:"evidence_media,omitempty" schema:"maxItems=20"`
	RecordedAt    *time.Time `json:"-"`
}

func (m *Module) inspectionTask(ctx context.Context, tx pgx.Tx, r *http.Request) (Task, error) {
	id, err := pathID(r, "task_id")
	if err != nil {
		return Task{}, err
	}
	t, err := m.loadTask(ctx, tx, id, true)
	if err != nil {
		return t, err
	}
	if _, err = m.access(ctx, tx, t); err != nil {
		return t, err
	}
	if t.Kind != "INSPECTION" {
		return t, apperrors.Conflict("NOT_AN_INSPECTION", "The task is not an inspection.")
	}
	if err = assigneeOnly(ctx, &t); err != nil {
		return t, err
	}
	if t.State != "IN_PROGRESS" && t.State != "REWORK" {
		return t, apperrors.Conflict("INVALID_TRANSITION", "Inspect while the task is in progress.")
	}
	return t, nil
}

func (m *Module) startInspection(w http.ResponseWriter, r *http.Request) {
	var in inspectionInput
	m.rt.Command(w, r, "fieldwork.inspection.start", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		t, err := m.inspectionTask(ctx, tx, r)
		if err != nil {
			return domainkit.Change{}, err
		}
		if (in.Latitude != nil || in.Longitude != nil) && !in.LocationConsented {
			return domainkit.Change{}, apperrors.InvalidRequest("Location is recorded only with explicit consent.")
		}
		if in.LocationConsented && (in.Latitude == nil || in.Longitude == nil || *in.Latitude < -90 || *in.Latitude > 90 || *in.Longitude < -180 || *in.Longitude > 180) {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply a valid latitude and longitude together or start without location.")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO inspections(id,task_id,checklist_version_id,inspector_id,started_at,location_consented,latitude,longitude) VALUES($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (task_id) DO NOTHING`, ids.New(), t.ID, t.TemplateVersionID, domainkit.ActorID(ctx), m.rt.Now(), in.LocationConsented, in.Latitude, in.Longitude); err != nil {
			return domainkit.Change{}, err
		}
		t, err = m.loadTask(ctx, tx, t.ID, false)
		return domainkit.Change{Status: http.StatusCreated, Body: t, Audit: &audit.Event{Action: "fieldwork.inspection_started", TargetType: "field_task", TargetID: t.ID}}, err
	})
}

func (m *Module) recordResponse(w http.ResponseWriter, r *http.Request) {
	var in responseInput
	m.rt.Command(w, r, "fieldwork.inspection.response", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		t, err := m.inspectionTask(ctx, tx, r)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = m.saveResponse(ctx, tx, t, in); err != nil {
			return domainkit.Change{}, err
		}
		t, err = m.loadTask(ctx, tx, t.ID, false)
		return domainkit.Change{Body: t}, err
	})
}

func (m *Module) saveResponse(ctx context.Context, tx pgx.Tx, t Task, in responseInput) error {
	// The offline envelope carries raw payloads outside the command decoder.
	if !slices.Contains([]string{"PASS", "FAIL", "NOT_APPLICABLE", "OBSERVATION"}, in.Result) ||
		!slices.Contains([]string{"", "NONE", "LOW", "MEDIUM", "HIGH", "CRITICAL"}, in.Severity) ||
		utf8.RuneCountInString(in.Note) > 1000 || utf8.RuneCountInString(in.Value) > 200 || len(in.EvidenceMedia) > 20 {
		return apperrors.InvalidRequest("Invalid checklist response.")
	}
	var inspection ids.ID
	var finished bool
	var items []byte
	err := tx.QueryRow(ctx, `SELECT i.id,i.finished_at IS NOT NULL,v.items FROM inspections i JOIN checklist_versions v ON v.id=i.checklist_version_id WHERE i.task_id=$1`, t.ID).Scan(&inspection, &finished, &items)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.Conflict("INSPECTION_NOT_STARTED", "Start the inspection first.")
	}
	if err != nil {
		return err
	}
	if finished && t.State != "REWORK" {
		// Starting work before entering a correction must not strand the
		// inspector with a locked answer. Reassignment clears reviewer_id,
		// so use the task's own recorded review history.
		var returned bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM field_task_history WHERE task_id=$1 AND to_state='REWORK')`, t.ID).Scan(&returned); err != nil {
			return err
		}
		if t.State != "IN_PROGRESS" || !returned {
			return apperrors.Conflict("INSPECTION_FINISHED", "The inspection is finished.")
		}
	}
	var list []ChecklistItem
	_ = json.Unmarshal(items, &list)
	if !slices.ContainsFunc(list, func(it ChecklistItem) bool { return it.Key == in.ItemKey }) {
		return apperrors.InvalidRequest("item_key is not on this checklist version.")
	}
	if in.RecordedAt != nil {
		if in.RecordedAt.IsZero() || in.RecordedAt.After(m.rt.Now().Add(5*time.Minute)) {
			return apperrors.InvalidRequest("The offline observation time is required.")
		}
		// The task row is locked. Do not silently replace another device's
		// finding, even if neither answer advanced the task's state version.
		var answered bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM checklist_responses WHERE inspection_id=$1 AND item_key=$2)`, inspection, in.ItemKey).Scan(&answered); err != nil {
			return err
		}
		if answered {
			return apperrors.Conflict("ITEM_ALREADY_RECORDED", "Review the existing observation before changing it.")
		}
	}
	if in.Severity == "" {
		in.Severity = "NONE"
	}
	if in.Result == "FAIL" && in.Severity == "NONE" {
		return apperrors.InvalidRequest("A failed item needs a severity.")
	}
	if err = m.rt.VerifyScannedEvidence(ctx, domainkit.ActorID(ctx), in.EvidenceMedia); err != nil {
		return err
	}
	at := m.rt.Now()
	if in.RecordedAt != nil {
		at = *in.RecordedAt
	}
	media := in.EvidenceMedia
	if media == nil {
		media = []ids.ID{}
	}
	// A correction invalidates the previously computed severity. Keep the
	// checklist and its evidence. A photo-only rework can still use the
	// previous finished inspection when no observation has changed.
	if finished {
		if _, err = tx.Exec(ctx, `UPDATE inspections SET finished_at=NULL,overall_severity=NULL WHERE id=$1`, inspection); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO checklist_responses(id,inspection_id,item_key,result,severity,value,note,evidence_media,recorded_at,recorded_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (inspection_id,item_key) DO UPDATE SET result=EXCLUDED.result,severity=EXCLUDED.severity,value=EXCLUDED.value,note=EXCLUDED.note,evidence_media=CASE WHEN $11 THEN checklist_responses.evidence_media ELSE EXCLUDED.evidence_media END,
		recorded_at=EXCLUDED.recorded_at,recorded_by=EXCLUDED.recorded_by`, ids.New(), inspection, in.ItemKey, in.Result, in.Severity, nullStr(in.Value), nullStr(in.Note), media, at, domainkit.ActorID(ctx), in.EvidenceMedia == nil)
	return err
}

func nullStr(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

func (m *Module) finishInspection(w http.ResponseWriter, r *http.Request) {
	m.rt.Command(w, r, "fieldwork.inspection.finish", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		t, err := m.inspectionTask(ctx, tx, r)
		if err != nil {
			return domainkit.Change{}, err
		}
		if t.Inspection == nil {
			return domainkit.Change{}, apperrors.Conflict("INSPECTION_NOT_STARTED", "Start the inspection first.")
		}
		if err := checkInspection(ctx, tx, t.ID, false); err != nil {
			return domainkit.Change{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE inspections i SET finished_at=$2,overall_severity=coalesce((SELECT CASE max(CASE severity WHEN 'CRITICAL' THEN 4 WHEN 'HIGH' THEN 3 WHEN 'MEDIUM' THEN 2 WHEN 'LOW' THEN 1 ELSE 0 END)
			WHEN 4 THEN 'CRITICAL' WHEN 3 THEN 'HIGH' WHEN 2 THEN 'MEDIUM' WHEN 1 THEN 'LOW' ELSE 'NONE' END FROM checklist_responses WHERE inspection_id=i.id),'NONE') WHERE i.task_id=$1`, t.ID, m.rt.Now())
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.Conflict("INSPECTION_NOT_STARTED", "Start the inspection first.")
		}
		t, err = m.loadTask(ctx, tx, t.ID, false)
		return domainkit.Change{Body: t, Audit: &audit.Event{Action: "fieldwork.inspection_finished", TargetType: "field_task", TargetID: t.ID}}, err
	})
}
