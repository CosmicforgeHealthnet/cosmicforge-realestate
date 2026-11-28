package firms

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Services and categories of capacity.
var (
	ServiceCodes       = []string{"LONG_LET_MANAGEMENT", "SHORT_LET_MANAGEMENT", "COMMERCIAL_MANAGEMENT", "LAND_MANAGEMENT", "HOSPITALITY_OPERATIONS", "INSPECTION"}
	PropertyCategories = []string{"RESIDENTIAL", "COMMERCIAL", "LAND", "HOSPITALITY", "MIXED"}
)

// CapacityRule is published capacity with live usage.
type CapacityRule struct {
	ID               ids.ID `json:"id"`
	OwnerType        string `json:"owner_type"`
	OwnerID          ids.ID `json:"owner_id"`
	ServiceCode      string `json:"service_code"`
	PropertyCategory string `json:"property_category"`
	RegionCode       string `json:"region_code"`
	MaxUnits         int    `json:"max_units"`
	UnitsInUse       int    `json:"units_in_use"`
	Active           bool   `json:"active"`
	Version          int64  `json:"version"`
}

// inUse counts live reservations (HELD unexpired or CONFIRMED).
const inUse = `(SELECT coalesce(sum(units),0) FROM capacity_reservations x WHERE x.rule_id=c.id AND (x.state='CONFIRMED' OR x.state='HELD' AND x.expires_at>now()))`
const capCols = `c.id,c.owner_type,c.owner_id,c.service_code,c.property_category,c.region_code,c.max_units,` + inUse + `,c.active,c.version`

func scanCap(row pgx.Row) (CapacityRule, error) {
	var c CapacityRule
	err := row.Scan(&c.ID, &c.OwnerType, &c.OwnerID, &c.ServiceCode, &c.PropertyCategory, &c.RegionCode, &c.MaxUnits, &c.UnitsInUse, &c.Active, &c.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperrors.NotFound("CAPACITY_RULE_NOT_FOUND", "Capacity rule not found.")
	}
	return c, err
}

// owner resolves who the capacity belongs to: the firm (capacity.manage
// required) or the signed-in manager themself.
func (m *Module) owner(ctx context.Context, q querier, firm *ids.ID) (string, ids.ID, error) {
	if firm == nil {
		return "ACCOUNT", domainkit.ActorID(ctx), nil
	}
	if _, err := m.member(ctx, q, *firm, CapCapacityManage); err != nil {
		return "", ids.Nil, err
	}
	return "FIRM", *firm, nil
}

func (m *Module) listCapacity(w http.ResponseWriter, r *http.Request) {
	var firm *ids.ID
	if v := r.URL.Query().Get("firm_id"); v != "" {
		id, err := ids.ParseV7(v)
		if err != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("firm_id must be a UUIDv7."))
			return
		}
		if _, err = m.member(r.Context(), m.rt.Pool, id); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		firm = &id
	}
	ownerType, ownerID := "ACCOUNT", domainkit.ActorID(r.Context())
	if firm != nil {
		ownerType, ownerID = "FIRM", *firm
	}
	list(r.Context(), m, w, r, `SELECT `+capCols+` FROM capacity_rules c WHERE c.owner_type=$1 AND c.owner_id=$2 ORDER BY c.active DESC, c.service_code, c.region_code`,
		func(rows pgx.Rows) (CapacityRule, error) { return scanCap(rows) }, ownerType, ownerID)
}

type capacityInput struct {
	FirmID           *ids.ID `json:"firm_id,omitempty"`
	ServiceCode      string  `json:"service_code" schema:"required,enum=LONG_LET_MANAGEMENT|SHORT_LET_MANAGEMENT|COMMERCIAL_MANAGEMENT|LAND_MANAGEMENT|HOSPITALITY_OPERATIONS|INSPECTION"`
	PropertyCategory string  `json:"property_category" schema:"required,enum=RESIDENTIAL|COMMERCIAL|LAND|HOSPITALITY|MIXED"`
	RegionCode       string  `json:"region_code" schema:"required,pattern=^[A-Z]{2}(-[A-Z0-9]{1,3})?$"`
	MaxUnits         int     `json:"max_units" schema:"required,min=1,max=100000"`
}

func (m *Module) createCapacity(w http.ResponseWriter, r *http.Request) {
	var in capacityInput
	m.rt.Command(w, r, "capacity.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		ownerType, ownerID, err := m.owner(ctx, tx, in.FirmID)
		if err != nil {
			return domainkit.Change{}, err
		}
		if !slices.Contains(ServiceCodes, in.ServiceCode) || !slices.Contains(PropertyCategories, in.PropertyCategory) || !regionRE.MatchString(in.RegionCode) || in.MaxUnits < 1 || in.MaxUnits > 100000 {
			return domainkit.Change{}, apperrors.InvalidRequest("service_code, property_category, region_code and max_units (1-100000) are required.")
		}
		if ownerType == "ACCOUNT" {
			// A firm member's capacity is the firm's: never counted twice.
			var accountType string
			if err = tx.QueryRow(ctx, `SELECT account_type FROM account_profiles WHERE account_id=$1`, ownerID).Scan(&accountType); err != nil {
				return domainkit.Change{}, err
			}
			if accountType != "INDEPENDENT_MANAGER" {
				return domainkit.Change{}, apperrors.PermissionDenied("Only independent managers publish their own capacity; firm capacity is published for the firm.")
			}
		}
		id := ids.New()
		if _, err = tx.Exec(ctx, `INSERT INTO capacity_rules(id,owner_type,owner_id,service_code,property_category,region_code,max_units,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			id, ownerType, ownerID, in.ServiceCode, in.PropertyCategory, in.RegionCode, in.MaxUnits, domainkit.ActorID(ctx)); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("CAPACITY_RULE_EXISTS", "An active rule exists for this service, category and region; change it instead.")
			}
			return domainkit.Change{}, err
		}
		c, err := scanCap(tx.QueryRow(ctx, `SELECT `+capCols+` FROM capacity_rules c WHERE c.id=$1`, id))
		if err != nil {
			return domainkit.Change{}, err
		}
		return m.capacityChange(ctx, c, http.StatusCreated, "capacity.published")
	})
}

type capacityPatch struct {
	MaxUnits *int  `json:"max_units,omitempty" schema:"min=1,max=100000"`
	Active   *bool `json:"active,omitempty"`
	Version  int64 `json:"version" schema:"required"`
}

func (m *Module) patchCapacity(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "rule_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in capacityPatch
	m.rt.Command(w, r, "capacity.update", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		c, err := scanCap(tx.QueryRow(ctx, `SELECT `+capCols+` FROM capacity_rules c WHERE c.id=$1 FOR UPDATE OF c`, id))
		if err != nil {
			return domainkit.Change{}, err
		}
		var firm *ids.ID
		if c.OwnerType == "FIRM" {
			firm = &c.OwnerID
		}
		ownerType, ownerID, err := m.owner(ctx, tx, firm)
		if err != nil || ownerType != c.OwnerType || ownerID != c.OwnerID {
			return domainkit.Change{}, apperrors.NotFound("CAPACITY_RULE_NOT_FOUND", "Capacity rule not found.")
		}
		if c.Version != in.Version {
			return domainkit.Change{}, apperrors.Conflict("VERSION_CONFLICT", "The rule has changed; reload and retry.")
		}
		if in.MaxUnits != nil {
			if *in.MaxUnits < 1 || *in.MaxUnits > 100000 {
				return domainkit.Change{}, apperrors.InvalidRequest("max_units must be 1-100000.")
			}
			if *in.MaxUnits < c.UnitsInUse {
				return domainkit.Change{}, apperrors.Conflict("CAPACITY_IN_USE", "max_units cannot go below the units already reserved or confirmed.")
			}
			c.MaxUnits = *in.MaxUnits
		}
		if in.Active != nil {
			c.Active = *in.Active
		}
		if err = tx.QueryRow(ctx, `UPDATE capacity_rules SET max_units=$2,active=$3,version=version+1,updated_at=now() WHERE id=$1 RETURNING version`, id, c.MaxUnits, c.Active).Scan(&c.Version); err != nil {
			if database.IsUniqueViolation(err, "") {
				return domainkit.Change{}, apperrors.Conflict("CAPACITY_RULE_EXISTS", "Another active rule covers this service, category and region.")
			}
			return domainkit.Change{}, err
		}
		return m.capacityChange(ctx, c, http.StatusOK, "capacity.updated")
	})
}

func (m *Module) capacityChange(ctx context.Context, c CapacityRule, status int, action string) (domainkit.Change, error) {
	ev, err := m.rt.Event(ctx, "property_manager.capacity.changed.v1", "capacity_rule", c.ID, map[string]any{"rule_id": c.ID, "owner_type": c.OwnerType, "owner_id": c.OwnerID,
		"service_code": c.ServiceCode, "property_category": c.PropertyCategory, "region_code": c.RegionCode, "max_units": c.MaxUnits, "units_in_use": c.UnitsInUse, "active": c.Active})
	if err != nil {
		return domainkit.Change{}, err
	}
	return domainkit.Change{Status: status, Body: c, Events: []events.Envelope{ev},
		Audit: &audit.Event{Action: action, TargetType: "capacity_rule", TargetID: c.ID, Changes: map[string]any{"max_units": c.MaxUnits, "active": c.Active}}}, nil
}

// ErrCapacityExhausted is returned when a reservation does not fit.
var ErrCapacityExhausted = apperrors.Conflict("CAPACITY_EXHAUSTED", "The manager has no remaining capacity for this service and region.")

// Reserve holds units on rule for (refType, refID) until expires, inside the
// caller's transaction. The rule row is locked, so concurrent reservations
// of the last units serialise; a repeated reservation for the same
// reference is idempotent.
func Reserve(ctx context.Context, tx pgx.Tx, rule ids.ID, units int, refType string, refID ids.ID, expires time.Time) (ids.ID, error) {
	if units <= 0 {
		return ids.Nil, apperrors.InvalidRequest("units must be positive.")
	}
	var max int
	var active bool
	err := tx.QueryRow(ctx, `SELECT max_units,active FROM capacity_rules WHERE id=$1 FOR UPDATE`, rule).Scan(&max, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return ids.Nil, apperrors.NotFound("CAPACITY_RULE_NOT_FOUND", "Capacity rule not found.")
	}
	if err != nil {
		return ids.Nil, err
	}
	var existing ids.ID
	var existingState string
	err = tx.QueryRow(ctx, `SELECT id,state FROM capacity_reservations WHERE rule_id=$1 AND ref_type=$2 AND ref_id=$3`, rule, refType, refID).Scan(&existing, &existingState)
	if err == nil && (existingState == "HELD" || existingState == "CONFIRMED") {
		return existing, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ids.Nil, err
	}
	if !active {
		return ids.Nil, ErrCapacityExhausted
	}
	var used int
	if err = tx.QueryRow(ctx, `SELECT coalesce(sum(units),0) FROM capacity_reservations WHERE rule_id=$1 AND (state='CONFIRMED' OR state='HELD' AND expires_at>now())`, rule).Scan(&used); err != nil {
		return ids.Nil, err
	}
	if used+units > max {
		return ids.Nil, ErrCapacityExhausted
	}
	if !existing.IsZero() {
		_, err = tx.Exec(ctx, `UPDATE capacity_reservations SET state='HELD',units=$2,expires_at=$3,updated_at=now() WHERE id=$1`, existing, units, expires)
		return existing, err
	}
	id := ids.New()
	_, err = tx.Exec(ctx, `INSERT INTO capacity_reservations(id,rule_id,units,state,ref_type,ref_id,expires_at) VALUES($1,$2,$3,'HELD',$4,$5,$6)`, id, rule, units, refType, refID, expires)
	return id, err
}

// Confirm turns a held reservation into a confirmed one (no expiry).
func Confirm(ctx context.Context, tx pgx.Tx, reservation ids.ID) error {
	tag, err := tx.Exec(ctx, `UPDATE capacity_reservations SET state='CONFIRMED',expires_at=NULL,updated_at=now() WHERE id=$1 AND (state='CONFIRMED' OR state='HELD' AND expires_at>now())`, reservation)
	if err == nil && tag.RowsAffected() == 0 {
		err = apperrors.Conflict("RESERVATION_EXPIRED", "The capacity reservation has expired or was released.")
	}
	return err
}

// Release frees a reservation (decline, expiry, closure).
func Release(ctx context.Context, tx pgx.Tx, reservation ids.ID) error {
	_, err := tx.Exec(ctx, `UPDATE capacity_reservations SET state='RELEASED',updated_at=now() WHERE id=$1 AND state IN ('HELD','CONFIRMED')`, reservation)
	return err
}

// Sweep marks lapsed holds EXPIRED (they already stop counting at expiry)
// and lapsed invitations EXPIRED.
func (m *Module) Sweep(ctx context.Context) error {
	if _, err := m.rt.Pool.Exec(ctx, `UPDATE capacity_reservations SET state='EXPIRED',updated_at=now() WHERE state='HELD' AND expires_at<=now()`); err != nil {
		return err
	}
	_, err := m.rt.Pool.Exec(ctx, `UPDATE staff_invitations SET state='EXPIRED' WHERE state='PENDING' AND expires_at<=now()`)
	return err
}
