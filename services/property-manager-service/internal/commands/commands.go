// Package commands is the PM-05 delegated-command pipeline (spec §§8, 17,
// 22): typed actions a manager (or firm staff member) performs on a property
// under a source mandate. PM checks its side — the actor's account, the firm
// staff effective scope (owner mandate ∩ firm role ∩ staff grant), the mandate
// projection's state and capability, the action's required fields and, when
// the action needs one, a source approval for the exact digest — and then
// sends a signed command to the source (Individual Owner or Business). The
// source re-authorizes in its own transaction and commits or rejects. A
// command whose outcome is not known is never assumed: it waits in
// UNKNOWN_PENDING_READBACK and is read back by command id (the source keeps
// a receipt per command id, so a resend never applies twice).
package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/pagination"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const tag = "07 Delegated Commands"

// Module is the delegated-command bounded context.
type Module struct {
	visitorKeys []visitorKey
	supply      supplyClient
	rt          *domainkit.Runtime
	// stepUp checks a recent step-up on the actor's session (high-risk
	// actions carry mfa=true in the registry).
	stepUp func(context.Context) error
}

// New builds the module; stepUp is identity's step-up check.
func New(rt *domainkit.Runtime, stepUp func(context.Context) error) *Module {
	return &Module{rt: rt, stepUp: stepUp, visitorKeys: loadVisitorKeys(config.New())}
}

// requireStepUp enforces a recent step-up for high-risk actions.
func (m *Module) requireStepUp(ctx context.Context, a Action, source string, payload map[string]any) error {
	if !a.NeedsStepUp(source, payload) {
		return nil
	}
	if m.stepUp == nil {
		return apperrors.Unavailable("Step-up is not configured.")
	}
	return m.stepUp(ctx)
}

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	a := func(method, path string, status int, req any, h http.HandlerFunc, summary string, q ...api.Param) api.Route {
		if IsPropertyList(path) {
			q = append(q, api.Param{Name: "cursor", Description: "Continue the same property list using the previous page cursor. Excludes room choices."}, api.Param{Name: "limit", Description: "Page size from 1 to 100. Excludes room choices."})
		}
		return api.Route{Method: method, Path: path, Audience: api.Actor, Tag: tag, Status: status, Req: req, Handler: h, Summary: summary, Query: q}
	}
	g, p := http.MethodGet, http.MethodPost
	return []api.Route{
		a(p, "/mandates/{id}/purchase-requests", 201, supplyInput{}, m.requestSupply(domainkit.ManagedPurchase), "Submit an approved purchase requisition for a published product and exact quantity."),
		a(p, "/mandates/{id}/service-bookings", 201, supplyInput{}, m.requestSupply(domainkit.ManagedService), "Request a scoped service subject to source approval. No property entry is granted."),
		a(p, "/mandates/{id}/rental-requests", 201, supplyInput{}, m.requestSupply(domainkit.ManagedRental), "Request approved equipment and a rental interval."),
		a(p, "/mandates/{id}/returns", 201, supplyInput{}, m.requestSupply(domainkit.ManagedReturn), "Request a return against an approved purchase or rental."),
		a(g, "/mandates/{id}/supply-commands/{command_id}/feedback", 200, nil, m.supplyFeedback, "Read current booked report and your feedback receipts with a fresh mandate and step-up."),
		a(p, "/mandates/{id}/supply-commands/{command_id}/feedback", 202, domainkit.SupplyFeedbackInput{}, m.supplyFeedback, "Submit service feedback, a complaint or an appeal under the original active mandate."),
		a(g, "/mandates/{id}/supply-commands/{command_id}", 200, nil, m.getSupply, "Read the exact source command and supplier dispatch receipt."),
		a(g, "/orders", 200, nil, m.listSupply(domainkit.ManagedPurchase), "My purchase and service commands and last supplier responses.", api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}),
		a(g, "/rentals", 200, nil, m.listSupply(domainkit.ManagedRental), "My equipment requests under a current mandate.", api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}),
		a(g, "/supply-handovers", 200, nil, m.sourceList("supply-handovers", firms.CapMaintenance), "Read source-approved residual status under a replacement mandate.", api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}),
		a(g, "/warranties", 200, nil, m.listSupply(domainkit.ManagedReturn), "My return and warranty requests under a current mandate.", api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}),
		a(g, "/delegated-actions", 200, nil, m.listActions, "The typed delegated-action registry: firm and source capabilities, required fields, MFA, approval and amount rules per action. Supply both mandate selectors for current scoped actions.", api.Param{Name: "mandate_source"}, api.Param{Name: "mandate_id"}),
		a(p, "/delegated-commands", 201, commandInput{}, m.create, "Perform a typed action under a mandate. PM checks the actor, firm staff scope, mandate state and capability; the source re-authorizes and commits or rejects. Header Idempotency-Key = command key."),
		a(g, "/delegated-commands", 200, nil, m.list, "The actor's delegated commands, newest first. Filter by original command key for recovery, or supply both mandate selectors for property history. Supply key_id with the OWNER mandate for custody decisions. Use workspace PERSONAL or firm_id. SUMMARY excludes details. Details are redacted when authority lapses.", api.Param{Name: "workspace"}, api.Param{Name: "firm_id"}, api.Param{Name: "outcome"}, api.Param{Name: "action"}, api.Param{Name: "view"}, api.Param{Name: "limit"}, api.Param{Name: "offset"}, api.Param{Name: "key_id"}, api.Param{Name: "command_key"}, api.Param{Name: "mandate_source"}, api.Param{Name: "mandate_id"}),
		a(g, "/delegated-commands/{command_id}", 200, nil, m.get, "One command; an unknown outcome is read back from the source first."),
		a(p, "/approval-requests", 201, approvalInput{}, m.createApproval, "Ask the source owner/organisation to approve an exact action (digest-bound); later commands cite it."),
		a(g, "/approval-requests", 200, nil, m.listApprovals, "The actor's approval requests with their last known source state (the single read refreshes it live).",
			api.Param{Name: "mandate_id"}, api.Param{Name: "state"}),
		a(g, "/approval-requests/{approval_request_id}", 200, nil, m.getApproval, "An approval request, read back live from the source."),
		a(p, "/approval-requests/{approval_request_id}/cancel", 200, cancelInput{}, m.cancelApproval, "Withdraw a pending approval request: the source records the withdrawal first; a decided request cannot be withdrawn."),
		a(g, "/listings", 200, nil, m.sourceList("listings", firms.CapListing), "Listings of a managed property, read live from the source under its own policy (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "status"}, api.Param{Name: "listing_id"}),
		a(g, "/viewings", 200, nil, m.sourceList("viewings", firms.CapViewing), "Viewings of a managed property, read live from the source under its own policy (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "status"}, api.Param{Name: "listing_id"}),
		a(g, "/applications", 200, nil, m.sourceList("applications", firms.CapTenancy), "Applications of a managed property, read live from the source under its own policy (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "status"}, api.Param{Name: "listing_id"}),
		a(g, "/tenancies", 200, nil, m.sourceList("tenancies", firms.CapTenancy), "Tenancies of a managed property, read live from the source under its own policy (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "status"}, api.Param{Name: "listing_id"}),
		a(g, "/professional-appointments", 200, nil, m.ownerOnlyList("professional-appointments", firms.CapMaintenance), "Professional appointments on a managed owner property, read live from the owner under its professionals capability (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}),
		a(g, "/property-controls", 200, nil, m.controls, "Access and owner-recorded insurance choices. Requires a fresh owner mandate, staff inspection scope and access.grant, access.revoke or property.edit. Excludes contact details, secrets and files.", api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "control", Required: true}),
		a(g, "/commercial", 200, nil, m.ownerOnlyList("commercial", firms.CapListing), "Commercial terms and letters of intent on a managed owner property, without applicant identities, read live (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "section", Description: "TERMS by default. BUDGETS requires service charge authority and staff tenancy scope."}),
		a(g, "/land", 200, nil, m.ownerOnlyList("land", firms.CapInspection), "Land terms of a managed owner property, read live (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}),
		a(g, "/sales", 200, nil, m.ownerOnlyList("sales", firms.CapListing), "Sale transactions of a managed owner property, without buyer identities, read live; sale authority stays the owner's (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "section", Description: "SALES by default or OFFERS for delegated, redacted offer review."}),
		a(g, "/reservations", 200, nil, m.sourceList("reservations", firms.CapShortlet), "Reservations read live from Owner (shortlet.bookings) or Business (pms or reservations). Owner stays include dates, guest count and booking version without guest identity.",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "room_view", Description: "Optional Business room inventory or assignment options."}, api.Param{Name: "reservation_id", Description: "Required for OPTIONS only."}),
		a(g, "/guest-requests", 200, nil, m.businessOnlyList("guest-requests", firms.CapShortlet), "Guest requests of a managed Business hospitality property, read live from Business (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}),
		a(g, "/night-audits", 200, nil, m.businessOnlyList("night-audits", firms.CapShortlet), "Night-audit snapshots of a managed Business hotel, read live from Business (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}),
		a(g, "/housekeeping-tasks", 200, nil, m.businessOnlyList("housekeeping", firms.CapShortlet), "Housekeeping and turnover tasks of a managed Business hospitality property, read live from Business (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}),
		a(g, "/rent-obligations", 200, nil, m.sourceList("rent-obligations", firms.CapTenancy), "Rent obligations of a managed property with the payment state the source read back from payment-service (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "status"}),
		a(g, "/deposit-obligations", 200, nil, m.sourceList("deposit-obligations", firms.CapTenancy), "Deposits of a managed property with the payment state the source read back from payment-service (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "status"}),
		a(g, "/maintenance", 200, nil, m.sourceList("maintenance", firms.CapMaintenance), "Maintenance requests of a managed property, read live from the source under its own policy (no PM copy).",
			api.Param{Name: "mandate_source", Required: true}, api.Param{Name: "mandate_id", Required: true}, api.Param{Name: "status"}, api.Param{Name: "record_kind", Description: "REQUEST by default. WORK_ORDER reads Business work orders for quotes and fulfilment."}),
		a(g, "/owner-mandates/{id}/authorization", 200, nil, m.ownerAuthorization, "Live Individual Owner capability decision for an owner mandate (advisory: the source re-checks at commit).",
			api.Param{Name: "capability", Description: "Owner capability, e.g. maintenance.request.", Required: true}),
	}
}

// Events declares the event types the module produces.
func (m *Module) Events() []api.Event {
	return []api.Event{{Type: "property_manager.command.updated.v1", Aggregate: "delegated_command", Payload: map[string]any{"command_id": api.UUID, "mandate_source": api.Enum("OWNER", "BUSINESS"),
		"mandate_id": api.UUID, "source_assignment_id": api.UUID, "action": api.Str, "state": api.Enum("RECEIVED", "SENT", "COMMITTED", "DENIED", "CONFLICT", "UNKNOWN_PENDING_READBACK"), "reason_code": api.Str},
		Required: []string{"command_id", "mandate_source", "mandate_id", "action", "state"}}}
}

const FreshFor = 24 * time.Hour

func (m *Module) listActions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if !q.Has("mandate_id") && !q.Has("mandate_source") {
		domainkit.Data(w, http.StatusOK, map[string]any{"items": Registry})
		return
	}
	id, err := ids.ParseV7(q.Get("mandate_id"))
	source := q.Get("mandate_source")
	if err != nil || (source != "OWNER" && source != "BUSINESS") {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Supply OWNER or BUSINESS with its canonical mandate_id."))
		return
	}
	// Resolve each distinct staff capability once. Never infer staff scope from the source grant alone.
	allowed := map[string]Mandate{}
	out := []Action{}
	resolve := func(firm string) (Mandate, error) {
		if md, known := allowed[firm]; known {
			return md, nil
		}
		md, err := m.resolve(r.Context(), m.rt.Pool, source, id, firm)
		if err != nil {
			if apperrors.From(err).Status != http.StatusForbidden {
				return Mandate{}, err
			}
			md = Mandate{}
		}
		allowed[firm] = md
		return md, nil
	}
	views := []string{}
	for _, view := range recordScopes {
		caps := view.owner
		if source == "BUSINESS" {
			caps = view.business
		}
		if caps == "" {
			continue
		}
		md, err := resolve(view.firm)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if !md.Live || m.rt.Now().Sub(md.SyncedAt) > FreshFor {
			continue
		}
		for _, c := range strings.Fields(caps) {
			if slices.Contains(md.Capabilities, c) {
				views = append(views, view.path)
				break
			}
		}
	}
	for _, a := range Registry {
		cap := a.SourceCapability(source)
		if cap == "" || !a.DirectCommand(source) {
			continue
		}
		md, err := resolve(a.FirmCapability)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if source == "OWNER" && (a.Key == "MAINTENANCE_COMPLETE" || a.Key == "MAINTENANCE_REWORK") && !slices.Contains(md.Capabilities, "maintenance.approve") {
			continue
		}
		if md.Live && m.rt.Now().Sub(md.SyncedAt) <= FreshFor && slices.Contains(md.Capabilities, cap) {
			out = append(out, a)
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "record_views": views})
}

// Scoped read hints are independent of actions. In particular rent.view
// never grants a tenancy edit. The record endpoints still recheck the firm
// grant and ask the source to authorize the actual read.
type recordScope struct{ path, firm, owner, business string }

var recordScopes = []recordScope{
	{"listings", firms.CapListing, "listing.manage", "content:write listings:read"},
	{"viewings", firms.CapViewing, "viewings.manage", "leads:write"},
	{"applications", firms.CapTenancy, "applications.review", "residential:write"},
	{"tenancies", firms.CapTenancy, "tenancy.manage", "residential:write"},
	{"rent-obligations", firms.CapTenancy, "rent.view", "residential:write"},
	{"deposit-obligations", firms.CapTenancy, "rent.view", "residential:write"},
	{"maintenance", firms.CapMaintenance, "maintenance.request", "maintenance:write"},
	{"supply-handovers", firms.CapMaintenance, "maintenance.approve", "maintenance:write"},
	{"land", firms.CapInspection, "property.view", ""},
	{"commercial", firms.CapListing, "property.view", ""},
	{"sales", firms.CapListing, "property.view", ""},
	{"professional-appointments", firms.CapMaintenance, "professionals.appoint", ""},
	{"reservations", firms.CapShortlet, "shortlet.bookings", "pms:read pms:write reservations:write"},
	{"guest-requests", firms.CapShortlet, "", "inbox:reply pms:write"},
	{"housekeeping-tasks", firms.CapShortlet, "", "housekeeping:write"},
	{"night-audits", firms.CapShortlet, "", "pms:write"},
}

// ---- mandate resolution ----

// Mandate is a resolved mandate projection the actor may act on.
type Mandate struct {
	// ProjectionVersion prevents a late source reply from refreshing a newer event.
	ProjectionVersion int64
	Source            string
	ID                ids.ID
	AssignmentID      ids.ID
	OrganisationID    *ids.ID
	PropertyID        ids.ID
	Capabilities      []string
	ManagerAccountID  ids.ID
	FirmID            *ids.ID
	PermissionVersion *int64
	MembershipVersion *int64
	// Live reports the projection is ACTIVE/EXPIRING and in term;
	// NotLiveReason explains why not.
	Live          bool
	NotLiveReason string
	// SyncedAt is when PM last heard from or verified the source.
	SyncedAt time.Time
}

// resolve loads the mandate projection and checks the actor may act on it:
// the manager named on it, or a live member of the firm holding it whose
// effective scope includes the firm capability.
func (m *Module) resolve(ctx context.Context, q Querier, source string, id ids.ID, firmCap string) (Mandate, error) {
	return ResolveMandate(ctx, m.rt, q, source, id, firmCap)
}

// Querier is the read access ResolveMandate needs.
type Querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// ResolveMandate loads a mandate projection and checks the actor may act on
// it: the manager named on it, or a live member of the firm holding it whose
// effective scope includes firmCap (firm role ∩ scope grant ∩ firm-held
// mandate). Hidden mandates are reported as not found.
func ResolveMandate(ctx context.Context, rt *domainkit.Runtime, q Querier, source string, id ids.ID, firmCap string) (Mandate, error) {
	md := Mandate{Source: source, ID: id}
	now := rt.Now()
	var ends *time.Time
	var err error
	switch source {
	case "OWNER":
		var status string
		var starts time.Time
		var pv int64
		err = q.QueryRow(ctx, `SELECT owner_assignment_id,property_id,capabilities,manager_account_id,firm_id,permission_version,owner_status,starts_at,ends_at,greatest(updated_at,coalesce(last_verified_at,updated_at)),version FROM owner_mandates WHERE id=$1`, id).
			Scan(&md.AssignmentID, &md.PropertyID, &md.Capabilities, &md.ManagerAccountID, &md.FirmID, &pv, &status, &starts, &ends, &md.SyncedAt, &md.ProjectionVersion)
		md.PermissionVersion = &pv
		md.Live = !now.Before(starts) && (status == "ACTIVE" || status == "EXPIRING") && ends != nil && now.Before(*ends)
		md.NotLiveReason = "The owner mandate is " + strings.ToLower(status) + " or out of term."
	case "BUSINESS":
		var org ids.ID
		var state, bstate string
		err = q.QueryRow(ctx, `SELECT business_assignment_id,organisation_id,property_id,capabilities,manager_account_id,firm_id,state,business_state,ends_at,greatest(updated_at,coalesce(last_verified_at,updated_at)),version FROM mandates WHERE id=$1`, id).
			Scan(&md.AssignmentID, &org, &md.PropertyID, &md.Capabilities, &md.ManagerAccountID, &md.FirmID, &state, &bstate, &ends, &md.SyncedAt, &md.ProjectionVersion)
		md.OrganisationID = &org
		md.Live = state == "ACTIVE" && (bstate == "ACTIVE" || bstate == "EXPIRING") && (ends == nil || now.Before(*ends))
		md.NotLiveReason = "The Business mandate is " + strings.ToLower(bstate) + " or out of term."
	default:
		return md, apperrors.InvalidRequest("mandate_source must be OWNER or BUSINESS.")
	}
	hidden := apperrors.NotFound("MANDATE_NOT_FOUND", "Mandate not found.")
	if errors.Is(err, pgx.ErrNoRows) {
		return md, hidden
	}
	if err != nil {
		return md, err
	}
	actor := domainkit.ActorID(ctx)
	if actor == md.ManagerAccountID && md.FirmID == nil {
		return md, nil
	}
	if md.FirmID == nil {
		return md, hidden
	}
	d, err := firms.Authorize(ctx, q, *md.FirmID, actor, firmCap, &firms.MandateRef{Source: source, ID: id}, now)
	if err != nil {
		return md, err
	}
	if !d.Allowed {
		if d.Reason == "NOT_A_MEMBER" || d.Reason == "MANDATE_NOT_HELD_BY_FIRM" {
			return md, hidden
		}
		return md, apperrors.PermissionDenied("Your firm scope does not allow " + firmCap + " on this mandate (" + d.Reason + ").")
	}
	md.MembershipVersion = &d.MembershipVersion
	return md, nil
}

// check applies the action's PM-side rules to a resolved mandate.
func check(a Action, md Mandate, payload map[string]any) error {
	capability := a.SourceCapability(md.Source)
	switch {
	case capability == "":
		return apperrors.Unprocessable("ACTION_NOT_SUPPORTED_BY_SOURCE", "A "+strings.ToLower(md.Source)+" source cannot delegate "+a.Key+".")
	case !md.Live:
		return apperrors.PermissionDenied(md.NotLiveReason)
	}
	granted := false
	for _, c := range md.Capabilities {
		granted = granted || c == capability
	}
	if !granted {
		return apperrors.PermissionDenied("The mandate does not grant " + capability + ".")
	}
	if md.Source == "OWNER" && a.Key == "TENANCY_MOVE_OUT" {
		switch payload["action"] {
		case "START", "SCHEDULE_INSPECTION", "COMPLETE_INSPECTION", "KEYS_RETURNED":
		case "COMPLETE":
			if _, ok := payload["return_to_market"].(bool); !ok || payload["version"] == nil || payload["move_out_version"] == nil {
				return apperrors.InvalidRequest("Choose a current tenancy, move-out and return-to-market decision.")
			}
		default:
			return apperrors.InvalidRequest("Choose a move-out step.")
		}
	}
	for _, fld := range a.Fields {
		if v, ok := payload[fld]; !ok || v == nil || v == "" {
			return apperrors.InvalidRequest(a.Key + " requires payload." + fld + ".")
		}
	}
	return nil
}

// ---- commands ----

// Command is a delegated command.
type Command struct {
	DetailsWithheld    bool            `json:"details_withheld,omitempty"`
	ID                 ids.ID          `json:"id"`
	CommandKey         string          `json:"command_key"`
	ActorAccountID     ids.ID          `json:"actor_account_id"`
	ManagerAccountID   ids.ID          `json:"manager_account_id"`
	FirmID             *ids.ID         `json:"firm_id"`
	MandateSource      string          `json:"mandate_source"`
	MandateID          ids.ID          `json:"mandate_id"`
	SourceAssignmentID ids.ID          `json:"source_assignment_id"`
	PropertyID         ids.ID          `json:"property_id"`
	Action             string          `json:"action"`
	SourceCapability   string          `json:"source_capability"`
	Payload            json.RawMessage `json:"payload"`
	Digest             string          `json:"digest"`
	ApprovalRequestID  *ids.ID         `json:"approval_request_id"`
	State              string          `json:"state"`
	ReasonCode         *string         `json:"reason_code"`
	Message            *string         `json:"message"`
	Result             json.RawMessage `json:"result"`
	Attempts           int             `json:"attempts"`
	CreatedAt          time.Time       `json:"created_at"`
	SettledAt          *time.Time      `json:"settled_at"`
	organisation       *ids.ID
	permissionVersion  *int64
	membershipVersion  *int64
}

const cmdCols = `id,command_key,actor_account_id,manager_account_id,firm_id,mandate_source,mandate_id,source_assignment_id,property_id,action,source_capability,payload,digest,
	approval_request_id,state,reason_code,message,result,attempts,created_at,settled_at,organisation_id,permission_version,membership_version`

func scanCommand(row pgx.Row) (Command, error) {
	var c Command
	err := row.Scan(&c.ID, &c.CommandKey, &c.ActorAccountID, &c.ManagerAccountID, &c.FirmID, &c.MandateSource, &c.MandateID, &c.SourceAssignmentID, &c.PropertyID, &c.Action,
		&c.SourceCapability, &c.Payload, &c.Digest, &c.ApprovalRequestID, &c.State, &c.ReasonCode, &c.Message, &c.Result, &c.Attempts, &c.CreatedAt, &c.SettledAt,
		&c.organisation, &c.permissionVersion, &c.membershipVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperrors.NotFound("COMMAND_NOT_FOUND", "Command not found.")
	}
	return c, err
}

type commandInput struct {
	MandateSource     string         `json:"mandate_source" schema:"required,enum=OWNER|BUSINESS"`
	MandateID         ids.ID         `json:"mandate_id" schema:"required"`
	Action            string         `json:"action" schema:"required"`
	Payload           map[string]any `json:"payload" schema:"required"`
	ApprovalRequestID *ids.ID        `json:"approval_request_id,omitempty"`
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := httpx.DecodeJSON(w, r, dst, 1<<20); err != nil {
		domainkit.Fail(w, r, err)
		return false
	}
	return true
}

// create records the command (idempotent on the actor's command key), sends
// it to the source and settles it.
func (m *Module) create(w http.ResponseWriter, r *http.Request) {
	var in commandInput
	if !decode(w, r, &in) {
		return
	}
	m.submit(w, r, in)
}
func (m *Module) submit(w http.ResponseWriter, r *http.Request, in commandInput) {
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > 128 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A bounded Idempotency-Key (the command key) is required."))
		return
	}
	ctx := r.Context()
	a, ok := Lookup(in.Action)
	if !ok {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Unknown action "+in.Action+"."))
		return
	}
	if a.Key == "REPORT_SUBMIT" {
		// Reports are property-manager-service records the source reads after
		// submission; there is nothing for the source to commit.
		domainkit.Fail(w, r, apperrors.Unprocessable("REPORT_SUBMIT_USES_REPORTS_API", "Submit a report with POST /reports/{report_id}/submit; the source then reads it."))
		return
	}
	if in.Payload == nil {
		in.Payload = map[string]any{}
	}
	if in.Action == "VIEWING_ATTEND" {
		for field := range in.Payload {
			if field != "viewing_id" && field != "access_code" && field != "version" {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Check the viewing and visitor code."))
				return
			}
		}
	}
	actor := domainkit.ActorID(ctx)
	if existing, err := scanCommand(m.rt.Pool.QueryRow(ctx, `SELECT `+cmdCols+` FROM delegated_commands WHERE actor_account_id=$1 AND command_key=$2`, actor, key)); err == nil {
		digest := Digest(existing.Action, existing.SourceAssignmentID, in.Payload)
		if existing.Action != in.Action || existing.MandateID != in.MandateID || existing.MandateSource != in.MandateSource || !m.matchesDigest(existing, digest) || domainkit.ManagedAction(in.Action) && (existing.ApprovalRequestID == nil || in.ApprovalRequestID == nil || *existing.ApprovalRequestID != *in.ApprovalRequestID) {
			domainkit.Fail(w, r, apperrors.Conflict("IDEMPOTENCY_KEY_REUSED", "This command key was used for a different command."))
			return
		}
		if domainkit.ManagedAction(in.Action) {
			if e := m.currentSupply(ctx, existing); e != nil {
				domainkit.Fail(w, r, e)
				return
			}
		}
		if !m.mayReadDetails(ctx, existing, receiptScopes{}) {
			existing = summaryReceipt(existing)
		}
		domainkit.Data(w, http.StatusOK, clientReceipt(existing))
		return
	}
	if domainkit.ManagedAction(in.Action) {
		if _, valid := domainkit.ParseManagedTerms(in.Action, in.Payload, m.rt.Now()); !valid {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Exact valid supply terms and a future deadline required."))
			return
		}
	}
	md, err := m.resolve(ctx, m.rt.Pool, in.MandateSource, in.MandateID, a.FirmCapability)
	if err == nil {
		if m.rt.Now().Sub(md.SyncedAt) > FreshFor {
			err = apperrors.Conflict("MANDATE_STALE", "Refresh mandate authority before submitting.")
		} else {
			err = check(a, md, in.Payload)
			if err == nil && a.Key == "ACCESS_KEY_TRANSFER" {
				err = m.checkCustody(ctx, md, in.Payload)
			}
		}
	}
	digest := Digest(a.Key, md.AssignmentID, in.Payload)
	if err == nil {
		err = m.requireStepUp(ctx, a, md.Source, in.Payload)
	}
	if err == nil && a.NeedsApproval(md.Source, in.Payload) {
		if in.ApprovalRequestID == nil {
			err = apperrors.Conflict("APPROVAL_REQUIRED", a.Key+" needs an approval request approved by the source for this exact action.")
		} else {
			var approvalDigest string
			e := m.rt.Pool.QueryRow(ctx, `SELECT digest FROM source_approval_refs WHERE id=$1 AND mandate_source=$2 AND mandate_id=$3 AND action=$4`, *in.ApprovalRequestID, md.Source, md.ID, a.Key).Scan(&approvalDigest)
			switch {
			case errors.Is(e, pgx.ErrNoRows):
				err = apperrors.NotFound("APPROVAL_NOT_FOUND", "Approval request not found for this mandate and action.")
			case e != nil:
				err = e
			case approvalDigest != digest:
				err = apperrors.Conflict("APPROVAL_DIGEST_MISMATCH", "The approval covers a different action or payload.")
			}
		}
	}
	if err == nil {
		err = m.shareEvidence(ctx, md.Source, in.Payload)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	raw, _ := json.Marshal(in.Payload)
	c := Command{ID: ids.New(), CommandKey: key, ActorAccountID: actor, ManagerAccountID: md.ManagerAccountID, FirmID: md.FirmID, MandateSource: md.Source, MandateID: md.ID,
		SourceAssignmentID: md.AssignmentID, PropertyID: md.PropertyID, Action: a.Key, SourceCapability: a.SourceCapability(md.Source), Payload: raw, Digest: digest,
		ApprovalRequestID: in.ApprovalRequestID, State: "RECEIVED", organisation: md.OrganisationID, permissionVersion: md.PermissionVersion, membershipVersion: md.MembershipVersion}
	c, err = m.protectVisitor(c)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if err = database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO delegated_commands(id,command_key,actor_account_id,manager_account_id,firm_id,membership_version,mandate_source,mandate_id,source_assignment_id,organisation_id,
				property_id,permission_version,action,source_capability,payload,digest,approval_request_id,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,'SENT')
			ON CONFLICT (actor_account_id,command_key) DO NOTHING`,
			c.ID, c.CommandKey, c.ActorAccountID, c.ManagerAccountID, c.FirmID, c.membershipVersion, c.MandateSource, c.MandateID, c.SourceAssignmentID, c.organisation,
			c.PropertyID, c.permissionVersion, c.Action, c.SourceCapability, []byte(c.Payload), c.Digest, c.ApprovalRequestID)
		if err == nil && tag.RowsAffected() == 0 {
			err = apperrors.Conflict("COMMAND_IN_PROGRESS", "A command with this key is being processed; read it back.")
		}
		return err
	}); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	c.State = "SENT"
	c, err = m.send(ctx, c)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if domainkit.ManagedAction(c.Action) && c.State == "COMMITTED" {
		if e := m.deliverSupply(ctx, c); e != nil {
			m.rt.Log.Warn("Supply dispatch awaits retry", "command_id", c.ID, "error", e)
		}
	}
	domainkit.Data(w, http.StatusCreated, clientReceipt(c))
}

// envelope is the signed command body sent to the source.
func (c Command) envelope() map[string]any {
	var payload map[string]any
	_ = json.Unmarshal(c.Payload, &payload)
	body := map[string]any{"command_id": c.ID, "assignment_id": c.SourceAssignmentID, "property_id": c.PropertyID, "action": c.Action, "capability": c.SourceCapability,
		"payload": payload, "digest": c.Digest, "performed_by": c.ActorAccountID, "account_id": c.ManagerAccountID}
	// The step-up was enforced when the command was accepted; the source
	// may rely on it for its own step-up rules.
	if a, ok := Lookup(c.Action); ok && a.NeedsStepUp(c.MandateSource, payload) {
		body["step_up"] = true
	}
	if c.ApprovalRequestID != nil {
		body["approval_request_id"] = c.ApprovalRequestID
	}
	if c.permissionVersion != nil {
		body["permission_version"] = *c.permissionVersion
	}
	if c.FirmID != nil {
		body["firm_id"], body["membership_version"] = c.FirmID, c.membershipVersion
	}
	return body
}

// callSource performs a signed call to the command's source.
func (m *Module) callSource(ctx context.Context, c Command, method, path, key string, body, out any) error {
	if c.MandateSource == "OWNER" {
		return m.rt.CallOwner(ctx, c.ManagerAccountID, method, path, key, body, out)
	}
	if method == http.MethodGet {
		// Business partner calls carry the organisation only; readbacks name
		// the manager account they are scoped to.
		path += "?account_id=" + c.ManagerAccountID.String()
	}
	return m.rt.CallBusiness(ctx, *c.organisation, method, path, key, body, out)
}

type sourceReceipt struct {
	CommandID ids.ID          `json:"command_id"`
	State     string          `json:"state"`
	Code      string          `json:"reason_code"`
	Message   string          `json:"message"`
	Result    json.RawMessage `json:"result"`
}

// send delivers the command and settles it from the source's answer.
func (m *Module) send(ctx context.Context, c Command) (Command, error) {
	var rc sourceReceipt
	forward, err := m.visitorForSource(c)
	if err != nil {
		return c, err
	}
	err = m.callSource(ctx, c, http.MethodPost, "/delegated-commands", "pm-command:"+c.ID.String(), forward.envelope(), &rc)
	return m.settle(ctx, c, "SEND", rc, err)
}

// settle records the outcome: committed, a source decision (denied or
// conflict, with its code) or an unknown outcome to be read back.
func (m *Module) settle(ctx context.Context, c Command, kind string, rc sourceReceipt, callErr error) (Command, error) {
	state, code, msg := "COMMITTED", "", ""
	var result json.RawMessage
	var ae *apperrors.Error
	switch {
	case callErr == nil && rc.CommandID != c.ID:
		// A response for another source operation cannot settle this command,
		// even when both operations concern the same assignment.
		state, code, msg = "UNKNOWN_PENDING_READBACK", "SOURCE_RECEIPT_MISMATCH", "The source receipt does not identify this command."
	case callErr == nil && rc.State == "COMMITTED":
		result = rc.Result
		if strings.HasPrefix(c.Action, "VIEWING_") {
			result = withoutVisitorCode(result)
		}
	case callErr == nil:
		state, code, msg = "UNKNOWN_PENDING_READBACK", "SOURCE_RECEIPT_"+rc.State, "The source has not settled the command yet."
	case errors.As(callErr, &ae) && ae.Status == http.StatusConflict && ae.Code == apperrors.CodeIdempotencyInProgress:
		state, code, msg = "UNKNOWN_PENDING_READBACK", ae.Code, "The source is still processing this command."
	case errors.As(callErr, &ae) && ae.Status >= 400 && ae.Status < 500 && ae.Status != http.StatusTooManyRequests && ae.Status != http.StatusRequestTimeout:
		state, code, msg = "DENIED", ae.Code, ae.Message
		if ae.Status == http.StatusConflict {
			state = "CONFLICT"
		}
	default:
		state, code, msg = "UNKNOWN_PENDING_READBACK", "SOURCE_UNAVAILABLE", "The source outcome is not known; it is read back by command id."
	}
	err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var next *time.Time
		if state == "UNKNOWN_PENDING_READBACK" {
			t := m.rt.Now().Add(min(time.Duration(1<<min(c.Attempts, 10))*15*time.Second, 30*time.Minute))
			next = &t
		}
		var codeRef, msgRef *string
		if code != "" {
			codeRef, msgRef = &code, &msg
		}
		var settled *time.Time
		if state != "UNKNOWN_PENDING_READBACK" {
			t := m.rt.Now()
			settled = &t
		}
		// Source replies and background readbacks can race. A late timeout
		// cannot reopen a settled command or repeat its side effects.
		updated, err := tx.Exec(ctx, `UPDATE delegated_commands SET state=$2,reason_code=$3,message=$4,result=coalesce($5,result),
             payload=CASE WHEN action='VIEWING_ATTEND' AND $7::timestamptz IS NOT NULL THEN payload-'access_code' ELSE payload END,attempts=attempts+1,next_readback_at=$6,settled_at=$7,updated_at=now() WHERE id=$1 AND state IN ('RECEIVED','SENT','UNKNOWN_PENDING_READBACK')`,
			c.ID, state, codeRef, msgRef, nullJSON(result), next, settled)
		if err != nil || updated.RowsAffected() == 0 {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO command_attempts(id,command_id,kind,outcome,code) VALUES($1,$2,$3,$4,$5)`, ids.New(), c.ID, kind, state, codeRef); err != nil {
			return err
		}
		if state == "COMMITTED" && c.ApprovalRequestID != nil {
			// The two sources consume these exact approvals in the transaction
			// that produced the committed receipt. A stale list must not invite reuse.
			if rule, ok := Lookup(c.Action); ok {
				var payload map[string]any
				_ = json.Unmarshal(c.Payload, &payload)
				if rule.NeedsApproval(c.MandateSource, payload) {
					if _, err := tx.Exec(ctx, `UPDATE source_approval_refs SET state='USED',source_state_at=now(),updated_at=now()
 WHERE id=$1 AND mandate_source=$2 AND mandate_id=$3 AND action=$4 AND digest=$5 AND source_assignment_id=$6 AND property_id=$7`, c.ApprovalRequestID, c.MandateSource, c.MandateID, c.Action, c.Digest, c.SourceAssignmentID, c.PropertyID); err != nil {
						return err
					}
				}
			}
		}
		if state == "COMMITTED" && domainkit.ManagedAction(c.Action) {
			if _, e := tx.Exec(ctx, "INSERT INTO manager_supply_dispatch(command_id,retry_at) VALUES($1,clock_timestamp()+interval '1 minute') ON CONFLICT DO NOTHING", c.ID); e != nil {
				return e
			}
		}
		ev, err := m.rt.Event(ctx, "property_manager.command.updated.v1", "delegated_command", c.ID, map[string]any{"command_id": c.ID, "mandate_source": c.MandateSource,
			"mandate_id": c.MandateID, "source_assignment_id": c.SourceAssignmentID, "action": c.Action, "state": state, "reason_code": code})
		if err != nil {
			return err
		}
		return m.rt.Commit(ctx, tx, domainkit.Change{Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "delegated_command." + strings.ToLower(state), TargetType: "delegated_command", TargetID: c.ID,
			Metadata: map[string]any{"action": c.Action, "mandate_source": c.MandateSource, "mandate_id": c.MandateID, "reason_code": code}}})
	})
	if err != nil {
		return c, err
	}
	return scanCommand(m.rt.Pool.QueryRow(ctx, `SELECT `+cmdCols+` FROM delegated_commands WHERE id=$1`, c.ID))
}

func nullJSON(raw json.RawMessage) any {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return []byte(raw)
}

// readback asks the source for the command's receipt; a source that never
// received it gets the same command again (its receipt makes that safe).
func (m *Module) readback(ctx context.Context, c Command) (Command, error) {
	// Migrate old pending codes on the first readback. The version check
	// prevents a pending copy from overwriting a concurrently settled row.
	if c.Action == "VIEWING_ATTEND" && len(m.visitorKeys) > 0 {
		var fields map[string]json.RawMessage
		if json.Unmarshal(c.Payload, &fields) == nil && fields["access_code"] != nil && fields["visitor_key_id"] == nil {
			next, err := m.protectVisitor(c)
			if err == nil {
				tag, err := m.rt.Pool.Exec(ctx, `UPDATE delegated_commands SET payload=$2,digest=$3 WHERE id=$1 AND digest=$4 AND state IN ('SENT','UNKNOWN_PENDING_READBACK')`, c.ID, []byte(next.Payload), next.Digest, c.Digest)
				if err != nil {
					return c, err
				}
				if tag.RowsAffected() == 0 {
					return scanCommand(m.rt.Pool.QueryRow(ctx, `SELECT `+cmdCols+` FROM delegated_commands WHERE id=$1`, c.ID))
				}
				c = next
			}
		}
	}
	var rc sourceReceipt
	err := m.callSource(ctx, c, http.MethodGet, "/delegated-commands/"+c.ID.String(), "", nil, &rc)
	var ae *apperrors.Error
	if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
		return m.send(ctx, c)
	}
	if err == nil && rc.CommandID == c.ID && (rc.State == "DENIED" || rc.State == "CONFLICT") {
		status := http.StatusForbidden
		if rc.State == "CONFLICT" {
			status = http.StatusConflict
		}
		err = &apperrors.Error{Status: status, Code: rc.Code, Message: rc.Message}
	}
	return m.settle(ctx, c, "READBACK", rc, err)
}

func (m *Module) own(ctx context.Context, id ids.ID) (Command, error) {
	return scanCommand(m.rt.Pool.QueryRow(ctx, `SELECT `+cmdCols+` FROM delegated_commands WHERE id=$1 AND actor_account_id=$2`, id, domainkit.ActorID(ctx)))
}

// A former assignee still needs an outcome to avoid repeating an operation.
// The original payload and source response require current property authority.
type receiptScope struct {
	source, capability string
	mandate            ids.ID
}
type receiptScopes map[receiptScope]Mandate

func (m *Module) mayReadDetails(ctx context.Context, c Command, cache receiptScopes) bool {
	action, ok := Lookup(c.Action)
	if !ok || c.ActorAccountID != domainkit.ActorID(ctx) {
		return false
	}
	k := receiptScope{c.MandateSource, action.FirmCapability, c.MandateID}
	md, ok := cache[k]
	if !ok {
		var err error
		md, err = m.resolve(ctx, m.rt.Pool, k.source, k.mandate, k.capability)
		if err != nil {
			md = Mandate{}
		}
		cache[k] = md
	}
	return md.Live && m.rt.Now().Sub(md.SyncedAt) <= FreshFor && md.AssignmentID == c.SourceAssignmentID && md.PropertyID == c.PropertyID && md.ManagerAccountID == c.ManagerAccountID &&
		(md.FirmID == nil && c.FirmID == nil || md.FirmID != nil && c.FirmID != nil && *md.FirmID == *c.FirmID) &&
		action.SourceCapability(md.Source) == c.SourceCapability && slices.Contains(md.Capabilities, c.SourceCapability)
}

// Viewing credentials belong to the visitor. Do not expose them (or the
// digest of a short code) in a receipt, including historical records.
func clientReceipt(c Command) Command {
	if strings.HasPrefix(c.Action, "VIEWING_") {
		c.Payload = withoutVisitorCode(c.Payload)
		c.Result = withoutVisitorCode(c.Result)
		if c.Action == "VIEWING_ATTEND" {
			c.Digest = ""
		}
	}
	return c
}

func withoutVisitorCode(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return nil
	}
	for k := range fields {
		if strings.EqualFold(k, "access_code") || strings.EqualFold(k, "visitor_key_id") {
			delete(fields, k)
		}
	}
	safe, _ := json.Marshal(fields)
	return safe
}

func summaryReceipt(c Command) Command {
	c.Payload, c.Result, c.Message = nil, nil, nil
	c.DetailsWithheld = true
	return c
}

func (m *Module) get(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "command_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical command_id is required."))
		return
	}
	c, err := m.own(r.Context(), id)
	if err == nil && !m.mayReadDetails(r.Context(), c, receiptScopes{}) {
		c = summaryReceipt(c)
	} else if err == nil && c.State == "UNKNOWN_PENDING_READBACK" {
		c, err = m.readback(r.Context(), c)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, clientReceipt(c))
}

func (m *Module) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset, err := api.PageBounds(q, 200)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	invalid := func() {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid workspace, action, view and outcome."))
	}
	for _, field := range []string{"view", "firm_id", "workspace", "action", "outcome", "command_key", "mandate_source", "mandate_id", "key_id"} {
		if q.Has(field) && (len(q[field]) != 1 || q.Get(field) == "") {
			invalid()
			return
		}
	}
	var firm *ids.ID
	if q.Has("firm_id") {
		id, e := ids.ParseV7(q.Get("firm_id"))
		if e != nil || q.Has("workspace") {
			invalid()
			return
		}
		firm = &id
	}
	action, outcome := q.Get("action"), q.Get("outcome")
	if _, ok := Lookup(action); action != "" && !ok {
		invalid()
		return
	}
	if q.Has("workspace") && q.Get("workspace") != "PERSONAL" || q.Has("view") && q.Get("view") != "SUMMARY" ||
		!slices.Contains([]string{"", "UNCERTAIN", "COMMITTED", "DENIED", "CONFLICT"}, outcome) {
		invalid()
		return
	}
	key := q.Get("command_key")
	if q.Has("command_key") && (key == "" || len(key) > 128) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A bounded command key is required."))
		return
	}
	source := q.Get("mandate_source")
	var mandate *ids.ID
	if q.Has("mandate_id") || q.Has("mandate_source") {
		id, err := ids.ParseV7(q.Get("mandate_id"))
		if err != nil || (source != "OWNER" && source != "BUSINESS") {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Supply OWNER or BUSINESS with its canonical mandate_id."))
			return
		}
		mandate = &id
	}
	var keyID *ids.ID
	if q.Has("key_id") {
		id, err := ids.ParseV7(q.Get("key_id"))
		if err != nil || source != "OWNER" || mandate == nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a key on an OWNER mandate."))
			return
		}
		if _, err = m.resolve(r.Context(), m.rt.Pool, source, *mandate, firms.CapInspection); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		keyID = &id
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+cmdCols+` FROM delegated_commands WHERE actor_account_id=$1 AND ($2::text='' OR command_key=$2) AND ($3::uuid IS NULL OR (mandate_id=$3 AND mandate_source=$4)) AND ($5::uuid IS NULL OR (action='ACCESS_KEY_TRANSFER' AND payload->>'key_id'=$5::uuid::text))
    AND ($6::uuid IS NULL OR firm_id=$6) AND (NOT $7::boolean OR firm_id IS NULL)
    AND ($8::text='' OR action=$8)
    AND ($9::text='' OR state=$9 OR ($9='UNCERTAIN' AND state IN ('RECEIVED','SENT','UNKNOWN_PENDING_READBACK')))
    ORDER BY created_at DESC,id DESC LIMIT $10 OFFSET $11`, domainkit.ActorID(r.Context()), key, mandate, source, keyID, firm, q.Has("workspace"), action, outcome, limit+1, offset)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Command{}
	for rows.Next() {
		c, err := scanCommand(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	cache := receiptScopes{}
	for i, c := range out {
		if q.Get("view") == "SUMMARY" || !m.mayReadDetails(r.Context(), c, cache) {
			out[i] = summaryReceipt(c)
		}
		out[i] = clientReceipt(out[i])
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "has_more": more})
}

// Sweep reads back commands whose outcome is unknown (worker).
func (m *Module) Sweep(ctx context.Context) error {
	rows, err := m.rt.Pool.Query(ctx, `SELECT `+cmdCols+` FROM delegated_commands WHERE state IN ('SENT','UNKNOWN_PENDING_READBACK') AND coalesce(next_readback_at,updated_at+interval '1 minute')<=now() ORDER BY next_readback_at LIMIT 50`)
	if err != nil {
		return err
	}
	var due []Command
	for rows.Next() {
		c, err := scanCommand(rows)
		if err != nil {
			rows.Close()
			return err
		}
		due = append(due, c)
	}
	rows.Close()
	for _, c := range due {
		if _, err := m.readback(ctx, c); err != nil {
			m.rt.Log.Warn("delegated command readback failed", "command_id", c.ID, "error", err)
		}
	}
	return m.sweepSupply(ctx)
}

// ---- approval requests ----

type approvalInput struct {
	MandateSource string         `json:"mandate_source" schema:"required,enum=OWNER|BUSINESS"`
	MandateID     ids.ID         `json:"mandate_id" schema:"required"`
	Action        string         `json:"action" schema:"required"`
	Payload       map[string]any `json:"payload" schema:"required"`
	AmountMinor   *int64         `json:"amount_minor,omitempty"`
	Currency      string         `json:"currency,omitempty" schema:"pattern=^[A-Z]{3}$"`
	Summary       string         `json:"summary" schema:"required,min=3,max=500"`
}

// Approval is an approval request reference with its live source state.
type Approval struct {
	ID            ids.ID          `json:"id"`
	MandateSource string          `json:"mandate_source"`
	MandateID     ids.ID          `json:"mandate_id"`
	Action        string          `json:"action"`
	Payload       json.RawMessage `json:"payload"`
	Digest        string          `json:"digest"`
	AmountMinor   *int64          `json:"amount_minor"`
	Currency      *string         `json:"currency"`
	Summary       string          `json:"summary"`
	State         string          `json:"state"`
	CreatedAt     time.Time       `json:"created_at"`
	property      ids.ID
	assignment    ids.ID
	manager       ids.ID
	organisation  *ids.ID
}

const approvalCols = `id,mandate_source,mandate_id,action,payload,digest,amount_minor,currency,summary,state,created_at,source_assignment_id,manager_account_id,organisation_id,property_id`

func scanApproval(row pgx.Row) (Approval, error) {
	var a Approval
	err := row.Scan(&a.ID, &a.MandateSource, &a.MandateID, &a.Action, &a.Payload, &a.Digest, &a.AmountMinor, &a.Currency, &a.Summary, &a.State, &a.CreatedAt, &a.assignment, &a.manager, &a.organisation, &a.property)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, apperrors.NotFound("APPROVAL_NOT_FOUND", "Approval request not found.")
	}
	return a, err
}

func (a Approval) command() Command {
	return Command{MandateSource: a.MandateSource, ManagerAccountID: a.manager, organisation: a.organisation}
}

type sourceApproval struct {
	Digest       string     `json:"digest"`
	AssignmentID ids.ID     `json:"assignment_id"`
	PropertyID   ids.ID     `json:"property_id"`
	ExpiresAt    *time.Time `json:"expires_at"`
	ID           ids.ID     `json:"id"`
	State        string     `json:"state"`
}

// createApproval asks the source to approve one exact action: the source
// records it for the owner/organisation to decide; commands cite its id and
// the source checks it is APPROVED for the same digest at commit.
func (m *Module) createApproval(w http.ResponseWriter, r *http.Request) {
	var in approvalInput
	if !decode(w, r, &in) {
		return
	}
	ctx := r.Context()
	a, ok := Lookup(in.Action)
	summary := strings.TrimSpace(in.Summary)
	if in.Action == "VIEWING_ATTEND" {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Check in the visitor directly. Visitor codes cannot be sent for approval."))
		return
	}
	if domainkit.ManagedAction(in.Action) {
		terms, valid := domainkit.ParseManagedTerms(in.Action, in.Payload, m.rt.Now())
		if !valid || in.AmountMinor == nil || *in.AmountMinor != terms.Amount || in.Currency != terms.Currency {
			domainkit.Fail(w, r, apperrors.InvalidRequest("The approval amount and currency must match the complete supply terms."))
			return
		}
	}
	switch {
	case !ok:
		domainkit.Fail(w, r, apperrors.InvalidRequest("Unknown action "+in.Action+"."))
		return
	case len(summary) < 3 || len(summary) > 500:
		domainkit.Fail(w, r, apperrors.InvalidRequest("A summary of 3-500 characters is required."))
		return
	case in.AmountMinor != nil && (*in.AmountMinor < 0 || len(in.Currency) != 3):
		domainkit.Fail(w, r, apperrors.InvalidRequest("An amount needs a non-negative value and an ISO currency."))
		return
	}
	if in.Payload == nil {
		in.Payload = map[string]any{}
	}
	md, err := m.resolve(ctx, m.rt.Pool, in.MandateSource, in.MandateID, a.FirmCapability)
	if err == nil {
		if m.rt.Now().Sub(md.SyncedAt) > FreshFor {
			err = apperrors.Conflict("MANDATE_STALE", "Refresh mandate authority before submitting.")
		} else {
			err = check(a, md, in.Payload)
			if err == nil && a.Key == "ACCESS_KEY_TRANSFER" {
				err = m.checkCustody(ctx, md, in.Payload)
			}
		}
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ap := Approval{ID: ids.New(), MandateSource: md.Source, MandateID: md.ID, Action: a.Key, Digest: Digest(a.Key, md.AssignmentID, in.Payload), AmountMinor: in.AmountMinor,
		Summary: summary, State: "REQUESTED", property: md.PropertyID, assignment: md.AssignmentID, manager: md.ManagerAccountID, organisation: md.OrganisationID}
	if in.Currency != "" {
		ap.Currency = &in.Currency
	}
	ap.Payload, _ = json.Marshal(in.Payload)
	if err = m.rt.Pool.QueryRow(ctx, `INSERT INTO source_approval_refs(id,actor_account_id,manager_account_id,mandate_source,mandate_id,source_assignment_id,organisation_id,property_id,action,payload,digest,amount_minor,currency,summary,state)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,'REQUESTED') RETURNING created_at`, ap.ID, domainkit.ActorID(ctx), md.ManagerAccountID, md.Source, md.ID, md.AssignmentID, md.OrganisationID, md.PropertyID,
		ap.Action, []byte(ap.Payload), ap.Digest, ap.AmountMinor, ap.Currency, ap.Summary).Scan(&ap.CreatedAt); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var src sourceApproval
	err = m.postApproval(ctx, ap, &src)
	ap, err = m.settleApproval(ctx, ap, src, err)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusCreated, ap)
}

// Always reconstruct the same source envelope and idempotency key from the
// stored record. In particular do not replace the staff actor with a firm.
func (m *Module) postApproval(ctx context.Context, ap Approval, src *sourceApproval) error {
	var payload map[string]any
	if err := json.Unmarshal(ap.Payload, &payload); err != nil {
		return err
	}
	return m.callSource(ctx, ap.command(), http.MethodPost, "/manager-approval-requests", "pm-approval:"+ap.ID.String(), map[string]any{
		"approval_request_id": ap.ID, "assignment_id": ap.assignment, "property_id": ap.property, "action": ap.Action, "payload": payload, "digest": ap.Digest,
		"amount_minor": ap.AmountMinor, "currency": ap.Currency, "summary": ap.Summary, "account_id": ap.manager, "performed_by": domainkit.ActorID(ctx)}, src)
}

func (m *Module) settleApproval(ctx context.Context, ap Approval, src sourceApproval, callErr error) (Approval, error) {
	state := src.State
	if callErr == nil {
		if src.ID != ap.ID || (src.AssignmentID != ids.Nil && src.AssignmentID != ap.assignment) || (src.PropertyID != ids.Nil && src.PropertyID != ap.property) || (src.Digest != "" && src.Digest != ap.Digest) {
			state = "UNKNOWN_PENDING_READBACK"
		}
		switch state {
		case "PENDING", "APPROVED":
			if src.ExpiresAt != nil && !src.ExpiresAt.After(m.rt.Now()) {
				state = "EXPIRED"
			}
		case "USED", "EXPIRED", "WITHDRAWN", "REJECTED":
		default:
			state = "UNKNOWN_PENDING_READBACK"
		}
	}
	var ae *apperrors.Error
	switch {
	case callErr == nil:
	case errors.As(callErr, &ae) && ae.Status >= 400 && ae.Status < 500:
		// The source refused to record it: nothing to approve.
		_, _ = m.rt.Pool.Exec(ctx, `UPDATE source_approval_refs SET state='REJECTED',updated_at=now() WHERE id=$1 AND state IN ('REQUESTED','UNKNOWN_PENDING_READBACK')`, ap.ID)
		return ap, callErr
	default:
		state = "UNKNOWN_PENDING_READBACK"
	}
	// A delayed response must not reactivate an expired or consumed grant.
	if err := m.rt.Pool.QueryRow(ctx, `UPDATE source_approval_refs SET state=CASE
  WHEN state IN ('EXPIRED','USED','WITHDRAWN','REJECTED') THEN state
  ELSE $2 END,source_state_at=now(),updated_at=now() WHERE id=$1 RETURNING state`, ap.ID, state).Scan(&ap.State); err != nil {
		return ap, err
	}
	return ap, nil
}

func (m *Module) approvalScope(ctx context.Context, ap Approval, cache receiptScopes) (Mandate, error) {
	rule, ok := Lookup(ap.Action)
	if !ok {
		return Mandate{}, apperrors.InvalidRequest("Unknown approval action.")
	}
	k := receiptScope{ap.MandateSource, rule.FirmCapability, ap.MandateID}
	md, ok := cache[k]
	if !ok {
		var err error
		md, err = m.resolve(ctx, m.rt.Pool, k.source, k.mandate, k.capability)
		if err != nil {
			return Mandate{}, err
		}
		cache[k] = md
	}
	if !md.Live || m.rt.Now().Sub(md.SyncedAt) > FreshFor || md.AssignmentID != ap.assignment || md.PropertyID != ap.property || md.ManagerAccountID != ap.manager || !slices.Contains(md.Capabilities, rule.SourceCapability(md.Source)) {
		return Mandate{}, apperrors.PermissionDenied("Refresh your assignment to view this request.")
	}
	return md, nil
}
func (m *Module) listApprovals(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	rows, err := m.rt.Pool.Query(ctx, `SELECT `+approvalCols+` FROM source_approval_refs WHERE actor_account_id=$1 AND ($2='' OR mandate_id::text=$2) AND ($3='' OR state=$3)
		ORDER BY created_at DESC LIMIT 200`, domainkit.ActorID(ctx), q.Get("mandate_id"), q.Get("state"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Approval{}
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows.Close()
	cache := receiptScopes{}
	visible := out[:0]
	for _, a := range out {
		if _, err := m.approvalScope(ctx, a, cache); err != nil {
			switch apperrors.From(err).Status {
			case http.StatusNotFound, http.StatusForbidden:
				continue
			}
			domainkit.Fail(w, r, err)
			return
		}
		visible = append(visible, a)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"items": visible})
}

func (m *Module) getApproval(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "approval_request_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical approval_request_id is required."))
		return
	}
	ctx := r.Context()
	ap, err := scanApproval(m.rt.Pool.QueryRow(ctx, `SELECT `+approvalCols+` FROM source_approval_refs WHERE id=$1 AND actor_account_id=$2`, id, domainkit.ActorID(ctx)))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	md, err := m.approvalScope(ctx, ap, receiptScopes{})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if slices.Contains([]string{"EXPIRED", "USED", "WITHDRAWN", "REJECTED"}, ap.State) {
		domainkit.Data(w, http.StatusOK, ap)
		return
	}
	action, _ := Lookup(ap.Action)
	var src sourceApproval
	callErr := m.callSource(ctx, ap.command(), http.MethodGet, "/manager-approval-requests/"+ap.ID.String(), "", nil, &src)
	var ae *apperrors.Error
	switch {
	case callErr == nil:
		if ap, err = m.settleApproval(ctx, ap, src, nil); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	case errors.As(callErr, &ae) && ae.Status == http.StatusNotFound && (ap.State == "UNKNOWN_PENDING_READBACK" || ap.State == "REQUESTED"):
		var payload map[string]any
		if json.Unmarshal(ap.Payload, &payload) != nil || m.rt.Now().Sub(md.SyncedAt) > FreshFor || check(action, md, payload) != nil {
			domainkit.Fail(w, r, apperrors.PermissionDenied("Refresh authority before retrying this approval."))
			return
		}
		var again sourceApproval
		e := m.postApproval(ctx, ap, &again)
		if ap, err = m.settleApproval(ctx, ap, again, e); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	default:
		// Do not return a cached APPROVED as a current source decision.
		ap.State = "UNKNOWN_PENDING_READBACK"
	}
	domainkit.Data(w, http.StatusOK, ap)
}

type cancelInput struct {
	Reason string `json:"reason,omitempty" schema:"max=500"`
}

// cancelApproval withdraws the actor's own pending approval request at the
// source, then records it; the source's answer decides (a request it has
// already decided stays as the source has it).
func (m *Module) cancelApproval(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "approval_request_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical approval_request_id is required."))
		return
	}
	var in cancelInput
	if !decode(w, r, &in) {
		return
	}
	if len(in.Reason) > 500 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("reason must be at most 500 characters."))
		return
	}
	ctx := r.Context()
	ap, err := scanApproval(m.rt.Pool.QueryRow(ctx, `SELECT `+approvalCols+` FROM source_approval_refs WHERE id=$1 AND actor_account_id=$2`, id, domainkit.ActorID(ctx)))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if _, err = m.approvalScope(ctx, ap, receiptScopes{}); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	switch ap.State {
	case "WITHDRAWN":
		domainkit.Data(w, http.StatusOK, ap)
		return
	case "REQUESTED", "PENDING", "UNKNOWN_PENDING_READBACK":
	default:
		domainkit.Fail(w, r, apperrors.Conflict("APPROVAL_DECIDED", "The approval request is "+ap.State+"."))
		return
	}
	body := map[string]any{"reason": strings.TrimSpace(in.Reason)}
	if ap.MandateSource == "BUSINESS" {
		body["account_id"] = ap.manager
	}
	var src sourceApproval
	if err = m.callSource(ctx, ap.command(), http.MethodPost, "/manager-approval-requests/"+ap.ID.String()+"/withdraw", "pm-approval-withdraw:"+ap.ID.String(), body, &src); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if src.ID != ap.ID || src.State != "WITHDRAWN" {
		domainkit.Fail(w, r, apperrors.Conflict("APPROVAL_DECIDED", "The source has the request "+src.State+"."))
		return
	}
	if _, err = m.rt.Pool.Exec(ctx, `UPDATE source_approval_refs SET state='WITHDRAWN',source_state_at=now(),updated_at=now() WHERE id=$1`, ap.ID); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ap.State = "WITHDRAWN"
	domainkit.Data(w, http.StatusOK, ap)
}

// ownerAuthorization is the live Individual Owner decision for an owner
// mandate (Business has its equivalent on /mandates/{id}/authorization).
// evidenceKeys are the payload fields that cite Media files.
var evidenceKeys = []string{"evidence_media_ids", "evidence_refs", "document_media_id"}

// shareEvidence checks every file the payload cites (the acting account's
// own READY upload in the PM domain) and shares it with the source service,
// which checks the file itself at Media before it accepts it.
func (m *Module) shareEvidence(ctx context.Context, source string, payload map[string]any) error {
	var media []ids.ID
	for _, k := range evidenceKeys {
		var raw []any
		switch v := payload[k].(type) {
		case nil:
			continue
		case string:
			raw = []any{v}
		case []any:
			raw = v
		default:
			return apperrors.InvalidRequest("payload." + k + " must be Media ids.")
		}
		for _, x := range raw {
			s, _ := x.(string)
			id, err := ids.ParseV7(s)
			if err != nil {
				return apperrors.InvalidRequest("payload." + k + " must be Media ids.")
			}
			media = append(media, id)
		}
	}
	if len(media) == 0 {
		return nil
	}
	if err := m.rt.VerifyScannedEvidence(ctx, domainkit.ActorID(ctx), media); err != nil {
		return err
	}
	to := platform.IndividualOwnerService
	if source == "BUSINESS" {
		to = platform.BusinessOperationsService
	}
	for _, id := range media {
		if err := m.rt.ShareMediaWith(ctx, id, to); err != nil {
			return err
		}
	}
	return nil
}

// sourceList reads one kind of source record for a managed property live
// from the source (the source applies its own capability check on the
// property; PM keeps no copy).
// IsPropertyList identifies source-backed routes with cursor pagination.
func IsPropertyList(path string) bool {
	switch path {
	case "/applications", "/viewings", "/tenancies", "/maintenance", "/commercial", "/deposit-obligations", "/guest-requests", "/housekeeping-tasks", "/land", "/listings", "/night-audits", "/professional-appointments", "/rent-obligations", "/reservations", "/sales":
		return true
	}
	return false
}

func pageQuery(q, v url.Values) error {
	if len(q["limit"]) > 1 || len(q["cursor"]) > 1 || len(q.Get("cursor")) > 1024 || q.Has("cursor") && q.Get("cursor") == "" {
		return apperrors.InvalidRequest("Choose a valid property record page.")
	}
	if raw := q.Get("limit"); q.Has("limit") {
		n, err := pagination.Limit(raw, 100, 100)
		if err != nil || fmt.Sprint(n) != raw {
			return apperrors.InvalidRequest("Choose between 1 and 100 records.")
		}
		v.Set("limit", raw)
	}
	if cursor := q.Get("cursor"); cursor != "" {
		v.Set("cursor", cursor)
	}
	return nil
}

func (m *Module) sourceList(kind string, firmCap string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, err := ids.ParseV7(q.Get("mandate_id"))
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("mandate_source and a canonical mandate_id are required."))
			return
		}
		if kind == "reservations" && (q.Has("room_view") || q.Has("reservation_id")) {
			view := q.Get("room_view")
			_, bad := ids.ParseV7(q.Get("reservation_id"))
			if q.Get("mandate_source") != "BUSINESS" || !((view == "ROOMS" && !q.Has("reservation_id")) || (view == "OPTIONS" && bad == nil)) {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Choose Business ROOMS or OPTIONS with a reservation_id."))
				return
			}
		}
		if kind == "maintenance" {
			record := q.Get("record_kind")
			if record != "" && record != "REQUEST" && !(record == "WORK_ORDER" && q.Get("mandate_source") == "BUSINESS") {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Choose REQUEST or use a Business mandate for WORK_ORDER."))
				return
			}
		}
		switch q.Get("mandate_source") {
		case "OWNER":
		case "BUSINESS":
			selected := kind
			if kind == "reservations" {
				switch q.Get("room_view") {
				case "ROOMS":
					selected = "physical-rooms"
				case "OPTIONS":
					selected = "assignment-options"
				}
			}
			if kind == "maintenance" && q.Get("record_kind") == "WORK_ORDER" {
				selected = "work-orders"
			}
			m.businessList(w, r, selected, firmCap, id)
			return
		default:
			domainkit.Fail(w, r, apperrors.InvalidRequest("mandate_source must be OWNER or BUSINESS."))
			return
		}
		ctx := r.Context()
		scope := firmCap
		if kind == "sales" && q.Get("section") != "" && q.Get("section") != "SALES" && q.Get("section") != "OFFERS" {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose SALES or OFFERS."))
			return
		}
		budgets := kind == "commercial" && q.Get("section") == "BUDGETS"
		if budgets {
			scope = firms.CapTenancy
		} else if kind == "commercial" && q.Get("section") != "" && q.Get("section") != "TERMS" {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose TERMS or BUDGETS."))
			return
		}
		md, err := m.resolve(ctx, m.rt.Pool, "OWNER", id, scope)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if !md.Live {
			domainkit.Fail(w, r, apperrors.PermissionDenied(md.NotLiveReason))
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		v := url.Values{"limit": {"100"}}
		if kind == "supply-handovers" && (q.Has("cursor") || q.Has("limit")) {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Supply handovers do not support paging."))
			return
		}
		if err = pageQuery(q, v); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if kind == "sales" && q.Get("section") == "OFFERS" {
			if !slices.Contains(md.Capabilities, "offers.manage") {
				domainkit.Fail(w, r, apperrors.PermissionDenied("Offer review authority required."))
				return
			}
			if m.rt.Now().Sub(md.SyncedAt) > FreshFor {
				domainkit.Fail(w, r, apperrors.Conflict("MANDATE_STALE", "Refresh your assignment to review offers."))
				return
			}
			v.Set("section", "OFFERS")
			w.Header().Set("Cache-Control", "private, no-store")
		}
		if budgets {
			if !slices.Contains(md.Capabilities, "service_charges.manage") {
				domainkit.Fail(w, r, apperrors.PermissionDenied("Service charge authority required."))
				return
			}
			v.Set("section", "BUDGETS")
			w.Header().Set("Cache-Control", "private, no-store")
		}
		if kind == "supply-handovers" {
			v.Set("assignment_id", md.AssignmentID.String())
			w.Header().Set("Cache-Control", "private, no-store")
		}
		for _, k := range []string{"status", "listing_id"} {
			if s := q.Get(k); s != "" {
				v.Set(k, s)
			}
		}
		res, err := m.rt.OwnerPage(ctx, md.ManagerAccountID, "/managed/properties/"+md.PropertyID.String()+"/"+kind+"?"+v.Encode())
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if res.Data == nil {
			res.Data = []json.RawMessage{}
		}
		domainkit.Data(w, http.StatusOK, map[string]any{"items": res.Data, "page": res.Page, "mandate_source": "OWNER", "mandate_id": md.ID, "property_id": md.PropertyID, "source": "individual-owner-service"})
	}
}

// ownerOnlyList serves records only the owner source holds (professional,
// commercial, land and sale records); a Business mandate has none.
func (m *Module) ownerOnlyList(kind, firmCap string) http.HandlerFunc {
	inner := m.sourceList(kind, firmCap)
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("mandate_source") == "BUSINESS" {
			domainkit.Fail(w, r, apperrors.Unprocessable("NOT_HELD_BY_SOURCE", "Business holds no "+kind+" records for managers."))
			return
		}
		inner(w, r)
	}
}

// businessOnlyList serves records only Business holds (hotel operations):
// an owner mandate has none, which is said rather than answered empty.
func (m *Module) businessOnlyList(kind, firmCap string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		id, err := ids.ParseV7(q.Get("mandate_id"))
		switch {
		case err != nil:
			domainkit.Fail(w, r, apperrors.InvalidRequest("mandate_source and a canonical mandate_id are required."))
		case q.Get("mandate_source") == "OWNER":
			domainkit.Fail(w, r, apperrors.Unprocessable("NOT_HELD_BY_SOURCE", "The owner source holds no "+kind+"; hotel operations are Business records."))
		case q.Get("mandate_source") != "BUSINESS":
			domainkit.Fail(w, r, apperrors.InvalidRequest("mandate_source must be OWNER or BUSINESS."))
		default:
			m.businessList(w, r, kind, firmCap, id)
		}
	}
}

// businessList reads one kind of record of a Business mandate's property
// live from Business (its delegation and capability decide).
func (m *Module) businessList(w http.ResponseWriter, r *http.Request, kind, firmCap string, id ids.ID) {
	ctx := r.Context()
	md, err := m.resolve(ctx, m.rt.Pool, "BUSINESS", id, firmCap)
	if err == nil {
		w.Header().Set("Cache-Control", "private, no-store")
		if !md.Live {
			err = apperrors.PermissionDenied(md.NotLiveReason)
		}
	}
	if err == nil && md.OrganisationID == nil {
		err = apperrors.Unavailable("The mandate has no source organisation.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out struct {
		PropertyID   ids.ID            `json:"property_id"`
		DelegationID ids.ID            `json:"delegation_id"`
		Items        []json.RawMessage `json:"items"`
		Page         pagination.Page   `json:"page"`
		ReadAt       time.Time         `json:"read_at"`
	}
	v := url.Values{"account_id": {md.ManagerAccountID.String()}, "kind": {kind}}
	if kind != "assignment-options" && kind != "physical-rooms" && kind != "supply-handovers" {
		if err = pageQuery(r.URL.Query(), v); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	} else if r.URL.Query().Has("limit") || r.URL.Query().Has("cursor") {
		domainkit.Fail(w, r, apperrors.InvalidRequest("This view does not support a cursor."))
		return
	}
	if (kind == "assignment-options" && !slices.Contains(md.Capabilities, "pms:write")) || (kind == "physical-rooms" && !slices.Contains(md.Capabilities, "housekeeping:write")) {
		domainkit.Fail(w, r, apperrors.PermissionDenied("Room access is not delegated to this manager."))
		return
	}
	if kind == "assignment-options" {
		v.Set("reservation_id", r.URL.Query().Get("reservation_id"))
	}
	if err = m.rt.CallBusiness(ctx, *md.OrganisationID, http.MethodGet, "/manager-records/"+md.AssignmentID.String()+"?"+v.Encode(), "", nil, &out); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if out.PropertyID != md.PropertyID || out.DelegationID != md.AssignmentID {
		domainkit.Fail(w, r, apperrors.Unavailable("Business did not confirm the requested delegation and property."))
		return
	}
	if out.Items == nil {
		out.Items = []json.RawMessage{}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out.Items, "page": out.Page, "mandate_source": "BUSINESS", "mandate_id": md.ID, "property_id": md.PropertyID, "source": "business-operations-service", "read_at": out.ReadAt})
}

func (m *Module) ownerAuthorization(w http.ResponseWriter, r *http.Request) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	capability := r.URL.Query().Get("capability")
	if err != nil || capability == "" || len(capability) > 64 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A canonical mandate id and a capability are required."))
		return
	}
	ctx := r.Context()
	md, err := m.resolve(ctx, m.rt.Pool, "OWNER", id, firms.CapReport)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out map[string]any
	if err = m.rt.CallOwner(ctx, md.ManagerAccountID, http.MethodGet, "/manager-authorizations/"+md.AssignmentID.String()+"?property_id="+md.PropertyID.String()+"&capability="+url.QueryEscape(capability), "", nil, &out); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if out["allowed"] == true && out["assignment_id"] != md.AssignmentID.String() {
		domainkit.Fail(w, r, apperrors.Unavailable("The owner did not confirm the requested assignment."))
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}

// Choice deliberately whitelists the small set of fields the manager needs.
type Choice struct {
	ID            ids.ID     `json:"id"`
	Kind          string     `json:"kind"`
	Label         string     `json:"label"`
	State         string     `json:"state"`
	Purpose       *string    `json:"purpose"`
	StartsAt      *time.Time `json:"starts_at"`
	EndsAt        *time.Time `json:"ends_at"`
	StartsOn      *string    `json:"starts_on"`
	EndsOn        *string    `json:"ends_on"`
	Currency      *string    `json:"currency"`
	CoverageMinor *int64     `json:"coverage_minor"`
	Version       *int64     `json:"version"`
}

func (m *Module) controls(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, q := r.Context(), r.URL.Query()
	control := q.Get("control")
	capability := map[string]string{"REQUEST": "access.grant", "REVOKE": "access.revoke", "POLICY": "property.edit"}[control]
	id, err := ids.ParseV7(q.Get("mandate_id"))
	if err != nil || q.Get("mandate_source") != "OWNER" || capability == "" {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid OWNER mandate and REQUEST, REVOKE or POLICY."))
		return
	}
	md, err := m.resolve(ctx, m.rt.Pool, "OWNER", id, firms.CapInspection)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !md.Live || !slices.Contains(md.Capabilities, capability) {
		domainkit.Fail(w, r, apperrors.PermissionDenied("This control is not delegated."))
		return
	}
	if m.rt.Now().Sub(md.SyncedAt) > FreshFor {
		domainkit.Fail(w, r, apperrors.Conflict("MANDATE_STALE", "Refresh this mandate first."))
		return
	}
	rows := []Choice{}
	if err = m.rt.CallOwner(ctx, md.ManagerAccountID, http.MethodGet, "/managed/properties/"+md.PropertyID.String()+"/controls?control="+control, "", nil, &rows); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if rows == nil {
		rows = []Choice{}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": rows, "mandate_id": id, "mandate_source": "OWNER", "control": control, "property_id": md.PropertyID})
}

// Approval and dispatch must both refer to the current custodian's exact record.
// The final physical handoff repeats the recipient and authority checks in a locked transaction.
func (m *Module) checkCustody(ctx context.Context, md Mandate, p map[string]any) error {
	var in struct {
		Key     ids.ID `json:"key_id"`
		To      ids.ID `json:"to"`
		Version int64  `json:"version"`
	}
	raw, err := json.Marshal(p)
	if err != nil || len(p) != 3 || json.Unmarshal(raw, &in) != nil || in.Version < 1 || in.Key.String() != p["key_id"] || in.To.String() != p["to"] || in.To == domainkit.ActorID(ctx) {
		return apperrors.InvalidRequest("Choose a key and a different recipient.")
	}
	var held bool
	if err = m.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM key_references WHERE id=$1 AND mandate_source='OWNER' AND mandate_id=$2 AND property_id=$3 AND custodian_id=$4 AND version=$5 AND state='IN_CUSTODY')`, in.Key, md.ID, md.PropertyID, domainkit.ActorID(ctx), in.Version).Scan(&held); err != nil {
		return err
	}
	if !held {
		return apperrors.Conflict("KEY_NOT_IN_CUSTODY", "Check the key's current custodian and version.")
	}
	if md.FirmID != nil {
		d, err := firms.Authorize(ctx, m.rt.Pool, *md.FirmID, in.To, firms.CapInspection, &firms.MandateRef{Source: md.Source, ID: md.ID}, m.rt.Now())
		if err != nil {
			return err
		}
		if d.Allowed {
			return nil
		}
	}
	return apperrors.Unprocessable("CUSTODIAN_NOT_IN_SCOPE", "Select an authorised member of the firm.")
}
