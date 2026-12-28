// Package oversight lets platform administration look at the records of a
// service without reading its database: the owning service declares the lists
// it offers and the exact columns of each, and serves them itself.
//
// Only admin-service acting for a named administrator is answered. A view
// never changes anything; actions go through the service's own commands.
package oversight

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Prefix is where every service serves its views.
const Prefix = "/internal/v1/oversight"

// View is one read-only list. All SQL in it is written by the service; no
// part of a request ever becomes SQL.
type View struct {
	Name  string
	Title string
	// From is the relation, Key its UUID column (newest first).
	From, Key string
	// Columns are shown exactly as listed ("email", "o.state AS state").
	Columns []string
	// Filters are the accepted query parameters and the expression each is
	// compared with.
	Filters map[string]string
	// State is counted by the summary; Time, Amount and Currency are optional.
	State, Time, Amount, Currency string
	// Personal marks a list that identifies people.
	Personal bool
}

// Source is a set of views served from one database.
type Source struct {
	Pool  *pgxpool.Pool
	Views []View
}

const (
	defaultLimit = 50
	maxLimit     = 200
)

var name = regexp.MustCompile(`^[a-z][a-z0-9-]{2,60}$`)

type bound struct {
	View
	pool *pgxpool.Pool
}

type handler struct {
	views map[string]bound
	names []string
}

// Mount serves the views of sources on the root router of a service, beside
// its other internal routes.
func Mount(r chi.Router, verifier *serviceauth.Verifier, sources ...Source) {
	h := Handler(verifier, sources...)
	serve := func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, chi.NewRouteContext())))
	}
	for _, path := range []string{"", "/{view}", "/{view}/summary", "/{view}/{id}"} {
		r.Get(Prefix+path, serve)
	}
}

// Trail is the audit history every service keeps in the shared format.
func Trail() View {
	return View{Name: "audit-events", Title: "Audit history", From: "audit_events", Key: "audit_id",
		Columns: []string{"audit_id AS id", "occurred_at", "action", "actor_type", "actor_domain", "actor_id", "calling_service", "target_type", "target_id", "request_id", "result"},
		Filters: map[string]string{"action": "action", "actor_id": "actor_id", "target_type": "target_type", "target_id": "target_id", "request_id": "request_id", "result": "result"},
		State:   "result", Time: "occurred_at"}
}

// Deliveries is the outbox every service publishes its events from.
func Deliveries() View {
	const state = "CASE WHEN dead_at IS NOT NULL THEN 'DEAD' WHEN published_at IS NOT NULL THEN 'PUBLISHED' ELSE 'WAITING' END"
	return View{Name: "event-deliveries", Title: "Events waiting, sent and given up", From: "outbox_events", Key: "event_id",
		Columns: []string{"event_id AS id", "event_type", "aggregate_type", "aggregate_id", "occurred_at", "attempts", state + " AS state", "last_error"},
		Filters: map[string]string{"state": state, "event_type": "event_type", "aggregate_id": "aggregate_id"},
		State:   state, Time: "occurred_at"}
}

// Handler serves the views of sources under Prefix. It panics on a view that
// was declared twice or cannot be served: that is a programming error.
func Handler(verifier *serviceauth.Verifier, sources ...Source) http.Handler {
	h := handler{views: map[string]bound{}}
	for _, s := range sources {
		for _, v := range s.Views {
			if _, twice := h.views[v.Name]; twice || !name.MatchString(v.Name) || v.From == "" || v.Key == "" || v.Title == "" || len(v.Columns) == 0 {
				panic("oversight: invalid view " + v.Name)
			}
			h.views[v.Name] = bound{v, s.Pool}
			h.names = append(h.names, v.Name)
		}
	}
	sort.Strings(h.names)
	r := chi.NewRouter()
	r.NotFound(httpx.NotFoundHandler().ServeHTTP)
	r.MethodNotAllowed(httpx.MethodNotAllowedHandler().ServeHTTP)
	r.Use(serviceauth.Authenticate(verifier, serviceauth.HeaderAuthorization), serviceauth.RequireCaller(platform.AdminService), named)
	r.Get(Prefix, h.catalogue)
	r.Get(Prefix+"/{view}", h.list)
	r.Get(Prefix+"/{view}/summary", h.summary)
	r.Get(Prefix+"/{view}/{id}", h.one)
	return r
}

// named refuses a call that does not say which administrator is looking.
func named(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := serviceauth.PrincipalFrom(r.Context())
		if !ok || p.Delegation.ActorDomain != platform.DomainAdmin || p.Delegation.ActorID.IsZero() {
			httpx.WriteError(w, r, apperrors.PermissionDenied("Name the administrator who is looking."))
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		next.ServeHTTP(w, r)
	})
}

func (h handler) catalogue(w http.ResponseWriter, _ *http.Request) {
	type entry struct {
		Name     string   `json:"name"`
		Title    string   `json:"title"`
		Filters  []string `json:"filters"`
		Personal bool     `json:"personal"`
	}
	out := make([]entry, 0, len(h.names))
	for _, n := range h.names {
		v := h.views[n]
		out = append(out, entry{v.Name, v.Title, v.filters(), v.Personal})
	}
	httpx.WriteData(w, http.StatusOK, map[string]any{"items": out})
}

func (v View) filters() []string {
	out := []string{}
	for f := range v.Filters {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

func (h handler) view(r *http.Request) (bound, error) {
	v, ok := h.views[chi.URLParam(r, "view")]
	if !ok {
		return v, apperrors.NotFound("VIEW_NOT_FOUND", "This service does not offer that list.")
	}
	return v, nil
}

// where builds the conditions of the request from the view's own expressions.
func (v View) where(r *http.Request, also ...string) (string, []any, error) {
	conditions, args := []string{"true"}, []any{}
	for key, values := range r.URL.Query() {
		if slices.Contains(also, key) {
			continue
		}
		if len(values) != 1 || len(values[0]) == 0 || len(values[0]) > 200 {
			return "", nil, apperrors.InvalidRequest("Give each filter once, with a value.")
		}
		switch column, known := v.Filters[key]; {
		case known:
			args = append(args, values[0])
			conditions = append(conditions, fmt.Sprintf("(%s)::text=$%d", column, len(args)))
		case (key == "from" || key == "to") && v.Time != "":
			at, err := time.Parse(time.RFC3339, values[0])
			if err != nil {
				return "", nil, apperrors.InvalidRequest("Give times as RFC 3339.")
			}
			args = append(args, at)
			conditions = append(conditions, fmt.Sprintf("%s%s$%d", v.Time, map[string]string{"from": ">=", "to": "<"}[key], len(args)))
		default:
			return "", nil, apperrors.InvalidRequest("This list cannot be filtered by " + key + ".")
		}
	}
	return strings.Join(conditions, " AND "), args, nil
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	v, err := h.view(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	where, args, err := v.where(r, "cursor", "limit")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	limit := defaultLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if limit, err = strconv.Atoi(raw); err != nil || limit < 1 || limit > maxLimit {
			httpx.WriteError(w, r, apperrors.InvalidRequest(fmt.Sprintf("Choose a limit from 1 to %d.", maxLimit)))
			return
		}
	}
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		after, err := ids.Parse(raw)
		if err != nil {
			httpx.WriteError(w, r, apperrors.InvalidRequest("Use the next cursor of this list."))
			return
		}
		args = append(args, after)
		where += fmt.Sprintf(" AND %s<$%d", v.Key, len(args))
	}
	rows, err := v.pool.Query(r.Context(), fmt.Sprintf(`SELECT k,row FROM (SELECT %[1]s AS k,(SELECT to_jsonb(x) FROM (SELECT %[2]s) x) AS row FROM %[3]s WHERE %[4]s ORDER BY %[1]s DESC LIMIT %[5]d) t`,
		v.Key, strings.Join(v.Columns, ","), v.From, where, limit+1), args...)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	type item struct {
		key ids.ID
		row json.RawMessage
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (i item, err error) { return i, row.Scan(&i.key, &i.row) })
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := struct {
		Items  []json.RawMessage `json:"items"`
		Cursor string            `json:"next_cursor,omitempty"`
	}{Items: []json.RawMessage{}}
	for i, f := range found {
		if i == limit {
			out.Cursor = found[i-1].key.String()
			break
		}
		out.Items = append(out.Items, f.row)
	}
	httpx.WriteData(w, http.StatusOK, out)
}

func (h handler) one(w http.ResponseWriter, r *http.Request) {
	v, err := h.view(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	id, err := ids.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, r, apperrors.InvalidRequest("A valid identifier is required."))
		return
	}
	var row json.RawMessage
	err = v.pool.QueryRow(r.Context(), fmt.Sprintf(`SELECT (SELECT to_jsonb(x) FROM (SELECT %s) x) FROM %s WHERE %s=$1 LIMIT 1`, strings.Join(v.Columns, ","), v.From, v.Key), id).Scan(&row)
	if err == pgx.ErrNoRows {
		err = apperrors.NotFound("RECORD_NOT_FOUND", "There is no such record.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, row)
}

// Count is one line of a summary. An amount is given only with its currency.
type Count struct {
	State       string  `json:"state"`
	Currency    *string `json:"currency,omitempty"`
	Count       int64   `json:"count"`
	AmountMinor *string `json:"amount_minor,omitempty"`
}

func (h handler) summary(w http.ResponseWriter, r *http.Request) {
	v, err := h.view(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	where, args, err := v.where(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	state, currency, amount := "'ALL'", "NULL::text", "NULL::text"
	if v.State != "" {
		state = "(" + v.State + ")::text"
	}
	if v.Amount != "" && v.Currency != "" {
		currency, amount = "("+v.Currency+")::text", "sum("+v.Amount+")::numeric::text"
	}
	rows, err := v.pool.Query(r.Context(), fmt.Sprintf(`SELECT coalesce(%s,'NONE'),%s,count(*),%s FROM %s WHERE %s GROUP BY 1,2 ORDER BY 1,2`, state, currency, amount, v.From, where), args...)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (c Count, err error) {
		return c, row.Scan(&c.State, &c.Currency, &c.Count, &c.AmountMinor)
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, http.StatusOK, map[string]any{"view": v.Name, "items": append([]Count{}, items...)})
}
