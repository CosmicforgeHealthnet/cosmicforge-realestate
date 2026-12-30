package firms

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Grant is a per-mandate scope grant.
type Grant struct {
	ID            ids.ID     `json:"id"`
	MembershipID  ids.ID     `json:"membership_id"`
	MandateSource string     `json:"mandate_source"`
	MandateID     ids.ID     `json:"mandate_id"`
	Capabilities  []string   `json:"capabilities"`
	EffectiveFrom time.Time  `json:"effective_from"`
	EffectiveTo   *time.Time `json:"effective_to"`
	State         string     `json:"state"`
	// AssignmentType: PRIMARY, BACKUP, TEMPORARY, INSPECTION_ONLY,
	// VIEWING_ONLY or EMERGENCY.
	AssignmentType string  `json:"assignment_type"`
	Reason         *string `json:"reason"`
	// Warnings report overlapping grants (BACKUP/TEMPORARY may overlap a
	// PRIMARY; only PRIMARY is exclusive).
	Warnings []string `json:"warnings,omitempty"`
}

const grantCols = `id,membership_id,mandate_source,mandate_id,capabilities,effective_from,effective_to,state,assignment_type,reason`

func scanGrant(row pgx.Row) (Grant, error) {
	var g Grant
	err := row.Scan(&g.ID, &g.MembershipID, &g.MandateSource, &g.MandateID, &g.Capabilities, &g.EffectiveFrom, &g.EffectiveTo, &g.State, &g.AssignmentType, &g.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return g, apperrors.NotFound("GRANT_NOT_FOUND", "Scope grant not found.")
	}
	return g, err
}

func (m *Module) listGrants(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err == nil {
		_, err = m.member(r.Context(), m.rt.Pool, firm, CapStaffManage)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list(r.Context(), m, w, r, `SELECT `+grantCols+` FROM staff_scope_grants WHERE firm_id=$1 AND state='ACTIVE' ORDER BY created_at DESC LIMIT 500`, func(rows pgx.Rows) (Grant, error) { return scanGrant(rows) }, firm)
}

type grantInput struct {
	MembershipID  ids.ID     `json:"membership_id" schema:"required"`
	MandateSource string     `json:"mandate_source" schema:"required,enum=BUSINESS|OWNER"`
	MandateID     ids.ID     `json:"mandate_id" schema:"required"`
	Capabilities  []string   `json:"capabilities" schema:"required"`
	EffectiveTo   *time.Time `json:"effective_to,omitempty"`
	// AssignmentType defaults to PRIMARY.
	AssignmentType string `json:"assignment_type,omitempty" schema:"enum=PRIMARY|BACKUP|TEMPORARY|INSPECTION_ONLY|VIEWING_ONLY|EMERGENCY"`
	Reason         string `json:"reason,omitempty" schema:"max=500"`
}

// assignmentCapabilities limits the capabilities of restricted types.
var assignmentCapabilities = map[string][]string{
	"INSPECTION_ONLY": {CapInspection, CapReport},
	"VIEWING_ONLY":    {CapViewing, CapReport},
}

// checkAssignmentType applies the type rules to a grant request.
func checkAssignmentType(in *grantInput, now time.Time) error {
	if in.AssignmentType == "" {
		in.AssignmentType = "PRIMARY"
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if allowed, ok := assignmentCapabilities[in.AssignmentType]; ok {
		for _, c := range in.Capabilities {
			if !slices.Contains(allowed, c) {
				return apperrors.InvalidRequest(in.AssignmentType + " grants are limited to " + strings.Join(allowed, ", ") + ".")
			}
		}
	}
	switch in.AssignmentType {
	case "PRIMARY", "BACKUP", "INSPECTION_ONLY", "VIEWING_ONLY":
	case "TEMPORARY":
		if in.EffectiveTo == nil || in.EffectiveTo.Sub(now) > 90*24*time.Hour {
			return apperrors.InvalidRequest("A TEMPORARY grant needs an effective_to within 90 days.")
		}
	case "EMERGENCY":
		// No blanket emergency escalation: short, explained and audited.
		if in.EffectiveTo == nil || in.EffectiveTo.Sub(now) > 72*time.Hour || len(in.Reason) < 3 {
			return apperrors.InvalidRequest("An EMERGENCY grant needs a reason and an effective_to within 72 hours.")
		}
	default:
		return apperrors.InvalidRequest("Unknown assignment_type.")
	}
	if in.Reason != "" && len(in.Reason) < 3 {
		return apperrors.InvalidRequest("A reason has at least 3 characters.")
	}
	return nil
}

// overlaps finds active grants of other members on the same mandate that
// share a capability: a PRIMARY conflict refuses the grant, any other
// overlap is reported as a warning.
func overlaps(ctx context.Context, tx pgx.Tx, in grantInput, now time.Time) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT membership_id,assignment_type,capabilities FROM staff_scope_grants WHERE mandate_source=$1 AND mandate_id=$2 AND membership_id<>$3 AND state='ACTIVE'
		AND capabilities && $4 AND (effective_to IS NULL OR effective_to>$5) AND ($6::timestamptz IS NULL OR effective_from<$6) FOR UPDATE`, in.MandateSource, in.MandateID, in.MembershipID, in.Capabilities, now, in.EffectiveTo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var warnings []string
	for rows.Next() {
		var member ids.ID
		var kind string
		var caps []string
		if err = rows.Scan(&member, &kind, &caps); err != nil {
			return nil, err
		}
		shared := []string{}
		for _, c := range caps {
			if slices.Contains(in.Capabilities, c) {
				shared = append(shared, c)
			}
		}
		if kind == "PRIMARY" && in.AssignmentType == "PRIMARY" {
			return nil, apperrors.Conflict("EXCLUSIVE_ASSIGNMENT_CONFLICT", "Another member is PRIMARY for "+strings.Join(shared, ", ")+" on this mandate; add this member as BACKUP or TEMPORARY.")
		}
		warnings = append(warnings, "OVERLAP:"+kind+":"+member.String()+":"+strings.Join(shared, ","))
	}
	return warnings, rows.Err()
}

func (m *Module) createGrant(w http.ResponseWriter, r *http.Request) {
	firm, err := param(r, "firm_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in grantInput
	m.rt.Command(w, r, "firm.grant.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor, err := m.member(ctx, tx, firm, CapStaffManage)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = m.stepUp(ctx); err != nil {
			return domainkit.Change{}, err
		}
		table := map[string]string{"BUSINESS": "mandates", "OWNER": "owner_mandates"}[in.MandateSource]
		if table == "" || len(in.Capabilities) == 0 || in.EffectiveTo != nil && !in.EffectiveTo.After(m.rt.Now()) {
			return domainkit.Change{}, apperrors.InvalidRequest("mandate_source (BUSINESS or OWNER), mandate_id, capabilities and a future effective_to are required.")
		}
		if err = checkAssignmentType(&in, m.rt.Now()); err != nil {
			return domainkit.Change{}, err
		}
		var account, role ids.ID
		var roleCaps []string
		err = tx.QueryRow(ctx, `SELECT s.account_id,r.id,r.capabilities FROM staff_memberships s JOIN firm_roles r ON r.id=s.role_id WHERE s.id=$1 AND s.firm_id=$2 AND s.state='ACTIVE' AND s.effective_from<=$3 AND (s.effective_to IS NULL OR s.effective_to>$3) FOR UPDATE OF s`, in.MembershipID, firm, m.rt.Now()).Scan(&account, &role, &roleCaps)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("MEMBER_NOT_FOUND", "Member not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		slices.Sort(in.Capabilities)
		in.Capabilities = slices.Compact(in.Capabilities)
		for _, c := range in.Capabilities {
			switch {
			case !Operational(c):
				return domainkit.Change{}, apperrors.InvalidRequest(c + " is not an operational capability.")
			case !actor.Has(c):
				return domainkit.Change{}, apperrors.PermissionDenied("You cannot grant " + c + ", which your own role does not include.")
			case !slices.Contains(roleCaps, c):
				return domainkit.Change{}, apperrors.PermissionDenied("The member's role does not include " + c + "; a grant can only narrow a role.")
			}
		}
		var held bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=$1 AND firm_id=$2)`, in.MandateID, firm).Scan(&held); err != nil {
			return domainkit.Change{}, err
		}
		if !held {
			return domainkit.Change{}, apperrors.NotFound("MANDATE_NOT_FOUND", "The mandate is not held by this firm.")
		}
		warnings, err := overlaps(ctx, tx, in, m.rt.Now())
		if err != nil {
			return domainkit.Change{}, err
		}
		g := Grant{ID: ids.New(), MembershipID: in.MembershipID, MandateSource: in.MandateSource, MandateID: in.MandateID, Capabilities: in.Capabilities, EffectiveTo: in.EffectiveTo, State: "ACTIVE",
			AssignmentType: in.AssignmentType, Warnings: warnings}
		var reason *string
		if in.Reason != "" {
			reason = &in.Reason
		}
		g.Reason = reason
		if err = tx.QueryRow(ctx, `INSERT INTO staff_scope_grants(id,firm_id,membership_id,mandate_source,mandate_id,capabilities,effective_to,granted_by,assignment_type,reason) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING effective_from`,
			g.ID, firm, g.MembershipID, g.MandateSource, g.MandateID, g.Capabilities, g.EffectiveTo, actor.AccountID, g.AssignmentType, reason).Scan(&g.EffectiveFrom); err != nil {
			return domainkit.Change{}, err
		}
		if err = m.history(ctx, tx, firm, &g.MembershipID, "GRANT_CREATED", map[string]any{"grant_id": g.ID, "mandate_source": g.MandateSource, "mandate_id": g.MandateID, "capabilities": g.Capabilities,
			"assignment_type": g.AssignmentType, "reason": g.Reason, "warnings": g.Warnings}); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.scopeEvent(ctx, firm, g.MembershipID, account, "GRANT_CREATED", 0, map[string]any{"mandate_source": g.MandateSource, "mandate_id": g.MandateID, "capabilities": g.Capabilities})
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: g, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "firm.grant_created", TargetType: "staff_membership", TargetID: g.MembershipID, Changes: map[string]any{"grant_id": g.ID, "capabilities": g.Capabilities}}}, nil
	})
}

func (m *Module) revokeGrant(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "grant_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m.rt.Command(w, r, "firm.grant.revoke", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var firm, account ids.ID
		err := tx.QueryRow(ctx, `SELECT g.firm_id,s.account_id FROM staff_scope_grants g JOIN staff_memberships s ON s.id=g.membership_id WHERE g.id=$1 FOR UPDATE OF g`, id).Scan(&firm, &account)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("GRANT_NOT_FOUND", "Scope grant not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		actor, err := m.member(ctx, tx, firm, CapStaffManage)
		if apperrors.CodeOf(err) == "FIRM_NOT_FOUND" {
			return domainkit.Change{}, apperrors.NotFound("GRANT_NOT_FOUND", "Scope grant not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		g, err := scanGrant(tx.QueryRow(ctx, `UPDATE staff_scope_grants SET state='REVOKED',revoked_by=$2,revoked_at=now() WHERE id=$1 AND state='ACTIVE' RETURNING `+grantCols, id, actor.AccountID))
		if err != nil {
			return domainkit.Change{}, apperrors.Conflict("GRANT_NOT_ACTIVE", "The grant is not active.")
		}
		if err = m.history(ctx, tx, firm, &g.MembershipID, "GRANT_REVOKED", map[string]any{"grant_id": id}); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.scopeEvent(ctx, firm, g.MembershipID, account, "GRANT_REVOKED", 0, map[string]any{"mandate_source": g.MandateSource, "mandate_id": g.MandateID, "capabilities": g.Capabilities})
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: g, Events: []events.Envelope{ev}, Audit: &audit.Event{Action: "firm.grant_revoked", TargetType: "staff_membership", TargetID: g.MembershipID, Metadata: map[string]any{"grant_id": id}}}, nil
	})
}

// ---- shifts ----

// Shift is a scheduled shift.
type Shift struct {
	ID           ids.ID    `json:"id"`
	FirmID       ids.ID    `json:"firm_id"`
	MembershipID ids.ID    `json:"membership_id"`
	StartsAt     time.Time `json:"starts_at"`
	EndsAt       time.Time `json:"ends_at"`
	Kind         string    `json:"kind"`
	State        string    `json:"state"`
}

func (m *Module) listShifts(w http.ResponseWriter, r *http.Request) {
	firm, err := ids.ParseV7(r.URL.Query().Get("firm_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("firm_id is required."))
		return
	}
	if _, err = m.member(r.Context(), m.rt.Pool, firm); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	from, to := m.rt.Now().Add(-24*time.Hour), m.rt.Now().Add(31*24*time.Hour)
	for name, dst := range map[string]*time.Time{"from": &from, "to": &to} {
		if v := r.URL.Query().Get(name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest(name+" must be an RFC 3339 timestamp."))
				return
			}
			*dst = t
		}
	}
	if !to.After(from) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a shift window with a later end."))
		return
	}
	list(r.Context(), m, w, r, `SELECT id,firm_id,membership_id,starts_at,ends_at,kind,state FROM staff_shifts WHERE firm_id=$1 AND state='SCHEDULED' AND ends_at>$2 AND starts_at<$3 ORDER BY starts_at LIMIT 1000`,
		func(rows pgx.Rows) (Shift, error) {
			var s Shift
			return s, rows.Scan(&s.ID, &s.FirmID, &s.MembershipID, &s.StartsAt, &s.EndsAt, &s.Kind, &s.State)
		}, firm, from, to)
}

type shiftInput struct {
	FirmID       ids.ID    `json:"firm_id" schema:"required"`
	MembershipID ids.ID    `json:"membership_id" schema:"required"`
	StartsAt     time.Time `json:"starts_at" schema:"required"`
	EndsAt       time.Time `json:"ends_at" schema:"required"`
	Kind         string    `json:"kind" schema:"required,enum=REGULAR|ON_CALL|EMERGENCY|BACKUP"`
}

func (m *Module) createShift(w http.ResponseWriter, r *http.Request) {
	var in shiftInput
	m.rt.Command(w, r, "firm.shift.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor, err := m.member(ctx, tx, in.FirmID, CapShiftsManage)
		if err != nil {
			return domainkit.Change{}, err
		}
		if !slices.Contains([]string{"REGULAR", "ON_CALL", "EMERGENCY", "BACKUP"}, in.Kind) || !in.EndsAt.After(in.StartsAt) || in.EndsAt.Sub(in.StartsAt) > 24*time.Hour {
			return domainkit.Change{}, apperrors.InvalidRequest("A kind and a shift of at most 24 hours (ends_at after starts_at) are required.")
		}
		var state string
		err = tx.QueryRow(ctx, `SELECT state FROM staff_memberships WHERE id=$1 AND firm_id=$2 AND effective_from<=$3 AND (effective_to IS NULL OR effective_to>=$4) FOR UPDATE`, in.MembershipID, in.FirmID, in.StartsAt, in.EndsAt).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && state != "ACTIVE" {
			return domainkit.Change{}, apperrors.NotFound("MEMBER_NOT_FOUND", "Active member not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		var overlap bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_shifts WHERE membership_id=$1 AND state='SCHEDULED' AND starts_at<$3 AND ends_at>$2)`, in.MembershipID, in.StartsAt, in.EndsAt).Scan(&overlap); err != nil {
			return domainkit.Change{}, err
		}
		if overlap {
			return domainkit.Change{}, apperrors.Conflict("SHIFT_OVERLAP", "The member already has a shift in that period; reassign instead.")
		}
		s := Shift{ID: ids.New(), FirmID: in.FirmID, MembershipID: in.MembershipID, StartsAt: in.StartsAt.UTC(), EndsAt: in.EndsAt.UTC(), Kind: in.Kind, State: "SCHEDULED"}
		if _, err = tx.Exec(ctx, `INSERT INTO staff_shifts(id,firm_id,membership_id,starts_at,ends_at,kind,created_by) VALUES($1,$2,$3,$4,$5,$6,$7)`, s.ID, s.FirmID, s.MembershipID, s.StartsAt, s.EndsAt, s.Kind, actor.AccountID); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: s, Audit: &audit.Event{Action: "firm.shift_scheduled", TargetType: "staff_membership", TargetID: s.MembershipID, Metadata: map[string]any{"shift_id": s.ID}}}, nil
	})
}

// ---- internal effective-scope readback ----

func (m *Module) internalAuthorization(w http.ResponseWriter, r *http.Request) {
	if _, err := domainkit.RequireCaller(r.Context(), platform.BusinessOperationsService, platform.IndividualOwnerService, platform.AdminService); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	account, err := param(r, "account_id")
	q := r.URL.Query()
	var firm ids.ID
	if err == nil {
		if firm, err = ids.ParseV7(q.Get("firm_id")); err != nil {
			err = apperrors.InvalidRequest("firm_id is required.")
		}
	}
	var mandate *MandateRef
	if err == nil && q.Get("mandate_id") != "" {
		id, perr := ids.ParseV7(q.Get("mandate_id"))
		if perr != nil {
			err = apperrors.InvalidRequest("mandate_id must be a UUIDv7.")
		} else {
			mandate = &MandateRef{Source: q.Get("mandate_source"), ID: id}
		}
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	d, err := Authorize(r.Context(), m.rt.Pool, firm, account, q.Get("capability"), mandate, m.rt.Now())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, d)
}
