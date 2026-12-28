package core

import (
	"fmt"
	"slices"
	"strings"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Machines declares the allowed transitions of each governed table. The
// database trigger domain_state_guard enforces the same edges; a test
// compares both, so neither can drift.
var Machines = map[string]string{}

// Machine registers a table's edges ("A>B,A>C").
func Machine(table, edges string) string {
	if Machines[table] != "" {
		panic("duplicate machine " + table)
	}
	Machines[table] = edges
	return edges
}

// Allowed reports whether table may move from one state to another.
func Allowed(table, from, to string) bool {
	return slices.Contains(strings.Split(Machines[table], ","), from+">"+to)
}

// Transition moves a locked record along a declared edge.
func Transition[T any](c *C, table string, b Base, to string, set Set) (T, error) {
	var zero T
	if !Allowed(table, b.State, to) {
		return zero, apperrors.InvalidStateTransition(b.State, to)
	}
	if set == nil {
		set = Set{}
	}
	set["state"] = to
	return Update[T](c, table, b.ID, b.Version, set)
}

// Expect checks the version the client acted on.
func Expect(current, given int64) error {
	if current != given {
		return ErrStale
	}
	return nil
}

// Denied is a 403 with a stable code.
func Denied(code, message string) error { return apperrors.New(403, code, message) }

// Refuse is a 409 with a stable code.
func Refuse(code, message string) error { return apperrors.Conflict(code, message) }

// Bad is a 422 with a stable code.
func Bad(code, format string, a ...any) error {
	return apperrors.Unprocessable(code, fmt.Sprintf(format, a...))
}

// Ref is the durable answer of a create.
type Ref struct {
	ID    ids.ID `json:"id"`
	State string `json:"state"`
}

// Unavailable is the answer when a required service cannot be reached.
func Unavailable(name string) error {
	return apperrors.Unavailable(name + " is not available. Nothing was changed; try again later.")
}

// SortStrings sorts in place.
func SortStrings(s []string) { slices.Sort(s) }
