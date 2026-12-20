package webhooks

import (
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Subscription kinds (webhook_subscriptions.kind).
const (
	KindReservation = "RESERVATION_EVENTS"
	KindInventory   = "INVENTORY_EVENTS"
	KindFolio       = "FOLIO_EVENTS"
	KindGuest       = "GUEST_EVENTS"
	KindFinance     = "FINANCE_EVENTS"
)

// EventSpec is one supported Business event type and the allow-list of
// snapshot fields its subscription kind authorizes. Only scalar values of the
// listed fields are projected; nested objects, free text such as reasons and
// titles, guest identity/contact data, payment instruments, internal risk or
// security records and every unlisted field are dropped.
type EventSpec struct {
	Type     string
	Kind     string
	Snapshot []string
}

var registry = func() map[string]EventSpec {
	reservation := []string{"reservation_id", "state", "source", "channel", "version", "financial_state", "amount_minor", "currency", "allocation_state", "date_from", "date_to"}
	inventory := []string{"pool_id", "product_id", "room_id", "state", "status", "kind", "version", "date_from", "date_to", "quantity"}
	folio := []string{"state", "stay_id", "item_id"}
	// Guest events authorize stable identifiers and lifecycle state only.
	guest := []string{"guest_id", "reservation_id", "stay_id", "room_id", "state"}
	finance := []string{"state", "direction", "category", "amount_minor", "settled_minor", "expected_net_minor", "currency", "source_type", "settled"}
	out := map[string]EventSpec{}
	add := func(kind string, fields []string, types ...string) {
		for _, t := range types {
			out[t] = EventSpec{Type: t, Kind: kind, Snapshot: fields}
		}
	}
	add(KindReservation, reservation, "reservation.created.v1", "reservation.modified.v1", "reservation.cancelled.v1", "reservation.checked_in.v1", "reservation.checked_out.v1", "reservation.completed.v1")
	add(KindInventory, inventory, "inventory.changed.v1", "room.status.changed.v1", "rate_plan.changed.v1")
	add(KindFolio, folio, "hospitality.folio.updated.v1")
	add(KindGuest, guest, "hospitality.stay.checked_in.v1", "hospitality.stay.checked_out.v1", "guest.profile.updated.v1")
	add(KindFinance, finance, "finance.obligation.updated.v1", "finance.settlement.updated.v1")
	return out
}()

// Lookup returns the registry entry for an event type.
func Lookup(eventType string) (EventSpec, bool) {
	s, ok := registry[eventType]
	return s, ok
}

// Supported reports whether a subscription of kind may receive eventType.
func Supported(kind, eventType string) bool {
	s, ok := registry[eventType]
	return ok && s.Kind == kind
}

// TypesFor lists the supported event types of a subscription kind.
func TypesFor(kind string) []string {
	out := []string{}
	for t, s := range registry {
		if s.Kind == kind {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// EventTypes lists every supported event type (consumer filter subjects).
func EventTypes() []string {
	out := make([]string, 0, len(registry))
	for t := range registry {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// SchemaVersion is the numeric .vN suffix of an event type.
func SchemaVersion(eventType string) int {
	i := strings.LastIndex(eventType, ".v")
	if i < 0 {
		return 0
	}
	n, err := strconv.Atoi(eventType[i+2:])
	if err != nil || n < 1 {
		return 0
	}
	return n
}

// ErrUnsupportedEvent is returned for event types outside the registry.
var ErrUnsupportedEvent = errors.New("webhooks: unsupported event type")

// Project builds the authorized partner projection of a stored Business
// event payload ({organisation_id,property_id,target_id,operation,state,
// version,snapshot}). The organisation is never taken from the projection;
// the caller binds it from the authoritative outbox row.
func Project(eventType string, payload json.RawMessage) (map[string]any, error) {
	spec, ok := registry[eventType]
	if !ok {
		return nil, ErrUnsupportedEvent
	}
	var in struct {
		PropertyID string          `json:"property_id"`
		TargetID   string          `json:"target_id"`
		Operation  string          `json:"operation"`
		State      string          `json:"state"`
		Version    *int64          `json:"version"`
		Snapshot   json.RawMessage `json:"snapshot"`
	}
	if err := json.Unmarshal(payload, &in); err != nil {
		return nil, err
	}
	out := map[string]any{"resource_id": in.TargetID, "operation": in.Operation}
	if in.PropertyID != "" && in.PropertyID != "00000000-0000-0000-0000-000000000000" {
		out["property_id"] = in.PropertyID
	}
	if in.State != "" {
		out["state"] = in.State
	}
	if in.Version != nil {
		out["version"] = *in.Version
	}
	attributes := map[string]any{}
	var snapshot map[string]any
	if len(in.Snapshot) > 0 && json.Unmarshal(in.Snapshot, &snapshot) == nil {
		for k, v := range snapshot {
			if !slices.Contains(spec.Snapshot, k) {
				continue
			}
			switch v.(type) {
			case string, float64, bool:
				attributes[k] = v
			}
		}
	}
	out["attributes"] = attributes
	return out, nil
}
