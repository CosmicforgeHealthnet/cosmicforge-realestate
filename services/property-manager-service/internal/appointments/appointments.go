// Package appointments implements priced, in-app manager appointments
// (spec §§6-7): a source (Individual Owner or Business) asks for a locked
// quote on the manager's published price for a scope it attests to, the
// owner requests the appointment at that price, the manager accepts or
// declines (never counter-offers), both parties accept the exact agreement
// version, and the source binds its canonical assignment(s). Capacity is
// held from the request and confirmed at activation.
//
// On internal routes the requesting party comes from the signed service
// delegation (the owner actor for Individual Owner, the organisation for
// Business), never from the request body.
package appointments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const (
	tag      = "05 Appointments & Agreements"
	tagInt   = "_Internal"
	callers  = "individual-owner-service, business-operations-service"
	quoteTTL = 72 * time.Hour
	apptTTL  = 7 * 24 * time.Hour
)

// Module is the appointments bounded context.
type Module struct{ rt *domainkit.Runtime }

// New builds the module.
func New(rt *domainkit.Runtime) *Module { return &Module{rt: rt} }

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	a := func(method, path string, status int, req any, h http.HandlerFunc, summary string) api.Route {
		route := api.Route{Method: method, Path: path, Audience: api.Actor, Tag: tag, Status: status, Req: req, Handler: h, Summary: summary}
		if path == "/appointment-requests" || path == "/agreements" {
			route.Query = []api.Param{{Name: "limit", Description: "Page size from 1 to 200."}, {Name: "cursor", Description: "Use next_cursor with the same filters."}, {Name: "manager_owner_id", Description: "Limit results to the signed-in account or a permitted firm."}, {Name: "view", Description: "Show all records, only appointments with an agreement, or only active agreements, as applicable."}}
		}
		return route
	}
	in := func(method, path string, status int, req any, h http.HandlerFunc, summary string) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Internal, Tag: tagInt, Status: status, Req: req, Handler: h, Summary: summary, Callers: callers}
	}
	g, p := http.MethodGet, http.MethodPost
	return []api.Route{
		a(g, "/appointment-requests", 200, nil, m.listAppointments, "Appointment requests addressed to the manager or their firms (mandate.respond)."),
		a(g, "/appointment-requests/{appointment_id}", 200, nil, m.getAppointmentManager, "One appointment request with its locked quote."),
		a(p, "/appointment-requests/{appointment_id}/accept", 200, versionInput{}, m.acceptAppointment, "Accept at the quoted price (no counter-offer): the agreement is drafted for both parties to accept."),
		a(p, "/appointment-requests/{appointment_id}/decline", 200, reasonInput{}, m.declineAppointment, "Decline; held capacity is released."),
		a(p, "/appointment-requests/{appointment_id}/request-scope-change", 200, reasonInput{}, m.requestScopeChange, "Report that the scope does not match: REQUOTE_REQUIRED, capacity released; the owner must take a fresh quote."),
		a(g, "/agreements", 200, nil, m.listAgreementsManager, "Management agreements of the manager or their firms."),
		a(g, "/agreements/{agreement_id}", 200, nil, m.getAgreementManager, "One agreement with its current version and acceptances."),
		a(g, "/agreements/{agreement_id}/versions", 200, nil, m.listVersionsManager, "All versions of an agreement (immutable)."),
		a(p, "/agreements/{agreement_id}/accept", 200, digestInput{}, m.acceptAgreementManager, "Accept the exact current agreement version (digest); in-app acceptance, not a qualified electronic signature."),
		a(p, "/agreements/{agreement_id}/amendment-request", 201, amendmentRequestInput{}, m.proposeManager, "Propose an amendment (remove properties, change add-on coverage, term or package within the same service): re-priced on an amendment quote with effective date and disclosed proration. Both parties then accept the exact version; adding properties is proposed by the owner."),
		a(g, "/agreements/{agreement_id}/amendments", 200, nil, m.listAmendmentsManager, "Amendments of an agreement."),
		a(g, "/agreements/{agreement_id}/amendments/{amendment_id}", 200, nil, m.getAmendmentManager, "One amendment with its quote, proposed terms, proration and acceptances."),
		a(p, "/agreements/{agreement_id}/amendments/{amendment_id}/accept", 200, digestInput{}, m.acceptAmendmentManager, "Accept the exact proposed version (digest)."),
		a(p, "/agreements/{agreement_id}/amendments/{amendment_id}/reject", 200, terminateInput{}, m.rejectAmendmentManager, "Reject a quoted amendment; held capacity and the amendment quote are released."),
		a(p, "/agreements/{agreement_id}/terminate", 200, terminateInput{}, m.terminateManager, "Give notice of termination under the agreed notice period; at its end the agreement and appointment end, capacity is released and handover opens."),
		a(g, "/price-quotes/{quote_id}", 200, nil, m.getQuoteManager, "A quote addressed to the manager (parties only)."),
		a(g, "/price-quotes/{quote_id}/breakdown", 200, nil, m.getBreakdownManager, "The quote's itemised calculation, taxes and formula."),
		in(p, "/manager-quotes", 201, quoteInput{}, m.createQuote, "Lock a quote on the manager's published price book for a scope the source attests to (canonical property and unit ids, category, region). The published version must match; prices are never substituted."),
		in(g, "/manager-quotes/{quote_id}", 200, nil, m.getQuoteSource, "Quote readback for the requesting party."),
		in(p, "/manager-appointments", 201, appointmentInput{}, m.createAppointment, "Request the appointment at a locked quote (the owner consents to the price); manager capacity is held."),
		in(g, "/manager-appointments/{appointment_id}", 200, nil, m.getAppointmentSource, "Appointment readback for the requesting party."),
		in(p, "/manager-appointments/{appointment_id}/cancel", 200, reasonInput{}, m.cancelAppointment, "Cancel before activation; held capacity is released."),
		in(g, "/manager-agreements/{agreement_id}", 200, nil, m.getAgreementSource, "Agreement readback for the requesting party (terms, digest, acceptances, manager account to name in the assignment)."),
		in(p, "/manager-agreements/{agreement_id}/accept", 200, digestInput{}, m.acceptAgreementSource, "Owner-party acceptance of the exact agreement version (digest), relayed by the source after its own owner authorization."),
		in(p, "/manager-agreements/{agreement_id}/amendments", 201, amendmentInput{}, m.proposeSource, "Owner-party amendment: the full new scope the source attests to (canonical property and unit ids), add-ons, term and package within the same service, effective date. Priced on an amendment quote; both parties then accept."),
		in(g, "/manager-agreements/{agreement_id}/amendments", 200, nil, m.listAmendmentsSource, "Amendments of an agreement, for the requesting party."),
		in(g, "/manager-agreements/{agreement_id}/amendments/{amendment_id}", 200, nil, m.getAmendmentSource, "Amendment readback for the requesting party."),
		in(p, "/manager-agreements/{agreement_id}/amendments/{amendment_id}/accept", 200, digestInput{}, m.acceptAmendmentSource, "Owner-party acceptance of the exact proposed version (digest), relayed after the source's own owner authorization."),
		in(p, "/manager-agreements/{agreement_id}/amendments/{amendment_id}/reject", 200, terminateInput{}, m.rejectAmendmentSource, "Reject a quoted amendment, or decline to apply an accepted one (CANCELLED)."),
		in(p, "/manager-agreements/{agreement_id}/amendments/{amendment_id}/effective", 200, nil, m.effectiveAmendmentSource, "The source has changed its assignments: PM reads the bindings back (every property in the new scope bound and live, removed ones ended) and makes the version current. 409 AMENDMENT_SOURCE_PENDING otherwise."),
		in(p, "/manager-agreements/{agreement_id}/terminate", 200, terminateInput{}, m.terminateSource, "Owner-party termination, after the source revoked its assignments: the agreement and appointment end at once, capacity is released and handover opens."),
		in(p, "/manager-agreements/{agreement_id}/bindings", 201, bindingInput{}, m.bindAssignment, "Record the source's canonical assignment for a property in scope; when every property is bound the appointment is ACTIVE and capacity confirmed."),
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	src := api.Enum("OWNER", "BUSINESS")
	return []api.Event{
		{Type: "property_manager.quote.locked.v1", Aggregate: "fee_quote", Payload: map[string]any{"quote_id": api.UUID, "source": src, "source_party_id": api.UUID,
			"profile_id": api.UUID, "price_book_version_id": api.UUID, "total_minor": api.Int, "currency": api.Str, "expires_at": map[string]any{"type": "string", "format": "date-time"}},
			Required: []string{"quote_id", "source", "source_party_id", "total_minor", "currency"}},
		{Type: "property_manager.quote.expired.v1", Aggregate: "fee_quote", Payload: map[string]any{"quote_id": api.UUID, "source": src, "source_party_id": api.UUID},
			Required: []string{"quote_id"}},
		{Type: "property_manager.appointment.updated.v1", Aggregate: "appointment", Payload: map[string]any{"appointment_id": api.UUID, "quote_id": api.UUID, "source": src,
			"source_party_id": api.UUID, "state": api.Str, "reason": api.Str, "version": api.Int}, Required: []string{"appointment_id", "source", "source_party_id", "state"}},
		{Type: "property_manager.agreement.updated.v1", Aggregate: "agreement", Payload: map[string]any{"agreement_id": api.UUID, "appointment_id": api.UUID, "source": src,
			"source_party_id": api.UUID, "state": api.Str, "agreement_version_id": api.UUID, "digest": api.Str, "manager_account_id": api.UUID,
			"firm_id": map[string]any{"type": []any{"string", "null"}, "format": "uuid"}, "termination_effective_on": map[string]any{"type": []any{"string", "null"}, "format": "date"}},
			Required: []string{"agreement_id", "source", "source_party_id", "state"}},
		{Type: "property_manager.amendment.updated.v1", Aggregate: "agreement_amendment", Payload: map[string]any{"amendment_id": api.UUID, "agreement_id": api.UUID, "source": src,
			"source_party_id": api.UUID, "number": api.Int, "state": api.Enum("DRAFT", "QUOTED", "ACCEPTED_BY_PARTIES", "PENDING_SOURCE", "EFFECTIVE", "REJECTED", "EXPIRED", "CANCELLED"),
			"quote_id": api.UUID, "agreement_version_id": api.UUID, "digest": api.Str, "effective_on": map[string]any{"type": "string", "format": "date"}, "version": api.Int},
			Required: []string{"amendment_id", "agreement_id", "source", "source_party_id", "state"}},
		{Type: "property_manager.handover.opened.v1", Aggregate: "handover_case", Payload: map[string]any{"handover_case_id": api.UUID, "agreement_id": api.UUID, "source": src,
			"source_party_id": api.UUID, "opened_by": api.Enum("OWNER", "MANAGER", "SOURCE_LIFECYCLE"), "reason": api.Str, "due_at": map[string]any{"type": "string", "format": "date-time"}},
			Required: []string{"handover_case_id", "agreement_id", "source", "source_party_id"}},
	}
}

// ---- parties ----

// party is the requesting source and the party it acts for.
type party struct {
	Source string
	ID     ids.ID
	Actor  ids.ID
	Domain string
}

// sourceParty derives the party from the verified service principal.
func sourceParty(ctx context.Context) (party, error) {
	p, ok := serviceauth.PrincipalFrom(ctx)
	if !ok {
		return party{}, apperrors.AuthenticationRequired()
	}
	switch p.Service {
	case platform.IndividualOwnerService:
		if p.Delegation.ActorDomain != platform.DomainIndividualOwner || p.Delegation.ActorID.IsZero() {
			return party{}, apperrors.PermissionDenied("An owner actor delegation is required.")
		}
		return party{Source: "OWNER", ID: p.Delegation.ActorID, Actor: p.Delegation.ActorID, Domain: string(platform.DomainIndividualOwner)}, nil
	case platform.BusinessOperationsService:
		if p.Delegation.OrganizationID.IsZero() {
			return party{}, apperrors.PermissionDenied("An organisation delegation is required.")
		}
		actor := p.Delegation.ActorID
		if actor.IsZero() {
			actor = p.Delegation.OrganizationID
		}
		return party{Source: "BUSINESS", ID: p.Delegation.OrganizationID, Actor: actor, Domain: string(platform.DomainBusinessOperations)}, nil
	}
	return party{}, apperrors.PermissionDenied("Only property sources may request manager appointments.")
}

// managerRights resolves whether the actor may act for a manager party:
// the independent manager themself, or a live firm member with
// mandate.respond (read access for any live member).
func (m *Module) managerRights(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, ownerType string, ownerID ids.ID, respond bool) error {
	actor := domainkit.ActorID(ctx)
	if ownerType == "ACCOUNT" {
		if ownerID != actor {
			return errHidden
		}
		return nil
	}
	mem, err := firms.LiveMember(ctx, q, ownerID, actor, m.rt.Now())
	if errors.Is(err, firms.ErrNotMember) {
		return errHidden
	}
	if err != nil {
		return err
	}
	if respond && (!mem.Has(firms.CapMandateRespond) || mem.FirmState != "ACTIVE") {
		return apperrors.PermissionDenied("Your firm role does not include " + firms.CapMandateRespond + " (or the firm is not active).")
	}
	return nil
}

var errHidden = apperrors.NotFound("NOT_FOUND", "Not found.")

// ---- helpers ----

func param(r *http.Request, name string) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, name))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical " + name + " is required.")
	}
	return id, nil
}

// digestOf is the SHA-256 of the canonical JSON of v (map keys sorted).
func digestOf(v any) (string, []byte) {
	raw, _ := json.Marshal(v)
	var generic any
	_ = json.Unmarshal(raw, &generic)
	canonical, _ := json.Marshal(generic)
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), canonical
}

type versionInput struct {
	Version int64 `json:"version" schema:"required"`
}

type reasonInput struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason" schema:"required,min=3,max=500"`
}

type digestInput struct {
	Digest string `json:"digest" schema:"required,pattern=^[0-9a-f]{64}$"`
}

func (m *Module) history(ctx context.Context, tx pgx.Tx, appointment ids.ID, from, to, reason, domain string, actor ids.ID) error {
	var f, rs, d *string
	if from != "" {
		f = &from
	}
	if reason != "" {
		rs = &reason
	}
	if domain != "" {
		d = &domain
	}
	var a *ids.ID
	if !actor.IsZero() {
		a = &actor
	}
	_, err := tx.Exec(ctx, `INSERT INTO appointment_status_history(id,appointment_id,from_state,to_state,reason,actor_domain,actor_id) VALUES($1,$2,$3,$4,$5,$6,$7)`, ids.New(), appointment, f, to, rs, d, a)
	return err
}
