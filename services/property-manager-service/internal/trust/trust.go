// Package trust holds a manager's verified relationship ratings and the
// complaints Admin decides (spec §14): ratings come only from the source
// party of an actual mandate (one per relationship, never self-review) and
// Admin can hide one; complaints are filed by the source party, decided by
// admin-service (an upheld complaint may restrict the manager's public
// profile), and the manager may appeal once (an overturned appeal lifts the
// restriction). PM never invents a rating or a decision.
package trust

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/admincases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const tag = "10 Reports & Performance"

// Module is the trust bounded context.
type Module struct{ rt *domainkit.Runtime }

// New builds the module.
func New(rt *domainkit.Runtime) *Module { return &Module{rt: rt} }

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	a := func(method, path string, status int, req any, h http.HandlerFunc, summary string) api.Route {
		route := api.Route{Method: method, Path: path, Audience: api.Actor, Tag: tag, Status: status, Req: req, Handler: h, Summary: summary}
		if path == "/ratings" {
			route.Query = []api.Param{{Name: "limit"}, {Name: "cursor", Description: "Continue from the previous page next_cursor."}}
		}
		return route
	}
	src := func(path string, req any, h http.HandlerFunc, summary string) api.Route {
		return api.Route{Method: http.MethodPost, Path: path, Audience: api.Internal, Tag: "_Internal", Status: 201, Req: req, Handler: h, Summary: summary,
			Callers: "individual-owner-service, business-operations-service"}
	}
	adm := func(method, path string, status int, req any, h http.HandlerFunc, summary string) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Internal, Tag: "_Internal", Status: status, Req: req, Handler: h, Summary: summary, Callers: "admin-service"}
	}
	return []api.Route{
		a(http.MethodGet, "/ratings", 200, nil, m.listRatings, "The manager's verified relationship ratings (published ones count) with count and average."),
		a(http.MethodGet, "/complaints", 200, nil, m.listComplaints, "Complaints about the manager with their Admin decisions."),
		a(http.MethodPost, "/complaints/{complaint_id}/appeal", 200, noteInput{}, m.appeal, "Appeal an upheld complaint once; Admin decides the appeal."),
		a(http.MethodPost, "/ratings/{rating_id}/report", 202, noteInput{}, m.report, "Report a rating that breaks the rules; Admin moderates it (the rating stays until Admin decides)."),
		src("/manager-ratings", ratingInput{}, m.rate, "Rate the manager of a real mandate (the source party only; one rating per relationship)."),
		src("/manager-complaints", complaintInput{}, m.complain, "File a complaint about the manager of a mandate (the source party only); Admin decides it."),
		adm(http.MethodGet, "/admin/manager-complaints", 200, nil, m.adminList, "Complaints awaiting an Admin decision or appeal decision (admin-service only)."),
		adm(http.MethodPost, "/admin/manager-complaints/{complaint_id}/decision", 200, decisionInput{}, m.decide, "Uphold (optionally restricting the profile) or dismiss a complaint (admin-service only)."),
		adm(http.MethodPost, "/admin/manager-complaints/{complaint_id}/appeal-decision", 200, appealDecisionInput{}, m.decideAppeal, "Uphold or overturn an appealed complaint; overturning lifts the restriction (admin-service only)."),
		adm(http.MethodPost, "/admin/manager-ratings/{rating_id}/hide", 200, noteInput{}, m.hide, "Hide a rating that breaks the rules (admin-service only)."),
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{
		{Type: "property_manager.complaint.updated.v1", Aggregate: "manager_complaint", Payload: map[string]any{"complaint_id": api.UUID, "manager_account_id": api.UUID,
			"state": api.Str, "restricted": map[string]any{"type": "boolean"}}, Required: []string{"complaint_id", "manager_account_id", "state", "restricted"}},
		{Type: "property_manager.performance.updated.v1", Aggregate: "manager_account", Payload: map[string]any{"manager_account_id": api.UUID,
			"rating_count": map[string]any{"type": "integer"}, "rating_average": map[string]any{"type": []any{"number", "null"}}}, Required: []string{"manager_account_id", "rating_count"}},
	}
}

type ratingInput struct {
	AssignmentID ids.ID `json:"assignment_id" schema:"required"`
	Score        int    `json:"score" schema:"required,min=1,max=5"`
	Comment      string `json:"comment,omitempty" schema:"max=2000"`
}

type complaintInput struct {
	AssignmentID ids.ID `json:"assignment_id" schema:"required"`
	Category     string `json:"category" schema:"required,enum=SERVICE_QUALITY|CONDUCT|FINANCIAL|SAFETY|DATA_PRIVACY|OTHER"`
	Description  string `json:"description" schema:"required,min=10,max=4000"`
}

type decisionInput struct {
	Decision string `json:"decision" schema:"required,enum=UPHELD|DISMISSED"`
	Restrict bool   `json:"restrict,omitempty"`
	Note     string `json:"note" schema:"required,min=3,max=2000"`
}

type appealDecisionInput struct {
	Decision string `json:"decision" schema:"required,enum=UPHELD|OVERTURNED"`
	Note     string `json:"note" schema:"required,min=3,max=2000"`
}

type noteInput struct {
	Note string `json:"note" schema:"required,min=3,max=2000"`
}

// relationship is the mandate a source party had with the manager.
type relationship struct {
	source  string
	mandate ids.ID
	manager ids.ID
	party   ids.ID
	actor   ids.ID
}

// sourceRelationship resolves the caller's mandate by its source assignment:
// it must have been accepted at some point (a real relationship).
func (m *Module) sourceRelationship(ctx context.Context, q pgx.Tx, assignment ids.ID) (relationship, error) {
	p, ok := serviceauth.PrincipalFrom(ctx)
	if !ok {
		return relationship{}, apperrors.AuthenticationRequired()
	}
	r := relationship{actor: p.Delegation.ActorID}
	var err error
	switch p.Service {
	case platform.IndividualOwnerService:
		r.source, r.party = "OWNER", p.Delegation.ActorID
		err = q.QueryRow(ctx, `SELECT id,manager_account_id FROM owner_mandates WHERE owner_assignment_id=$1 AND owner_status NOT IN ('PROPOSED','DECLINED')`, assignment).Scan(&r.mandate, &r.manager)
	case platform.BusinessOperationsService:
		r.source, r.party = "BUSINESS", p.Delegation.OrganizationID
		err = q.QueryRow(ctx, `SELECT id,manager_account_id FROM mandates WHERE business_assignment_id=$1 AND organisation_id=$2 AND state NOT IN ('OFFERED','DECLINED')`, assignment, p.Delegation.OrganizationID).Scan(&r.mandate, &r.manager)
	default:
		return r, apperrors.PermissionDenied("Only the property source records ratings and complaints.")
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return r, apperrors.Unprocessable("NO_VERIFIED_RELATIONSHIP", "There is no accepted mandate with this manager to rate or complain about.")
	}
	if err != nil {
		return r, err
	}
	if r.party.IsZero() || r.actor.IsZero() {
		return r, apperrors.PermissionDenied("A delegated owner or organisation actor is required.")
	}
	if r.actor == r.manager {
		return r, apperrors.PermissionDenied("A manager cannot rate or complain about itself.")
	}
	return r, nil
}

func (m *Module) performanceEvent(ctx context.Context, tx pgx.Tx, manager ids.ID) (events.Envelope, error) {
	var n int
	var avg *float64
	if err := tx.QueryRow(ctx, `SELECT count(*),avg(score)::float8 FROM manager_ratings WHERE manager_account_id=$1 AND state='PUBLISHED'`, manager).Scan(&n, &avg); err != nil {
		return events.Envelope{}, err
	}
	return m.rt.Event(ctx, "property_manager.performance.updated.v1", "manager_account", manager, map[string]any{"manager_account_id": manager, "rating_count": n, "rating_average": avg})
}

func (m *Module) rate(w http.ResponseWriter, r *http.Request) {
	var in ratingInput
	m.rt.Command(w, r, "trust.rating.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		rel, err := m.sourceRelationship(ctx, tx, in.AssignmentID)
		if err != nil {
			return domainkit.Change{}, err
		}
		var comment *string
		if c := strings.TrimSpace(in.Comment); c != "" {
			comment = &c
		}
		id := ids.New()
		tag, err := tx.Exec(ctx, `INSERT INTO manager_ratings(id,mandate_source,mandate_id,manager_account_id,rater_party_id,rater_actor_id,score,comment) VALUES($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (mandate_source,mandate_id,rater_party_id) DO NOTHING`, id, rel.source, rel.mandate, rel.manager, rel.party, rel.actor, in.Score, comment)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.Conflict("ALREADY_RATED", "This relationship has already been rated.")
		}
		ev, err := m.performanceEvent(ctx, tx, rel.manager)
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"id": id, "score": in.Score, "state": "PUBLISHED"}, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "rating.created", TargetType: "manager_rating", TargetID: id}}, err
	})
}

func (m *Module) complain(w http.ResponseWriter, r *http.Request) {
	var in complaintInput
	m.rt.Command(w, r, "trust.complaint.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		rel, err := m.sourceRelationship(ctx, tx, in.AssignmentID)
		if err != nil {
			return domainkit.Change{}, err
		}
		id := ids.New()
		if _, err = tx.Exec(ctx, `INSERT INTO manager_complaints(id,mandate_source,mandate_id,manager_account_id,complainant_party_id,category,description) VALUES($1,$2,$3,$4,$5,$6,$7)`,
			id, rel.source, rel.mandate, rel.manager, rel.party, in.Category, strings.TrimSpace(in.Description)); err != nil {
			return domainkit.Change{}, err
		}
		manager := rel.manager
		if err = admincases.Enqueue(ctx, tx, admincases.Request{Kind: "MANAGER_COMPLAINT", Reference: "manager_complaint:" + id.String(), Title: "Complaint about a manager: " + in.Category,
			Summary: strings.TrimSpace(in.Description), SubjectAccountID: &manager, Attributes: map[string]any{"mandate_source": rel.source, "category": in.Category}}); err != nil {
			return domainkit.Change{}, err
		}
		return m.moved(ctx, tx, id, "", "OPEN", "", "source:"+rel.source, http.StatusCreated)
	})
}

// Complaint is a complaint with its decision trail.
type Complaint struct {
	ID          ids.ID          `json:"id"`
	Manager     ids.ID          `json:"manager_account_id"`
	Category    string          `json:"category"`
	Description string          `json:"description"`
	State       string          `json:"state"`
	Restricted  bool            `json:"restricted"`
	Version     int64           `json:"version"`
	History     json.RawMessage `json:"history"`
}

func (m *Module) load(ctx context.Context, q pgx.Tx, id ids.ID, lock bool) (Complaint, error) {
	sql := `SELECT id,manager_account_id,category,description,state,restricted,version FROM manager_complaints WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	var c Complaint
	err := q.QueryRow(ctx, sql, id).Scan(&c.ID, &c.Manager, &c.Category, &c.Description, &c.State, &c.Restricted, &c.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperrors.NotFound("COMPLAINT_NOT_FOUND", "Complaint not found.")
	}
	if err != nil {
		return c, err
	}
	var raw []byte
	err = q.QueryRow(ctx, `SELECT coalesce(jsonb_agg(jsonb_build_object('from_state',from_state,'to_state',to_state,'note',note,'actor',actor,'created_at',created_at) ORDER BY created_at),'[]'::jsonb)
		FROM complaint_history WHERE complaint_id=$1`, id).Scan(&raw)
	c.History = raw
	return c, err
}

// moved records a transition and returns the change with its event.
func (m *Module) moved(ctx context.Context, tx pgx.Tx, id ids.ID, from, to, note, actor string, status int) (domainkit.Change, error) {
	var f, n *string
	if from != "" {
		f = &from
	}
	if note != "" {
		n = &note
	}
	if _, err := tx.Exec(ctx, `INSERT INTO complaint_history(id,complaint_id,from_state,to_state,note,actor) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), id, f, to, n, actor); err != nil {
		return domainkit.Change{}, err
	}
	c, err := m.load(ctx, tx, id, false)
	if err != nil {
		return domainkit.Change{}, err
	}
	ev, err := m.rt.Event(ctx, "property_manager.complaint.updated.v1", "manager_complaint", id, map[string]any{"complaint_id": id, "manager_account_id": c.Manager, "state": c.State, "restricted": c.Restricted})
	return domainkit.Change{Status: status, Body: c, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "complaint." + strings.ToLower(to), TargetType: "manager_complaint", TargetID: id}}, err
}

// restrict sets the manager's own profile RESTRICTED (complaint upheld) or
// back to PAUSED for the manager to republish (restriction lifted).
func (m *Module) restrict(ctx context.Context, tx pgx.Tx, manager ids.ID, on bool) ([]events.Envelope, error) {
	var id ids.ID
	var err error
	if on {
		err = tx.QueryRow(ctx, `UPDATE manager_profiles SET state='RESTRICTED',restricted_reason='COMPLAINT_UPHELD',version=version+1,updated_at=now()
			WHERE owner_type='ACCOUNT' AND owner_id=$1 RETURNING id`, manager).Scan(&id)
	} else {
		err = tx.QueryRow(ctx, `UPDATE manager_profiles SET state='PAUSED',restricted_reason=NULL,version=version+1,updated_at=now()
			WHERE owner_type='ACCOUNT' AND owner_id=$1 AND state='RESTRICTED' AND restricted_reason='COMPLAINT_UPHELD' RETURNING id`, manager).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	state, reason := "RESTRICTED", "COMPLAINT_UPHELD"
	if !on {
		state, reason = "PAUSED", "RESTRICTION_LIFTED"
	}
	ev, err := m.rt.Event(ctx, "property_manager.profile.withdrawn.v1", "manager_profile", id, map[string]any{"profile_id": id, "state": state, "reason": reason})
	return []events.Envelope{ev}, err
}

func pathID(r *http.Request, key string) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, key))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical " + key + " is required.")
	}
	return id, nil
}

func adminRef(ctx context.Context) (string, error) {
	p, err := domainkit.RequireCaller(ctx, platform.AdminService)
	if err != nil {
		return "", err
	}
	ref := "admin-service"
	if !p.Delegation.ActorID.IsZero() {
		ref += ":" + p.Delegation.ActorID.String()
	}
	return ref, nil
}

func (m *Module) decide(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "complaint_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in decisionInput
	m.rt.Command(w, r, "trust.complaint.decide", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		by, err := adminRef(ctx)
		if err != nil {
			return domainkit.Change{}, err
		}
		c, err := m.load(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if c.State != "OPEN" {
			return domainkit.Change{}, apperrors.Conflict("COMPLAINT_DECIDED", "The complaint is "+c.State+".")
		}
		restrict := in.Decision == "UPHELD" && in.Restrict
		if _, err = tx.Exec(ctx, `UPDATE manager_complaints SET state=$2,restricted=$3,version=version+1,updated_at=now() WHERE id=$1`, id, in.Decision, restrict); err != nil {
			return domainkit.Change{}, err
		}
		var extra []events.Envelope
		if restrict {
			if extra, err = m.restrict(ctx, tx, c.Manager, true); err != nil {
				return domainkit.Change{}, err
			}
		}
		ch, err := m.moved(ctx, tx, id, c.State, in.Decision, in.Note, by, http.StatusOK)
		ch.Events = append(ch.Events, extra...)
		return ch, err
	})
}

func (m *Module) appeal(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "complaint_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in noteInput
	m.rt.Command(w, r, "trust.complaint.appeal", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		c, err := m.load(ctx, tx, id, true)
		if err != nil || c.Manager != domainkit.ActorID(ctx) {
			return domainkit.Change{}, apperrors.NotFound("COMPLAINT_NOT_FOUND", "Complaint not found.")
		}
		if c.State != "UPHELD" {
			return domainkit.Change{}, apperrors.Conflict("NOT_APPEALABLE", "Only an upheld complaint can be appealed, once.")
		}
		if _, err = tx.Exec(ctx, `UPDATE manager_complaints SET state='APPEALED',version=version+1,updated_at=now() WHERE id=$1`, id); err != nil {
			return domainkit.Change{}, err
		}
		manager := c.Manager
		if err = admincases.Enqueue(ctx, tx, admincases.Request{Kind: "APPEAL", ParentKind: "MANAGER_COMPLAINT", Reference: "manager_complaint:" + id.String(), Title: "Manager appeal",
			Summary: "Manager appeal: " + strings.TrimSpace(in.Note), SubjectAccountID: &manager}); err != nil {
			return domainkit.Change{}, err
		}
		return m.moved(ctx, tx, id, c.State, "APPEALED", in.Note, "manager:"+c.Manager.String(), http.StatusOK)
	})
}

func (m *Module) decideAppeal(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "complaint_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in appealDecisionInput
	m.rt.Command(w, r, "trust.complaint.appeal_decide", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		by, err := adminRef(ctx)
		if err != nil {
			return domainkit.Change{}, err
		}
		c, err := m.load(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if c.State != "APPEALED" {
			return domainkit.Change{}, apperrors.Conflict("NOT_APPEALED", "The complaint is "+c.State+".")
		}
		to, restricted := "APPEAL_UPHELD", c.Restricted
		var extra []events.Envelope
		if in.Decision == "OVERTURNED" {
			to, restricted = "APPEAL_OVERTURNED", false
			if c.Restricted {
				if extra, err = m.restrict(ctx, tx, c.Manager, false); err != nil {
					return domainkit.Change{}, err
				}
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE manager_complaints SET state=$2,restricted=$3,version=version+1,updated_at=now() WHERE id=$1`, id, to, restricted); err != nil {
			return domainkit.Change{}, err
		}
		ch, err := m.moved(ctx, tx, id, c.State, to, in.Note, by, http.StatusOK)
		ch.Events = append(ch.Events, extra...)
		return ch, err
	})
}

func (m *Module) hide(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "rating_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in noteInput
	m.rt.Command(w, r, "trust.rating.hide", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := adminRef(ctx); err != nil {
			return domainkit.Change{}, err
		}
		var manager ids.ID
		err := tx.QueryRow(ctx, `UPDATE manager_ratings SET state='HIDDEN',hidden_reason=$2,updated_at=now() WHERE id=$1 AND state='PUBLISHED' RETURNING manager_account_id`, id, in.Note).Scan(&manager)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("RATING_NOT_FOUND", "No published rating with this id.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.performanceEvent(ctx, tx, manager)
		return domainkit.Change{Body: map[string]any{"id": id, "state": "HIDDEN"}, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "rating.hidden", TargetType: "manager_rating", TargetID: id}}, err
	})
}

// report raises a moderation case for one of the manager's ratings.
func (m *Module) report(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "rating_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in noteInput
	m.rt.Command(w, r, "trust.rating.report", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		manager := domainkit.ActorID(ctx)
		var state string
		err := tx.QueryRow(ctx, `SELECT state FROM manager_ratings WHERE id=$1 AND manager_account_id=$2 FOR UPDATE`, id, manager).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("RATING_NOT_FOUND", "Rating not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if state != "PUBLISHED" {
			return domainkit.Change{}, apperrors.Conflict("RATING_HIDDEN", "This rating is no longer published.")
		}
		if len(strings.TrimSpace(in.Note)) < 3 || len([]rune(in.Note)) > 2000 {
			return domainkit.Change{}, apperrors.InvalidRequest("Describe the concern in 3 to 2,000 characters.")
		}
		var exists bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM admin_case_requests WHERE kind='MODERATION' AND reference=$1)`, "manager_rating:"+id.String()).Scan(&exists); err != nil {
			return domainkit.Change{}, err
		}
		if exists {
			return domainkit.Change{}, apperrors.Conflict("MODERATION_REQUESTED", "This rating was already reported. Refresh your ratings.")
		}
		if err := admincases.Enqueue(ctx, tx, admincases.Request{Kind: "MODERATION", Reference: "manager_rating:" + id.String(), Title: "Rating reported by the manager",
			Summary: strings.TrimSpace(in.Note), SubjectAccountID: &manager}); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusAccepted, Body: map[string]any{"rating_id": id, "moderation": "REQUESTED"},
			Audit: &audit.Event{Action: "rating.reported", TargetType: "manager_rating", TargetID: id}}, nil
	})
}

// Use a single database snapshot so moderation cannot change the published
// count between reading the page and calculating the published average.
func (m *Module) listRatings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	limit, at, last, err := api.BeforePage(r.URL.Query(), 200)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var n int
	var average *float64
	var page []json.RawMessage
	err = m.rt.Pool.QueryRow(ctx, `SELECT count(*), avg(score)::float8, ARRAY(
        SELECT jsonb_build_object('id',r.id,'mandate_source',r.mandate_source,'score',r.score,'comment',r.comment,
          'state',r.state,'created_at',r.created_at,'moderation_requested',EXISTS(
            SELECT 1 FROM admin_case_requests WHERE kind='MODERATION' AND reference='manager_rating:'||r.id::text))
        FROM manager_ratings r WHERE r.manager_account_id=$1 AND ($2::timestamptz IS NULL OR (r.created_at,r.id)<($2,$3::uuid))
        ORDER BY r.created_at DESC,r.id DESC LIMIT $4)
        FROM manager_ratings WHERE manager_account_id=$1 AND state='PUBLISHED'`, domainkit.ActorID(ctx), at, last, limit+1).Scan(&n, &average, &page)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var next *string
	if len(page) > limit {
		var item struct {
			ID      ids.ID    `json:"id"`
			Created time.Time `json:"created_at"`
		}
		if err = json.Unmarshal(page[limit-1], &item); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		next = api.BeforeCursor(item.Created, item.ID)
		page = page[:limit]
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"items": page, "next_cursor": next, "published_count": n, "average": average, "source": "verified source relationships only"})
}

func (m *Module) complaints(ctx context.Context, where string, arg any) ([]Complaint, error) {
	rows, err := m.rt.Pool.Query(ctx, `SELECT id FROM manager_complaints WHERE `+where+` ORDER BY created_at DESC LIMIT 200`, arg)
	if err != nil {
		return nil, err
	}
	var list []ids.ID
	for rows.Next() {
		var id ids.ID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, id)
	}
	rows.Close()
	out := []Complaint{}
	err = database(ctx, m.rt, func(tx pgx.Tx) error {
		for _, id := range list {
			c, err := m.load(ctx, tx, id, false)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return nil
	})
	return out, err
}

func (m *Module) listComplaints(w http.ResponseWriter, r *http.Request) {
	out, err := m.complaints(r.Context(), `manager_account_id=$1`, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

func (m *Module) adminList(w http.ResponseWriter, r *http.Request) {
	if _, err := adminRef(r.Context()); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	state := r.URL.Query().Get("state")
	if state == "" {
		state = "OPEN"
	}
	out, err := m.complaints(r.Context(), `state=$1`, state)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

// database runs fn in a read transaction (load takes a pgx.Tx).
func database(ctx context.Context, rt *domainkit.Runtime, fn func(tx pgx.Tx) error) error {
	tx, err := rt.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return fn(tx)
}
