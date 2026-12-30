// Package apidoc generates the property-manager-service contracts from the
// route registry and event catalogue (internal/app):
//
//	contracts/public/openapi/property-manager.yaml
//	contracts/internal/openapi/property-manager-service-domain.yaml
//	contracts/events/property-managers/<event_type>.schema.json
//	postman/CosmicForge_RealEstate.postman_collection.json (folder "04 Property Manager")
//
// Run `go run ./cmd/apidocgen` from the service directory. A test fails when
// the committed files differ from the generated output.
package apidoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/delegation"
)

// Paths relative to the repository root.
const (
	PublicSpec   = "contracts/public/openapi/property-manager.yaml"
	InternalSpec = "contracts/internal/openapi/property-manager-service-domain.yaml"
	EventsDir    = "contracts/events/property-managers/"
	Collection   = "postman/CosmicForge_RealEstate.postman_collection.json"
	Folder       = "04 Property Manager"

	domain  = "property-manager"
	service = "property-manager-service"
	title   = "Property Manager API"
)

const description = "Passwordless accounts (email + emailed one-time code; no passwords), sessions, devices and step-up. " +
	"Actor routes require this service's access token, re-verified against the live session on every request. " +
	"Mandates projected from Business manager assignments. Acceptance, capability decisions and delegated actions are re-validated live by Business; " +
	"revocation, suspension and expiry follow Business events. Owner mandates are projected from Individual Owner manager.assignment.* events; " +
	"the manager's response and activity go back to the owner as events and are re-authorized there."

var paramRE = regexp.MustCompile(`\{(\w+)\}`)

func registry() *app.Service { return app.Compose(nil, app.Deps{}) }

func envelope() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{"data": map[string]any{"type": "object"}}, "required": []any{"data"}}
}

func operationID(prefix string, rt api.Route) string {
	return strings.NewReplacer("/", "_", "{", "", "}", "", "-", "_").Replace(prefix + domain + rt.Method + rt.Path)
}

func params(rt api.Route, idempotencyRequired bool) []any {
	var out []any
	for _, m := range paramRE.FindAllStringSubmatch(rt.Path, -1) {
		out = append(out, map[string]any{"name": m[1], "in": "path", "required": true, "schema": parameterSchema(m[1], rt.Path)})
	}
	for _, q := range rt.Query {
		p := map[string]any{"name": q.Name, "in": "query", "required": q.Required, "schema": parameterSchema(q.Name, rt.Path)}
		if q.Description != "" {
			p["description"] = q.Description
		}
		out = append(out, p)
	}
	if rt.Mutating() && !rt.NoIdempotencyKey {
		out = append(out, map[string]any{"name": "Idempotency-Key", "in": "header", "required": idempotencyRequired, "schema": api.Str})
	}
	return out
}

func body(rt api.Route) map[string]any {
	t := rt.ReqType()
	if t == nil {
		return nil
	}
	request := api.Schema(t)
	if rt.Path == "/field-tasks/{task_id}/inspection" {
		request["description"] = "A one-time location is optional. Only send a complete pair when the inspector has consented."
		request["if"] = schema{"required": []string{"location_consented"}, "properties": schema{"location_consented": schema{"const": true}}}
		request["then"] = schema{"required": []string{"latitude", "longitude"}}
		request["else"] = schema{"not": schema{"anyOf": []schema{{"required": []string{"latitude"}}, {"required": []string{"longitude"}}}}}
	}
	return map[string]any{"required": true, "content": map[string]any{"application/json": map[string]any{"schema": request}}}
}

// PublicOpenAPI is the gateway actor/public document.
func PublicOpenAPI() map[string]any {
	upstream := professionalSchemas()
	paths := map[string]any{}
	for _, rt := range registry().Routes() {
		if rt.Audience == api.Internal {
			continue
		}
		op := map[string]any{
			"summary":     rt.Summary,
			"operationId": operationID("", rt),
			"responses": map[string]any{
				fmt.Sprint(rt.Status): map[string]any{"description": "Success", "content": map[string]any{"application/json": map[string]any{"schema": envelope()}}},
				"default":             map[string]any{"description": "Platform error envelope", "content": map[string]any{"application/json": map[string]any{"schema": map[string]any{"$ref": "#/components/schemas/Error"}}}},
			},
			"security": []any{},
		}
		if rt.Audience == api.Actor {
			op["security"] = []any{map[string]any{"bearerAuth": []any{}}}
			op["description"] = "Requires an ACTIVE account with role " + delegation.Role + "."
		}
		if ps := params(rt, !rt.NoIdempotencyKey); len(ps) > 0 {
			op["parameters"] = ps
		}
		if b := body(rt); b != nil {
			op["requestBody"] = b
		}
		describe(rt, op, upstream)
		item, _ := paths["/api/v1/"+domain+rt.Path].(map[string]any)
		if item == nil {
			item = map[string]any{}
			paths["/api/v1/"+domain+rt.Path] = item
		}
		item[strings.ToLower(rt.Method)] = op
	}
	str := api.Str
	return map[string]any{
		"openapi": "3.1.0",
		"info":    map[string]any{"title": title, "version": "1.0.0", "description": description},
		"servers": []any{map[string]any{"url": "{gateway}", "variables": map[string]any{"gateway": map[string]any{"default": "http://localhost:8080"}}}},
		"paths":   paths,
		"components": map[string]any{
			"securitySchemes": map[string]any{"bearerAuth": map[string]any{"type": "http", "scheme": "bearer", "bearerFormat": "JWT"}},
			"schemas": map[string]any{"Error": map[string]any{"type": "object", "required": []any{"error"}, "properties": map[string]any{
				"error": map[string]any{"type": "object", "required": []any{"code", "message"}, "properties": map[string]any{"code": str, "message": str, "request_id": str}}}}},
		},
	}
}

// InternalOpenAPI is the signed service-to-service document.
func InternalOpenAPI() map[string]any {
	paths := map[string]any{}
	for _, rt := range registry().Routes() {
		if rt.Audience != api.Internal {
			continue
		}
		summary := rt.Summary
		op := map[string]any{
			"summary":     summary,
			"operationId": operationID("internal", rt),
			"security":    []any{map[string]any{"serviceToken": []any{}}},
			"responses":   map[string]any{fmt.Sprint(rt.Status): map[string]any{"description": "Success", "content": map[string]any{"application/json": map[string]any{"schema": envelope()}}}},
		}
		if rt.Callers != "" {
			op["description"] = "Caller allow-list: " + rt.Callers + "."
		}
		if ps := params(rt, !rt.NoIdempotencyKey); len(ps) > 0 {
			op["parameters"] = ps
		}
		if b := body(rt); b != nil {
			op["requestBody"] = b
		}
		item, _ := paths["/internal/v1"+rt.Path].(map[string]any)
		if item == nil {
			item = map[string]any{}
			paths["/internal/v1"+rt.Path] = item
		}
		item[strings.ToLower(rt.Method)] = op
	}
	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{"title": service + " internal API", "version": "1.0.0",
			"description": "Signed service-to-service routes (EdDSA service JWT in Authorization, explicit caller allow-list). Never routed by the public gateway."},
		"paths":      paths,
		"components": map[string]any{"securitySchemes": map[string]any{"serviceToken": map[string]any{"type": "http", "scheme": "bearer", "bearerFormat": "service JWT"}}},
	}
}

// EventSchema is the JSON Schema of one produced event type.
func EventSchema(e api.Event) map[string]any {
	return map[string]any{
		"$schema":     "https://json-schema.org/draft/2020-12/schema",
		"$id":         "https://contracts.cosmicforge.realestate/events/property-managers/" + e.Type + ".schema.json",
		"title":       e.Type,
		"description": "Producer: " + service + ". Subject: realestate." + e.Type + ". Aggregate: " + e.Aggregate + ".",
		"allOf":       []any{map[string]any{"$ref": "../../schemas/event-envelope.schema.json"}},
		"properties": map[string]any{
			"event_type":     map[string]any{"const": e.Type},
			"producer":       map[string]any{"const": service},
			"aggregate_type": map[string]any{"const": e.Aggregate},
			"payload":        map[string]any{"type": "object", "properties": e.Payload, "required": e.Required},
		},
	}
}

// Generate renders every generated file (path → content) given the current
// Postman collection.
func Generate(collection []byte) (map[string][]byte, error) {
	out := map[string][]byte{}
	var err error
	if out[PublicSpec], err = indent(PublicOpenAPI()); err != nil {
		return nil, err
	}
	if out[InternalSpec], err = indent(InternalOpenAPI()); err != nil {
		return nil, err
	}
	for _, e := range registry().Events() {
		if out[EventsDir+e.Type+".schema.json"], err = indent(EventSchema(e)); err != nil {
			return nil, err
		}
	}
	if out[Collection], err = MergePostman(collection); err != nil {
		return nil, err
	}
	return out, nil
}

// SortedKeys returns the map keys in order.
func SortedKeys(m map[string][]byte) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func indent(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
