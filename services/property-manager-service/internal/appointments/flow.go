package appointments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Appointment is an appointment request.
type Appointment struct {
	ID               ids.ID    `json:"id"`
	QuoteID          ids.ID    `json:"quote_id"`
	Source           string    `json:"source"`
	SourcePartyID    ids.ID    `json:"source_party_id"`
	ProfileID        ids.ID    `json:"profile_id"`
	ManagerOwnerType string    `json:"manager_owner_type"`
	ManagerOwnerID   ids.ID    `json:"manager_owner_id"`
	State            string    `json:"state"`
	Reason           *string   `json:"reason"`
	ExpiresAt        time.Time `json:"expires_at"`
	Version          int64     `json:"version"`
	CreatedAt        time.Time `json:"created_at"`
	AgreementID      *ids.ID   `json:"agreement_id"`
	Quote            *Quote    `json:"quote,omitempty"`
	reservation      *ids.ID
}

const apptCols = `a.id,a.quote_id,a.source,a.source_party_id,a.profile_id,a.manager_owner_type,a.manager_owner_id,
	CASE WHEN a.state IN ('REQUESTED','PENDING_SIGNATURE') AND a.expires_at<=now() THEN 'EXPIRED' ELSE a.state END,a.reason,a.expires_at,a.version,a.created_at,g.id,a.capacity_reservation_id`
const apptFrom = ` FROM appointment_requests a LEFT JOIN management_agreements g ON g.appointment_id=a.id `

func scanAppt(row pgx.Row) (Appointment, error) {
	var a Appointment
	err := row.Scan(&a.ID, &a.QuoteID, &a.Source, &a.SourcePartyID, &a.ProfileID, &a.ManagerOwnerType, &a.ManagerOwnerID, &a.State, &a.Reason, &a.ExpiresAt, &a.Version, &a.CreatedAt, &a.AgreementID, &a.reservation)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, apperrors.NotFound("APPOINTMENT_NOT_FOUND", "Appointment not found.")
	}
	return a, err
}

func (m *Module) withQuote(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, a Appointment) (Appointment, error) {
	quote, err := scanQuote(q.QueryRow(ctx, `SELECT `+quoteCols+` FROM fee_quotes WHERE id=$1`, a.QuoteID))
	a.Quote = &quote
	return a, err
}

func (m *Module) apptEvent(ctx context.Context, a Appointment) (events.Envelope, error) {
	reason := ""
	if a.Reason != nil {
		reason = *a.Reason
	}
	return m.rt.Event(ctx, "property_manager.appointment.updated.v1", "appointment", a.ID, map[string]any{"appointment_id": a.ID, "quote_id": a.QuoteID, "source": a.Source,
		"source_party_id": a.SourcePartyID, "state": a.State, "reason": reason, "version": a.Version})
}

// move transitions an appointment inside tx, recording history.
func (m *Module) move(ctx context.Context, tx pgx.Tx, a *Appointment, to, reason, domain string, actor ids.ID) error {
	var r *string
	if reason != "" {
		r = &reason
	}
	var decided *ids.ID
	if domain == string(platform.DomainPropertyManager) && !actor.IsZero() {
		decided = &actor
	}
	if err := tx.QueryRow(ctx, `UPDATE appointment_requests SET state=$2,reason=coalesce($3,reason),decided_by=coalesce($4,decided_by),version=version+1,updated_at=now() WHERE id=$1 RETURNING version`,
		a.ID, to, r, decided).Scan(&a.Version); err != nil {
		return err
	}
	from := a.State
	a.State = to
	if r != nil {
		a.Reason = r
	}
	return m.history(ctx, tx, a.ID, from, to, reason, domain, actor)
}

// ---- source side ----

type appointmentInput struct {
	QuoteID ids.ID `json:"quote_id" schema:"required"`
}

func (m *Module) createAppointment(w http.ResponseWriter, r *http.Request) {
	var in appointmentInput
	m.rt.Command(w, r, "appointments.request", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		pty, err := sourceParty(ctx)
		if err != nil {
			return domainkit.Change{}, err
		}
		q, err := scanQuote(tx.QueryRow(ctx, `SELECT `+quoteCols+` FROM fee_quotes WHERE id=$1 AND source=$2 AND source_party_id=$3 FOR UPDATE`, in.QuoteID, pty.Source, pty.ID))
		if err != nil {
			return domainkit.Change{}, err
		}
		if q.State != "LOCKED" {
			return domainkit.Change{}, apperrors.Conflict("QUOTE_"+q.State, "The quote is "+strings.ToLower(q.State)+"; take a fresh quote.")
		}
		var listed bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM manager_profiles WHERE id=$1 AND state='PUBLISHED')`, q.ProfileID).Scan(&listed); err != nil {
			return domainkit.Change{}, err
		}
		if !listed {
			return domainkit.Change{}, apperrors.Conflict("MANAGER_NOT_AVAILABLE", "The manager is not accepting new appointments.")
		}
		a := Appointment{ID: ids.New(), QuoteID: q.ID, Source: q.Source, SourcePartyID: q.SourcePartyID, ProfileID: q.ProfileID, ManagerOwnerType: q.ManagerOwnerType,
			ManagerOwnerID: q.ManagerOwnerID, State: "REQUESTED", ExpiresAt: m.rt.Now().Add(apptTTL), Version: 1}
		if _, err = tx.Exec(ctx, `INSERT INTO appointment_requests(id,quote_id,source,source_party_id,profile_id,manager_owner_type,manager_owner_id,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			a.ID, a.QuoteID, a.Source, a.SourcePartyID, a.ProfileID, a.ManagerOwnerType, a.ManagerOwnerID, a.ExpiresAt); err != nil {
			return domainkit.Change{}, err
		}
		res, err := firms.Reserve(ctx, tx, q.capacityRule, q.UnitCount, "APPOINTMENT", a.ID, a.ExpiresAt)
		if err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE appointment_requests SET capacity_reservation_id=$2 WHERE id=$1`, a.ID, res); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE fee_quotes SET state='ACCEPTED',accepted_at=now() WHERE id=$1`, q.ID); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.history(ctx, tx, a.ID, "", "REQUESTED", "", pty.Domain, pty.Actor); err != nil {
			return domainkit.Change{}, err
		}
		q.State = "ACCEPTED"
		a.Quote = &q
		ev, err := m.apptEvent(ctx, a)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: a, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "appointment.requested", TargetType: "appointment", TargetID: a.ID, Metadata: map[string]any{"quote_id": q.ID, "total_minor": q.TotalMinor}}}, nil
	})
}

func (m *Module) sourceAppointment(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id ids.ID, lock bool) (Appointment, party, error) {
	pty, err := sourceParty(ctx)
	if err != nil {
		return Appointment{}, pty, err
	}
	sql := `SELECT ` + apptCols + apptFrom + `WHERE a.id=$1 AND a.source=$2 AND a.source_party_id=$3`
	if lock {
		sql += ` FOR UPDATE OF a`
	}
	a, err := scanAppt(q.QueryRow(ctx, sql, id, pty.Source, pty.ID))
	return a, pty, err
}

func (m *Module) getAppointmentSource(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "appointment_id")
	var a Appointment
	if err == nil {
		a, _, err = m.sourceAppointment(r.Context(), m.rt.Pool, id, false)
	}
	if err == nil {
		a, err = m.withQuote(r.Context(), m.rt.Pool, a)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, a)
}

func (m *Module) release(ctx context.Context, tx pgx.Tx, a Appointment) error {
	if a.reservation == nil {
		return nil
	}
	return firms.Release(ctx, tx, *a.reservation)
}

func (m *Module) cancelAppointment(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "appointment_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in reasonInput
	m.rt.Command(w, r, "appointments.cancel", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		a, pty, err := m.sourceAppointment(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if a.State != "REQUESTED" && a.State != "PENDING_SIGNATURE" && a.State != "PENDING_AUTHORITY" {
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "Only an appointment that is not yet active can be cancelled.")
		}
		if err = m.release(ctx, tx, a); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.move(ctx, tx, &a, "CANCELLED", strings.TrimSpace(in.Reason), pty.Domain, pty.Actor); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE management_agreements SET state='TERMINATED',version=version+1,updated_at=now() WHERE appointment_id=$1 AND state IN ('PENDING_SIGNATURES','SIGNED')`, a.ID); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.apptEvent(ctx, a)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: a, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "appointment.cancelled", TargetType: "appointment", TargetID: a.ID}}, nil
	})
}

// ---- manager side ----

type contractFilters struct {
	limit  int
	before *time.Time
	last   *ids.ID
	owner  *ids.ID
	only   bool
}

func contractPage(r *http.Request, view string) (contractFilters, error) {
	q := r.URL.Query()
	var page contractFilters
	var err error
	page.limit, page.before, page.last, err = api.BeforePage(q, 200)
	if err != nil {
		return page, err
	}
	if q.Has("manager_owner_id") {
		owner, e := ids.ParseV7(q.Get("manager_owner_id"))
		if e != nil || len(q["manager_owner_id"]) != 1 {
			return page, apperrors.InvalidRequest("Choose a valid manager account or firm.")
		}
		page.owner = &owner
	}
	page.only = q.Get("view") == view
	if q.Has("view") && (len(q["view"]) != 1 || (!page.only && q.Get("view") != "ALL")) {
		return page, apperrors.InvalidRequest("Unknown contract view.")
	}
	return page, nil
}

func (m *Module) listAppointments(w http.ResponseWriter, r *http.Request) {
	f, err := contractPage(r, "WITH_AGREEMENT")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+apptCols+apptFrom+`WHERE ((a.manager_owner_type='ACCOUNT' AND a.manager_owner_id=$1)
 OR (a.manager_owner_type='FIRM' AND a.manager_owner_id IN (SELECT s.firm_id FROM staff_memberships s JOIN firm_roles ro ON ro.id=s.role_id WHERE s.account_id=$1 AND s.state='ACTIVE' AND $2=ANY(ro.capabilities) AND s.effective_from<=$3 AND (s.effective_to IS NULL OR s.effective_to>$3))))
 AND ($4::uuid IS NULL OR a.manager_owner_id=$4)
 AND (NOT $5::boolean OR g.id IS NOT NULL)
 AND ($6::timestamptz IS NULL OR (a.created_at,a.id)<($6,$7::uuid))
 ORDER BY a.created_at DESC,a.id DESC LIMIT $8`, domainkit.ActorID(r.Context()), firms.CapMandateRespond, m.rt.Now(), f.owner, f.only, f.before, f.last, f.limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []Appointment{}
	var next *string
	for rows.Next() {
		if len(out) == f.limit {
			last := out[len(out)-1]
			next = api.BeforeCursor(last.CreatedAt, last.ID)
			break
		}
		a, err := scanAppt(rows)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, a)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "next_cursor": next})
}

func (m *Module) managerAppointment(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id ids.ID, lock, respond bool) (Appointment, error) {
	sql := `SELECT ` + apptCols + apptFrom + `WHERE a.id=$1`
	if lock {
		sql += ` FOR UPDATE OF a`
	}
	a, err := scanAppt(q.QueryRow(ctx, sql, id))
	if err != nil {
		return a, err
	}
	if err = m.managerRights(ctx, q, a.ManagerOwnerType, a.ManagerOwnerID, respond); err != nil {
		if errors.Is(err, errHidden) {
			return a, apperrors.NotFound("APPOINTMENT_NOT_FOUND", "Appointment not found.")
		}
		return a, err
	}
	return a, nil
}

func (m *Module) getAppointmentManager(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "appointment_id")
	var a Appointment
	if err == nil {
		a, err = m.managerAppointment(r.Context(), m.rt.Pool, id, false, false)
	}
	if err == nil {
		a, err = m.withQuote(r.Context(), m.rt.Pool, a)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, a)
}

// roleCapabilities are the source capabilities requested for a package
// service; the source grants and versions them on its assignment.
var roleCapabilities = map[string][]string{
	"LONG_LET_MANAGEMENT":    {"property.view", "listing.manage", "availability.manage", "listing.pause", "maintenance.request", "inspection.perform"},
	"SHORT_LET_MANAGEMENT":   {"property.view", "listing.manage", "availability.manage", "listing.pause", "maintenance.request", "shortlet.operate"},
	"COMMERCIAL_MANAGEMENT":  {"property.view", "listing.manage", "availability.manage", "maintenance.request", "inspection.perform"},
	"LAND_MANAGEMENT":        {"property.view", "inspection.perform"},
	"HOSPITALITY_OPERATIONS": {"property.view", "availability.manage", "maintenance.request", "shortlet.operate"},
	"INSPECTION":             {"property.view", "inspection.perform"},
}

func (m *Module) acceptAppointment(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "appointment_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in versionInput
	m.rt.Command(w, r, "appointments.accept", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		a, err := m.managerAppointment(ctx, tx, id, true, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if a.Version != in.Version {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The appointment has changed; reload and retry.")
		}
		if a.State != "REQUESTED" {
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "The appointment is "+a.State+".")
		}
		if a, err = m.withQuote(ctx, tx, a); err != nil {
			return domainkit.Change{}, err
		}
		q := a.Quote
		start, _ := time.Parse("2006-01-02", q.BillingStart)
		terms, end, err := m.buildTerms(ctx, tx, *q, start)
		if err != nil {
			return domainkit.Change{}, err
		}
		digest, _ := digestOf(terms)
		agreementID, versionID := ids.New(), ids.New()
		raw, _ := json.Marshal(terms)
		if _, err = tx.Exec(ctx, `INSERT INTO management_agreements(id,appointment_id,source,source_party_id,manager_owner_type,manager_owner_id,starts_on,ends_on) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			agreementID, a.ID, a.Source, a.SourcePartyID, a.ManagerOwnerType, a.ManagerOwnerID, start, end); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO agreement_versions(id,agreement_id,number,quote_id,terms,digest) VALUES($1,$2,1,$3,$4,$5)`, versionID, agreementID, q.ID, raw, digest); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE management_agreements SET current_version_id=$2 WHERE id=$1`, agreementID, versionID); err != nil {
			return domainkit.Change{}, err
		}
		actor := domainkit.ActorID(ctx)
		if err = m.move(ctx, tx, &a, "PENDING_SIGNATURE", "", string(platform.DomainPropertyManager), actor); err != nil {
			return domainkit.Change{}, err
		}
		a.AgreementID = &agreementID
		ev, err := m.apptEvent(ctx, a)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: a, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "appointment.accepted", TargetType: "appointment", TargetID: a.ID, Metadata: map[string]any{"agreement_id": agreementID, "digest": digest}}}, nil
	})
}

// buildTerms assembles the agreement terms for a quote: the parties, the
// exact package version, scope and itemised price, and a term running
// term_months from startsOn. It returns the term's end as well.
func (m *Module) buildTerms(ctx context.Context, tx pgx.Tx, q Quote, startsOn time.Time) (map[string]any, time.Time, error) {
	var pkg struct {
		Name, Description, ServiceCode, Category, Terms string
		Inclusions, Exclusions                          []string
	}
	if err := tx.QueryRow(ctx, `SELECT name,description,service_code,property_category,terms,inclusions,exclusions FROM package_versions WHERE id=$1`, q.PackageVersionID).
		Scan(&pkg.Name, &pkg.Description, &pkg.ServiceCode, &pkg.Category, &pkg.Terms, &pkg.Inclusions, &pkg.Exclusions); err != nil {
		return nil, time.Time{}, err
	}
	end := startsOn.AddDate(0, q.TermMonths, 0)
	return map[string]any{
		"schema": "pm-management-agreement-v1",
		"parties": map[string]any{"source": q.Source, "source_party_id": q.SourcePartyID,
			"manager": map[string]any{"owner_type": q.ManagerOwnerType, "owner_id": q.ManagerOwnerID, "profile_id": q.ProfileID}},
		"service":      map[string]any{"package_id": q.PackageID, "package_version_id": q.PackageVersionID, "name": pkg.Name, "description": pkg.Description, "service_code": pkg.ServiceCode, "property_category": pkg.Category, "inclusions": pkg.Inclusions, "exclusions": pkg.Exclusions, "terms": pkg.Terms},
		"scope":        map[string]any{"items": q.Scope, "digest": q.ScopeDigest, "unit_count": q.UnitCount, "property_count": q.PropertyCount},
		"price":        map[string]any{"quote_id": q.ID, "price_book_version_id": q.PriceBookVersionID, "currency": q.Currency, "interval": q.Interval, "lines": q.Lines, "formula": q.Formula, "estimated": q.Estimated, "gross_minor": q.GrossMinor, "tax_minor": q.TaxMinor, "total_minor": q.TotalMinor, "addons": q.Addons},
		"term":         map[string]any{"starts_on": startsOn.Format("2006-01-02"), "ends_on": end.Format("2006-01-02"), "months": q.TermMonths, "renewal": "BY_NEW_AGREEMENT_OR_DISCLOSED_VERSION_WITH_CONSENT"},
		"permissions":  map[string]any{"requested_capabilities": roleCapabilities[pkg.ServiceCode], "granted_by": "source assignment and its permission versions"},
		"obligations":  map[string]any{"manager": "Operate only within the source's current mandate; no personal rent collection; report " + "MONTHLY" + ".", "owner": "Keep the property and approvals current in the source app."},
		"reporting":    "MONTHLY",
		"termination":  map[string]any{"notice_days": terminationNoticeDays, "handover": "keys, documents, open tasks and balances are handed over; operational access ends at termination"},
		"cancellation": "Fees follow the accepted price; proration and refunds use these terms and Payment authority.",
		"fees":         "No fee other than the itemised price above; no private negotiation.",
		"signature":    "In-app acceptance of this exact version (digest). Not a qualified electronic signature.",
	}, end, nil
}

func (m *Module) declineAppointment(w http.ResponseWriter, r *http.Request) {
	m.managerEnd(w, r, "DECLINED", "appointments.decline")
}

func (m *Module) requestScopeChange(w http.ResponseWriter, r *http.Request) {
	m.managerEnd(w, r, "REQUOTE_REQUIRED", "appointments.requote")
}

func (m *Module) managerEnd(w http.ResponseWriter, r *http.Request, to, scope string) {
	id, err := param(r, "appointment_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in reasonInput
	m.rt.Command(w, r, scope, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		a, err := m.managerAppointment(ctx, tx, id, true, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		reason := strings.TrimSpace(in.Reason)
		switch {
		case a.Version != in.Version:
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The appointment has changed; reload and retry.")
		case a.State != "REQUESTED":
			return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "The appointment is "+a.State+".")
		case len(reason) < 3 || len(reason) > 500:
			return domainkit.Change{}, apperrors.InvalidRequest("A reason of 3-500 characters is required.")
		}
		if err = m.release(ctx, tx, a); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.move(ctx, tx, &a, to, reason, string(platform.DomainPropertyManager), domainkit.ActorID(ctx)); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.apptEvent(ctx, a)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: a, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "appointment." + strings.ToLower(to), TargetType: "appointment", TargetID: a.ID, Metadata: map[string]any{"reason": reason}}}, nil
	})
}

// ---- agreements ----

// Acceptance is one party's acceptance.
type Acceptance struct {
	Party       string    `json:"party"`
	ActorDomain string    `json:"actor_domain"`
	ActorID     ids.ID    `json:"actor_id"`
	Digest      string    `json:"digest"`
	Method      string    `json:"method"`
	AcceptedAt  time.Time `json:"accepted_at"`
}

// Agreement is a management agreement with its current version.
type Agreement struct {
	ID               ids.ID          `json:"id"`
	AppointmentID    ids.ID          `json:"appointment_id"`
	Source           string          `json:"source"`
	SourcePartyID    ids.ID          `json:"source_party_id"`
	ManagerOwnerType string          `json:"manager_owner_type"`
	ManagerOwnerID   ids.ID          `json:"manager_owner_id"`
	State            string          `json:"state"`
	StartsOn         string          `json:"starts_on"`
	EndsOn           string          `json:"ends_on"`
	Version          int64           `json:"version"`
	CurrentVersionID ids.ID          `json:"current_version_id"`
	VersionNumber    int             `json:"version_number"`
	Digest           string          `json:"digest"`
	Terms            json.RawMessage `json:"terms"`
	Acceptances      []Acceptance    `json:"acceptances"`
	// ManagerAccountID is the PM account the source names on its
	// assignment: the independent manager, or the firm member who accepted.
	ManagerAccountID *ids.ID   `json:"manager_account_id"`
	FirmID           *ids.ID   `json:"firm_id"`
	Bindings         []Binding `json:"bindings"`
	// Termination: who asked (OWNER, MANAGER or SOURCE_LIFECYCLE), why,
	// when a manager's notice takes effect, and when it ended.
	TerminationRequestedBy *string    `json:"termination_requested_by"`
	TerminationReason      *string    `json:"termination_reason"`
	TerminationEffectiveOn *string    `json:"termination_effective_on"`
	TerminatedAt           *time.Time `json:"terminated_at"`
	HandoverCaseID         *ids.ID    `json:"handover_case_id"`
	// OpenAmendmentID is the amendment in flight, if any.
	OpenAmendmentID *ids.ID `json:"open_amendment_id"`
}

// Binding is a source assignment bound to the agreement.
type Binding struct {
	Source             string    `json:"source"`
	SourceAssignmentID ids.ID    `json:"source_assignment_id"`
	PropertyID         ids.ID    `json:"property_id"`
	PermissionVersion  int       `json:"permission_version"`
	Status             string    `json:"status"`
	BoundAt            time.Time `json:"bound_at"`
}

const agreementCols = `g.id,g.appointment_id,g.source,g.source_party_id,g.manager_owner_type,g.manager_owner_id,g.state,g.starts_on::text,g.ends_on::text,g.version,v.id,v.number,v.digest,v.terms,
			g.termination_requested_by,g.termination_reason,g.termination_effective_on::text,g.terminated_at,
			(SELECT h.id FROM handover_cases h WHERE h.agreement_id=g.id),
			(SELECT x.id FROM agreement_amendments x WHERE x.agreement_id=g.id AND x.state IN ('DRAFT','QUOTED','ACCEPTED_BY_PARTIES','PENDING_SOURCE') AND x.expires_at>now())`

func (g *Agreement) targets() []any {
	return []any{&g.ID, &g.AppointmentID, &g.Source, &g.SourcePartyID, &g.ManagerOwnerType, &g.ManagerOwnerID, &g.State, &g.StartsOn, &g.EndsOn, &g.Version,
		&g.CurrentVersionID, &g.VersionNumber, &g.Digest, &g.Terms, &g.TerminationRequestedBy, &g.TerminationReason, &g.TerminationEffectiveOn, &g.TerminatedAt, &g.HandoverCaseID, &g.OpenAmendmentID}
}

// Native timestamptz scans and JSON aggregates can use different
// locations for the same instant. Publish these receipts in UTC.
func (g *Agreement) normalizeReceipts() {
	for i := range g.Acceptances {
		g.Acceptances[i].AcceptedAt = g.Acceptances[i].AcceptedAt.UTC()
	}
	for i := range g.Bindings {
		g.Bindings[i].BoundAt = g.Bindings[i].BoundAt.UTC()
	}
}

func (m *Module) loadAgreement(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id ids.ID, lock bool) (Agreement, error) {
	var g Agreement
	sql := `SELECT ` + agreementCols + `
		FROM management_agreements g JOIN agreement_versions v ON v.id=g.current_version_id WHERE g.id=$1`
	if lock {
		sql += ` FOR UPDATE OF g`
	}
	err := q.QueryRow(ctx, sql, id).Scan(g.targets()...)
	if errors.Is(err, pgx.ErrNoRows) {
		return g, apperrors.NotFound("AGREEMENT_NOT_FOUND", "Agreement not found.")
	}
	if err != nil {
		return g, err
	}
	rows, err := q.Query(ctx, `SELECT party,actor_domain,actor_id,digest,method,accepted_at FROM agreement_acceptances WHERE agreement_version_id=$1 ORDER BY accepted_at,party`, g.CurrentVersionID)
	if err != nil {
		return g, err
	}
	g.Acceptances = []Acceptance{}
	for rows.Next() {
		var a Acceptance
		if err = rows.Scan(&a.Party, &a.ActorDomain, &a.ActorID, &a.Digest, &a.Method, &a.AcceptedAt); err != nil {
			rows.Close()
			return g, err
		}
		if a.Party == "MANAGER" {
			acct := a.ActorID
			g.ManagerAccountID = &acct
		}
		g.Acceptances = append(g.Acceptances, a)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return g, err
	}
	if g.ManagerOwnerType == "FIRM" {
		f := g.ManagerOwnerID
		g.FirmID = &f
	} else {
		acct := g.ManagerOwnerID
		g.ManagerAccountID = &acct
	}
	brows, err := q.Query(ctx, `SELECT source,source_assignment_id,property_id,permission_version,status,bound_at FROM source_assignment_bindings WHERE agreement_id=$1 ORDER BY bound_at,source_assignment_id`, g.ID)
	if err != nil {
		return g, err
	}
	defer brows.Close()
	g.Bindings = []Binding{}
	for brows.Next() {
		var b Binding
		if err = brows.Scan(&b.Source, &b.SourceAssignmentID, &b.PropertyID, &b.PermissionVersion, &b.Status, &b.BoundAt); err != nil {
			return g, err
		}
		g.Bindings = append(g.Bindings, b)
	}
	g.normalizeReceipts()
	return g, brows.Err()
}

func (m *Module) agreementEvent(ctx context.Context, g Agreement) (events.Envelope, error) {
	return m.rt.Event(ctx, "property_manager.agreement.updated.v1", "agreement", g.ID, map[string]any{"agreement_id": g.ID, "appointment_id": g.AppointmentID, "source": g.Source,
		"source_party_id": g.SourcePartyID, "state": g.State, "agreement_version_id": g.CurrentVersionID, "digest": g.Digest, "manager_account_id": g.ManagerAccountID, "firm_id": g.FirmID,
		"termination_effective_on": g.TerminationEffectiveOn})
}

// accept records one party's acceptance of the exact current version; when
// both parties have accepted the agreement is SIGNED and the appointment
// waits for the source's assignment (PENDING_AUTHORITY).
func (m *Module) accept(ctx context.Context, tx pgx.Tx, g Agreement, partyName, domain string, actor ids.ID, digest string) (domainkit.Change, error) {
	if g.State != "PENDING_SIGNATURES" {
		return domainkit.Change{}, apperrors.Conflict("INVALID_TRANSITION", "The agreement is "+g.State+".")
	}
	if digest != g.Digest {
		return domainkit.Change{}, apperrors.Conflict("AGREEMENT_VERSION_MISMATCH", "The agreement version has changed; review the current terms (digest "+g.Digest+").")
	}
	a, err := scanAppt(tx.QueryRow(ctx, `SELECT `+apptCols+apptFrom+`WHERE a.id=$1 FOR UPDATE OF a`, g.AppointmentID))
	if err != nil {
		return domainkit.Change{}, err
	}
	if a.State != "PENDING_SIGNATURE" {
		return domainkit.Change{}, apperrors.Conflict("APPOINTMENT_"+a.State, "The appointment is "+a.State+".")
	}
	if _, err = tx.Exec(ctx, `INSERT INTO agreement_acceptances(id,agreement_version_id,party,actor_domain,actor_id,digest) VALUES($1,$2,$3,$4,$5,$6)`, ids.New(), g.CurrentVersionID, partyName, domain, actor, digest); err != nil {
		if database.IsUniqueViolation(err, "") {
			return domainkit.Change{}, apperrors.Conflict("ALREADY_ACCEPTED", "This party has already accepted this version.")
		}
		return domainkit.Change{}, err
	}
	var n int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM agreement_acceptances WHERE agreement_version_id=$1`, g.CurrentVersionID).Scan(&n); err != nil {
		return domainkit.Change{}, err
	}
	evs := []events.Envelope{}
	if n == 2 {
		if _, err = tx.Exec(ctx, `UPDATE management_agreements SET state='SIGNED',version=version+1,updated_at=now() WHERE id=$1`, g.ID); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.move(ctx, tx, &a, "PENDING_AUTHORITY", "", domain, actor); err != nil {
			return domainkit.Change{}, err
		}
		ae, err := m.apptEvent(ctx, a)
		if err != nil {
			return domainkit.Change{}, err
		}
		evs = append(evs, ae)
	}
	if g, err = m.loadAgreement(ctx, tx, g.ID, false); err != nil {
		return domainkit.Change{}, err
	}
	ge, err := m.agreementEvent(ctx, g)
	if err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Body: g, Events: append(evs, ge), Audit: &audit.Event{Action: "agreement.accepted", TargetType: "agreement", TargetID: g.ID, Metadata: map[string]any{"party": partyName, "digest": digest}}}, nil
}

func (m *Module) managerAgreement(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id ids.ID, lock, respond bool) (Agreement, error) {
	g, err := m.loadAgreement(ctx, q, id, lock)
	if err != nil {
		return g, err
	}
	if err = m.managerRights(ctx, q, g.ManagerOwnerType, g.ManagerOwnerID, respond); err != nil {
		if errors.Is(err, errHidden) {
			return g, apperrors.NotFound("AGREEMENT_NOT_FOUND", "Agreement not found.")
		}
		return g, err
	}
	return g, nil
}

func (m *Module) acceptAgreementManager(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in digestInput
	m.rt.Command(w, r, "agreements.accept.manager", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		g, err := m.managerAgreement(ctx, tx, id, true, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		return m.accept(ctx, tx, g, "MANAGER", string(platform.DomainPropertyManager), domainkit.ActorID(ctx), in.Digest)
	})
}

func (m *Module) sourceAgreement(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, id ids.ID, lock bool) (Agreement, party, error) {
	pty, err := sourceParty(ctx)
	if err != nil {
		return Agreement{}, pty, err
	}
	g, err := m.loadAgreement(ctx, q, id, lock)
	if err == nil && (g.Source != pty.Source || g.SourcePartyID != pty.ID) {
		err = apperrors.NotFound("AGREEMENT_NOT_FOUND", "Agreement not found.")
	}
	return g, pty, err
}

func (m *Module) acceptAgreementSource(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in digestInput
	m.rt.Command(w, r, "agreements.accept.owner", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		g, pty, err := m.sourceAgreement(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		return m.accept(ctx, tx, g, "OWNER", pty.Domain, pty.Actor, in.Digest)
	})
}

func (m *Module) getAgreementSource(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	var g Agreement
	if err == nil {
		g, _, err = m.sourceAgreement(r.Context(), m.rt.Pool, id, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, g)
}

func (m *Module) getAgreementManager(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	var g Agreement
	if err == nil {
		g, err = m.managerAgreement(r.Context(), m.rt.Pool, id, false, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, g)
}

func (m *Module) listAgreementsManager(w http.ResponseWriter, r *http.Request) {
	f, err := contractPage(r, "ACTIVE")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	// Read versions, signatures and bindings in one snapshot. Select only
	// fields already exposed by loadAgreement, including in the nested rows.
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT `+agreementCols+`,g.created_at,
 (SELECT coalesce(jsonb_agg(to_jsonb(a) ORDER BY a.accepted_at,a.party),'[]') FROM
 (SELECT party,actor_domain,actor_id,digest,method,accepted_at FROM agreement_acceptances WHERE agreement_version_id=v.id) a),
 (SELECT coalesce(jsonb_agg(to_jsonb(b) ORDER BY b.bound_at,b.source_assignment_id),'[]') FROM
 (SELECT source,source_assignment_id,property_id,permission_version,status,bound_at FROM source_assignment_bindings WHERE agreement_id=g.id) b)
 FROM management_agreements g JOIN agreement_versions v ON v.id=g.current_version_id
 WHERE ((g.manager_owner_type='ACCOUNT' AND g.manager_owner_id=$1)
 OR (g.manager_owner_type='FIRM' AND g.manager_owner_id IN (SELECT firm_id FROM staff_memberships WHERE account_id=$1 AND state='ACTIVE' AND effective_from<=$2 AND (effective_to IS NULL OR effective_to>$2))))
 AND ($3::uuid IS NULL OR g.manager_owner_id=$3) AND (NOT $4::boolean OR g.state='ACTIVE')
 AND ($5::timestamptz IS NULL OR (g.created_at,g.id)<($5,$6::uuid))
 ORDER BY g.created_at DESC,g.id DESC LIMIT $7`, domainkit.ActorID(r.Context()), m.rt.Now(), f.owner, f.only, f.before, f.last, f.limit+1)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	var next *string
	var at time.Time
	out := []Agreement{}
	for rows.Next() {
		if len(out) == f.limit {
			next = api.BeforeCursor(at, out[len(out)-1].ID)
			break
		}
		var g Agreement
		if err = rows.Scan(append(g.targets(), &at, &g.Acceptances, &g.Bindings)...); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if g.ManagerOwnerType == "FIRM" {
			g.FirmID = &g.ManagerOwnerID
			for _, a := range g.Acceptances {
				if a.Party == "MANAGER" {
					acct := a.ActorID
					g.ManagerAccountID = &acct
				}
			}
		} else {
			g.ManagerAccountID = &g.ManagerOwnerID
		}
		g.normalizeReceipts()
		out = append(out, g)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out, "next_cursor": next})
}

func (m *Module) listVersionsManager(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	if err == nil {
		_, err = m.managerAgreement(r.Context(), m.rt.Pool, id, false, false)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	type version struct {
		Status    string          `json:"status"`
		ID        ids.ID          `json:"id"`
		Number    int             `json:"number"`
		QuoteID   ids.ID          `json:"quote_id"`
		Digest    string          `json:"digest"`
		Terms     json.RawMessage `json:"terms"`
		CreatedAt time.Time       `json:"created_at"`
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT v.id,v.number,v.quote_id,v.digest,v.terms,v.created_at,
 CASE WHEN v.id=g.current_version_id THEN 'CURRENT'
 WHEN x.state IS NULL OR x.state='EFFECTIVE' THEN 'SUPERSEDED'
 WHEN x.state IN ('DRAFT','QUOTED','ACCEPTED_BY_PARTIES','PENDING_SOURCE') AND x.expires_at<=now() THEN 'EXPIRED'
 ELSE x.state END
 FROM agreement_versions v JOIN management_agreements g ON g.id=v.agreement_id
 LEFT JOIN agreement_amendments x ON x.proposed_version_id=v.id AND x.agreement_id=v.agreement_id
 WHERE v.agreement_id=$1 ORDER BY v.number`, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	out := []version{}
	for rows.Next() {
		var v version
		if err = rows.Scan(&v.ID, &v.Number, &v.QuoteID, &v.Digest, &v.Terms, &v.CreatedAt, &v.Status); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

// ---- source binding and activation ----

type bindingInput struct {
	SourceAssignmentID ids.ID `json:"source_assignment_id" schema:"required"`
	PropertyID         ids.ID `json:"property_id" schema:"required"`
	PermissionVersion  int    `json:"permission_version" schema:"required,min=1"`
	Status             string `json:"status" schema:"required,enum=ACTIVE|ACCEPTED|PROPOSED"`
}

func (m *Module) bindAssignment(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "agreement_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in bindingInput
	m.rt.Command(w, r, "agreements.bind", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := LockAssignment(ctx, tx, in.SourceAssignmentID); err != nil {
			return domainkit.Change{}, err
		}
		g, pty, err := m.sourceAgreement(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if g.State != "SIGNED" && g.State != "ACTIVE" {
			return domainkit.Change{}, apperrors.Conflict("AGREEMENT_NOT_SIGNED", "The source assignment can be bound only after both parties accepted the agreement.")
		}
		a, err := scanAppt(tx.QueryRow(ctx, `SELECT `+apptCols+apptFrom+`WHERE a.id=$1 FOR UPDATE OF a`, g.AppointmentID))
		if err == nil {
			a, err = m.withQuote(ctx, tx, a)
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		// The scope is the current version's, plus the properties an accepted
		// amendment adds while it waits for the source (PENDING_SOURCE).
		cur, err := m.versionQuote(ctx, tx, g.CurrentVersionID)
		if err != nil {
			return domainkit.Change{}, err
		}
		inScope := false
		for _, it := range cur.Scope {
			inScope = inScope || it.PropertyID == in.PropertyID
		}
		if !inScope {
			if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agreement_amendments WHERE agreement_id=$1 AND state='PENDING_SOURCE' AND expires_at>now() AND $2=ANY(added_property_ids))`,
				g.ID, in.PropertyID).Scan(&inScope); err != nil {
				return domainkit.Change{}, err
			}
		}
		if !inScope {
			return domainkit.Change{}, apperrors.Unprocessable("PROPERTY_NOT_IN_SCOPE", "The property is not in the agreement's scope.")
		}
		if _, err = tx.Exec(ctx, `INSERT INTO source_assignment_bindings(id,agreement_id,source,source_assignment_id,property_id,permission_version,status) VALUES($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (source,source_assignment_id) DO UPDATE SET permission_version=EXCLUDED.permission_version,status=EXCLUDED.status,last_readback_at=now()
			WHERE source_assignment_bindings.agreement_id=EXCLUDED.agreement_id`, ids.New(), g.ID, pty.Source, in.SourceAssignmentID, in.PropertyID, in.PermissionVersion, in.Status); err != nil {
			return domainkit.Change{}, err
		}
		// Link the mandate projection when it already exists (the consumer
		// links it otherwise when the source event arrives).
		table := map[string]string{"OWNER": "owner_mandates", "BUSINESS": "mandates"}[pty.Source]
		col := map[string]string{"OWNER": "owner_assignment_id", "BUSINESS": "business_assignment_id"}[pty.Source]
		if _, err = tx.Exec(ctx, `UPDATE `+table+` SET agreement_id=$2, firm_id=$3, version=version+1, updated_at=now() WHERE `+col+`=$1`, in.SourceAssignmentID, g.ID, g.FirmID); err != nil {
			return domainkit.Change{}, err
		}
		var bound int
		// A source assignment that is still PROPOSED (e.g. awaiting a Business
		// approval) is bound but does not activate the appointment yet.
		if err = tx.QueryRow(ctx, `SELECT count(DISTINCT property_id) FROM source_assignment_bindings WHERE agreement_id=$1 AND status IN ('ACTIVE','ACCEPTED')`, g.ID).Scan(&bound); err != nil {
			return domainkit.Change{}, err
		}
		evs := []events.Envelope{}
		if bound >= cur.PropertyCount && a.State == "PENDING_AUTHORITY" {
			if a.reservation != nil {
				if err = firms.Confirm(ctx, tx, *a.reservation); err != nil {
					return domainkit.Change{}, err
				}
			}
			if _, err = tx.Exec(ctx, `UPDATE management_agreements SET state='ACTIVE',version=version+1,updated_at=now() WHERE id=$1`, g.ID); err != nil {
				return domainkit.Change{}, err
			}
			if err = m.move(ctx, tx, &a, "ACTIVE", "", pty.Domain, pty.Actor); err != nil {
				return domainkit.Change{}, err
			}
			ae, err := m.apptEvent(ctx, a)
			if err != nil {
				return domainkit.Change{}, err
			}
			evs = append(evs, ae)
		}
		if g, err = m.loadAgreement(ctx, tx, g.ID, false); err != nil {
			return domainkit.Change{}, err
		}
		ge, err := m.agreementEvent(ctx, g)
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: g, Events: append(evs, ge),
			Audit: &audit.Event{Action: "agreement.source_bound", TargetType: "agreement", TargetID: g.ID, Metadata: map[string]any{"source_assignment_id": in.SourceAssignmentID, "property_id": in.PropertyID}}}, nil
	})
}

// LockAssignment makes the binding and the projection of one source assignment
// take turns. Without it both could commit without seeing the other's row and
// the mandate would never learn its agreement. Take it before any row lock.
func LockAssignment(ctx context.Context, tx pgx.Tx, assignment ids.ID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('source-assignment:'||$1,0))`, assignment.String())
	return err
}

// LinkProjection links a mandate that has no agreement yet to its binding
// (called by the delegation consumers inside their transaction).
func LinkProjection(ctx context.Context, tx pgx.Tx, source string, assignment ids.ID) error {
	table := map[string]string{"OWNER": "owner_mandates", "BUSINESS": "mandates"}[source]
	col := map[string]string{"OWNER": "owner_assignment_id", "BUSINESS": "business_assignment_id"}[source]
	_, err := tx.Exec(ctx, `UPDATE `+table+` t SET agreement_id=b.agreement_id, firm_id=CASE WHEN g.manager_owner_type='FIRM' THEN g.manager_owner_id END, version=t.version+1, updated_at=now()
		FROM source_assignment_bindings b JOIN management_agreements g ON g.id=b.agreement_id
		WHERE b.source=$1 AND b.source_assignment_id=$2 AND t.`+col+`=$2 AND t.agreement_id IS NULL`, source, assignment)
	return err
}

// Sweep expires lapsed quotes, appointments and amendments, releasing held
// capacity, and ends agreements whose manager notice has run.
func (m *Module) Sweep(ctx context.Context) error {
	if err := m.sweepAmendmentsAndNotices(ctx); err != nil {
		return err
	}
	if err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE fee_quotes SET state='EXPIRED' WHERE id IN (SELECT id FROM fee_quotes WHERE state='LOCKED' AND expires_at<=now() LIMIT 200) RETURNING id,source,source_party_id`)
		if err != nil {
			return err
		}
		var evs []events.Envelope
		for rows.Next() {
			var id, partyID ids.ID
			var source string
			if err = rows.Scan(&id, &source, &partyID); err != nil {
				rows.Close()
				return err
			}
			ev, err := m.rt.Event(ctx, "property_manager.quote.expired.v1", "fee_quote", id, map[string]any{"quote_id": id, "source": source, "source_party_id": partyID})
			if err != nil {
				rows.Close()
				return err
			}
			evs = append(evs, ev)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		return m.rt.Commit(ctx, tx, domainkit.Change{Events: evs})
	}); err != nil {
		return err
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT id FROM appointment_requests WHERE state IN ('REQUESTED','PENDING_SIGNATURE') AND expires_at<=now() LIMIT 100`)
	if err != nil {
		return err
	}
	var due []ids.ID
	for rows.Next() {
		var id ids.ID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		due = append(due, id)
	}
	rows.Close()
	for _, id := range due {
		if err := database.WithTx(ctx, m.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			a, err := scanAppt(tx.QueryRow(ctx, `SELECT `+apptCols+apptFrom+`WHERE a.id=$1 FOR UPDATE OF a`, id))
			if err != nil || a.State != "EXPIRED" {
				return err
			}
			a.State = "REQUESTED" // raw state before the move (history shows the real origin below)
			var raw string
			if err = tx.QueryRow(ctx, `SELECT state FROM appointment_requests WHERE id=$1`, id).Scan(&raw); err != nil {
				return err
			}
			a.State = raw
			if err = m.release(ctx, tx, a); err != nil {
				return err
			}
			if err = m.move(ctx, tx, &a, "EXPIRED", "NOT_DECIDED_IN_TIME", "", ids.Nil); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE management_agreements SET state='EXPIRED',version=version+1,updated_at=now() WHERE appointment_id=$1 AND state='PENDING_SIGNATURES'`, id); err != nil {
				return err
			}
			ev, err := m.apptEvent(ctx, a)
			if err != nil {
				return err
			}
			return m.rt.Commit(ctx, tx, domainkit.Change{Events: []events.Envelope{ev}})
		}); err != nil {
			return err
		}
	}
	return nil
}
