// Package api is the property-manager-service route registry. Every HTTP
// route is declared once, here or in a module's Routes(), with its handler
// and its documentation together; the router is mounted from the registry
// and internal/apidoc generates the OpenAPI documents and Postman folder
// from the same values, so handlers and contracts cannot drift.
package api

import (
	"net/http"
	"reflect"
	"sort"

	"github.com/go-chi/chi/v5"
)

// Audience is who may call a route.
type Audience int

const (
	// Public routes are gateway-forwarded and need no account (anonymous
	// discovery, sign-in).
	Public Audience = iota
	// Actor routes need a gateway-delegated PM actor with an ACTIVE account.
	Actor
	// Internal routes are signed service-to-service calls on /internal/v1.
	Internal
)

func (a Audience) String() string {
	return [...]string{"public", "actor", "internal"}[a]
}

// Param is a documented query parameter.
type Param struct {
	Name        string
	Description string
	Required    bool
}

// Route is one HTTP operation.
type Route struct {
	Method   string
	Path     string // relative to /api/v1/property-manager or /internal/v1
	Audience Audience
	// Tag is the Postman sub-folder ("00 Auth & Security", "06 Mandates & Permissions", "_Internal").
	Tag     string
	Summary string
	// Req is a zero value of the JSON request body type, or nil.
	Req any
	// Query documents query parameters.
	Query []Param
	// Status is the success status code.
	Status int
	// Handler serves the route. Nil only for routes served elsewhere
	// (documented account routes mounted by the shared runtime).
	Handler http.HandlerFunc
	// Callers documents the internal caller allow-list (Internal only).
	Callers string
	// NoIdempotencyKey marks a mutating route that does not take an
	// Idempotency-Key (sign-in, token refresh).
	NoIdempotencyKey bool
}

// ReqType returns the request body type, or nil.
func (r Route) ReqType() reflect.Type {
	if r.Req == nil {
		return nil
	}
	t := reflect.TypeOf(r.Req)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// Mutating reports whether the route changes state.
func (r Route) Mutating() bool { return r.Method != http.MethodGet && r.Method != http.MethodHead }

// Mount registers every route of aud that has a handler.
func Mount(r chi.Router, routes []Route, aud Audience) {
	for _, rt := range routes {
		if rt.Audience == aud && rt.Handler != nil {
			r.Method(rt.Method, rt.Path, rt.Handler)
		}
	}
}

// Sorted returns routes ordered by tag, path and method (stable docs).
func Sorted(routes []Route) []Route {
	out := append([]Route(nil), routes...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Tag != out[j].Tag {
			return out[i].Tag < out[j].Tag
		}
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Method < out[j].Method
	})
	return out
}
