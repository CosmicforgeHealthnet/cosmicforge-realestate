package businesshttp

// Typed delegated commands from property-manager-service (PM spec §§8, 14,
// 22; PM-05). Business is the authority for every action a manager takes on
// an organisation's property: a command is re-authorized against the live
// manager_assignment (counterparty = the named manager account, state, term,
// property, delegated capability) and, when the action needs one, an
// organisation approval of the exact digest, in the transaction that applies
// it. One receipt per command id (committed or refused) makes a resend safe
// and lets PM read the outcome back. Actions without a handler here are
// refused explicitly (ACTION_NOT_SUPPORTED_BY_SOURCE); nothing is simulated.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// managerCommandActions are the delegated actions with a handler here and
// the delegated capability each needs.
var managerCommandActions = map[string]string{domainkit.ManagedPurchase: "maintenance:write", domainkit.ManagedService: "maintenance:write", domainkit.ManagedRental: "maintenance:write", domainkit.ManagedReturn: "maintenance:write",
	"MAINTENANCE_CREATE":     "maintenance:write",
	"OWNER_APPROVAL_REQUEST": "listings:read",
	// PM-07 residential lifecycle (governed transitions, same rules as staff).
	"APPLICATION_REVIEW":    "residential:write",
	"APPLICATION_RECOMMEND": "residential:write",
	"APPLICATION_DECIDE":    "residential:write",
	"AGREEMENT_SIGN":        "residential:write",
	"TENANCY_NOTICE":        "residential:write",
	"TENANCY_MOVE_OUT":      "residential:write",
	"TENANCY_MOVE_IN":       "residential:write",
	"AGREEMENT_PREPARE":     "residential:write",
	// Short-let on a Business property runs through its PMS: turnover is a
	// housekeeping task; arrivals, departures and booking changes involve
	// guest identity and payments and stay with the organisation.
	"SHORTLET_TURNOVER":       "housekeeping:write",
	"SHORTLET_CHECK_IN":       "pms:write",
	"SHORTLET_CHECK_OUT":      "pms:write",
	"SHORTLET_BOOKING_CHANGE": "reservations:write",
	"TENANCY_RENEW":           "residential:write",
	// PM-08 maintenance on Business work orders (request_id = work order).
	"MAINTENANCE_QUOTE_REQUEST":   "maintenance:write",
	"MAINTENANCE_QUOTE_RECOMMEND": "maintenance:write",
	"MAINTENANCE_APPROVE":         "maintenance:write",
	"MAINTENANCE_ASSIGN":          "maintenance:write",
	"MAINTENANCE_CHANGE_ORDER":    "maintenance:write",
	"MAINTENANCE_COMPLETE":        "maintenance:write",
	"MAINTENANCE_REWORK":          "maintenance:write",
	// PM-07 listings and viewings.
	"LISTING_CREATE":               "content:write",
	"LISTING_EDIT":                 "content:write",
	"LISTING_PUBLISH":              "content:write",
	"LISTING_PAUSE":                "content:write",
	"LISTING_AVAILABILITY_CONFIRM": "content:write",
	"VIEWING_CREATE":               "leads:write",
	"VIEWING_CONFIRM":              "leads:write",
	"VIEWING_RESCHEDULE":           "leads:write",
	"VIEWING_CANCEL":               "leads:write",
	"VIEWING_ATTEND":               "leads:write",
	"VIEWING_COMPLETE":             "leads:write",
	// PM-09 hotel operations through the Business PMS.
	"HOTEL_ROOM_ASSIGN":        "pms:write",
	"HOTEL_ROOM_STATUS":        "housekeeping:write",
	"HOTEL_GUEST_REQUEST":      "inbox:reply",
	"HOTEL_FOLIO_RECOMMEND":    "pms:read",
	"HOTEL_NIGHT_AUDIT_ACTION": "pms:write",
}

// managerApprovalActions need an organisation approval of the exact digest.
var managerApprovalActions = map[string]bool{domainkit.ManagedPurchase: true, domainkit.ManagedService: true, domainkit.ManagedRental: true, domainkit.ManagedReturn: true, "APPLICATION_DECIDE": true, "AGREEMENT_SIGN": true, "TENANCY_NOTICE": true, "TENANCY_RENEW": true}

// managerResidential maps a residential action to a governed transition.
var managerResidential = map[string]struct{ domain, target, action string }{
	"APPLICATION_REVIEW": {"rental_application", "application_id", "SCREEN"},
	"AGREEMENT_SIGN":     {"tenancy", "tenancy_id", "SEND_FOR_SIGNATURE"},
	"TENANCY_NOTICE":     {"tenancy", "tenancy_id", "GIVE_NOTICE"},
	"TENANCY_MOVE_OUT":   {"tenancy", "tenancy_id", "END"},
	// Activation binds an organisation approval and MFA: it stays with the
	// organisation and is refused as ACTION_RESERVED_TO_ORGANISATION.
	"TENANCY_MOVE_IN": {"tenancy", "tenancy_id", "ACTIVATE"},
}

// ManagerCommandEnvelope is the signed delegated command.
type ManagerCommandEnvelope struct {
	CommandID         ids.ID         `json:"command_id"`
	AccountID         ids.ID         `json:"account_id"`
	AssignmentID      ids.ID         `json:"assignment_id"`
	PropertyID        ids.ID         `json:"property_id"`
	Action            string         `json:"action"`
	Capability        string         `json:"capability"`
	Payload           map[string]any `json:"payload"`
	Digest            string         `json:"digest"`
	ApprovalRequestID *ids.ID        `json:"approval_request_id,omitempty"`
	PerformedBy       *ids.ID        `json:"performed_by,omitempty"`
	FirmID            *ids.ID        `json:"firm_id,omitempty"`
	MembershipVersion *int64         `json:"membership_version,omitempty"`
	// StepUp: property-manager-service enforced the acting person's recent
	// step-up for this command.
	StepUp bool `json:"step_up,omitempty"`
}

// ManagerCommandReceipt is the outcome of one command id.
type ManagerCommandReceipt struct {
	CommandID  ids.ID          `json:"command_id"`
	State      string          `json:"state"`
	ReasonCode string          `json:"reason_code"`
	Message    string          `json:"message"`
	Result     json.RawMessage `json:"result"`
	CreatedAt  time.Time       `json:"created_at"`
}

// managerCommandDigest is the SHA-256 of the canonical JSON of the action,
// assignment and payload (the digest property-manager-service binds).
func managerCommandDigest(action string, assignment ids.ID, payload map[string]any) string {
	raw, _ := json.Marshal(map[string]any{"action": action, "assignment_id": assignment.String(), "payload": payload})
	var generic any
	_ = json.Unmarshal(raw, &generic)
	canonical, _ := json.Marshal(generic)
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

func managerCaller(r *http.Request) (ids.ID, error) {
	p, e := partnerCaller(r)
	if e == nil && p.Service != platform.PropertyManagerService {
		e = apperrors.PermissionDenied("Signed property-manager service required.")
	}
	return p.Delegation.OrganizationID, e
}

func loadManagerReceipt(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, org, command ids.ID) (ManagerCommandReceipt, string, ids.ID, error) {
	var rc ManagerCommandReceipt
	var digest string
	var account ids.ID
	err := q.QueryRow(ctx, `SELECT command_id,state,reason_code,message,result,created_at,digest,manager_account_id FROM delegated_command_receipts WHERE organisation_id=$1 AND command_id=$2`, org, command).
		Scan(&rc.CommandID, &rc.State, &rc.ReasonCode, &rc.Message, &rc.Result, &rc.CreatedAt, &digest, &account)
	return rc, digest, account, err
}

func managerReceiptError(rc ManagerCommandReceipt) error {
	if rc.State == "COMMITTED" {
		return nil
	}
	status := http.StatusForbidden
	if rc.State == "CONFLICT" {
		status = http.StatusConflict
	}
	return &apperrors.Error{Status: status, Code: rc.ReasonCode, Message: rc.Message}
}

// liveManagerAssignment locks the assignment and checks it delegates
// capability on property to the named manager now.
func (h *Handler) liveManagerAssignment(ctx context.Context, tx pgx.Tx, org, assignment, account, property ids.ID, capability string) (OpsRecord, error) {
	a, err := opsLock[OpsRecord](ctx, tx, "manager_assignment_refs", org, assignment)
	if err != nil {
		return a, opsNotFound(err)
	}
	if err = partnerOwns(platform.PropertyManagerService, opsDomains["manager_assignment"], a, account); err != nil {
		return a, err
	}
	caps, _ := attr(&a)["capabilities"].([]any)
	now := h.Auth.Service.Now().UTC()
	switch {
	case a.State != "ACTIVE" && a.State != "EXPIRING" || a.EndsAt == nil || !now.Before(*a.EndsAt):
		return a, apperrors.PermissionDenied("The management delegation is " + strings.ToLower(a.State) + " or out of term.")
	case a.ScopeID != property:
		return a, apperrors.PermissionDenied("The command names another property than the delegation.")
	case !slices.Contains(caps, any(capability)):
		return a, apperrors.PermissionDenied("The delegation does not grant " + capability + ".")
	}
	return a, nil
}

func (h *Handler) internalManagerCommand(w http.ResponseWriter, r *http.Request) {
	org, e := managerCaller(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in ManagerCommandEnvelope
	if !decode(w, r, &in) {
		return
	}
	if in.Payload == nil {
		in.Payload = map[string]any{}
	}
	ctx := r.Context()
	if rc, digest, account, err := loadManagerReceipt(ctx, h.Auth.Service.Pool, org, in.CommandID); err == nil {
		if account != in.AccountID || digest != in.Digest {
			reply(w, r, 0, nil, apperrors.Conflict("COMMAND_ID_REUSED", "This command id was used for a different command."))
			return
		}
		reply(w, r, 201, rc, managerReceiptError(rc))
		return
	} else if !errors.Is(err, pgx.ErrNoRows) {
		reply(w, r, 0, nil, err)
		return
	}
	if in.CommandID.ValidateV7() != nil || managerCommandDigest(in.Action, in.AssignmentID, in.Payload) != in.Digest {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A canonical command id and a digest matching its action, assignment and payload are required."))
		return
	}
	var out ManagerCommandReceipt
	decision := withServiceTx(ctx, h, func(ctx context.Context, tx pgx.Tx) error {
		capability, ok := managerCommandActions[in.Action]
		if !ok {
			return apperrors.Unprocessable("ACTION_NOT_SUPPORTED_BY_SOURCE", in.Action+" is not available for Business properties yet.")
		}
		if capability != in.Capability {
			return apperrors.PermissionDenied(in.Action + " needs " + capability + ".")
		}
		a, err := h.liveManagerAssignment(ctx, tx, org, in.AssignmentID, in.AccountID, in.PropertyID, capability)
		if err != nil {
			return err
		}
		if managerApprovalActions[in.Action] {
			if err = h.useManagerApproval(ctx, tx, org, a, in); err != nil {
				return err
			}
		}
		result, err := h.dispatchManagerCommand(ctx, tx, org, a, in)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(result)
		out = ManagerCommandReceipt{CommandID: in.CommandID, State: "COMMITTED", Result: raw, CreatedAt: h.Auth.Service.Now().UTC()}
		_, err = tx.Exec(ctx, `INSERT INTO delegated_command_receipts(organisation_id,command_id,assignment_id,property_id,manager_account_id,performed_by,action,capability,digest,approval_id,state,result,created_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'COMMITTED',$11,$12)`, org, in.CommandID, a.ID, a.ScopeID, in.AccountID, in.PerformedBy, in.Action, in.Capability, in.Digest, in.ApprovalRequestID, raw, out.CreatedAt)
		return err
	})
	if decision == nil {
		reply(w, r, 201, out, nil)
		return
	}
	var ae *apperrors.Error
	if errors.As(decision, &ae) && ae.Status >= 400 && ae.Status < 500 && ae.Status != http.StatusTooManyRequests {
		state := "DENIED"
		if ae.Status == http.StatusConflict {
			state = "CONFLICT"
		}
		msg := ae.Message
		if len(msg) > 500 {
			msg = msg[:500]
		}
		// Only for a delegation that names this manager; others leave no trace.
		_, _ = h.Auth.Service.Pool.Exec(ctx, `INSERT INTO delegated_command_receipts(organisation_id,command_id,assignment_id,property_id,manager_account_id,performed_by,action,capability,digest,state,reason_code,message)
			SELECT $1,$2,a.id,a.scope_id,$4,$5,$6,$7,$8,$9,$10,$11 FROM manager_assignment_refs a WHERE a.organisation_id=$1 AND a.id=$3 AND a.counterparty_reference=$12
			ON CONFLICT DO NOTHING`, org, in.CommandID, in.AssignmentID, in.AccountID, in.PerformedBy, in.Action, in.Capability, in.Digest, state, ae.Code, msg,
			PartnerReference(platform.PropertyManagerService, in.AccountID))
	}
	reply(w, r, 0, nil, decision)
}

// dispatchManagerCommand applies the action's Business rules in tx.
func (h *Handler) dispatchManagerCommand(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerCommandEnvelope) (any, error) {
	if domainkit.ManagedAction(in.Action) {
		return h.commitManagedSupply(ctx, tx, org, a, in)
	}
	p := in.Payload
	switch in.Action {
	case "MAINTENANCE_CREATE":
		d := opsDomains["maintenance_request"]
		title, _ := p["title"].(string)
		kind, _ := p["kind"].(string)
		reason, _ := p["reason"].(string)
		if reason == "" {
			reason = "Reported by the delegated property manager"
		}
		if !slices.Contains(d.Kinds, kind) || !opsText(title, 3, 200) || !validStaffReason(reason) {
			return nil, apperrors.InvalidRequest("payload.kind (" + strings.Join(d.Kinds, ", ") + ") and a 3-200 character payload.title are required.")
		}
		var subject *ids.ID
		if raw, _ := p["subject_id"].(string); raw != "" {
			id, err := ids.ParseV7(raw)
			if err != nil {
				return nil, apperrors.InvalidRequest("payload.subject_id must be a canonical id.")
			}
			if err = opsSubject(ctx, tx, org, d, "PROPERTY", a.ScopeID, id); err != nil {
				return nil, err
			}
			subject = &id
		}
		rid := ids.New()
		attrs := marshalCommercial(map[string]any{"delegated_by_assignment": a.ID.String(), "manager_account": in.AccountID.String(), "delegated_capability": "maintenance:write", "pm_command_id": in.CommandID.String()})
		if _, err := tx.Exec(ctx, `INSERT INTO maintenance_requests(id,organisation_id,scope_kind,scope_id,property_id,subject_id,kind,state,title,counterparty_reference,external_reference,attributes) VALUES($1,$2,'PROPERTY',$3,$3,$4,$5,'OPEN',$6,$7,$8,$9)`,
			rid, org, a.ScopeID, subject, kind, title, a.CounterpartyReference, "pm-command:"+in.CommandID.String(), attrs); err != nil {
			return nil, err
		}
		rec, err := opsGet[OpsRecord](ctx, tx, d.Table, org, rid)
		if err != nil {
			return nil, err
		}
		return rec, h.opsDomainCommit(ctx, tx, workerTenant(org), d, rec, "CREATED_BY_DELEGATED_MANAGER", "", reason)
	case "OWNER_APPROVAL_REQUEST":
		summary, _ := p["summary"].(string)
		requested, _ := p["requested_action"].(string)
		return h.insertManagerApproval(ctx, tx, org, a, ManagerApprovalRequestCreate{ApprovalRequestID: in.CommandID, AccountID: in.AccountID, AssignmentID: a.ID, PropertyID: a.ScopeID,
			Action: requested, Payload: p, Digest: in.Digest, Summary: summary, PerformedBy: in.PerformedBy})
	}
	if _, ok := managerLettingCapabilities[in.Action]; ok {
		return h.dispatchManagerLetting(ctx, tx, org, a, in)
	}
	if _, ok := managerHotelCapabilities[in.Action]; ok {
		return h.dispatchManagerHotel(ctx, tx, org, a, in)
	}
	if action, ok := managerWorkOrder[in.Action]; ok {
		id, err := payloadID(p, "request_id")
		if err != nil {
			return nil, err
		}
		switch action {
		case "":
			return nil, apperrors.Unprocessable("ACTION_RESERVED_TO_ORGANISATION", "Business work-order spend changes are approved by organisation staff (exact approval and MFA); propose them as an approval request.")
		case "RECOMMEND":
			return h.managerWorkOrderRecommendation(ctx, tx, org, a, in, id)
		}
		return h.managerTransition(ctx, tx, org, a, in, "work_order", id, action)
	}
	switch in.Action {
	case "SHORTLET_CHECK_IN", "SHORTLET_CHECK_OUT", "SHORTLET_BOOKING_CHANGE":
		return nil, apperrors.Unprocessable("ACTION_RESERVED_TO_ORGANISATION", "Arrivals, departures and booking changes on a Business property involve guest identity and payment and are handled by the organisation's front desk; use the hotel actions for rooms, housekeeping and guest requests.")
	case "SHORTLET_TURNOVER":
		room, err := payloadID(p, "room_id")
		if err != nil {
			return nil, err
		}
		return h.managerOpsCreate(ctx, tx, org, a, in, "housekeeping_task", OpsRecordCreate{SubjectID: &room, Kind: "TURNOVER", Title: payloadText(p, "title", "Turnover cleaning"),
			Attributes: map[string]any{"booking_id": p["booking_id"]}})
	case "AGREEMENT_PREPARE":
		tid, err := payloadID(p, "tenancy_id")
		if err != nil {
			return nil, err
		}
		ten, err := opsGet[OpsRecord](ctx, tx, "tenancies", org, tid)
		if err != nil || ten.PropertyID == nil || *ten.PropertyID != a.ScopeID {
			return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
		}
		kind := map[string]string{"RESIDENTIAL": "RESIDENTIAL_TENANCY", "RESIDENTIAL_TENANCY": "RESIDENTIAL_TENANCY", "AMENDMENT": "AMENDMENT"}[payloadText(p, "agreement_kind", "RESIDENTIAL_TENANCY")]
		if kind == "" {
			return nil, apperrors.InvalidRequest("payload.agreement_kind must be RESIDENTIAL_TENANCY or AMENDMENT.")
		}
		return h.managerOpsCreate(ctx, tx, org, a, in, "agreement", OpsRecordCreate{SubjectID: &tid, Kind: kind, Title: payloadText(p, "title", "Agreement for "+ten.Title),
			CounterpartyReference: ten.CounterpartyReference})
	}
	if in.Action == "TENANCY_RENEW" {
		return h.managerRenewal(ctx, tx, org, a, in)
	}
	if t, ok := managerResidential[in.Action]; ok {
		raw, _ := p[t.target].(string)
		id, err := ids.ParseV7(raw)
		if err != nil {
			return nil, apperrors.InvalidRequest("payload." + t.target + " must be a canonical id.")
		}
		return h.managerTransition(ctx, tx, org, a, in, t.domain, id, t.action)
	}
	switch in.Action {
	case "APPLICATION_RECOMMEND", "APPLICATION_DECIDE":
		raw, _ := p["application_id"].(string)
		id, err := ids.ParseV7(raw)
		if err != nil {
			return nil, apperrors.InvalidRequest("payload.application_id must be a canonical id.")
		}
		if in.Action == "APPLICATION_DECIDE" {
			decision, _ := p["decision"].(string)
			action := map[string]string{"APPROVE": "APPROVE", "REJECT": "REJECT"}[decision]
			if action == "" {
				return nil, apperrors.InvalidRequest("payload.decision must be APPROVE or REJECT.")
			}
			return h.managerTransition(ctx, tx, org, a, in, "rental_application", id, action)
		}
		return h.managerRecommendation(ctx, tx, org, a, in, id)
	}
	return nil, apperrors.Unprocessable("ACTION_NOT_SUPPORTED_BY_SOURCE", in.Action+" is not available for Business properties yet.")
}

func checkDelegatedVersion(in ManagerCommandEnvelope, record OpsRecord) error {
	if _, supplied := in.Payload["version"]; !supplied {
		return nil
	}
	v, ok := hotelInt(in.Payload, "version")
	if !ok || v < 1 {
		return apperrors.InvalidRequest("Choose a current record version.")
	}
	if v != record.Version {
		return apperrors.Conflict("VERSION_CONFLICT", "The record changed. Review it again.")
	}
	return nil
}

// managerTransition applies a governed transition for a delegated manager
// with the same rules as staff (allowed states, evidence, reference,
// separation of duties); transitions bound to a staff approval or recent MFA
// stay with organisation staff.
func (h *Handler) managerTransition(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerCommandEnvelope, domain string, id ids.ID, action string) (any, error) {
	d := opsDomains[domain]
	rule := d.Transitions[action]
	if rule.Approval != nil || rule.MFA {
		return nil, apperrors.Unprocessable("ACTION_RESERVED_TO_ORGANISATION", action+" needs organisation staff approval and stays with the organisation.")
	}
	rec, err := opsLock[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil {
		return nil, opsNotFound(err)
	}
	if rec.PropertyID == nil || *rec.PropertyID != a.ScopeID {
		return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	}
	if domain == "viewing" || domain == "rental_application" || domain == "tenancy" {
		if err := checkDelegatedVersion(in, rec); err != nil {
			return nil, err
		}
	}
	if rule.Distinct {
		// Staff foreign keys cannot identify external managers. Use the signed
		// prior receipt, never an actor supplied in the proposed command payload.
		actor := in.AccountID
		if in.PerformedBy != nil {
			actor = *in.PerformedBy
		}
		var fields map[string]any
		_ = json.Unmarshal(rec.Attributes, &fields)
		if previous, ok := fields["last_manager_command"].(string); ok {
			id, e := ids.ParseV7(previous)
			if e != nil {
				return nil, apperrors.PermissionDenied("Verify the previous reviewer with the organisation.")
			}
			var reviewer ids.ID
			e = tx.QueryRow(ctx, "SELECT COALESCE(performed_by,manager_account_id) FROM delegated_command_receipts WHERE organisation_id=$1 AND property_id=$2 AND command_id=$3 AND state='COMMITTED'", org, a.ScopeID, id).Scan(&reviewer)
			if e != nil || reviewer == actor {
				return nil, apperrors.PermissionDenied("A different authorised person must perform this action.")
			}
		}
		if rec.LastActorID != nil && *rec.LastActorID == actor || rec.AssignedTo != nil && *rec.AssignedTo == actor {
			return nil, apperrors.PermissionDenied("A different authorised person must perform this action.")
		}
	}
	if !slices.Contains(rule.From, rec.State) {
		return nil, apperrors.Conflict("INVALID_TRANSITION", action+" is not allowed from "+rec.State+".")
	}
	var evidence []ids.ID
	_ = json.Unmarshal(rec.EvidenceRefs, &evidence)
	if raw, ok := in.Payload["evidence_refs"].([]any); ok {
		for _, v := range raw {
			s, _ := v.(string)
			e, err := ids.ParseV7(s)
			if err != nil {
				return nil, apperrors.InvalidRequest("payload.evidence_refs must be canonical Media ids.")
			}
			evidence = append(evidence, e)
		}
	}
	if rule.Evidence && len(evidence) == len(evidenceOf(rec)) {
		return nil, apperrors.InvalidRequest(action + " requires Media evidence references (payload.evidence_refs).")
	}
	reference := rec.ExternalReference
	if rule.Reference {
		reference = "pm-command:" + in.CommandID.String()
	}
	reason, _ := in.Payload["reason"].(string)
	if !validStaffReason(reason) {
		reason = "Delegated property manager action " + in.Action
	}
	terminal := !slices.ContainsFunc(d.Edges, func(e string) bool { return strings.HasPrefix(e, rule.To+">") })
	attrs := map[string]any{}
	_ = json.Unmarshal(rec.Attributes, &attrs)
	attrs["last_manager_command"] = in.CommandID.String()
	if _, err = tx.Exec(ctx, `UPDATE `+d.Table+` SET state=$3,external_reference=$4,attributes=$5,evidence_refs=$6,last_action=$7,closed_at=CASE WHEN $8 THEN now() ELSE closed_at END,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`,
		org, id, rule.To, reference, marshalCommercial(attrs), marshalCommercial(evidence), action, terminal); err != nil {
		return nil, err
	}
	out, err := opsGet[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil {
		return nil, err
	}
	if hook := opsHooks[d.Key]; hook != nil {
		if err = hook(ctx, tx, h, workerTenant(org), d, &out, "after:"+action, &OpsRecordTransition{Action: action, Reason: reason, EvidenceRefs: evidence}); err != nil {
			return nil, err
		}
	}
	return out, h.opsDomainCommit(ctx, tx, workerTenant(org), d, out, action, rec.State, reason+" (manager "+in.AccountID.String()+")")
}

func evidenceOf(rec OpsRecord) []ids.ID {
	var out []ids.ID
	_ = json.Unmarshal(rec.EvidenceRefs, &out)
	return out
}

// managerRecommendation records the manager's recommendation on an
// application (no state change; the decision stays a separate action).
func (h *Handler) managerRecommendation(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerCommandEnvelope, id ids.ID) (any, error) {
	d := opsDomains["rental_application"]
	rec, err := opsLock[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil {
		return nil, opsNotFound(err)
	}
	if rec.PropertyID == nil || *rec.PropertyID != a.ScopeID {
		return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	}
	if err := checkDelegatedVersion(in, rec); err != nil {
		return nil, err
	}
	if rec.State != "SCREENING" && rec.State != "SUBMITTED" {
		return nil, apperrors.Conflict("INVALID_TRANSITION", "This application is no longer available for screening.")
	}
	outcome, _ := in.Payload["outcome"].(string)
	criterion, _ := in.Payload["criterion"].(string)
	if !opsText(outcome, 2, 60) || !opsText(criterion, 2, 120) {
		return nil, apperrors.InvalidRequest("payload.criterion and payload.outcome are required.")
	}
	attrs := map[string]any{}
	_ = json.Unmarshal(rec.Attributes, &attrs)
	attrs["manager_recommendation"] = map[string]any{"criterion": criterion, "outcome": outcome, "note": in.Payload["note"], "command_id": in.CommandID.String(), "manager": in.AccountID.String()}
	if _, err = tx.Exec(ctx, `UPDATE `+d.Table+` SET attributes=$3,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, org, id, marshalCommercial(attrs)); err != nil {
		return nil, err
	}
	out, err := opsGet[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil {
		return nil, err
	}
	return out, h.opsDomainCommit(ctx, tx, workerTenant(org), d, out, "MANAGER_RECOMMENDATION", rec.State, "Delegated manager recommendation")
}

// useManagerApproval checks the cited organisation approval is APPROVED for
// this exact command and consumes it (one approval, one command).
func (h *Handler) useManagerApproval(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerCommandEnvelope) error {
	if in.ApprovalRequestID == nil {
		return apperrors.Conflict("APPROVAL_REQUIRED", in.Action+" needs the organisation's approval of this exact action.")
	}
	v, err := scanManagerApproval(tx.QueryRow(ctx, `SELECT `+managerApprovalCols+` FROM manager_approval_requests WHERE organisation_id=$1 AND id=$2 AND assignment_id=$3 FOR UPDATE`, org, *in.ApprovalRequestID, a.ID))
	if err != nil {
		return err
	}
	switch {
	case v.State != "APPROVED" || !v.ExpiresAt.After(h.Auth.Service.Now()):
		return apperrors.Conflict("APPROVAL_NOT_APPROVED", "The approval request is "+v.State+".")
	case v.Digest != in.Digest || v.Action != in.Action:
		return apperrors.Conflict("APPROVAL_DIGEST_MISMATCH", "The approval covers a different action or payload.")
	}
	if domainkit.ManagedAction(in.Action) {
		t, ok := domainkit.ParseManagedTerms(in.Action, in.Payload, h.Auth.Service.Now())
		if !ok || v.AmountMinor == nil || *v.AmountMinor != t.Amount || v.Currency == nil || *v.Currency != t.Currency || !v.ExpiresAt.After(h.Auth.Service.Now()) || v.ManagerAccountID != in.AccountID || v.PropertyID != a.ScopeID {
			return managedDenied()
		}
	}
	_, err = tx.Exec(ctx, `UPDATE manager_approval_requests SET state='USED',version=version+1 WHERE organisation_id=$1 AND id=$2`, org, v.ID)
	return err
}

func (h *Handler) internalManagerCommandGet(w http.ResponseWriter, r *http.Request) {
	org, e := managerCaller(r)
	id, ie := ids.ParseV7(chi.URLParam(r, "id"))
	account, ae := ids.ParseV7(r.URL.Query().Get("account_id"))
	if e == nil && (ie != nil || ae != nil) {
		e = apperrors.InvalidRequest("Canonical command and account identifiers are required.")
	}
	var rc ManagerCommandReceipt
	if e == nil {
		var owner ids.ID
		rc, _, owner, e = loadManagerReceipt(r.Context(), h.Auth.Service.Pool, org, id)
		if errors.Is(e, pgx.ErrNoRows) || e == nil && owner != account {
			e = apperrors.NotFound("COMMAND_NOT_FOUND", "Command not found.")
		}
	}
	reply(w, r, 200, rc, e)
}

// ---- approval requests ----

// ManagerApprovalRequestCreate is a manager's request for the organisation's
// approval of one exact action.
type ManagerApprovalRequestCreate struct {
	ApprovalRequestID ids.ID         `json:"approval_request_id"`
	AccountID         ids.ID         `json:"account_id"`
	AssignmentID      ids.ID         `json:"assignment_id"`
	PropertyID        ids.ID         `json:"property_id"`
	Action            string         `json:"action"`
	Payload           map[string]any `json:"payload"`
	Digest            string         `json:"digest"`
	AmountMinor       *int64         `json:"amount_minor,omitempty"`
	Currency          *string        `json:"currency,omitempty"`
	Summary           string         `json:"summary"`
	PerformedBy       *ids.ID        `json:"performed_by,omitempty"`
}

// ManagerApprovalRequest is an approval request.
type ManagerApprovalRequest struct {
	ID               ids.ID          `json:"id"`
	AssignmentID     ids.ID          `json:"assignment_id"`
	PropertyID       ids.ID          `json:"property_id"`
	ManagerAccountID ids.ID          `json:"manager_account_id"`
	Action           string          `json:"action"`
	Payload          json.RawMessage `json:"payload"`
	Digest           string          `json:"digest"`
	AmountMinor      *int64          `json:"amount_minor"`
	Currency         *string         `json:"currency"`
	Summary          string          `json:"summary"`
	State            string          `json:"state"`
	DecidedAt        *time.Time      `json:"decided_at"`
	ExpiresAt        time.Time       `json:"expires_at"`
	Version          int64           `json:"version"`
	CreatedAt        time.Time       `json:"created_at"`
}

const managerApprovalCols = `id,assignment_id,property_id,manager_account_id,action,payload,digest,amount_minor,currency,summary,
	CASE WHEN state IN ('PENDING','APPROVED') AND expires_at<=now() THEN 'EXPIRED' ELSE state END,decided_at,expires_at,version,created_at`

func scanManagerApproval(row pgx.Row) (ManagerApprovalRequest, error) {
	var v ManagerApprovalRequest
	err := row.Scan(&v.ID, &v.AssignmentID, &v.PropertyID, &v.ManagerAccountID, &v.Action, &v.Payload, &v.Digest, &v.AmountMinor, &v.Currency, &v.Summary, &v.State, &v.DecidedAt, &v.ExpiresAt, &v.Version, &v.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, apperrors.NotFound("APPROVAL_NOT_FOUND", "Approval request not found.")
	}
	return v, err
}

func (h *Handler) insertManagerApproval(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerApprovalRequestCreate) (ManagerApprovalRequest, error) {
	summary := strings.TrimSpace(in.Summary)
	if !opsText(summary, 3, 500) || !opsText(in.Action, 3, 64) || in.AmountMinor != nil && (*in.AmountMinor < 0 || in.Currency == nil || !validCurrency(*in.Currency)) {
		return ManagerApprovalRequest{}, apperrors.InvalidRequest("An action, a 3-500 character summary and, with an amount, a valid currency are required.")
	}
	raw, _ := json.Marshal(in.Payload)
	if _, err := tx.Exec(ctx, `INSERT INTO manager_approval_requests(id,organisation_id,assignment_id,property_id,manager_account_id,performed_by,action,payload,digest,amount_minor,currency,summary,expires_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT (id) DO NOTHING`, in.ApprovalRequestID, org, a.ID, a.ScopeID, in.AccountID, in.PerformedBy, in.Action, raw, in.Digest,
		in.AmountMinor, in.Currency, summary, h.Auth.Service.Now().Add(7*24*time.Hour)); err != nil {
		return ManagerApprovalRequest{}, err
	}
	v, err := scanManagerApproval(tx.QueryRow(ctx, `SELECT `+managerApprovalCols+` FROM manager_approval_requests WHERE organisation_id=$1 AND id=$2`, org, in.ApprovalRequestID))
	if err == nil && (v.Digest != in.Digest || v.ManagerAccountID != in.AccountID) {
		err = apperrors.Conflict("APPROVAL_ID_REUSED", "This approval request id was used for a different request.")
	}
	return v, err
}

func (h *Handler) internalManagerApprovalCreate(w http.ResponseWriter, r *http.Request) {
	org, e := managerCaller(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in ManagerApprovalRequestCreate
	if !decode(w, r, &in) {
		return
	}
	if in.Payload == nil {
		in.Payload = map[string]any{}
	}
	if in.ApprovalRequestID.ValidateV7() != nil || managerCommandDigest(in.Action, in.AssignmentID, in.Payload) != in.Digest {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A canonical approval request id and a digest matching its action, assignment and payload are required."))
		return
	}
	var out ManagerApprovalRequest
	e = withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) error {
		// The manager must hold the capability of the action to be approved.
		capability := managerCommandActions[in.Action]
		if capability == "" {
			capability = "listings:read"
		}
		a, err := h.liveManagerAssignment(ctx, tx, org, in.AssignmentID, in.AccountID, in.PropertyID, capability)
		if err != nil {
			return err
		}
		out, err = h.insertManagerApproval(ctx, tx, org, a, in)
		return err
	})
	reply(w, r, 201, out, e)
}

func (h *Handler) internalManagerApprovalGet(w http.ResponseWriter, r *http.Request) {
	org, e := managerCaller(r)
	id, ie := ids.ParseV7(chi.URLParam(r, "id"))
	account, ae := ids.ParseV7(r.URL.Query().Get("account_id"))
	if e == nil && (ie != nil || ae != nil) {
		e = apperrors.InvalidRequest("Canonical approval request and account identifiers are required.")
	}
	var v ManagerApprovalRequest
	if e == nil {
		v, e = scanManagerApproval(h.Auth.Service.Pool.QueryRow(r.Context(), `SELECT `+managerApprovalCols+` FROM manager_approval_requests WHERE organisation_id=$1 AND id=$2 AND manager_account_id=$3`, org, id, account))
	}
	reply(w, r, 200, v, e)
}

// ManagerApprovalWithdraw is a manager's withdrawal of its own request.
type ManagerApprovalWithdraw struct {
	AccountID ids.ID `json:"account_id"`
	Reason    string `json:"reason,omitempty"`
}

// internalManagerApprovalWithdraw lets the manager withdraw its own pending
// approval request (idempotent); a decided, used or expired request cannot
// be withdrawn.
func (h *Handler) internalManagerApprovalWithdraw(w http.ResponseWriter, r *http.Request) {
	org, e := managerCaller(r)
	id, ie := ids.ParseV7(chi.URLParam(r, "id"))
	var in ManagerApprovalWithdraw
	if e == nil && !decode(w, r, &in) {
		return
	}
	if e == nil && (ie != nil || in.AccountID.ValidateV7() != nil || len(in.Reason) > 500) {
		e = apperrors.InvalidRequest("Canonical approval request and account identifiers are required (reason at most 500 characters).")
	}
	var v ManagerApprovalRequest
	if e == nil {
		e = pgx.BeginTxFunc(r.Context(), h.Auth.Service.Pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
			ctx := r.Context()
			cur, err := scanManagerApproval(tx.QueryRow(ctx, `SELECT `+managerApprovalCols+` FROM manager_approval_requests WHERE organisation_id=$1 AND id=$2 AND manager_account_id=$3 FOR UPDATE`, org, id, in.AccountID))
			if err != nil {
				return err
			}
			switch cur.State {
			case "WITHDRAWN":
				v = cur
				return nil
			case "PENDING":
			default:
				return apperrors.Conflict("APPROVAL_DECIDED", "The approval request is "+cur.State+".")
			}
			note := "Withdrawn by the manager"
			if reason := strings.TrimSpace(in.Reason); reason != "" {
				note += ": " + reason
			}
			if len(note) > 1000 {
				note = note[:1000]
			}
			if _, err = tx.Exec(ctx, `UPDATE manager_approval_requests SET state='WITHDRAWN',decided_at=now(),decision_note=$3,version=version+1 WHERE organisation_id=$1 AND id=$2`, org, id, note); err != nil {
				return err
			}
			v, err = scanManagerApproval(tx.QueryRow(ctx, `SELECT `+managerApprovalCols+` FROM manager_approval_requests WHERE organisation_id=$1 AND id=$2`, org, id))
			return err
		})
	}
	reply(w, r, 200, v, e)
}

// managerRenewal offers renewed terms for a live tenancy of the delegated
// property (the organisation approved this exact offer): an OFFERED renewal
// case, one live per tenancy; the tenant's answer and completion follow the
// renewal lifecycle.
func (h *Handler) managerRenewal(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerCommandEnvelope) (any, error) {
	p := in.Payload
	tid, err := payloadID(p, "tenancy_id")
	if err != nil {
		return nil, err
	}
	ten, err := opsLock[OpsRecord](ctx, tx, "tenancies", org, tid)
	if err != nil || ten.PropertyID == nil || *ten.PropertyID != a.ScopeID {
		return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	}
	if ten.State != "ACTIVE" && ten.State != "NOTICE_GIVEN" {
		return nil, apperrors.Conflict("INVALID_TRANSITION", "Only a live tenancy can be renewed.")
	}
	amount, ok := hotelInt(p, "amount_minor")
	currency, _ := p["currency"].(string)
	ends, terr := time.Parse(time.RFC3339, payloadText(p, "ends_at", ""))
	if !ok || amount < 1 || !validCurrency(currency) || terr != nil || !ends.After(h.Auth.Service.Now()) {
		return nil, apperrors.InvalidRequest("payload.amount_minor, payload.currency and a future payload.ends_at (offer deadline) are required.")
	}
	if ten.Currency != nil && *ten.Currency != currency {
		return nil, apperrors.Unprocessable("CURRENCY_MISMATCH", "The tenancy is in "+*ten.Currency+".")
	}
	d := opsDomains["renewal_case"]
	id := ids.New()
	attrs := marshalCommercial(map[string]any{"delegated_by_assignment": a.ID.String(), "manager_account": in.AccountID.String(), "pm_command_id": in.CommandID.String(), "terms": p["terms"]})
	if _, err = tx.Exec(ctx, `INSERT INTO renewal_cases(id,organisation_id,scope_kind,scope_id,property_id,subject_id,kind,state,title,amount_minor,currency,ends_at,external_reference,attributes) VALUES($1,$2,'PROPERTY',$3,$3,$4,'RESIDENTIAL','OPEN',$5,$6,$7,$8,$9,$10)`,
		id, org, a.ScopeID, tid, "Renewal of "+ten.Title, amount, currency, ends, "pm-command:"+in.CommandID.String(), attrs); err != nil {
		if strings.Contains(err.Error(), "one_live") {
			return nil, apperrors.Conflict("RENEWAL_ALREADY_OPEN", "This tenancy already has a live renewal.")
		}
		return nil, err
	}
	rec, err := opsGet[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil {
		return nil, err
	}
	if err = h.opsDomainCommit(ctx, tx, workerTenant(org), d, rec, "CREATED_BY_DELEGATED_MANAGER", "", "Renewal opened by the delegated manager"); err != nil {
		return nil, err
	}
	return h.managerTransition(ctx, tx, org, a, in, "renewal_case", id, "OFFER")
}

// managerWorkOrder maps PM maintenance actions to Business work-order
// transitions ("" = reserved to the organisation).
var managerWorkOrder = map[string]string{"MAINTENANCE_QUOTE_REQUEST": "REQUEST_QUOTE", "MAINTENANCE_QUOTE_RECOMMEND": "RECOMMEND", "MAINTENANCE_APPROVE": "APPROVE",
	"MAINTENANCE_ASSIGN": "ASSIGN", "MAINTENANCE_COMPLETE": "COMPLETE", "MAINTENANCE_REWORK": "REWORK", "MAINTENANCE_CHANGE_ORDER": ""}

// managerWorkOrderRecommendation records the manager's recommended vendor
// quote on a work order (advice; approval stays with the organisation).
func (h *Handler) managerWorkOrderRecommendation(ctx context.Context, tx pgx.Tx, org ids.ID, a OpsRecord, in ManagerCommandEnvelope, id ids.ID) (any, error) {
	d := opsDomains["work_order"]
	rec, err := opsLock[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil || rec.PropertyID == nil || *rec.PropertyID != a.ScopeID {
		return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
	}
	quote, err := payloadID(in.Payload, "quote_id")
	if err != nil {
		return nil, err
	}
	var ok bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendor_quote_refs WHERE organisation_id=$1 AND id=$2 AND parent_id=$3)`, org, quote, id).Scan(&ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "The quote is not one of this work order's.")
	}
	attrs := map[string]any{}
	_ = json.Unmarshal(rec.Attributes, &attrs)
	attrs["manager_recommendation"] = map[string]any{"quote_id": quote.String(), "note": in.Payload["note"], "command_id": in.CommandID.String(), "manager": in.AccountID.String()}
	if _, err = tx.Exec(ctx, `UPDATE work_orders SET attributes=$3,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, org, id, marshalCommercial(attrs)); err != nil {
		return nil, err
	}
	out, err := opsGet[OpsRecord](ctx, tx, d.Table, org, id)
	if err != nil {
		return nil, err
	}
	return out, h.opsDomainCommit(ctx, tx, workerTenant(org), d, out, "MANAGER_RECOMMENDATION", rec.State, "Delegated manager quote recommendation")
}
