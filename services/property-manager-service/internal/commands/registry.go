package commands

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Action is one typed delegated action (spec §22). The manager side checks
// the firm capability (staff effective scope) and that the mandate carries
// the source capability; the source re-checks its live mandate, exact
// resource, permission version, approval and limits in its own transaction
// and either commits or rejects. A source category without a capability
// cannot delegate the action at all; a source that has not implemented the
// handler rejects with ACTION_NOT_SUPPORTED_BY_SOURCE. Nothing is simulated.
type Action struct {
	Key      string `json:"action"`
	Category string `json:"category"`
	// FirmCapability is the PM staff capability (firm-held mandates).
	FirmCapability string `json:"firm_capability"`
	// OwnerCapability / BusinessCapability name the source capability the
	// mandate must carry ("" = the source cannot delegate this action).
	OwnerCapability    string `json:"owner_capability,omitempty"`
	BusinessCapability string `json:"business_capability,omitempty"`
	// Fields are required payload members; Target names the payload member
	// holding the source record the action works on, if any.
	Fields []string `json:"required_fields"`
	Target string   `json:"target,omitempty"`
	MFA    bool     `json:"mfa"`
	// MFAWhen also requires step-up when a payload member takes one of the
	// listed values (e.g. declaring a hotel room ready is an inspection).
	MFAWhen map[string][]string `json:"mfa_when,omitempty"`
	// BusinessMFA requires step-up when the mandate source is Business (its
	// staff need recent MFA for the same write).
	BusinessMFA bool `json:"business_mfa,omitempty"`
	// OwnerApprovalWhen describes a final owner decision within a multi-step command.
	OwnerApprovalWhen map[string][]string `json:"owner_approval_when,omitempty"`
	// Approval: NONE, ABOVE_LIMIT (the source decides against its limits)
	// or ALWAYS (a source approval request must be APPROVED first).
	Approval string `json:"approval"`
	Amount   bool   `json:"amount"`
}

const (
	none       = "NONE"
	aboveLimit = "ABOVE_LIMIT"
	always     = "ALWAYS"
)

func act(key, category, firm, owner, business string, fields []string, target string, mfa bool, approval string, amount bool) Action {
	return Action{Key: key, Category: category, FirmCapability: firm, OwnerCapability: owner, BusinessCapability: business, Fields: fields, Target: target, MFA: mfa, Approval: approval, Amount: amount}
}

func f(fields ...string) []string { return fields }

func businessMFA(a Action) Action {
	a.BusinessMFA = true
	return a
}

func withOwnerApprovalWhen(a Action, field string, values ...string) Action {
	a.OwnerApprovalWhen = map[string][]string{field: values}
	return a
}
func (a Action) NeedsApproval(source string, payload map[string]any) bool {
	if a.Approval == always {
		return true
	}
	if source == "OWNER" {
		for field, values := range a.OwnerApprovalWhen {
			if value, ok := payload[field].(string); ok && slices.Contains(values, value) {
				return true
			}
		}
	}
	return false
}

func withMFAWhen(a Action, field string, values ...string) Action {
	a.MFAWhen = map[string][]string{field: values}
	return a
}

// NeedsStepUp reports whether this action, with this payload, needs the
// acting person's recent step-up.
func (a Action) NeedsStepUp(source string, payload map[string]any) bool {
	if a.MFA || a.BusinessMFA && source == "BUSINESS" {
		return true
	}
	for field, values := range a.MFAWhen {
		if v, ok := payload[field].(string); ok && slices.Contains(values, v) {
			return true
		}
	}
	return false
}

// Registry is the minimum typed action registry (spec §22).
var Registry = []Action{
	act("SUPPLY_PURCHASE", "MAINTENANCE", firms.CapMaintenance, "maintenance.approve", "maintenance:write", f("source_version", "listing_id", "listing_version", "amount_minor", "currency", "deadline"), "listing_id", true, always, true),
	act("SUPPLY_SERVICE", "MAINTENANCE", firms.CapMaintenance, "maintenance.approve", "maintenance:write", f("source_version", "listing_id", "listing_version", "amount_minor", "currency", "deadline"), "listing_id", true, always, true),
	act("SUPPLY_RENTAL", "MAINTENANCE", firms.CapMaintenance, "maintenance.approve", "maintenance:write", f("source_version", "listing_id", "listing_version", "amount_minor", "currency", "deadline"), "listing_id", true, always, true),
	act("SUPPLY_RETURN", "MAINTENANCE", firms.CapMaintenance, "maintenance.approve", "maintenance:write", f("source_version", "listing_id", "listing_version", "amount_minor", "currency", "deadline"), "listing_id", true, always, true),
	businessMFA(act("LISTING_CREATE", "LISTING", firms.CapListing, "listing.manage", "content:write", f("property_id", "title"), "", false, none, false)),
	businessMFA(act("LISTING_EDIT", "LISTING", firms.CapListing, "listing.manage", "content:write", f("listing_id"), "listing_id", false, none, false)),
	businessMFA(act("LISTING_PUBLISH", "LISTING", firms.CapListing, "listing.publish", "content:write", f("listing_id"), "listing_id", false, none, false)),
	businessMFA(act("LISTING_PAUSE", "LISTING", firms.CapListing, "listing.pause", "content:write", f("listing_id"), "listing_id", false, none, false)),
	act("LISTING_AVAILABILITY_CONFIRM", "LISTING", firms.CapListing, "availability.manage", "content:write", f("listing_id"), "listing_id", false, none, false),
	act("VIEWING_CREATE", "VIEWING", firms.CapViewing, "viewings.manage", "leads:write", f("listing_id", "starts_at"), "listing_id", false, none, false),
	act("VIEWING_CONFIRM", "VIEWING", firms.CapViewing, "viewings.manage", "leads:write", f("viewing_id"), "viewing_id", false, none, false),
	act("VIEWING_RESCHEDULE", "VIEWING", firms.CapViewing, "viewings.manage", "leads:write", f("viewing_id", "starts_at"), "viewing_id", false, none, false),
	act("VIEWING_CANCEL", "VIEWING", firms.CapViewing, "viewings.manage", "leads:write", f("viewing_id", "reason"), "viewing_id", false, none, false),
	act("VIEWING_ATTEND", "VIEWING", firms.CapViewing, "viewings.manage", "leads:write", f("viewing_id"), "viewing_id", false, none, false),
	act("VIEWING_COMPLETE", "VIEWING", firms.CapViewing, "viewings.manage", "leads:write", f("viewing_id"), "viewing_id", false, none, false),
	act("APPLICATION_REVIEW", "APPLICATION", firms.CapTenancy, "applications.review", "residential:write", f("application_id"), "application_id", false, none, false),
	act("APPLICATION_RECOMMEND", "APPLICATION", firms.CapTenancy, "applications.review", "residential:write", f("application_id", "criterion", "outcome"), "application_id", false, none, false),
	act("APPLICATION_DECIDE", "APPLICATION", firms.CapTenancy, "applications.decide", "residential:write", f("application_id", "decision"), "application_id", true, always, false),
	act("AGREEMENT_PREPARE", "AGREEMENT", firms.CapTenancy, "agreements.manage", "residential:write", f("agreement_kind"), "", false, none, false),
	act("AGREEMENT_SIGN", "AGREEMENT", firms.CapTenancy, "agreements.manage", "residential:write", f("agreement_id"), "agreement_id", true, always, false),
	act("TENANCY_MOVE_IN", "TENANCY", firms.CapTenancy, "tenancy.manage", "residential:write", f("tenancy_id"), "tenancy_id", false, none, false),
	act("TENANCY_RENEW", "TENANCY", firms.CapTenancy, "tenancy.manage", "residential:write", f("tenancy_id"), "tenancy_id", true, always, true),
	act("TENANCY_NOTICE", "TENANCY", firms.CapTenancy, "notices.issue", "residential:write", f("tenancy_id", "notice_type"), "tenancy_id", true, always, false),
	withOwnerApprovalWhen(act("TENANCY_MOVE_OUT", "TENANCY", firms.CapTenancy, "tenancy.manage", "residential:write", f("tenancy_id"), "tenancy_id", false, none, false), "action", "COMPLETE"),
	act("MAINTENANCE_CREATE", "MAINTENANCE", firms.CapMaintenance, "maintenance.request", "maintenance:write", f("title"), "", false, none, false),
	act("MAINTENANCE_QUOTE_REQUEST", "MAINTENANCE", firms.CapMaintenance, "maintenance.request", "maintenance:write", f("request_id"), "request_id", false, none, false),
	act("MAINTENANCE_QUOTE_RECOMMEND", "MAINTENANCE", firms.CapMaintenance, "maintenance.request", "maintenance:write", f("request_id", "quote_id"), "request_id", false, none, false),
	act("MAINTENANCE_APPROVE", "MAINTENANCE", firms.CapMaintenance, "maintenance.approve", "maintenance:write", f("request_id"), "request_id", false, aboveLimit, true),
	act("MAINTENANCE_ASSIGN", "MAINTENANCE", firms.CapDispatch, "maintenance.approve", "maintenance:write", f("request_id", "provider_id"), "request_id", false, none, false),
	act("MAINTENANCE_CHANGE_ORDER", "MAINTENANCE", firms.CapMaintenance, "maintenance.approve", "maintenance:write", f("request_id", "amount_minor", "currency", "reason"), "request_id", false, aboveLimit, true),
	act("MAINTENANCE_COMPLETE", "MAINTENANCE", firms.CapMaintenance, "maintenance.request", "maintenance:write", f("request_id"), "request_id", false, none, false),
	act("MAINTENANCE_REWORK", "MAINTENANCE", firms.CapMaintenance, "maintenance.request", "maintenance:write", f("request_id", "reason"), "request_id", false, none, false),
	act("PROFESSIONAL_REQUEST", "PROFESSIONAL", firms.CapMaintenance, "professionals.appoint", "", f("purpose", "scope", "professional_ref", "professional_label"), "", false, aboveLimit, true),
	act("PROFESSIONAL_DATA_ROOM_GRANT", "PROFESSIONAL", firms.CapMaintenance, "professionals.appoint", "", f("appointment_id", "version", "categories"), "appointment_id", true, none, false),
	act("PROFESSIONAL_DATA_ROOM_REVOKE", "PROFESSIONAL", firms.CapMaintenance, "professionals.appoint", "", f("appointment_id", "version"), "appointment_id", false, none, false),
	act("COMMERCIAL_INSPECT", "COMMERCIAL", firms.CapInspection, "property.view", "", f("observations"), "", false, none, false),
	act("COMMERCIAL_FIT_OUT", "COMMERCIAL", firms.CapMaintenance, "property.edit", "", f("scope"), "", false, always, false),
	act("COMMERCIAL_SERVICE_CHARGE", "COMMERCIAL", firms.CapTenancy, "service_charges.manage", "", f("budget_id", "amount_minor"), "budget_id", false, always, true),
	act("COMMERCIAL_RENEWAL", "COMMERCIAL", firms.CapTenancy, "agreements.manage", "", f("tenancy_id"), "tenancy_id", true, always, true),
	act("LAND_INSPECT", "LAND", firms.CapInspection, "property.view", "", f("observations"), "", false, none, false),
	act("LAND_ISSUE_REPORT", "LAND", firms.CapInspection, "property.view", "", f("issue_type", "description"), "", false, none, false),
	act("SALE_OFFER", "SALE", firms.CapListing, "offers.manage", "", f("sale_id", "offer_id", "decision"), "sale_id", true, always, true),
	act("SALE_CONDITION", "SALE", firms.CapListing, "offers.manage", "", f("sale_id", "to"), "sale_id", false, none, false),
	act("SALE_HANDOVER", "SALE", firms.CapListing, "offers.manage", "", f("sale_id", "to"), "sale_id", true, always, false),
	act("SHORTLET_RATE", "SHORTLET", firms.CapShortlet, "pricing.manage", "", f("listing_id", "amount_minor", "currency", "start_date", "end_date"), "listing_id", false, always, true),
	act("SHORTLET_BOOKING_CHANGE", "SHORTLET", firms.CapShortlet, "shortlet.bookings", "reservations:write", f("booking_id"), "booking_id", false, none, false),
	act("SHORTLET_CHECK_IN", "SHORTLET", firms.CapShortlet, "shortlet.manage", "pms:write", f("booking_id"), "booking_id", false, none, false),
	act("SHORTLET_CHECK_OUT", "SHORTLET", firms.CapShortlet, "shortlet.manage", "pms:write", f("booking_id"), "booking_id", false, none, false),
	act("SHORTLET_TURNOVER", "SHORTLET", firms.CapShortlet, "shortlet.manage", "housekeeping:write", f("booking_id"), "booking_id", false, none, false),
	act("HOTEL_ROOM_ASSIGN", "HOTEL", firms.CapShortlet, "", "pms:write", f("reservation_id", "reservation_room_id", "room_id", "reservation_version", "room_status_version"), "reservation_id", false, none, false),
	withMFAWhen(act("HOTEL_ROOM_STATUS", "HOTEL", firms.CapShortlet, "", "housekeeping:write", f("room_id", "status", "expected_version"), "room_id", false, none, false), "status", "VACANT_CLEAN", "INSPECTED"),
	act("HOTEL_GUEST_REQUEST", "HOTEL", firms.CapShortlet, "", "inbox:reply", f("reservation_id", "request"), "reservation_id", false, none, false),
	act("HOTEL_FOLIO_RECOMMEND", "HOTEL", firms.CapShortlet, "", "pms:read", f("folio_id", "recommendation"), "folio_id", false, none, false),
	act("HOTEL_NIGHT_AUDIT_ACTION", "HOTEL", firms.CapShortlet, "", "pms:write", f("business_date", "step"), "", true, aboveLimit, false),
	act("ACCESS_ISSUE", "ACCESS", firms.CapInspection, "access.grant", "", f("device_id", "relation_type", "relation_id", "starts_at", "ends_at"), "device_id", false, none, false),
	act("ACCESS_REVOKE", "ACCESS", firms.CapInspection, "access.revoke", "", f("grant_id", "reason_code"), "grant_id", true, none, false),
	act("ACCESS_KEY_TRANSFER", "ACCESS", firms.CapInspection, "access.grant", "", f("key_id", "to", "version"), "key_id", true, always, false),
	act("INSURANCE_INCIDENT", "INSURANCE", firms.CapInspection, "property.edit", "", f("incident_type", "occurred_at"), "", false, none, false),
	act("INSURANCE_CLAIM_EVIDENCE", "INSURANCE", firms.CapInspection, "disputes.manage", "", f("incident_id", "evidence_refs"), "incident_id", false, none, false),
	act("OWNER_APPROVAL_REQUEST", "APPROVAL", firms.CapReport, "property.view", "listings:read", f("requested_action", "summary"), "", false, none, false),
	act("REPORT_SUBMIT", "REPORT", firms.CapReport, "property.view", "listings:read", f("period", "summary"), "", false, none, false),
}

// Lookup returns the action definition.
func Lookup(key string) (Action, bool) {
	i := slices.IndexFunc(Registry, func(a Action) bool { return a.Key == key })
	if i < 0 {
		return Action{}, false
	}
	return Registry[i], true
}

// SourceCapability is the capability the source must have granted.
func (a Action) SourceCapability(source string) string {
	if source == "OWNER" {
		return a.OwnerCapability
	}
	return a.BusinessCapability
}

// Digest is the SHA-256 of the canonical JSON of the action, the source
// assignment and the payload (map keys sorted). Sources bind approvals and
// receipts to it.
func Digest(action string, assignment ids.ID, payload map[string]any) string {
	raw, _ := json.Marshal(map[string]any{"action": action, "assignment_id": assignment.String(), "payload": payload})
	var generic any
	_ = json.Unmarshal(raw, &generic)
	canonical, _ := json.Marshal(generic)
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// DirectCommand distinguishes the full catalogue from the scoped menu.
// Reports and insurance attachments have dedicated PM routes. Business
// reserves guest settlement, tenancy activation and spend changes to staff.
func (a Action) DirectCommand(source string) bool {
	switch a.Key {
	case "REPORT_SUBMIT", "INSURANCE_CLAIM_EVIDENCE":
		return false
	case "TENANCY_MOVE_IN", "SHORTLET_CHECK_IN", "SHORTLET_CHECK_OUT", "SHORTLET_BOOKING_CHANGE", "MAINTENANCE_APPROVE", "MAINTENANCE_CHANGE_ORDER":
		return source == "OWNER"
	}
	return a.SourceCapability(source) != ""
}
