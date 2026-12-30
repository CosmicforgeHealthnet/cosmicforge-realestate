package projects

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Unit is a building or a unit that shall stand, stands, or was not built.
type Unit struct {
	ID        ids.ID  `json:"id"`
	Parent    *ids.ID `json:"parent_id"`
	Kind      string  `json:"kind"`
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Floor     *int32  `json:"floor"`
	Bedrooms  *int32  `json:"bedrooms"`
	Bathrooms *int32  `json:"bathrooms"`
	Area      *int32  `json:"area_sqm"`
	State     string  `json:"state"`
	Note      string  `json:"note"`
	Record    *ids.ID `json:"record_id"`
}

func units(ctx context.Context, q database.Querier, project ids.ID) ([]Unit, error) {
	return all[Unit](ctx, q, `SELECT id,parent_id,kind,code,name,floor,bedrooms,bathrooms,area_sqm,state,note,record_id FROM property_operations.customer_project_units WHERE project_id=$1 ORDER BY kind,code,id`, project)
}

// UnitPlan is one planned building or unit; in names the code of its building.
type UnitPlan struct {
	Kind      string `json:"kind"`
	Code      string `json:"code"`
	In        string `json:"in"`
	Name      string `json:"name"`
	Floor     *int32 `json:"floor"`
	Bedrooms  *int32 `json:"bedrooms"`
	Bathrooms *int32 `json:"bathrooms"`
	Area      *int32 `json:"area_sqm"`
}

// UnitsInput replaces the planned buildings and units.
type UnitsInput struct {
	Version int64      `json:"version"`
	Units   []UnitPlan `json:"units"`
}

func fine(v *int32, low, high int32) bool { return v == nil || *v >= low && *v <= high }

// SetUnits plans what shall stand there. It is part of the plan, so other
// buyers agree again.
func SetUnits(ctx context.Context, tx pgx.Tx, id, who ids.ID, in UnitsInput, now time.Time) error {
	p, err := mine(ctx, tx, id, who, "DRAFT", "ACTIVE")
	if err != nil {
		return err
	}
	if in.Version != p.Version {
		return stale()
	}
	if len(in.Units) > 500 {
		return apperrors.InvalidRequest("Plan up to 500 buildings and units.")
	}
	if p.Permission != nil && len(in.Units) > 0 {
		return apperrors.PermissionDenied("Works by a tenant create no buildings or units.")
	}
	if _, err = tx.Exec(ctx, `DELETE FROM property_operations.customer_project_units WHERE project_id=$1`, id); err != nil {
		return err
	}
	buildings := map[string]ids.ID{}
	for _, kind := range []string{"BUILDING", "UNIT"} {
		for _, u := range in.Units {
			if u.Kind != "BUILDING" && u.Kind != "UNIT" || !fine(u.Floor, -10, 300) || !fine(u.Bedrooms, 0, 100) || !fine(u.Bathrooms, 0, 100) || !fine(u.Area, 1, 100000000) || strings.TrimSpace(u.Name) == "" || len(u.Name) > 160 || !codeOK(u.Code) || u.Kind == "BUILDING" && u.In != "" {
				return apperrors.InvalidRequest("Give every BUILDING or UNIT a short code, a name and real sizes.")
			}
			if u.Kind != kind {
				continue
			}
			unit := ids.New()
			var parent *ids.ID
			if u.In != "" {
				b, ok := buildings[strings.ToLower(u.In)]
				if !ok {
					return apperrors.InvalidRequest("Unit " + u.Code + " names a building that is not in the list.")
				}
				parent = &b
			}
			if kind == "BUILDING" {
				buildings[strings.ToLower(u.Code)] = unit
			}
			if _, err = tx.Exec(ctx, `INSERT INTO property_operations.customer_project_units(id,project_id,parent_id,kind,code,name,floor,bedrooms,bathrooms,area_sqm,state,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'PLANNED',$11,$11)`,
				unit, id, parent, kind, u.Code, strings.TrimSpace(u.Name), u.Floor, u.Bedrooms, u.Bathrooms, u.Area, now); err != nil {
				if unique(err) {
					return apperrors.Conflict("UNIT_CODE_TAKEN", "Two entries have the code "+u.Code+".")
				}
				return err
			}
		}
	}
	return record(ctx, tx, step{project: id, subject: "PROJECT", id: id, action: "UNITS_PLANNED", by: sponsor, actor: who, summary: "The buildings and units were planned.", replan: true}, now)
}

func codeOK(v string) bool {
	if v == "" || len(v) > 40 {
		return false
	}
	for i, r := range v {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !letter && (i == 0 || !strings.ContainsRune(" ._/-", r)) {
			return false
		}
	}
	return true
}

// BuiltInput says what came of every planned building and unit.
type BuiltInput struct {
	Version int64       `json:"version"`
	Units   []UnitBuilt `json:"units"`
}

// UnitBuilt compares the plan with the place.
type UnitBuilt struct {
	ID        ids.ID `json:"id"`
	Built     bool   `json:"built"`
	Note      string `json:"note"`
	Name      string `json:"name"`
	Floor     *int32 `json:"floor"`
	Bedrooms  *int32 `json:"bedrooms"`
	Bathrooms *int32 `json:"bathrooms"`
	Area      *int32 `json:"area_sqm"`
}

// Complete closes the project. Every contract must be handed over or ended,
// and every planned unit must be accounted for. After this the list of what
// stands there never changes.
func Complete(ctx context.Context, tx pgx.Tx, id, who ids.ID, in BuiltInput, now time.Time) error {
	p, err := mine(ctx, tx, id, who, "ACTIVE")
	if err != nil {
		return err
	}
	if in.Version != p.Version {
		return stale()
	}
	var accepted, running, stages int
	if err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE handover IS NOT NULL),count(*) FILTER (WHERE handover IS NULL AND state<>'REVOKED'),(SELECT count(*) FROM property_operations.customer_project_milestones WHERE project_id=$1 AND state NOT IN ('ACCEPTED','DROPPED')) FROM property_operations.customer_project_works WHERE project_id=$1`, id).Scan(&accepted, &running, &stages); err != nil {
		return err
	}
	if accepted == 0 || running > 0 || stages > 0 {
		return apperrors.Conflict("PROJECT_WORK_OPEN", "Accept the handover of every contract, or end it, and decide every stage first.")
	}
	plan, err := units(ctx, tx, id)
	if err != nil {
		return err
	}
	if len(in.Units) != len(plan) {
		return apperrors.InvalidRequest("Say for every planned building and unit whether it was built.")
	}
	built := map[ids.ID]bool{}
	for _, u := range plan {
		i := slices.IndexFunc(in.Units, func(b UnitBuilt) bool { return b.ID == u.ID })
		if i < 0 {
			return apperrors.InvalidRequest("Say for every planned building and unit whether it was built.")
		}
		b := in.Units[i]
		if !fine(b.Floor, -10, 300) || !fine(b.Bedrooms, 0, 100) || !fine(b.Bathrooms, 0, 100) || !fine(b.Area, 1, 100000000) || len(b.Name) > 160 || len(b.Note) > 500 || !b.Built && len(strings.TrimSpace(b.Note)) < 3 {
			return apperrors.InvalidRequest("Say why " + u.Code + " was not built, and give real sizes.")
		}
		state := "NOT_BUILT"
		if b.Built {
			if state = "BUILT"; u.Parent != nil && !built[*u.Parent] {
				return apperrors.InvalidRequest("Unit " + u.Code + " cannot stand in a building that was not built.")
			}
			built[u.ID] = true
		}
		if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_units SET state=$2,note=$3,name=coalesce(nullif(btrim($4),''),name),floor=coalesce($5,floor),bedrooms=coalesce($6,bedrooms),bathrooms=coalesce($7,bathrooms),area_sqm=coalesce($8,area_sqm),updated_at=$9 WHERE id=$1`,
			u.ID, state, b.Note, b.Name, b.Floor, b.Bedrooms, b.Bathrooms, b.Area, now); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_projects SET state='COMPLETED',completed_at=$2 WHERE id=$1`, id, now); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "PROJECT", id: id, action: "COMPLETED", by: sponsor, actor: who, summary: "The customer closed the project with what was built."}, now)
}

// Built is what a property record receives: facts about what stands there.
type Built struct {
	Project ids.ID
	Title   string
	Kind    string
	Units   []Unit
	At      time.Time
}

// Recorder writes the buildings and units into the record of the place and
// returns the record's own number for each of them.
type Recorder func(ctx context.Context, tx pgx.Tx, origin string, property ids.ID, b Built) (map[ids.ID]ids.ID, error)

// Enter puts finished buildings into the buyer's property record, once. It
// runs when the project ends and when the purchase is received, whichever
// comes later; before the place is held there is nothing to enter.
func Enter(ctx context.Context, tx pgx.Tx, acquisition ids.ID, write Recorder, now time.Time) error {
	var origin *string
	var property *ids.ID
	err := tx.QueryRow(ctx, `SELECT held_origin,held_property FROM property_operations.acquisitions a WHERE id=$1 AND state IN ('ATTACHED','TRANSFERRED') AND NOT EXISTS (SELECT FROM property_operations.acquisitions n WHERE n.property_id=a.held_property AND n.unit_id IS NULL AND n.id<>a.id AND n.closed_at>a.closed_at) FOR SHARE OF a`, acquisition).Scan(&origin, &property)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && property == nil {
		return nil
	}
	if err != nil {
		return err
	}
	list, err := all[Project](ctx, tx, `SELECT `+projectFields+` FROM property_operations.customer_projects p WHERE acquisition_id=$1 AND state='COMPLETED' AND EXISTS (SELECT FROM property_operations.customer_project_units u WHERE u.project_id=p.id AND u.state='BUILT' AND u.record_id IS NULL) ORDER BY completed_at,id FOR UPDATE`, acquisition)
	if err != nil {
		return err
	}
	for _, p := range list {
		b := Built{Project: p.ID, Title: p.Title, Kind: p.Kind, At: *p.CompletedAt}
		if b.Units, err = units(ctx, tx, p.ID); err != nil {
			return err
		}
		b.Units = slices.DeleteFunc(b.Units, func(u Unit) bool { return u.State != "BUILT" || u.Record != nil })
		made, err := write(ctx, tx, *origin, *property, b)
		if err != nil {
			return err
		}
		for _, u := range b.Units {
			number, ok := made[u.ID]
			if !ok {
				return errors.New("the property record left out a finished unit")
			}
			if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_units SET record_origin=$2,record_id=$3,updated_at=$4 WHERE id=$1 AND record_id IS NULL`, u.ID, origin, number, now); err != nil {
				return err
			}
		}
		if err = record(ctx, tx, step{project: p.ID, subject: "PROJECT", id: p.ID, action: "UNITS_RECORDED", by: "PROPERTY_OPERATIONS", actor: p.Customer, summary: "The finished buildings and units are in the property record."}, now); err != nil {
			return err
		}
	}
	return nil
}

// TryEnter does the same without endangering what was decided around it. A
// failure is logged and measured; the customer can ask again.
func TryEnter(ctx context.Context, tx pgx.Tx, acquisition ids.ID, write Recorder, now time.Time) error {
	inner, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	if err = Enter(ctx, inner, acquisition, write, now); err != nil {
		_ = inner.Rollback(ctx)
		return err
	}
	return inner.Commit(ctx)
}

// Purchase finds the purchase behind a project.
func Purchase(ctx context.Context, q database.Querier, id ids.ID) (*ids.ID, error) {
	p, err := load(ctx, q, id, "")
	return p.Acquisition, err
}

// CareInput plans something to do after the handover.
type CareInput struct {
	Unit  *ids.ID `json:"unit_id"`
	Kind  string  `json:"kind"`
	Title string  `json:"title"`
	Due   string  `json:"due_on"`
	Every *int    `json:"every_days"`
}

// Care is one task after the handover.
type Care struct {
	ID      ids.ID     `json:"id"`
	Unit    *ids.ID    `json:"unit_id"`
	Kind    string     `json:"kind"`
	Title   string     `json:"title"`
	Due     time.Time  `json:"due_on"`
	Every   *int       `json:"every_days"`
	DoneAt  *time.Time `json:"done_at"`
	Note    string     `json:"note"`
	Version int64      `json:"version"`
}

// AddCare plans cleaning, servicing, an inspection or a check before a
// warranty ends.
func AddCare(ctx context.Context, tx pgx.Tx, id, who ids.ID, in CareInput, now time.Time) error {
	if _, err := mine(ctx, tx, id, who, "ACTIVE", "COMPLETED"); err != nil {
		return err
	}
	due, err := day(in.Due)
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"CLEANING", "SERVICING", "INSPECTION", "WARRANTY_CHECK"}, in.Kind) || len(strings.TrimSpace(in.Title)) < 2 || len(in.Title) > 200 || in.Every != nil && (*in.Every < 1 || *in.Every > 3650) {
		return apperrors.InvalidRequest("Choose CLEANING, SERVICING, INSPECTION or WARRANTY_CHECK and a title.")
	}
	if in.Unit != nil {
		list, err := units(ctx, tx, id)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(list, func(u Unit) bool { return u.ID == *in.Unit }) {
			return errNoProject
		}
	}
	care := ids.New()
	if _, err = tx.Exec(ctx, `INSERT INTO property_operations.customer_project_aftercare(id,project_id,unit_id,kind,title,due_on,every_days,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, care, id, in.Unit, in.Kind, strings.TrimSpace(in.Title), due, in.Every, now); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "AFTERCARE", id: care, action: "AFTERCARE_PLANNED", by: sponsor, actor: who, summary: in.Kind}, now)
}

// DoCare marks a task done. A repeated task gets its next date.
func DoCare(ctx context.Context, tx pgx.Tx, id, care, who ids.ID, in ReasonInput, now time.Time) error {
	if _, err := mine(ctx, tx, id, who, "ACTIVE", "COMPLETED"); err != nil {
		return err
	}
	var c Care
	err := tx.QueryRow(ctx, `UPDATE property_operations.customer_project_aftercare SET done_at=$3,note=$4,version=version+1 WHERE id=$1 AND project_id=$2 AND done_at IS NULL AND version=$5 AND length($4)<=1000 RETURNING unit_id,kind,title,every_days`, care, id, now, in.Reason, in.Version).Scan(&c.Unit, &c.Kind, &c.Title, &c.Every)
	if errors.Is(err, pgx.ErrNoRows) {
		return stale()
	}
	if err != nil {
		return err
	}
	if c.Every != nil {
		if _, err = tx.Exec(ctx, `INSERT INTO property_operations.customer_project_aftercare(id,project_id,unit_id,kind,title,due_on,every_days,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, ids.New(), id, c.Unit, c.Kind, c.Title, now.AddDate(0, 0, *c.Every), c.Every, now); err != nil {
			return err
		}
	}
	return record(ctx, tx, step{project: id, subject: "AFTERCARE", id: care, action: "AFTERCARE_DONE", by: sponsor, actor: who, summary: c.Kind}, now)
}
