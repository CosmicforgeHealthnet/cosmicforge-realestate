// Package delegation holds the manager's projection of management mandates
// granted by the property sources, and the actions performed under them.
//
// Business Operations is the authority for a business management delegation
// (scope, capabilities, expiry, revocation); Individual Owner is the
// authority for an owner's manager assignment. This package owns the
// manager's acceptance, the record of delegated actions and the
// manager-facing authorization readback. Every delegated action is
// re-validated live by the source, so a revocation or expiry denies the next
// action immediately even before the revocation event arrives here.
package delegation

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Role held by manager accounts.
const Role = "PROPERTY_MANAGER"

// Consumer is the durable Business event consumer name.
const Consumer = "property-manager-service-business-mandates"

const tag = "06 Mandates & Permissions"

type svc struct{ rt *domainkit.Runtime }

// Module is the delegation bounded context.
type Module struct{ s *svc }

// New builds the module.
func New(rt *domainkit.Runtime) *Module { return &Module{s: &svc{rt: rt}} }

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	s := m.s
	return []api.Route{
		{Method: http.MethodGet, Path: "/mandates", Audience: api.Actor, Tag: tag, Query: []api.Param{{Name: "limit", Description: "Page size from 1 to 200, default 200."}, {Name: "cursor", Description: "Continue from the previous page next_cursor."}}, Summary: "The manager's mandates.", Status: 200, Handler: s.list},
		{Method: http.MethodGet, Path: "/mandates/{id}", Audience: api.Actor, Tag: tag, Summary: "One mandate.", Status: 200, Handler: s.get},
		{Method: http.MethodPost, Path: "/mandates/{id}/accept", Audience: api.Actor, Tag: tag, Summary: "Accept an offered mandate (Business readback must be ACTIVE and unexpired).", Req: reasonInput{}, Status: 200, Handler: s.accept},
		{Method: http.MethodPost, Path: "/mandates/{id}/decline", Audience: api.Actor, Tag: tag, Summary: "Decline an offered mandate.", Req: reasonInput{}, Status: 200, Handler: s.decline},
		{Method: http.MethodGet, Path: "/mandates/{id}/authorization", Audience: api.Actor, Tag: tag, Summary: "Live Business capability decision (query: capability).",
			Query: []api.Param{{Name: "capability", Description: "Capability to decide, e.g. maintenance:write.", Required: true}}, Status: 200, Handler: s.authorization},
		{Method: http.MethodPost, Path: "/mandates/{id}/maintenance-requests", Audience: api.Actor, Tag: tag, Summary: "Delegated maintenance request, re-validated by Business against the live delegation.", Req: maintenanceInput{}, Status: 201, Handler: s.maintenanceRequest},
		{Method: http.MethodGet, Path: "/owner-mandates", Audience: api.Actor, Tag: tag, Query: []api.Param{{Name: "limit", Description: "Page size from 1 to 200, default 200."}, {Name: "cursor", Description: "Continue from the previous page next_cursor."}}, Summary: "Owner mandates projected from Individual Owner manager.assignment.* events naming this manager.", Status: 200, Handler: s.listOwnerMandates},
		{Method: http.MethodGet, Path: "/owner-mandates/{id}", Audience: api.Actor, Tag: tag, Summary: "One owner mandate with the activity the manager recorded.", Status: 200, Handler: s.getOwnerMandate},
		{Method: http.MethodPost, Path: "/owner-mandates/{id}/accept", Audience: api.Actor, Tag: tag, Summary: "Accept a PROPOSED owner mandate (version-checked, final); delivered to the owner as manager.mandate.responded.v1.", Req: ownerResponseInput{}, Status: 200, Handler: s.respondOwner("ACCEPT")},
		{Method: http.MethodPost, Path: "/owner-mandates/{id}/decline", Audience: api.Actor, Tag: tag, Summary: "Decline a PROPOSED owner mandate (version-checked, final); delivered to the owner as manager.mandate.responded.v1.", Req: ownerResponseInput{}, Status: 200, Handler: s.respondOwner("DECLINE")},
		{Method: http.MethodPost, Path: "/owner-mandates/{id}/activities", Audience: api.Actor, Tag: tag, Summary: "Record activity on an ACTIVE/EXPIRING owner mandate within its term; delivered as manager.activity.recorded.v1.", Req: ownerActivityInput{}, Status: 201, Handler: s.recordOwnerActivity},
		{Method: http.MethodGet, Path: "/mandates/by-assignment/{id}", Audience: api.Internal, Tag: "_Internal", Summary: "Mandate projection for a Business assignment (business-operations-service, admin-service).", Status: 200, Handler: s.internalMandate, Callers: "business-operations-service, admin-service"},
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{
		{Type: "property_manager.mandate.updated.v1", Aggregate: "mandate",
			Payload:  map[string]any{"mandate_id": api.UUID, "business_assignment_id": api.UUID, "organisation_id": api.UUID, "state": api.Str, "business_state": api.Str, "action": api.Str, "version": api.Int},
			Required: []string{"mandate_id", "action"}},
		{Type: "property_manager.action.recorded.v1", Aggregate: "mandate",
			Payload:  map[string]any{"mandate_id": api.UUID, "business_assignment_id": api.UUID, "organisation_id": api.UUID, "action": api.Str, "business_record_id": api.UUID},
			Required: []string{"mandate_id", "action"}},
		// Consumed by individual-owner-service (owner consumer contract, event family 4).
		{Type: "manager.mandate.responded.v1", Aggregate: "owner_mandate",
			Payload:  map[string]any{"assignment_id": api.UUID, "manager_ref_id": api.UUID, "decision": api.Enum("ACCEPT", "DECLINE")},
			Required: []string{"assignment_id", "manager_ref_id", "decision"}},
		{Type: "manager.activity.recorded.v1", Aggregate: "owner_mandate",
			Payload: map[string]any{"assignment_id": api.UUID, "manager_ref_id": api.UUID,
				"activity_type": map[string]any{"type": "string", "pattern": "^[A-Z][A-Z0-9_]{1,63}$"}, "ref_type": map[string]any{"type": "string", "maxLength": 60},
				"ref_id": api.UUID, "summary": map[string]any{"type": "string", "minLength": 1, "maxLength": 1000}},
			Required: []string{"assignment_id", "manager_ref_id", "activity_type", "summary"}},
	}
}

// Consumers registers the Business and Owner assignment consumers.
func (m *Module) Consumers(ctx context.Context, conn *jetstream.Conn) {
	m.s.rt.ConsumeBusiness(ctx, conn, Consumer, []string{"manager.assignment.updated.v1"}, m.s.onBusiness)
	m.s.rt.ConsumeFrom(ctx, conn, "owner", platform.IndividualOwnerService, OwnerConsumer, OwnerEvents, OwnerHandler(m.s.rt))
}

// Sweep expires mandates whose delegation window has ended.
func (m *Module) Sweep(ctx context.Context) error { return m.s.sweep(ctx) }

// BusinessHandler exposes the Business event projection (worker and tests).
func BusinessHandler(rt *domainkit.Runtime) domainkit.BusinessHandler {
	return (&svc{rt: rt}).onBusiness
}

// Sweep exposes the expiry sweep (worker and tests).
func Sweep(rt *domainkit.Runtime) func(context.Context) error { return (&svc{rt: rt}).sweep }

func pathID(r *http.Request) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical identifier is required.")
	}
	return id, nil
}

func truncate(v string, n int) string {
	if len(v) > n {
		return v[:n]
	}
	return v
}
