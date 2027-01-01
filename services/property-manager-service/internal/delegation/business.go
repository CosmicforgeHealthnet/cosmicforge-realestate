// Business Operations mandates: projection of manager_assignment records,
// acceptance, live authorization readback and delegated maintenance requests.
package delegation

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/appointments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Mandate is the manager's view of a Business management assignment.
type Mandate struct {
	createdAt            time.Time
	ID                   ids.ID     `json:"id"`
	BusinessAssignmentID ids.ID     `json:"business_assignment_id"`
	OrganisationID       ids.ID     `json:"organisation_id"`
	PropertyID           ids.ID     `json:"property_id"`
	Kind                 string     `json:"kind"`
	Title                string     `json:"title"`
	Capabilities         []string   `json:"capabilities"`
	State                string     `json:"state"`
	BusinessState        string     `json:"business_state"`
	EndsAt               *time.Time `json:"ends_at"`
	AcceptedAt           *time.Time `json:"accepted_at"`
	Version              int64      `json:"version"`
	// AgreementID, TermsStatus and FeeEligible: see OwnerMandate.
	AgreementID *ids.ID `json:"agreement_id"`
	TermsStatus string  `json:"terms_status"`
	FeeEligible bool    `json:"fee_eligible"`
}

const mandateColumns = `id,business_assignment_id,organisation_id,property_id,kind,title,capabilities,state,business_state,ends_at,accepted_at,version,agreement_id,created_at`

// TermsStatus classifies a mandate's commercial terms (spec §6): bound to a
// priced agreement, or a legacy mandate made before priced agreements, which
// continues only within its historical permissions with no fee deduction
// until the owner accepts a valid agreement.
func TermsStatus(agreement *ids.ID) (string, bool) {
	if agreement == nil {
		return "LEGACY_TERMS_UNCONFIRMED", false
	}
	return "AGREEMENT", true
}

func scanMandate(row pgx.Row) (Mandate, error) {
	var m Mandate
	err := row.Scan(&m.ID, &m.BusinessAssignmentID, &m.OrganisationID, &m.PropertyID, &m.Kind, &m.Title, &m.Capabilities, &m.State, &m.BusinessState, &m.EndsAt, &m.AcceptedAt, &m.Version, &m.AgreementID, &m.createdAt)
	m.TermsStatus, m.FeeEligible = TermsStatus(m.AgreementID)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, apperrors.NotFound("MANDATE_NOT_FOUND", "Mandate not found.")
	}
	return m, err
}

func (s *svc) owned(ctx context.Context, id ids.ID) (Mandate, error) {
	return scanMandate(s.rt.Pool.QueryRow(ctx, `SELECT `+mandateColumns+` FROM mandates WHERE id=$1 AND manager_account_id=$2`, id, domainkit.ActorID(ctx)))
}

func (s *svc) list(w http.ResponseWriter, r *http.Request) {
	limit, at, before, err := api.BeforePage(r.URL.Query(), 200)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT `+mandateColumns+` FROM mandates WHERE manager_account_id=$1 AND ($2::timestamptz IS NULL OR (created_at,id)<($2,$3::uuid)) ORDER BY created_at DESC,id DESC LIMIT $4`, domainkit.ActorID(r.Context()), at, before, limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Mandate{}
	for rows.Next() {
		m, err := scanMandate(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, m)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var next *string
	if len(out) > limit {
		out = out[:limit]
		last := out[limit-1]
		next = api.BeforeCursor(last.createdAt, last.ID)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "next_cursor": next})
}

// Action is a delegated action performed under a mandate.
type Action struct {
	ID               ids.ID    `json:"id"`
	Action           string    `json:"action"`
	BusinessRecordID ids.ID    `json:"business_record_id"`
	Capability       string    `json:"capability"`
	CreatedAt        time.Time `json:"created_at"`
}

func (s *svc) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	var m Mandate
	if err == nil {
		m, err = s.owned(r.Context(), id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT id,action,business_record_id,capability,created_at FROM mandate_actions WHERE mandate_id=$1 ORDER BY created_at,id`, m.ID)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	actions := []Action{}
	for rows.Next() {
		var a Action
		if err = rows.Scan(&a.ID, &a.Action, &a.BusinessRecordID, &a.Capability, &a.CreatedAt); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		actions = append(actions, a)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"mandate": m, "actions": actions})
}

type reasonInput struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
}

// accept requires Business to confirm, live, that the delegation naming this
// manager is active and unexpired.
func (s *svc) accept(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in reasonInput
	var m Mandate
	var live domainkit.BusinessRecord
	pre := func(ctx context.Context) error {
		var err error
		if m, err = s.owned(ctx, id); err != nil {
			return err
		}
		if m.State != "OFFERED" {
			return apperrors.Conflict("INVALID_TRANSITION", "Only an offered mandate can be accepted.")
		}
		if err = s.rt.CallBusiness(ctx, m.OrganisationID, http.MethodGet, "/partner-records/manager_assignment/"+m.BusinessAssignmentID.String()+"?account_id="+domainkit.ActorID(ctx).String(), "", nil, &live); err != nil {
			return err
		}
		if live.Record.ID != m.BusinessAssignmentID || live.Record.PropertyID != nil && *live.Record.PropertyID != m.PropertyID || !live.Record.ScopeID.IsZero() && live.Record.ScopeID != m.PropertyID {
			return apperrors.Conflict("DELEGATION_MISMATCH", "Business did not confirm the requested assignment and property.")
		}
		if live.Record.State != "ACTIVE" && live.Record.State != "EXPIRING" || live.Record.StartsAt != nil && s.rt.Now().Before(*live.Record.StartsAt) || live.Record.EndsAt == nil || !s.rt.Now().Before(*live.Record.EndsAt) {
			return apperrors.Conflict("DELEGATION_NOT_ACTIVE", "Business has not activated this delegation (or it has ended).")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "mandate.accept", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Version < 0 || len(in.Reason) > 500 {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply a valid version and up to 500 characters for the reason.")
		}
		expected := in.Version
		if expected == 0 {
			// News of the company may have arrived since the reading above.
			// Without a version of the caller only the state decides.
			if err := tx.QueryRow(ctx, `SELECT version FROM mandates WHERE id=$1 FOR UPDATE`, m.ID).Scan(&expected); err != nil {
				return domainkit.Change{}, err
			}
		}
		st, err := domainkit.Move(ctx, tx, "mandates", m.ID, expected, []string{"OFFERED"}, "ACTIVE")
		if err != nil {
			return domainkit.Change{}, err
		}
		caps := capabilities(live.Attributes)
		if err = tx.QueryRow(ctx, `UPDATE mandates SET accepted_at=now(),capabilities=$2,business_state=$3,ends_at=$4,version=version+1 WHERE id=$1 RETURNING accepted_at`, m.ID, caps, live.Record.State, live.Record.EndsAt).Scan(&m.AcceptedAt); err != nil {
			return domainkit.Change{}, err
		}
		m.State, m.Version, m.Capabilities, m.BusinessState, m.EndsAt = st.State, st.Version+1, caps, live.Record.State, live.Record.EndsAt
		return s.change(ctx, m, "ACCEPTED")
	})
}

func (s *svc) decline(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in reasonInput
	s.rt.Command(w, r, "mandate.decline", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		m, err := s.owned(ctx, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		if in.Version < 0 || len(in.Reason) > 500 {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply a valid version and up to 500 characters for the reason.")
		}
		expected := in.Version
		if expected == 0 {
			expected = m.Version
		}
		st, err := domainkit.Move(ctx, tx, "mandates", m.ID, expected, []string{"OFFERED"}, "DECLINED")
		if err != nil {
			return domainkit.Change{}, err
		}
		m.State, m.Version = st.State, st.Version
		return s.change(ctx, m, "DECLINED")
	})
}

func (s *svc) change(ctx context.Context, m Mandate, action string) (domainkit.Change, error) {
	ev, err := s.rt.Event(ctx, "property_manager.mandate.updated.v1", "mandate", m.ID, map[string]any{"mandate_id": m.ID, "business_assignment_id": m.BusinessAssignmentID, "organisation_id": m.OrganisationID, "state": m.State, "action": action, "version": m.Version})
	if err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: m, Audit: &audit.Event{Action: "mandate." + strings.ToLower(action), TargetType: "mandate", TargetID: m.ID, Changes: map[string]any{"state": m.State}, Metadata: map[string]any{"business_assignment_id": m.BusinessAssignmentID}}, Events: []events.Envelope{ev}}, nil
}

// authorization is the manager-facing readback: Business decides, live.
func (s *svc) authorization(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	capability := r.URL.Query().Get("capability")
	var m Mandate
	if err == nil {
		m, err = s.owned(r.Context(), id)
	}
	if err == nil && capability == "" {
		err = apperrors.InvalidRequest("capability is required.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out map[string]any
	if err = s.rt.CallBusiness(r.Context(), m.OrganisationID, http.MethodGet, "/manager-authorizations/"+m.BusinessAssignmentID.String()+"?property_id="+m.PropertyID.String()+"&capability="+url.QueryEscape(capability), "", nil, &out); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	allowed := out["allowed"] == true && m.State == "ACTIVE"
	domainkit.Data(w, http.StatusOK, map[string]any{"mandate_id": m.ID, "capability": capability, "allowed": allowed, "business_state": out["state"], "expires_at": out["expires_at"], "local_state": m.State})
}

type maintenanceInput struct {
	Kind      string  `json:"kind" schema:"required,enum=CORRECTIVE|GUEST_REQUEST|SAFETY|INSPECTION_FINDING|QUALITY_ISSUE"`
	Title     string  `json:"title" schema:"required,min=3,max=200"`
	SubjectID *ids.ID `json:"subject_id,omitempty"`
	Reason    string  `json:"reason" schema:"required,min=3,max=2000"`
}

// maintenanceRequest performs a delegated action. Business re-validates the
// live delegation (state, expiry, scope, capability) in its own transaction.
func (s *svc) maintenanceRequest(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in maintenanceInput
	var m Mandate
	var record domainkit.BusinessOps
	key := r.Header.Get("Idempotency-Key")
	pre := func(ctx context.Context) error {
		var err error
		if m, err = s.owned(ctx, id); err != nil {
			return err
		}
		if m.State != "ACTIVE" {
			return apperrors.PermissionDenied("The mandate is not active.")
		}
		if !slices.Contains(m.Capabilities, "maintenance:write") {
			return apperrors.PermissionDenied("The mandate does not include maintenance:write.")
		}
		if !slices.Contains([]string{"CORRECTIVE", "GUEST_REQUEST", "SAFETY", "INSPECTION_FINDING", "QUALITY_ISSUE"}, in.Kind) || len(strings.TrimSpace(in.Title)) < 3 || len(in.Title) > 200 || len(strings.TrimSpace(in.Reason)) < 3 || len(in.Reason) > 2000 || len(key) < 8 || len(key) > 120 {
			return apperrors.InvalidRequest("Choose a maintenance category and give a title and reason. Use an 8–120 character request key.")
		}
		// A replay at Business can refer to an earlier request with the same
		// external reference. Accept only the record bound to this assignment.
		var out struct {
			domainkit.BusinessOps
			SubjectID  *ids.ID `json:"subject_id"`
			Attributes struct {
				Assignment string `json:"delegated_by_assignment"`
				Actor      string `json:"manager_account"`
				Capability string `json:"delegated_capability"`
			} `json:"attributes"`
		}
		if err = s.rt.CallBusiness(ctx, m.OrganisationID, http.MethodPost, "/manager-assignments/"+m.BusinessAssignmentID.String()+"/maintenance-requests", "pm:"+m.ID.String()+":"+key,
			map[string]any{"account_id": domainkit.ActorID(ctx), "request_key": key, "kind": in.Kind, "title": in.Title, "subject_id": in.SubjectID, "reason": in.Reason}, &out); err != nil {
			return err
		}
		record = out.BusinessOps
		if record.ID.IsZero() || record.PropertyID == nil || *record.PropertyID != m.PropertyID || record.ScopeID != m.PropertyID || record.ExternalReference != "pm-request:"+key || out.Attributes.Assignment != m.BusinessAssignmentID.String() || out.Attributes.Actor != domainkit.ActorID(ctx).String() || out.Attributes.Capability != "maintenance:write" {
			return apperrors.Unavailable("Business did not confirm the maintenance request for this assignment. Check the original request before retrying.")
		}
		if record.Kind != in.Kind || record.Title != in.Title || (out.SubjectID == nil) != (in.SubjectID == nil) || (out.SubjectID != nil && *out.SubjectID != *in.SubjectID) {
			return apperrors.Conflict("REQUEST_CHANGED", "The record differs from the original maintenance request. Check the existing request.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "mandate.maintenance_request", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		aid := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO mandate_actions(id,mandate_id,action,request_key,business_record_id,capability,created_by) VALUES($1,$2,'MAINTENANCE_REQUEST',$3,$4,'maintenance:write',$5) ON CONFLICT (mandate_id,request_key) DO NOTHING`, aid, m.ID, key, record.ID, domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := s.rt.Event(ctx, "property_manager.action.recorded.v1", "mandate", m.ID, map[string]any{"mandate_id": m.ID, "business_assignment_id": m.BusinessAssignmentID, "organisation_id": m.OrganisationID, "action": "MAINTENANCE_REQUEST", "business_record_id": record.ID})
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"action_id": aid, "mandate_id": m.ID, "business_record": record},
			Audit: &audit.Event{Action: "mandate.action_performed", TargetType: "mandate", TargetID: m.ID, Metadata: map[string]any{"action": "MAINTENANCE_REQUEST", "business_record_id": record.ID}}, Events: []events.Envelope{ev}}, nil
	})
}

func capabilities(attrs map[string]any) []string {
	raw, _ := attrs["capabilities"].([]any)
	out := []string{}
	for _, v := range raw {
		if c, ok := v.(string); ok {
			out = append(out, c)
		}
	}
	return out
}

var businessToLocal = map[string]string{"SUSPENDED": "SUSPENDED", "REVOKED": "REVOKED", "TERMINATED": "REVOKED", "EXPIRED": "EXPIRED"}

// onBusiness projects management assignments naming a manager account here.
func (s *svc) onBusiness(ctx context.Context, tx pgx.Tx, e events.Envelope, b domainkit.BusinessEvent) error {
	account, ok := s.rt.AccountFromReference(b.Snapshot.CounterpartyReference)
	if !ok || b.Snapshot.Domain != "manager_assignment" || b.PropertyID == nil {
		return nil
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM domain_accounts WHERE id=$1)`, account).Scan(&exists); err != nil || !exists {
		return err
	}
	if err := appointments.LockAssignment(ctx, tx, b.TargetID); err != nil {
		return err
	}
	caps := capabilities(b.Snapshot.Attributes)
	var m Mandate
	m, err := scanMandate(tx.QueryRow(ctx, `SELECT `+mandateColumns+` FROM mandates WHERE business_assignment_id=$1 FOR UPDATE`, b.TargetID))
	if err != nil {
		var ae *apperrors.Error
		if !errors.As(err, &ae) {
			return err
		}
		id := ids.New()
		if _, err = tx.Exec(ctx, `INSERT INTO mandates(id,business_assignment_id,organisation_id,property_id,manager_account_id,kind,title,capabilities,state,business_state,business_version,ends_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'OFFERED',$9,$10,$11)`,
			id, b.TargetID, b.OrganisationID, *b.PropertyID, account, b.Snapshot.Kind, truncate(b.Snapshot.Title, 200), caps, b.State, b.Version, b.Snapshot.EndsAt); err != nil {
			return err
		}
		if err = appointments.LinkProjection(ctx, tx, "BUSINESS", b.TargetID); err != nil {
			return err
		}
		return s.emit(ctx, tx, id, b, "OFFERED")
	}
	if b.Version <= 0 || m.BusinessState == b.State && len(caps) == 0 {
		return nil
	}
	to := businessToLocal[b.State]
	switch {
	case to != "" && m.State != to && !(to == "SUSPENDED" && m.State != "ACTIVE"):
		if _, err = domainkit.Move(ctx, tx, "mandates", m.ID, m.Version, []string{m.State}, to); err != nil {
			var ae *apperrors.Error
			if !errors.As(err, &ae) {
				return err
			}
		} else {
			m.Version++
		}
	case (b.State == "ACTIVE" || b.State == "EXPIRING") && m.State == "SUSPENDED":
		if _, err = domainkit.Move(ctx, tx, "mandates", m.ID, m.Version, []string{"SUSPENDED"}, "ACTIVE"); err != nil {
			return err
		}
		m.Version++
	}
	if len(caps) == 0 {
		caps = m.Capabilities
	}
	if _, err = tx.Exec(ctx, `UPDATE mandates SET business_state=$2,business_version=greatest(business_version,$3),capabilities=$4,ends_at=coalesce($5,ends_at),version=version+1,updated_at=now() WHERE id=$1`, m.ID, b.State, b.Version, caps, b.Snapshot.EndsAt); err != nil {
		return err
	}
	if err = appointments.LinkProjection(ctx, tx, "BUSINESS", b.TargetID); err != nil {
		return err
	}
	// The source is authoritative: suspension, revocation, termination and
	// expiry flow to the agreement and appointment it is bound to.
	if err = commands.MandateChanged(ctx, tx, "BUSINESS", m.ID, b.State); err != nil {
		return err
	}
	if err = appointments.SourceStateChanged(ctx, tx, s.rt, "BUSINESS", b.TargetID, b.State); err != nil {
		return err
	}
	return s.emit(ctx, tx, m.ID, b, "BUSINESS_"+b.Operation)
}

func (s *svc) emit(ctx context.Context, tx pgx.Tx, id ids.ID, b domainkit.BusinessEvent, action string) error {
	ev, err := s.rt.Event(ctx, "property_manager.mandate.updated.v1", "mandate", id, map[string]any{"mandate_id": id, "business_assignment_id": b.TargetID, "organisation_id": b.OrganisationID, "business_state": b.State, "action": action})
	if err != nil {
		return err
	}
	return s.rt.Outbox.Add(ctx, tx, ev)
}

func (s *svc) internalMandate(w http.ResponseWriter, r *http.Request) {
	p, err := domainkit.RequireCaller(r.Context(), platform.BusinessOperationsService, platform.AdminService)
	var id ids.ID
	if err == nil {
		id, err = pathID(r)
	}
	if err == nil {
		var m Mandate
		if m, err = scanMandate(s.rt.Pool.QueryRow(r.Context(), `SELECT `+mandateColumns+` FROM mandates WHERE business_assignment_id=$1`, id)); err == nil {
			// Business reads only its own organisation's mandates.
			if p.Service == platform.BusinessOperationsService && p.Delegation.OrganizationID != m.OrganisationID {
				err = apperrors.NotFound("MANDATE_NOT_FOUND", "Mandate not found.")
			} else {
				domainkit.Data(w, http.StatusOK, m)
				return
			}
		}
	}
	domainkit.Fail(w, r, err)
}

// sweep expires mandates whose delegation window has ended.
func (s *svc) sweep(ctx context.Context) error {
	_, err := s.rt.Pool.Exec(ctx, `UPDATE mandates SET state='EXPIRED',version=version+1,updated_at=now() WHERE state IN ('OFFERED','ACTIVE','SUSPENDED') AND ends_at IS NOT NULL AND ends_at<=now()`)
	return err
}
