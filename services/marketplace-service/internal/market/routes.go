package market

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/apischema"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Param documents a query parameter.
type Param struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required,omitempty"`
}

// Route is one operation. The list of routes drives the router and the
// published contracts (contracts/registry/marketplace.json).
type Route struct {
	Method, Path, Audience, Tag, Summary string
	Status                               int
	Query                                []Param
	In, Out                              reflect.Type
	NoKey, StepUp                        bool
	Handler                              http.HandlerFunc
}

type option func(*Route)

func q(name, description string) option {
	return func(r *Route) { r.Query = append(r.Query, Param{Name: name, Description: description}) }
}

var (
	page     = []option{q("cursor", "The next_cursor of the previous page"), q("limit", "Page size (1-100)")}
	everyone = func(r *Route) { r.Audience = "public" }
	internal = func(r *Route) { r.Audience = "internal" }
	keyless  = func(r *Route) { r.NoKey = true }
	created  = func(r *Route) { r.Status = http.StatusCreated }
	accepted = func(r *Route) { r.Status = http.StatusAccepted }
	stepUp   = func(r *Route) { r.StepUp = true }
)

func typeOf[T any]() reflect.Type { return reflect.TypeOf((*T)(nil)).Elem() }

// None is an empty body.
type None struct{}

// Page is a list with the cursor of its next page.
type Page[T any] struct {
	Items []T    `json:"items"`
	Next  string `json:"next_cursor"`
}

func pageOf[T any](items []T) Page[T] {
	if items == nil {
		items = []T{}
	}
	return Page[T]{Items: items}
}

func route(method, path, tag, summary string, in, out reflect.Type, h http.HandlerFunc, opts ...option) Route {
	r := Route{Method: method, Path: path, Tag: tag, Summary: summary, Audience: "actor", Status: http.StatusOK, In: in, Out: out, Handler: h}
	for _, o := range opts {
		o(&r)
	}
	return r
}

// Call is one request of a signed-in person (or of nobody on public routes).
type Call struct {
	*http.Request
	Account ids.ID
	path    func(string) string
}

// ID reads an identifier of the path.
func (c *Call) ID(name string) (ids.ID, error) {
	id, err := ids.ParseV7(c.path(name))
	if err != nil {
		return id, apperrors.InvalidRequest("A valid identifier is required.")
	}
	return id, nil
}

// Param reads a plain word of the path.
func (c *Call) Param(name string) string { return c.path(name) }

// Q reads a query parameter.
func (c *Call) Q(name string) string { return strings.TrimSpace(c.URL.Query().Get(name)) }

func callOf(r *http.Request) *Call {
	return &Call{Request: r, Account: domainkit.ActorID(r.Context()), path: func(n string) string { return chi.URLParam(r, n) }}
}

// get declares a read.
func get[Out any](path, tag, summary string, fn func(ctx context.Context, c *Call) (Out, error), opts ...option) Route {
	return route(http.MethodGet, path, tag, summary, nil, typeOf[Out](), func(w http.ResponseWriter, r *http.Request) {
		private(w)
		out, err := fn(r.Context(), callOf(r))
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		domainkit.Data(w, http.StatusOK, apischema.Filled(out))
	}, opts...)
}

// Done is what a command changed.
type Done[Out any] struct {
	Body   Out
	Audit  *audit.Event
	Events []events.Envelope
}

func done[Out any](body Out, action, target string, id ids.ID, meta map[string]any) (Done[Out], error) {
	return Done[Out]{Body: body, Audit: &audit.Event{Action: action, TargetType: target, TargetID: id, Metadata: meta}}, nil
}

// command declares a change that Marketplace makes in its own database.
func command[In, Out any](s *Service, method, path, tag, summary string, fn func(ctx context.Context, tx pgx.Tx, c *Call, in In) (Done[Out], error), opts ...option) Route {
	return remote(s, method, path, tag, summary, nil, func(ctx context.Context, tx pgx.Tx, c *Call, in In, _ None) (Done[Out], error) {
		return fn(ctx, tx, c, in)
	}, opts...)
}

// remote declares a change that another service makes first. before runs
// outside the transaction with the key of the request, so that a repeated
// request reaches the other service with the same key and is answered from
// its first result.
func remote[In, Mid, Out any](s *Service, method, path, tag, summary string, before func(ctx context.Context, c *Call, in In, key string) (Mid, error), fn func(ctx context.Context, tx pgx.Tx, c *Call, in In, mid Mid) (Done[Out], error), opts ...option) Route {
	in := typeOf[In]()
	if in == typeOf[None]() {
		in = nil
	}
	rt := route(method, path, tag, summary, in, typeOf[Out](), nil, opts...)
	scope := "market:" + method + ":" + path
	status := rt.Status
	rt.Handler = func(w http.ResponseWriter, r *http.Request) {
		private(w)
		c := callOf(r)
		var v In
		var mid Mid
		var target any
		if in != nil {
			target = &v
		}
		s.RT.CommandWithPre(w, r, scope, target, func(ctx context.Context) error {
			if in != nil {
				if err := apischema.Validate(v); err != nil {
					return err
				}
			}
			if before == nil {
				return nil
			}
			var err error
			mid, err = before(ctx, c, v, remoteKey(c.Account, scope, r.URL.Path, r.Header.Get("Idempotency-Key")))
			return err
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			d, err := fn(ctx, tx, c, v, mid)
			return domainkit.Change{Status: status, Body: apischema.Filled(d.Body), Audit: d.Audit, Events: d.Events}, err
		})
	}
	return rt
}

// Mount registers the routes of one audience.
func (s *Service) Mount(r chi.Router, audience string) {
	for _, x := range s.Routes() {
		if x.Audience == audience {
			r.Method(x.Method, x.Path, x.Handler)
		}
	}
}

// Inventory is the machine-readable contract that the repository renders
// into OpenAPI and Postman.
func Inventory() ([]byte, error) {
	type operation struct {
		Method   string         `json:"method"`
		Path     string         `json:"path"`
		Audience string         `json:"audience"`
		Tag      string         `json:"tag"`
		Summary  string         `json:"summary"`
		StepUp   bool           `json:"step_up,omitempty"`
		Key      bool           `json:"idempotency_key,omitempty"`
		Callers  []string       `json:"callers,omitempty"`
		Query    []Param        `json:"query,omitempty"`
		Status   int            `json:"status"`
		Request  map[string]any `json:"request,omitempty"`
		Response map[string]any `json:"response,omitempty"`
	}
	routes := (&Service{}).Routes()
	slices.SortFunc(routes, func(a, b Route) int { return strings.Compare(a.Path+" "+a.Method, b.Path+" "+b.Method) })
	ops := []operation{}
	for _, r := range routes {
		o := operation{Method: r.Method, Path: r.Path, Audience: r.Audience, Tag: r.Tag, Summary: r.Summary, StepUp: r.StepUp, Key: r.Method != http.MethodGet && !r.NoKey, Query: r.Query, Status: r.Status}
		if r.Audience == "internal" {
			o.Callers = []string{"admin-service"}
		}
		if r.In != nil {
			o.Request = apischema.Schema(r.In)
		}
		if r.Out != nil {
			o.Response = apischema.AnswerSchema(r.Out)
		}
		ops = append(ops, o)
	}
	out, err := json.MarshalIndent(map[string]any{"service": "marketplace-service", "operations": ops, "events": map[string]any{}}, "", " ")
	return append(out, '\n'), err
}
