// Package core is the shared kernel of professional-services-service: the
// typed route registry (one declaration drives the router, the OpenAPI
// documents, Postman and the permission matrix), the request principal with
// its workspace, deny-by-default permissions, tenant-scoped persistence and
// guarded state machines.
package core

import (
	"context"
	"net/http"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/apischema"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Audiences of a route.
const (
	Actor    = "actor"    // a signed-in professional through the gateway
	Public   = "public"   // gateway-forwarded, no professional account
	Internal = "internal" // signed service-to-service call
	Client   = "client"   // gateway-forwarded, institution API credential
)

// Param documents a query parameter.
type Param struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Required    bool   `json:"required,omitempty"`
}

// Route is one HTTP operation.
type Route struct {
	Method, Path, Audience, Permission, Tag, Summary string
	Status                                           int
	Callers                                          []platform.Service
	Query                                            []Param
	StepUp, MFA, NoKey, Import                       bool
	In, Out                                          reflect.Type
	handler                                          func(*Env, Route) http.HandlerFunc
}

// Mutating reports whether the route changes state.
func (r Route) Mutating() bool { return r.Method != http.MethodGet }

// Option adjusts a route.
type Option func(*Route)

// Status sets the success status.
func Status(n int) Option { return func(r *Route) { r.Status = n } }

// StepUp requires a recent step-up on the session.
func StepUp() Option { return func(r *Route) { r.StepUp = true } }

// MFA requires a step-up proved with the account's second factor.
func MFA() Option { return func(r *Route) { r.StepUp, r.MFA = true, true } }

// Anonymous makes the route callable without a professional account.
func Anonymous() Option { return func(r *Route) { r.Audience = Public } }

// ClientAPI authenticates the route with an institution API credential.
func ClientAPI() Option { return func(r *Route) { r.Audience = Client } }

// From makes the route internal, callable only by the named services.
func From(callers ...platform.Service) Option {
	return func(r *Route) { r.Audience, r.Callers = Internal, callers }
}

// NoKey exempts a mutating route from the Idempotency-Key (sign-in flows).
func NoKey() Option { return func(r *Route) { r.NoKey = true } }

// MaxImport bounds the body of an import; other routes take domainkit.MaxBody.
const MaxImport = 1 << 20

// Import lets the route take a large body.
func Import() Option { return func(r *Route) { r.Import = true } }

// Q documents a query parameter.
func Q(name, description string) Option {
	return func(r *Route) { r.Query = append(r.Query, Param{Name: name, Description: description}) }
}

func build(method, path, permission, summary string, status int, opts []Option) Route {
	r := Route{Method: method, Path: path, Permission: permission, Summary: summary, Audience: Actor, Status: status}
	for _, o := range opts {
		o(&r)
	}
	return r
}

func typeOf[T any]() reflect.Type { return reflect.TypeOf((*T)(nil)).Elem() }

// None is an empty request or response body.
type None struct{}

// Get declares a read.
func Get[Out any](path, permission, summary string, fn func(*C) (Out, error), opts ...Option) Route {
	r := build(http.MethodGet, path, permission, summary, http.StatusOK, opts)
	r.Out = typeOf[Out]()
	r.handler = func(e *Env, r Route) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			c, err := e.begin(req, r)
			if err == nil {
				var out Out
				if out, err = fn(c); err == nil {
					w.Header().Set("Cache-Control", "private, no-store")
					httpx.WriteData(w, r.Status, apischema.Filled(out))
					return
				}
			}
			httpx.WriteError(w, req, dbError(err))
		}
	}
	return r
}

// Post declares a command that only needs its own transaction.
func Post[In, Out any](path, permission, summary string, fn func(*C, In) (Out, error), opts ...Option) Route {
	return Command(http.MethodPost, path, permission, summary, nil, func(c *C, in In, _ None) (Out, error) { return fn(c, in) }, opts...)
}

// Put declares a replacing command.
func Put[In, Out any](path, permission, summary string, fn func(*C, In) (Out, error), opts ...Option) Route {
	return Command(http.MethodPut, path, permission, summary, nil, func(c *C, in In, _ None) (Out, error) { return fn(c, in) }, opts...)
}

// Delete declares a revoking command.
func Delete[Out any](path, permission, summary string, fn func(*C) (Out, error), opts ...Option) Route {
	return Command(http.MethodDelete, path, permission, summary, nil, func(c *C, _ None, _ None) (Out, error) { return fn(c) }, opts...)
}

// PostX declares a command whose pre step calls authoritative services after
// the idempotency key is claimed and before the transaction opens.
func PostX[In, X, Out any](path, permission, summary string, pre func(*C, In) (X, error), fn func(*C, In, X) (Out, error), opts ...Option) Route {
	return Command(http.MethodPost, path, permission, summary, pre, fn, opts...)
}

// Command declares a mutating operation.
func Command[In, X, Out any](method, path, permission, summary string, pre func(*C, In) (X, error), fn func(*C, In, X) (Out, error), opts ...Option) Route {
	r := build(method, path, permission, summary, http.StatusOK, opts)
	if typeOf[In]() != typeOf[None]() {
		r.In = typeOf[In]()
	}
	r.Out = typeOf[Out]()
	scope := r.Audience + ":" + method + " " + path
	r.handler = func(e *Env, r Route) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			c, err := e.begin(req, r)
			if err != nil {
				httpx.WriteError(w, req, dbError(err))
				return
			}
			// The principal may refine the request context (client API actor).
			req = req.WithContext(c.Context)
			var in In
			var x X
			var body any
			if r.In != nil {
				body = &in
			}
			step := func(ctx context.Context) error {
				if body != nil {
					if err := Validate(in); err != nil {
						return err
					}
				}
				if pre == nil {
					return nil
				}
				c.Context = ctx
				x, err = pre(c, in)
				return dbError(err)
			}
			e.RT.CommandWithPre(w, req, scope, body, step, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
				c.Context, c.Tx = ctx, tx
				if err := c.recheck(); err != nil {
					return domainkit.Change{}, err
				}
				out, err := fn(c, in, x)
				if err != nil {
					return domainkit.Change{}, dbError(err)
				}
				for i := range c.audits {
					if _, err = e.RT.Audit.Record(ctx, tx, c.audits[i]); err != nil {
						return domainkit.Change{}, err
					}
				}
				return domainkit.Change{Status: r.Status, Body: apischema.Filled(out), Events: c.events}, nil
			})
		}
	}
	return r
}

// Plain declares an operation that manages its own transactions and stores no
// replayable response: sign-in flows and answers that carry one-time secrets.
func Plain[In, Out any](method, path, permission, summary string, fn func(*C, In) (Out, error), opts ...Option) Route {
	r := build(method, path, permission, summary, http.StatusOK, append(opts, NoKey()))
	if typeOf[In]() != typeOf[None]() {
		r.In = typeOf[In]()
	}
	r.Out = typeOf[Out]()
	r.handler = func(e *Env, r Route) http.HandlerFunc {
		return func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			c, err := e.begin(req, r)
			var in In
			if err == nil && r.In != nil {
				if err = httpx.DecodeJSON(w, req, &in, 64<<10); err == nil {
					err = Validate(in)
				}
			}
			if err != nil {
				httpx.WriteError(w, req, dbError(err))
				return
			}
			out, err := fn(c, in)
			if err != nil {
				httpx.WriteError(w, req, dbError(err))
				return
			}
			if r.Status == http.StatusNoContent {
				w.WriteHeader(r.Status)
				return
			}
			httpx.WriteData(w, r.Status, apischema.Filled(out))
		}
	}
	return r
}

// Links are the operations of linked accounts, which the platform's shared
// account code serves in every application alike.
func Links() []Route {
	var out []Route
	for _, o := range domainkit.LinkRoutes {
		r := Route{Method: o.Method, Path: o.Path, Summary: o.Summary, Audience: Actor, Status: o.Status, NoKey: !o.Keyed && o.Method != http.MethodGet, Out: reflect.TypeOf(o.Out)}
		if o.In != nil {
			r.In = reflect.TypeOf(o.In)
		}
		if o.List {
			r.Out = reflect.SliceOf(r.Out)
		}
		for _, q := range o.Query {
			r.Query = append(r.Query, Param{Name: q, Description: domainkit.LinkQuery[q]})
		}
		r.handler = func(e *Env, r Route) http.HandlerFunc {
			return func(w http.ResponseWriter, req *http.Request) {
				c, err := e.begin(req, r)
				if err != nil {
					httpx.WriteError(w, req, dbError(err))
					return
				}
				o.Serve(e.RT.Links, func(*http.Request) (domainkit.LinkActor, error) {
					return domainkit.LinkActor{Account: c.P.Account, Session: c.P.Session}, nil
				})(w, req.WithContext(c))
			}
		}
		out = append(out, r)
	}
	return out
}

// Tagged sets the documentation tag of a module's routes.
func Tagged(tag string, routes ...Route) []Route {
	for i := range routes {
		routes[i].Tag = tag
	}
	return routes
}

// Mount registers the routes of the given audiences.
func Mount(e *Env, r chi.Router, routes []Route, audiences ...string) {
	for _, rt := range routes {
		for _, a := range audiences {
			if rt.Audience == a {
				var h http.Handler = rt.handler(e, rt)
				if !rt.Import {
					h = httpx.MaxBody(domainkit.MaxBody)(h)
				}
				r.Method(rt.Method, rt.Path, h)
			}
		}
	}
}

// Sorted orders routes for documentation.
func Sorted(routes []Route) []Route {
	out := append([]Route(nil), routes...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return strings.Join([]string{a.Audience, a.Path, a.Method}, " ") < strings.Join([]string{b.Audience, b.Path, b.Method}, " ")
	})
	return out
}

var pathParam = regexp.MustCompile(`\{([a-z_]+)\}`)

// pathIDs validates every identifier in the path ("id" or "*_id").
func pathIDs(req *http.Request, path string) (map[string]ids.ID, error) {
	out := map[string]ids.ID{}
	for _, m := range pathParam.FindAllStringSubmatch(path, -1) {
		if m[1] != "id" && !strings.HasSuffix(m[1], "_id") {
			continue
		}
		id, err := ids.ParseV7(chi.URLParam(req, m[1]))
		if err != nil {
			return nil, apperrors.InvalidRequest("A canonical identifier is required.")
		}
		out[m[1]] = id
	}
	return out, nil
}
