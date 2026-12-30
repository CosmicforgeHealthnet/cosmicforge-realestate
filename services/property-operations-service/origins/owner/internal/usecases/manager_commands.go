package usecases

// Typed delegated commands from property-manager-service (property-manager
// spec §§8, 14, 22; PM-05). This service is the authority for every action a
// manager takes on an owner's property: a command is re-authorized here
// against the live assignment (manager, state, term, property), its current
// permission version and capability, an owner approval for the exact digest
// when the action needs one, and the owner policy of the domain handler it
// dispatches to — all in the transaction that applies it. Each command id
// has one receipt (committed or refused) so a resend is safe and PM can read
// the outcome back. Actions without a handler here are refused explicitly
// (ACTION_NOT_SUPPORTED_BY_SOURCE); nothing is simulated.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// ownerAction is an action this service implements for managers.
type ownerAction struct {
	Capability authz.Capability
	Approval   bool // an APPROVED owner approval for the exact digest is required
}

// ownerActions are the delegated actions with a handler here.
var ownerActions = map[string]ownerAction{
	domainkit.ManagedPurchase:      {Capability: authz.CapMaintenanceApprove, Approval: true},
	domainkit.ManagedService:       {Capability: authz.CapMaintenanceApprove, Approval: true},
	domainkit.ManagedRental:        {Capability: authz.CapMaintenanceApprove, Approval: true},
	domainkit.ManagedReturn:        {Capability: authz.CapMaintenanceApprove, Approval: true},
	"LISTING_PAUSE":                {Capability: authz.CapListingPause},
	"LISTING_AVAILABILITY_CONFIRM": {Capability: authz.CapAvailability},
	"MAINTENANCE_CREATE":           {Capability: authz.CapMaintenanceReq},
	"MAINTENANCE_APPROVE":          {Capability: authz.CapMaintenanceApprove},
	"ACCESS_ISSUE":                 {Capability: authz.CapAccessGrant},
	"ACCESS_REVOKE":                {Capability: authz.CapAccessRevoke},
	"OWNER_APPROVAL_REQUEST":       {Capability: authz.CapPropertyView},
	"TENANCY_NOTICE":               {Capability: authz.CapNoticesIssue, Approval: true},
	// PM-07 listing, viewing and tenant lifecycle.
	"LISTING_CREATE":        {Capability: authz.CapListingManage},
	"LISTING_EDIT":          {Capability: authz.CapListingManage},
	"LISTING_PUBLISH":       {Capability: authz.CapListingPublish},
	"VIEWING_CREATE":        {Capability: authz.CapViewingsManage},
	"VIEWING_CONFIRM":       {Capability: authz.CapViewingsManage},
	"VIEWING_RESCHEDULE":    {Capability: authz.CapViewingsManage},
	"VIEWING_CANCEL":        {Capability: authz.CapViewingsManage},
	"VIEWING_ATTEND":        {Capability: authz.CapViewingsManage},
	"VIEWING_COMPLETE":      {Capability: authz.CapViewingsManage},
	"APPLICATION_REVIEW":    {Capability: authz.CapApplicationReview},
	"APPLICATION_RECOMMEND": {Capability: authz.CapApplicationReview},
	"APPLICATION_DECIDE":    {Capability: authz.CapApplicationDecide, Approval: true},
	"AGREEMENT_PREPARE":     {Capability: authz.CapAgreementsManage},
	"AGREEMENT_SIGN":        {Capability: authz.CapAgreementsManage, Approval: true},
	"TENANCY_MOVE_IN":       {Capability: authz.CapTenancyManage},
	"TENANCY_RENEW":         {Capability: authz.CapTenancyManage, Approval: true},
	"TENANCY_MOVE_OUT":      {Capability: authz.CapTenancyManage},
	// PM-08 maintenance, commercial and sale coordination; PM-09 short-let.
	"MAINTENANCE_QUOTE_REQUEST": {Capability: authz.CapMaintenanceReq},
	"MAINTENANCE_COMPLETE":      {Capability: authz.CapMaintenanceReq},
	"MAINTENANCE_REWORK":        {Capability: authz.CapMaintenanceReq},
	"COMMERCIAL_SERVICE_CHARGE": {Capability: authz.CapServiceCharges, Approval: true},
	"COMMERCIAL_RENEWAL":        {Capability: authz.CapAgreementsManage, Approval: true},
	"SALE_OFFER":                {Capability: authz.CapOffersManage, Approval: true},
	"SALE_CONDITION":            {Capability: authz.CapOffersManage},
	"SALE_HANDOVER":             {Capability: authz.CapOffersManage, Approval: true},
	"SHORTLET_BOOKING_CHANGE":   {Capability: authz.CapShortletBookings},
	"SHORTLET_CHECK_IN":         {Capability: authz.CapShortletManage},
	"SHORTLET_CHECK_OUT":        {Capability: authz.CapShortletManage},
	"SHORTLET_TURNOVER":         {Capability: authz.CapShortletManage},
	"SHORTLET_RATE":             {Capability: authz.CapPricingManage, Approval: true},
	// PM-08 maintenance, commercial, land and professional coordination.
	"MAINTENANCE_QUOTE_RECOMMEND":   {Capability: authz.CapMaintenanceReq},
	"MAINTENANCE_ASSIGN":            {Capability: authz.CapMaintenanceApprove},
	"MAINTENANCE_CHANGE_ORDER":      {Capability: authz.CapMaintenanceApprove},
	"LAND_INSPECT":                  {Capability: authz.CapPropertyView},
	"LAND_ISSUE_REPORT":             {Capability: authz.CapPropertyView},
	"COMMERCIAL_INSPECT":            {Capability: authz.CapPropertyView},
	"COMMERCIAL_FIT_OUT":            {Capability: authz.CapPropertyEdit, Approval: true},
	"PROFESSIONAL_REQUEST":          {Capability: authz.CapProfessionals},
	"PROFESSIONAL_DATA_ROOM_GRANT":  {Capability: authz.CapProfessionals},
	"PROFESSIONAL_DATA_ROOM_REVOKE": {Capability: authz.CapProfessionals},
	"INSURANCE_INCIDENT":            {Capability: authz.CapPropertyEdit},
	"ACCESS_KEY_TRANSFER":           {Capability: authz.CapAccessGrant, Approval: true},
}

// commandDigest is the SHA-256 of the canonical JSON of the action, the
// assignment and the payload (the same digest property-manager-service binds).
func commandDigest(action string, assignment ids.ID, payload map[string]any) string {
	raw, _ := json.Marshal(map[string]any{"action": action, "assignment_id": assignment.String(), "payload": payload})
	var generic any
	_ = json.Unmarshal(raw, &generic)
	canonical, _ := json.Marshal(generic)
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// DelegatedCommandInput is the signed command envelope.
type DelegatedCommandInput struct {
	CommandID         ids.ID         `json:"command_id" v:"required"`
	AssignmentID      ids.ID         `json:"assignment_id" v:"required"`
	PropertyID        ids.ID         `json:"property_id" v:"required"`
	Action            string         `json:"action" v:"required,max=64"`
	Capability        string         `json:"capability" v:"required,max=64"`
	Payload           map[string]any `json:"payload"`
	Digest            string         `json:"digest" v:"required,max=64"`
	PermissionVersion *int32         `json:"permission_version,omitempty"`
	ApprovalRequestID *ids.ID        `json:"approval_request_id,omitempty"`
	PerformedBy       *ids.ID        `json:"performed_by,omitempty" doc:"The PM account that acted (firm staff), recorded for audit"`
	AccountID         *ids.ID        `json:"account_id,omitempty" doc:"The manager account named on the assignment (must equal the delegated actor)"`
	FirmID            *ids.ID        `json:"firm_id,omitempty"`
	MembershipVersion *int64         `json:"membership_version,omitempty"`
	StepUp            bool           `json:"step_up,omitempty" doc:"property-manager-service enforced the acting person's recent step-up for this command"`
}

// CommandReceipt is the outcome of one command id.
type CommandReceipt struct {
	CommandID  ids.ID          `json:"command_id"`
	State      string          `json:"state"`
	ReasonCode *string         `json:"reason_code"`
	Message    *string         `json:"message"`
	Result     json.RawMessage `json:"result"`
	CreatedAt  time.Time       `json:"created_at"`
}

// managerActor requires property-manager-service delegating a manager.
func managerActor(subj authz.Subject) (ids.ID, error) {
	if subj.Kind != authz.KindService || subj.Service != platform.PropertyManagerService || subj.ActorDomain != platform.DomainPropertyManager || subj.ActorID.IsZero() {
		return ids.Nil, apperrors.PermissionDenied("Only property-manager-service, acting for a manager, may send delegated commands.")
	}
	return subj.ActorID, nil
}

// liveManagerAssignment loads the assignment for the manager and checks it
// is ACTIVE/EXPIRING, in term and on the property.
func (s *Service) liveManagerAssignment(ctx context.Context, q db.DBTX, manager, assignment, property ids.ID) (db.ManagerAssignment, db.ManagerPermission, error) {
	return s.liveAssignmentForSource(ctx, q, platform.DomainPropertyManager, manager, assignment, property)
}
func (s *Service) liveAssignmentForSource(ctx context.Context, q db.DBTX, source platform.Domain, manager, assignment, property ids.ID) (db.ManagerAssignment, db.ManagerPermission, error) {
	a, err := s.q.GetManagerAssignment(ctx, q, assignment)
	if isNoRows(err) || err == nil && (a.ManagerDomain != string(source) || a.ManagerRefID != manager) {
		return a, db.ManagerPermission{}, notFound(AggAssignment)
	}
	if err != nil {
		return a, db.ManagerPermission{}, err
	}
	now := s.now()
	if (a.Status != "ACTIVE" && a.Status != "EXPIRING") || now.Before(a.StartsAt) || !now.Before(a.EndsAt) {
		return a, db.ManagerPermission{}, apperrors.PermissionDenied("The manager assignment is " + strings.ToLower(a.Status) + " or out of term.")
	}
	if a.PropertyID != property {
		return a, db.ManagerPermission{}, apperrors.PermissionDenied("The command names another property than the assignment.")
	}
	perm, err := s.q.GetManagerPermission(ctx, q, db.GetManagerPermissionParams{AssignmentID: a.ID, VersionNo: a.CurrentPermissionVersion})
	return a, perm, err
}

func (s *Service) storedReceipt(ctx context.Context, q db.DBTX, command ids.ID) (CommandReceipt, string, ids.ID, error) {
	var r CommandReceipt
	var digest string
	var manager ids.ID
	err := q.QueryRow(ctx, `SELECT command_id,state,reason_code,message,result,created_at,digest,manager_ref_id FROM delegated_command_receipts WHERE command_id=$1`, command).
		Scan(&r.CommandID, &r.State, &r.ReasonCode, &r.Message, &r.Result, &r.CreatedAt, &digest, &manager)
	return r, digest, manager, err
}

// ReceiveDelegatedCommand re-authorizes and applies one command (or returns
// the stored receipt of an earlier delivery).
func (s *Service) ReceiveDelegatedCommand(ctx context.Context, subj authz.Subject, in DelegatedCommandInput) (CommandReceipt, error) {
	manager, err := managerActor(subj)
	if err != nil {
		return CommandReceipt{}, err
	}
	if in.Payload == nil {
		in.Payload = map[string]any{}
	}
	if in.AccountID != nil && *in.AccountID != manager {
		return CommandReceipt{}, apperrors.PermissionDenied("The command names another manager than the delegated actor.")
	}
	if r, digest, owner, err := s.storedReceipt(ctx, s.Pool, in.CommandID); err == nil {
		if owner != manager || digest != in.Digest {
			return CommandReceipt{}, conflict("COMMAND_ID_REUSED", "This command id was used for a different command.")
		}
		return r, receiptError(r)
	} else if !isNoRows(err) {
		return CommandReceipt{}, err
	}
	if commandDigest(in.Action, in.AssignmentID, in.Payload) != in.Digest {
		return CommandReceipt{}, apperrors.InvalidRequest("The command digest does not match its action, assignment and payload.")
	}
	if in.Action == "LISTING_PUBLISH" {
		if err := s.refreshDelegatedProof(ctx, manager, in); err != nil {
			return CommandReceipt{}, err
		}
	}
	var out CommandReceipt
	decision := s.InTx(ctx, func(ctx context.Context) error {
		tx := mustTx(ctx)
		// Match the direct review lock order (request, then assignment).
		// An actor with multiple mandates cannot move a quote between them.
		approving := in.Action == "MAINTENANCE_APPROVE" || in.Action == "MAINTENANCE_ASSIGN"
		reviewing := in.Action == "MAINTENANCE_COMPLETE" || in.Action == "MAINTENANCE_REWORK"
		boundRepair := approving || reviewing || in.Action == "MAINTENANCE_QUOTE_REQUEST" || in.Action == "MAINTENANCE_QUOTE_RECOMMEND" || in.Action == "MAINTENANCE_CHANGE_ORDER"
		if boundRepair {
			id, e := payloadID(in.Payload, "request_id")
			if e != nil {
				return e
			}
			var current int64
			e = tx.QueryRow(ctx, `SELECT m.version FROM maintenance_requests m JOIN manager_assignments a ON a.property_id=m.property_id
    WHERE a.id=$1 AND a.manager_ref_id=$2 AND a.property_id=$3 AND m.id=$4 FOR UPDATE OF m`, in.AssignmentID, manager, in.PropertyID, id).Scan(&current)
			if isNoRows(e) {
				return notFound(AggMaintenance)
			}
			if e != nil {
				return e
			}
			if _, provided := in.Payload["version"]; provided {
				var expected struct {
					Version int64 `json:"version"`
				}
				if decodePayload(in.Payload, &expected) != nil || expected.Version < 1 {
					return apperrors.InvalidRequest("Choose a current repair version.")
				}
				if expected.Version != current {
					return conflict("REPAIR_CHANGED", "The repair changed. Review it again before confirming.")
				}
			}
		}
		if boundRepair || domainkit.ManagedAction(in.Action) {
			if _, err := tx.Exec(ctx, "SELECT id FROM manager_assignments WHERE id=$1 FOR NO KEY UPDATE", in.AssignmentID); err != nil {
				return err
			}
		}
		a, perm, err := s.liveManagerAssignment(ctx, tx, manager, in.AssignmentID, in.PropertyID)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `SELECT id FROM manager_assignments WHERE id=$1 FOR SHARE`, a.ID); err != nil {
			return err
		}
		if in.PermissionVersion != nil && *in.PermissionVersion != a.CurrentPermissionVersion {
			return conflict("PERMISSION_VERSION_CHANGED", "The owner changed the manager's permissions; refresh the mandate.")
		}
		def, ok := ownerActions[in.Action]
		if !ok {
			return apperrors.Unprocessable("ACTION_NOT_SUPPORTED_BY_SOURCE", in.Action+" is not available for owner properties yet.")
		}
		if string(def.Capability) != in.Capability || !slices.Contains(perm.Capabilities, in.Capability) {
			return apperrors.PermissionDenied("The assignment does not grant " + string(def.Capability) + ".")
		}
		if reviewing && !slices.Contains(perm.Capabilities, string(authz.CapMaintenanceApprove)) {
			return apperrors.PermissionDenied("Completion review requires maintenance approval authority.")
		}
		complete := false
		if in.Action == "TENANCY_MOVE_OUT" {
			var v MoveOutInput
			if decodePayload(in.Payload, &v) != nil || v.Action != in.Payload["action"] {
				return apperrors.InvalidRequest("Choose a move-out step.")
			}
			complete = v.Action == "COMPLETE"
		}
		if def.Approval || complete {
			if err = s.useApproval(ctx, in, a); err != nil {
				return err
			}
		}
		if err = checkCommandTarget(ctx, in, a.PropertyID); err != nil {
			return err
		}
		result, err := s.dispatchCommand(ctx, subj, in, a)
		if err != nil {
			return err
		}
		// The visitor retrieves admission privately with their own identity.
		// Never archive an issued code on a delegated command receipt.
		if viewing, ok := result.(ViewingView); ok {
			viewing.AccessCode = nil
			result = viewing
		}
		if grant, ok := result.(GrantView); ok {
			result = map[string]any{"id": grant.ID, "property_id": grant.PropertyID, "device_id": grant.DeviceID, "status": grant.Status, "version": grant.Version, "starts_at": grant.StartsAt, "ends_at": grant.EndsAt}
		}
		raw, _ := json.Marshal(result)
		out = CommandReceipt{CommandID: in.CommandID, State: "COMMITTED", Result: raw, CreatedAt: s.now()}
		if _, err = tx.Exec(ctx, `INSERT INTO delegated_command_receipts(command_id,assignment_id,property_id,manager_ref_id,performed_by,action,capability,digest,approval_id,state,result,created_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'COMMITTED',$10,$11)`, in.CommandID, a.ID, a.PropertyID, manager, in.PerformedBy, in.Action, in.Capability, in.Digest, in.ApprovalRequestID, raw, out.CreatedAt); err != nil {
			return err
		}
		return s.record(ctx, "manager.delegated_command.commit", AggAssignment, a.ID, map[string]any{"command_id": in.CommandID, "action": in.Action, "performed_by": in.PerformedBy, "digest": in.Digest}, nil)
	})
	if decision == nil {
		return out, nil
	}
	// Record a refusal so the outcome can be read back; outages are not
	// decisions and leave no receipt.
	var ae *apperrors.Error
	if !errors.As(decision, &ae) || ae.Status >= 500 || ae.Status == 429 {
		return CommandReceipt{}, decision
	}
	state := "DENIED"
	if ae.Status == 409 {
		state = "CONFLICT"
	}
	code, msg := ae.Code, truncate(ae.Message, 500)
	a, aerr := s.q.GetManagerAssignment(ctx, s.Pool, in.AssignmentID)
	if aerr == nil && a.ManagerRefID == manager {
		_, _ = s.Pool.Exec(ctx, `INSERT INTO delegated_command_receipts(command_id,assignment_id,property_id,manager_ref_id,performed_by,action,capability,digest,state,reason_code,message,created_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT (command_id) DO NOTHING`, in.CommandID, a.ID, a.PropertyID, manager, in.PerformedBy, in.Action, in.Capability, in.Digest, state, code, msg, s.now())
	}
	return CommandReceipt{}, decision
}

// receiptError replays a stored refusal as the original decision.
func receiptError(r CommandReceipt) error {
	if r.State == "COMMITTED" {
		return nil
	}
	code, msg := "", ""
	if r.ReasonCode != nil {
		code = *r.ReasonCode
	}
	if r.Message != nil {
		msg = *r.Message
	}
	status := 403
	if r.State == "CONFLICT" {
		status = 409
	}
	return &apperrors.Error{Status: status, Code: code, Message: msg}
}

func decodePayload(payload map[string]any, dst any) error {
	raw, _ := json.Marshal(payload)
	if err := json.Unmarshal(raw, dst); err != nil {
		return apperrors.InvalidRequest("The payload does not match the action.")
	}
	return nil
}

// recommendationResults accepts the delegated single-criterion form
// ({criterion, outcome[, source, note]}, as the PM registry and Business use)
// as one screening result; the manager assesses on the owner's behalf, so
// the source defaults to OWNER_ASSESSED. An explicit results list wins.
func recommendationResults(payload map[string]any, in *ScreeningInput) {
	if len(in.Results) > 0 {
		return
	}
	criterion, _ := payload["criterion"].(string)
	outcome, _ := payload["outcome"].(string)
	if criterion == "" && outcome == "" {
		return
	}
	source, _ := payload["source"].(string)
	if source == "" {
		source = "OWNER_ASSESSED"
	}
	in.Results = append(in.Results, struct {
		Criterion string  `json:"criterion" v:"required,enum=MIN_INCOME_MULTIPLE|MAX_OCCUPANTS|PETS_ALLOWED|REFERENCES_REQUIRED|GUARANTOR_REQUIRED|INCOME_EVIDENCE_REQUIRED|IDENTITY_VERIFICATION_REQUIRED"`
		Outcome   string  `json:"outcome" v:"required,enum=MET|NOT_MET|UNKNOWN|WAIVED"`
		Source    string  `json:"source" v:"required,enum=APPLICANT_DECLARED|EVIDENCE_REVIEWED|OWNER_ASSESSED"`
		Note      *string `json:"note,omitempty" v:"max=500"`
	}{Criterion: criterion, Outcome: outcome, Source: source})
	if note, ok := payload["note"].(string); ok && note != "" {
		in.Results[0].Note = &note
	}
}

func payloadID(payload map[string]any, key string) (ids.ID, error) {
	s, _ := payload[key].(string)
	id, err := ids.ParseV7(s)
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("payload." + key + " must be a canonical id.")
	}
	return id, nil
}

// Authorisation on the target alone is insufficient. A manager may represent
// multiple owners or act on different terms for two properties of one owner.
// Every table name below is a constant selected by the source, never client input.
func checkCommandTarget(ctx context.Context, in DelegatedCommandInput, property ids.ID) error {
	var table, field string
	switch in.Action {
	case "LISTING_EDIT", "LISTING_PUBLISH", "LISTING_PAUSE", "LISTING_AVAILABILITY_CONFIRM", "VIEWING_CREATE", "SHORTLET_RATE":
		table, field = "listings", "listing_id"
	case "VIEWING_CONFIRM", "VIEWING_RESCHEDULE", "VIEWING_CANCEL", "VIEWING_ATTEND", "VIEWING_COMPLETE":
		table, field = "viewing_requests", "viewing_id"
	case "APPLICATION_REVIEW", "APPLICATION_RECOMMEND", "APPLICATION_DECIDE":
		table, field = "rental_applications", "application_id"
	case "AGREEMENT_PREPARE":
		if in.Payload["listing_id"] == nil {
			return nil
		}
		table, field = "listings", "listing_id"
	case "AGREEMENT_SIGN":
		table, field = "agreements", "agreement_id"
	case "TENANCY_MOVE_IN", "TENANCY_RENEW", "TENANCY_MOVE_OUT", "TENANCY_NOTICE", "COMMERCIAL_RENEWAL":
		table, field = "tenancies", "tenancy_id"
	case "COMMERCIAL_SERVICE_CHARGE":
		table, field = "service_charge_budgets", "budget_id"
	case "PROFESSIONAL_REQUEST":
		if in.Payload["sale_id"] == nil {
			return nil
		}
		table, field = "sale_transactions", "sale_id"
	case "SALE_OFFER", "SALE_CONDITION", "SALE_HANDOVER":
		if (in.Action == "SALE_CONDITION" && in.Payload["to"] == "COMPLETED") || (in.Action == "SALE_HANDOVER" && in.Payload["to"] != "COMPLETED") {
			return apperrors.InvalidRequest("Only the approved handover command may complete the sale.")
		}
		table, field = "sale_transactions", "sale_id"
	case "SHORTLET_BOOKING_CHANGE", "SHORTLET_CHECK_IN", "SHORTLET_CHECK_OUT", "SHORTLET_TURNOVER":
		table, field = "shortlet_bookings", "booking_id"
	case "INSURANCE_INCIDENT":
		table, field = "insurance_policies", "policy_id"
	case "ACCESS_ISSUE":
		table, field = "access_devices", "device_id"
	case "ACCESS_REVOKE":
		table, field = "access_grants", "grant_id"
	case "PROFESSIONAL_DATA_ROOM_GRANT", "PROFESSIONAL_DATA_ROOM_REVOKE":
		table, field = "professional_appointments", "appointment_id"
	default:
		return nil
	}
	id, err := payloadID(in.Payload, field)
	if err != nil {
		return err
	}
	query := "SELECT EXISTS(SELECT 1 FROM " + table + " WHERE id=$1 AND property_id=$2)"
	if table == "professional_appointments" {
		query = "SELECT EXISTS(SELECT 1 FROM professional_appointments a LEFT JOIN sale_transactions s ON a.sale_id=s.id WHERE a.id=$1 AND COALESCE(a.property_id,s.property_id)=$2)"
	}
	var belongs bool
	if err = mustTx(ctx).QueryRow(ctx, query, id, property).Scan(&belongs); err != nil {
		return err
	}
	if !belongs {
		return notFound("command_target")
	}
	if table == "shortlet_bookings" || table == "tenancies" || table == "viewing_requests" || table == "rental_applications" || table == "access_grants" || table == "insurance_policies" || table == "listings" && strings.HasPrefix(in.Action, "LISTING_") {
		if _, ok := in.Payload["version"]; ok {
			var expected struct {
				Version int64 `json:"version"`
			}
			if decodePayload(in.Payload, &expected) != nil || expected.Version < 1 {
				return apperrors.InvalidRequest("Choose a current record version.")
			}
			var current int64
			if err := mustTx(ctx).QueryRow(ctx, "SELECT version FROM "+table+" WHERE id=$1 AND property_id=$2 FOR UPDATE", id, property).Scan(&current); err != nil {
				return err
			}
			if expected.Version != current {
				return conflict("VERSION_CONFLICT", "The record changed. Review it again.")
			}
		}
	}
	// A screening entry can be appended without changing the state machine
	// version. Bind the reviewed history under the same application lock.
	if table == "rental_applications" {
		if _, present := in.Payload["screening_count"]; present {
			var expected struct {
				Count *int64 `json:"screening_count"`
			}
			if decodePayload(in.Payload, &expected) != nil || expected.Count == nil || *expected.Count < 0 || in.Payload["version"] == nil {
				return apperrors.InvalidRequest("Choose a current application and screening history.")
			}
			var count int64
			if err := mustTx(ctx).QueryRow(ctx, "SELECT count(*) FROM screening_results WHERE application_id=$1", id).Scan(&count); err != nil {
				return err
			}
			if count != *expected.Count {
				return conflict("VERSION_CONFLICT", "The screening history changed. Review the application again.")
			}
		}
	}
	if in.Action == "TENANCY_MOVE_OUT" && in.Payload["action"] != "START" {
		_, provided := in.Payload["move_out_version"]
		if provided || in.Payload["action"] == "COMPLETE" {
			var current int64
			var returned bool
			err := mustTx(ctx).QueryRow(ctx, "SELECT version,keys_returned_at IS NOT NULL FROM move_out_cases WHERE property_id=$1 AND tenancy_id=$2 FOR UPDATE", property, id).Scan(&current, &returned)
			if isNoRows(err) {
				return conflict("MOVE_OUT_NOT_STARTED", "Start the move-out first.")
			}
			if err != nil {
				return err
			}
			var v struct {
				Version int64 `json:"move_out_version"`
			}
			if decodePayload(in.Payload, &v) != nil || v.Version != current {
				return conflict("VERSION_CONFLICT", "The move-out changed. Review it again.")
			}
			if in.Payload["action"] == "COMPLETE" {
				if !returned {
					return conflict("KEYS_OUTSTANDING", "Confirm key return before completing move-out.")
				}
				if _, ok := in.Payload["return_to_market"].(bool); !ok || in.Payload["version"] == nil {
					return apperrors.InvalidRequest("Review the current tenancy and owner decision.")
				}
			}
		}
	}
	// The price schedule is independently versioned. A listing update
	// alone cannot establish that the reviewed rent is still current.
	if _, present := in.Payload["pricing_version_id"]; present && in.Action == "LISTING_PUBLISH" {
		version, err := payloadID(in.Payload, "pricing_version_id")
		if err != nil {
			return err
		}
		var current bool
		e := mustTx(ctx).QueryRow(ctx, `SELECT coalesce(active_pricing_version_id=$2,false) FROM price_schedules WHERE listing_id=$1 FOR UPDATE`, id, version).Scan(&current)
		if e != nil && !isNoRows(e) {
			return e
		}
		if !current {
			return conflict("VERSION_CONFLICT", "The listing price changed. Review it before publishing.")
		}
	}
	return nil
}

// dispatchCommand runs the owner domain handler, which applies the owner's
// own policy to the manager (subj) in the current transaction.
func (s *Service) dispatchCommand(ctx context.Context, subj authz.Subject, in DelegatedCommandInput, a db.ManagerAssignment) (any, error) {
	if domainkit.ManagedAction(in.Action) {
		return s.approveManagedSupply(ctx, in, a)
	}
	p := in.Payload
	if (in.Action == "SALE_CONDITION" || in.Action == "SALE_HANDOVER" || in.Action == "SALE_OFFER") && p["intent"] == "RECOMMENDATION" {
		note, err := s.saleAdvice(ctx, a.PropertyID, in.Action, p, nil, nil)
		if err != nil {
			return nil, err
		}
		id, _ := payloadID(p, "sale_id")
		if err = s.propertyHistory(ctx, a.PropertyID, "MANAGER_SALE_RECOMMENDATION", note, AggSale, id); err != nil {
			return nil, err
		}
		return map[string]any{"sale_id": id, "state": "RECOMMENDATION_RECORDED", "owner_action_required": true}, nil
	}
	switch in.Action {
	case "LISTING_PAUSE", "LISTING_AVAILABILITY_CONFIRM":
		listing, err := payloadID(p, "listing_id")
		if err != nil {
			return nil, err
		}
		if in.Action == "LISTING_PAUSE" {
			var v ListingReasonInput
			if err = decodePayload(p, &v); err != nil {
				return nil, err
			}
			return s.PauseListing(ctx, subj, listing, v)
		}
		var v ConfirmAvailabilityInput
		if err = decodePayload(p, &v); err != nil {
			return nil, err
		}
		return s.ConfirmAvailability(ctx, subj, listing, v)
	case "MAINTENANCE_CREATE":
		var v MaintenanceInput
		if err := decodePayload(p, &v); err != nil {
			return nil, err
		}
		// The manager's photos (verified by property-manager-service with
		// Media and shared with this service) are checked again here: each
		// must be the acting manager's own file in the property-manager domain.
		ev, err := s.checkActorMedia(ctx, Evidence{checked: map[ids.ID]media.Media{}}, platform.DomainPropertyManager, subj.ActorID, v.EvidenceMediaIDs, []string{"IMAGE", "VIDEO", "DOCUMENT"})
		if err != nil {
			return nil, err
		}
		v.PropertyID = a.PropertyID
		return s.CreateMaintenance(ctx, subj, v, ev)
	case "MAINTENANCE_APPROVE":
		request, err := payloadID(p, "request_id")
		if err != nil {
			return nil, err
		}
		var v ApprovalInput
		if err = decodePayload(p, &v); err != nil {
			return nil, err
		}
		return s.approveQuotedCommand(ctx, subj, request, v, a.ID, p)
	case "ACCESS_ISSUE":
		var v GrantInput
		if err := decodePayload(p, &v); err != nil {
			return nil, err
		}
		return s.CreateGrant(ctx, subj, v)
	case "ACCESS_REVOKE":
		// The owner's grant rules apply: a reason is required and only issued
		// access can be reported compromised.
		grant, err := payloadID(p, "grant_id")
		if err != nil {
			return nil, err
		}
		v := GrantAction{Action: "REVOKE"}
		if err = decodePayload(p, &v); err != nil {
			return nil, err
		}
		v.Action = "REVOKE"
		return s.ActOnGrant(ctx, subj, grant, v)
	case "OWNER_APPROVAL_REQUEST":
		summary, _ := p["summary"].(string)
		requested, _ := p["requested_action"].(string)
		return s.insertApprovalRequest(ctx, a, ManagerApprovalRequestInput{ApprovalRequestID: in.CommandID, AssignmentID: a.ID, PropertyID: a.PropertyID, Action: requested,
			Payload: p, Digest: in.Digest, Summary: summary, PerformedBy: in.PerformedBy})
	case "TENANCY_NOTICE":
		tenancy, err := payloadID(p, "tenancy_id")
		if err != nil {
			return nil, err
		}
		if p["stage"] == "ISSUE" {
			id, e := payloadID(p, "notice_id")
			if e != nil {
				return nil, e
			}
			var v struct {
				Version int64 `json:"notice_version"`
			}
			if decodePayload(p, &v) != nil || v.Version < 1 || p["version"] == nil {
				return nil, apperrors.InvalidRequest("Review the current tenancy and draft.")
			}
			n, e := s.q.GetNoticeForUpdate(ctx, mustTx(ctx), id)
			if isNoRows(e) || e == nil && (n.TenancyID != tenancy || n.PropertyID != a.PropertyID) {
				return nil, notFound(AggNotice)
			}
			if e != nil {
				return nil, e
			}
			if n.IssuedBy != "OWNER" || n.Status != "DRAFT" || n.DeliveryChannel != "PLATFORM" || n.DocumentMediaID != nil || n.RequestedEffectiveDate != nil || n.Version != v.Version || n.NoticeType != p["notice_type"] || n.Summary != p["summary"] || n.TemplateID != nil && n.TemplateID.String() != p["template_id"] || n.TemplateID == nil && p["template_id"] != nil {
				return nil, conflict("VERSION_CONFLICT", "Review the original platform notice with the owner.")
			}
			return s.IssueNotice(ctx, subj, id)
		}
		if p["stage"] != nil && p["stage"] != "DRAFT" {
			return nil, apperrors.InvalidRequest("Choose a valid notice stage.")
		}
		var v NoticeInput
		if err = decodePayload(p, &v); err != nil {
			return nil, err
		}
		if v.DocumentMediaID != nil {
			return nil, apperrors.InvalidRequest("Attach the notice document after the notice is drafted.")
		}
		return s.CreateNotice(ctx, subj, tenancy, v, Evidence{})
	}
	if out, ok, err := s.dispatchFieldwork(ctx, subj, in, a); ok {
		return out, err
	}
	if out, ok, err := s.dispatchLifecycle(ctx, subj, in, a); ok {
		return out, err
	}
	return nil, apperrors.Unprocessable("ACTION_NOT_SUPPORTED_BY_SOURCE", in.Action+" is not available for owner properties yet.")
}

// dispatchLifecycle handles the PM-07 listing, viewing, application,
// agreement and tenancy actions through the owner domain handlers (each
// applies the owner's policy to the manager on the record's property).
func (s *Service) dispatchLifecycle(ctx context.Context, subj authz.Subject, in DelegatedCommandInput, a db.ManagerAssignment) (any, bool, error) {
	p := in.Payload
	target := func(key string) (ids.ID, error) { return payloadID(p, key) }
	version := func() (int64, error) {
		v, ok := p["version"].(float64)
		if !ok || v < 1 {
			return 0, apperrors.InvalidRequest("payload.version (the record's current version) is required.")
		}
		return int64(v), nil
	}
	run := func(dst any, fn func() (any, error)) (any, bool, error) {
		if dst != nil {
			if err := decodePayload(p, dst); err != nil {
				return nil, true, err
			}
		}
		out, err := fn()
		return out, true, err
	}
	switch in.Action {
	case "LISTING_CREATE":
		var v CreateListingInput
		return run(&v, func() (any, error) {
			if len(v.Media) > 0 {
				return nil, apperrors.InvalidRequest("Attach listing media after the listing is created.")
			}
			v.PropertyID = a.PropertyID
			return s.CreateListing(ctx, subj, v)
		})
	case "LISTING_EDIT":
		var v UpdateListingInput
		return run(&v, func() (any, error) {
			id, err := target("listing_id")
			if err != nil {
				return nil, err
			}
			ver, err := version()
			if err != nil {
				return nil, err
			}
			return s.UpdateListing(ctx, subj, id, ver, v)
		})
	case "LISTING_PUBLISH":
		return run(nil, func() (any, error) {
			id, err := target("listing_id")
			if err != nil {
				return nil, err
			}
			return s.PublishListing(ctx, subj, id)
		})
	case "VIEWING_CREATE":
		var v SlotInput
		return run(&v, func() (any, error) { return s.CreateSlot(ctx, subj, v) })
	case "VIEWING_CONFIRM":
		return run(nil, func() (any, error) {
			id, err := target("viewing_id")
			if err != nil {
				return nil, err
			}
			return s.ApproveViewing(ctx, subj, id)
		})
	case "VIEWING_RESCHEDULE":
		var v RescheduleInput
		return run(&v, func() (any, error) {
			id, err := target("viewing_id")
			if err != nil {
				return nil, err
			}
			return s.RescheduleViewing(ctx, subj, id, v)
		})
	case "VIEWING_CANCEL":
		var v CancelViewingInput
		return run(&v, func() (any, error) {
			id, err := target("viewing_id")
			if err != nil {
				return nil, err
			}
			return s.CancelViewing(ctx, subj, id, v)
		})
	case "VIEWING_ATTEND":
		var v CheckInInput
		return run(&v, func() (any, error) {
			id, err := target("viewing_id")
			if err != nil {
				return nil, err
			}
			return s.CheckInViewing(ctx, subj, id, v)
		})
	case "VIEWING_COMPLETE":
		var v ViewingOutcomeInput
		return run(&v, func() (any, error) {
			id, err := target("viewing_id")
			if err != nil {
				return nil, err
			}
			return s.RecordViewingOutcome(ctx, subj, id, v)
		})
	case "APPLICATION_REVIEW":
		return run(nil, func() (any, error) {
			id, err := target("application_id")
			if err != nil {
				return nil, err
			}
			return s.StartReview(ctx, subj, id)
		})
	case "APPLICATION_RECOMMEND":
		var v ScreeningInput
		return run(&v, func() (any, error) {
			id, err := target("application_id")
			if err != nil {
				return nil, err
			}
			recommendationResults(p, &v)
			var state string
			if err := mustTx(ctx).QueryRow(ctx, "SELECT status FROM rental_applications WHERE id=$1 FOR UPDATE", id).Scan(&state); err != nil {
				return nil, err
			}
			switch state {
			case "SUBMITTED", "RECEIVED", "UNDER_REVIEW", "HUMAN_REVIEW":
			default:
				return nil, conflict("INVALID_TRANSITION", "This application is no longer available for screening.")
			}
			return s.RecordScreening(ctx, subj, id, v)
		})
	case "APPLICATION_DECIDE":
		var v DecisionInput
		return run(&v, func() (any, error) {
			id, err := target("application_id")
			if err != nil {
				return nil, err
			}
			return s.DecideApplication(ctx, subj, id, v)
		})
	case "AGREEMENT_PREPARE":
		var v CreateAgreementInput
		return run(&v, func() (any, error) {
			if v.DocumentMediaID != nil {
				return nil, apperrors.InvalidRequest("Attach the agreement document after it is prepared.")
			}
			v.PropertyID = a.PropertyID
			return s.CreateAgreement(ctx, subj, v, Evidence{})
		})
	case "AGREEMENT_SIGN":
		var v SendForSignatureInput
		return run(&v, func() (any, error) {
			id, err := target("agreement_id")
			if err != nil {
				return nil, err
			}
			return s.SendForSignature(ctx, subj, id, v)
		})
	case "TENANCY_MOVE_IN":
		var v MoveInInput
		return run(&v, func() (any, error) {
			id, err := target("tenancy_id")
			if err != nil {
				return nil, err
			}
			return s.MoveIn(ctx, subj, id, v)
		})
	case "TENANCY_RENEW":
		var v RenewalTermsInput
		return run(&v, func() (any, error) {
			id, err := target("tenancy_id")
			if err != nil {
				return nil, err
			}
			return s.ProposeRenewal(ctx, subj, id, v)
		})
	case "TENANCY_MOVE_OUT":
		var v MoveOutInput
		return run(&v, func() (any, error) {
			id, err := target("tenancy_id")
			if err != nil {
				return nil, err
			}
			return s.MoveOut(ctx, subj, id, v)
		})
	case "MAINTENANCE_QUOTE_REQUEST":
		var v QuoteRequestInput
		return run(&v, func() (any, error) {
			id, err := target("request_id")
			if err != nil {
				return nil, err
			}
			return s.RequestQuotes(ctx, subj, id, v)
		})
	case "MAINTENANCE_COMPLETE":
		var v CompletionReview
		return run(&v, func() (any, error) {
			if len(v.EvidenceMediaIDs) > 0 {
				return nil, apperrors.InvalidRequest("Attach completion evidence to the request first.")
			}
			id, err := target("request_id")
			if err != nil {
				return nil, err
			}
			return s.ReviewCompletion(ctx, subj, id, v, Evidence{})
		})
	case "MAINTENANCE_REWORK":
		// The owner's completion review with a rework decision; the reason
		// becomes the review note.
		id, err := target("request_id")
		if err != nil {
			return nil, true, err
		}
		reason, _ := p["reason"].(string)
		if len(strings.TrimSpace(reason)) < 3 {
			return nil, true, apperrors.InvalidRequest("payload.reason is required.")
		}
		out, err := s.ReviewCompletion(ctx, subj, id, CompletionReview{Decision: "REWORK", Note: &reason}, Evidence{})
		return out, true, err
	case "COMMERCIAL_SERVICE_CHARGE":
		var v ServiceChargeItemInput
		return run(&v, func() (any, error) {
			if len(v.EvidenceMediaIDs) > 0 {
				return nil, apperrors.InvalidRequest("Attach evidence to the service-charge item after it is recorded.")
			}
			id, err := target("budget_id")
			if err != nil {
				return nil, err
			}
			return s.AddServiceChargeItem(ctx, subj, id, v, Evidence{})
		})
	case "COMMERCIAL_RENEWAL":
		var v RenewalTermsInput
		return run(&v, func() (any, error) {
			id, err := target("tenancy_id")
			if err != nil {
				return nil, err
			}
			return s.ProposeRenewal(ctx, subj, id, v)
		})
	case "SALE_OFFER":
		var v OfferDecisionInput
		return run(&v, func() (any, error) {
			sale, err := target("sale_id")
			if err != nil {
				return nil, err
			}
			offer, err := target("offer_id")
			if err != nil {
				return nil, err
			}
			return s.DecideSaleOffer(ctx, subj, sale, offer, v)
		})
	case "SALE_CONDITION", "SALE_HANDOVER":
		var v AdvanceSaleInput
		return run(&v, func() (any, error) {
			id, err := target("sale_id")
			if err != nil {
				return nil, err
			}
			return s.AdvanceSale(ctx, subj, id, v)
		})
	case "SHORTLET_RATE":
		var v ShortletRateCommand
		return run(&v, func() (any, error) { return s.SetShortletRateRange(ctx, subj, v) })
	case "SHORTLET_TURNOVER":
		var v TurnoverInput
		return run(&v, func() (any, error) {
			id, err := target("booking_id")
			if err != nil {
				return nil, err
			}
			// Scheduling a turnover never confers authority over another
			// assignment or a job at a different property.
			switch v.AssigneeType {
			case "MANAGER":
				if v.AssigneeRefID != nil && *v.AssigneeRefID != a.ID {
					return nil, apperrors.PermissionDenied("Choose the current manager assignment.")
				}
				v.AssigneeRefID = &a.ID
			case "OWNER":
				if v.AssigneeRefID != nil {
					return nil, apperrors.InvalidRequest("Owner assignments do not require a separate reference.")
				}
			case "ARTISAN":
				if v.AssigneeRefID == nil {
					return nil, apperrors.InvalidRequest("Choose an active job at this property.")
				}
				var active ids.ID
				err := mustTx(ctx).QueryRow(ctx, `SELECT j.id FROM maintenance_jobs j JOIN maintenance_requests m ON m.id=j.request_id 
                 WHERE j.id=$1 AND m.property_id=$2 AND j.status IN ('ASSIGNED','IN_PROGRESS','REWORK_REQUESTED') FOR SHARE OF j,m`, *v.AssigneeRefID, a.PropertyID).Scan(&active)
				if isNoRows(err) {
					return nil, notFound("command_target")
				}
				if err != nil {
					return nil, err
				}
			}
			return s.ScheduleTurnover(ctx, subj, id, v)
		})
	case "SHORTLET_BOOKING_CHANGE", "SHORTLET_CHECK_IN", "SHORTLET_CHECK_OUT":
		var v BookingCommand
		return run(&v, func() (any, error) {
			switch {
			case in.Action == "SHORTLET_CHECK_IN":
				v.Action = "CHECK_IN"
			case in.Action == "SHORTLET_CHECK_OUT":
				v.Action = "CHECK_OUT"
			case v.Action == "CHECK_IN" || v.Action == "CHECK_OUT":
				return nil, apperrors.InvalidRequest("Use SHORTLET_CHECK_IN or SHORTLET_CHECK_OUT for arrivals and departures.")
			}
			id, err := target("booking_id")
			if err != nil {
				return nil, err
			}
			ver, err := version()
			if err != nil {
				return nil, err
			}
			return s.ActOnBooking(ctx, subj, id, ver, v)
		})
	}
	return nil, false, nil
}

// GetDelegatedCommand is the readback of a command's receipt.
func (s *Service) GetDelegatedCommand(ctx context.Context, subj authz.Subject, id ids.ID) (CommandReceipt, error) {
	manager, err := managerActor(subj)
	if err != nil {
		return CommandReceipt{}, err
	}
	r, _, owner, err := s.storedReceipt(ctx, s.Pool, id)
	if isNoRows(err) || err == nil && owner != manager {
		return CommandReceipt{}, apperrors.NotFound("COMMAND_NOT_FOUND", "Command not found.")
	}
	return r, err
}

// ManagerAuthorizationView is a live capability decision for a manager.
type ManagerAuthorizationView struct {
	AssignmentID      ids.ID    `json:"assignment_id"`
	Allowed           bool      `json:"allowed"`
	Reason            string    `json:"reason"`
	State             string    `json:"state"`
	PermissionVersion int32     `json:"permission_version"`
	ExpiresAt         time.Time `json:"expires_at"`
}

// ManagerAuthorization decides a capability live (advisory: commands are
// re-checked at commit).
func (s *Service) ManagerAuthorization(ctx context.Context, subj authz.Subject, assignment, property ids.ID, capability string) (ManagerAuthorizationView, error) {
	manager, err := managerActor(subj)
	if err != nil {
		return ManagerAuthorizationView{}, err
	}
	a, perm, err := s.liveManagerAssignment(ctx, s.Pool, manager, assignment, property)
	var ae *apperrors.Error
	if errors.As(err, &ae) && ae.Status == 403 {
		return ManagerAuthorizationView{AssignmentID: a.ID, Reason: "ASSIGNMENT_NOT_LIVE", State: a.Status, PermissionVersion: a.CurrentPermissionVersion, ExpiresAt: a.EndsAt}, nil
	}
	if err != nil {
		return ManagerAuthorizationView{}, err
	}
	v := ManagerAuthorizationView{AssignmentID: a.ID, State: a.Status, PermissionVersion: a.CurrentPermissionVersion, ExpiresAt: a.EndsAt, Reason: "CAPABILITY_NOT_GRANTED"}
	if slices.Contains(perm.Capabilities, capability) {
		v.Allowed, v.Reason = true, "GRANTED"
	}
	return v, nil
}

// ---- approval requests ----

// ManagerApprovalRequestInput is a manager's request for owner approval of
// one exact action.
type ManagerApprovalRequestInput struct {
	ApprovalRequestID ids.ID         `json:"approval_request_id" v:"required"`
	AssignmentID      ids.ID         `json:"assignment_id" v:"required"`
	PropertyID        ids.ID         `json:"property_id"`
	Action            string         `json:"action" v:"required,max=64"`
	Payload           map[string]any `json:"payload"`
	Digest            string         `json:"digest" v:"required,max=64"`
	AmountMinor       *int64         `json:"amount_minor,omitempty" v:"min=0"`
	Currency          *string        `json:"currency,omitempty"`
	Summary           string         `json:"summary" v:"required,max=500"`
	PerformedBy       *ids.ID        `json:"performed_by,omitempty"`
	AccountID         *ids.ID        `json:"account_id,omitempty"`
}

// ManagerApprovalView is an approval request.
type ManagerApprovalView struct {
	ID           ids.ID          `json:"id"`
	AssignmentID ids.ID          `json:"assignment_id"`
	PropertyID   ids.ID          `json:"property_id"`
	ManagerRefID ids.ID          `json:"manager_ref_id"`
	Action       string          `json:"action"`
	Payload      json.RawMessage `json:"payload"`
	Digest       string          `json:"digest"`
	AmountMinor  *int64          `json:"amount_minor"`
	Currency     *string         `json:"currency"`
	Summary      string          `json:"summary"`
	State        string          `json:"state"`
	DecidedAt    *time.Time      `json:"decided_at"`
	ExpiresAt    time.Time       `json:"expires_at"`
	CreatedAt    time.Time       `json:"created_at"`
	Version      int64           `json:"version"`
}

const approvalCols = `id,assignment_id,property_id,manager_ref_id,action,payload,digest,amount_minor,currency,summary,
	CASE WHEN state IN ('PENDING','APPROVED') AND expires_at<=now() THEN 'EXPIRED' ELSE state END,decided_at,expires_at,created_at,version`

func scanApprovalRequest(row interface{ Scan(...any) error }) (ManagerApprovalView, error) {
	var v ManagerApprovalView
	err := row.Scan(&v.ID, &v.AssignmentID, &v.PropertyID, &v.ManagerRefID, &v.Action, &v.Payload, &v.Digest, &v.AmountMinor, &v.Currency, &v.Summary, &v.State, &v.DecidedAt, &v.ExpiresAt, &v.CreatedAt, &v.Version)
	if isNoRows(err) {
		return v, apperrors.NotFound("APPROVAL_NOT_FOUND", "Approval request not found.")
	}
	return v, err
}

const approvalTTL = 7 * 24 * time.Hour

func (s *Service) insertApprovalRequest(ctx context.Context, a db.ManagerAssignment, in ManagerApprovalRequestInput) (ManagerApprovalView, error) {
	raw, _ := json.Marshal(in.Payload)
	now := s.now()
	if _, err := mustTx(ctx).Exec(ctx, `INSERT INTO manager_approval_requests(id,assignment_id,property_id,manager_ref_id,performed_by,action,payload,digest,amount_minor,currency,summary,expires_at,created_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) ON CONFLICT (id) DO NOTHING`, in.ApprovalRequestID, a.ID, a.PropertyID, a.ManagerRefID, in.PerformedBy, in.Action, raw, in.Digest,
		in.AmountMinor, in.Currency, truncate(strings.TrimSpace(in.Summary), 500), now.Add(approvalTTL), now); err != nil {
		return ManagerApprovalView{}, err
	}
	if err := s.propertyHistory(ctx, a.PropertyID, "MANAGER_APPROVAL_REQUESTED", "Manager asks for approval: "+truncate(in.Summary, 160), AggAssignment, a.ID); err != nil {
		return ManagerApprovalView{}, err
	}
	return scanApprovalRequest(mustTx(ctx).QueryRow(ctx, `SELECT `+approvalCols+` FROM manager_approval_requests WHERE id=$1`, in.ApprovalRequestID))
}

// Read and lock the exact approved budget before asking for approval and
// again when using it. Closure, currency, dates and amount cannot drift.
func checkChargeRequest(ctx context.Context, property ids.ID, payload map[string]any, amount *int64, currency *string) error {
	id, err := payloadID(payload, "budget_id")
	if err != nil {
		return err
	}
	var item struct {
		ServiceChargeItemInput
		Currency      string `json:"currency"`
		BudgetVersion *int64 `json:"budget_version"`
	}
	if err = decodePayload(payload, &item); err != nil {
		return err
	}
	if amount == nil || *amount <= 0 || *amount != item.AmountMinor || currency == nil || *currency != item.Currency {
		return apperrors.InvalidRequest("Approval must match the service charge amount and currency.")
	}
	day, err := time.Parse(time.DateOnly, item.IncurredOn)
	if err != nil {
		return apperrors.InvalidRequest("Choose the date of the charge.")
	}
	var eligible bool
	err = mustTx(ctx).QueryRow(ctx, `SELECT status='APPROVED' AND currency=$3 AND ($4::bigint IS NULL OR version=$4)
 AND $5::date BETWEEN period_start AND period_end AND EXISTS(SELECT 1 FROM jsonb_array_elements(categories) category WHERE category->>'category'=$6)
 FROM service_charge_budgets WHERE id=$1 AND property_id=$2 FOR SHARE`, id, property, *currency, item.BudgetVersion, day, item.Category).Scan(&eligible)
	if isNoRows(err) {
		return notFound(AggBudget)
	}
	if err != nil {
		return err
	}
	if !eligible {
		return conflict("BUDGET_CHANGED", "Review the open budget, period and category before submitting.")
	}
	return nil
}

// CreateManagerApprovalRequest records a manager's approval request (idempotent
// on its id) for the owner side to decide.
func (s *Service) CreateManagerApprovalRequest(ctx context.Context, subj authz.Subject, in ManagerApprovalRequestInput) (ManagerApprovalView, error) {
	manager, err := managerActor(subj)
	if err != nil {
		return ManagerApprovalView{}, err
	}
	if in.Payload == nil {
		in.Payload = map[string]any{}
	}
	if len(strings.TrimSpace(in.Summary)) < 3 || in.AmountMinor != nil && (*in.AmountMinor < 0 || in.Currency == nil || len(*in.Currency) != 3) {
		return ManagerApprovalView{}, apperrors.InvalidRequest("A summary and, with an amount, an ISO currency are required.")
	}
	if commandDigest(in.Action, in.AssignmentID, in.Payload) != in.Digest {
		return ManagerApprovalView{}, apperrors.InvalidRequest("The digest does not match the action, assignment and payload.")
	}
	var out ManagerApprovalView
	err = s.InTx(ctx, func(ctx context.Context) error {
		a, perm, err := s.liveManagerAssignment(ctx, mustTx(ctx), manager, in.AssignmentID, in.PropertyID)
		if err != nil {
			return err
		}
		if in.Action == "TENANCY_MOVE_OUT" {
			if !slices.Contains(perm.Capabilities, string(authz.CapTenancyManage)) || in.Payload["action"] != "COMPLETE" {
				return apperrors.PermissionDenied("Only the final move-out decision requires owner approval.")
			}
			if err = checkCommandTarget(ctx, DelegatedCommandInput{Action: in.Action, Payload: in.Payload}, a.PropertyID); err != nil {
				return err
			}
		}
		if (in.Action == "SALE_HANDOVER" || in.Action == "SALE_OFFER") && in.Payload["intent"] == "RECOMMENDATION" {
			if !slices.Contains(perm.Capabilities, string(authz.CapOffersManage)) {
				return apperrors.PermissionDenied("Offer review authority required.")
			}
			if in.Action == "SALE_OFFER" && (in.AmountMinor == nil || in.Currency == nil) {
				return apperrors.InvalidRequest("Specify the recommended amount and currency.")
			}
			if _, err = s.saleAdvice(ctx, a.PropertyID, in.Action, in.Payload, in.AmountMinor, in.Currency); err != nil {
				return err
			}
		}
		if in.Action == "COMMERCIAL_SERVICE_CHARGE" {
			if err = checkChargeRequest(ctx, a.PropertyID, in.Payload, in.AmountMinor, in.Currency); err != nil {
				return err
			}
		}
		if out, err = s.insertApprovalRequest(ctx, a, in); err != nil {
			return err
		}
		if out.Digest != in.Digest || out.ManagerRefID != manager {
			return conflict("APPROVAL_ID_REUSED", "This approval request id was used for a different request.")
		}
		return s.record(ctx, "manager.approval_request.create", AggAssignment, a.ID, map[string]any{"approval_request_id": in.ApprovalRequestID, "action": in.Action, "digest": in.Digest}, nil)
	})
	return out, err
}

// GetManagerApprovalRequest is the manager's readback.
func (s *Service) GetManagerApprovalRequest(ctx context.Context, subj authz.Subject, id ids.ID) (ManagerApprovalView, error) {
	manager, err := managerActor(subj)
	if err != nil {
		return ManagerApprovalView{}, err
	}
	v, err := scanApprovalRequest(s.Pool.QueryRow(ctx, `SELECT `+approvalCols+` FROM manager_approval_requests WHERE id=$1 AND manager_ref_id=$2`, id, manager))
	return v, err
}

// WithdrawInput is a manager's withdrawal of its own approval request.
type WithdrawInput struct {
	Reason *string `json:"reason,omitempty" v:"max=500"`
}

// WithdrawManagerApprovalRequest lets the manager withdraw its own pending
// request (idempotent); a decided or used request cannot be withdrawn.
func (s *Service) WithdrawManagerApprovalRequest(ctx context.Context, subj authz.Subject, id ids.ID, in WithdrawInput) (ManagerApprovalView, error) {
	manager, err := managerActor(subj)
	if err != nil {
		return ManagerApprovalView{}, err
	}
	var out ManagerApprovalView
	err = s.InTx(ctx, func(ctx context.Context) error {
		tx := mustTx(ctx)
		v, err := scanApprovalRequest(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM manager_approval_requests WHERE id=$1 AND manager_ref_id=$2 FOR UPDATE`, id, manager))
		if err != nil {
			return err
		}
		switch v.State {
		case "WITHDRAWN":
			out = v
			return nil
		case "PENDING":
		default:
			return conflict("APPROVAL_DECIDED", "The approval request is "+v.State+".")
		}
		note := "Withdrawn by the manager"
		if in.Reason != nil && strings.TrimSpace(*in.Reason) != "" {
			note += ": " + truncate(strings.TrimSpace(*in.Reason), 400)
		}
		if _, err = tx.Exec(ctx, `UPDATE manager_approval_requests SET state='WITHDRAWN',decided_at=$2,decision_note=$3,version=version+1 WHERE id=$1`, v.ID, s.now(), note); err != nil {
			return err
		}
		if err = s.record(ctx, "manager.approval_request.withdraw", AggAssignment, v.AssignmentID, map[string]any{"approval_request_id": v.ID, "action": v.Action}, nil); err != nil {
			return err
		}
		out, err = scanApprovalRequest(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM manager_approval_requests WHERE id=$1`, v.ID))
		return err
	})
	return out, err
}

// useApproval checks the cited approval is APPROVED for this exact command
// and consumes it (one approval, one command).
func (s *Service) useApproval(ctx context.Context, in DelegatedCommandInput, a db.ManagerAssignment) error {
	if in.ApprovalRequestID == nil {
		return conflict("APPROVAL_REQUIRED", in.Action+" needs the owner's approval of this exact action.")
	}
	v, err := scanApprovalRequest(mustTx(ctx).QueryRow(ctx, `SELECT `+approvalCols+` FROM manager_approval_requests WHERE id=$1 AND assignment_id=$2 FOR UPDATE`, *in.ApprovalRequestID, a.ID))
	if err != nil {
		return err
	}
	switch {
	case v.State != "APPROVED" || !v.ExpiresAt.After(s.now()):
		return conflict("APPROVAL_NOT_APPROVED", "The approval request is "+v.State+".")
	case v.Digest != in.Digest || v.Action != in.Action:
		return conflict("APPROVAL_DIGEST_MISMATCH", "The approval covers a different action or payload.")
	}
	if in.Action == "COMMERCIAL_SERVICE_CHARGE" {
		if err = checkChargeRequest(ctx, a.PropertyID, in.Payload, v.AmountMinor, v.Currency); err != nil {
			return err
		}
	}
	if domainkit.ManagedAction(in.Action) {
		t, ok := domainkit.ParseManagedTerms(in.Action, in.Payload, s.now())
		if !ok || v.AmountMinor == nil || *v.AmountMinor != t.Amount || v.Currency == nil || *v.Currency != t.Currency || !v.ExpiresAt.After(s.now()) || v.ManagerRefID != a.ManagerRefID || v.PropertyID != a.PropertyID {
			return supplyDenied()
		}
	}
	_, err = mustTx(ctx).Exec(ctx, `UPDATE manager_approval_requests SET state='USED',version=version+1 WHERE id=$1`, v.ID)
	return err
}

// ListManagerApprovalRequests lists approval requests on a property the
// owner side administers.
func (s *Service) ListManagerApprovalRequests(ctx context.Context, subj authz.Subject, property ids.ID) ([]ManagerApprovalView, error) {
	if _, err := s.authorize(ctx, subj, authz.Read(authz.CapManagerAssign), property); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT `+approvalCols+` FROM manager_approval_requests WHERE property_id=$1 ORDER BY created_at DESC LIMIT 200`, property)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ManagerApprovalView{}
	for rows.Next() {
		v, err := scanApprovalRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ApprovalDecisionInput decides a manager's approval request.
type ApprovalDecisionInput struct {
	Decision string  `json:"decision" v:"required,enum=APPROVE|REJECT"`
	Version  int64   `json:"version" v:"required,min=1"`
	Note     *string `json:"note,omitempty" v:"max=1000"`
}

// DecideManagerApprovalRequest is the owner side's decision (manager.assign;
// co-owner consent to approve when the property has other principals). A
// manager can never decide its own request.
func (s *Service) DecideManagerApprovalRequest(ctx context.Context, subj authz.Subject, id ids.ID, in ApprovalDecisionInput) (ManagerApprovalView, error) {
	var out ManagerApprovalView
	err := s.InTx(ctx, func(ctx context.Context) error {
		tx := mustTx(ctx)
		v, err := scanApprovalRequest(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM manager_approval_requests WHERE id=$1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		d, err := s.authorize(ctx, subj, authz.Do(authz.CapManagerAssign), v.PropertyID)
		if err != nil {
			return err
		}
		switch {
		case v.Version != in.Version:
			return conflict("VERSION_CONFLICT", "The approval request has changed; reload it.")
		case v.State != "PENDING":
			return conflict("APPROVAL_DECIDED", "The approval request is "+v.State+".")
		}
		to := "REJECTED"
		if in.Decision == "APPROVE" {
			to = "APPROVED"
			if err = s.requireConsent(ctx, d, v.PropertyID, ConsentManagerAssignment, v.ID, accountOf(subj)); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE manager_approval_requests SET state=$2,decided_by=$3,decided_at=$4,decision_note=$5,version=version+1 WHERE id=$1`, v.ID, to, accountOf(subj), s.now(), in.Note); err != nil {
			return err
		}
		if err = s.record(ctx, "manager.approval_request."+strings.ToLower(in.Decision), AggAssignment, v.AssignmentID, map[string]any{"approval_request_id": v.ID, "action": v.Action, "digest": v.Digest}, nil); err != nil {
			return err
		}
		out, err = scanApprovalRequest(tx.QueryRow(ctx, `SELECT `+approvalCols+` FROM manager_approval_requests WHERE id=$1`, v.ID))
		return err
	})
	return out, err
}

// saleAdvice checks a recommendation under row locks. It cannot change the
// sale stage, decide a buyer offer, waive a condition or settle a transaction.
// Those actions always use the owner's existing sale.manage policy.
func (s *Service) saleAdvice(ctx context.Context, property ids.ID, action string, p map[string]any, amount *int64, currency *string) (string, error) {
	var v struct {
		Version      int64  `json:"version"`
		OfferVersion int64  `json:"offer_version"`
		Amount       int64  `json:"amount_minor"`
		Offered      int64  `json:"offered_minor"`
		Currency     string `json:"currency"`
		Decision     string `json:"decision"`
		To           string `json:"to"`
	}
	id, err := payloadID(p, "sale_id")
	if err != nil {
		return "", err
	}
	if err = decodePayload(p, &v); err != nil {
		return "", err
	}
	tx := mustTx(ctx)
	sale, err := s.q.GetSaleForUpdate(ctx, tx, id)
	if isNoRows(err) || err == nil && sale.PropertyID != property {
		return "", notFound(AggSale)
	}
	if err != nil {
		return "", err
	}
	if sale.Version != v.Version {
		return "", conflict("VERSION_CONFLICT", "The sale changed. Review it again.")
	}
	if action != "SALE_OFFER" {
		i := slices.Index(saleForward, sale.Status)
		if len(p) != 4 || i < 0 || i+1 >= len(saleForward) || saleForward[i+1] != v.To || (v.To == "COMPLETED") != (action == "SALE_HANDOVER") {
			return "", apperrors.InvalidStateTransition(sale.Status, v.To)
		}
		return "Manager recommends " + strings.ToLower(strings.ReplaceAll(v.To, "_", " ")) + ". Owner review required.", nil
	}
	offerID, err := payloadID(p, "offer_id")
	if err != nil {
		return "", err
	}
	offer, err := s.q.GetSaleOfferForUpdate(ctx, tx, offerID)
	if isNoRows(err) || err == nil && offer.SaleID != id {
		return "", notFound("sale_offer")
	}
	if err != nil {
		return "", err
	}
	if sale.Status != "OFFERING" || offer.Status != "SUBMITTED" || offer.MadeBy != "BUYER" || !offer.ExpiresAt.After(s.now()) || offer.Version != v.OfferVersion {
		return "", conflict("OFFER_CHANGED", "Review the current offer and deadline.")
	}
	if len(p) != 9 || !slices.Contains([]string{"ACCEPT", "DECLINE", "COUNTER"}, v.Decision) || v.Offered != offer.AmountMinor || v.Currency != offer.Currency || v.Amount <= 0 || v.Decision != "COUNTER" && v.Amount != v.Offered || amount != nil && *amount != v.Amount || currency != nil && *currency != v.Currency {
		return "", apperrors.InvalidRequest("Recommend a decision for the current offer, amount and currency.")
	}
	return "Manager recommends " + strings.ToLower(v.Decision) + " for the buyer offer. Owner decision required.", nil
}
