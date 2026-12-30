// Package reports is PM-10 (spec §14): owner-specific reports built as
// immutable snapshots of the manager's own records for one mandate and
// window, owner comments and escalations relayed by the source, and
// performance metrics that always show their denominator, period, sample
// size and freshness (UNKNOWN, never an inflated score, when data is
// missing). Rendered report documents live in Media; PM keeps only the
// reference.
package reports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const (
	tag     = "09 Reports & Performance"
	tagInt  = "_Internal"
	callers = "individual-owner-service, business-operations-service"
)

// Module is the reports bounded context.
type Module struct{ rt *domainkit.Runtime }

// New builds the module.
func New(rt *domainkit.Runtime) *Module { return &Module{rt: rt} }

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	a := func(method, path string, status int, req any, h http.HandlerFunc, summary string, q ...api.Param) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Actor, Tag: tag, Status: status, Req: req, Handler: h, Summary: summary, Query: q}
	}
	in := func(method, path string, status int, req any, h http.HandlerFunc, summary string, q ...api.Param) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Internal, Tag: tagInt, Status: status, Req: req, Handler: h, Summary: summary, Callers: callers, Query: q}
	}
	g, p := http.MethodGet, http.MethodPost
	return []api.Route{
		a(p, "/reports", 201, reportInput{}, m.create, "Generate a report draft for a mandate and window: a snapshot of tasks, inspections, evidence, commands and approvals with the mandate's source version and freshness."),
		a(g, "/reports", 200, nil, m.list, "Report history in current scope, newest first. Limit defaults to 200, maximum 200.", api.Param{Name: "mandate_id"}, api.Param{Name: "firm_id"}, api.Param{Name: "limit"}, api.Param{Name: "offset"}),
		a(g, "/reports/{report_id}", 200, nil, m.get, "One report with its comments."),
		a(p, "/reports/{report_id}/regenerate", 200, versionInput{}, m.regenerate, "Rebuild a draft's snapshot from current records."),
		a(p, "/reports/{report_id}/submit", 200, submitInput{}, m.submit, "Submit: the snapshot becomes immutable (digest) and visible to the owner; optional Media document reference."),
		a(p, "/reports/{report_id}/comments", 201, commentInput{}, m.reply, "Manager reply on a submitted report."),
		a(g, "/reports/{report_id}/document", 200, nil, m.document, "Short-lived Media download URL of the submitted report's rendered PDF (409 DOCUMENT_NOT_READY while it renders)."),
		a(g, "/performance", 200, nil, m.performance, "Performance metrics with denominator, period, sample size and freshness (own account, or a firm with finance.view).",
			api.Param{Name: "firm_id"}, api.Param{Name: "from"}, api.Param{Name: "to"}),
		in(g, "/manager-reports", 200, nil, m.sourceList, "Submitted reports on a property for the requesting source party.", api.Param{Name: "property_id", Required: true}),
		in(g, "/manager-reports/{report_id}", 200, nil, m.sourceGet, "One submitted report for the requesting source party."),
		in(g, "/manager-reports/{report_id}/document", 200, nil, m.sourceDocument, "Short-lived Media download URL of a submitted report's rendered PDF, for the source party it is visible to."),
		in(p, "/manager-reports/{report_id}/comments", 201, sourceCommentInput{}, m.sourceComment, "Owner comment, acknowledgement or escalation, relayed by the source after its own authorization."),
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{{Type: "property_manager.report.updated.v1", Aggregate: "manager_report", Payload: map[string]any{"report_id": api.UUID, "mandate_source": api.Enum("OWNER", "BUSINESS"),
		"mandate_id": api.UUID, "property_id": api.UUID, "kind": api.Str, "state": api.Str, "content_digest": api.Str, "version": api.Int},
		Required: []string{"report_id", "mandate_source", "mandate_id", "property_id", "kind", "state"}}}
}

// Report is a manager report.
type Report struct {
	ID              ids.ID          `json:"id"`
	MandateSource   string          `json:"mandate_source"`
	MandateID       ids.ID          `json:"mandate_id"`
	PropertyID      ids.ID          `json:"property_id"`
	Kind            string          `json:"kind"`
	WindowStart     time.Time       `json:"window_start"`
	WindowEnd       time.Time       `json:"window_end"`
	Currency        *string         `json:"currency"`
	SourceVersion   int64           `json:"source_version"`
	Freshness       string          `json:"freshness"`
	State           string          `json:"state"`
	Summary         string          `json:"summary"`
	Content         json.RawMessage `json:"content"`
	ContentDigest   *string         `json:"content_digest"`
	EvidenceMedia   []ids.ID        `json:"evidence_media"`
	DocumentMediaID *ids.ID         `json:"document_media_id"`
	DueAt           *time.Time      `json:"due_at"`
	SubmittedAt     *time.Time      `json:"submitted_at"`
	AuthorID        ids.ID          `json:"author_id"`
	Version         int64           `json:"version"`
	CreatedAt       time.Time       `json:"created_at"`
	Comments        []Comment       `json:"comments,omitempty"`
	sourceParty     *ids.ID
}

// Comment is a report comment.
type Comment struct {
	AuthorParty string    `json:"author_party"`
	AuthorID    ids.ID    `json:"author_id"`
	Kind        string    `json:"kind"`
	Body        string    `json:"body"`
	CreatedAt   time.Time `json:"created_at"`
}

const reportCols = `id,mandate_source,mandate_id,property_id,kind,window_start,window_end,currency,source_version,freshness,state,summary,content,content_digest,evidence_media,
	document_media_id,due_at,submitted_at,author_id,version,created_at,source_party_id`

func scanReport(row pgx.Row) (Report, error) {
	var r Report
	err := row.Scan(&r.ID, &r.MandateSource, &r.MandateID, &r.PropertyID, &r.Kind, &r.WindowStart, &r.WindowEnd, &r.Currency, &r.SourceVersion, &r.Freshness, &r.State, &r.Summary,
		&r.Content, &r.ContentDigest, &r.EvidenceMedia, &r.DocumentMediaID, &r.DueAt, &r.SubmittedAt, &r.AuthorID, &r.Version, &r.CreatedAt, &r.sourceParty)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, apperrors.NotFound("REPORT_NOT_FOUND", "Report not found.")
	}
	return r, err
}

func (m *Module) load(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id ids.ID, lock bool) (Report, error) {
	sql := `SELECT ` + reportCols + ` FROM manager_reports WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	r, err := scanReport(q.QueryRow(ctx, sql, id))
	if err != nil {
		return r, err
	}
	rows, err := q.Query(ctx, `SELECT author_party,author_id,kind,body,created_at FROM report_comments WHERE report_id=$1 ORDER BY created_at,id`, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	r.Comments = []Comment{}
	for rows.Next() {
		var c Comment
		if err = rows.Scan(&c.AuthorParty, &c.AuthorID, &c.Kind, &c.Body, &c.CreatedAt); err != nil {
			return r, err
		}
		r.Comments = append(r.Comments, c)
	}
	return r, rows.Err()
}

func (m *Module) event(ctx context.Context, r Report) (events.Envelope, error) {
	digest := ""
	if r.ContentDigest != nil {
		digest = *r.ContentDigest
	}
	return m.rt.Event(ctx, "property_manager.report.updated.v1", "manager_report", r.ID, map[string]any{"report_id": r.ID, "mandate_source": r.MandateSource, "mandate_id": r.MandateID,
		"property_id": r.PropertyID, "kind": r.Kind, "state": r.State, "content_digest": digest, "version": r.Version})
}

func pathID(r *http.Request, name string) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, name))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical " + name + " is required.")
	}
	return id, nil
}

type reportInput struct {
	MandateSource string     `json:"mandate_source" schema:"required,enum=OWNER|BUSINESS"`
	MandateID     ids.ID     `json:"mandate_id" schema:"required"`
	Kind          string     `json:"kind" schema:"required,enum=DAILY|WEEKLY|MONTHLY|QUARTERLY|INCIDENT|INSPECTION|MAINTENANCE|BOOKING|FINANCIAL|END_OF_ASSIGNMENT|HOSPITALITY"`
	WindowStart   time.Time  `json:"window_start" schema:"required"`
	WindowEnd     time.Time  `json:"window_end" schema:"required"`
	Currency      string     `json:"currency,omitempty" schema:"pattern=^[A-Z]{3}$"`
	DueAt         *time.Time `json:"due_at,omitempty"`
	Summary       string     `json:"summary,omitempty" schema:"max=4000"`
}

type versionInput struct {
	Version int64 `json:"version" schema:"required"`
}

type submitInput struct {
	Version         int64   `json:"version" schema:"required"`
	DocumentMediaID *ids.ID `json:"document_media_id,omitempty"`
}

type commentInput struct {
	Body string `json:"body" schema:"required,min=1,max=4000"`
}

type sourceCommentInput struct {
	Kind string `json:"kind" schema:"required,enum=COMMENT|ACKNOWLEDGEMENT|ESCALATION"`
	Body string `json:"body" schema:"required,min=1,max=4000"`
}

// snapshot builds a report's content from the manager's own records.
// Values PM does not hold (source payments, occupancy) are marked as such,
// never estimated.
func (m *Module) snapshot(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, md commands.Mandate, kind string, from, to time.Time, currency string) (map[string]any, []ids.ID, error) {
	content := map[string]any{"schema": "pm-report-v1", "kind": kind, "mandate": map[string]any{"source": md.Source, "id": md.ID, "source_assignment_id": md.AssignmentID,
		"property_id": md.PropertyID, "capabilities": md.Capabilities}, "window": map[string]any{"start": from, "end": to}}
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT coalesce(jsonb_object_agg(k,n),'{}'::jsonb) FROM (SELECT kind||':'||state AS k,count(*) AS n FROM field_tasks
		WHERE mandate_source=$1 AND mandate_id=$2 AND (updated_at BETWEEN $3 AND $4 OR created_at BETWEEN $3 AND $4) GROUP BY 1) s`, md.Source, md.ID, from, to).Scan(&raw); err != nil {
		return nil, nil, err
	}
	content["tasks_by_kind_state"] = json.RawMessage(raw)
	if err := q.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('task_id',t.id,'title',t.title,'finished_at',i.finished_at,'overall_severity',i.overall_severity,
		'failed_items',(SELECT coalesce(jsonb_agg(jsonb_build_object('item',r.item_key,'severity',r.severity,'note',r.note)),'[]'::jsonb) FROM checklist_responses r WHERE r.inspection_id=i.id AND r.result='FAIL'))
		ORDER BY i.finished_at),'[]'::jsonb) FROM inspections i JOIN field_tasks t ON t.id=i.task_id WHERE t.mandate_source=$1 AND t.mandate_id=$2 AND i.finished_at BETWEEN $3 AND $4`,
		md.Source, md.ID, from, to).Scan(&raw); err != nil {
		return nil, nil, err
	}
	content["inspections"] = json.RawMessage(raw)
	if err := q.QueryRow(ctx, `SELECT coalesce(jsonb_object_agg(action,n),'{}'::jsonb) FROM (SELECT action||':'||state AS action,count(*) AS n FROM delegated_commands
		WHERE mandate_source=$1 AND mandate_id=$2 AND created_at BETWEEN $3 AND $4 GROUP BY 1) s`, md.Source, md.ID, from, to).Scan(&raw); err != nil {
		return nil, nil, err
	}
	content["source_commands"] = json.RawMessage(raw)
	if err := q.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('id',id,'action',action,'state',state,'amount_minor',amount_minor,'currency',currency,'summary',summary) ORDER BY created_at),'[]'::jsonb)
		FROM source_approval_refs WHERE mandate_source=$1 AND mandate_id=$2 AND created_at BETWEEN $3 AND $4`, md.Source, md.ID, from, to).Scan(&raw); err != nil {
		return nil, nil, err
	}
	content["approvals"] = json.RawMessage(raw)
	rows, err := q.Query(ctx, `SELECT e.media_id FROM task_evidence e JOIN field_tasks t ON t.id=e.task_id WHERE t.mandate_source=$1 AND t.mandate_id=$2 AND e.created_at BETWEEN $3 AND $4 ORDER BY e.created_at LIMIT 200`,
		md.Source, md.ID, from, to)
	if err != nil {
		return nil, nil, err
	}
	evidence := []ids.ID{}
	for rows.Next() {
		var id ids.ID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		evidence = append(evidence, id)
	}
	rows.Close()
	if kind == "END_OF_ASSIGNMENT" {
		if err = q.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('task_id',id,'kind',kind,'title',title,'state',state) ORDER BY created_at),'[]'::jsonb) FROM field_tasks
			WHERE mandate_source=$1 AND mandate_id=$2 AND state NOT IN ('COMPLETED','CANCELLED')`, md.Source, md.ID).Scan(&raw); err != nil {
			return nil, nil, err
		}
		content["open_tasks"] = json.RawMessage(raw)
		if err = q.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('task_id',id,'title',title,'state',state,'completed_at',completed_at) ORDER BY created_at),'[]'::jsonb) FROM field_tasks
			WHERE mandate_source=$1 AND mandate_id=$2 AND kind='KEY_HANDOVER'`, md.Source, md.ID).Scan(&raw); err != nil {
			return nil, nil, err
		}
		content["keys"] = json.RawMessage(raw)
	}
	if kind == "HOSPITALITY" {
		// Occupancy, revenue and booking outcomes are the source's figures,
		// read now and labelled; PM holds none of them.
		content["source_kpis"] = m.sourceKPIs(ctx, md, from, to, currency)
	}
	content["not_held_by_pm"] = []string{"approved_balances", "occupancy", "suppliers", "documents"}
	content["not_held_by_pm_note"] = "These come from the source and Payment readbacks; PM does not estimate them."
	return content, evidence, nil
}

func digestOf(v json.RawMessage) string {
	var generic any
	_ = json.Unmarshal(v, &generic)
	canonical, _ := json.Marshal(generic)
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

func freshness(md commands.Mandate, now time.Time) string {
	switch {
	case !md.Live:
		return "NOT_LIVE"
	case now.Sub(md.SyncedAt) > 24*time.Hour:
		return "STALE"
	}
	return "FRESH"
}

func (m *Module) sourceVersion(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, md commands.Mandate) (int64, error) {
	var v int64
	col, table := "owner_version", "owner_mandates"
	if md.Source == "BUSINESS" {
		col, table = "business_version", "mandates"
	}
	err := q.QueryRow(ctx, `SELECT `+col+` FROM `+table+` WHERE id=$1`, md.ID).Scan(&v)
	return v, err
}

func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	var in reportInput
	m.rt.Command(w, r, "reports.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !in.WindowEnd.After(in.WindowStart) || in.WindowEnd.Sub(in.WindowStart) > 400*24*time.Hour {
			return domainkit.Change{}, apperrors.InvalidRequest("window_end must be after window_start, within 400 days.")
		}
		md, err := commands.ResolveMandate(ctx, m.rt, tx, in.MandateSource, in.MandateID, firms.CapReport)
		if err != nil {
			return domainkit.Change{}, err
		}
		// An ended mandate still gets its end-of-assignment report.
		if !md.Live && in.Kind != "END_OF_ASSIGNMENT" {
			return domainkit.Change{}, apperrors.PermissionDenied(md.NotLiveReason)
		}
		id, err := m.insertReport(ctx, tx, md, in, domainkit.ActorID(ctx))
		if err != nil {
			return domainkit.Change{}, err
		}
		rep, err := m.load(ctx, tx, id, false)
		return domainkit.Change{Status: http.StatusCreated, Body: rep, Audit: &audit.Event{Action: "report.created", TargetType: "manager_report", TargetID: id, Metadata: map[string]any{"kind": in.Kind}}}, err
	})
}

// insertReport snapshots and stores a DRAFT report for md (manager action or
// the schedule).
func (m *Module) insertReport(ctx context.Context, tx pgx.Tx, md commands.Mandate, in reportInput, author ids.ID) (ids.ID, error) {
	content, evidence, err := m.snapshot(ctx, tx, md, in.Kind, in.WindowStart, in.WindowEnd, in.Currency)
	if err != nil {
		return ids.Nil, err
	}
	sv, err := m.sourceVersion(ctx, tx, md)
	if err != nil {
		return ids.Nil, err
	}
	raw, _ := json.Marshal(content)
	ownerType, ownerID := "ACCOUNT", md.ManagerAccountID
	if md.FirmID != nil {
		ownerType, ownerID = "FIRM", *md.FirmID
	}
	var currency *string
	if in.Currency != "" {
		currency = &in.Currency
	}
	id := ids.New()
	_, err = tx.Exec(ctx, `INSERT INTO manager_reports(id,mandate_source,mandate_id,manager_owner_type,manager_owner_id,property_id,source_party_id,kind,window_start,window_end,currency,source_version,
			freshness,summary,content,evidence_media,due_at,author_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)`,
		id, md.Source, md.ID, ownerType, ownerID, md.PropertyID, md.OrganisationID, in.Kind, in.WindowStart, in.WindowEnd, currency, sv, freshness(md, m.rt.Now()), strings.TrimSpace(in.Summary),
		raw, evidence, in.DueAt, author)
	return id, err
}

// own loads a report the actor may work on (report.submit on its mandate).
func (m *Module) own(ctx context.Context, tx pgx.Tx, id ids.ID, lock bool) (Report, commands.Mandate, error) {
	rep, err := m.load(ctx, tx, id, lock)
	if err != nil {
		return rep, commands.Mandate{}, err
	}
	md, err := commands.ResolveMandate(ctx, m.rt, tx, rep.MandateSource, rep.MandateID, firms.CapReport)
	if err != nil {
		return rep, md, apperrors.NotFound("REPORT_NOT_FOUND", "Report not found.")
	}
	return rep, md, nil
}

func (m *Module) regenerate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "report_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in versionInput
	m.rt.Command(w, r, "reports.regenerate", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		rep, md, err := m.own(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		switch {
		case rep.Version != in.Version:
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The report changed; reload.")
		case rep.State != "DRAFT":
			return domainkit.Change{}, apperrors.Conflict("REPORT_SUBMITTED", "A submitted report is a snapshot; create a new report.")
		}
		if !md.Live && rep.Kind != "END_OF_ASSIGNMENT" {
			return domainkit.Change{}, apperrors.PermissionDenied(md.NotLiveReason)
		}
		content, evidence, err := m.snapshot(ctx, tx, md, rep.Kind, rep.WindowStart, rep.WindowEnd, deref(rep.Currency))
		if err != nil {
			return domainkit.Change{}, err
		}
		sv, err := m.sourceVersion(ctx, tx, md)
		if err != nil {
			return domainkit.Change{}, err
		}
		raw, _ := json.Marshal(content)
		if _, err = tx.Exec(ctx, `UPDATE manager_reports SET content=$2,evidence_media=$3,source_version=$4,freshness=$5,version=version+1,updated_at=now() WHERE id=$1`,
			id, raw, evidence, sv, freshness(md, m.rt.Now())); err != nil {
			return domainkit.Change{}, err
		}
		rep, err = m.load(ctx, tx, id, false)
		return domainkit.Change{Body: rep}, err
	})
}

func (m *Module) submit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "report_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in submitInput
	m.rt.Command(w, r, "reports.submit", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		rep, md, err := m.own(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		switch {
		case rep.Version != in.Version:
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The report changed; reload.")
		case rep.State != "DRAFT":
			return domainkit.Change{}, apperrors.Conflict("REPORT_SUBMITTED", "The report is already "+rep.State+".")
		}
		if rep.Kind != "END_OF_ASSIGNMENT" && !md.Live {
			return domainkit.Change{}, apperrors.PermissionDenied(md.NotLiveReason)
		}
		version, err := m.sourceVersion(ctx, tx, md)
		if err != nil {
			return domainkit.Change{}, err
		}
		if version != rep.SourceVersion || (rep.Kind != "END_OF_ASSIGNMENT" && (rep.Freshness != "FRESH" || freshness(md, m.rt.Now()) != "FRESH")) {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "Refresh authority and regenerate the draft before submitting it.")
		}
		if in.DocumentMediaID != nil {
			if err = m.rt.VerifyScannedEvidence(ctx, domainkit.ActorID(ctx), []ids.ID{*in.DocumentMediaID}); err != nil {
				return domainkit.Change{}, err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE manager_reports SET state='SUBMITTED',content_digest=$2,document_media_id=$3,submitted_at=now(),version=version+1,updated_at=now() WHERE id=$1`,
			id, digestOf(rep.Content), in.DocumentMediaID); err != nil {
			return domainkit.Change{}, err
		}
		if rep, err = m.load(ctx, tx, id, false); err != nil {
			return domainkit.Change{}, err
		}
		// The submitted snapshot is rendered to a PDF in Media asynchronously.
		if _, err = tx.Exec(ctx, `INSERT INTO report_documents(report_id,content_digest) VALUES($1,$2) ON CONFLICT DO NOTHING`, id, *rep.ContentDigest); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.event(ctx, rep)
		return domainkit.Change{Body: rep, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "report.submitted", TargetType: "manager_report", TargetID: id, Metadata: map[string]any{"digest": rep.ContentDigest}}}, err
	})
}

func (m *Module) reply(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "report_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in commentInput
	m.rt.Command(w, r, "reports.reply", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		rep, _, err := m.own(ctx, tx, id, false)
		if err != nil {
			return domainkit.Change{}, err
		}
		if rep.State == "DRAFT" {
			return domainkit.Change{}, apperrors.Conflict("REPORT_NOT_SUBMITTED", "Submit the report first.")
		}
		body := strings.TrimSpace(in.Body)
		if body == "" {
			return domainkit.Change{}, apperrors.InvalidRequest("A comment body is required.")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO report_comments(id,report_id,author_party,author_domain,author_id,kind,body) VALUES($1,$2,'MANAGER',$3,$4,'REPLY',$5)`,
			ids.New(), id, string(platform.DomainPropertyManager), domainkit.ActorID(ctx), body); err != nil {
			return domainkit.Change{}, err
		}
		rep, err = m.load(ctx, tx, id, false)
		return domainkit.Change{Status: http.StatusCreated, Body: rep}, err
	})
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "report_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	rep, err := m.load(ctx, m.rt.Pool, id, false)
	if err == nil {
		if _, e := commands.ResolveMandate(ctx, m.rt, m.rt.Pool, rep.MandateSource, rep.MandateID, firms.CapReport); e != nil {
			err = apperrors.NotFound("REPORT_NOT_FOUND", "Report not found.")
		}
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, rep)
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	query := r.URL.Query()
	limit, offset := 200, 0
	var err error
	if query.Has("limit") {
		limit, err = strconv.Atoi(query.Get("limit"))
	}
	if err == nil && query.Has("offset") {
		offset, err = strconv.Atoi(query.Get("offset"))
	}
	if err != nil || limit < 1 || limit > 200 || offset < 0 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a limit between 1 and 200 and a nonnegative offset."))
		return
	}
	for _, key := range []string{"firm_id", "mandate_id"} {
		if query.Has(key) {
			if _, err = ids.ParseV7(query.Get(key)); err != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Invalid "+key))
				return
			}
		}
	}
	// Apply the same effective scope as firms.Authorize before paging.
	// Authorship is historical and cannot substitute for a current grant.
	rows, err := m.rt.Pool.Query(ctx, `SELECT `+reportCols+` FROM manager_reports rep WHERE
 ((manager_owner_type='ACCOUNT' AND manager_owner_id=$1 AND $3='') OR
 (manager_owner_type='FIRM' AND ($3='' OR manager_owner_id::text=$3) AND EXISTS (
 SELECT 1 FROM staff_memberships s JOIN firm_roles ro ON ro.id=s.role_id AND ro.firm_id=s.firm_id
 JOIN manager_firms f ON f.id=s.firm_id
 WHERE s.account_id=$1 AND s.firm_id=rep.manager_owner_id AND s.state='ACTIVE' AND f.state='ACTIVE'
 AND s.effective_from<=$4 AND (s.effective_to IS NULL OR s.effective_to>$4)
 AND $5=ANY(ro.capabilities)
 AND (ro.all_mandates OR EXISTS(SELECT 1 FROM staff_scope_grants g WHERE g.membership_id=s.id AND g.state='ACTIVE'
 AND g.mandate_source=rep.mandate_source AND g.mandate_id=rep.mandate_id AND $5=ANY(g.capabilities)
 AND g.effective_from<=$4 AND (g.effective_to IS NULL OR g.effective_to>$4)))
 AND ((rep.mandate_source='OWNER' AND EXISTS(SELECT 1 FROM owner_mandates om WHERE om.id=rep.mandate_id AND om.firm_id=s.firm_id))
 OR (rep.mandate_source='BUSINESS' AND EXISTS(SELECT 1 FROM mandates bm WHERE bm.id=rep.mandate_id AND bm.firm_id=s.firm_id))))))
 AND ($2='' OR mandate_id::text=$2) ORDER BY created_at DESC,id DESC LIMIT $6 OFFSET $7`, actor, query.Get("mandate_id"), query.Get("firm_id"), m.rt.Now(), firms.CapReport, limit+1, offset)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Report{}
	for rows.Next() {
		rep, err := scanReport(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, rep)
	}
	if err := rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out[:min(len(out), limit)], "has_more": len(out) > limit})
}

// ---- source relay ----

// sourceParty is the property source calling and the party it acts for.
func sourceParty(ctx context.Context) (string, ids.ID, string, ids.ID, error) {
	p, ok := serviceauth.PrincipalFrom(ctx)
	if !ok {
		return "", ids.Nil, "", ids.Nil, apperrors.AuthenticationRequired()
	}
	switch p.Service {
	case platform.IndividualOwnerService:
		if p.Delegation.ActorID.IsZero() {
			return "", ids.Nil, "", ids.Nil, apperrors.PermissionDenied("An owner actor delegation is required.")
		}
		return "OWNER", p.Delegation.ActorID, string(platform.DomainIndividualOwner), p.Delegation.ActorID, nil
	case platform.BusinessOperationsService:
		if p.Delegation.OrganizationID.IsZero() {
			return "", ids.Nil, "", ids.Nil, apperrors.PermissionDenied("An organisation delegation is required.")
		}
		actor := p.Delegation.ActorID
		if actor.IsZero() {
			actor = p.Delegation.OrganizationID
		}
		return "BUSINESS", p.Delegation.OrganizationID, string(platform.DomainBusinessOperations), actor, nil
	}
	return "", ids.Nil, "", ids.Nil, apperrors.PermissionDenied("Only property sources read manager reports.")
}

// sourceVisible: submitted reports of the source's mandates on the
// property (Business: the organisation; Owner: the owner service has
// authorized the owner on the property before relaying).
func (m *Module) sourceVisible(rep Report, source string, party ids.ID) bool {
	if rep.MandateSource != source || rep.State == "DRAFT" || rep.State == "WITHDRAWN" {
		return false
	}
	return source == "OWNER" || rep.sourceParty != nil && *rep.sourceParty == party
}

func (m *Module) sourceList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	source, party, _, _, err := sourceParty(ctx)
	property, perr := ids.ParseV7(r.URL.Query().Get("property_id"))
	if err == nil && perr != nil {
		err = apperrors.InvalidRequest("A canonical property_id is required.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT `+reportCols+` FROM manager_reports WHERE property_id=$1 AND mandate_source=$2 AND state NOT IN ('DRAFT','WITHDRAWN') ORDER BY submitted_at DESC LIMIT 200`, property, source)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Report{}
	for rows.Next() {
		rep, err := scanReport(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if m.sourceVisible(rep, source, party) {
			out = append(out, rep)
		}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

func (m *Module) sourceGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	source, party, _, _, err := sourceParty(ctx)
	var id ids.ID
	if err == nil {
		id, err = pathID(r, "report_id")
	}
	var rep Report
	if err == nil {
		rep, err = m.load(ctx, m.rt.Pool, id, false)
	}
	if err == nil && !m.sourceVisible(rep, source, party) {
		err = apperrors.NotFound("REPORT_NOT_FOUND", "Report not found.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, rep)
}

func (m *Module) sourceComment(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "report_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in sourceCommentInput
	m.rt.Command(w, r, "reports.source_comment", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		source, party, domain, actor, err := sourceParty(ctx)
		if err != nil {
			return domainkit.Change{}, err
		}
		rep, err := m.load(ctx, tx, id, true)
		if err == nil && !m.sourceVisible(rep, source, party) {
			err = apperrors.NotFound("REPORT_NOT_FOUND", "Report not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		body := strings.TrimSpace(in.Body)
		if body == "" || !slices.Contains([]string{"COMMENT", "ACKNOWLEDGEMENT", "ESCALATION"}, in.Kind) {
			return domainkit.Change{}, apperrors.InvalidRequest("kind (COMMENT, ACKNOWLEDGEMENT, ESCALATION) and a body are required.")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO report_comments(id,report_id,author_party,author_domain,author_id,kind,body) VALUES($1,$2,'OWNER',$3,$4,$5,$6)`, ids.New(), id, domain, actor, in.Kind, body); err != nil {
			return domainkit.Change{}, err
		}
		var evs []events.Envelope
		to := map[string]string{"ACKNOWLEDGEMENT": "ACKNOWLEDGED", "ESCALATION": "ESCALATED"}[in.Kind]
		if to != "" && to != rep.State {
			if _, err = tx.Exec(ctx, `UPDATE manager_reports SET state=$2,version=version+1,updated_at=now() WHERE id=$1`, id, to); err != nil {
				return domainkit.Change{}, err
			}
		}
		if rep, err = m.load(ctx, tx, id, false); err != nil {
			return domainkit.Change{}, err
		}
		if to != "" {
			ev, err := m.event(ctx, rep)
			if err != nil {
				return domainkit.Change{}, err
			}
			evs = append(evs, ev)
		}
		return domainkit.Change{Status: http.StatusCreated, Body: rep, Events: evs, Audit: &audit.Event{Action: "report.source_" + strings.ToLower(in.Kind), TargetType: "manager_report", TargetID: id}}, nil
	})
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
