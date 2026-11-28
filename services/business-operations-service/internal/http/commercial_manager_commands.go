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

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// managerCommandActions are the delegated actions with a handler here and
// the delegated capability each needs.
var managerCommandActions = map[string]string{
	"MAINTENANCE_CREATE":     "maintenance:write",
	"OWNER_APPROVAL_REQUEST": "listings:read",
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
	return nil, apperrors.Unprocessable("ACTION_NOT_SUPPORTED_BY_SOURCE", in.Action+" is not available for Business properties yet.")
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
	CASE WHEN state='PENDING' AND expires_at<=now() THEN 'EXPIRED' ELSE state END,decided_at,expires_at,version,created_at`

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
		a, err := h.liveManagerAssignment(ctx, tx, org, in.AssignmentID, in.AccountID, in.PropertyID, "listings:read")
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
