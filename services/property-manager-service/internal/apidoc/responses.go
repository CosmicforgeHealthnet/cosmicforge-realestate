package apidoc

import (
	"encoding/json"
	"fmt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/appointments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/communication"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/delegation"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/fees"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/fieldwork"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/pricing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/providers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/reports"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/trust"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/workspace"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
)

type schema = map[string]any

func providerProfession() schema {
	return api.Enum("VALUER", "SURVEYOR", "LAWYER", "INSPECTOR", "ARCHITECT", "ENGINEER", "AUDITOR", "QUANTITY_SURVEYOR", "PRINCIPAL_CONTRACTOR")
}
func deliveryStates() schema { return api.Enum("QUEUED", "SENT", "DELIVERED", "SUPPRESSED", "FAILED") }

func parameterSchema(name, path string) schema {
	if path == "/sessions" || path == "/devices" || path == "/security-events" {
		switch name {
		case "cursor":
			return schema{"type": "string"}
		case "limit":
			if path == "/security-events" {
				return schema{"type": "integer", "minimum": 1, "maximum": 200, "default": 50}
			}
			return schema{"type": "integer", "minimum": 1, "maximum": 100, "default": 100}
		}
	}
	if path == "/appointment-requests" || path == "/agreements" {
		if name == "manager_owner_id" {
			return api.UUID
		}
		if name == "view" {
			if path == "/agreements" {
				return api.Enum("ALL", "ACTIVE")
			}
			return api.Enum("ALL", "WITH_AGREEMENT")
		}
	}
	if path == "/reconciliation-tasks" && name == "state" {
		return api.Enum("OPEN", "DISCARDED", "RESOLVED")
	}
	if path == "/reconciliation-tasks" || path == "/communication-contexts" || path == "/appointment-requests" || path == "/agreements" {
		switch name {
		case "limit":
			return schema{"type": "integer", "minimum": 1, "maximum": 200, "default": 200}
		case "cursor":
			return schema{"type": "string"}
		}
	}
	if path == "/notification-status" {
		switch name {
		case "delivery_state":
			return deliveryStates()
		case "cursor":
			return schema{"type": "string"}
		case "limit":
			return schema{"type": "integer", "minimum": 1, "maximum": 100, "default": 100}
		}
	}
	if path == "/professionals" {
		switch name {
		case "profession":
			return providerProfession()
		case "region":
			return schema{"type": "string", "pattern": "^[A-Z]{2}(-[A-Z0-9]{1,3})?$"}
		case "language":
			return schema{"type": "string", "pattern": "^[a-z]{2}$"}
		}
	}
	if path == "/supply-offers" || path == "/vendors" {
		switch name {
		case "cursor":
			return api.UUID
		case "kind":
			return api.Enum("GOODS", "SERVICE", "RENTAL", "VENDORS")
		}
	}
	if path == "/field-tasks" {
		switch name {
		case "open", "overdue":
			return api.Enum("only")
		case "assigned":
			return api.Enum("me", "unassigned")
		}
	}
	if path == "/delegated-commands" {
		switch name {
		case "workspace":
			return api.Enum("PERSONAL")
		case "view":
			return api.Enum("SUMMARY")
		case "outcome":
			return api.Enum("UNCERTAIN", "COMMITTED", "DENIED", "CONFLICT")
		case "action":
			keys := make([]string, 0, len(commands.Registry))
			for _, a := range commands.Registry {
				keys = append(keys, a.Key)
			}
			return api.Enum(keys...)
		}
	}
	switch name {
	case "activity":
		return api.Enum("CREATED", "COMPLETED")
	case "activity_day":
		return schema{"type": "string", "format": "date"}
	case "control":
		return api.Enum("REQUEST", "REVOKE", "POLICY")
	case "room_view":
		return api.Enum("ROOMS", "OPTIONS")
	case "section":
		if path == "/sales" {
			return api.Enum("SALES", "OFFERS")
		}
		return api.Enum("TERMS", "BUDGETS")
	case "record_kind":
		return api.Enum("REQUEST", "WORK_ORDER")
	case "mandate_source", "source":
		if path == "/property-controls" || path == "/sales" {
			return api.Enum("OWNER")
		}
		return api.Enum("OWNER", "BUSINESS")
	case "calendar_limit":
		return schema{"type": "integer", "minimum": 1, "maximum": 500, "default": 500}
	case "calendar_after", "calendar_zone":
		return schema{"type": "string"}
	case "from", "to", "before":

		return timestamp
	case "offset":
		if path == "/delegated-commands" || path == "/fees" || path == "/payouts" || path == "/field-tasks" || path == "/portfolio" {
			return schema{"type": "integer", "minimum": 0, "maximum": 10000000, "default": 0}
		}
		return schema{"type": "integer", "minimum": 0}
	case "version":
		return api.Int
	case "limit":
		if commands.IsPropertyList(path) {
			return schema{"type": "integer", "minimum": 1, "maximum": 100, "default": 100}
		}
		switch path {
		case "/fees", "/field-tasks", "/portfolio":
			return schema{"type": "integer", "minimum": 1, "maximum": 500, "default": 500}
		case "/delegated-commands", "/payouts", "/ratings":
			return schema{"type": "integer", "minimum": 1, "maximum": 200, "default": 200}
		}
		return schema{"type": "integer", "minimum": 1}
	case "cursor":
		if commands.IsPropertyList(path) {
			return schema{"type": "string", "minLength": 1, "maxLength": 1024}
		}
		return api.Str
	case "max_from_price_minor":
		return api.Int
	case "capacity_available", "emergency":
		return boolean
	}
	if name == "id" || strings.HasSuffix(name, "_id") {
		return api.UUID
	}
	return api.Str
}

// Read only at documentation generation time. The owning service is the source
// for both sides of the proxy. The PM gateway always wraps the result as 200.
func professionalSchemas() schema {
	return pathsOf("contracts/internal/openapi/professional-services-service-domain.yaml")
}

func pathsOf(contract string) schema {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	for {
		raw, err := os.ReadFile(filepath.Join(dir, contract))
		if err == nil {
			var doc struct{ Paths schema }
			if err = json.Unmarshal(raw, &doc); err != nil {
				panic(err)
			}
			return doc.Paths
		}
		if filepath.Dir(dir) == dir {
			panic(err)
		}
		dir = filepath.Dir(dir)
	}
}

func normalize(v any) {
	switch x := v.(type) {
	case []any:
		for _, s := range x {
			normalize(s)
		}
	case schema:
		if x["nullable"] == true && x["type"] != nil {
			x["type"] = []any{x["type"], "null"}
			delete(x, "nullable")
		}
		for _, s := range x {
			normalize(s)
		}
	}
}

var enteredByProfessionals = sync.OnceValue(func() map[string]any {
	return entered(pathsOf("contracts/public/openapi/professional-services.yaml"))
})

// entered finds the fields that somebody must fill in, by the names of all
// fields of the object they belong to.
func entered(paths schema) map[string]any {
	out := map[string]any{}
	var read func(v any, request bool)
	read = func(v any, request bool) {
		switch x := v.(type) {
		case []any:
			for _, s := range x {
				read(s, request)
			}
		case schema:
			if fields, ok := x["properties"].(schema); ok && request {
				if names, ok := x["required"].([]any); ok {
					out[namesOf(fields)] = names
				}
			}
			for k, s := range x {
				read(s, request || k == "requestBody")
			}
		}
	}
	read(paths, false)
	return out
}

func namesOf(fields schema) string {
	return strings.Join(slices.Sorted(maps.Keys(fields)), " ")
}

// onlyEntered promises of a professional's record no more than that the entered
// fields are there. The source now names every field it always writes, but the
// manager's application is built for fields that may be missing.
func onlyEntered(v any, must map[string]any) {
	switch x := v.(type) {
	case []any:
		for _, s := range x {
			onlyEntered(s, must)
		}
	case schema:
		if fields, ok := x["properties"].(schema); ok && fields["data"] == nil {
			delete(x, "required")
			if names, ok := must[namesOf(fields)]; ok && fields["items"] == nil {
				x["required"] = names
			}
		}
		for _, s := range x {
			onlyEntered(s, must)
		}
	}
}

func professional(rt api.Route, op, upstream schema) {
	path := "/internal/v1/professionals" + strings.TrimPrefix(rt.Path, "/professional-services/{mandate_source}/{mandate_id}")
	src := upstream[path].(schema)[strings.ToLower(rt.Method)].(schema)
	normalize(src)
	onlyEntered(src["responses"], enteredByProfessionals())
	if b, ok := src["requestBody"].(schema); ok {
		if path == "/internal/v1/professionals/bookings/{id}/answer" {
			s := b["content"].(schema)["application/json"].(schema)["schema"].(schema)
			fields := s["properties"].(schema)
			delete(fields, "scope")
			fields["allows_access"] = schema{"type": "boolean", "enum": []any{false}, "description": "A visit confirmation does not grant entry."}
		}
		if path == "/internal/v1/professionals/requests" {
			s := b["content"].(schema)["application/json"].(schema)["schema"].(schema)
			for _, k := range []string{"origin_id", "party_role", "property_ref", "authority_reference", "origin_type", "sale_ref", "project_ref"} {
				delete(s["properties"].(schema), k)
				if keys, ok := s["required"].([]any); ok {
					s["required"] = slices.DeleteFunc(keys, func(x any) bool { return x == k })
				}
			}
		}
		op["requestBody"] = b
	}
	parameters, _ := src["parameters"].([]any)
	for _, v := range parameters {
		if v.(schema)["in"] == "query" && !strings.HasSuffix(path, "/timeline") {
			op["parameters"] = append(op["parameters"].([]any), v)
		}
	}
	for code, res := range src["responses"].(schema) {
		if strings.HasPrefix(code, "2") {
			op["responses"].(schema)["200"] = res
			return
		}
	}
	panic(path)
}

var timestamp = schema{"type": "string", "format": "date-time"}
var boolean = schema{"type": "boolean"}

func obj(fields schema) schema {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return schema{"type": "object", "properties": fields, "required": keys}
}
func array(item schema) schema    { return schema{"type": "array", "items": item} }
func nullable(item schema) schema { return schema{"anyOf": []any{item, schema{"type": "null"}}} }
func model(v any) schema          { return outputType(reflect.TypeOf(v)) }

// agreementTerms describes the immutable JSON stored by appointments.buildTerms.
// Versions created for an amendment also carry the effective date and day-based adjustment.
func agreementTerms() schema {
	id, str, n := api.UUID, api.Str, api.Int
	date := schema{"type": "string", "format": "date"}
	minor := schema{"type": "integer", "format": "int64"}
	stringsList := nullable(array(str))
	quote := model(appointments.Quote{})["properties"].(schema)
	fields := schema{
		"schema":      schema{"type": "string", "enum": []string{"pm-management-agreement-v1"}},
		"parties":     obj(schema{"source": str, "source_party_id": id, "manager": obj(schema{"owner_type": str, "owner_id": id, "profile_id": id})}),
		"service":     obj(schema{"package_id": id, "package_version_id": id, "name": str, "description": str, "service_code": str, "property_category": str, "inclusions": stringsList, "exclusions": stringsList, "terms": str}),
		"scope":       obj(schema{"items": quote["scope"], "digest": str, "unit_count": n, "property_count": n}),
		"price":       obj(schema{"quote_id": id, "price_book_version_id": id, "currency": str, "interval": str, "lines": quote["lines"], "formula": str, "estimated": schema{"type": "boolean"}, "gross_minor": minor, "tax_minor": minor, "total_minor": minor, "addons": stringsList}),
		"term":        obj(schema{"starts_on": date, "ends_on": date, "months": n, "renewal": str}),
		"permissions": obj(schema{"requested_capabilities": stringsList, "granted_by": str}),
		"obligations": obj(schema{"manager": str, "owner": str}),
		"reporting":   str, "termination": obj(schema{"notice_days": n, "handover": str}),
		"cancellation": str, "fees": str, "signature": str,
	}
	result := obj(fields)
	fields["amendment"] = obj(schema{"number": n, "base_version_id": id, "base_digest": str, "effective_on": date, "changes": stringsList, "added_property_ids": nullable(array(id)), "removed_property_ids": nullable(array(id)), "proration": model(appointments.Proration{}), "reason": str})
	return result
}
func outputType(t reflect.Type) schema {
	if t.Kind() == reflect.Pointer {
		return nullable(outputType(t.Elem()))
	}
	s := api.Schema(t)
	switch s["type"] {
	case "array":
		s["items"] = outputType(t.Elem())
		if t.Kind() == reflect.Slice {
			return nullable(s)
		}
	case "object":
		if t.Kind() == reflect.Map {
			s["additionalProperties"] = outputType(t.Elem())
			return nullable(s)
		}
		props := schema{}
		keys := []string{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, flags, _ := strings.Cut(f.Tag.Get("json"), ",")
			if !f.IsExported() || name == "-" {
				continue
			}
			if name == "" && f.Anonymous {
				child := outputType(f.Type)
				if fields, ok := child["properties"].(schema); ok {
					for k, v := range fields {
						props[k] = v
					}
					if req, ok := child["required"].([]string); ok {
						keys = append(keys, req...)
					}
					continue
				}
			}
			if name == "" {
				name = f.Name
			}
			props[name] = outputType(f.Type)
			if t == reflect.TypeOf(fieldwork.Task{}) && name == "inspection" {
				props[name] = obj(schema{"id": api.UUID, "checklist_version_id": api.UUID, "inspector_id": api.UUID, "started_at": timestamp, "finished_at": nullable(timestamp), "location_consented": schema{"type": "boolean"}, "overall_severity": nullable(api.Str), "items": array(model(fieldwork.ChecklistItem{})), "responses": array(obj(schema{"item_key": api.Str, "result": api.Str, "severity": api.Str, "value": nullable(api.Str), "note": nullable(api.Str), "evidence_media": array(api.UUID), "recorded_at": timestamp}))})
			}
			if t == reflect.TypeOf(workspace.Handover{}) {
				switch name {
				case "items":
					props[name] = array(obj(schema{"kind": schema{"type": "string", "enum": []string{"KEYS", "DOCUMENTS", "OPEN_TASKS", "BALANCES"}}, "state": schema{"type": "string", "enum": []string{"PENDING", "DONE", "NOT_APPLICABLE"}}, "description": api.Str}))
				case "events":
					props[name] = array(obj(schema{"kind": api.Str, "item": nullable(api.Str), "note": nullable(api.Str), "evidence_media": array(api.UUID), "actor_id": api.UUID, "created_at": timestamp}))
				}
			}
			if t == reflect.TypeOf(appointments.Agreement{}) || t == reflect.TypeOf(appointments.Amendment{}) {
				switch name {
				case "terms":
					props[name] = agreementTerms()
				case "proration":
					props[name] = model(appointments.Proration{})
				}
			}
			if !strings.Contains(flags, "omitempty") && !strings.Contains(flags, "omitzero") {
				keys = append(keys, name)
			}
		}
		s["properties"] = props
		if len(keys) > 0 {
			s["required"] = keys
		}
	case "integer":
		if t.Kind() == reflect.Int64 {
			s["format"] = "int64"
		}
	}
	return s
}

func describe(rt api.Route, op, upstream schema) {
	responses := op["responses"].(schema)
	code := fmt.Sprint(rt.Status)
	if rt.Status == 204 {
		responses[code] = schema{"description": "No content"}
		return
	}
	if strings.HasPrefix(rt.Path, "/professional-services/") {
		professional(rt, op, upstream)
		return
	}
	data := success(rt)
	if data == nil {
		return
	}
	responses[code].(schema)["content"] = schema{"application/json": schema{"schema": obj(schema{"data": data})}}
	if rt.Method == "POST" && rt.Path == "/delegated-commands" {
		responses["200"] = responses[code]
	}
}

func success(rt api.Route) schema {
	path := rt.Path
	read := rt.Method == "GET"
	list := func(v any) schema { return obj(schema{"items": array(model(v))}) }
	record := func(root string, v any) schema {
		if read && path == root {
			return list(v)
		}
		return model(v)
	}
	id, str, n := api.UUID, api.Str, api.Int
	if read && path == "/agreements" {
		return obj(schema{"items": array(model(appointments.Agreement{})), "next_cursor": nullable(str)})
	}
	if read && path == "/appointment-requests" {
		return obj(schema{"items": array(model(appointments.Appointment{})), "next_cursor": nullable(str)})
	}
	if read && path == "/communication-contexts" {
		return obj(schema{"items": array(model(communication.Context{})), "next_cursor": nullable(str)})
	}
	period := obj(schema{"from": timestamp, "to": timestamp})
	subject := obj(schema{"type": str, "id": id})
	for _, o := range domainkit.LinkRoutes {
		if o.Method == rt.Method && o.Path == path {
			if o.List {
				return array(model(o.Out))
			}
			return model(o.Out)
		}
	}
	switch path {
	case "/auth/register", "/auth/otp/request", "/auth/step-up/challenge", "/auth/email-change/request", "/auth/phone-change/request":
		return model(identity.ChallengeView{})
	case "/auth/otp/verify", "/auth/refresh":
		return model(identity.Tokens{})
	case "/auth/step-up/verify":
		return obj(schema{"session_id": id, "step_up_expires_at": timestamp})
	case "/auth/email-change/confirm":
		return obj(schema{"account_id": id, "email": str})
	case "/auth/phone-change/confirm":
		return obj(schema{"account_id": id, "phone": str})
	case "/auth/logout", "/sessions/{id}":
		return obj(schema{"session_id": id, "revoked": boolean})
	case "/auth/logout-all":
		return obj(schema{"revoked": api.Enum("ALL")})
	case "/sessions":
		return obj(schema{"items": array(model(identity.SessionView{})), "next_cursor": nullable(str)})
	case "/devices":
		return obj(schema{"items": array(model(identity.DeviceView{})), "next_cursor": nullable(str)})
	case "/devices/{id}":
		return obj(schema{"device_id": id, "revoked": boolean})
	case "/me":
		return model(identity.Me{})
	case "/security-events":
		s := list(identity.SecurityEvent{})
		s["properties"].(schema)["next_before"] = timestamp
		s["properties"].(schema)["next_cursor"] = nullable(str)
		return s
	case "/memberships":
		s := list(firms.MemberView{})
		fields := s["properties"].(schema)["items"].(schema)["items"].(schema)["properties"].(schema)
		fields["firm_id"] = id
		fields["scope_revision"] = str
		return s
	case "/firms", "/firms/{firm_id}":
		return record("/firms", firms.Firm{})
	case "/firms/{firm_id}/roles":
		return record(path, firms.Role{})
	case "/firms/{firm_id}/branches":
		return record(path, firms.Branch{})
	case "/firms/{firm_id}/teams":
		return record(path, firms.Team{})
	case "/firms/{firm_id}/members", "/firms/{firm_id}/members/{member_id}":
		return record("/firms/{firm_id}/members", firms.MemberView{})
	case "/firms/{firm_id}/members/{member_id}/revoke":
		return obj(schema{"member": model(firms.MemberView{}), "continuity": model(firms.Continuity{})})
	case "/firms/{firm_id}/scope-grants", "/scope-grants/{grant_id}/revoke":
		return record(path, firms.Grant{})
	case "/firms/{firm_id}/staff-invitations", "/firms/{firm_id}/staff-invitations/{invitation_id}/revoke":
		return record(path, firms.Invitation{})
	case "/staff-invitations/{invitation_id}/accept":
		return obj(schema{"membership_id": id, "firm_id": id, "role_id": id})
	case "/capacity-rules", "/capacity-rules/{rule_id}":
		return record(path, firms.CapacityRule{})
	case "/shifts":
		return record(path, firms.Shift{})
	case "/directory":
		s := list(catalogue.Entry{})
		s["properties"].(schema)["next_cursor"] = str
		return s
	case "/directory/{profile_id}":
		return model(catalogue.Entry{})
	case "/directory/{profile_id}/packages":
		return list(catalogue.PublicPackage{})
	case "/profile", "/profile/publish", "/profile/pause":
		return model(catalogue.Profile{})
	case "/service-areas", "/service-areas/{area_id}":
		return record(path, catalogue.Area{})
	case "/price-books/{price_book_id}/versions", "/price-books/{price_book_id}/publish":
		return model(catalogue.PriceVersion{})
	case "/price-books/{price_book_id}/preview":
		return obj(schema{"valid": boolean, "problems": nullable(array(model(pricing.Problem{}))), "points": nullable(array(model(pricing.Point{}))), "non_monotonic_at": nullable(array(n)), "from_price_minor": n})
	case "/price-quotes/{quote_id}":
		return model(appointments.Quote{})
	case "/agreements/{agreement_id}/amendments":
		return list(appointments.Amendment{})
	case "/agreements/{agreement_id}/amendment-request", "/agreements/{agreement_id}/amendments/{amendment_id}", "/agreements/{agreement_id}/amendments/{amendment_id}/accept", "/agreements/{agreement_id}/amendments/{amendment_id}/reject":
		return model(appointments.Amendment{})
	case "/agreements", "/agreements/{agreement_id}", "/agreements/{agreement_id}/accept", "/agreements/{agreement_id}/terminate":
		return record("/agreements", appointments.Agreement{})
	case "/delegated-actions":
		s := list(commands.Action{})
		s["properties"].(schema)["record_views"] = array(api.Enum("listings", "viewings", "applications", "tenancies", "rent-obligations", "deposit-obligations", "maintenance", "supply-handovers", "land", "commercial", "sales", "professional-appointments", "reservations", "guest-requests", "housekeeping-tasks", "night-audits"))
		return s
	case "/delegated-commands", "/delegated-commands/{command_id}":
		if read && path == "/delegated-commands" {
			return obj(schema{"items": array(model(commands.Command{})), "has_more": boolean})
		}
		return model(commands.Command{})
	case "/mandates":
		return obj(schema{"items": array(model(delegation.Mandate{})), "next_cursor": nullable(str)})
	case "/mandates/{id}":
		return obj(schema{"mandate": model(delegation.Mandate{}), "actions": array(model(delegation.Action{}))})
	case "/owner-mandates":
		return obj(schema{"items": array(model(delegation.OwnerMandate{})), "next_cursor": nullable(str)})
	case "/owner-mandates/{id}":
		return obj(schema{"mandate": model(delegation.OwnerMandate{}), "activities": array(model(delegation.OwnerActivity{}))})
	case "/field-tasks":
		if read {
			return obj(schema{"items": array(model(fieldwork.Task{})), "has_more": boolean})
		}
		return model(fieldwork.Task{})
	case "/portfolio":
		return obj(schema{"items": array(model(fieldwork.PortfolioItem{})), "fresh_for_seconds": n, "total": n, "has_more": boolean})
	case "/portfolio/{mandate_source}/{mandate_id}/refresh":
		return obj(schema{"mandate_source": api.Enum("OWNER", "BUSINESS"), "mandate_id": id, "verified": boolean, "capability_allowed": boolean, "source_state": str, "verified_at": timestamp})
	case "/offline-sync":
		return obj(schema{"receipts": array(model(fieldwork.Receipt{}))})
	case "/reconciliation-tasks/{reconciliation_id}/resolve":
		return obj(schema{"id": id, "state": str})
	case "/performance":
		return obj(schema{"subject": subject, "period": period, "computed_at": timestamp, "freshness": str, "metrics": array(model(reports.Metric{}))})
	case "/dashboard-preferences":
		return model(workspace.DashboardPreferences{})
	case "/guide-progress":
		return model(workspace.GuideProgress{})
	case "/dashboard":
		counts := schema{"type": "object", "additionalProperties": n}
		return obj(schema{"activity": array(obj(schema{"day": schema{"type": "string", "format": "date"}, "created": n, "completed": n})), "window": period, "generated_at": timestamp, "mandates": obj(schema{"total": n, "fresh": n, "stale": n, "not_live": n}), "tasks": obj(schema{"by_state": counts, "overdue": n}), "approvals": obj(schema{"pending": n}), "commands": obj(schema{"unknown_outcome": n}), "reconciliation": obj(schema{"open": n}), "workload": counts, "workload_labels": schema{"type": "object", "additionalProperties": api.Str}, "unassigned_open": n,
			"calendar_days": schema{"type": "object", "additionalProperties": schema{"type": "integer", "minimum": 1}}, "calendar_next": nullable(str), "calendar_zone": str,
			"calendar":        array(obj(schema{"task_id": id, "title": str, "kind": str, "state": str, "assignee_id": nullable(id), "scheduled_start": timestamp, "duration_minutes": nullable(n), "timezone": str, "due_at": nullable(timestamp)})),
			"quick_actions":   array(obj(schema{"mandate_source": api.Enum("OWNER", "BUSINESS"), "mandate_id": id, "freshness": api.Enum("FRESH", "STALE", "NOT_LIVE"), "actions": array(model(fieldwork.QuickAction{}))})),
			"freshness_rules": obj(schema{"fresh_for_seconds": n, "stale_blocks_mutations": boolean})})
	case "/earnings":
		return obj(schema{"holder": subject, "fees": array(obj(schema{"currency": str, "state": str, "count": n, "gross_minor": n, "net_minor": n, "commission_minor": n})), "balances": schema{"type": "object"}, "balances_status": str})
	case "/fees", "/fees/additional-services", "/fees/{obligation_id}/readback", "/fees/{obligation_id}":
		obligation := model(fees.Obligation{})
		minor := schema{"type": "integer", "format": "int64"}
		obligation["properties"].(schema)["collection"] = schema{"type": "object", "properties": schema{
			"intent_id": id, "quote_id": id, "allocation_id": id, "line_id": id, "net_minor": minor, "commission_minor": minor, "line_state": str, "released_minor": minor, "reserved_minor": minor, "paid_minor": minor, "refunded_minor": minor, "read_at": timestamp}}
		if path == "/fees" {
			return obj(schema{"items": array(obligation), "has_more": boolean})
		}
		if path == "/fees/{obligation_id}" {
			return obj(schema{"obligation": obligation, "history": array(obj(schema{"from_state": nullable(str), "to_state": str, "reason_code": nullable(str), "actor": str, "created_at": timestamp}))})
		}
		return obligation
	case "/payout-beneficiary":
		return record(path, fees.Beneficiary{})
	case "/payouts":
		payout := model(fees.PayoutView{})
		payout["properties"].(schema)["state"] = api.Enum("PENDING_APPROVAL", "APPROVED", "INITIATED", "PENDING_READBACK", "PAID", "FAILED", "REJECTED", "REVERSED")
		if read {
			return obj(schema{"items": array(payout), "has_more": boolean})
		}
		return payout
	case "/sales":
		sale := obj(schema{"record": api.Enum("SALE", "OFFER"), "id": id, "version": n, "status": str, "currency": str, "created_at": timestamp})
		extra := schema{"sale_id": id, "offer_version": n, "amount_minor": n, "financing": str, "condition_count": n, "expires_at": timestamp, "unit_id": nullable(id), "listing_id": nullable(id), "sale_kind": str, "asking_price_minor": nullable(n), "target_closing_date": nullable(schema{"type": "string", "format": "date"}), "completed_at": nullable(timestamp)}
		for name, value := range extra {
			sale["properties"].(schema)[name] = value
		}
		return obj(schema{"page": recordPage(), "items": array(sale), "mandate_id": id, "property_id": id, "mandate_source": api.Enum("OWNER"), "source": str})
	case "/property-controls":
		item := model(commands.Choice{})
		fields := item["properties"].(schema)
		fields["kind"] = api.Enum("DEVICE", "viewing_request", "tenancy", "shortlet_booking", "maintenance_job", "GRANT", "POLICY")
		fields["starts_on"] = nullable(schema{"type": "string", "format": "date"})
		fields["ends_on"] = nullable(schema{"type": "string", "format": "date"})
		return obj(schema{"items": array(item), "mandate_id": id, "property_id": id, "mandate_source": api.Enum("OWNER"), "control": api.Enum("REQUEST", "REVOKE", "POLICY")})
	case "/maintenance-quotes":
		return obj(schema{"mandate_id": id, "request_id": id, "quotes": array(model(providers.QuoteRow{})), "read_at": timestamp, "source": str})
	case "/complaints", "/complaints/{complaint_id}/appeal":
		return record(path, trust.Complaint{})
	case "/ratings/{rating_id}/report":
		return obj(schema{"rating_id": id, "moderation": api.Enum("REQUESTED")})
	case "/verification-cases/{id}/evidence":
		return obj(schema{"verification_ref_id": id, "media_id": id, "evidence_type": str})
	case "/reports/{report_id}/document":
		return obj(schema{"report_id": id, "state": str, "media_id": id, "download": obj(schema{"media_id": id, "url": str, "method": api.Enum("GET"), "expires_at": timestamp})})
	case "/auth/identity-recovery":
		return model(domainkit.Challenge{})
	case "/auth/identity-recovery/verify":
		return model(domainkit.RecoveryOpened{})
	case "/auth/identity-recovery/evidence":
		upload := obj(schema{"url": str, "method": api.Enum("PUT"), "expires_at": timestamp})
		upload["properties"].(schema)["headers"] = schema{"type": "object", "additionalProperties": str}
		return obj(schema{"media_id": id, "upload": upload})
	case "/auth/identity-recovery/status", "/auth/identity-recovery/submit":
		return model(domainkit.RecoveryStatus{})
	case "/account/closure":
		return obj(schema{"id": id, "state": str, "blockers": nullable(array(str)), "retention": str})
	case "/agreements/{agreement_id}/versions":
		return obj(schema{"items": array(obj(schema{"id": id, "number": n, "quote_id": id, "digest": str, "terms": agreementTerms(), "created_at": timestamp, "status": api.Enum("CURRENT", "SUPERSEDED", "DRAFT", "QUOTED", "ACCEPTED_BY_PARTIES", "PENDING_SOURCE", "REJECTED", "EXPIRED", "CANCELLED")}))})
	case "/consents":
		return obj(schema{"items": array(obj(schema{"purpose": str, "granted": boolean, "source": nullable(str), "recorded_at": nullable(timestamp)}))})
	case "/directory/{profile_id}/availability":
		return obj(schema{"items": array(obj(schema{"service_code": str, "property_category": str, "region_code": str, "units_available": n}))})
	case "/fee-statements":
		return obj(schema{"subject": subject, "period": period, "lines": array(obj(schema{"currency": str, "charge_type": str, "state": str, "count": n, "amount_minor": n}))})
	case "/insurance-incidents", "/insurance-incidents/{incident_id}/evidence":
		incident := obj(schema{"id": id, "mandate_source": api.Enum("OWNER", "BUSINESS"), "mandate_id": id, "property_id": id, "incident_type": str, "occurred_at": timestamp, "description": str, "policy_ref": nullable(str), "claim_ref": nullable(str), "evidence_media": nullable(array(id)), "state": str, "version": n, "settlement": str})
		if read {
			return obj(schema{"items": array(incident)})
		}
		return incident
	case "/mandates/{id}/accept", "/mandates/{id}/decline":
		return model(delegation.Mandate{})
	case "/owner-mandates/{id}/accept", "/owner-mandates/{id}/decline":
		return model(delegation.OwnerMandate{})
	case "/owner-mandates/{id}/activities":
		return model(delegation.OwnerActivity{})
	case "/mandates/{id}/authorization":
		return obj(schema{"allowed": boolean, "mandate_id": id, "capability": str, "business_state": nullable(str), "expires_at": nullable(timestamp), "local_state": str})
	case "/owner-mandates/{id}/authorization":
		return obj(schema{"allowed": boolean, "assignment_id": id, "reason": str, "state": str, "permission_version": n, "expires_at": timestamp})
	case "/mandates/{id}/maintenance-requests":
		return obj(schema{"action_id": id, "mandate_id": id, "business_record": model(domainkit.BusinessOps{})})
	case "/mandates/{id}/purchase-requests", "/mandates/{id}/rental-requests", "/mandates/{id}/returns", "/mandates/{id}/service-bookings":
		return model(commands.Command{})
	case "/mandates/{id}/supply-commands/{command_id}/feedback":
		return model(domainkit.SupplyFeedbackReceipt{})
	case "/mandates/{id}/supply-commands/{command_id}", "/orders", "/rentals", "/warranties":
		receipt := schema{"type": "object", "required": []string{"source_command"}, "properties": schema{"source_command": model(commands.Command{}), "dispatch_state": str, "provider": model(domainkit.ManagedResult{}), "observed_at": timestamp, "last_code": str}}
		if path == "/mandates/{id}/supply-commands/{command_id}" {
			receipt["properties"].(schema)["source_version"] = n
			receipt["properties"].(schema)["remedy"] = api.Enum("RELEASE", "CLAIM")
			return receipt
		}
		return obj(schema{"items": array(receipt)})
	case "/notification-status":
		return obj(schema{"items": array(obj(schema{"id": id, "template_key": str, "state": deliveryStates(), "reason_code": nullable(str), "notification_id": nullable(id), "attempts": n, "created_at": timestamp, "updated_at": timestamp, "next_attempt_at": nullable(timestamp)})), "next_cursor": nullable(str)})
	case "/preferences":
		s := obj(schema{"locale": str, "timezone": str, "channels": array(str), "version": n})
		s["properties"].(schema)["accessibility"] = schema{"type": "object"}
		s["properties"].(schema)["quiet_hours"] = nullable(obj(schema{"start": str, "end": str}))
		return s
	case "/price-quotes/{quote_id}/breakdown":
		return obj(schema{"quote_id": id, "currency": str, "interval": str, "lines": nullable(array(model(pricing.Line{}))), "formula": str, "estimated": boolean, "gross_minor": n, "tax_minor": n, "total_minor": n, "unit_count": n, "property_count": n})
	case "/privacy-requests":
		s := obj(schema{"id": id, "kind": str, "state": str, "reason_code": nullable(str), "document_state": nullable(str)})
		if read {
			return obj(schema{"items": array(s)})
		}
		return s
	case "/privacy-requests/{request_id}/document":
		return obj(schema{"request_id": id, "state": str, "media_id": id, "download": obj(schema{"media_id": id, "url": str, "method": api.Enum("GET"), "expires_at": timestamp})})
	case "/provider-matches":
		result := obj(schema{"mandate_id": id, "method": api.Enum("DETERMINISTIC", "MODEL"), "rules_version": str, "suggestions": array(model(providers.Suggestion{})), "candidates": n, "auto_commit": schema{"type": "boolean", "const": false}, "generated_at": timestamp, "note": str})
		result["properties"].(schema)["fallback_reason"] = api.Enum("MODEL_UNAVAILABLE")
		return result
	case "/ratings":
		return obj(schema{"items": array(obj(schema{"id": id, "mandate_source": api.Enum("OWNER", "BUSINESS"), "score": schema{"type": "integer", "minimum": 1, "maximum": 5}, "comment": nullable(str), "state": api.Enum("PUBLISHED", "HIDDEN"), "moderation_requested": boolean, "created_at": timestamp})), "next_cursor": nullable(str), "published_count": n, "average": nullable(schema{"type": "number"}), "source": str})
	case "/reconciliation-tasks":
		return obj(schema{"items": array(obj(schema{"id": id, "task_id": nullable(id), "reason_code": str, "operation": api.Enum("TASK_START", "TASK_SUBMIT", "INSPECTION_RESPONSE", "TASK_EVIDENCE"), "recorded_at": timestamp, "payload": schema{"type": "object"}, "state": api.Enum("OPEN", "DISCARDED", "RESOLVED"), "resolution": nullable(str), "created_at": timestamp, "resolved_at": nullable(timestamp)})), "next_cursor": nullable(str)})
	case "/vendors", "/supply-offers":
		item := obj(schema{"product_id": id, "version": n, "vendor_ref": str, "title": str, "region": str})
		kind := api.Enum("VENDORS")
		if path == "/supply-offers" {
			kind = api.Enum("GOODS", "SERVICE", "RENTAL", "VENDORS")
			// Kind selects one record shape. Preserve shared service fields
			// alongside rental terms and the available goods variants.
			fields := model(domainkit.PublicService{})["properties"].(schema)
			for k, v := range item["properties"].(schema) {
				fields[k] = v
			}
			for k, v := range (schema{
				"id": id, "description": str, "brand": nullable(str), "category_type_id": id, "listing_modes": array(str), "unit": nullable(str), "condition": nullable(str), "pack_quantity": nullable(str),
				"delivery_terms": nullable(str), "return_terms": nullable(str), "return_window_days": nullable(n), "allow_warranty_transfer": nullable(boolean), "allow_warranty_handover": nullable(boolean),
				"variants": array(obj(schema{"id": id, "label": str, "price_minor": n, "in_stock": boolean})),
				"terms":    model(domainkit.EquipmentRates{}), "inspected_until": timestamp,
			}) {
				fields[k] = v
			}
			item = schema{"type": "object", "properties": fields, "required": []string{"version"}}
		}
		result := obj(schema{"mandate_id": id, "source": api.Enum("artisan-service"), "source_version": n, "kind": kind, "items": array(item)})
		result["properties"].(schema)["next_cursor"] = id
		return result
	case "/professionals":
		item := obj(schema{"account_id": id, "profession": providerProfession(), "display_name": str,
			"regions": array(str), "languages": nullable(array(str)), "fee_from_minor": nullable(schema{"type": "integer", "format": "int64", "minimum": 1}),
			"fee_currency": nullable(schema{"type": "string", "pattern": "^[A-Z]{3}$"}), "verified": boolean, "completed_appointments": schema{"type": "integer", "minimum": 0}})
		return obj(schema{"mandate_id": id, "source": api.Enum("professional-services-service"), "items": array(item)})
	case "/artisans":
		item := model(providers.ArtisanEntry{})
		fields := item["properties"].(schema)
		fields["availability"] = api.Enum("AVAILABLE", "LIMITED")
		fields["verified"] = schema{"type": "boolean", "const": true}
		for _, k := range []string{"trades", "regions", "skills"} {
			fields[k] = array(str)
		}
		return obj(schema{"mandate_id": id, "source": api.Enum("artisan-service"), "items": array(item)})
	case "/applications", "/viewings", "/tenancies", "/maintenance":
		return rentalRecords(path)
	case "/reservations", "/guest-requests", "/night-audits":
		return stayRecords(path)
	case "/professional-appointments":
		item := obj(schema{
			"id": id, "purpose": api.Enum("VALUATION", "SURVEY", "LEGAL_DUE_DILIGENCE", "TITLE_SEARCH", "INSPECTION", "TAX_ADVICE", "CONVEYANCING", "OTHER"),
			"scope": str, "professional_label": str, "version": n, "created_at": timestamp,
			"status":             api.Enum("REQUESTED", "QUOTING", "APPOINTED", "IN_PROGRESS", "REPORT_SUBMITTED", "ACCEPTED", "DISPUTED", "CANCELLED"),
			"quote_amount_minor": nullable(schema{"type": "integer", "format": "int64", "minimum": 1}), "quote_valid_until": nullable(timestamp),
			"currency": schema{"type": "string", "pattern": "^[A-Z]{3}$"}, "due_by": nullable(schema{"type": "string", "format": "date"}), "report_submitted_at": nullable(timestamp),
			"room_open": boolean, "access_granted": boolean, "grant_expires_at": nullable(timestamp), "shared_categories": nullable(array(api.Enum("TITLE", "SURVEY", "PLANNING", "VALUATION", "INSPECTION", "TAX", "LEGAL", "FINANCIAL", "OTHER"))),
		})
		return obj(schema{"mandate_id": id, "mandate_source": api.Enum("OWNER"), "property_id": id, "source": api.Enum("individual-owner-service"), "items": array(item), "page": recordPage()})
	case "/commercial", "/land":
		return estateTerms(path)
	case "/deposit-obligations", "/housekeeping-tasks", "/listings", "/rent-obligations", "/supply-handovers":
		return delegatedReadback(path)
	}
	if path == "/reports" || strings.HasPrefix(path, "/reports/") {
		report := model(reports.Report{})
		counts := schema{"type": "object", "additionalProperties": n}
		body := obj(schema{
			"schema": api.Enum("pm-report-v1"), "kind": str,
			"mandate":             obj(schema{"source": api.Enum("BUSINESS", "OWNER"), "id": id, "property_id": id, "source_assignment_id": id, "capabilities": nullable(array(str))}),
			"window":              obj(schema{"start": timestamp, "end": timestamp}),
			"tasks_by_kind_state": counts, "source_commands": counts,
			"approvals":      array(obj(schema{"id": id, "action": str, "state": str, "summary": str, "amount_minor": nullable(n), "currency": nullable(str)})),
			"inspections":    array(obj(schema{"task_id": id, "title": str, "finished_at": timestamp, "overall_severity": nullable(str), "failed_items": array(obj(schema{"item": str, "severity": nullable(str), "note": nullable(str)}))})),
			"not_held_by_pm": array(str), "not_held_by_pm_note": str,
		})
		props := body["properties"].(schema)
		props["open_tasks"] = array(obj(schema{"task_id": id, "kind": str, "state": str, "title": str}))
		props["keys"] = array(obj(schema{"task_id": id, "title": str, "state": str, "completed_at": nullable(timestamp)}))
		props["source_kpis"] = schema{"type": "object", "properties": schema{"source": str, "status": str, "reason": str, "read_at": nullable(timestamp), "metrics": schema{"type": "object", "additionalProperties": schema{"type": "object", "properties": schema{"status": str, "value": schema{}, "currency": str, "reason": str}}}}}
		report["properties"].(schema)["content"] = body
		if read && path == "/reports" {
			return obj(schema{"items": array(report), "has_more": boolean})
		}
		return report
	}
	for root, v := range map[string]any{"/appointment-requests": appointments.Appointment{}, "/verification-cases": verification.Ref{}, "/field-tasks": fieldwork.Task{}, "/inspection-templates": fieldwork.Template{}, "/keys": workspace.Key{}, "/handover-cases": workspace.Handover{}, "/approval-requests": commands.Approval{}, "/communication-contexts": communication.Context{}, "/price-books": catalogue.PriceBook{}, "/packages": catalogue.Package{}} {
		if path == root || strings.HasPrefix(path, root+"/") {
			return record(root, v)
		}
	}
	return nil
}

// The Owner and organisation adapters expose different lifecycle fields on
// the same record routes. Only make common identity/version fields mandatory.
// Nested objects are typed according to the source view used on that route.
// The public response combines Owner and Business records. The row branches
// are mutually exclusive: Owner publishes status, Business publishes state.
func delegatedReadback(path string) schema {
	id, n, str := api.UUID, api.Int, api.Str
	ts, flag := timestamp, boolean
	day := schema{"type": "string", "format": "date"}
	cash := schema{"type": "integer", "format": "int64"}
	currency := schema{"type": "string", "pattern": "^[A-Z]{3}$"}
	optional := func(s schema) schema { return schema{"type": "object", "properties": s} }
	item := obj(schema{"id": id, "created_at": ts})
	fields := item["properties"].(schema)
	add := func(values schema) {
		for k, v := range values {
			fields[k] = v
		}
	}
	business := []string{"property_id", "subject_id", "title", "kind", "state", "starts_at", "ends_at", "closed_at", "updated_at", "version"}
	owner := []string{"kind", "tenancy_id", "amount_minor", "settled_minor", "refunded_minor", "currency", "due_date", "status", "payment_readback", "platform_collected"}
	source := api.Enum("OWNER", "BUSINESS")
	switch path {
	case "/supply-handovers":
		item = model(domainkit.SupplyHandoverStatus{})
	case "/listings":
		add(schema{"property_id": id, "version": n, "updated_at": ts, "state": api.Enum("DRAFT", "REVIEW", "APPROVED", "PUBLISHED", "PAUSED", "WITHDRAWN", "ARCHIVED"), "organisation_id": id, "product_id": id, "template_id": nullable(id), "platform_hold": flag})
		business = []string{"property_id", "version", "updated_at", "organisation_id", "product_id", "template_id", "state", "platform_hold"}
		owner = []string{"property_id", "version", "updated_at", "title", "transaction_type", "details", "media", "pricing", "availability", "status", "current_version_no", "allowed_next_statuses"}
		details := optional(schema{"furnishing": api.Enum("UNFURNISHED", "SEMI_FURNISHED", "FURNISHED"), "min_term_months": n, "max_occupants": n, "pets_allowed": flag, "smoking_allowed": flag, "parking_spaces": n, "title_document_type": str, "max_guests": n, "min_nights": n, "check_in_time": str, "check_out_time": str, "house_rules": str, "instant_book": flag, "permitted_use": str, "fit_out": api.Enum("SHELL", "SEMI_FINISHED", "FINISHED"), "fenced": flag, "highlights": array(str)})
		media := obj(schema{"media_id": id, "position": n, "is_cover": flag, "media_status": str, "kind": str, "alternative_text": str})
		fee := obj(schema{"code": str, "category": str, "label": str, "calculation": api.Enum("FIXED", "PERCENT_OF_BASE"), "amount_minor": nullable(cash), "rate_bps": nullable(n), "frequency": api.Enum("ONE_TIME", "PER_CYCLE", "PER_NIGHT", "PER_STAY"), "mandatory": flag, "refundable": flag, "payable_to": str})
		rule := obj(schema{"rule_type": str, "params": optional(schema{"after_months": n, "rate_bps": n, "min_term_months": n, "min_nights": n, "from": str, "to": str, "days": array(str)})})
		pricing := obj(schema{"pricing_version_id": id, "version_no": n, "currency": currency, "base_amount_minor": cash, "base_period": str, "payment_cycle": str, "deposit_amount_minor": cash, "negotiable": flag, "fees": nullable(array(fee)), "rules": nullable(array(rule)), "active": flag, "accepted": flag, "policy_version": str, "created_at": ts})
		availability := obj(schema{"status": str, "available_from": nullable(day), "available_until": nullable(day), "note": nullable(str), "last_confirmed_at": nullable(ts), "next_confirmation_due": nullable(ts), "allowed_next_statuses": nullable(array(str)), "version": n})
		add(schema{"unit_id": nullable(id), "title": str, "description": nullable(str), "transaction_type": str, "status": str, "details": details, "media": nullable(array(media)), "pricing": nullable(pricing), "availability": nullable(availability), "current_version_no": n, "published_version_no": nullable(n), "published_at": nullable(ts), "pause_source": nullable(str), "pause_reason": nullable(str), "quality_score": nullable(n), "allowed_next_statuses": nullable(array(str)), "copy_of_listing_id": nullable(id)})
	default:
		add(schema{"property_id": id, "subject_id": id, "kind": str, "state": str, "title": str, "starts_at": nullable(ts), "ends_at": nullable(ts), "closed_at": nullable(ts), "updated_at": ts, "version": n})
		if path == "/housekeeping-tasks" {
			source = api.Enum("BUSINESS")
			fields["kind"] = api.Enum("TURNOVER", "STAYOVER", "DEEP_CLEAN", "INSPECTION_ONLY", "REWORK")
			fields["state"] = api.Enum("PLANNED", "ASSIGNED", "REWORK", "IN_PROGRESS", "INSPECTION", "DONE", "CANCELLED")
			item["required"] = append([]string{"id", "created_at"}, business...)
			break
		}
		business = append(business, "amount_minor", "currency")
		add(schema{"tenancy_id": id, "currency": currency, "amount_minor": cash, "settled_minor": cash, "refunded_minor": cash, "due_date": nullable(day), "payment_readback": nullable(str), "platform_collected": flag})
		if path == "/rent-obligations" {
			fields["kind"] = api.Enum("RENT", "LATE_FEE", "SERVICE_CHARGE", "UTILITY_RECHARGE", "FIT_OUT_CONTRIBUTION")
			fields["state"] = api.Enum("SCHEDULED", "DUE", "OVERDUE", "LINKED", "SETTLED", "WAIVED", "CANCELLED")
			fields["status"] = api.Enum("SCHEDULED", "DUE", "PARTIAL", "PAID", "OVERDUE", "DISPUTED", "WAIVED", "REFUND_PENDING", "REFUNDED")
		} else {
			fields["kind"] = api.Enum("DEPOSIT", "SECURITY_DEPOSIT", "HOLDING_DEPOSIT", "COMMERCIAL_DEPOSIT")
			fields["state"] = api.Enum("REQUESTED", "COLLECTION_PENDING", "HELD", "DISPUTED", "RELEASE_REQUESTED", "RELEASED", "CANCELLED")
			fields["status"] = api.Enum("REQUIRED", "FUNDED", "HELD", "RELEASE_PENDING", "DEDUCTION_PROPOSED", "PARTIAL_RELEASED", "RELEASED", "DISPUTED")
			fields["released_minor"] = cash
		}
	}
	if path != "/housekeeping-tasks" && path != "/supply-handovers" {
		item["oneOf"] = []schema{{"required": owner}, {"required": business}}
	}
	reply := obj(schema{"mandate_id": id, "mandate_source": source, "property_id": id, "source": api.Enum("individual-owner-service", "business-operations-service"), "items": array(item)})
	props := reply["properties"].(schema)
	props["read_at"] = ts
	props["page"] = recordPage()
	return reply
}

func rentalRecords(path string) schema {
	id, n, str := api.UUID, api.Int, api.Str
	flag := schema{"type": "boolean"}
	day := schema{"type": "string", "format": "date"}
	ts := schema{"type": "string", "format": "date-time"}
	minor := schema{"type": "integer", "format": "int64"}
	strings := nullable(array(str))
	item := obj(schema{"id": id, "version": n, "property_id": id, "created_at": ts})
	f := item["properties"].(schema)
	add := func(fields schema) {
		for name, value := range fields {
			f[name] = value
		}
	}
	add(schema{"organisation_id": id, "scope_kind": str, "scope_id": id, "parent_id": nullable(id), "subject_id": nullable(id), "kind": str, "state": str, "title": str, "counterparty_reference": str, "external_reference": str, "amount_minor": nullable(minor), "currency": nullable(str), "starts_at": nullable(ts), "ends_at": nullable(ts), "attributes": schema{"type": "object"}, "evidence_refs": nullable(array(id)), "approval_id": nullable(id), "assigned_to": nullable(id), "last_action": str, "closed_at": nullable(ts), "updated_at": ts})
	switch path {
	case "/maintenance":
		event := obj(schema{"event_type": str, "source": str, "note": nullable(str), "evidence_media_ids": array(id), "amount_minor": nullable(minor), "occurred_at": ts})
		job := obj(schema{"id": id, "quote_id": id, "provider_ref": nullable(id), "status": api.Enum("ASSIGNED", "IN_PROGRESS", "COMPLETION_SUBMITTED", "REWORK_REQUESTED", "ACCEPTED", "CANCELLED"), "amount_minor": minor, "invoiced_minor": nullable(minor), "currency": str, "payment_collection": api.Enum("PLATFORM", "OFF_PLATFORM"), "paid_minor": minor, "payment_status": nullable(str), "provider_acknowledged_payment": flag, "rework_count": n, "accepted_at": nullable(ts), "events": array(event)})
		warranty := obj(schema{"starts_on": day, "ends_on": day, "status": api.Enum("ACTIVE", "CLAIMED", "EXPIRED"), "claim_request_id": nullable(id)})
		add(schema{"unit_id": nullable(id), "asset_id": nullable(id), "tenancy_id": nullable(id), "preventive_schedule_id": nullable(id), "warranty_of_request_id": nullable(id), "description": str, "category": str, "priority": str, "responsibility": str, "responsibility_note": nullable(str), "sourcing": nullable(str), "reported_by_type": str, "status": str, "evidence_media_ids": array(id), "budget_minor": nullable(minor), "cfmeet_context_id": nullable(str), "cancel_reason": nullable(str), "quotes": array(schema{"type": "object"}), "approvals": array(schema{"type": "object"}), "job": nullable(job), "warranty": nullable(warranty)})
	case "/tenancies":
		checklist := obj(schema{"phase": api.Enum("MOVE_IN", "MOVE_OUT"), "status": api.Enum("OPEN", "SUBMITTED", "ACKNOWLEDGED", "DISPUTED"), "locked_at": nullable(ts)})
		notice := obj(schema{"id": id, "template_id": nullable(id), "can_issue": flag, "notice_type": str, "summary": str, "status": api.Enum("DRAFT", "ISSUED", "DELIVERED", "ACKNOWLEDGED", "DELIVERY_FAILED", "DISPUTED"), "version": n, "issued_by": api.Enum("OWNER", "TENANT"), "delivery_channel": str, "effective_date": nullable(day)})
		template := obj(schema{"id": id, "notice_type": str, "title": str, "version": n, "min_notice_days": n})
		move := obj(schema{"id": id, "version": n, "status": api.Enum("OPEN", "INSPECTION_SCHEDULED", "INSPECTED", "SETTLEMENT_PENDING", "COMPLETED"), "move_out_date": day, "keys_returned": flag, "inspection_at": nullable(ts), "return_to_market": nullable(flag)})
		add(schema{"unit_id": nullable(id), "listing_id": nullable(id), "agreement_id": id, "customer_ref_id": nullable(id), "tenant_display_name": str, "status": str, "start_date": day, "end_date": nullable(day), "rent_minor": minor, "recurring_fees_minor": minor, "frequency": str, "due_day": n, "rent_collection": str, "deposit_handling": str, "dispute_flag": flag, "move_in_at": nullable(ts), "termination_effective_date": nullable(day), "ended_at": nullable(ts), "end_reason": nullable(str), "checklists": array(checklist), "move_out": nullable(move), "template_required": strings, "notice_options": nullable(array(template)), "recent_notices": nullable(array(notice))})
	case "/applications":
		criterion := obj(schema{"type": api.Enum("MIN_INCOME_MULTIPLE", "MAX_OCCUPANTS", "PETS_ALLOWED", "REFERENCES_REQUIRED", "GUARANTOR_REQUIRED", "INCOME_EVIDENCE_REQUIRED", "IDENTITY_VERIFICATION_REQUIRED")})
		criterion["properties"].(schema)["int_value"] = n
		criterion["properties"].(schema)["bool_value"] = flag
		policy := obj(schema{"id": id, "property_id": id, "version_no": n, "policy_version": str, "criteria": array(criterion), "created_at": ts})
		results := obj(schema{"criterion": str, "outcome": str, "source": str, "note": nullable(str), "recorded_at": ts})
		person := obj(schema{"id": id, "role": str, "customer_ref_id": nullable(id), "display_name": str, "relationship": nullable(str), "employment_status": nullable(str), "declared_monthly_income_minor": nullable(minor), "income_currency": nullable(str), "identity_verification_linked": flag})
		grant := obj(schema{"id": id, "participant_id": nullable(id), "evidence_type": str, "purpose": str, "status": str, "request_note": nullable(str), "due_at": nullable(ts), "granted_at": nullable(ts), "expires_at": nullable(ts), "access_count": n})
		decision := obj(schema{"decision": api.Enum("APPROVED", "DECLINED", "WAITLISTED", "CONDITIONAL"), "reason_codes": strings, "conditions": strings, "note": nullable(str), "screening_policy_id": nullable(id), "policy_version": str, "human_review": flag, "decided_at": ts})
		offer := obj(schema{"id": id, "application_id": id, "listing_id": id, "customer_ref_id": id, "status": str, "pricing_version_id": id, "cost": schema{"type": "object"}, "start_date": day, "term_months": n, "conditions": strings, "expires_at": ts, "sent_at": nullable(ts), "responded_at": nullable(ts), "version": n, "created_at": ts})
		add(schema{"listing_id": id, "unit_id": nullable(id), "inquiry_id": nullable(id), "customer_ref_id": id, "status": str, "desired_move_in": nullable(day), "term_months": nullable(n), "occupants": nullable(n), "has_pets": nullable(flag), "screening_policy": nullable(policy), "screening_results": array(results), "participants": array(person), "evidence": array(grant), "decisions": array(decision), "offers": array(offer), "submitted_at": nullable(ts), "expires_at": nullable(ts), "allowed_next_statuses": strings})
	case "/viewings":
		attendance := obj(schema{"party": str, "outcome": str, "rating": nullable(n), "feedback": nullable(str), "safety_flag": flag, "occurred_at": ts})
		add(schema{"listing_id": id, "slot_id": nullable(id), "inquiry_id": nullable(id), "customer_ref_id": id, "customer_display_name": str, "mode": str, "status": str, "proposed_starts_at": nullable(ts), "proposed_ends_at": nullable(ts), "host_type": str, "host_ref_id": nullable(id), "occupied": flag, "occupant_consent_recorded": flag, "access_code_issued": flag, "video_session": str, "owner_notes": nullable(str), "cancel_reason": nullable(str), "attendance": array(attendance), "allowed_next_statuses": strings})
	}
	response := obj(schema{"page": recordPage(), "mandate_id": id, "mandate_source": api.Enum("OWNER", "BUSINESS"), "property_id": id, "source": str, "items": array(item)})
	response["properties"].(schema)["read_at"] = ts
	return response
}

// The Owner source returns immutable versions, including optional fields only
// when a term was specified. Commercial lists also include letters of intent
// and the BUDGETS section contains approved service charge budgets.
func estateTerms(path string) schema {
	id, n, str := api.UUID, api.Int, api.Str
	flag := schema{"type": "boolean"}
	ts, day := schema{"type": "string", "format": "date-time"}, schema{"type": "string", "format": "date"}
	who := api.Enum("OWNER", "TENANT", "SHARED")
	obligation := obj(schema{"description": str})
	fields := obligation["properties"].(schema)
	land := path == "/land"
	var item schema
	if land {
		fields["deadline_months"] = n
		terms := obj(schema{"permitted_uses": array(str), "lease_type": api.Enum("GROUND_LEASE", "AGRICULTURAL", "DEVELOPMENT", "STORAGE", "OTHER"), "restoration_required": flag, "sublease_allowed": flag})
		for k, v := range (schema{"parcel_id": id, "max_lease_years": n, "restoration_terms": str, "access_rights": str, "environmental_restrictions": str, "development_obligations": array(obligation), "evidence_media_ids": array(id)}) {
			terms["properties"].(schema)[k] = v
		}
		item = obj(schema{"id": id, "parcel_id": nullable(id), "version_no": n, "permitted_uses": array(str), "terms": terms, "created_at": ts})
	} else {
		obligation = obj(schema{"code": str, "description": str, "responsible": who, "first_due": day})
		obligation["properties"].(schema)["recurrence_months"] = n
		terms := obj(schema{"permitted_uses": array(str), "fit_out_allowed": flag, "signage_allowed": flag, "subletting_allowed": flag, "service_charge_by": who, "insurance_by": who, "repairs_by": who})
		for k, v := range (schema{"unit_id": id, "zoning_class": str, "floor_area_sqm": n, "parking_spaces": n, "facilities": array(str), "max_fit_out_days": n, "max_rent_free_months": n, "obligations": array(obligation)}) {
			terms["properties"].(schema)[k] = v
		}
		item = obj(schema{"id": id, "record": api.Enum("COMMERCIAL_TERMS", "LETTER_OF_INTENT", "SERVICE_CHARGE_BUDGET")})
		for k, v := range (schema{"unit_id": nullable(id), "version_no": n, "permitted_uses": array(str), "zoning_class": nullable(str), "terms": terms, "created_at": ts,
			"listing_id": id, "current_round": n, "respond_by": ts, "status": api.Enum("SUBMITTED", "COUNTERED", "ACCEPTED", "DECLINED", "WITHDRAWN", "EXPIRED", "CONVERTED", "APPROVED"),
			"version": n, "period_start": day, "period_end": day, "categories": array(obj(schema{"category": str, "expected_minor": n})), "currency": schema{"type": "string", "pattern": "^[A-Z]{3}$"}, "total_expected_minor": n}) {
			item["properties"].(schema)[k] = v
		}
		item["oneOf"] = []schema{
			{"properties": schema{"record": api.Enum("COMMERCIAL_TERMS")}, "required": []string{"unit_id", "version_no", "permitted_uses", "zoning_class", "terms", "created_at"}},
			{"properties": schema{"record": api.Enum("LETTER_OF_INTENT"), "status": api.Enum("SUBMITTED", "COUNTERED", "ACCEPTED", "DECLINED", "WITHDRAWN", "EXPIRED", "CONVERTED")}, "required": []string{"unit_id", "listing_id", "current_round", "status", "respond_by", "created_at"}},
			{"properties": schema{"record": api.Enum("SERVICE_CHARGE_BUDGET"), "status": api.Enum("APPROVED")}, "required": []string{"version", "period_start", "period_end", "categories", "currency", "total_expected_minor", "status"}},
		}
	}
	return obj(schema{"mandate_source": api.Enum("OWNER"), "mandate_id": id, "property_id": id, "source": api.Enum("individual-owner-service"), "items": array(item), "page": recordPage()})
}

func recordPage() schema {
	return obj(schema{"has_more": schema{"type": "boolean"}, "next_cursor": nullable(api.Str)})
}

func stayRecords(path string) schema {
	id, n, str := api.UUID, api.Int, api.Str
	ts, day := schema{"type": "string", "format": "date-time"}, schema{"type": "string", "format": "date"}
	source := api.Enum("BUSINESS")
	var item schema
	switch path {
	case "/guest-requests":
		item = obj(schema{"id": id, "created_at": ts, "reservation_id": id, "kind": api.Enum("HOUSEKEEPING", "MAINTENANCE", "SERVICE", "ACCESSIBILITY", "OTHER"), "version": n, "request": str, "state": api.Enum("OPEN", "ACKNOWLEDGED", "RESOLVED", "CANCELLED")})
	case "/night-audits":
		issues := array(obj(schema{"code": str, "quantity": n}))
		item = obj(schema{"id": id, "created_at": ts, "business_date": day, "snapshot_digest": str, "can_request_close": schema{"type": "boolean"}, "state": api.Enum("READY", "EXCEPTIONS"), "exceptions": issues})
	case "/reservations":
		// Owner stays, Business stays, physical rooms and assignment choices
		// share the record ID. A compatible slot has both source versions.
		source = api.Enum("OWNER", "BUSINESS")
		item = obj(schema{"id": id})
		fields := item["properties"].(schema)
		for k, v := range (schema{"state": str, "status": str, "version": n, "listing_id": id, "check_in": day, "check_out": day, "guests": n, "date_from": day, "date_to": day, "source": str, "created_at": ts,
			"active_stays": array(obj(schema{"stay_id": id, "room": str})), "open_folios": array(obj(schema{"id": id, "stay_id": id, "currency": str})),
			"record": api.Enum("PHYSICAL_ROOM", "ASSIGNMENT_OPTION"), "room_id": id, "name": str, "room_code": str, "room_status_version": n, "reservation_id": id, "reservation_version": n, "reservation_room_id": id, "slot": n}) {
			fields[k] = v
		}
	}
	out := obj(schema{"items": array(item), "mandate_id": id, "mandate_source": source, "property_id": id, "source": str, "page": recordPage()})
	out["properties"].(schema)["read_at"] = ts
	return out
}
