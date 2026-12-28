// Package firmops runs a practice from day to day: tasks, time, expenses,
// rates, leave, workload, figures and accounting exports.
package firmops

import (
	"errors"
	"math/big"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/calendar"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func init() {
	core.Machine("tasks", "OPEN>IN_PROGRESS,OPEN>DONE,OPEN>CANCELLED,IN_PROGRESS>OPEN,IN_PROGRESS>DONE,IN_PROGRESS>CANCELLED,DONE>OPEN")
	core.Machine("work_entries", "DRAFT>SUBMITTED,DRAFT>DELETED,SUBMITTED>APPROVED,SUBMITTED>REJECTED,SUBMITTED>DRAFT,REJECTED>DRAFT,REJECTED>DELETED,APPROVED>LOCKED,LOCKED>APPROVED,APPROVED>CORRECTED")
	core.Machine("leave_requests", "REQUESTED>APPROVED,REQUESTED>DECLINED,REQUESTED>CANCELLED,APPROVED>CANCELLED")
	core.Machine("accounting_exports", "READY>ACCEPTED,READY>FAILED,FAILED>ACCEPTED")
}

// EntryDecided tells that recorded work was approved or rejected.
var EntryDecided = core.Event("professional.work_entry.decided.v1", "work_entry", map[string]any{"entry_id": core.UUID, "workspace_id": core.UUID, "account_id": core.UUID, "mandate_id": core.NUUID, "kind": core.Str, "state": core.Str})

// Module keeps the practice's operating records.
type Module struct{ Calendar *calendar.Module }

// Task is a piece of work inside the practice.
type Task struct {
	core.Base
	MandateID   *ids.ID    `json:"mandate_id"`
	Title       string     `json:"title"`
	Detail      string     `json:"detail"`
	AssigneeID  *ids.ID    `json:"assignee_id"`
	DueOn       *time.Time `json:"due_on"`
	Priority    string     `json:"priority"`
	CreatedBy   ids.ID     `json:"created_by"`
	CompletedAt *time.Time `json:"completed_at"`
	ClientRef   *ids.ID    `json:"client_ref"`
}

// TaskInput creates or changes a task. client_ref is chosen by the app, so a
// task made offline is stored once however often it is sent.
type TaskInput struct {
	MandateID  *ids.ID   `json:"mandate_id"`
	Title      string    `json:"title" schema:"required,min=3,max=200"`
	Detail     string    `json:"detail" schema:"max=4000"`
	AssigneeID *ids.ID   `json:"assignee_id"`
	DueOn      core.Date `json:"due_on" schema:"format=date"`
	Priority   string    `json:"priority" schema:"enum=LOW|NORMAL|HIGH"`
	ClientRef  *ids.ID   `json:"client_ref"`
	Version    int64     `json:"version" schema:"min=0"`
}

// StateInput moves a record a reader saw at version.
type StateInput struct {
	Version int64  `json:"version" schema:"required,min=1"`
	State   string `json:"state" schema:"required,enum=OPEN|IN_PROGRESS|DONE|CANCELLED"`
}

func colleague(c *core.C, id ids.ID) error {
	ok, err := c.Exists(`workspace_memberships WHERE workspace_id=$1 AND account_id=$2 AND state='ACTIVE'`, c.P.Workspace, id)
	if err == nil && !ok {
		err = core.Missing("member")
	}
	return err
}

func (m *Module) taskRefs(c *core.C, in TaskInput) error {
	if in.MandateID != nil {
		if _, err := engagements.Working(c, *in.MandateID, false); err != nil {
			return err
		}
	}
	if in.AssigneeID == nil {
		return nil
	}
	if *in.AssigneeID != c.P.Account && !c.P.Can("engagement.manage") {
		return core.Denied("PERMISSION_DENIED", "You can only assign tasks to yourself.")
	}
	if in.MandateID != nil {
		if _, err := engagements.MemberOf(c, *in.MandateID, *in.AssigneeID); err != nil {
			return core.Refuse("NOT_ON_MANDATE", "Add this person to the mandate first; a task never opens a client file.")
		}
	}
	return colleague(c, *in.AssigneeID)
}

func (m *Module) createTask(c *core.C, in TaskInput) (Task, error) {
	if in.ClientRef != nil {
		if t, err := core.One[Task](c, "task", `tasks WHERE workspace_id=$1 AND client_ref=$2 AND created_by=$3`, c.P.Workspace, in.ClientRef, c.P.Account); err == nil {
			return t, nil
		}
	}
	if err := m.taskRefs(c, in); err != nil {
		return Task{}, err
	}
	if in.Priority == "" {
		in.Priority = "NORMAL"
	}
	t, err := core.Insert(c, "tasks", Task{Base: c.New("OPEN"), MandateID: in.MandateID, Title: in.Title, Detail: in.Detail, AssigneeID: in.AssigneeID, DueOn: core.Day(in.DueOn), Priority: in.Priority, CreatedBy: c.P.Account, ClientRef: in.ClientRef})
	if err != nil {
		return t, err
	}
	c.Audit("task.created", "task", t.ID, nil)
	return t, m.assigned(c, t)
}

func (m *Module) assigned(c *core.C, t Task) error {
	if t.AssigneeID == nil || *t.AssigneeID == c.P.Account {
		return nil
	}
	return c.Notify(core.Notice{Kind: "TASK", Account: *t.AssigneeID, Workspace: t.WorkspaceID, Title: "You have a new task", Message: "Open the app to see it.", LinkType: "task", Link: t.ID, Dedupe: "task:" + t.ID.String() + ":" + t.AssigneeID.String()})
}

const myTasks = `workspace_id=$1 AND ($2 OR assignee_id=$3 OR created_by=$3)`

func (m *Module) task(c *core.C) (Task, error) {
	return core.One[Task](c, "task", `tasks WHERE `+myTasks+` AND id=$4 FOR UPDATE`, c.P.Workspace, c.P.Can("engagement.view_all"), c.P.Account, c.ID("id"))
}

func (m *Module) updateTask(c *core.C, in TaskInput) (Task, error) {
	t, err := m.task(c)
	if err != nil {
		return t, err
	}
	if t.State == "DONE" || t.State == "CANCELLED" {
		return t, core.Refuse("TASK_CLOSED", "Reopen the task to change it.")
	}
	if err = m.taskRefs(c, in); err != nil {
		return t, err
	}
	if in.Priority == "" {
		in.Priority = t.Priority
	}
	before := t.AssigneeID
	if t, err = core.Update[Task](c, "tasks", t.ID, in.Version, core.Set{"mandate_id": in.MandateID, "title": in.Title, "detail": in.Detail, "assignee_id": in.AssigneeID, "due_on": core.Day(in.DueOn), "priority": in.Priority}); err != nil {
		return t, err
	}
	c.Audit("task.changed", "task", t.ID, nil)
	if before != nil && t.AssigneeID != nil && *before == *t.AssigneeID {
		return t, nil
	}
	return t, m.assigned(c, t)
}

func (m *Module) moveTask(c *core.C, in StateInput) (Task, error) {
	t, err := m.task(c)
	if err != nil {
		return t, err
	}
	if err = core.Expect(t.Version, in.Version); err != nil {
		return t, err
	}
	set := core.Set{"completed_at": nil}
	if in.State == "DONE" {
		set["completed_at"] = c.Now()
	}
	t, err = core.Transition[Task](c, "tasks", t.Base, in.State, set)
	if err == nil {
		c.Audit("task.state_changed", "task", t.ID, map[string]any{"to": t.State})
	}
	return t, err
}

// Rate is an hourly rate from a date; earlier rates stay on record.
type Rate struct {
	ID          ids.ID    `json:"id"`
	WorkspaceID ids.ID    `json:"workspace_id"`
	AccountID   *ids.ID   `json:"account_id"`
	Service     string    `json:"service"`
	RateMinor   int64     `json:"rate_minor"`
	Currency    string    `json:"currency"`
	EffectiveOn time.Time `json:"effective_on"`
	CreatedBy   ids.ID    `json:"created_by"`
}

// RateInput sets a rate for a person, a service, both or the practice.
type RateInput struct {
	AccountID   *ids.ID   `json:"account_id"`
	Service     string    `json:"service" schema:"format=code"`
	RateMinor   int64     `json:"rate_minor" schema:"min=0,max=1000000000000"`
	Currency    string    `json:"currency" schema:"required,format=currency"`
	EffectiveOn core.Date `json:"effective_on" schema:"required,format=date"`
}

func (m *Module) setRate(c *core.C, in RateInput) (Rate, error) {
	if in.AccountID != nil {
		if err := colleague(c, *in.AccountID); err != nil {
			return Rate{}, err
		}
	}
	r, err := core.Insert(c, "rates", Rate{ID: ids.New(), WorkspaceID: c.P.Workspace, AccountID: in.AccountID, Service: in.Service, RateMinor: in.RateMinor, Currency: in.Currency, EffectiveOn: *core.Day(in.EffectiveOn), CreatedBy: c.P.Account})
	if err == nil {
		c.Audit("rate.set", "rate", r.ID, map[string]any{"rate_minor": r.RateMinor, "currency": r.Currency})
	}
	return r, err
}

func rateFor(c *core.C, account ids.ID, service, currency string, on time.Time) (int64, error) {
	var r int64
	_, err := c.Scan([]any{&r}, `SELECT rate_minor FROM rates WHERE workspace_id=$1 AND currency=$2 AND effective_on<=$3 AND (account_id=$4 OR account_id IS NULL) AND (service=$5 OR service='') ORDER BY account_id IS NULL,service='',effective_on DESC,id DESC LIMIT 1`, c.P.Workspace, currency, on, account, service)
	return r, err
}

// Entry is time worked or money spent. Once submitted it is corrected by a
// new entry, never edited.
type Entry struct {
	core.Base
	AccountID   ids.ID     `json:"account_id"`
	MandateID   *ids.ID    `json:"mandate_id"`
	TaskID      *ids.ID    `json:"task_id"`
	Kind        string     `json:"kind"`
	DoneOn      time.Time  `json:"done_on"`
	Description string     `json:"description"`
	Category    string     `json:"category"`
	Minutes     int        `json:"minutes"`
	Billable    bool       `json:"billable"`
	RateMinor   int64      `json:"rate_minor"`
	AmountMinor int64      `json:"amount_minor"`
	Currency    string     `json:"currency"`
	MediaID     *ids.ID    `json:"media_id"`
	SHA256      string     `json:"sha256" db:"sha256"`
	CorrectsID  *ids.ID    `json:"corrects_id"`
	InvoiceID   *ids.ID    `json:"invoice_id"`
	DecidedBy   *ids.ID    `json:"decided_by"`
	DecidedAt   *time.Time `json:"decided_at"`
	Reason      string     `json:"reason"`
	ClientRef   *ids.ID    `json:"client_ref"`
}

// EntryInput records work. Time is priced from the rate card, never by the
// person who enters it.
type EntryInput struct {
	Kind        string    `json:"kind" schema:"required,enum=TIME|EXPENSE"`
	MandateID   *ids.ID   `json:"mandate_id"`
	TaskID      *ids.ID   `json:"task_id"`
	DoneOn      core.Date `json:"done_on" schema:"required,format=date"`
	Description string    `json:"description" schema:"required,min=3,max=500"`
	Category    string    `json:"category" schema:"required,format=code"`
	Minutes     int       `json:"minutes" schema:"min=0,max=1440"`
	Billable    bool      `json:"billable"`
	AmountMinor int64     `json:"amount_minor" schema:"min=0,max=1000000000000"`
	Currency    string    `json:"currency" schema:"required,format=currency"`
	MediaID     *ids.ID   `json:"media_id"`
	CorrectsID  *ids.ID   `json:"corrects_id"`
	ClientRef   *ids.ID   `json:"client_ref"`
	Version     int64     `json:"version" schema:"min=0"`
}

// receipt reads the receipt's digest from Media before the transaction.
func (m *Module) receipt(c *core.C, in EntryInput) (string, error) {
	if in.Kind == "EXPENSE" && in.MediaID == nil {
		return "", core.Bad("RECEIPT_REQUIRED", "An expense needs its receipt.")
	}
	if in.MediaID == nil {
		return "", nil
	}
	f, err := c.File(*in.MediaID, platform.DomainProfessionalServices, c.P.Account)
	return f.SHA256, err
}

func (m *Module) entry(c *core.C, in EntryInput, sha string) (Entry, error) {
	e := Entry{AccountID: c.P.Account, MandateID: in.MandateID, TaskID: in.TaskID, Kind: in.Kind, DoneOn: *core.Day(in.DoneOn), Description: in.Description, Category: in.Category, Minutes: in.Minutes, Billable: in.Billable, AmountMinor: in.AmountMinor, Currency: in.Currency, MediaID: in.MediaID, SHA256: sha, CorrectsID: in.CorrectsID, ClientRef: in.ClientRef}
	if e.DoneOn.After(c.Now().Add(14 * time.Hour)) {
		return e, core.Bad("IN_THE_FUTURE", "Record work after it is done.")
	}
	if (e.Kind == "TIME") != (e.Minutes > 0) || (e.Kind == "TIME") != (e.AmountMinor == 0) {
		return e, core.Bad("INVALID_ENTRY", "Time takes minutes and is priced from the rate card; an expense takes an amount.")
	}
	service := ""
	if e.MandateID != nil {
		v, err := engagements.Working(c, *e.MandateID, false)
		if err != nil {
			return e, err
		}
		if _, err = engagements.MemberOf(c, v.ID, c.P.Account); err != nil {
			return e, core.Denied("NOT_ON_MANDATE", "Only the mandate's team records work on it.")
		}
		if v.State == "PENDING" || v.State == "CLOSED" {
			return e, core.Refuse("MANDATE_NOT_ACTIVE", "Work cannot be recorded on this mandate.")
		}
		if e.Billable && v.SourceFee {
			return e, core.Refuse("SOURCE_OWNS_FEE", "The fee of this appointment is agreed in Property Operations; record the work as not billable.")
		}
		if e.Billable && v.Currency != e.Currency {
			return e, core.Bad("CURRENCY_MISMATCH", "The mandate is in %s.", v.Currency)
		}
		service = v.Service
	} else if e.Billable {
		return e, core.Bad("MANDATE_REQUIRED", "Billable work belongs to a mandate.")
	}
	if e.TaskID != nil {
		if ok, err := c.Exists(`tasks WHERE id=$1 AND workspace_id=$2 AND mandate_id IS NOT DISTINCT FROM $3`, e.TaskID, c.P.Workspace, e.MandateID); err != nil || !ok {
			return e, errors.Join(err, core.Missing("task"))
		}
	}
	if e.CorrectsID != nil {
		old, err := core.One[Entry](c, "entry", `work_entries WHERE id=$1 AND workspace_id=$2 AND account_id=$3`, e.CorrectsID, c.P.Workspace, c.P.Account)
		if err != nil {
			return e, err
		}
		if old.State != "APPROVED" || old.Kind != e.Kind {
			return e, core.Refuse("NOT_CORRECTABLE", "Only approved work that is not invoiced can be corrected. Use a credit note after invoicing.")
		}
	}
	if e.Kind != "TIME" {
		return e, nil
	}
	var err error
	if e.RateMinor, err = rateFor(c, e.AccountID, service, e.Currency, e.DoneOn); err != nil {
		return e, err
	}
	if e.Billable && e.RateMinor == 0 {
		return e, core.Refuse("RATE_MISSING", "Set an hourly rate before recording billable time.")
	}
	e.AmountMinor, err = core.Round(big.NewRat(e.RateMinor*int64(e.Minutes), 60))
	return e, err
}

func (m *Module) createEntry(c *core.C, in EntryInput, sha string) (Entry, error) {
	if in.ClientRef != nil {
		if e, err := core.One[Entry](c, "entry", `work_entries WHERE workspace_id=$1 AND client_ref=$2 AND account_id=$3`, c.P.Workspace, in.ClientRef, c.P.Account); err == nil {
			return e, nil
		}
	}
	e, err := m.entry(c, in, sha)
	if err != nil {
		return e, err
	}
	e.Base = c.New("DRAFT")
	if e, err = core.Insert(c, "work_entries", e); err == nil {
		c.Audit("work_entry.created", "work_entry", e.ID, map[string]any{"kind": e.Kind, "corrects_id": e.CorrectsID})
	}
	return e, err
}

func mine(c *core.C) (Entry, error) {
	return core.One[Entry](c, "entry", `work_entries WHERE id=$1 AND workspace_id=$2 AND account_id=$3 FOR UPDATE`, c.ID("id"), c.P.Workspace, c.P.Account)
}

func (m *Module) updateEntry(c *core.C, in EntryInput, sha string) (Entry, error) {
	old, err := mine(c)
	if err != nil {
		return old, err
	}
	if old.State != "DRAFT" && old.State != "REJECTED" {
		return old, core.Refuse("ENTRY_FIXED", "Submitted work is corrected with a new entry.")
	}
	in.CorrectsID, in.Kind = old.CorrectsID, old.Kind
	e, err := m.entry(c, in, sha)
	if err != nil {
		return old, err
	}
	return core.Update[Entry](c, "work_entries", old.ID, in.Version, core.Set{"state": "DRAFT", "mandate_id": e.MandateID, "task_id": e.TaskID, "done_on": e.DoneOn, "description": e.Description, "category": e.Category, "minutes": e.Minutes, "billable": e.Billable, "rate_minor": e.RateMinor, "amount_minor": e.AmountMinor, "currency": e.Currency, "media_id": e.MediaID, "sha256": e.SHA256})
}

func (m *Module) ownMove(to string) func(*core.C, core.None) (Entry, error) {
	return func(c *core.C, _ core.None) (Entry, error) {
		e, err := mine(c)
		if err != nil {
			return e, err
		}
		if e, err = core.Transition[Entry](c, "work_entries", e.Base, to, nil); err == nil {
			c.Audit("work_entry.state_changed", "work_entry", e.ID, map[string]any{"to": to})
		}
		return e, err
	}
}

// Decision approves or rejects submitted work.
type Decision struct {
	Version int64  `json:"version" schema:"required,min=1"`
	Approve *bool  `json:"approve" schema:"required"`
	Reason  string `json:"reason" schema:"max=500"`
}

// Other refuses a person who would decide about their own record. A practice
// of one has nobody else.
func Other(c *core.C, maker ids.ID) error {
	if maker == c.P.Account && c.P.Kind == "FIRM" {
		return core.Denied("SECOND_PERSON_REQUIRED", "Somebody else decides about your own record.")
	}
	return nil
}

func (m *Module) decideEntry(c *core.C, in Decision) (Entry, error) {
	e, err := core.Lock[Entry](c, "work_entries", "entry", c.ID("id"))
	if err != nil {
		return e, err
	}
	if err = errors.Join(Other(c, e.AccountID), core.Expect(e.Version, in.Version)); err != nil {
		return e, err
	}
	to := "REJECTED"
	if *in.Approve {
		to = "APPROVED"
	} else if strings.TrimSpace(in.Reason) == "" {
		return e, core.Bad("REASON_REQUIRED", "Say what must change.")
	}
	if to == "APPROVED" && e.CorrectsID != nil {
		old, err := core.One[Entry](c, "entry", `work_entries WHERE id=$1 FOR UPDATE`, e.CorrectsID)
		if err != nil {
			return e, err
		}
		if _, err = core.Transition[Entry](c, "work_entries", old.Base, "CORRECTED", nil); err != nil {
			return e, err
		}
	}
	if to == "APPROVED" && e.Kind == "EXPENSE" && e.Billable {
		if err = withinCap(c, *e.MandateID, e.AmountMinor); err != nil {
			return e, err
		}
	}
	if e, err = core.Transition[Entry](c, "work_entries", e.Base, to, core.Set{"decided_by": c.P.Account, "decided_at": c.Now(), "reason": in.Reason}); err != nil {
		return e, err
	}
	c.Audit("work_entry."+strings.ToLower(to), "work_entry", e.ID, map[string]any{"amount_minor": e.AmountMinor, "currency": e.Currency})
	return e, errors.Join(c.Emit(EntryDecided, "work_entry", e.ID, map[string]any{"entry_id": e.ID, "workspace_id": e.WorkspaceID, "account_id": e.AccountID, "mandate_id": e.MandateID, "kind": e.Kind, "state": e.State}),
		c.Notify(core.Notice{Kind: "TIMESHEET", Account: e.AccountID, Workspace: e.WorkspaceID, Title: "Your recorded work was " + strings.ToLower(to), Message: "Open the app for details.", LinkType: "work_entry", Link: e.ID, Dedupe: "entry:" + e.ID.String() + ":" + to}))
}

// withinCap keeps reimbursable expenses inside what the client accepted.
func withinCap(c *core.C, mandate ids.ID, more int64) error {
	v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1 FOR UPDATE`, mandate)
	if err != nil {
		return err
	}
	var used int64
	if _, err = c.Scan([]any{&used}, `SELECT coalesce(sum(amount_minor),0)::bigint FROM work_entries WHERE mandate_id=$1 AND kind='EXPENSE' AND billable AND state IN ('APPROVED','LOCKED')`, mandate); err != nil {
		return err
	}
	if used+more > v.ExpenseCapMinor {
		return core.Refuse("EXPENSE_CAP_EXCEEDED", "The client agreed to a lower expense limit. Propose a higher limit, or make the expense not billable.")
	}
	return nil
}

// Leave is a request for time off.
type Leave struct {
	core.Base
	AccountID ids.ID     `json:"account_id"`
	Kind      string     `json:"kind"`
	StartsOn  time.Time  `json:"starts_on"`
	EndsOn    time.Time  `json:"ends_on"`
	Note      string     `json:"note"`
	BookingID *ids.ID    `json:"booking_id"`
	DecidedBy *ids.ID    `json:"decided_by"`
	DecidedAt *time.Time `json:"decided_at"`
	Reason    string     `json:"reason"`
}

// LeaveInput asks for leave.
type LeaveInput struct {
	Kind     string    `json:"kind" schema:"required,enum=ANNUAL|SICK|STUDY|UNPAID|OTHER"`
	StartsOn core.Date `json:"starts_on" schema:"required,format=date"`
	EndsOn   core.Date `json:"ends_on" schema:"required,format=date"`
	Note     string    `json:"note" schema:"max=500"`
}

func (m *Module) askLeave(c *core.C, in LeaveInput) (Leave, error) {
	l := Leave{Base: c.New("REQUESTED"), AccountID: c.P.Account, Kind: in.Kind, StartsOn: *core.Day(in.StartsOn), EndsOn: *core.Day(in.EndsOn), Note: in.Note}
	if l.EndsOn.Before(l.StartsOn) || l.EndsOn.Sub(l.StartsOn) > 366*24*time.Hour {
		return l, core.Bad("INVALID_PERIOD", "Leave ends on or after its first day, within a year.")
	}
	if clash, err := c.Exists(`leave_requests WHERE workspace_id=$1 AND account_id=$2 AND state IN ('REQUESTED','APPROVED') AND starts_on<=$4 AND ends_on>=$3`, c.P.Workspace, c.P.Account, l.StartsOn, l.EndsOn); err != nil || clash {
		return l, errors.Join(err, core.Refuse("LEAVE_OVERLAPS", "You already have leave in this period."))
	}
	l, err := core.Insert(c, "leave_requests", l)
	if err == nil {
		c.Audit("leave.requested", "leave", l.ID, nil)
	}
	return l, err
}

func (m *Module) decideLeave(c *core.C, in Decision) (Leave, error) {
	l, err := core.Lock[Leave](c, "leave_requests", "leave", c.ID("id"))
	if err != nil {
		return l, err
	}
	if err = errors.Join(Other(c, l.AccountID), core.Expect(l.Version, in.Version)); err != nil {
		return l, err
	}
	to, set := "DECLINED", core.Set{"decided_by": c.P.Account, "decided_at": c.Now(), "reason": in.Reason}
	if *in.Approve {
		to = "APPROVED"
		id, err := m.Calendar.Leave(c, l.AccountID, l.StartsOn, l.EndsOn.AddDate(0, 0, 1))
		if err != nil {
			return l, err
		}
		set["booking_id"] = id
	}
	if l, err = core.Transition[Leave](c, "leave_requests", l.Base, to, set); err != nil {
		return l, err
	}
	c.Audit("leave."+strings.ToLower(to), "leave", l.ID, nil)
	return l, c.Notify(core.Notice{Kind: "LEAVE", Account: l.AccountID, Workspace: l.WorkspaceID, Title: "Your leave request was " + strings.ToLower(to), Message: "Open the app for details.", LinkType: "leave", Link: l.ID, Dedupe: "leave:" + l.ID.String() + ":" + to})
}

func (m *Module) cancelLeave(c *core.C, _ core.None) (Leave, error) {
	l, err := core.One[Leave](c, "leave", `leave_requests WHERE id=$1 AND workspace_id=$2 AND account_id=$3 FOR UPDATE`, c.ID("id"), c.P.Workspace, c.P.Account)
	if err != nil {
		return l, err
	}
	if l.BookingID != nil {
		if err = m.Calendar.EndLeave(c, *l.BookingID); err != nil {
			return l, err
		}
	}
	return core.Transition[Leave](c, "leave_requests", l.Base, "CANCELLED", nil)
}

// MemberRemoved closes what a leaver has open; approved work stays theirs.
func (m *Module) MemberRemoved(c *core.C, workspace, account ids.ID) error {
	_, err := c.Exec(`UPDATE tasks SET assignee_id=NULL,version=version+1,updated_at=now() WHERE workspace_id=$1 AND assignee_id=$2 AND state IN ('OPEN','IN_PROGRESS')`, workspace, account)
	_, e2 := c.Exec(`UPDATE leave_requests SET state='CANCELLED',version=version+1,updated_at=now() WHERE workspace_id=$1 AND account_id=$2 AND state='REQUESTED'`, workspace, account)
	return errors.Join(err, e2)
}

func seen[T any](table, all string) func(*core.C) (core.Page[T], error) {
	return func(c *core.C) (core.Page[T], error) {
		return core.List[T](c, table, `workspace_id=$1 AND ($2 OR account_id=$3) AND ($4='' OR state=$4)`, c.P.Workspace, c.P.Can(all), c.P.Account, c.Query("state"))
	}
}

// Routes declares the practice API.
func (m *Module) Routes() []core.Route {
	state := core.Q("state", "Only this state.")
	return core.Tagged("Practice operations",
		core.Get("/tasks", "workspace.view", "Tasks I made or have, or all with the right role", func(c *core.C) (core.Page[Task], error) {
			return core.List[Task](c, "tasks", myTasks+` AND ($4='' OR state=$4)`, c.P.Workspace, c.P.Can("engagement.view_all"), c.P.Account, c.Query("state"))
		}, state, core.Paging()),
		core.Post("/tasks", "time.record", "Create a task", m.createTask, core.Status(201)),
		core.Put("/tasks/{id}", "time.record", "Change a task", m.updateTask),
		core.Post("/tasks/{id}/state", "time.record", "Move a task", m.moveTask),
		core.Get("/rates", "workspace.view", "Hourly rates with their dates", func(c *core.C) (core.Page[Rate], error) {
			return core.List[Rate](c, "rates", `workspace_id=$1 AND ($2 OR account_id=$3)`, c.P.Workspace, c.P.Can("offering.manage") || c.P.Can("finance.view"), c.P.Account)
		}, core.Paging()),
		core.Post("/rates", "offering.manage", "Set an hourly rate from a date", m.setRate, core.Status(201)),
		core.Get("/work-entries", "time.record", "Time and expenses: mine, or all for an approver", seen[Entry]("work_entries", "time.approve"), state, core.Paging()),
		core.PostX("/work-entries", "time.record", "Record time or an expense", m.receipt, m.createEntry, core.Status(201)),
		core.Command("PUT", "/work-entries/{id}", "time.record", "Change a draft or rejected entry", m.receipt, m.updateEntry),
		core.Post("/work-entries/{id}/submit", "time.record", "Submit an entry for approval", m.ownMove("SUBMITTED")),
		core.Post("/work-entries/{id}/recall", "time.record", "Take a submitted entry back", m.ownMove("DRAFT")),
		core.Delete("/work-entries/{id}", "time.record", "Discard a draft or rejected entry", func(c *core.C) (Entry, error) { return m.ownMove("DELETED")(c, core.None{}) }),
		core.Post("/work-entries/{id}/decide", "time.approve", "Approve or reject an entry; approval pays nobody", m.decideEntry),
		core.Get("/leave", "time.record", "Leave: mine, or all for an approver", seen[Leave]("leave_requests", "time.approve"), state, core.Paging()),
		core.Post("/leave", "time.record", "Ask for leave", m.askLeave, core.Status(201)),
		core.Post("/leave/{id}/decide", "time.approve", "Approve or decline leave; approved leave blocks the calendar", m.decideLeave),
		core.Post("/leave/{id}/cancel", "time.record", "Cancel my leave", m.cancelLeave),
		core.Get("/analytics/practice", "analytics.view", "Practice figures, each with its source", m.figures, core.Q("from", "First day, YYYY-MM-DD."), core.Q("to", "Last day, YYYY-MM-DD.")),
		core.Get("/accounting/codes", "finance.view", "Chart-of-account codes", m.codes),
		core.Put("/accounting/codes", "invoice.draft", "Map categories to account codes", m.setCodes),
		core.Get("/accounting/exports", "finance.view", "Accounting exports", func(c *core.C) (core.Page[Export], error) {
			return core.List[Export](c, "accounting_exports", `workspace_id=$1`, c.P.Workspace)
		}, core.Paging()),
		core.Post("/accounting/exports", "export.create", "Export a period; an unchanged period returns the same export", m.export, core.Status(201)),
		core.Post("/accounting/exports/{id}/result", "export.create", "Record what the accounting system answered", m.exportResult),
	)
}
