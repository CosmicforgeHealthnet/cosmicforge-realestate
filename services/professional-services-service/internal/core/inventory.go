package core

import (
	"encoding/json"
	"slices"
)

// Operation is one route as contracts describe it.
type Operation struct {
	Method     string         `json:"method"`
	Path       string         `json:"path"`
	Audience   string         `json:"audience"`
	Tag        string         `json:"tag"`
	Summary    string         `json:"summary"`
	Permission string         `json:"permission,omitempty"`
	StepUp     bool           `json:"step_up,omitempty"`
	MFA        bool           `json:"mfa,omitempty"`
	Idempotent bool           `json:"idempotency_key,omitempty"`
	Callers    []string       `json:"callers,omitempty"`
	Query      []Param        `json:"query,omitempty"`
	Status     int            `json:"status"`
	Request    map[string]any `json:"request,omitempty"`
	Response   map[string]any `json:"response,omitempty"`
}

// Inventory is the machine-readable contract of the service's modules. The
// repository's contract generator renders OpenAPI, event schemas and Postman
// from it; a test fails when the committed copy is not current.
func Inventory(routes []Route) ([]byte, error) {
	ops := []Operation{}
	for _, r := range Sorted(routes) {
		o := Operation{Method: r.Method, Path: r.Path, Audience: r.Audience, Tag: r.Tag, Summary: r.Summary, Permission: r.Permission, StepUp: r.StepUp, MFA: r.MFA,
			Idempotent: r.Mutating() && !r.NoKey, Query: r.Query, Status: r.Status}
		for _, c := range r.Callers {
			o.Callers = append(o.Callers, string(c))
		}
		if r.In != nil {
			o.Request = Schema(r.In)
		}
		if r.Out != nil && r.Status != 204 {
			o.Response = AnswerSchema(r.Out)
		}
		ops = append(ops, o)
	}
	events := map[string]EventSpec{}
	for k, v := range Events {
		if v.Aggregate != "" {
			slices.Sort(v.Required)
			events[k] = v
		}
	}
	roles := map[string][]string{}
	for _, r := range Roles() {
		roles[r] = RolePermissions(r)
	}
	out, err := json.MarshalIndent(map[string]any{"service": "professional-services-service", "operations": ops, "events": events, "permissions": Permissions, "roles": roles, "state_machines": Machines}, "", " ")
	return append(out, '\n'), err
}
