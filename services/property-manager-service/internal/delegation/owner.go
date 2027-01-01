package delegation

// Owner mandates. The Individual Owner service is the authority for a
// manager assignment on an owner's property: it publishes
// manager.assignment.created/updated/revoked.v1 naming this service's
// manager account (manager_domain "property-manager", manager_ref_id = the
// account id). This file keeps the manager's projection of those
// assignments, and lets the manager respond to a PROPOSED assignment and
// record activity on an active one. Both are delivered to the owner through
// the transactional outbox (manager.mandate.responded.v1,
// manager.activity.recorded.v1) and re-authorized there against the live
// assignment, so the owner never depends on this projection being current.
// Locally, a revoked, terminated, expired or suspended assignment (or one
// whose term has ended) immediately blocks further responses and activity.

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/appointments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/notify"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// OwnerConsumer is the durable consumer of owner assignment events.
const OwnerConsumer = "property-manager-service-owner-mandates"

// OwnerEvents are the consumed Individual Owner event types.
var OwnerEvents = []string{"manager.assignment.created.v1", "manager.assignment.updated.v1", "manager.assignment.revoked.v1"}

// OwnerHandler exposes the owner assignment projection with the producer and
// type checks applied by the worker (worker and tests).
func OwnerHandler(rt *domainkit.Runtime) domainkit.Handler {
	return domainkit.UpstreamHandler(platform.IndividualOwnerService, OwnerEvents, (&svc{rt: rt}).onOwner)
}

var ownerStatuses = map[string]bool{"PROPOSED": true, "ACCEPTED": true, "ACTIVE": true, "SUSPENDED": true, "EXPIRING": true, "REVOKED": true, "EXPIRED": true, "TERMINATED": true}

// ownerAssignment is the consumed subset of the owner AssignmentEvent.
type ownerAssignment struct {
	AssignmentID        ids.ID    `json:"assignment_id"`
	PropertyID          ids.ID    `json:"property_id"`
	ManagerDomain       string    `json:"manager_domain"`
	ManagerRefID        ids.ID    `json:"manager_ref_id"`
	RoleType            string    `json:"role_type"`
	Status              string    `json:"status"`
	Capabilities        []string  `json:"capabilities"`
	SpendLimitMinor     int64     `json:"spend_limit_minor"`
	EmergencyLimitMinor int64     `json:"emergency_limit_minor"`
	Currency            string    `json:"currency"`
	EmergencyRule       string    `json:"emergency_rule"`
	PermissionVersion   int32     `json:"permission_version"`
	StartsAt            time.Time `json:"starts_at"`
	EndsAt              time.Time `json:"ends_at"`
	ReportSchedule      string    `json:"report_schedule"`
	ReasonCode          *string   `json:"reason_code"`
	AssignmentVersion   int64     `json:"assignment_version"`
}

// onOwner projects an owner assignment naming a manager account here.
// Deliveries carry the whole assignment; a version at or below the
// projected one is stale (duplicate or out of order) and changes nothing.
func (s *svc) onOwner(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	if e.AggregateType != "manager_assignment" {
		return events.Permanent(errors.New("unexpected aggregate type " + e.AggregateType))
	}
	var a ownerAssignment
	if err := e.DecodePayload(&a); err != nil {
		return events.Permanent(err)
	}
	if a.AssignmentID.IsZero() || a.PropertyID.IsZero() || a.ManagerRefID.IsZero() || a.AssignmentVersion <= 0 || !ownerStatuses[a.Status] ||
		a.StartsAt.IsZero() || a.EndsAt.IsZero() || a.RoleType == "" {
		return events.Permanent(errors.New("invalid owner assignment payload"))
	}
	if a.ManagerDomain != string(platform.DomainPropertyManager) {
		return nil // a Business Operations manager: not addressed to this service
	}
	if a.Capabilities == nil {
		a.Capabilities = []string{}
	}
	var id, manager ids.ID
	var version int64
	if err := appointments.LockAssignment(ctx, tx, a.AssignmentID); err != nil {
		return err
	}
	err := tx.QueryRow(ctx, `SELECT id,manager_account_id,owner_version FROM owner_mandates WHERE owner_assignment_id=$1 FOR UPDATE`, a.AssignmentID).Scan(&id, &manager, &version)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		var status string
		var roles []string
		err = tx.QueryRow(ctx, `SELECT status,roles FROM domain_accounts WHERE id=$1`, a.ManagerRefID).Scan(&status, &roles)
		if errors.Is(err, pgx.ErrNoRows) {
			return events.Permanent(errors.New("owner assignment names an unknown manager account"))
		}
		if err != nil {
			return err
		}
		if status != "ACTIVE" || !hasRole(roles, Role) {
			return events.Permanent(errors.New("owner assignment names an inactive or non-manager account"))
		}
		_, err = tx.Exec(ctx, `INSERT INTO owner_mandates(id,owner_assignment_id,property_id,manager_account_id,role_type,capabilities,spend_limit_minor,emergency_limit_minor,currency,emergency_rule,permission_version,report_schedule,owner_status,owner_reason_code,owner_version,starts_at,ends_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)`,
			ids.New(), a.AssignmentID, a.PropertyID, a.ManagerRefID, a.RoleType, a.Capabilities, a.SpendLimitMinor, a.EmergencyLimitMinor, a.Currency, a.EmergencyRule,
			a.PermissionVersion, a.ReportSchedule, a.Status, a.ReasonCode, a.AssignmentVersion, a.StartsAt, a.EndsAt)
		if err != nil {
			return err
		}
		if err = notify.Enqueue(ctx, tx, a.ManagerRefID, notify.TemplateMandateUpdated, map[string]string{"property_ref": a.PropertyID.String(), "status": a.Status},
			"owner-mandate:"+a.AssignmentID.String()+":"+strconv.FormatInt(a.AssignmentVersion, 10)); err != nil {
			return err
		}
		// An assignment made from a PM agreement is linked to it (and its firm).
		return appointments.LinkProjection(ctx, tx, "OWNER", a.AssignmentID)
	case err != nil:
		return err
	}
	if manager != a.ManagerRefID {
		return events.Permanent(errors.New("owner assignment changed its manager"))
	}
	if a.AssignmentVersion <= version {
		return nil // stale or duplicate
	}
	_, err = tx.Exec(ctx, `UPDATE owner_mandates SET property_id=$2,role_type=$3,capabilities=$4,spend_limit_minor=$5,emergency_limit_minor=$6,currency=$7,emergency_rule=$8,permission_version=$9,
		report_schedule=$10,owner_status=$11,owner_reason_code=$12,owner_version=$13,starts_at=$14,ends_at=$15,version=version+1,updated_at=now() WHERE id=$1`,
		id, a.PropertyID, a.RoleType, a.Capabilities, a.SpendLimitMinor, a.EmergencyLimitMinor, a.Currency, a.EmergencyRule, a.PermissionVersion,
		a.ReportSchedule, a.Status, a.ReasonCode, a.AssignmentVersion, a.StartsAt, a.EndsAt)
	if err != nil {
		return err
	}
	if err = appointments.LinkProjection(ctx, tx, "OWNER", a.AssignmentID); err != nil {
		return err
	}
	// The owner is authoritative: suspension, revocation, termination and
	// expiry flow to PM-held approvals and staff grants and to the agreement
	// and appointment the assignment is bound to.
	if err = commands.MandateChanged(ctx, tx, "OWNER", id, a.Status); err != nil {
		return err
	}
	if err = notify.Enqueue(ctx, tx, manager, notify.TemplateMandateUpdated, map[string]string{"property_ref": a.PropertyID.String(), "status": a.Status},
		"owner-mandate:"+a.AssignmentID.String()+":"+strconv.FormatInt(a.AssignmentVersion, 10)); err != nil {
		return err
	}
	return appointments.SourceStateChanged(ctx, tx, s.rt, "OWNER", a.AssignmentID, a.Status)
}

func hasRole(roles []string, role string) bool {
	for _, r := range roles {
		if r == role {
			return true
		}
	}
	return false
}

// OwnerMandate is the manager's view of an owner assignment.
type OwnerMandate struct {
	ID                  ids.ID     `json:"id"`
	OwnerAssignmentID   ids.ID     `json:"owner_assignment_id"`
	PropertyID          ids.ID     `json:"property_id"`
	RoleType            string     `json:"role_type"`
	Capabilities        []string   `json:"capabilities"`
	SpendLimitMinor     int64      `json:"spend_limit_minor"`
	EmergencyLimitMinor int64      `json:"emergency_limit_minor"`
	Currency            string     `json:"currency"`
	EmergencyRule       string     `json:"emergency_rule"`
	PermissionVersion   int32      `json:"permission_version"`
	ReportSchedule      string     `json:"report_schedule"`
	OwnerStatus         string     `json:"owner_status"`
	OwnerReasonCode     *string    `json:"owner_reason_code"`
	OwnerVersion        int64      `json:"owner_version"`
	StartsAt            time.Time  `json:"starts_at"`
	EndsAt              time.Time  `json:"ends_at"`
	Response            *string    `json:"response"`
	RespondedAt         *time.Time `json:"responded_at"`
	CanRespond          bool       `json:"can_respond"`
	CanRecordActivity   bool       `json:"can_record_activity"`
	Version             int64      `json:"version"`
	CreatedAt           time.Time  `json:"created_at"`
	// AgreementID is the priced management agreement the mandate is bound
	// to; without one the mandate is LEGACY_TERMS_UNCONFIRMED: it keeps
	// only its historical permissions and carries no fee.
	AgreementID *ids.ID `json:"agreement_id"`
	TermsStatus string  `json:"terms_status"`
	FeeEligible bool    `json:"fee_eligible"`
}

const ownerMandateColumns = `id,owner_assignment_id,property_id,role_type,capabilities,spend_limit_minor,emergency_limit_minor,currency,emergency_rule,permission_version,report_schedule,owner_status,owner_reason_code,owner_version,starts_at,ends_at,response,responded_at,version,created_at,agreement_id`

func (s *svc) scanOwnerMandate(row pgx.Row) (OwnerMandate, error) {
	var m OwnerMandate
	err := row.Scan(&m.ID, &m.OwnerAssignmentID, &m.PropertyID, &m.RoleType, &m.Capabilities, &m.SpendLimitMinor, &m.EmergencyLimitMinor, &m.Currency, &m.EmergencyRule,
		&m.PermissionVersion, &m.ReportSchedule, &m.OwnerStatus, &m.OwnerReasonCode, &m.OwnerVersion, &m.StartsAt, &m.EndsAt, &m.Response, &m.RespondedAt, &m.Version, &m.CreatedAt, &m.AgreementID)
	m.TermsStatus, m.FeeEligible = TermsStatus(m.AgreementID)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, apperrors.NotFound("OWNER_MANDATE_NOT_FOUND", "Owner mandate not found.")
	}
	now := s.rt.Now()
	m.CanRespond = m.Response == nil && m.OwnerStatus == "PROPOSED" && now.Before(m.EndsAt)
	m.CanRecordActivity = (m.OwnerStatus == "ACTIVE" || m.OwnerStatus == "EXPIRING") && !now.Before(m.StartsAt) && now.Before(m.EndsAt)
	return m, err
}

func (s *svc) ownedOwnerMandate(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id ids.ID, lock bool) (OwnerMandate, error) {
	query := `SELECT ` + ownerMandateColumns + ` FROM owner_mandates WHERE id=$1 AND manager_account_id=$2`
	if lock {
		query += ` FOR UPDATE`
	}
	return s.scanOwnerMandate(q.QueryRow(ctx, query, id, domainkit.ActorID(ctx)))
}

func (s *svc) listOwnerMandates(w http.ResponseWriter, r *http.Request) {
	limit, at, before, err := api.BeforePage(r.URL.Query(), 200)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT `+ownerMandateColumns+` FROM owner_mandates WHERE manager_account_id=$1 AND ($2::timestamptz IS NULL OR (created_at,id)<($2,$3::uuid)) ORDER BY created_at DESC,id DESC LIMIT $4`, domainkit.ActorID(r.Context()), at, before, limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []OwnerMandate{}
	for rows.Next() {
		m, err := s.scanOwnerMandate(rows)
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
		next = api.BeforeCursor(last.CreatedAt, last.ID)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "next_cursor": next})
}

// OwnerActivity is activity the manager recorded on an owner mandate.
type OwnerActivity struct {
	ID           ids.ID    `json:"id"`
	ActivityType string    `json:"activity_type"`
	RefType      *string   `json:"ref_type"`
	RefID        *ids.ID   `json:"ref_id"`
	Summary      string    `json:"summary"`
	CreatedAt    time.Time `json:"created_at"`
}

func (s *svc) getOwnerMandate(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	var m OwnerMandate
	if err == nil {
		m, err = s.ownedOwnerMandate(r.Context(), s.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT id,activity_type,ref_type,ref_id,summary,created_at FROM owner_mandate_activities WHERE mandate_id=$1 ORDER BY created_at,id`, m.ID)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	acts := []OwnerActivity{}
	for rows.Next() {
		var a OwnerActivity
		if err = rows.Scan(&a.ID, &a.ActivityType, &a.RefType, &a.RefID, &a.Summary, &a.CreatedAt); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		acts = append(acts, a)
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"mandate": m, "activities": acts})
}

type ownerResponseInput struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
}

// respondOwner accepts or declines a PROPOSED owner mandate (version-checked;
// the response is final and replayed for a repeated Idempotency-Key).
func (s *svc) respondOwner(decision string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in ownerResponseInput
		s.rt.Command(w, r, "owner_mandate."+strings.ToLower(decision), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if in.Version <= 0 || len(in.Reason) > 500 {
				return domainkit.Change{}, apperrors.InvalidRequest("The mandate version is required (reason at most 500 characters).")
			}
			m, err := s.ownedOwnerMandate(ctx, tx, id, true)
			if err != nil {
				return domainkit.Change{}, err
			}
			switch {
			case m.Version != in.Version:
				return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The mandate version has changed.")
			case m.Response != nil:
				return domainkit.Change{}, apperrors.Conflict("ALREADY_RESPONDED", "The mandate response was already recorded ("+*m.Response+").")
			case m.OwnerStatus != "PROPOSED":
				return domainkit.Change{}, apperrors.Conflict("MANDATE_NOT_PROPOSED", "The owner assignment is "+m.OwnerStatus+", not awaiting a response.")
			case !s.rt.Now().Before(m.EndsAt):
				return domainkit.Change{}, apperrors.Conflict("MANDATE_EXPIRED", "The mandate term has ended.")
			}
			actor := domainkit.ActorID(ctx)
			if err = tx.QueryRow(ctx, `UPDATE owner_mandates SET response=$2,responded_at=now(),responded_by=$3,version=version+1,updated_at=now() WHERE id=$1 RETURNING responded_at,version`, m.ID, decision, actor).
				Scan(&m.RespondedAt, &m.Version); err != nil {
				return domainkit.Change{}, err
			}
			m.Response, m.CanRespond = &decision, false
			ev, err := s.rt.Event(ctx, "manager.mandate.responded.v1", "owner_mandate", m.ID, map[string]any{"assignment_id": m.OwnerAssignmentID, "manager_ref_id": actor, "decision": decision})
			if err != nil {
				return domainkit.Change{}, err
			}
			return domainkit.Change{Body: m, Events: []events.Envelope{ev},
				Audit: &audit.Event{Action: "owner_mandate." + strings.ToLower(decision), TargetType: "owner_mandate", TargetID: m.ID,
					Changes: map[string]any{"response": decision}, Metadata: map[string]any{"owner_assignment_id": m.OwnerAssignmentID, "reason": in.Reason}}}, nil
		})
	}
}

var activityType = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)

type ownerActivityInput struct {
	ActivityType string  `json:"activity_type"`
	RefType      *string `json:"ref_type"`
	RefID        *ids.ID `json:"ref_id"`
	Summary      string  `json:"summary"`
}

// recordOwnerActivity records manager activity on an active owner mandate.
func (s *svc) recordOwnerActivity(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in ownerActivityInput
	s.rt.Command(w, r, "owner_mandate.activity", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		in.Summary = strings.TrimSpace(in.Summary)
		if !activityType.MatchString(in.ActivityType) || in.Summary == "" || len(in.Summary) > 1000 || in.RefType != nil && (len(*in.RefType) > 60 || *in.RefType == "") ||
			in.RefID != nil && in.RefID.IsZero() {
			return domainkit.Change{}, apperrors.InvalidRequest("activity_type (A-Z, 0-9, _), a summary of at most 1000 characters and an optional ref_type (at most 60) are required.")
		}
		m, err := s.ownedOwnerMandate(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if !m.CanRecordActivity {
			return domainkit.Change{}, apperrors.Conflict("MANDATE_NOT_ACTIVE", "Activity can only be recorded on an active owner mandate.")
		}
		actor, aid := domainkit.ActorID(ctx), ids.New()
		var at time.Time
		if err = tx.QueryRow(ctx, `INSERT INTO owner_mandate_activities(id,mandate_id,activity_type,ref_type,ref_id,summary,created_by) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING created_at`,
			aid, m.ID, in.ActivityType, in.RefType, in.RefID, in.Summary, actor).Scan(&at); err != nil {
			return domainkit.Change{}, err
		}
		payload := map[string]any{"assignment_id": m.OwnerAssignmentID, "manager_ref_id": actor, "activity_type": in.ActivityType, "summary": in.Summary}
		if in.RefType != nil {
			payload["ref_type"] = *in.RefType
		}
		if in.RefID != nil {
			payload["ref_id"] = *in.RefID
		}
		ev, err := s.rt.Event(ctx, "manager.activity.recorded.v1", "owner_mandate", m.ID, payload)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: OwnerActivity{ID: aid, ActivityType: in.ActivityType, RefType: in.RefType, RefID: in.RefID, Summary: in.Summary, CreatedAt: at},
			Events: []events.Envelope{ev},
			Audit:  &audit.Event{Action: "owner_mandate.activity_recorded", TargetType: "owner_mandate", TargetID: m.ID, Metadata: map[string]any{"activity_id": aid, "activity_type": in.ActivityType}}}, nil
	})
}
