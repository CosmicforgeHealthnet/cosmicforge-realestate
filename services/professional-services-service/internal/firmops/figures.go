package firmops

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Money is one currency's figures. Currencies are never added together.
type Money struct {
	Currency          string `json:"currency"`
	InvoicedMinor     int64  `json:"invoiced_minor"`
	CreditedMinor     int64  `json:"credited_minor"`
	CollectedMinor    int64  `json:"collected_minor"`
	ExternalMinor     int64  `json:"external_minor"`
	RefundedMinor     int64  `json:"refunded_minor"`
	OutstandingMinor  int64  `json:"outstanding_minor"`
	OverdueMinor      int64  `json:"overdue_minor"`
	Overdue30Minor    int64  `json:"overdue_over_30_minor"`
	Overdue90Minor    int64  `json:"overdue_over_90_minor"`
	UnbilledMinor     int64  `json:"unbilled_minor"`
	ExpenseMinor      int64  `json:"expense_minor"`
	OverheadMinor     int64  `json:"overhead_minor"`
	MarginMinor       int64  `json:"margin_estimate_minor"`
	ExpectedSoonMinor int64  `json:"expected_soon_minor"`
}

// Person is one member's workload.
type Person struct {
	AccountID       ids.ID `json:"account_id"`
	CapacityMinutes int64  `json:"capacity_minutes"`
	WorkedMinutes   int64  `json:"worked_minutes"`
	BillableMinutes int64  `json:"billable_minutes"`
	OpenTasks       int64  `json:"open_tasks"`
	OverdueTasks    int64  `json:"overdue_tasks"`
	ActiveMandates  int64  `json:"active_mandates"`
}

// Figures are counted from records of the workspace.
type Figures struct {
	From             string   `json:"from"`
	To               string   `json:"to"`
	LeadsOpened      int64    `json:"leads_opened"`
	LeadsWon         int64    `json:"leads_won"`
	RequestsReceived int64    `json:"requests_received"`
	MandatesStarted  int64    `json:"mandates_started"`
	MandatesDone     int64    `json:"mandates_completed"`
	AverageDaysOpen  *float64 `json:"average_days_to_complete"`
	OverdueMandates  int64    `json:"overdue_mandates"`
	Money            []Money  `json:"money"`
	People           []Person `json:"people"`
	Sources          []string `json:"sources"`
}

func period(from, to string) (a, b time.Time, err error) {
	a, e1 := time.Parse(time.DateOnly, from)
	b, e2 := time.Parse(time.DateOnly, to)
	if e1 != nil || e2 != nil || b.Before(a) || b.Sub(a) > 370*24*time.Hour {
		return a, b, core.Bad("INVALID_PERIOD", "Give from and to as YYYY-MM-DD, at most a year apart.")
	}
	return a, b, nil
}

func (m *Module) figures(c *core.C) (Figures, error) {
	f := Figures{From: c.Query("from"), To: c.Query("to"), Money: []Money{}, People: []Person{}, Sources: []string{"Invoices and credit notes issued here", "Collected, refunded amounts: read back from Payment", "External amounts: confirmed records of payments made elsewhere", "Expected soon: unpaid charges due within 30 days; it is not income", "Overhead: approved expenses without a mandate; it is part of the expenses", "Margin estimate: invoiced less credited amounts and approved expenses, before taxes and pay", "Capacity: weekly hours of each membership less approved leave"}}
	from, to, err := period(f.From, f.To)
	if err != nil {
		return f, err
	}
	end := to.AddDate(0, 0, 1)
	if _, err = c.Scan([]any{&f.LeadsOpened, &f.LeadsWon, &f.RequestsReceived, &f.MandatesStarted, &f.MandatesDone, &f.AverageDaysOpen, &f.OverdueMandates}, `SELECT
 (SELECT count(*) FROM leads WHERE workspace_id=$1 AND created_at>=$2 AND created_at<$3),
 (SELECT count(*) FROM leads WHERE workspace_id=$1 AND created_at>=$2 AND created_at<$3 AND state='WON'),
 (SELECT count(*) FROM service_requests WHERE workspace_id=$1 AND created_at>=$2 AND created_at<$3),
 (SELECT count(*) FROM mandates WHERE workspace_id=$1 AND provider_accepted_at>=$2 AND provider_accepted_at<$3),
 (SELECT count(*) FROM mandates WHERE workspace_id=$1 AND completed_at>=$2 AND completed_at<$3),
 (SELECT (extract(epoch FROM avg(completed_at-provider_accepted_at))/86400)::float8 FROM mandates WHERE workspace_id=$1 AND completed_at>=$2 AND completed_at<$3),
 (SELECT count(*) FROM mandates WHERE workspace_id=$1 AND state IN ('ACTIVE','PAUSED') AND ends_on<($4::timestamptz)::date)`, c.P.Workspace, from, end, c.Now()); err != nil {
		return f, err
	}
	if f.Money, err = core.All[Money](c, `(WITH x AS (
 SELECT currency,sum(total_minor) invoiced,sum(credited_minor) credited,0::numeric collected,0::numeric external,0::numeric refunded,0::numeric outstanding,0::numeric late,0::numeric late30,0::numeric late90,0::numeric unbilled,0::numeric expense,0::numeric overhead,0::numeric soon
  FROM invoices WHERE workspace_id=$1 AND issued_at>=$2 AND issued_at<$3 AND state<>'VOID' GROUP BY currency
 UNION ALL SELECT currency,0,0,coalesce(sum(amount_minor) FILTER (WHERE state='PAID' AND updated_at>=$2),0),coalesce(sum(amount_minor) FILTER (WHERE state='PAID_EXTERNAL'),0),coalesce(sum(refunded_minor),0),
  coalesce(sum(amount_minor) FILTER (WHERE state IN ('PROPOSED','APPROVED','COLLECTING','UNKNOWN','DECLINED')),0),
  coalesce(sum(amount_minor) FILTER (WHERE state IN ('PROPOSED','APPROVED') AND due_on<($4::timestamptz)::date),0),
  coalesce(sum(amount_minor) FILTER (WHERE state IN ('PROPOSED','APPROVED') AND due_on<($4::timestamptz)::date-30),0),
  coalesce(sum(amount_minor) FILTER (WHERE state IN ('PROPOSED','APPROVED') AND due_on<($4::timestamptz)::date-90),0),
  0,0,0,coalesce(sum(amount_minor) FILTER (WHERE state IN ('PROPOSED','APPROVED') AND due_on BETWEEN ($4::timestamptz)::date AND ($4::timestamptz)::date+30),0) FROM charges WHERE workspace_id=$1 GROUP BY currency
 UNION ALL SELECT currency,0,0,0,0,0,0,0,0,0,coalesce(sum(amount_minor) FILTER (WHERE billable AND state='APPROVED'),0),
  coalesce(sum(amount_minor) FILTER (WHERE kind='EXPENSE' AND state IN ('APPROVED','LOCKED') AND done_on>=$2 AND done_on<$3),0),
  coalesce(sum(amount_minor) FILTER (WHERE kind='EXPENSE' AND mandate_id IS NULL AND state IN ('APPROVED','LOCKED') AND done_on>=$2 AND done_on<$3),0),0 FROM work_entries WHERE workspace_id=$1 GROUP BY currency)
 SELECT currency,sum(invoiced)::bigint invoiced_minor,sum(credited)::bigint credited_minor,sum(collected)::bigint collected_minor,sum(external)::bigint external_minor,sum(refunded)::bigint refunded_minor,sum(outstanding)::bigint outstanding_minor,
  sum(late)::bigint overdue_minor,sum(late30)::bigint overdue_over_30_minor,sum(late90)::bigint overdue_over_90_minor,sum(unbilled)::bigint unbilled_minor,sum(expense)::bigint expense_minor,sum(overhead)::bigint overhead_minor,
  sum(invoiced-credited-expense)::bigint margin_estimate_minor,sum(soon)::bigint expected_soon_minor FROM x GROUP BY currency) z ORDER BY currency`, c.P.Workspace, from, end, c.Now()); err != nil {
		return f, err
	}
	f.People, err = core.All[Person](c, `(SELECT w.account_id,
 greatest(0,(w.weekly_capacity_hours*60*($3::date-$2::date)/7-coalesce((SELECT sum((least(l.ends_on,$3::date-1)-greatest(l.starts_on,$2::date)+1)*w.weekly_capacity_hours*60/7) FROM leave_requests l WHERE l.workspace_id=$1 AND l.account_id=w.account_id AND l.state='APPROVED' AND l.starts_on<$3::date AND l.ends_on>=$2::date),0)))::bigint capacity_minutes,
 coalesce((SELECT sum(minutes) FROM work_entries t WHERE t.workspace_id=$1 AND t.account_id=w.account_id AND t.state IN ('APPROVED','LOCKED') AND t.done_on>=$2::date AND t.done_on<$3::date),0)::bigint worked_minutes,
 coalesce((SELECT sum(minutes) FROM work_entries t WHERE t.workspace_id=$1 AND t.account_id=w.account_id AND t.billable AND t.state IN ('APPROVED','LOCKED') AND t.done_on>=$2::date AND t.done_on<$3::date),0)::bigint billable_minutes,
 (SELECT count(*) FROM tasks t WHERE t.workspace_id=$1 AND t.assignee_id=w.account_id AND t.state IN ('OPEN','IN_PROGRESS')) open_tasks,
 (SELECT count(*) FROM tasks t WHERE t.workspace_id=$1 AND t.assignee_id=w.account_id AND t.state IN ('OPEN','IN_PROGRESS') AND t.due_on<($4::timestamptz)::date) overdue_tasks,
 (SELECT count(*) FROM mandate_members k JOIN mandates v ON v.id=k.mandate_id WHERE v.workspace_id=$1 AND k.account_id=w.account_id AND k.active AND v.state='ACTIVE') active_mandates
 FROM workspace_memberships w WHERE w.workspace_id=$1 AND w.state='ACTIVE' LIMIT 500) z ORDER BY account_id`, c.P.Workspace, from, end, c.Now())
	return f, err
}

// Codes maps categories to account codes.
type Codes struct {
	Codes map[string]string `json:"codes" schema:"required"`
}

func (m *Module) codes(c *core.C) (Codes, error) {
	out := Codes{Codes: map[string]string{}}
	rows, err := c.DB().Query(c, `SELECT category,code FROM account_codes WHERE workspace_id=$1`, c.P.Workspace)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err = rows.Scan(&k, &v); err != nil {
			return out, err
		}
		out.Codes[k] = v
	}
	return out, rows.Err()
}

func (m *Module) setCodes(c *core.C, in Codes) (Codes, error) {
	if len(in.Codes) == 0 || len(in.Codes) > 200 {
		return in, core.Bad("INVALID_CODES", "Give between 1 and 200 codes.")
	}
	for k, v := range in.Codes {
		if !core.Format("code", k) || v == "" || len(v) > 40 || strings.ContainsAny(v, "\r\n=+@\"") {
			return in, core.Bad("INVALID_CODES", "Category %q has no usable code.", k)
		}
		if _, err := c.Exec(`INSERT INTO account_codes(workspace_id,category,code,updated_by) VALUES($1,$2,$3,$4) ON CONFLICT (workspace_id,category) DO UPDATE SET code=EXCLUDED.code,updated_by=EXCLUDED.updated_by,updated_at=now()`, c.P.Workspace, k, v, c.P.Account); err != nil {
			return in, err
		}
	}
	c.Audit("accounting.codes_changed", "workspace", c.P.Workspace, map[string]any{"count": len(in.Codes)})
	return m.codes(c)
}

// Export is a fixed set of accounting lines for a period.
type Export struct {
	core.Base
	PeriodFrom  time.Time       `json:"period_from"`
	PeriodTo    time.Time       `json:"period_to"`
	Revision    int             `json:"revision"`
	Content     json.RawMessage `json:"content"`
	Digest      string          `json:"digest"`
	CreatedBy   ids.ID          `json:"created_by"`
	Result      string          `json:"result"`
	ExternalRef string          `json:"external_ref"`
}

// Record is one accounting line; reference is unique and stable, so an
// accounting system can skip what it already holds.
type Record struct {
	Reference   string `json:"reference"`
	Kind        string `json:"kind"`
	Date        string `json:"date"`
	Document    string `json:"document"`
	Category    string `json:"category"`
	Code        string `json:"code"`
	AmountMinor int64  `json:"amount_minor"`
	TaxMinor    int64  `json:"tax_minor"`
	Currency    string `json:"currency"`
}

// Period selects days.
type Period struct {
	From core.Date `json:"from" schema:"required,format=date"`
	To   core.Date `json:"to" schema:"required,format=date"`
}

func (m *Module) export(c *core.C, in Period) (Export, error) {
	from, to, err := period(string(in.From), string(in.To))
	if err != nil {
		return Export{}, err
	}
	if _, err = c.Exec(`SELECT pg_advisory_xact_lock(hashtextextended($1,14))`, c.P.Workspace.String()); err != nil {
		return Export{}, err
	}
	list, err := core.All[Record](c, `(
 SELECT 'invoice:'||id reference,'INVOICE' kind,to_char(issued_at,'YYYY-MM-DD') date,coalesce(number,'') document,'FEES' category,'' code,fee_minor amount_minor,tax_minor,currency FROM invoices WHERE workspace_id=$1 AND issued_at>=$2 AND issued_at<$3 AND state<>'VOID'
 UNION ALL SELECT 'invoice-expenses:'||id,'INVOICE',to_char(issued_at,'YYYY-MM-DD'),coalesce(number,''),'RECHARGED_EXPENSES','',expense_minor,0,currency FROM invoices WHERE workspace_id=$1 AND issued_at>=$2 AND issued_at<$3 AND state<>'VOID' AND expense_minor>0
 UNION ALL SELECT 'credit-note:'||id,'CREDIT_NOTE',to_char(issued_at,'YYYY-MM-DD'),coalesce(number,''),'FEES','',-amount_minor,0,currency FROM credit_notes WHERE workspace_id=$1 AND issued_at>=$2 AND issued_at<$3 AND state='ISSUED'
 UNION ALL SELECT 'expense:'||id,'EXPENSE',to_char(done_on,'YYYY-MM-DD'),'',category,'',-amount_minor,0,currency FROM work_entries WHERE workspace_id=$1 AND kind='EXPENSE' AND done_on>=$2 AND done_on<$3 AND state IN ('APPROVED','LOCKED')
 UNION ALL SELECT 'external-payment:'||id,'EXTERNAL_PAYMENT',to_char(paid_on,'YYYY-MM-DD'),reference,'RECEIPTS','',amount_minor,0,currency FROM external_payments WHERE workspace_id=$1 AND paid_on>=$2 AND paid_on<$3 AND state='CONFIRMED') z ORDER BY date,reference LIMIT 1000`, c.P.Workspace, from, to.AddDate(0, 0, 1))
	if err != nil {
		return Export{}, err
	}
	if len(list) == 1000 {
		return Export{}, core.Bad("PERIOD_TOO_LARGE", "Export a shorter period.")
	}
	codes, err := m.codes(c)
	if err != nil {
		return Export{}, err
	}
	var unmapped []string
	for i := range list {
		if list[i].Code = codes.Codes[list[i].Category]; list[i].Code == "" && !slices.Contains(unmapped, list[i].Category) {
			unmapped = append(unmapped, list[i].Category)
		}
	}
	if len(unmapped) > 0 {
		return Export{}, core.Bad("ACCOUNT_CODE_MISSING", "Map these categories first: %s.", strings.Join(unmapped, ", "))
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return Export{}, err
	}
	x := Export{Base: c.New("READY"), PeriodFrom: from, PeriodTo: to, Revision: 1, Content: raw, Digest: security.SHA256Hex(raw), CreatedBy: c.P.Account}
	if old, err := core.One[Export](c, "export", `accounting_exports WHERE workspace_id=$1 AND period_from=$2 AND period_to=$3 AND digest=$4`, c.P.Workspace, from, to, x.Digest); err == nil {
		return old, nil
	}
	if _, err = c.Scan([]any{&x.Revision}, `SELECT coalesce(max(revision),0)+1 FROM accounting_exports WHERE workspace_id=$1 AND period_from=$2 AND period_to=$3`, c.P.Workspace, from, to); err != nil {
		return x, err
	}
	if x, err = core.Insert(c, "accounting_exports", x); err == nil {
		c.Audit("accounting.exported", "accounting_export", x.ID, map[string]any{"digest": x.Digest, "lines": len(list)})
	}
	return x, err
}

// ExportResult is the accounting system's answer.
type ExportResult struct {
	Accepted    *bool  `json:"accepted" schema:"required"`
	Detail      string `json:"detail" schema:"max=1000"`
	ExternalRef string `json:"external_ref" schema:"max=200"`
}

func (m *Module) exportResult(c *core.C, in ExportResult) (Export, error) {
	x, err := core.Lock[Export](c, "accounting_exports", "export", c.ID("id"))
	if err != nil {
		return x, err
	}
	to := "FAILED"
	if *in.Accepted {
		to = "ACCEPTED"
	}
	x, err = core.Transition[Export](c, "accounting_exports", x.Base, to, core.Set{"result": in.Detail, "external_ref": in.ExternalRef})
	if err == nil {
		c.Audit("accounting.result", "accounting_export", x.ID, map[string]any{"state": to})
	}
	return x, err
}
