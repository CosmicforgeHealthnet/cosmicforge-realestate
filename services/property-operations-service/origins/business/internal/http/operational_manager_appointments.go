package businesshttp

// Property-manager appointments (PM spec PM-04, Business side). An
// organisation finds a verified manager through discovery, locks a quote on
// the manager's published price book for properties it attests (canonical
// property and unit ids, category, ISO 3166-2 region), requests the
// appointment and accepts the exact agreement version. property-manager-service
// owns profiles, prices, quotes, appointments and agreements; this service
// owns the organisation's authority over each property and the canonical
// manager_assignment record. A signed agreement creates one PROPOSED
// manager_assignment per property naming the manager account; it becomes
// ACTIVE only through the governed ACTIVATE transition (recent MFA, evidence
// and the EXTERNAL_MANAGER_ACCESS approval). Each assignment is bound back to
// property-manager-service by the worker: PROPOSED first, ACTIVE once
// activated. External calls are made outside the owning transaction and are
// idempotent under keys derived from the caller's Idempotency-Key.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/manager"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/portfolio"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// ManagerQuoteProperty is one property the organisation attests for a quote.
// Units are read from the inventory graph (the property itself when it has
// no units).
type ManagerQuoteProperty struct {
	PropertyID       ids.ID `json:"property_id"`
	PropertyCategory string `json:"property_category"`
	RegionCode       string `json:"region_code"`
}

// ManagerQuoteCommand locks a quote on a manager's published price book.
type ManagerQuoteCommand struct {
	ProfileID                  ids.ID                 `json:"profile_id"`
	PriceBookID                ids.ID                 `json:"price_book_id"`
	ExpectedPriceBookVersionID *ids.ID                `json:"expected_price_book_version_id,omitempty"`
	Properties                 []ManagerQuoteProperty `json:"properties"`
	Addons                     []string               `json:"addons,omitempty"`
	BillingStart               string                 `json:"billing_start"`
	TermMonths                 int                    `json:"term_months"`
}

// ManagerAppointmentCommand requests the appointment at a locked quote.
type ManagerAppointmentCommand struct {
	QuoteID ids.ID `json:"quote_id"`
}

// ManagerAppointmentCancel cancels before activation.
type ManagerAppointmentCancel struct {
	Reason string `json:"reason"`
}

// ManagerAgreementAccept accepts the exact agreement version. Capabilities
// optionally narrow the delegation derived from the agreed service.
type ManagerAgreementAccept struct {
	Digest       string   `json:"digest"`
	Capabilities []string `json:"capabilities,omitempty"`
}

// ManagerAgreementAccepted is the acceptance result: the agreement readback
// and the PROPOSED manager_assignment records created once it is signed.
type ManagerAgreementAccepted struct {
	Agreement   map[string]any `json:"agreement"`
	Assignments []ids.ID       `json:"assignment_ids"`
}

var (
	managerRegionRE     = regexp.MustCompile(`^[A-Z]{2}-[A-Z0-9]{1,3}$`)
	managerDigestRE     = regexp.MustCompile(`^[a-f0-9]{64}$`)
	managerCategories   = []string{"RESIDENTIAL", "COMMERCIAL", "LAND", "HOSPITALITY", "MIXED"}
	managerSearchParams = []string{"region_code", "service_code", "property_category", "language", "emergency", "currency", "max_from_price_minor", "capacity_available", "cursor", "limit"}
)

// managerServiceCapabilities maps an agreed PM service to the delegable
// capabilities it implies (always a subset of managerDelegableCapabilities).
var managerServiceCapabilities = map[string][]string{
	"LONG_LET_MANAGEMENT":    {"listings:read", "content:write", "leads:write", "residential:write", "maintenance:write", "inbox:reply"},
	"COMMERCIAL_MANAGEMENT":  {"listings:read", "content:write", "leads:write", "residential:write", "maintenance:write", "inbox:reply"},
	"SHORT_LET_MANAGEMENT":   {"listings:read", "content:write", "reservations:read", "reservations:write", "pms:read", "pms:write", "housekeeping:write", "maintenance:write", "inbox:reply"},
	"HOSPITALITY_OPERATIONS": {"listings:read", "content:write", "reservations:read", "reservations:write", "pms:read", "pms:write", "housekeeping:write", "maintenance:write", "inbox:reply"},
	"LAND_MANAGEMENT":        {"listings:read", "maintenance:write"},
	"INSPECTION":             {"listings:read", "maintenance:write"},
}

func (h *Handler) registerManagerAppointments(r chi.Router) {
	r.Get("/managers/search", h.managerSearch)
	r.Get("/managers/{id}", h.managerProfile)
	r.Post("/manager-quotes", h.managerQuoteCreate)
	r.Get("/manager-quotes/{id}", h.managerQuoteGet)
	r.Post("/manager-appointments", h.managerAppointmentCreate)
	r.Get("/manager-appointments/{id}", h.managerAppointmentGet)
	r.Post("/manager-appointments/{id}/cancel", h.managerAppointmentCancel)
	r.Get("/manager-agreements/{id}", h.managerAgreementGet)
	r.Post("/manager-agreements/{id}/accept", h.managerAgreementAccept)
	h.registerManagerAmendments(r)
	h.registerManagerFees(r)
}

func (h *Handler) managersAPI() (manager.API, error) {
	if h.Managers == nil {
		return nil, apperrors.Unavailable("Manager appointments are unavailable: property-manager-service is not configured.")
	}
	return h.Managers, nil
}

// managerError keeps property-manager-service decisions (4xx) and turns
// outages into 503, never into success.
func managerError(err error) error {
	if err == nil {
		return nil
	}
	var ae *apperrors.Error
	if errors.As(err, &ae) {
		return err
	}
	return httpx.ToAppError(err)
}

func managerView(raw json.RawMessage) map[string]any {
	v := map[string]any{}
	_ = json.Unmarshal(raw, &v)
	return v
}

// managerKey derives the downstream idempotency key from the caller's key,
// scoped to the organisation and account.
func managerKey(r *http.Request, t tenant, operation string) (string, error) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > 128 {
		return "", apperrors.InvalidRequest("A bounded Idempotency-Key is required.")
	}
	d := sha256.Sum256([]byte(t.Organisation.String() + ":" + t.Account.String() + ":" + operation + ":" + key))
	return "business-" + operation + ":" + hex.EncodeToString(d[:20]), nil
}

func managerPathID(r *http.Request) (ids.ID, error) {
	id, e := ids.ParseV7(chi.URLParam(r, "id"))
	if e != nil {
		return ids.Nil, apperrors.InvalidRequest("A canonical UUIDv7 identifier is required.")
	}
	return id, nil
}

// managerScope authorizes capability on every property of a PM scope.
func (h *Handler) managerScope(ctx context.Context, capability string, scope []manager.ScopeItem, mfa bool) (tenant, error) {
	var t tenant
	if len(scope) == 0 {
		return t, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	}
	for _, it := range scope {
		var e error
		if t, _, e = h.authorize(ctx, h.Auth.Service.Pool, capability, "PROPERTY", it.PropertyID, mfa); e != nil {
			return t, e
		}
	}
	return t, nil
}

// managerSearch searches verified managers' published offers.
func (h *Handler) managerSearch(w http.ResponseWriter, r *http.Request) {
	if _, _, e := h.authorize(r.Context(), h.Auth.Service.Pool, "managers:read", "COMPANY", ids.Nil, false); e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	pm, e := h.managersAPI()
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	q := url.Values{}
	for _, k := range managerSearchParams {
		if v := r.URL.Query().Get(k); v != "" {
			if len(v) > 120 {
				reply(w, r, 0, nil, apperrors.InvalidRequest("Unsupported search filter."))
				return
			}
			q.Set(k, v)
		}
	}
	raw, e := pm.Directory(r.Context(), q)
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	reply(w, r, 200, managerView(raw), nil)
}

// managerProfile reads one verified manager profile and its published offers.
func (h *Handler) managerProfile(w http.ResponseWriter, r *http.Request) {
	if _, _, e := h.authorize(r.Context(), h.Auth.Service.Pool, "managers:read", "COMPANY", ids.Nil, false); e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	id, e := managerPathID(r)
	var pm manager.API
	if e == nil {
		pm, e = h.managersAPI()
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	raw, e := pm.Profile(r.Context(), id)
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	reply(w, r, 200, managerView(raw), nil)
}

// managerAttest builds the attested scope for one property: an active,
// verified PROPERTY node of this organisation, the region in its
// jurisdiction, and its canonical units (the property itself when none).
func managerAttest(ctx context.Context, q pgx.Tx, org ids.ID, p ManagerQuoteProperty) (manager.ScopeItem, error) {
	item := manager.ScopeItem{PropertyID: p.PropertyID, PropertyCategory: p.PropertyCategory, RegionCode: p.RegionCode}
	n, e := portfolio.Get(ctx, q, org, p.PropertyID)
	if e != nil {
		return item, e
	}
	if n.Kind != portfolio.Property || n.State != "ACTIVE" {
		return item, apperrors.Conflict("PROPERTY_NOT_ACTIVE", "Managers are appointed only for active properties.")
	}
	if n.Verification.Status != "VERIFIED" {
		return item, apperrors.Conflict("PROPERTY_AUTHORITY_NOT_VERIFIED", "Property authority must be verified before a manager is appointed.")
	}
	if j := n.Attributes.Jurisdiction; j != "" && !strings.HasPrefix(p.RegionCode, j+"-") {
		return item, apperrors.InvalidRequest("The region must be in the property's jurisdiction.")
	}
	rows, e := q.Query(ctx, `WITH RECURSIVE tree(id) AS (SELECT $2::uuid UNION SELECT e.child_id FROM inventory_edges e JOIN tree t ON e.parent_id=t.id WHERE e.organisation_id=$1 AND e.relation='CONTAINS')
		SELECT n.id FROM inventory_nodes n JOIN tree t ON t.id=n.id WHERE n.organisation_id=$1 AND n.kind='UNIT' AND n.state IN ('DRAFT','ACTIVE') ORDER BY n.id LIMIT 2001`, org, p.PropertyID)
	if e != nil {
		return item, e
	}
	defer rows.Close()
	for rows.Next() {
		var id ids.ID
		if e = rows.Scan(&id); e != nil {
			return item, e
		}
		item.UnitIDs = append(item.UnitIDs, id)
	}
	if e = rows.Err(); e != nil {
		return item, e
	}
	if len(item.UnitIDs) > 2000 {
		return item, apperrors.InvalidRequest("A property in a manager quote may have at most 2000 units.")
	}
	if len(item.UnitIDs) == 0 {
		item.UnitIDs = []ids.ID{p.PropertyID}
	}
	return item, nil
}

// managerQuoteCreate locks a quote for properties this organisation attests.
func (h *Handler) managerQuoteCreate(w http.ResponseWriter, r *http.Request) {
	var in ManagerQuoteCommand
	if !decode(w, r, &in) {
		return
	}
	ok := in.ProfileID.ValidateV7() == nil && in.PriceBookID.ValidateV7() == nil && len(in.Properties) >= 1 && len(in.Properties) <= 50 && in.TermMonths >= 1 && in.TermMonths <= 60 && len(in.Addons) <= 20
	if _, e := time.Parse(time.DateOnly, in.BillingStart); e != nil {
		ok = false
	}
	seen := map[ids.ID]bool{}
	for _, p := range in.Properties {
		ok = ok && !seen[p.PropertyID] && slices.Contains(managerCategories, p.PropertyCategory) && managerRegionRE.MatchString(p.RegionCode)
		seen[p.PropertyID] = true
	}
	if !ok {
		reply(w, r, 0, nil, apperrors.InvalidRequest("Profile, price book, 1-50 distinct properties with category and ISO 3166-2 region, billing start and a 1-60 month term are required."))
		return
	}
	pm, e := h.managersAPI()
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var t tenant
	scope := make([]manager.ScopeItem, 0, len(in.Properties))
	for _, p := range in.Properties {
		if t, _, e = h.authorize(r.Context(), h.Auth.Service.Pool, "managers:write", "PROPERTY", p.PropertyID, false); e != nil {
			reply(w, r, 0, nil, e)
			return
		}
	}
	key, e := managerKey(r, t, "manager-quote")
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	e = pgx.BeginTxFunc(r.Context(), h.Auth.Service.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		for _, p := range in.Properties {
			item, e := managerAttest(r.Context(), tx, t.Organisation, p)
			if e != nil {
				return e
			}
			scope = append(scope, item)
		}
		return nil
	})
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	q, e := pm.CreateQuote(r.Context(), manager.QuoteRequest{ProfileID: in.ProfileID, PriceBookID: in.PriceBookID, ExpectedPriceBookVersionID: in.ExpectedPriceBookVersionID, Scope: scope, Addons: in.Addons, BillingStart: in.BillingStart, TermMonths: in.TermMonths}, key)
	if e != nil {
		reply(w, r, 0, nil, managerError(e))
		return
	}
	reply(w, r, 201, managerView(q.Raw), nil)
}

// managerQuoteGet reads a quote this organisation requested.
func (h *Handler) managerQuoteGet(w http.ResponseWriter, r *http.Request) {
	id, e := managerPathID(r)
	var pm manager.API
	if e == nil {
		pm, e = h.managersAPI()
	}
	var q manager.Quote
	if e == nil {
		q, e = pm.GetQuote(r.Context(), id)
		e = managerError(e)
	}
	if e == nil {
		_, e = h.managerScope(r.Context(), "managers:read", q.Scope, false)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 200, managerView(q.Raw), nil)
}

// managerAppointmentCreate requests the appointment at a locked quote; the
// organisation consents to the quoted price and manager capacity is held.
func (h *Handler) managerAppointmentCreate(w http.ResponseWriter, r *http.Request) {
	var in ManagerAppointmentCommand
	if !decode(w, r, &in) {
		return
	}
	if in.QuoteID.ValidateV7() != nil {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A quote identifier is required."))
		return
	}
	pm, e := h.managersAPI()
	var q manager.Quote
	if e == nil {
		q, e = pm.GetQuote(r.Context(), in.QuoteID)
		e = managerError(e)
	}
	var t tenant
	if e == nil {
		t, e = h.managerScope(r.Context(), "managers:write", q.Scope, false)
	}
	var key string
	if e == nil {
		key, e = managerKey(r, t, "manager-appointment")
	}
	var a manager.Appointment
	if e == nil {
		a, e = pm.CreateAppointment(r.Context(), in.QuoteID, key)
		e = managerError(e)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 201, managerView(a.Raw), nil)
}

func (h *Handler) managerAppointment(ctx context.Context, id ids.ID, capability string, mfa bool) (tenant, manager.Appointment, error) {
	pm, e := h.managersAPI()
	if e != nil {
		return tenant{}, manager.Appointment{}, e
	}
	a, e := pm.GetAppointment(ctx, id)
	if e != nil {
		return tenant{}, a, managerError(e)
	}
	if a.Quote == nil {
		return tenant{}, a, apperrors.Unavailable("property-manager-service did not return the appointment scope.")
	}
	t, e := h.managerScope(ctx, capability, a.Quote.Scope, mfa)
	return t, a, e
}

// managerAppointmentGet reads an appointment this organisation requested.
func (h *Handler) managerAppointmentGet(w http.ResponseWriter, r *http.Request) {
	id, e := managerPathID(r)
	var a manager.Appointment
	if e == nil {
		_, a, e = h.managerAppointment(r.Context(), id, "managers:read", false)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 200, managerView(a.Raw), nil)
}

// managerAppointmentCancel cancels before activation; held capacity is released.
func (h *Handler) managerAppointmentCancel(w http.ResponseWriter, r *http.Request) {
	var in ManagerAppointmentCancel
	if !decode(w, r, &in) {
		return
	}
	if !validStaffReason(in.Reason) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A reason is required."))
		return
	}
	id, e := managerPathID(r)
	var t tenant
	if e == nil {
		t, _, e = h.managerAppointment(r.Context(), id, "managers:write", false)
	}
	var key string
	if e == nil {
		key, e = managerKey(r, t, "manager-appointment-cancel")
	}
	var a manager.Appointment
	if e == nil {
		a, e = h.Managers.CancelAppointment(r.Context(), id, in.Reason, key)
		e = managerError(e)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 200, managerView(a.Raw), nil)
}

func (h *Handler) managerAgreement(ctx context.Context, id ids.ID, capability string, mfa bool) (tenant, manager.Agreement, manager.Appointment, error) {
	pm, e := h.managersAPI()
	if e != nil {
		return tenant{}, manager.Agreement{}, manager.Appointment{}, e
	}
	g, e := pm.GetAgreement(ctx, id)
	if e != nil {
		return tenant{}, g, manager.Appointment{}, managerError(e)
	}
	t, a, e := h.managerAppointment(ctx, g.AppointmentID, capability, mfa)
	return t, g, a, e
}

// managerAgreementGet reads an agreement (terms, digest, acceptances).
func (h *Handler) managerAgreementGet(w http.ResponseWriter, r *http.Request) {
	id, e := managerPathID(r)
	var g manager.Agreement
	if e == nil {
		_, g, _, e = h.managerAgreement(r.Context(), id, "managers:read", false)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	reply(w, r, 200, managerView(g.Raw), nil)
}

type managerAgreementTerms struct {
	Service struct {
		Name        string `json:"name"`
		ServiceCode string `json:"service_code"`
	} `json:"service"`
}

// managerAgreementAccept accepts the exact agreement version after the
// organisation's own authorization (managers:write with recent MFA on every
// property). Once the agreement is signed by both parties it creates one
// PROPOSED manager_assignment per property naming the manager account, linked
// to the agreement for binding.
func (h *Handler) managerAgreementAccept(w http.ResponseWriter, r *http.Request) {
	var in ManagerAgreementAccept
	if !decode(w, r, &in) {
		return
	}
	if !managerDigestRE.MatchString(in.Digest) || len(in.Capabilities) > len(managerDelegableCapabilities) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("The agreement digest is required."))
		return
	}
	id, e := managerPathID(r)
	var t tenant
	var g manager.Agreement
	var a manager.Appointment
	if e == nil {
		t, g, a, e = h.managerAgreement(r.Context(), id, "managers:write", true)
	}
	var key string
	if e == nil {
		key, e = managerKey(r, t, "manager-agreement")
	}
	if e == nil {
		g, e = h.Managers.AcceptAgreement(r.Context(), id, in.Digest, key)
		e = managerError(e)
	}
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	first := a.Quote.Scope[0].PropertyID
	h.execute(w, r, "managers:agreement:"+id.String(), in, "managers:write", "PROPERTY", first, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		out := ManagerAgreementAccepted{Agreement: managerView(g.Raw), Assignments: []ids.ID{}}
		if g.State != "SIGNED" && g.State != "ACTIVE" {
			return 200, out, nil
		}
		created, e := h.managerAssignmentsFromAgreement(ctx, tx, g, a, in.Capabilities)
		out.Assignments = created
		return 200, out, e
	})
}

func (h *Handler) managerAssignmentsFromAgreement(ctx context.Context, tx pgx.Tx, g manager.Agreement, a manager.Appointment, narrow []string) ([]ids.ID, error) {
	if g.ManagerAccountID == nil {
		return nil, apperrors.Unavailable("property-manager-service did not name the manager account.")
	}
	var terms managerAgreementTerms
	_ = json.Unmarshal(g.Terms, &terms)
	caps := managerServiceCapabilities[terms.Service.ServiceCode]
	if len(caps) == 0 {
		return nil, apperrors.Unprocessable("UNSUPPORTED_SERVICE", "The agreed service cannot be delegated by a manager assignment.")
	}
	if len(narrow) > 0 {
		for _, c := range narrow {
			if !slices.Contains(caps, c) {
				return nil, apperrors.PermissionDenied("Capability " + c + " is not part of the agreed service.")
			}
		}
		caps = narrow
	}
	starts, e1 := time.Parse(time.DateOnly, g.StartsOn)
	ends, e2 := time.Parse(time.DateOnly, g.EndsOn)
	if e1 != nil || e2 != nil {
		return nil, apperrors.Unavailable("The agreement dates are unreadable.")
	}
	kind := "PROPERTY_MANAGER"
	if g.FirmID != nil {
		kind = "MANAGEMENT_COMPANY"
	}
	title := "Property manager: " + terms.Service.Name
	if len(terms.Service.Name) < 1 || len(title) > 200 {
		title = "Property manager appointment"
	}
	d := opsDomains["manager_assignment"]
	out := []ids.ID{}
	for _, it := range a.Quote.Scope {
		t, _, e := h.authorize(ctx, tx, "managers:write", "PROPERTY", it.PropertyID, true)
		if e != nil {
			return nil, e
		}
		var existing ids.ID
		e = tx.QueryRow(ctx, `SELECT assignment_id FROM manager_agreement_links WHERE organisation_id=$1 AND pm_agreement_id=$2 AND property_id=$3`, t.Organisation, g.ID, it.PropertyID).Scan(&existing)
		if e == nil {
			out = append(out, existing)
			continue
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return nil, e
		}
		capList := make([]any, len(caps))
		for i, c := range caps {
			capList[i] = c
		}
		attrs := map[string]any{"capabilities": capList, "mandate_reference": g.ID.String(), "pm_agreement_id": g.ID.String(), "pm_appointment_id": a.ID.String(), "pm_agreement_digest": g.Digest}
		property := it.PropertyID
		rec := OpsRecord{ID: ids.New(), ScopeKind: "PROPERTY", ScopeID: property, PropertyID: &property, Kind: kind, State: d.Initial, Title: title,
			CounterpartyReference: PartnerReference(platform.PropertyManagerService, *g.ManagerAccountID), ExternalReference: "property-manager-service:agreement:" + g.ID.String(),
			StartsAt: &starts, EndsAt: &ends, Attributes: marshalCommercial(attrs)}
		if hook := opsHooks[d.Key]; hook != nil {
			if e = hook(ctx, tx, h, t, d, &rec, "create", &OpsRecordTransition{Attributes: attrs}); e != nil {
				return nil, e
			}
		}
		if _, e = tx.Exec(ctx, `INSERT INTO `+d.Table+`(id,organisation_id,scope_kind,scope_id,property_id,kind,state,title,counterparty_reference,external_reference,starts_at,ends_at,attributes,evidence_refs,last_actor_id,created_by) VALUES($1,$2,'PROPERTY',$3,$3,$4,$5,$6,$7,$8,$9,$10,$11,'[]',$12,$12)`,
			rec.ID, t.Organisation, property, kind, d.Initial, title, rec.CounterpartyReference, rec.ExternalReference, starts, ends, rec.Attributes, t.Account); e != nil {
			return nil, e
		}
		if _, e = tx.Exec(ctx, `INSERT INTO manager_agreement_links(id,organisation_id,pm_agreement_id,pm_appointment_id,pm_quote_id,property_id,assignment_id,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			ids.New(), t.Organisation, g.ID, a.ID, a.QuoteID, property, rec.ID, t.Account); e != nil {
			return nil, e
		}
		created, e := opsGet[OpsRecord](ctx, tx, d.Table, t.Organisation, rec.ID)
		if e != nil {
			return nil, e
		}
		if e = h.opsDomainCommit(ctx, tx, t, d, created, "CREATED", "", "Appointed through property-manager-service agreement "+g.ID.String()); e != nil {
			return nil, e
		}
		out = append(out, rec.ID)
	}
	return out, nil
}

// managerBindStatus is the PM binding status for a manager_assignment state
// ("" when the state is not bound: later states reach property-manager-service
// through the manager.assignment.updated.v1 projection).
func managerBindStatus(state string) string {
	switch state {
	case "PROPOSED":
		return "PROPOSED"
	case "ACTIVE", "EXPIRING":
		return "ACTIVE"
	}
	return ""
}

// ProcessManagerBindings binds manager_assignment records created from a PM
// agreement back to property-manager-service whenever their bindable status
// differs from the one last recorded there, retrying with backoff.
func (h *Handler) ProcessManagerBindings(ctx context.Context, limit int) error {
	if h.Managers == nil {
		return nil
	}
	rows, e := h.Auth.Service.Pool.Query(ctx, `SELECT l.id,l.organisation_id,l.pm_agreement_id,l.property_id,l.assignment_id,l.created_by,r.state,r.version,l.bind_attempts
		FROM manager_agreement_links l JOIN manager_assignment_refs r ON r.organisation_id=l.organisation_id AND r.id=l.assignment_id
		WHERE l.next_attempt_at<=now() AND (CASE WHEN r.state='PROPOSED' THEN 'PROPOSED' WHEN r.state IN ('ACTIVE','EXPIRING') THEN 'ACTIVE' END) IS DISTINCT FROM coalesce(l.bound_state,'')
		  AND r.state IN ('PROPOSED','ACTIVE','EXPIRING') ORDER BY l.next_attempt_at,l.id LIMIT $1`, limit)
	if e != nil {
		return e
	}
	type due struct {
		link, org, agreement, property, assignment, actor ids.ID
		state                                             string
		version                                           int64
		attempts                                          int
	}
	var batch []due
	for rows.Next() {
		var d due
		if e = rows.Scan(&d.link, &d.org, &d.agreement, &d.property, &d.assignment, &d.actor, &d.state, &d.version, &d.attempts); e != nil {
			rows.Close()
			return e
		}
		batch = append(batch, d)
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	for _, d := range batch {
		status := managerBindStatus(d.state)
		call := requestcontext.WithOrganization(ctx, d.org)
		call = requestcontext.WithActor(call, requestcontext.Actor{Domain: string(platform.DomainBusinessOperations), ID: d.actor})
		version := int(d.version)
		if version < 1 {
			version = 1
		}
		_, err := h.Managers.Bind(call, d.agreement, manager.Binding{SourceAssignmentID: d.assignment, PropertyID: d.property, PermissionVersion: version, Status: status}, "business-bind:"+d.link.String()+":"+status)
		if err != nil {
			backoff := time.Duration(1<<min(d.attempts, 12)) * 10 * time.Second
			if backoff > time.Hour {
				backoff = time.Hour
			}
			msg := err.Error()
			if len(msg) > 300 {
				msg = msg[:300]
			}
			if _, e = h.Auth.Service.Pool.Exec(ctx, `UPDATE manager_agreement_links SET bind_attempts=bind_attempts+1,last_error=$2,next_attempt_at=now()+make_interval(secs=>$3) WHERE id=$1`, d.link, msg, backoff.Seconds()); e != nil {
				return e
			}
			continue
		}
		if _, e = h.Auth.Service.Pool.Exec(ctx, `UPDATE manager_agreement_links SET bound_state=$2,bind_attempts=0,last_error='',bound_at=now() WHERE id=$1`, d.link, status); e != nil {
			return e
		}
	}
	return nil
}
