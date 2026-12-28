package core

import (
	"maps"
	"slices"
)

// EventSpec declares an event the service produces.
type EventSpec struct {
	Aggregate string         `json:"aggregate"`
	Payload   map[string]any `json:"payload"`
	Required  []string       `json:"required"`
}

// Payload schema fragments.
var (
	UUID   = map[string]any{"type": "string", "format": "uuid"}
	NUUID  = map[string]any{"type": []string{"string", "null"}, "format": "uuid"}
	Str    = map[string]any{"type": "string", "maxLength": 200}
	NStr   = map[string]any{"type": []string{"string", "null"}, "maxLength": 200}
	Int    = map[string]any{"type": "integer"}
	Bool   = map[string]any{"type": "boolean"}
	Time   = map[string]any{"type": "string", "format": "date-time"}
	NTime  = map[string]any{"type": []string{"string", "null"}, "format": "date-time"}
	Digest = map[string]any{"type": "string", "pattern": "^[a-f0-9]{64}$"}
)

// Events is the registry of produced event types. Payloads carry
// references and states, never evidence bodies, contacts or secrets.
var Events = map[string]EventSpec{}

// Event registers a produced event; every payload field is required unless
// it is in optional.
func Event(eventType, aggregate string, payload map[string]any, optional ...string) string {
	if _, ok := Events[eventType]; ok {
		panic("duplicate event " + eventType)
	}
	req := map[string]bool{}
	for k, v := range payload {
		// Absent values are left out of the stored event, so a nullable
		// field is never a required one.
		if m, ok := v.(map[string]any); ok {
			if t, ok := m["type"].([]string); ok && slices.Contains(t, "null") {
				continue
			}
			if t, ok := m["type"].([]any); ok && slices.Contains(t, any("null")) {
				continue
			}
		}
		req[k] = true
	}
	for _, k := range optional {
		delete(req, k)
	}
	names := []string{}
	for k := range maps.Keys(req) {
		names = append(names, k)
	}
	Events[eventType] = EventSpec{Aggregate: aggregate, Payload: payload, Required: names}
	return eventType
}

// Existing registers an event whose published schema predates this registry.
func Existing(eventType string) string {
	Events[eventType] = EventSpec{}
	return eventType
}
