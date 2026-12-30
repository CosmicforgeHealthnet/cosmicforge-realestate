// Package projects keeps the building work that Marketplace customers
// commission on places they bought, or were allowed to work on as tenants.
// The customer needs no account here. Contracts, inspection reports and
// credentials belong to Professional Services, orders and trade work to
// Vendor and Artisan, and money to Payment; all of them ask this package
// whether the customer may do what they are about to do.
package projects

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Notice goes with every project a customer reads.
const Notice = "Accepting work never pays for it. A picture or a report from the site shows what somebody recorded; only a signed professional report and an official approval prove more."

// Money and time are kept in minor units and in calendar days of the place.
const maxMinor = 9000000000000000

// Brief is what the customer wants. It is their own description.
type Brief struct {
	Purpose      string   `json:"purpose"`
	Storeys      int      `json:"storeys"`
	Requirements []string `json:"requirements"`
	Constraints  []string `json:"constraints"`
	Jurisdiction string   `json:"jurisdiction"`
	Notes        string   `json:"notes"`
}

func (b Brief) valid() bool {
	fine := func(list []string) bool {
		return len(list) <= 50 && !slices.ContainsFunc(list, func(v string) bool { return strings.TrimSpace(v) == "" || len(v) > 300 })
	}
	return len(strings.TrimSpace(b.Purpose)) >= 3 && len(b.Purpose) <= 1000 && b.Storeys >= 0 && b.Storeys <= 200 && len(b.Jurisdiction) <= 80 && len(b.Notes) <= 4000 && fine(b.Requirements) && fine(b.Constraints)
}

// Project is the stored project.
type Project struct {
	ID          ids.ID     `json:"id"`
	Customer    ids.ID     `json:"customer_id"`
	Acquisition *ids.ID    `json:"acquisition_id"`
	Permission  *ids.ID    `json:"permission_id"`
	Property    ids.ID     `json:"property_ref"`
	Title       string     `json:"title"`
	Kind        string     `json:"kind"`
	Brief       Brief      `json:"brief"`
	State       string     `json:"state"`
	EndReason   string     `json:"end_reason"`
	Budget      int64      `json:"budget_minor"`
	Changes     int64      `json:"approved_changes_minor"`
	Currency    string     `json:"currency"`
	Starts      time.Time  `json:"starts_on"`
	Ends        time.Time  `json:"ends_on"`
	Plan        int64      `json:"plan_version"`
	CompletedAt *time.Time `json:"completed_at"`
	Version     int64      `json:"version"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

func (p Project) budget() int64 { return p.Budget + p.Changes }

const projectFields = `id,customer_id,acquisition_id,permission_id,property_ref,title,kind,brief,state,end_reason,budget_minor,changes_minor,currency,starts_on,ends_on,plan_version,completed_at,version,created_at,updated_at`

var errNoProject = apperrors.NotFound("PROJECT_NOT_FOUND", "There is no such project of yours.")

func all[T any](ctx context.Context, q database.Querier, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if list == nil {
		list = []T{}
	}
	return list, err
}

func load(ctx context.Context, q database.Querier, id ids.ID, lock string) (Project, error) {
	list, err := all[Project](ctx, q, `SELECT `+projectFields+` FROM property_operations.customer_projects WHERE id=$1`+lock, id)
	if err != nil {
		return Project{}, err
	}
	if len(list) == 0 {
		return Project{}, errNoProject
	}
	return list[0], nil
}

// The places of the people around a project. Only the customer decides.
const (
	sponsor        = "CUSTOMER"
	buyer          = "CO_BUYER"
	representative = "REPRESENTATIVE"
	invited        = "INVITED"
)

// role says what customer who is to the project, and with which permissions
// a representative acts now.
func role(ctx context.Context, q database.Querier, p Project, who ids.ID, now time.Time) (string, []string, error) {
	if p.Customer == who {
		return sponsor, nil, nil
	}
	var joint bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT FROM property_operations.acquisition_parties WHERE acquisition_id=$1 AND customer_id=$2 AND state='CONFIRMED')`, p.Acquisition, who).Scan(&joint); err != nil {
		return "", nil, err
	}
	if joint {
		return buyer, nil, nil
	}
	var state string
	var may []string
	err := q.QueryRow(ctx, `SELECT state,permissions FROM property_operations.customer_project_people WHERE project_id=$1 AND customer_id=$2 AND state IN ('INVITED','ACTIVE') AND until>$3`, p.ID, who, now).Scan(&state, &may)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, errNoProject
	}
	if err != nil {
		return "", nil, err
	}
	if state == "INVITED" {
		return invited, nil, nil
	}
	return representative, may, nil
}

// mine locks a project of the customer who runs it.
func mine(ctx context.Context, tx pgx.Tx, id, who ids.ID, states ...string) (Project, error) {
	p, err := load(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return p, err
	}
	if p.Customer != who {
		if _, _, err = role(ctx, tx, p, who, time.Now()); err != nil {
			return Project{}, err
		}
		return Project{}, apperrors.PermissionDenied("Only the customer who runs this project decides here.")
	}
	if len(states) > 0 && !slices.Contains(states, p.State) {
		return p, apperrors.Conflict("PROJECT_STATE_CHANGED", "The project is "+p.State+"; this is not possible now.")
	}
	return p, nil
}

var barriers = map[string]string{
	"PURCHASE_NOT_IN_FORCE": "The purchase behind this project is on hold.",
	"SOLD_ON":               "The place was sold again.",
	"TITLE_NOT_CLEARED":     "The title documents of the place were not cleared yet. Ask for the review of your purchase.",
	"NO_RIGHT_TO_BUILD":     "Your right to build there is not confirmed, or it ended. Ask for it with the review of your purchase.",
	"NOT_A_BUYER":           "You are no longer a confirmed buyer of this place.",
	"NO_PERMISSION":         "The holder's permission for these works is missing or ended.",
	"TENANCY_ENDED":         "The tenancy behind the permission ended.",
	"BUYERS_NOT_CONFIRMED":  "A named buyer has not confirmed their share yet.",
	"CO_BUYER_CONSENT":      "Every other confirmed buyer must agree to the current plan first.",
}

// barrier says why work may not go on now under the given plan. A buyer who
// agreed to a plan keeps contracts of that plan alive when a later one is
// still being discussed.
func barrier(ctx context.Context, q database.Querier, p Project, plan int64, now time.Time) (string, error) {
	var code string
	if err := q.QueryRow(ctx, `SELECT property_operations.project_authority($1,$2)`, p.ID, now).Scan(&code); err != nil || code != "" || p.Acquisition == nil {
		return code, err
	}
	var waiting, open int
	err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE x.state='INVITED'),count(*) FILTER (WHERE x.state='CONFIRMED' AND x.customer_id<>$2 AND NOT coalesce((SELECT k.agreed FROM property_operations.customer_project_consents k WHERE k.project_id=$3 AND k.customer_id=x.customer_id AND k.plan_version=$4),false))
 FROM property_operations.acquisition_parties x WHERE x.acquisition_id=$1`, p.Acquisition, p.Customer, p.ID, plan).Scan(&waiting, &open)
	switch {
	case err != nil:
		return "", err
	case waiting > 0:
		return "BUYERS_NOT_CONFIRMED", nil
	case open > 0:
		return "CO_BUYER_CONSENT", nil
	}
	return "", nil
}

func allowed(ctx context.Context, q database.Querier, p Project, plan int64, now time.Time) error {
	code, err := barrier(ctx, q, p, plan, now)
	if err == nil && code != "" {
		err = apperrors.Conflict(code, barriers[code])
	}
	return err
}

type step struct {
	project     ids.ID
	subject     string
	id          ids.ID
	action, by  string
	actor       ids.ID
	summary     string
	replan, end bool
}

// record keeps the step and gives the project a new version. A changed plan
// asks the other buyers again.
func record(ctx context.Context, tx pgx.Tx, s step, now time.Time) error {
	if _, err := tx.Exec(ctx, `INSERT INTO property_operations.customer_project_events(id,project_id,subject,subject_id,action,actor_role,actor_id,summary,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		ids.New(), s.project, s.subject, s.id, s.action, s.by, s.actor, s.summary, now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE property_operations.customer_projects SET version=version+1,updated_at=$2,plan_version=plan_version+CASE WHEN $3 THEN 1 ELSE 0 END WHERE id=$1`, s.project, now, s.replan)
	return err
}

func stale() error {
	return apperrors.Conflict("PROJECT_CHANGED", "Somebody changed this meanwhile. Read the project again.")
}

func day(raw string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		err = apperrors.InvalidRequest("Write dates as 2026-12-31.")
	}
	return t, err
}

func period(from, to string) (time.Time, time.Time, error) {
	a, err := day(from)
	if err != nil {
		return a, a, err
	}
	b, err := day(to)
	if err == nil && (b.Before(a) || b.After(a.AddDate(30, 0, 0))) {
		err = apperrors.InvalidRequest("The end must follow the start within 30 years.")
	}
	return a, b, err
}

// Input opens a project. It names the purchase or the holder's permission.
type Input struct {
	Acquisition *ids.ID `json:"acquisition_id"`
	Permission  *ids.ID `json:"permission_id"`
	PlanInput
}

// PlanInput is what a customer may change while no other plan is agreed.
type PlanInput struct {
	Version int64  `json:"version"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Brief   Brief  `json:"brief"`
	Budget  int64  `json:"budget_minor"`
	Starts  string `json:"starts_on"`
	Ends    string `json:"ends_on"`
}

func (in PlanInput) check() (from, to time.Time, err error) {
	if n := len(strings.TrimSpace(in.Title)); n < 3 || len(in.Title) > 200 || !in.Brief.valid() || in.Budget < 1 || in.Budget > maxMinor || !slices.Contains([]string{"NEW_BUILD", "EXTENSION", "RENOVATION", "FIT_OUT"}, in.Kind) {
		return from, to, apperrors.InvalidRequest("Give a title, a kind of work, what it is for and a budget in kobo.")
	}
	return period(in.Starts, in.Ends)
}

// Create opens a project as a draft. The right to build is checked when it
// starts and again for every contract and payment.
func Create(ctx context.Context, tx pgx.Tx, who ids.ID, in Input, now time.Time) (ids.ID, error) {
	from, to, err := in.check()
	if err != nil {
		return ids.Nil, err
	}
	if (in.Acquisition == nil) == (in.Permission == nil) {
		return ids.Nil, apperrors.InvalidRequest("Name the purchase or the holder's permission, not both.")
	}
	var property ids.ID
	if in.Acquisition != nil {
		err = tx.QueryRow(ctx, `SELECT a.property_id FROM property_operations.acquisitions a WHERE a.id=$1 AND EXISTS (SELECT FROM property_operations.acquisition_parties p WHERE p.acquisition_id=a.id AND p.customer_id=$2 AND p.state='CONFIRMED')`, in.Acquisition, who).Scan(&property)
	} else {
		if in.Kind == "NEW_BUILD" || in.Kind == "EXTENSION" {
			return ids.Nil, apperrors.PermissionDenied("A tenant may renovate or fit out what they rent, not build on it.")
		}
		err = tx.QueryRow(ctx, `SELECT property_id FROM property_operations.works_permissions WHERE id=$1 AND customer_id=$2 AND state='GRANTED' AND until>$3`, in.Permission, who, now).Scan(&property)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ids.Nil, apperrors.NotFound("PROJECT_PLACE_NOT_FOUND", "There is no such purchase or permission of yours.")
	}
	if err != nil {
		return ids.Nil, err
	}
	id := ids.New()
	if _, err = tx.Exec(ctx, `INSERT INTO property_operations.customer_projects(id,customer_id,acquisition_id,permission_id,property_ref,title,kind,brief,state,budget_minor,currency,starts_on,ends_on,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'DRAFT',$9,'NGN',$10,$11,$12,$12)`,
		id, who, in.Acquisition, in.Permission, property, strings.TrimSpace(in.Title), in.Kind, in.Brief, in.Budget, from, to, now); err != nil {
		return ids.Nil, err
	}
	return id, record(ctx, tx, step{project: id, subject: "PROJECT", id: id, action: "CREATED", by: sponsor, actor: who, summary: "The customer opened the project."}, now)
}

// Plan replaces the plan of a draft. A running project changes its budget,
// its end and its scope through recorded changes.
func Plan(ctx context.Context, tx pgx.Tx, id, who ids.ID, in PlanInput, now time.Time) error {
	from, to, err := in.check()
	if err != nil {
		return err
	}
	p, err := mine(ctx, tx, id, who, "DRAFT")
	if err != nil {
		return err
	}
	if in.Version != p.Version {
		return stale()
	}
	if p.Permission != nil && (in.Kind == "NEW_BUILD" || in.Kind == "EXTENSION") {
		return apperrors.PermissionDenied("A tenant may renovate or fit out what they rent, not build on it.")
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_projects SET title=$2,kind=$3,brief=$4,budget_minor=$5,starts_on=$6,ends_on=$7 WHERE id=$1`, id, strings.TrimSpace(in.Title), in.Kind, in.Brief, in.Budget, from, to); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "PROJECT", id: id, action: "PLANNED", by: sponsor, actor: who, summary: "The plan was changed.", replan: true}, now)
}

// VersionInput names what the customer saw.
type VersionInput struct {
	Version int64 `json:"version"`
}

// Start begins the work of a plan that everybody agreed to.
func Start(ctx context.Context, tx pgx.Tx, id, who ids.ID, in VersionInput, now time.Time) error {
	p, err := mine(ctx, tx, id, who, "DRAFT")
	if err != nil {
		return err
	}
	if in.Version != p.Version {
		return stale()
	}
	if err = allowed(ctx, tx, p, p.Plan, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_projects SET state='ACTIVE' WHERE id=$1`, id); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "PROJECT", id: id, action: "STARTED", by: sponsor, actor: who, summary: "The project started."}, now)
}

// ConsentInput is the answer of another buyer to one exact plan.
type ConsentInput struct {
	Plan  int64 `json:"plan_version"`
	Agree bool  `json:"agree"`
}

// Consent records what a co-buyer thinks of the current plan.
func Consent(ctx context.Context, tx pgx.Tx, id, who ids.ID, in ConsentInput, now time.Time) error {
	p, err := load(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return err
	}
	r, _, err := role(ctx, tx, p, who, now)
	if err != nil {
		return err
	}
	if r != buyer {
		return apperrors.PermissionDenied("Only another buyer of the place answers here.")
	}
	if in.Plan != p.Plan || p.State != "DRAFT" && p.State != "ACTIVE" {
		return stale()
	}
	_, err = tx.Exec(ctx, `INSERT INTO property_operations.customer_project_consents(project_id,customer_id,plan_version,agreed,created_at) VALUES($1,$2,$3,$4,$5)`, id, who, in.Plan, in.Agree, now)
	if unique(err) {
		return apperrors.Conflict("ALREADY_ANSWERED", "You already answered this plan. A changed plan asks you again.")
	}
	if err != nil {
		return err
	}
	action := "PLAN_REFUSED"
	if in.Agree {
		action = "PLAN_AGREED"
	}
	return record(ctx, tx, step{project: id, subject: "PROJECT", id: id, action: action, by: buyer, actor: who, summary: fmt.Sprintf("Another buyer answered plan %d.", in.Plan)}, now)
}

func unique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

// ReasonInput ends something and says why.
type ReasonInput struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
}

func (in ReasonInput) check() error {
	if n := len(strings.TrimSpace(in.Reason)); n < 3 || len(in.Reason) > 1000 {
		return apperrors.InvalidRequest("Say why in 3 to 1000 characters.")
	}
	return nil
}

// Cancel ends a project. Contracts lose their authority at once; what was
// ordered or paid stays with the services that keep it.
func Cancel(ctx context.Context, tx pgx.Tx, id, who ids.ID, in ReasonInput, now time.Time) error {
	if err := in.check(); err != nil {
		return err
	}
	p, err := mine(ctx, tx, id, who, "DRAFT", "ACTIVE")
	if err != nil {
		return err
	}
	if in.Version != p.Version {
		return stale()
	}
	list, err := worksOf(ctx, tx, `WHERE project_id=$1 AND state<>'REVOKED' AND handover IS NULL ORDER BY id FOR UPDATE`, id)
	if err != nil {
		return err
	}
	for _, w := range list {
		if err = revoke(ctx, tx, w, in.Reason, now); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_projects SET state='CANCELLED',end_reason=$2 WHERE id=$1`, id, in.Reason); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "PROJECT", id: id, action: "CANCELLED", by: sponsor, actor: who, summary: in.Reason}, now)
}

// PersonInput invites somebody to look after the site.
type PersonInput struct {
	Customer    ids.ID   `json:"customer_id"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	Days        int      `json:"days"`
}

// Person is a representative. The list never shows an account number.
type Person struct {
	ID          ids.ID    `json:"id"`
	Name        string    `json:"name"`
	Permissions []string  `json:"permissions"`
	State       string    `json:"state"`
	Until       time.Time `json:"until"`
	Version     int64     `json:"version"`
	Mine        bool      `json:"mine"`
}

// Invite names a representative for a time.
func Invite(ctx context.Context, tx pgx.Tx, id, who ids.ID, in PersonInput, now time.Time) error {
	in.Permissions = append([]string{}, in.Permissions...)
	if !slices.Contains(in.Permissions, "VIEW") {
		in.Permissions = append(in.Permissions, "VIEW")
	}
	slices.Sort(in.Permissions)
	in.Permissions = slices.Compact(in.Permissions)
	for _, p := range in.Permissions {
		if !slices.Contains([]string{"VIEW", "EVIDENCE", "REPORT_DEFECT"}, p) {
			return apperrors.InvalidRequest("A representative may VIEW, give EVIDENCE and REPORT_DEFECT. Contracts, payments and the property stay with you.")
		}
	}
	if in.Customer.ValidateV7() != nil || strings.TrimSpace(in.Name) == "" || len(in.Name) > 200 || in.Days < 1 || in.Days > 730 {
		return apperrors.InvalidRequest("Name the person and 1 to 730 days.")
	}
	p, err := mine(ctx, tx, id, who, "DRAFT", "ACTIVE")
	if err != nil {
		return err
	}
	if in.Customer == p.Customer {
		return apperrors.InvalidRequest("You already run this project.")
	}
	person := ids.New()
	if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_people SET state='ENDED',version=version+1,updated_at=$3 WHERE project_id=$1 AND customer_id=$2 AND state IN ('INVITED','ACTIVE')`, id, in.Customer, now); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO property_operations.customer_project_people(id,project_id,customer_id,name,permissions,state,until,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'INVITED',$6,$7,$7)`,
		person, id, in.Customer, strings.TrimSpace(in.Name), in.Permissions, now.AddDate(0, 0, in.Days), now); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "PERSON", id: person, action: "INVITED", by: sponsor, actor: who, summary: "A representative was invited."}, now)
}

// AnswerInput says yes or no.
type AnswerInput struct {
	Accept bool `json:"accept"`
}

// AnswerInvitation is the invited person's own answer.
func AnswerInvitation(ctx context.Context, tx pgx.Tx, id, who ids.ID, in AnswerInput, now time.Time) error {
	if _, err := load(ctx, tx, id, " FOR UPDATE"); err != nil {
		return err
	}
	state, person := "DECLINED", ids.Nil
	if in.Accept {
		state = "ACTIVE"
	}
	err := tx.QueryRow(ctx, `UPDATE property_operations.customer_project_people SET state=$3,version=version+1,updated_at=$4 WHERE project_id=$1 AND customer_id=$2 AND state='INVITED' AND until>$4 RETURNING id`, id, who, state, now).Scan(&person)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNoProject
	}
	if err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "PERSON", id: person, action: state, by: representative, actor: who, summary: "The invited person answered."}, now)
}

// EndPerson ends a representative, by the customer or by themselves.
func EndPerson(ctx context.Context, tx pgx.Tx, id, person, who ids.ID, now time.Time) error {
	p, err := load(ctx, tx, id, " FOR UPDATE")
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE property_operations.customer_project_people SET state='ENDED',version=version+1,updated_at=$5 WHERE id=$1 AND project_id=$2 AND state IN ('INVITED','ACTIVE') AND ($3 OR customer_id=$4)`, person, id, p.Customer == who, who, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errNoProject
	}
	return record(ctx, tx, step{project: id, subject: "PERSON", id: person, action: "ENDED", by: sponsor, actor: who, summary: "A representative lost access."}, now)
}

// ChangeInput asks to change what was agreed.
type ChangeInput struct {
	Works  *ids.ID `json:"works_id"`
	Kind   string  `json:"kind"`
	Reason string  `json:"reason"`
	Amount int64   `json:"amount_minor"`
	Ends   string  `json:"ends_on"`
}

// Change is one recorded change of budget, scope or time.
type Change struct {
	ID         ids.ID     `json:"id"`
	Works      *ids.ID    `json:"works_id"`
	Kind       string     `json:"kind"`
	Reason     string     `json:"reason"`
	Amount     int64      `json:"amount_minor"`
	Ends       *time.Time `json:"ends_on"`
	AskedBy    string     `json:"asked_by"`
	State      string     `json:"state"`
	Answer     string     `json:"answer"`
	AnsweredAt *time.Time `json:"answered_at"`
	Version    int64      `json:"version"`
	CreatedAt  time.Time  `json:"created_at"`
}

const changeFields = `id,works_id,kind,reason,amount_minor,ends_on,asked_by,state,answer,answered_at,version,created_at`

func addChange(ctx context.Context, tx pgx.Tx, p Project, in ChangeInput, by string, who ids.ID, now time.Time) (Change, error) {
	c := Change{ID: ids.New(), Works: in.Works, Kind: in.Kind, Reason: strings.TrimSpace(in.Reason), Amount: in.Amount, AskedBy: by, State: "PROPOSED", Version: 1, CreatedAt: now}
	if !slices.Contains([]string{"SCOPE", "COST", "TIME"}, in.Kind) || len(c.Reason) < 10 || len(c.Reason) > 2000 || in.Amount < -maxMinor || in.Amount > maxMinor || (in.Kind == "COST") != (in.Amount != 0) || (in.Kind == "TIME") != (in.Ends != "") {
		return c, apperrors.InvalidRequest("Say what changes: SCOPE, COST with an amount or TIME with a new end, and why in 10 characters or more.")
	}
	if in.Ends != "" {
		t, err := day(in.Ends)
		if err != nil {
			return c, err
		}
		if t.Before(p.Starts) {
			return c, apperrors.InvalidRequest("The new end is before the start.")
		}
		c.Ends = &t
	}
	if in.Works != nil {
		if _, err := one(ctx, tx, p.ID, *in.Works, ""); err != nil {
			return c, err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.customer_project_changes(id,project_id,works_id,kind,reason,amount_minor,ends_on,asked_by,account_id,state,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'PROPOSED',$10)`,
		c.ID, p.ID, c.Works, c.Kind, c.Reason, c.Amount, c.Ends, by, who, now)
	return c, err
}

// applyChange carries out an approved change. Contracts keep the ceiling
// they were approved with; more work needs another approved contract.
func applyChange(ctx context.Context, tx pgx.Tx, p Project, c Change, answer string, now time.Time) error {
	if c.Kind == "COST" {
		spent, err := committed(ctx, tx, p.ID)
		if err != nil {
			return err
		}
		if total := p.budget() + c.Amount; total < 1 || total > maxMinor || total < spent {
			return apperrors.Conflict("BUDGET_COMMITTED", "Contracts already use more than the changed budget.")
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE property_operations.customer_projects SET changes_minor=changes_minor+$2,ends_on=coalesce($3,ends_on) WHERE id=$1`, p.ID, c.Amount, c.Ends); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE property_operations.customer_project_changes SET state='APPROVED',answer=$2,answered_at=$3,version=version+1 WHERE id=$1`, c.ID, answer, now)
	return err
}

// ChangePlan records a change by the customer. Other buyers must agree to
// the changed plan before new contracts.
func ChangePlan(ctx context.Context, tx pgx.Tx, id, who ids.ID, in ChangeInput, now time.Time) error {
	p, err := mine(ctx, tx, id, who, "ACTIVE")
	if err != nil {
		return err
	}
	c, err := addChange(ctx, tx, p, in, sponsor, who, now)
	if err != nil {
		return err
	}
	if err = applyChange(ctx, tx, p, c, "Decided by the customer.", now); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "CHANGE", id: c.ID, action: "CHANGE_APPROVED", by: sponsor, actor: who, summary: c.Reason[:min(len(c.Reason), 900)], replan: true}, now)
}

// DecisionInput answers something somebody else asked for.
type DecisionInput struct {
	Version int64  `json:"version"`
	Accept  bool   `json:"accept"`
	Note    string `json:"note"`
}

// AnswerChange is the customer's answer to a contractor's request.
func AnswerChange(ctx context.Context, tx pgx.Tx, id, change, who ids.ID, in DecisionInput, now time.Time) error {
	p, err := mine(ctx, tx, id, who, "ACTIVE")
	if err != nil {
		return err
	}
	list, err := all[Change](ctx, tx, `SELECT `+changeFields+` FROM property_operations.customer_project_changes WHERE id=$1 AND project_id=$2`, change, id)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		return errNoProject
	}
	c := list[0]
	if c.State != "PROPOSED" || c.Version != in.Version || len(in.Note) > 1000 {
		return stale()
	}
	action := "CHANGE_REFUSED"
	if in.Accept {
		action, err = "CHANGE_APPROVED", applyChange(ctx, tx, p, c, in.Note, now)
	} else {
		_, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_changes SET state='REFUSED',answer=$2,answered_at=$3,version=version+1 WHERE id=$1`, change, in.Note, now)
	}
	if err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "CHANGE", id: change, action: action, by: sponsor, actor: who, summary: "The customer answered a request to change the project.", replan: in.Accept}, now)
}

// Money keeps apart what other parts of the platform know. Paid is what
// Payment reports; the caller fills it in.
type Money struct {
	Currency  string `json:"currency"`
	Original  int64  `json:"original_budget_minor"`
	Changes   int64  `json:"approved_changes_minor"`
	Budget    int64  `json:"budget_minor"`
	Committed int64  `json:"committed_minor"`
	Approved  int64  `json:"approved_for_payment_minor"`
	Free      int64  `json:"uncommitted_minor"`
	ToFinish  int64  `json:"estimate_to_finish_minor"`
}

// committed is the ceiling of every live contract, and what was approved
// for payment under one that ended.
func committed(ctx context.Context, q database.Querier, project ids.ID) (int64, error) {
	var sum float64
	err := q.QueryRow(ctx, `SELECT coalesce(sum(CASE WHEN w.state='APPROVED' THEN (w.grant_data->>'budget_minor')::bigint ELSE coalesce((SELECT sum(c.amount_minor) FROM property_operations.project_charges c WHERE c.source_domain='marketplace' AND c.grant_id=w.id),0) END),0)::float8
 FROM property_operations.customer_project_works w WHERE w.project_id=$1 AND w.state<>'PENDING'`, project).Scan(&sum)
	if err == nil && sum > math.MaxInt64/2 {
		err = errors.New("project commitments exceed the money range")
	}
	return int64(sum), err
}

func money(ctx context.Context, q database.Querier, p Project) (Money, error) {
	m := Money{Currency: p.Currency, Original: p.Budget, Changes: p.Changes, Budget: p.budget()}
	var err error
	if m.Committed, err = committed(ctx, q, p.ID); err != nil {
		return m, err
	}
	m.Free = m.Budget - m.Committed
	err = q.QueryRow(ctx, `SELECT coalesce((SELECT sum(c.amount_minor) FROM property_operations.project_charges c JOIN property_operations.customer_project_works w ON w.id=c.grant_id WHERE c.source_domain='marketplace' AND w.project_id=$1),0)::bigint,
 coalesce((SELECT sum(cost_minor) FROM property_operations.customer_project_milestones WHERE project_id=$1 AND state NOT IN ('ACCEPTED','DROPPED')),0)::bigint`, p.ID).Scan(&m.Approved, &m.ToFinish)
	return m, err
}

// Event is one line of the history.
type Event struct {
	Subject   string    `json:"subject"`
	SubjectID ids.ID    `json:"subject_id"`
	Action    string    `json:"action"`
	By        string    `json:"by"`
	Summary   string    `json:"summary"`
	At        time.Time `json:"at"`
}

// View is a project as one person may see it. Money and contracts are shown
// to the customer and the other buyers only.
type View struct {
	Project
	Role        string      `json:"role"`
	Permissions []string    `json:"permissions"`
	MayBuild    bool        `json:"may_build"`
	Barrier     string      `json:"barrier"`
	Money       *Money      `json:"money"`
	Consents    []Agreement `json:"consents"`
	Units       []Unit      `json:"units"`
	Milestones  []Milestone `json:"milestones"`
	Works       []WorksView `json:"works"`
	Files       []File      `json:"files"`
	Changes     []Change    `json:"changes"`
	People      []Person    `json:"people"`
	Aftercare   []Care      `json:"aftercare"`
	History     []Event     `json:"history"`
	NextActions []string    `json:"next_actions"`
	Notice      string      `json:"notice"`
	HeldIn      string      `json:"held_in"`
}

// Agreement is what one buyer said about the current plan. Buyers know each
// other from the purchase; the entry carries no account.
type Agreement struct {
	Buyer  string `json:"buyer"`
	Answer string `json:"answer"`
	Mine   bool   `json:"mine"`
}

// Read shows one project.
func Read(ctx context.Context, q database.Querier, id, who ids.ID, now time.Time) (View, error) {
	p, err := load(ctx, q, id, "")
	if err != nil {
		return View{}, err
	}
	v := View{Project: p, Notice: Notice, NextActions: []string{}, Consents: []Agreement{}, Units: []Unit{}, Milestones: []Milestone{}, Works: []WorksView{}, Files: []File{}, Changes: []Change{}, People: []Person{}, Aftercare: []Care{}, History: []Event{}}
	if v.Role, v.Permissions, err = role(ctx, q, p, who, now); err != nil {
		return View{}, err
	}
	if v.Permissions == nil {
		v.Permissions = []string{}
	}
	if v.Barrier, err = barrier(ctx, q, p, p.Plan, now); err != nil {
		return v, err
	}
	v.MayBuild = v.Barrier == ""
	full := v.Role == sponsor || v.Role == buyer
	if !full {
		v.Budget, v.Project.Changes, v.Customer = 0, 0, ids.Nil
	}
	if v.Role == invited {
		v.Brief, v.NextActions = Brief{}, []string{"ANSWER_INVITATION"}
		return v, nil
	}
	return v, fill(ctx, q, &v, who, full, now)
}
