package businesshttp

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestProfessionalAgencyRequiresExplicitCurrentPropertyGrant(t *testing.T) {
	property := ids.New()
	now := time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)
	granted := OpsRecord{ScopeKind: "PROPERTY", ScopeID: property, State: "ACTIVE", StartsAt: &now, EndsAt: &later, Attributes: json.RawMessage(`{"capabilities":["professionals.appoint"]}`)}
	if !managerAssignmentAllows(granted, property, professionalAgency, now) {
		t.Fatal("explicit appointment must work at the inclusive start")
	}
	if managerAssignmentAllows(granted, property, professionalAgency, later) || managerAssignmentAllows(granted, property, professionalAgency, now.Add(-time.Nanosecond)) {
		t.Fatal("professional case access outside of mandate interval")
	}
	if managerAssignmentAllows(granted, ids.New(), professionalAgency, now) {
		t.Fatal("access to another property")
	}
	for _, state := range []string{"PENDING", "REVOKED", "SUSPENDED", "EXPIRED", "EXPIRING"} {
		other := granted
		other.State = state
		if managerAssignmentAllows(other, property, professionalAgency, now) != (state == "EXPIRING") {
			t.Errorf("wrong decision for %s", state)
		}
	}
	wrong := granted
	wrong.ScopeKind = "COMPANY"
	if managerAssignmentAllows(wrong, property, professionalAgency, now) {
		t.Fatal("company-wide scope must not grant an appointment")
	}
	wrong = granted
	wrong.Attributes = json.RawMessage(`{"capabilities":["maintenance:write","professional:write"]}`)
	if managerAssignmentAllows(wrong, property, professionalAgency, now) || managerAssignmentAllows(wrong, property, "professional:write", now) {
		t.Fatal("inferred or staff-only agency authority")
	}
	if !managerAssignmentAllows(wrong, property, "maintenance:write", now) {
		t.Fatal("existing maintenance grant failed")
	}
	for service, caps := range managerServiceCapabilities {
		if slices.Contains(caps, professionalAgency) {
			t.Errorf("%s grants professional agency without express consent", service)
		}
	}
}
