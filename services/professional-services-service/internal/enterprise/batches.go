package enterprise

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// RowInput is one assignment of an import. It carries no field rules here,
// because a wrong row must not reject the others: each row is checked alone.
type RowInput struct {
	RowKey             string `json:"row_key"`
	ExternalRef        string `json:"external_ref"`
	Service            string `json:"service"`
	Jurisdiction       string `json:"jurisdiction"`
	PropertyRef        string `json:"property_ref"`
	PropertyLabel      string `json:"property_label"`
	Purpose            string `json:"purpose"`
	Scope              string `json:"scope"`
	Deadline           string `json:"deadline"`
	PartyRole          string `json:"party_role"`
	AuthorityReference string `json:"authority_reference"`
	Repeat             bool   `json:"repeat"` // the same service on the same property is wanted again
}

// checked is a RowInput with its rules.
type checked struct {
	RowKey             string `json:"row_key" schema:"required,min=1,max=100"`
	ExternalRef        string `json:"external_ref" schema:"max=200"`
	Service            string `json:"service" schema:"required,format=code"`
	Jurisdiction       string `json:"jurisdiction" schema:"required,format=region"`
	PropertyRef        string `json:"property_ref" schema:"max=36"`
	PropertyLabel      string `json:"property_label" schema:"required,min=3,max=200"`
	Purpose            string `json:"purpose" schema:"required,min=5,max=300"`
	Scope              string `json:"scope" schema:"required,min=10,max=5000"`
	Deadline           string `json:"deadline" schema:"format=date"`
	PartyRole          string `json:"party_role" schema:"required,enum=BUYER|SELLER|OWNER|TENANT|LANDLORD|DEVELOPER|LENDER|INSURER|MANAGER|CONTRACTOR|OTHER"`
	AuthorityReference string `json:"authority_reference" schema:"required,min=3,max=200"`
	Repeat             bool   `json:"repeat"`
}

// Import is a batch. The key names it for ever: the same key with the same
// content is the same batch, and with other content it is refused.
type Import struct {
	BatchKey string     `json:"batch_key" schema:"required,min=3,max=100"`
	Name     string     `json:"name" schema:"required,min=3,max=200"`
	DryRun   bool       `json:"dry_run"`
	Rows     []RowInput `json:"rows" schema:"required,items=1000"`
}

// Batch is an import and what became of it.
type Batch struct {
	core.Base
	PortfolioID   ids.ID     `json:"portfolio_id"`
	BatchKey      string     `json:"batch_key"`
	Name          string     `json:"name"`
	Digest        string     `json:"digest"`
	RowsTotal     int        `json:"rows_total"`
	RowsValid     int        `json:"rows_valid"`
	RowsInvalid   int        `json:"rows_invalid"`
	Held          bool       `json:"held"`
	EstimateMinor int64      `json:"estimate_minor"`
	AcceptPartial bool       `json:"accept_partial"`
	CreatedBy     *ids.ID    `json:"created_by"`
	ClientID      *ids.ID    `json:"client_id"`
	ApprovedBy    *ids.ID    `json:"approved_by"`
	ApprovedAt    *time.Time `json:"approved_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	Reason        string     `json:"reason"`
}

// Problem is one reason why a row cannot run.
type Problem struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Row is one assignment and its progress.
type Row struct {
	core.Base
	PortfolioID   ids.ID     `json:"portfolio_id"`
	BatchID       ids.ID     `json:"batch_id"`
	Line          int        `json:"line"`
	RowKey        string     `json:"row_key"`
	ExternalRef   string     `json:"external_ref"`
	Service       string     `json:"service"`
	Region        string     `json:"region"`
	Data          RowInput   `json:"data"`
	Errors        []Problem  `json:"errors"`
	Deadline      *time.Time `json:"deadline"`
	DueOn         *time.Time `json:"due_on"`
	AgreementID   *ids.ID    `json:"agreement_id"`
	ProviderID    *ids.ID    `json:"provider_id"`
	LeadID        *ids.ID    `json:"lead_id"`
	MandateID     *ids.ID    `json:"mandate_id"`
	PriceMinor    int64      `json:"price_minor"`
	Refused       []ids.ID   `json:"refused"`
	AssignedBy    string     `json:"assigned_by"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt time.Time  `json:"next_attempt_at"`
	Reason        string     `json:"reason"`
	ReportID      *ids.ID    `json:"report_id"`
	DoneAt        *time.Time `json:"done_at"`
}

// Preview answers an import: the batch and the rows that cannot run.
type Preview struct {
	Batch    Batch `json:"batch"`
	Existing bool  `json:"existing"`
	Invalid  []Row `json:"invalid"`
}

// current lists the agreements that may price new work.
func current(c *core.C, workspace ids.ID, currency string) ([]Agreement, error) {
	return core.All[Agreement](c, `standing_agreements WHERE workspace_id=$1 AND state='ACTIVE' AND currency=$2 AND starts_on<=($3::timestamptz)::date AND ends_on>=($3::timestamptz)::date ORDER BY id LIMIT 500`, workspace, currency, c.Now())
}

// estimate is the most that a row can cost under the current agreements.
func estimate(list []Agreement, service, region string) (cost int64, days int) {
	for _, a := range list {
		if p, ok := a.price(service, region); ok {
			cost = max(cost, p.AmountMinor+p.ExpensesMinor)
			if days == 0 || p.Days < days {
				days = p.Days
			}
		}
	}
	return cost, days
}

func (m *Module) importRows(c *core.C, x Portfolio, inst Institution, in Import) (Preview, error) {
	var out Preview
	if len(in.Rows) > inst.MaxRows {
		return out, core.Bad("BATCH_TOO_LARGE", "This institution may import %d rows at once.", inst.MaxRows)
	}
	if x.State != "ACTIVE" {
		return out, core.Refuse("PORTFOLIO_CLOSED", "The portfolio is closed.")
	}
	b := Batch{Base: c.New("DRAFT"), PortfolioID: x.ID, BatchKey: in.BatchKey, Name: in.Name, Digest: digest(map[string]any{"name": in.Name, "rows": in.Rows}), RowsTotal: len(in.Rows)}
	b.WorkspaceID = x.WorkspaceID
	if c.P.Client.IsZero() {
		b.CreatedBy = &c.P.Account
	} else {
		b.ClientID = &c.P.Client
	}
	// Imports of one portfolio wait for each other, so that two of them
	// cannot both find a key unused.
	if _, err := core.One[Portfolio](c, "portfolio", `portfolios WHERE id=$1 FOR UPDATE`, x.ID); err != nil {
		return out, err
	}
	old, err := core.All[Batch](c, `batches WHERE portfolio_id=$1 AND batch_key=$2`, x.ID, in.BatchKey)
	if err != nil {
		return out, err
	}
	if len(old) > 0 {
		if old[0].Digest != b.Digest {
			return out, core.Refuse("BATCH_KEY_REUSED", "This batch key already names another content.")
		}
		out.Batch, out.Existing = old[0], true
		out.Invalid, err = core.All[Row](c, `batch_rows WHERE batch_id=$1 AND state='INVALID' ORDER BY line`, old[0].ID)
		return out, err
	}
	agreements, err := current(c, x.WorkspaceID, x.Currency)
	if err != nil {
		return out, err
	}
	keys, properties := make([]string, 0, len(in.Rows)), make([]ids.ID, 0, len(in.Rows))
	for _, r := range in.Rows {
		keys = append(keys, r.RowKey)
		if id, err := ids.Parse(r.PropertyRef); err == nil {
			properties = append(properties, id)
		}
	}
	type used struct {
		RowKey string `json:"row_key"`
	}
	type repeated struct {
		Work string `json:"work"`
	}
	taken := map[string]bool{}
	live, err := core.All[used](c, `batch_rows WHERE portfolio_id=$1 AND row_key=ANY($2) AND state NOT IN ('INVALID','CANCELLED')`, x.ID, keys)
	if err != nil {
		return out, err
	}
	for _, k := range live {
		taken[k.RowKey] = true
	}
	same := map[string]bool{}
	again, err := core.All[repeated](c, `(SELECT DISTINCT service||':'||(data->>'property_ref') AS work FROM batch_rows WHERE portfolio_id=$1 AND data->>'property_ref'=ANY(SELECT unnest($2::uuid[])::text) AND state NOT IN ('INVALID','CANCELLED','ENDED')) q`, x.ID, properties)
	if err != nil {
		return out, err
	}
	for _, k := range again {
		same[k.Work] = true
	}
	today := c.Now().Truncate(24 * time.Hour)
	rows := make([]Row, 0, len(in.Rows))
	for i, r := range in.Rows {
		row := Row{Base: core.Base{ID: ids.New(), Version: 1, WorkspaceID: x.WorkspaceID, State: "VALID"}, PortfolioID: x.ID, BatchID: b.ID, Line: i + 1, RowKey: r.RowKey, ExternalRef: r.ExternalRef, Service: r.Service, Region: r.Jurisdiction, Data: r, Errors: []Problem{}, Refused: []ids.ID{}, NextAttemptAt: c.Now()}
		bad := func(field, code, message string) { row.Errors = append(row.Errors, Problem{field, code, message}) }
		if err := core.Validate(checked(r)); err != nil {
			for _, d := range apperrors.From(err).Details {
				bad(d.Field, d.Code, d.Message)
			}
		}
		work := r.Service + ":" + r.PropertyRef
		if r.PropertyRef != "" {
			if _, err := ids.Parse(r.PropertyRef); err != nil {
				bad("property_ref", "INVALID_REFERENCE", "The property reference is not an identifier.")
			} else if same[work] && !r.Repeat {
				bad("property_ref", "DUPLICATE_WORK", "This service is already ordered for this property. Set repeat to order it again.")
			}
		}
		if r.RowKey != "" && taken[r.RowKey] {
			bad("row_key", "DUPLICATE_ROW", "This row key is already in use in the portfolio.")
		}
		if len(row.Errors) == 0 {
			var days int
			if row.PriceMinor, days = estimate(agreements, r.Service, r.Jurisdiction); row.PriceMinor == 0 {
				bad("service", "NO_AGREED_PRICE", "No current agreement prices this service in this region.")
			} else if r.Deadline != "" {
				d := *core.Day(core.Date(r.Deadline))
				if row.Deadline = &d; d.Before(today.AddDate(0, 0, days)) {
					bad("deadline", "DEADLINE_UNREACHABLE", "No agreement delivers before this date.")
				}
			}
		}
		if len(row.Errors) > 0 {
			row.State, row.PriceMinor = "INVALID", 0
			b.RowsInvalid++
			out.Invalid = append(out.Invalid, row)
		} else {
			b.RowsValid++
			b.EstimateMinor += row.PriceMinor
			taken[r.RowKey] = true
			if r.PropertyRef != "" {
				same[work] = true
			}
		}
		rows = append(rows, row)
	}
	if out.Batch = b; in.DryRun {
		out.Batch.State = "DRY_RUN"
		return out, nil
	}
	if out.Batch, err = core.Insert(c, "batches", b); err != nil {
		return out, err
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return out, err
	}
	if _, err = c.Exec(`INSERT INTO batch_rows(id,workspace_id,portfolio_id,batch_id,line,row_key,external_ref,service,region,data,errors,deadline,price_minor,state,next_attempt_at)
		SELECT id,workspace_id,portfolio_id,batch_id,line,row_key,external_ref,service,region,data,errors,deadline::date,price_minor,state,next_attempt_at FROM jsonb_to_recordset($1::jsonb) AS r(id uuid,workspace_id uuid,portfolio_id uuid,batch_id uuid,line int,row_key text,external_ref text,service text,region text,data jsonb,errors jsonb,deadline timestamptz,price_minor bigint,state text,next_attempt_at timestamptz)`, string(raw)); err != nil {
		return out, err
	}
	if err = m.Meter(c, b.WorkspaceID, "PORTFOLIO_BATCHES", b.ID.String(), 1); err == nil && b.ClientID != nil {
		err = m.Meter(c, b.WorkspaceID, "PARTNER_API", b.ID.String(), 1)
	}
	if err != nil {
		return out, err
	}
	c.Audit("batch.imported", "batch", b.ID, map[string]any{"digest": b.Digest, "rows": b.RowsTotal, "invalid": b.RowsInvalid})
	return out, nil
}

// Approval decides about one exact batch.
type Approval struct {
	Digest        string `json:"digest" schema:"required,min=64,max=64"`
	AcceptPartial bool   `json:"accept_partial"`
}

func ownBatch(c *core.C, id ids.ID, role string) (Batch, Portfolio, error) {
	b, err := core.Lock[Batch](c, "batches", "batch", id)
	if err != nil {
		return b, Portfolio{}, err
	}
	x, err := portfolio(c, b.PortfolioID, role)
	if core.Code(err) == "PORTFOLIO_NOT_FOUND" {
		err = core.Missing("batch")
	}
	return b, x, err
}

// approve starts a batch. A second person does it, also for batches that
// came through the API: a credential never commits money.
func (m *Module) approve(c *core.C, in Approval) (Batch, error) {
	b, x, err := ownBatch(c, c.ID("id"), "APPROVER")
	if err != nil {
		return b, err
	}
	inst, err := admitted(c)
	if err != nil {
		return b, err
	}
	switch {
	case b.State != "DRAFT":
		return b, apperrors.InvalidStateTransition(b.State, "RUNNING")
	case b.Held:
		return b, core.Refuse("BATCH_HELD", "The credential that sent this batch was revoked. Take the batch over first.")
	case b.CreatedBy != nil && *b.CreatedBy == c.P.Account:
		return b, core.Denied("SECOND_PERSON_REQUIRED", "Somebody else must approve this batch.")
	case in.Digest != b.Digest:
		return b, core.Refuse("BATCH_CHANGED", "This is not the batch you were shown.")
	case b.RowsValid == 0:
		return b, core.Refuse("NOTHING_TO_RUN", "No row of this batch can run.")
	case b.RowsInvalid > 0 && !in.AcceptPartial:
		return b, core.Refuse("PARTIAL_BATCH", "Some rows cannot run. Accept that explicitly, or import a corrected batch.")
	}
	var open int
	if _, err = c.Scan([]any{&open}, `SELECT count(*) FROM batch_rows WHERE workspace_id=$1 AND state IN ('QUEUED','UNALLOCATED','ASSIGNED','ACCEPTED')`, x.WorkspaceID); err != nil {
		return b, err
	}
	if open+b.RowsValid > inst.MaxOpen {
		return b, core.Refuse("TOO_MUCH_OPEN_WORK", "The institution's limit of open assignments would be passed. Let earlier ones finish.")
	}
	if err = reserve(c, x.ID, b.EstimateMinor); err != nil {
		return b, err
	}
	if _, err = c.Exec(`UPDATE batch_rows SET state='QUEUED',due_on=coalesce(deadline,($2::timestamptz)::date+$3::int),version=version+1,updated_at=now() WHERE batch_id=$1 AND state='VALID'`, b.ID, c.Now(), x.SLADays); err != nil {
		return b, err
	}
	if b, err = core.Transition[Batch](c, "batches", b.Base, "RUNNING", core.Set{"approved_by": c.P.Account, "approved_at": c.Now(), "accept_partial": in.AcceptPartial}); err != nil {
		return b, err
	}
	c.Audit("batch.approved", "batch", b.ID, map[string]any{"digest": b.Digest, "estimate_minor": b.EstimateMinor})
	return b, nil
}

// reserve moves a portfolio's committed money.
func reserve(c *core.C, id ids.ID, delta int64) error {
	if delta == 0 {
		return nil
	}
	n, err := c.Exec(`UPDATE portfolios SET committed_minor=greatest(0,committed_minor+$2),version=version+1,updated_at=now() WHERE id=$1 AND committed_minor+$2<=budget_minor`, id, delta)
	if err == nil && n == 0 {
		err = core.Refuse("BUDGET_EXCEEDED", "The portfolio's budget does not cover this.")
	}
	return err
}

// adopt lets a person answer for a batch whose credential was revoked.
func adopt(c *core.C, in engagements.Reason) (Batch, error) {
	b, _, err := ownBatch(c, c.ID("id"), "REQUESTER")
	if err != nil {
		return b, err
	}
	if !b.Held {
		return b, core.Refuse("BATCH_NOT_HELD", "This batch is not on hold.")
	}
	if in.Reason == "" {
		return b, core.Bad("REASON_REQUIRED", "Say why the batch may go on.")
	}
	if b.ApprovedBy != nil && *b.ApprovedBy == c.P.Account {
		return b, core.Denied("SECOND_PERSON_REQUIRED", "The person who approved the batch cannot also answer for it.")
	}
	c.Audit("batch.adopted", "batch", b.ID, map[string]any{"client_id": b.ClientID, "reason": in.Reason})
	return core.Update[Batch](c, "batches", b.ID, b.Version, core.Set{"held": false, "client_id": nil, "created_by": c.P.Account, "reason": in.Reason})
}

// cancel stops what has not been assigned. Mandates go on.
func (m *Module) cancel(c *core.C, in engagements.Reason) (Batch, error) {
	b, _, err := ownBatch(c, c.ID("id"), "REQUESTER")
	if err != nil {
		return b, err
	}
	if in.Reason == "" {
		return b, core.Bad("REASON_REQUIRED", "Say why the batch stops.")
	}
	var freed int64
	if _, err = c.Scan([]any{&freed}, `WITH gone AS (UPDATE batch_rows r SET state='CANCELLED',reason=$2,version=r.version+1,updated_at=now() FROM batch_rows o WHERE r.id=o.id AND r.batch_id=$1 AND r.state IN ('VALID','QUEUED','UNALLOCATED') RETURNING CASE WHEN o.state='VALID' THEN 0 ELSE r.price_minor END AS price) SELECT coalesce(sum(price),0)::bigint FROM gone`, b.ID, in.Reason); err != nil {
		return b, err
	}
	if err = reserve(c, b.PortfolioID, -freed); err != nil {
		return b, err
	}
	c.Audit("batch.cancelled", "batch", b.ID, map[string]any{"reason": in.Reason})
	if b, err = core.Update[Batch](c, "batches", b.ID, b.Version, core.Set{"reason": in.Reason}); err != nil {
		return b, err
	}
	if b.State == "DRAFT" {
		return core.Transition[Batch](c, "batches", b.Base, "CANCELLED", nil)
	}
	return m.finish(c, b)
}

// finish closes a running batch when no row can move any more.
func (m *Module) finish(c *core.C, b Batch) (Batch, error) {
	if b.State != "RUNNING" {
		return b, nil
	}
	busy, err := c.Exists(`batch_rows WHERE batch_id=$1 AND state NOT IN ('INVALID','COMPLETED','ENDED','CANCELLED')`, b.ID)
	if err != nil || busy {
		return b, err
	}
	if b, err = core.Transition[Batch](c, "batches", b.Base, "FINISHED", core.Set{"finished_at": c.Now()}); err != nil {
		return b, err
	}
	return b, enqueue(c, b.WorkspaceID, b.PortfolioID, "batch.finished", map[string]any{"batch_id": b.ID, "batch_key": b.BatchKey, "state": b.State})
}

// Assign names the professional for one row.
type Assign struct {
	AgreementID ids.ID `json:"agreement_id" schema:"required"`
	LeadID      ids.ID `json:"lead_id" schema:"required"`
	Reason      string `json:"reason" schema:"required,min=5,max=500"`
}

func ownRow(c *core.C, id ids.ID, role string) (Row, Batch, Portfolio, error) {
	r, err := core.Own[Row](c, "batch_rows", "row", id)
	if err != nil {
		return r, Batch{}, Portfolio{}, err
	}
	b, x, err := ownBatch(c, r.BatchID, role)
	if core.Code(err) == "BATCH_NOT_FOUND" {
		err = core.Missing("row")
	}
	if err != nil {
		return Row{}, b, x, err
	}
	r, err = core.Lock[Row](c, "batch_rows", "row", id)
	return r, b, x, err
}

// assign puts a person's choice in place of the automatic one. The choice
// must satisfy the same rules.
func (m *Module) assign(c *core.C, in Assign) (Row, error) {
	r, b, x, err := ownRow(c, c.ID("id"), "APPROVER")
	if err != nil {
		return r, err
	}
	if r.State != "QUEUED" && r.State != "UNALLOCATED" {
		return r, apperrors.InvalidStateTransition(r.State, "ASSIGNED")
	}
	if b.Held {
		return r, core.Refuse("BATCH_HELD", "The credential that sent this batch was revoked. Take the batch over first.")
	}
	list, why, err := m.candidates(c, r, x, &in)
	if err != nil {
		return r, err
	}
	if len(list) == 0 {
		return r, core.Refuse(why, "This professional cannot take the assignment under this agreement.")
	}
	c.Audit("row.assigned", "batch_row", r.ID, map[string]any{"lead_id": in.LeadID, "agreement_id": in.AgreementID, "reason": in.Reason})
	return m.place(c, r, b, x, list[0], "PERSON:"+c.P.Account.String())
}

// retry queues a row again, with a fresh list of practices.
func (m *Module) retry(c *core.C, in engagements.Reason) (Row, error) {
	r, b, x, err := ownRow(c, c.ID("id"), "REQUESTER")
	if err != nil {
		return r, err
	}
	if b.Held {
		return r, core.Refuse("BATCH_HELD", "The credential that sent this batch was revoked. Take the batch over first.")
	}
	set := core.Set{"attempts": 0, "refused": []ids.ID{}, "next_attempt_at": c.Now(), "reason": in.Reason}
	if r.State == "ENDED" {
		list, err := current(c, x.WorkspaceID, x.Currency)
		if err != nil {
			return r, err
		}
		cost, _ := estimate(list, r.Service, r.Region)
		if cost == 0 {
			return r, core.Refuse("NO_AGREED_PRICE", "No current agreement prices this service in this region.")
		}
		if err = reserve(c, x.ID, cost); err != nil {
			return r, err
		}
		set["price_minor"], set["mandate_id"], set["report_id"], set["done_at"], set["provider_id"], set["lead_id"], set["agreement_id"], set["due_on"] = cost, nil, nil, nil, nil, nil, nil, c.Now().AddDate(0, 0, x.SLADays)
		if b.State == "FINISHED" {
			if _, err = core.Transition[Batch](c, "batches", b.Base, "RUNNING", core.Set{"finished_at": nil}); err != nil {
				return r, err
			}
		}
	}
	c.Audit("row.retried", "batch_row", r.ID, map[string]any{"from": r.State, "reason": in.Reason})
	return core.Transition[Row](c, "batch_rows", r.Base, "QUEUED", set)
}

// Counts sums rows by a name.
type Counts struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// Provider compares the practices that work for a portfolio.
type Provider struct {
	ProviderID ids.ID `json:"provider_id"`
	Name       string `json:"name"`
	Assigned   int    `json:"assigned"`
	Delivered  int    `json:"delivered"`
	Late       int    `json:"late"`
	Refused    int    `json:"refused"`
}

// Dashboard is the state of a portfolio against its deadlines.
type Dashboard struct {
	Portfolio        Portfolio  `json:"portfolio"`
	Rows             []Counts   `json:"rows"`
	Overdue          int        `json:"overdue"`
	DueSoon          int        `json:"due_soon"`
	Delivered        int        `json:"delivered"`
	DeliveredOnTime  int        `json:"delivered_on_time"`
	EvidenceRequired int        `json:"evidence_required"`
	EvidenceAccepted int        `json:"evidence_accepted"`
	Providers        []Provider `json:"providers"`
}

func dashboard(c *core.C) (Dashboard, error) {
	x, err := portfolio(c, c.ID("id"), "VIEWER")
	d := Dashboard{Portfolio: x}
	if err != nil {
		return d, err
	}
	if d.Rows, err = core.All[Counts](c, `(SELECT state AS name,count(*)::int AS count FROM batch_rows WHERE portfolio_id=$1 GROUP BY state) q ORDER BY name`, x.ID); err != nil {
		return d, err
	}
	if _, err = c.Scan([]any{&d.Overdue, &d.DueSoon, &d.Delivered, &d.DeliveredOnTime}, `SELECT count(*) FILTER (WHERE open AND due_on<$2::date)::int,count(*) FILTER (WHERE open AND due_on BETWEEN $2::date AND $2::date+7)::int,count(*) FILTER (WHERE done_at IS NOT NULL)::int,count(*) FILTER (WHERE done_at::date<=due_on)::int FROM (SELECT due_on,done_at,state IN ('QUEUED','UNALLOCATED','ASSIGNED','ACCEPTED') AS open FROM batch_rows WHERE portfolio_id=$1) q`, x.ID, c.Now()); err != nil {
		return d, err
	}
	if _, err = c.Scan([]any{&d.EvidenceRequired, &d.EvidenceAccepted}, `SELECT count(*)::int,count(*) FILTER (WHERE e.state='ACCEPTED')::int FROM batch_rows r JOIN evidence_items e ON e.mandate_id=r.mandate_id AND e.required WHERE r.portfolio_id=$1`, x.ID); err != nil {
		return d, err
	}
	d.Providers, err = core.All[Provider](c, `(SELECT w.id AS provider_id,w.name,(count(*) FILTER (WHERE r.provider_id=w.id))::int AS assigned,(count(*) FILTER (WHERE r.provider_id=w.id AND r.done_at IS NOT NULL))::int AS delivered,(count(*) FILTER (WHERE r.provider_id=w.id AND (r.done_at::date>r.due_on OR r.done_at IS NULL AND r.state IN ('ASSIGNED','ACCEPTED') AND r.due_on<$2::date)))::int AS late,(count(*) FILTER (WHERE w.id=ANY(r.refused)))::int AS refused
		FROM batch_rows r JOIN workspaces w ON w.id=r.provider_id OR w.id=ANY(r.refused) WHERE r.portfolio_id=$1 GROUP BY w.id,w.name) q ORDER BY assigned DESC,provider_id LIMIT 200`, x.ID, c.Now())
	return d, err
}

func listRows(c *core.C) (core.Page[Row], error) {
	x, err := portfolio(c, c.ID("id"), "VIEWER")
	if err != nil {
		return core.Page[Row]{}, err
	}
	return rows(c, x.ID)
}

func rows(c *core.C, id ids.ID) (core.Page[Row], error) {
	where, args := `portfolio_id=$1`, []any{id}
	if s := c.Query("state"); s != "" {
		if !slices.Contains([]string{"VALID", "INVALID", "QUEUED", "UNALLOCATED", "ASSIGNED", "ACCEPTED", "DELIVERED", "COMPLETED", "ENDED", "CANCELLED"}, s) {
			return core.Page[Row]{}, apperrors.InvalidRequest("Unknown state.")
		}
		args = append(args, s)
		where += ` AND state=$2`
	}
	if s := c.Query("batch_id"); s != "" {
		b, err := ids.ParseV7(s)
		if err != nil {
			return core.Page[Row]{}, apperrors.InvalidRequest("batch_id must be an identifier.")
		}
		args = append(args, b)
		where += ` AND batch_id=$` + string(rune('0'+len(args)))
	}
	return core.List[Row](c, "batch_rows", where, args...)
}

func problem(err error) string {
	if s := core.Code(err); s != "" {
		return s
	}
	return "INTERNAL"
}
