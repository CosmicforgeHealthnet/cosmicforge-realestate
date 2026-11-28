package api

// Event is one produced event type: its JSON Schema is generated into
// contracts/events/property-managers/<type>.schema.json.
type Event struct {
	Type      string
	Aggregate string
	// Payload maps property name to JSON Schema.
	Payload  map[string]any
	Required []string
}

// Schema helpers for event payloads.
var (
	UUID = map[string]any{"type": "string", "format": "uuid"}
	Str  = map[string]any{"type": "string"}
	Int  = map[string]any{"type": "integer"}
)

// Strs is an array of strings.
func Strs() map[string]any { return map[string]any{"type": "array", "items": Str} }

// Enum is a string limited to values.
func Enum(values ...string) map[string]any { return map[string]any{"type": "string", "enum": values} }
