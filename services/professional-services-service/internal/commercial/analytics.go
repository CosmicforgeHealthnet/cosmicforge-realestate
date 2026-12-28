package commercial

import (
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalpay"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Figure is a number with its meaning. No value means that there is nothing
// to measure; it is never filled in.
type Figure struct {
	Name       string   `json:"name"`
	Value      *float64 `json:"value"`
	Unit       string   `json:"unit"`
	Of         int      `json:"of"` // records behind the value
	Definition string   `json:"definition"`
}

// Report is a set of figures of one period.
type Report struct {
	From       string    `json:"from"`
	To         string    `json:"to"`
	Source     string    `json:"source"`
	Figures    []Figure  `json:"figures"`
	MeasuredAt time.Time `json:"measured_at"`
}

func period(c *core.C) (from, end time.Time, err error) {
	to := c.Now().Truncate(24 * time.Hour)
	from = to.AddDate(-1, 0, 0)
	for q, t := range map[string]*time.Time{"from": &from, "to": &to} {
		if s := c.Query(q); s != "" {
			d := core.Day(core.Date(s))
			if d == nil {
				return from, to, core.Bad("INVALID_DATES", "Give dates as YYYY-MM-DD.")
			}
			*t = *d
		}
	}
	if to.Before(from) || to.Sub(from) > 370*24*time.Hour {
		return from, to, core.Bad("INVALID_DATES", "Give a period of at most a year.")
	}
	return from, to.AddDate(0, 0, 1), nil
}

// measures are the figures of a workspace: name, unit, definition, and a
// query for the value and the number of records behind it.
var measures = [][4]string{
	{"quoted_share", "ratio", "Requests of the period that got a quote, of all requests of the period", `SELECT avg((EXISTS(SELECT FROM quotes q WHERE q.request_id=r.id AND q.issued_at IS NOT NULL))::int)::float8,count(*)::int FROM service_requests r WHERE r.workspace_id=$1 AND r.created_at>=$2 AND r.created_at<$3`},
	{"accepted_share", "ratio", "Quoted requests of the period that the client accepted", `SELECT avg((r.state='ACCEPTED')::int)::float8,count(*)::int FROM service_requests r WHERE r.workspace_id=$1 AND r.created_at>=$2 AND r.created_at<$3 AND EXISTS(SELECT FROM quotes q WHERE q.request_id=r.id AND q.issued_at IS NOT NULL)`},
	{"appointments_kept", "ratio", "Appointments of the period that took place, of those that ended", `SELECT avg((state='COMPLETED')::int)::float8,count(*)::int FROM bookings WHERE workspace_id=$1 AND starts_at>=$2 AND starts_at<$3 AND state IN ('COMPLETED','NO_SHOW','CANCELLED') AND kind NOT IN ('INTERNAL','LEAVE')`},
	{"days_to_deliver", "days", "Median days from the signed mandate to its first delivered report", `SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM d-m.provider_accepted_at)/86400)::float8,count(*)::int FROM mandates m JOIN LATERAL (SELECT min(delivered_at) d FROM reports p WHERE p.mandate_id=m.id) x ON d IS NOT NULL WHERE m.workspace_id=$1 AND d>=$2 AND d<$3 AND m.provider_accepted_at IS NOT NULL`},
	{"corrected_reports", "ratio", "Signed revisions of the period that corrected an earlier report", `SELECT avg((revision>1)::int)::float8,count(*)::int FROM reports WHERE workspace_id=$1 AND signed_at>=$2 AND signed_at<$3`},
	{"complained_mandates", "ratio", "Mandates completed in the period with a complaint that was not withdrawn", `SELECT avg((EXISTS(SELECT FROM complaints k WHERE k.mandate_id=m.id AND k.state<>'WITHDRAWN'))::int)::float8,count(*)::int FROM mandates m WHERE m.workspace_id=$1 AND m.completed_at>=$2 AND m.completed_at<$3`},
	{"disputed_charges", "ratio", "Charges of the period that a client disputes or disputed", `SELECT avg((disputed_at IS NOT NULL OR dispute<>'')::int)::float8,count(*)::int FROM charges WHERE workspace_id=$1 AND created_at>=$2 AND created_at<$3`},
	{"tenders_won", "ratio", "Submitted bids of the period that won, of those decided", `SELECT avg((state='AWARDED')::int)::float8,count(*)::int FROM bids WHERE workspace_id=$1 AND submitted_at>=$2 AND submitted_at<$3 AND state IN ('AWARDED','REJECTED')`},
}

func own(c *core.C) (Report, error) {
	from, end, err := period(c)
	r := Report{From: from.Format(time.DateOnly), To: end.AddDate(0, 0, -1).Format(time.DateOnly), Source: "Records of this workspace only", MeasuredAt: c.Now(), Figures: []Figure{}}
	if err != nil {
		return r, err
	}
	for _, m := range measures {
		f := Figure{Name: m[0], Unit: m[1], Definition: m[2]}
		if _, err = c.Scan([]any{&f.Value, &f.Of}, m[3], c.P.Workspace, from, end); err != nil {
			return r, err
		}
		r.Figures = append(r.Figures, f)
	}
	return r, nil
}

// fewest is the smallest group of practices that a benchmark may describe,
// and largest is the most that one of them may contribute to it.
const (
	fewest  = 5
	largest = 0.5
)

// Benchmark compares the market without naming anybody.
type Benchmark struct {
	Service    string    `json:"service"`
	Region     string    `json:"region"`
	Currency   string    `json:"currency"`
	Available  bool      `json:"available"`
	Reason     string    `json:"reason"`
	Practices  int       `json:"practices"`
	Source     string    `json:"source"`
	Figures    []Figure  `json:"figures"`
	MeasuredAt time.Time `json:"measured_at"`
}

// share is a practice's agreement to be counted.
type share struct {
	Consent   *bool  `json:"consent" schema:"required"`
	Statement string `json:"statement" schema:"max=500"`
}

// Consented says whether the practice is counted.
type Consented struct {
	Consent bool `json:"consent"`
}

func consent(c *core.C, in share) (Consented, error) {
	var err error
	if *in.Consent {
		if in.Statement == "" {
			return Consented{}, core.Bad("STATEMENT_REQUIRED", "Repeat what you agree to.")
		}
		_, err = c.Exec(`INSERT INTO benchmark_consents(workspace_id,given_by,statement) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, c.P.Workspace, c.P.Account, in.Statement)
	} else {
		_, err = c.Exec(`DELETE FROM benchmark_consents WHERE workspace_id=$1`, c.P.Workspace)
	}
	c.Audit("benchmark.consent", "workspace", c.P.Workspace, map[string]any{"consent": *in.Consent})
	return Consented{*in.Consent}, err
}

// benchmark summarises signed mandates of practices that agreed. A practice
// must share to read, and a small or lopsided group gives no figure.
func benchmark(c *core.C) (Benchmark, error) {
	b := Benchmark{Service: c.Query("service"), Region: c.Query("region"), Currency: c.Query("currency"), Figures: []Figure{}, MeasuredAt: c.Now(), Source: "Mandates of the last 24 months from practices that agreed to be counted; rounded; not a price recommendation"}
	if !core.Format("code", b.Service) || !core.Format("region", b.Region) || !core.Format("currency", b.Currency) {
		return b, core.Bad("INVALID_FILTER", "Name a service, a region and a currency.")
	}
	if ok, err := c.Exists(`benchmark_consents WHERE workspace_id=$1`, c.P.Workspace); err != nil {
		return b, err
	} else if !ok {
		return b, core.Refuse("SHARING_REQUIRED", "Agree to be counted before you compare.")
	}
	err := c.InTx(func() error {
		return Meter(c, c.P.Workspace, Benchmarks, c.P.Workspace.String()+":"+b.Service+":"+b.Region+":"+b.Currency+":"+c.Now().UTC().Format(time.DateOnly), 1)
	})
	if err != nil {
		return b, err
	}
	var n int
	var top *float64
	var fee, low, high, days *float64
	var delivered int
	if _, err = c.Scan([]any{&n, &top, &fee, &low, &high, &days, &delivered}, `WITH x AS (SELECT m.workspace_id,m.fee_minor,(SELECT extract(epoch FROM min(p.delivered_at)-m.provider_accepted_at)/86400 FROM reports p WHERE p.mandate_id=m.id) AS days FROM mandates m JOIN benchmark_consents k ON k.workspace_id=m.workspace_id WHERE m.service=$1 AND (m.jurisdiction=$2 OR length($2)=2 AND left(m.jurisdiction,3)=$2||'-') AND m.currency=$3 AND m.provider_accepted_at>=$4 AND m.fee_minor>0),
		w AS (SELECT workspace_id,count(*) AS c,count(days) AS d FROM x GROUP BY workspace_id)
		SELECT (SELECT count(*)::int FROM w),(SELECT (max(c)/sum(c))::float8 FROM w),(SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY fee_minor)::float8 FROM x),(SELECT percentile_cont(0.25) WITHIN GROUP (ORDER BY fee_minor)::float8 FROM x),(SELECT percentile_cont(0.75) WITHIN GROUP (ORDER BY fee_minor)::float8 FROM x),(SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY days)::float8 FROM x),(SELECT count(*)::int FROM w WHERE d>0)`, b.Service, b.Region, b.Currency, c.Now().AddDate(-2, 0, 0)); err != nil {
		return b, err
	}
	if n < fewest || top == nil || *top > largest {
		b.Reason = "NOT_ENOUGH_PRACTICES" // the count itself could reveal a competitor
		return b, nil
	}
	b.Available, b.Practices = true, n/5*5
	coarse := func(v *float64, step float64) *float64 {
		r := float64(int64(*v/step+0.5)) * step
		return &r
	}
	step := 1.0
	for step*100 < *fee {
		step *= 10
	}
	b.Figures = append(b.Figures, Figure{"fee_median", coarse(fee, step), "minor", b.Practices, "Middle agreed fee"}, Figure{"fee_lower_quarter", coarse(low, step), "minor", b.Practices, "A quarter of the fees are lower"}, Figure{"fee_upper_quarter", coarse(high, step), "minor", b.Practices, "A quarter of the fees are higher"})
	if delivered >= fewest {
		b.Figures = append(b.Figures, Figure{"days_to_deliver", coarse(days, 1), "days", delivered / 5 * 5, "Median days from the signed mandate to its first delivered report"})
	}
	return b, nil
}

// Group is a count for the platform's administrators.
type Group struct {
	Name  string `json:"name"`
	Count *int   `json:"count"` // absent below five
}

// Overview counts the platform. It holds no practice, person or amount.
type Overview struct {
	From       string    `json:"from"`
	To         string    `json:"to"`
	Source     string    `json:"source"`
	Demand     []Group   `json:"demand"`
	Accepted   []Group   `json:"accepted"`
	Plans      []Group   `json:"plans"`
	MeasuredAt time.Time `json:"measured_at"`
}

func overview(c *core.C) (Overview, error) {
	from, end, err := period(c)
	o := Overview{From: from.Format(time.DateOnly), To: end.AddDate(0, 0, -1).Format(time.DateOnly), Source: "All workspaces; groups below five are counted but not shown", MeasuredAt: c.Now()}
	if err != nil {
		return o, err
	}
	for _, q := range []struct {
		to  *[]Group
		sql string
	}{
		{&o.Demand, `(SELECT service AS name,CASE WHEN count(DISTINCT workspace_id)>=5 THEN count(*)::int END AS count FROM service_requests WHERE created_at>=$1 AND created_at<$2 GROUP BY service) q ORDER BY name`},
		{&o.Accepted, `(SELECT service AS name,CASE WHEN count(DISTINCT workspace_id)>=5 THEN count(*)::int END AS count FROM mandates WHERE provider_accepted_at>=$1 AND provider_accepted_at<$2 GROUP BY service) q ORDER BY name`},
		{&o.Plans, `(SELECT code AS name,CASE WHEN count(*)>=5 THEN count(*)::int END AS count FROM subscriptions WHERE created_at<$2 AND (state IN ('TRIAL','ACTIVE','PAST_DUE') OR updated_at>=$1) GROUP BY code) q ORDER BY name`},
	} {
		if *q.to, err = core.All[Group](c, q.sql, from, end); err != nil {
			return o, err
		}
	}
	return o, nil
}

// Rate discloses the platform's share of new professional charges.
type Rate struct {
	Available bool                        `json:"available"`
	Reason    string                      `json:"reason"`
	Policy    *professionalpay.Commission `json:"policy"`
	Source    string                      `json:"source"`
}

func commission(c *core.C) (Rate, error) {
	country, currency := c.Query("country"), c.Query("currency")
	if !core.Format("country", country) || !core.Format("currency", currency) {
		return Rate{}, core.Bad("INVALID_FILTER", "Name a country and a currency.")
	}
	r := Rate{Source: "Payment's current policy. A locked charge keeps the policy it was locked with."}
	p, err := professionalpay.CurrentCommission(c, c.E.Payment, country, currency, c.Now())
	if err != nil { // no figure is guessed
		r.Reason = core.Code(err)
		return r, nil
	}
	r.Available, r.Policy = true, &p
	return r, nil
}

// Blockers lists what stops a workspace from closing.
func Blockers(c *core.C, spaces []ids.ID) ([]string, error) {
	busy, err := c.Exists(`subscription_bills WHERE workspace_id=ANY($1) AND state='COLLECTING'`, spaces)
	if err != nil || !busy {
		return nil, err
	}
	return []string{"Wait until Payment has decided the open plan payment."}, nil
}

// Routes declares plans, usage and analytics.
func (m *Module) Routes() []core.Route {
	admins := core.From(platform.AdminService)
	return core.Tagged("Commercial",
		core.Get("/commercial/plans", "", "Plans on sale for this workspace; empty while none is enabled", func(c *core.C) (core.Page[Plan], error) {
			return core.List[Plan](c, "plans", offered, c.P.Kind, c.P.Workspace, c.Now())
		}),
		core.Get("/commercial/commission", "finance.view", "The platform's share, read from Payment", commission, core.Q("country", "ISO country."), core.Q("currency", "ISO currency.")),
		core.Get("/subscription", "", "Plan, open bill and this month's usage", m.standing),
		core.Post("/subscription", "subscription.manage", "Start a plan on its exact terms; nothing is charged", subscribe, core.StepUp(), core.Status(201)),
		core.Post("/subscription/cancel", "subscription.manage", "Stop the next renewal, or take that back; records stay", cancel),
		core.Get("/subscription/bills", "subscription.manage", "Bills of the workspace's plans", func(c *core.C) (core.Page[Bill], error) {
			return core.List[Bill](c, "subscription_bills", "workspace_id=$1", c.P.Workspace)
		}),
		core.Plain("POST", "/subscription/bills/{id}/pay", "subscription.manage", "Approve one exact bill and open Payment's checkout", m.pay, core.StepUp()),
		core.Plain("POST", "/subscription/bills/{id}/settle", "subscription.manage", "Read from Payment whether a bill was paid", func(c *core.C, _ core.None) (Bill, error) {
			b, err := core.Own[Bill](c, "subscription_bills", "bill", c.ID("id"))
			if err != nil {
				return b, err
			}
			return m.settle(c, b.ID)
		}),
		core.Get("/analytics/outcomes", "analytics.view", "Outcomes of the workspace, each with its definition", own, core.Q("from", "First day."), core.Q("to", "Last day.")),
		core.Post("/analytics/benchmark-consent", "subscription.manage", "Agree to be counted in benchmarks, or stop", consent),
		core.Get("/analytics/benchmarks", "analytics.view", "Market figures of practices that agreed, never fewer than five", benchmark, core.Q("service", "Service code."), core.Q("region", "Region."), core.Q("currency", "Currency.")),

		core.Get("/professionals/commercial/plans", "", "Every plan revision", func(c *core.C) (core.Page[Plan], error) { return core.List[Plan](c, "plans", "true") }, admins),
		core.Post("/professionals/commercial/plans", "", "Publish a plan or its next revision; it starts disabled", publish, admins, core.Status(201)),
		core.Post("/professionals/commercial/plans/{id}/switch", "", "Put a plan on sale or take it off", turn, admins),
		core.Get("/professionals/commercial/gates", "", "Limited features", func(c *core.C) (core.Page[Gate], error) {
			list, err := core.All[Gate](c, `feature_gates ORDER BY feature`)
			return core.Page[Gate]{Items: list}, err
		}, admins),
		core.Post("/professionals/commercial/gates", "", "Limit a feature without a plan, or free it", putGate, admins),
		core.Get("/professionals/analytics", "", "Counts for administrators; small groups are not shown", overview, admins, core.Q("from", "First day."), core.Q("to", "Last day.")),
	)
}
