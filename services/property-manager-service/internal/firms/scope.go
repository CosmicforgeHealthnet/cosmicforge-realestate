package firms

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Firm-level capabilities.
const (
	CapFirmManage     = "firm.manage"
	CapStaffManage    = "staff.manage"
	CapRolesManage    = "roles.manage"
	CapCapacityManage = "capacity.manage"
	CapCatalogue      = "catalogue.publish"
	CapFinanceView    = "finance.view"
	CapMandateRespond = "mandate.respond"
	CapShiftsManage   = "shifts.manage"
)

// Operational capabilities, exercised on a mandate.
const (
	CapListing     = "listing.manage"
	CapViewing     = "viewing.coordinate"
	CapInspection  = "inspection.perform"
	CapMaintenance = "maintenance.coordinate"
	CapTenancy     = "tenancy.coordinate"
	CapShortlet    = "shortlet.operate"
	CapDispatch    = "dispatch.assign"
	CapReport      = "report.submit"
)

// FirmCapabilities are not tied to a mandate.
var FirmCapabilities = []string{CapFirmManage, CapStaffManage, CapRolesManage, CapCapacityManage, CapCatalogue, CapFinanceView, CapMandateRespond, CapShiftsManage}

// OperationalCapabilities are exercised on a firm-held mandate.
var OperationalCapabilities = []string{CapListing, CapViewing, CapInspection, CapMaintenance, CapTenancy, CapShortlet, CapDispatch, CapReport}

// Known reports whether c is a defined capability.
func Known(c string) bool {
	return slices.Contains(FirmCapabilities, c) || slices.Contains(OperationalCapabilities, c)
}

// Operational reports whether c is exercised on a mandate.
func Operational(c string) bool { return slices.Contains(OperationalCapabilities, c) }

type systemRole struct {
	key, name   string
	caps        []string
	allMandates bool
}

func concat(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// SystemRoles are seeded in every firm (spec §9).
var SystemRoles = []systemRole{
	{"FIRM_ADMIN", "Firm administrator", concat(FirmCapabilities, OperationalCapabilities), true},
	{"OPERATIONS_LEAD", "Operations lead", concat([]string{CapMandateRespond, CapShiftsManage, CapCapacityManage}, OperationalCapabilities), true},
	{"BACKUP_MANAGER", "Backup manager", concat([]string{CapMandateRespond}, OperationalCapabilities), true},
	{"FIELD_INSPECTOR", "Field inspector", []string{CapInspection, CapMaintenance, CapReport}, false},
	{"VIEWING_COORDINATOR", "Viewing coordinator", []string{CapViewing, CapListing}, false},
	{"SHORTLET_STAFF", "Short-let staff", []string{CapShortlet, CapInspection, CapReport}, false},
	{"FINANCE_VIEWER", "Finance viewer", []string{CapFinanceView}, false},
	{"DISPATCHER", "Dispatcher", []string{CapDispatch, CapShiftsManage}, false},
}

// Member is a live membership with its role.
type Member struct {
	MembershipID ids.ID
	FirmID       ids.ID
	AccountID    ids.ID
	FirmState    string
	RoleKey      string
	Capabilities []string
	AllMandates  bool
	Version      int64
}

// ErrNotMember is returned when the account has no live membership.
var ErrNotMember = errors.New("firms: not a member")

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// LiveMember loads the ACTIVE, in-term membership of account in firm.
func LiveMember(ctx context.Context, q querier, firmID, accountID ids.ID, now time.Time) (Member, error) {
	m := Member{FirmID: firmID, AccountID: accountID}
	var from time.Time
	var to *time.Time
	err := q.QueryRow(ctx, `SELECT s.id,f.state,r.key,r.capabilities,r.all_mandates,s.version,s.effective_from,s.effective_to
		FROM staff_memberships s JOIN firm_roles r ON r.id=s.role_id JOIN manager_firms f ON f.id=s.firm_id
		WHERE s.firm_id=$1 AND s.account_id=$2 AND s.state='ACTIVE'`, firmID, accountID).
		Scan(&m.MembershipID, &m.FirmState, &m.RoleKey, &m.Capabilities, &m.AllMandates, &m.Version, &from, &to)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (now.Before(from) || to != nil && !now.Before(*to)) {
		return Member{}, ErrNotMember
	}
	return m, err
}

// Has reports whether the role grants c.
func (m Member) Has(c string) bool { return slices.Contains(m.Capabilities, c) }

// Decision is an effective-scope decision. It is advisory for sources: the
// owning service re-checks its mandate at commit.
type Decision struct {
	Allowed           bool      `json:"allowed"`
	Reason            string    `json:"reason"`
	FirmID            ids.ID    `json:"firm_id"`
	AccountID         ids.ID    `json:"account_id"`
	MembershipID      *ids.ID   `json:"membership_id,omitempty"`
	MembershipVersion int64     `json:"membership_version,omitempty"`
	RoleKey           string    `json:"role_key,omitempty"`
	Capability        string    `json:"capability"`
	DecidedAt         time.Time `json:"decided_at"`
}

// MandateRef names a firm-held mandate projection (BUSINESS = mandates,
// OWNER = owner_mandates).
type MandateRef struct {
	Source string
	ID     ids.ID
}

// Authorize computes effective scope = firm ACTIVE ∩ live membership ∩
// role capability ∩ (firm-wide role or an active per-mandate grant) ∩ the
// mandate being held by this firm. Source policy is checked by the source.
func Authorize(ctx context.Context, q querier, firmID, accountID ids.ID, capability string, mandate *MandateRef, now time.Time) (Decision, error) {
	d := Decision{FirmID: firmID, AccountID: accountID, Capability: capability, DecidedAt: now}
	deny := func(reason string) (Decision, error) { d.Reason = reason; return d, nil }
	if !Known(capability) {
		return deny("UNKNOWN_CAPABILITY")
	}
	m, err := LiveMember(ctx, q, firmID, accountID, now)
	if errors.Is(err, ErrNotMember) {
		return deny("NOT_A_MEMBER")
	}
	if err != nil {
		return d, err
	}
	d.MembershipID, d.MembershipVersion, d.RoleKey = &m.MembershipID, m.Version, m.RoleKey
	if m.FirmState != "ACTIVE" {
		return deny("FIRM_NOT_ACTIVE")
	}
	if !m.Has(capability) {
		return deny("ROLE_LACKS_CAPABILITY")
	}
	if !Operational(capability) {
		d.Allowed, d.Reason = true, "ROLE"
		return d, nil
	}
	if mandate == nil {
		return deny("MANDATE_REQUIRED")
	}
	table := map[string]string{"BUSINESS": "mandates", "OWNER": "owner_mandates"}[mandate.Source]
	if table == "" {
		return deny("UNKNOWN_MANDATE_SOURCE")
	}
	var held bool
	if err = q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` WHERE id=$1 AND firm_id=$2)`, mandate.ID, firmID).Scan(&held); err != nil {
		return d, err
	}
	if !held {
		return deny("MANDATE_NOT_HELD_BY_FIRM")
	}
	if m.AllMandates {
		d.Allowed, d.Reason = true, "ROLE_ALL_MANDATES"
		return d, nil
	}
	var granted bool
	if err = q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_scope_grants WHERE membership_id=$1 AND mandate_source=$2 AND mandate_id=$3 AND state='ACTIVE'
		AND $4=ANY(capabilities) AND effective_from<=$5 AND (effective_to IS NULL OR effective_to>$5))`, m.MembershipID, mandate.Source, mandate.ID, capability, now).Scan(&granted); err != nil {
		return d, err
	}
	if !granted {
		return deny("NO_SCOPE_GRANT")
	}
	d.Allowed, d.Reason = true, "SCOPE_GRANT"
	return d, nil
}
