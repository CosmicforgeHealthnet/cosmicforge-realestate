package projects

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projectpayments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Works is one contract of a project: a principal contractor, an inspector
// who is somebody else, a scope and a ceiling. The grant in it is what the
// other services check live.
type Works struct {
	ID         ids.ID                     `json:"id"`
	Project    ids.ID                     `json:"project_id"`
	Contract   ids.ID                     `json:"contract_id"`
	Plan       int64                      `json:"plan_version"`
	Grant      domainkit.ProjectGrant     `json:"grant"`
	State      string                     `json:"state"`
	Reason     *string                    `json:"revoked_reason"`
	Schedule   *domainkit.ProjectSchedule `json:"schedule"`
	Receipt    *domainkit.ProjectReceipt  `json:"receipt"`
	HandoverAt *time.Time                 `json:"handover_at"`
	CreatedAt  time.Time                  `json:"created_at"`
	UpdatedAt  time.Time                  `json:"updated_at"`
}

func worksOf(ctx context.Context, q database.Querier, where string, args ...any) ([]Works, error) {
	return all[Works](ctx, q, `SELECT id,project_id,contract_id,plan_version,grant_data,state,revoked_reason,schedule,handover,handover_at,created_at,updated_at FROM property_operations.customer_project_works `+where, args...)
}

func one(ctx context.Context, q database.Querier, project, id ids.ID, lock string) (Works, error) {
	list, err := worksOf(ctx, q, `WHERE id=$1 AND project_id=$2`+lock, id, project)
	if err != nil {
		return Works{}, err
	}
	if len(list) == 0 {
		return Works{}, apperrors.NotFound("PROJECT_WORKS_NOT_FOUND", "There is no such contract in this project.")
	}
	return list[0], nil
}

// WorksInput proposes a contract. The design is a report signed for the
// customer; Professional Services checks its author.
type WorksInput struct {
	Contractor    ids.ID    `json:"contractor_account_id"`
	Company       *ids.ID   `json:"contractor_company_id"`
	Inspector     ids.ID    `json:"inspector_account_id"`
	Scope         string    `json:"scope"`
	Budget        int64     `json:"budget_minor"`
	Expires       time.Time `json:"expires_at"`
	DesignMandate *ids.ID   `json:"design_mandate_id"`
	DesignReport  *ids.ID   `json:"design_report_id"`
}

// Propose drafts a contract. It binds nobody until it is approved.
func Propose(ctx context.Context, tx pgx.Tx, id, who ids.ID, in WorksInput, now time.Time) error {
	p, err := mine(ctx, tx, id, who, "ACTIVE")
	if err != nil {
		return err
	}
	if err = allowed(ctx, tx, p, p.Plan, now); err != nil {
		return err
	}
	g := domainkit.ProjectGrant{ID: ids.New(), Source: platform.DomainMarketplace, Property: p.Property, Project: p.ID, Approval: ids.New(), Contract: ids.New(), Company: in.Company, Contractor: in.Contractor, Inspector: in.Inspector,
		Version: 1, Scope: strings.TrimSpace(in.Scope), Currency: p.Currency, Budget: in.Budget, Expires: in.Expires.UTC().Truncate(time.Microsecond), State: "APPROVED"}
	if !g.BindDesign(in.DesignMandate, in.DesignReport) {
		return apperrors.InvalidRequest("Name the design work and its signed report together.")
	}
	if g.Digest = g.ComputeDigest(); !g.Valid(now) {
		return apperrors.InvalidRequest("Choose a scope, a ceiling in kobo, a future end, and a contractor and an inspector who are different people.")
	}
	if err = fits(ctx, tx, p, in.Budget); err != nil {
		return err
	}
	g.State = "PENDING"
	g.Digest = g.ComputeDigest()
	if _, err = tx.Exec(ctx, `INSERT INTO property_operations.customer_project_works(id,project_id,contract_id,contractor,inspector,plan_version,grant_data,state,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,'PENDING',$8,$8)`,
		g.ID, id, g.Contract, g.Contractor, g.Inspector, p.Plan, g, now); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "WORKS", id: g.ID, action: "WORKS_PROPOSED", by: sponsor, actor: who, summary: "A contract was proposed."}, now)
}

func fits(ctx context.Context, tx pgx.Tx, p Project, amount int64) error {
	used, err := committed(ctx, tx, p.ID)
	if err == nil && amount > p.budget()-used {
		err = apperrors.Conflict("BUDGET_EXCEEDED", "The project's budget does not cover this contract. Record a change of the budget first.")
	}
	return err
}

// GrantInput names the exact contract the customer read.
type GrantInput struct {
	Version int64  `json:"version"`
	Digest  string `json:"digest"`
	Reason  string `json:"reason"`
}

// Approve commits the contract's ceiling and lets the parties work.
func Approve(ctx context.Context, tx pgx.Tx, id, works, who ids.ID, in GrantInput, now time.Time) error {
	p, err := mine(ctx, tx, id, who, "ACTIVE")
	if err != nil {
		return err
	}
	w, err := one(ctx, tx, id, works, " FOR UPDATE")
	if err != nil {
		return err
	}
	g := w.Grant
	if w.State != "PENDING" || in.Version != g.Version || in.Digest != g.Digest || w.Plan != p.Plan {
		return stale()
	}
	if err = allowed(ctx, tx, p, p.Plan, now); err != nil {
		return err
	}
	if err = fits(ctx, tx, p, g.Budget); err != nil {
		return err
	}
	g.Version, g.State = g.Version+1, "APPROVED"
	if g.Digest = g.ComputeDigest(); !g.Valid(now) {
		return stale()
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_works SET grant_data=$2,state='APPROVED',updated_at=$3 WHERE id=$1`, works, g, now); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "WORKS", id: works, action: "WORKS_APPROVED", by: sponsor, actor: who, summary: "The contract was approved."}, now)
}

func revoke(ctx context.Context, tx pgx.Tx, w Works, reason string, now time.Time) error {
	g := w.Grant
	g.Version, g.State = g.Version+1, "REVOKED"
	g.Digest = g.ComputeDigest()
	_, err := tx.Exec(ctx, `UPDATE property_operations.customer_project_works SET grant_data=$2,state='REVOKED',revoked_reason=$3,updated_at=$4 WHERE id=$1`, w.ID, g, reason, now)
	return err
}

// Revoke ends a contract that was not handed over. The customer may always
// do this, even while the place itself is under review.
func Revoke(ctx context.Context, tx pgx.Tx, id, works, who ids.ID, in GrantInput, now time.Time) error {
	if err := (ReasonInput{Reason: in.Reason}).check(); err != nil {
		return err
	}
	if _, err := mine(ctx, tx, id, who, "ACTIVE"); err != nil {
		return err
	}
	w, err := one(ctx, tx, id, works, " FOR UPDATE")
	if err != nil {
		return err
	}
	if w.State == "REVOKED" || w.Receipt != nil || in.Version != w.Grant.Version || in.Digest != w.Grant.Digest {
		return stale()
	}
	if err = revoke(ctx, tx, w, in.Reason, now); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "WORKS", id: works, action: "WORKS_REVOKED", by: sponsor, actor: who, summary: in.Reason}, now)
}

// current loads an approved contract whose project may still go on. closed
// asks for one that was handed over, which allows defects and nothing else.
func current(ctx context.Context, q database.Querier, works ids.ID, closed bool, now time.Time) (Project, Works, error) {
	list, err := worksOf(ctx, q, `WHERE id=$1 AND state='APPROVED' AND (handover IS NOT NULL)=$2`, works, closed)
	if err != nil {
		return Project{}, Works{}, err
	}
	if len(list) == 0 {
		return Project{}, Works{}, errNoGrant
	}
	w := list[0]
	p, err := load(ctx, q, w.Project, "")
	if err != nil {
		return p, w, err
	}
	if !w.Grant.Valid(now) || p.State != "ACTIVE" && !(closed && p.State == "COMPLETED") {
		return p, w, errNoGrant
	}
	return p, w, allowed(ctx, q, p, w.Plan, now)
}

var errNoGrant = apperrors.NotFound("PROJECT_AUTHORIZATION_NOT_FOUND", "There is no such approved contract.")

// Grant is what Professional Services and Vendor and Artisan rely on.
func Grant(ctx context.Context, q database.Querier, works ids.ID, now time.Time) (domainkit.ProjectGrant, error) {
	_, w, err := current(ctx, q, works, false, now)
	return w.Grant, err
}

// ApprovedSchedule is the bill of quantities that the customer approved.
func ApprovedSchedule(ctx context.Context, q database.Querier, works ids.ID, digest string, now time.Time) (domainkit.ProjectSchedule, error) {
	_, w, err := current(ctx, q, works, false, now)
	if err != nil {
		return domainkit.ProjectSchedule{}, err
	}
	if w.Schedule == nil || w.Schedule.Digest != digest || !w.Schedule.Valid(now) || w.Schedule.Grant.Digest != w.Grant.Digest {
		return domainkit.ProjectSchedule{}, stale()
	}
	return *w.Schedule, nil
}

// Defects is the authority to report defects after the handover.
func Defects(ctx context.Context, q database.Querier, works ids.ID, now time.Time) (domainkit.DefectAuthority, error) {
	_, w, err := current(ctx, q, works, true, now)
	if err != nil {
		return domainkit.DefectAuthority{}, err
	}
	return domainkit.AcceptedProject(w.Grant, w.Schedule, w.Receipt, now)
}

// Mine reads one contract for the customer or, to look only, another buyer.
func Mine(ctx context.Context, q database.Querier, id, works, who ids.ID, now time.Time) (Project, Works, error) {
	p, err := load(ctx, q, id, "")
	if err != nil {
		return p, Works{}, err
	}
	r, _, err := role(ctx, q, p, who, now)
	if err != nil {
		return p, Works{}, err
	}
	if r != sponsor && r != buyer {
		return p, Works{}, apperrors.PermissionDenied("Contracts are shown to the buyers of the place only.")
	}
	w, err := one(ctx, q, id, works, "")
	return p, w, err
}

// DefectScope lets the customer or a representative who may report defects
// name an accepted contract.
func DefectScope(ctx context.Context, q database.Querier, id, works, who ids.ID, now time.Time) (domainkit.DefectAuthority, ids.ID, error) {
	p, err := load(ctx, q, id, "")
	if err != nil {
		return domainkit.DefectAuthority{}, ids.Nil, err
	}
	r, may, err := role(ctx, q, p, who, now)
	if err != nil {
		return domainkit.DefectAuthority{}, ids.Nil, err
	}
	if r != sponsor && r != buyer && !contains(may, "REPORT_DEFECT") {
		return domainkit.DefectAuthority{}, ids.Nil, apperrors.PermissionDenied("You were not asked to report defects.")
	}
	if _, err = one(ctx, q, id, works, ""); err != nil {
		return domainkit.DefectAuthority{}, ids.Nil, err
	}
	a, err := Defects(ctx, q, works, now)
	return a, p.Customer, err
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// AcceptSchedule approves the bill of quantities that the inspector reviewed
// and Professional Services just returned.
func AcceptSchedule(ctx context.Context, tx pgx.Tx, id, works, who ids.ID, in GrantInput, schedule domainkit.ProjectSchedule, now time.Time) error {
	if _, err := mine(ctx, tx, id, who, "ACTIVE"); err != nil {
		return err
	}
	if _, err := one(ctx, tx, id, works, " FOR UPDATE"); err != nil {
		return err
	}
	_, w, err := current(ctx, tx, works, false, now)
	if err != nil {
		return err
	}
	if !schedule.Replaces(w.Schedule) || !schedule.Valid(now) || schedule.Grant.Digest != w.Grant.Digest || in.Version != schedule.Version || in.Digest != schedule.Digest {
		return stale()
	}
	if w.Schedule != nil {
		if _, err = tx.Exec(ctx, `INSERT INTO property_operations.customer_project_schedules(works_id,revision,schedule,replaced_by,replaced_at) VALUES($1,$2,$3,$4,$5)`, works, w.Schedule.Version, w.Schedule, schedule.Digest, now); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_works SET schedule=$2,updated_at=$3 WHERE id=$1`, works, schedule, now); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "WORKS", id: works, action: "QUANTITIES_APPROVED", by: sponsor, actor: who, summary: "The bill of quantities was approved."}, now)
}

// AcceptHandover records the customer's own acceptance of the works that the
// inspector approved. It pays nobody.
func AcceptHandover(ctx context.Context, tx pgx.Tx, id, works, who ids.ID, in GrantInput, r domainkit.ProjectReceipt, now time.Time) error {
	if _, err := mine(ctx, tx, id, who, "ACTIVE"); err != nil {
		return err
	}
	if _, err := one(ctx, tx, id, works, " FOR UPDATE"); err != nil {
		return err
	}
	_, w, err := current(ctx, tx, works, false, now)
	if err != nil {
		return err
	}
	h := r.Handover
	if r.Acceptance != nil || w.Schedule == nil || w.Schedule.Grant.Digest != w.Grant.Digest || !h.Approved(*w.Schedule, now) || in.Version != h.Version || in.Digest != h.Digest {
		return stale()
	}
	var open int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM property_operations.customer_project_milestones WHERE works_id=$1 AND state NOT IN ('ACCEPTED','DROPPED')`, works).Scan(&open); err != nil {
		return err
	}
	if open > 0 {
		return apperrors.Conflict("MILESTONES_OPEN", "Accept or drop every milestone of this contract first.")
	}
	accepted, at := ids.New(), now.UTC()
	r.Acceptance, r.AcceptedAt = &accepted, &at
	if _, err = tx.Exec(ctx, `UPDATE property_operations.customer_project_works SET handover=$2,handover_at=$3,updated_at=$3 WHERE id=$1`, works, r, at); err != nil {
		return err
	}
	return record(ctx, tx, step{project: id, subject: "WORKS", id: works, action: "HANDOVER_ACCEPTED", by: sponsor, actor: who, summary: "The customer accepted the finished works."}, now)
}

// Payable is the scope that Vendor and Artisan check their orders against.
// After the handover the final bills are still paid under the same grant.
func Payable(ctx context.Context, q database.Querier, id, works, who ids.ID, write bool, now time.Time) (domainkit.ProjectPayableRequest, error) {
	var out domainkit.ProjectPayableRequest
	p, w, err := Mine(ctx, q, id, works, who, now)
	if err != nil {
		return out, err
	}
	if write && who != p.Customer {
		return out, apperrors.PermissionDenied("Only the customer who runs this project approves payments.")
	}
	if w.State != "APPROVED" || w.Schedule == nil {
		return out, projectpayments.Changed()
	}
	if err = payable(ctx, q, p, w, now); err != nil {
		return out, err
	}
	return domainkit.ProjectPayableRequest{Sponsor: p.Customer, Schedule: *w.Schedule, Receipt: w.Receipt}, nil
}

func payable(ctx context.Context, q database.Querier, p Project, w Works, now time.Time) error {
	if w.State != "APPROVED" || w.Schedule == nil || !w.Schedule.Valid(now) || w.Schedule.Grant.Digest != w.Grant.Digest || p.State != "ACTIVE" && p.State != "COMPLETED" {
		return projectpayments.Changed()
	}
	return allowed(ctx, q, p, w.Plan, now)
}

// ChargePreview is what the customer reads before they approve a payment.
type ChargePreview struct {
	Charge         domainkit.ProjectCharge `json:"charge"`
	ApprovalDigest string                  `json:"approval_digest"`
}

// Authorize keeps the customer's approval of one exact payment. Only Payment
// moves money, after it asked for this approval itself.
func Authorize(ctx context.Context, tx pgx.Tx, id, works, who ids.ID, digest string, preview ChargePreview, now time.Time) (domainkit.ProjectCharge, error) {
	c := preview.Charge
	if digest == "" || c.ApprovalDigest() != digest || preview.ApprovalDigest != digest {
		return c, projectpayments.Changed()
	}
	if _, err := mine(ctx, tx, id, who, "ACTIVE", "COMPLETED"); err != nil {
		return c, err
	}
	scope, err := Payable(ctx, tx, id, works, who, true, now)
	if err != nil {
		return c, err
	}
	if c.Actor != who || c.Sponsor != who || c.ScheduleDigest != scope.Schedule.Digest || (scope.Receipt == nil) != (c.HandoverDigest == "") || scope.Receipt != nil && scope.Receipt.Handover.Digest != c.HandoverDigest {
		return c, projectpayments.Changed()
	}
	c.Approval = c.ID
	c.Digest = c.ComputeDigest()
	created, err := projectpayments.Reserve(ctx, tx, c, scope.Schedule, now)
	if err != nil || !created {
		return c, err
	}
	return c, record(ctx, tx, step{project: id, subject: "CHARGE", id: c.ID, action: "PAYMENT_APPROVED", by: sponsor, actor: who, summary: "The customer approved one payment."}, now)
}

// Charge reads an approved payment for the customer.
func Charge(ctx context.Context, q database.Querier, id, works, charge, who ids.ID, now time.Time) (domainkit.ProjectCharge, domainkit.ProjectPayableRequest, error) {
	scope, err := Payable(ctx, q, id, works, who, false, now)
	if err != nil {
		return domainkit.ProjectCharge{}, scope, err
	}
	c, err := projectpayments.Read(ctx, q, platform.DomainMarketplace, scope.Sponsor, works, charge)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("PROJECT_CHARGE_NOT_FOUND", "There is no such payment in this contract.")
	}
	if err == nil && c.ScheduleDigest != scope.Schedule.Digest {
		err = projectpayments.Changed()
	}
	return c, scope, err
}

// ChargeRef is one approved payment in a list.
type ChargeRef struct {
	Charge       domainkit.ProjectCharge `json:"charge"`
	AuthorizedAt time.Time               `json:"authorized_at"`
}

// Charges are the approved payments of one contract.
func Charges(ctx context.Context, q database.Querier, id, works, who ids.ID, now time.Time) ([]ChargeRef, error) {
	if _, _, err := Mine(ctx, q, id, works, who, now); err != nil {
		return nil, err
	}
	return all[ChargeRef](ctx, q, `SELECT charge,authorized_at FROM property_operations.project_charges WHERE source_domain='marketplace' AND grant_id=$1 ORDER BY authorized_at,id LIMIT 500`, works)
}

// AuthorizedCharge answers Payment and Vendor and Artisan. The approval
// stands only while the customer may still have the work done.
func AuthorizedCharge(ctx context.Context, q database.Querier, works, charge, customer ids.ID, digest string, now time.Time) (projectpayments.AuthorizedCharge, error) {
	missing := apperrors.NotFound("PROJECT_CHARGE_NOT_FOUND", "There is no such approved payment.")
	c, err := projectpayments.ReadAuthorization(ctx, q, platform.DomainMarketplace, customer, works, charge)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, missing
	}
	if err != nil {
		return c, err
	}
	if c.Digest != digest || !c.Valid(now) {
		return projectpayments.AuthorizedCharge{}, missing
	}
	list, err := worksOf(ctx, q, `WHERE id=$1`, works)
	if err != nil {
		return c, err
	}
	if len(list) == 0 {
		return projectpayments.AuthorizedCharge{}, missing
	}
	p, err := load(ctx, q, list[0].Project, "")
	if err != nil {
		return c, err
	}
	if p.Customer != customer || list[0].Schedule == nil || list[0].Schedule.Digest != c.ScheduleDigest || c.Property != p.Property {
		return projectpayments.AuthorizedCharge{}, projectpayments.Changed()
	}
	return c, payable(ctx, q, p, list[0], now)
}

// AwaitingSeller are the approved payments for one order or visit that can
// still be made on the platform, whoever sponsors the project. The supplier
// or artisan confirms each of them before the payer can pay.
func AwaitingSeller(ctx context.Context, q database.Querier, reference ids.ID, now time.Time) ([]domainkit.ProjectCharge, error) {
	list, err := all[ChargeRef](ctx, q, `SELECT charge,authorized_at FROM property_operations.project_charges WHERE payable_id=$1 AND (charge->>'expires_at')::timestamptz>$2 ORDER BY authorized_at,id LIMIT 50`, reference, now)
	out := []domainkit.ProjectCharge{}
	for _, x := range list {
		if c := x.Charge; c.Mode == domainkit.ProjectInApp && c.Phase != "DEPOSIT" && c.Payable.Reference == reference && c.Valid(now) {
			out = append(out, c)
		}
	}
	return out, err
}

// WorksView shows a contract in the project. Representatives see who works
// there and until when, not what it costs.
type WorksView struct {
	ID         ids.ID    `json:"id"`
	Contract   ids.ID    `json:"contract_id"`
	Contractor ids.ID    `json:"contractor_account_id"`
	Company    *ids.ID   `json:"contractor_company_id"`
	Inspector  ids.ID    `json:"inspector_account_id"`
	Scope      string    `json:"scope"`
	State      string    `json:"state"`
	Reason     string    `json:"revoked_reason"`
	Expires    time.Time `json:"expires_at"`
	Budget     *int64    `json:"budget_minor"`
	Version    int64     `json:"version"`
	Digest     string    `json:"digest"`
	Quantities int64     `json:"quantities_version"`
	Seal       string    `json:"quantities_digest"`
	HandedOver bool      `json:"handed_over"`
	CreatedAt  time.Time `json:"created_at"`
}

func (w Works) view(full bool) WorksView {
	g := w.Grant
	v := WorksView{ID: w.ID, Contract: w.Contract, Contractor: g.Contractor, Company: g.Company, Inspector: g.Inspector, Scope: g.Scope, State: w.State, Expires: g.Expires, HandedOver: w.Receipt != nil, CreatedAt: w.CreatedAt}
	if full {
		v.Budget, v.Version, v.Digest = &g.Budget, g.Version, g.Digest
		if w.Schedule != nil {
			v.Quantities, v.Seal = w.Schedule.Version, w.Schedule.Digest
		}
		if w.Reason != nil {
			v.Reason = *w.Reason
		}
	}
	return v
}
