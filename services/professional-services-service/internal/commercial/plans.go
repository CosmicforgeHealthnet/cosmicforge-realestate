// Package commercial sells plans of this platform and meters the features
// that an administrator limits. It never limits signed records, reports,
// running mandates or money owed: no plan is needed to finish work.
package commercial

import (
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalpay"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func init() {
	core.Machine("plans", "CURRENT>REPLACED")
	core.Machine("subscriptions", "TRIAL>ACTIVE,TRIAL>EXPIRED,TRIAL>CANCELLED,PENDING>ACTIVE,PENDING>EXPIRED,PENDING>CANCELLED,ACTIVE>PAST_DUE,ACTIVE>CANCELLED,PAST_DUE>ACTIVE,PAST_DUE>CANCELLED,PAST_DUE>EXPIRED")
	core.Machine("subscription_bills", "DUE>COLLECTING,DUE>VOID,COLLECTING>PAID,COLLECTING>FAILED,PAID>REVERSED")
}

// Features that a plan may extend. The list leaves out everything that a
// client, a regulator or a signed obligation depends on.
const (
	AIAssist   = "AI_ASSIST"
	PartnerAPI = "PARTNER_API"
	Batches    = "PORTFOLIO_BATCHES"
	Benchmarks = "BENCHMARKS"
)

var features = []string{AIAssist, Batches, Benchmarks, PartnerAPI}

// Unlimited marks a feature without a monthly limit.
const Unlimited = -1

// Module sells plans and meters features.
type Module struct{ Finance *finance.Module }

// Published identifies a record that belongs to the platform.
type Published struct {
	ID        ids.ID    `json:"id"`
	Version   int64     `json:"version"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Plan is one published revision. Its terms never change.
type Plan struct {
	Published
	Code            string         `json:"code"`
	Revision        int            `json:"revision"`
	Name            string         `json:"name"`
	Description     string         `json:"description"`
	Audience        string         `json:"audience"`
	WorkspaceID     *ids.ID        `json:"workspace_id"` // a contract for one customer
	Country         string         `json:"country"`
	Currency        string         `json:"currency"`
	PriceMinor      int64          `json:"price_minor"`
	TaxNote         string         `json:"tax_note"`
	Months          int            `json:"months"`
	TrialDays       int            `json:"trial_days"`
	GraceDays       int            `json:"grace_days"`
	Limits          map[string]int `json:"limits"`
	Reference       string         `json:"reference"`
	EffectiveOn     time.Time      `json:"effective_on"`
	MovesExistingOn *time.Time     `json:"moves_existing_on"`
	Enabled         bool           `json:"enabled"`
	PublishedBy     ids.ID         `json:"published_by"`
}

// PlanInput publishes a plan or its next revision. Every price comes from an
// approved decision, which the reference names.
type PlanInput struct {
	Code            string         `json:"code" schema:"required,format=code"`
	Name            string         `json:"name" schema:"required,min=3,max=100"`
	Description     string         `json:"description" schema:"required,min=10,max=2000"`
	Audience        string         `json:"audience" schema:"required,enum=PERSONAL|FIRM|INSTITUTION"`
	WorkspaceID     *ids.ID        `json:"workspace_id"`
	Country         string         `json:"country" schema:"required,format=country"`
	Currency        string         `json:"currency" schema:"required,format=currency"`
	PriceMinor      int64          `json:"price_minor" schema:"required,min=1"`
	TaxNote         string         `json:"tax_note" schema:"required,min=3,max=500"`
	Months          int            `json:"months" schema:"required,min=1,max=36"`
	TrialDays       int            `json:"trial_days" schema:"min=0,max=90"`
	GraceDays       int            `json:"grace_days" schema:"min=0,max=60"`
	Limits          map[string]int `json:"limits" schema:"required"`
	Reference       string         `json:"reference" schema:"required,min=5,max=500"`
	EffectiveOn     core.Date      `json:"effective_on" schema:"required,format=date"`
	MovesExistingOn core.Date      `json:"moves_existing_on" schema:"format=date"`
}

func admin(c *core.C) error {
	if c.P.Delegated.ActorID.IsZero() {
		return core.Denied("ADMIN_ACTOR_REQUIRED", "A named administrator decides this.")
	}
	return nil
}

// notice is the time that existing subscribers get before new terms.
const notice = 30

func publish(c *core.C, in PlanInput) (Plan, error) {
	if err := admin(c); err != nil {
		return Plan{}, err
	}
	for k, n := range in.Limits {
		if !slices.Contains(features, k) || n < Unlimited {
			return Plan{}, core.Bad("INVALID_LIMIT", "%s is not a feature of plans, or its limit is wrong.", k)
		}
	}
	moves := core.Day(in.MovesExistingOn)
	if moves != nil && moves.Before(c.Now().AddDate(0, 0, notice)) {
		return Plan{}, core.Bad("NOTICE_TOO_SHORT", "Existing subscribers get %d days of notice.", notice)
	}
	if _, err := c.Exec(`SELECT pg_advisory_xact_lock(hashtextextended('plan:'||$1,0))`, in.Code); err != nil {
		return Plan{}, err
	}
	var last int
	if _, err := c.Scan([]any{&last}, `SELECT coalesce(max(revision),0) FROM plans WHERE code=$1`, in.Code); err != nil {
		return Plan{}, err
	}
	if _, err := c.Exec(`UPDATE plans SET state='REPLACED',version=version+1,updated_at=now() WHERE code=$1 AND state='CURRENT'`, in.Code); err != nil {
		return Plan{}, err
	}
	p, err := core.Insert(c, "plans", Plan{Published: Published{ID: ids.New(), State: "CURRENT"}, Code: in.Code, Revision: last + 1, Name: in.Name, Description: in.Description, Audience: in.Audience, WorkspaceID: in.WorkspaceID, Country: in.Country, Currency: in.Currency, PriceMinor: in.PriceMinor, TaxNote: in.TaxNote, Months: in.Months, TrialDays: in.TrialDays, GraceDays: in.GraceDays,
		Limits: in.Limits, Reference: in.Reference, EffectiveOn: *core.Day(in.EffectiveOn), MovesExistingOn: moves, PublishedBy: c.P.Delegated.ActorID})
	if err == nil {
		c.Audit("plan.published", "plan", p.ID, map[string]any{"code": p.Code, "revision": p.Revision, "price_minor": p.PriceMinor, "currency": p.Currency, "reference": p.Reference})
	}
	return p, err
}

// Switch puts a plan on sale or takes it off. Running subscriptions stay.
type Switch struct {
	Version   int64  `json:"version" schema:"required,min=1"`
	Enabled   *bool  `json:"enabled" schema:"required"`
	Reference string `json:"reference" schema:"required,min=5,max=500"`
}

func turn(c *core.C, in Switch) (Plan, error) {
	if err := admin(c); err != nil {
		return Plan{}, err
	}
	p, err := core.One[Plan](c, "plan", `plans WHERE id=$1 AND state='CURRENT' FOR UPDATE`, c.ID("id"))
	if err != nil {
		return p, err
	}
	c.Audit("plan.switched", "plan", p.ID, map[string]any{"enabled": *in.Enabled, "reference": in.Reference})
	return core.Update[Plan](c, "plans", p.ID, in.Version, core.Set{"enabled": *in.Enabled})
}

// Gate is the monthly limit of a feature without a plan.
type Gate struct {
	Feature   string    `json:"feature"`
	Gated     bool      `json:"gated"`
	FreeLimit int       `json:"free_limit"`
	Reference string    `json:"reference"`
	UpdatedBy ids.ID    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

// GateInput limits a feature or frees it.
type GateInput struct {
	Feature   string `json:"feature" schema:"required,enum=AI_ASSIST|PARTNER_API|PORTFOLIO_BATCHES|BENCHMARKS"`
	Gated     *bool  `json:"gated" schema:"required"`
	FreeLimit int    `json:"free_limit" schema:"min=0,max=1000000"`
	Reference string `json:"reference" schema:"required,min=5,max=500"`
}

func putGate(c *core.C, in GateInput) (Gate, error) {
	if err := admin(c); err != nil {
		return Gate{}, err
	}
	if _, err := c.Exec(`INSERT INTO feature_gates(feature,gated,free_limit,reference,updated_by) VALUES($1,$2,$3,$4,$5) ON CONFLICT (feature) DO UPDATE SET gated=EXCLUDED.gated,free_limit=EXCLUDED.free_limit,reference=EXCLUDED.reference,updated_by=EXCLUDED.updated_by,updated_at=now()`, in.Feature, *in.Gated, in.FreeLimit, in.Reference, c.P.Delegated.ActorID); err != nil {
		return Gate{}, err
	}
	c.Audit("feature_gate.changed", "feature_gate", c.P.Delegated.ActorID, map[string]any{"feature": in.Feature, "gated": *in.Gated, "free_limit": in.FreeLimit, "reference": in.Reference})
	return core.One[Gate](c, "gate", `feature_gates WHERE feature=$1`, in.Feature)
}

// Subscription is a workspace's plan. It keeps the revision it was sold
// with, unless a later revision moves existing subscribers after notice.
type Subscription struct {
	core.Base
	PlanID      ids.ID     `json:"plan_id"`
	Code        string     `json:"code"`
	PeriodStart *time.Time `json:"period_start"`
	PeriodEnd   *time.Time `json:"period_end"`
	Trialled    bool       `json:"trialled"`
	CancelAtEnd bool       `json:"cancel_at_end"`
	StartedBy   ids.ID     `json:"started_by"`
	Reason      string     `json:"reason"`
}

// Bill is one period's price. Nobody is charged without approving it.
type Bill struct {
	core.Base
	SubscriptionID ids.ID     `json:"subscription_id"`
	PlanID         ids.ID     `json:"plan_id"`
	AmountMinor    int64      `json:"amount_minor"`
	Currency       string     `json:"currency"`
	Country        string     `json:"country"`
	Digest         string     `json:"digest"`
	DueAt          time.Time  `json:"due_at"`
	ApprovedBy     *ids.ID    `json:"approved_by"`
	ApprovedAt     *time.Time `json:"approved_at"`
	ExpiresAt      *time.Time `json:"expires_at"`
	PayerEmail     string     `json:"-" db:"payer_email"`
	IntentID       *ids.ID    `json:"intent_id"`
	AllocationID   *ids.ID    `json:"allocation_id"`
	PaidAt         *time.Time `json:"paid_at"`
	PeriodStart    *time.Time `json:"period_start"`
	PeriodEnd      *time.Time `json:"period_end"`
	CheckedAt      *time.Time `json:"checked_at"`
}

// Usage is a feature's use this month.
type Usage struct {
	Feature string `json:"feature"`
	Limited bool   `json:"limited"`
	Limit   int    `json:"limit"` // -1: no limit
	Used    int64  `json:"used"`
}

// Standing is what a workspace may use and why.
type Standing struct {
	Subscription *Subscription `json:"subscription"`
	Plan         *Plan         `json:"plan"`
	OpenBill     *Bill         `json:"open_bill"`
	Usage        []Usage       `json:"usage"`
	Always       string        `json:"always"`
}

const always = "Signed reports, records, running mandates, payouts and complaints never need a plan."

const live = `subscriptions WHERE workspace_id=$1 AND state IN ('TRIAL','PENDING','ACTIVE','PAST_DUE')`

// limit is the monthly limit of a feature for a workspace, or Unlimited.
func limit(c *core.C, workspace ids.ID, feature string) (int, error) {
	list, err := core.All[Gate](c, `feature_gates WHERE feature=$1 AND gated`, feature)
	if err != nil || len(list) == 0 {
		return Unlimited, err
	}
	n := list[0].FreeLimit
	var raw []byte
	ok, err := c.Scan([]any{&raw}, `SELECT p.limits FROM subscriptions s JOIN plans p ON p.id=s.plan_id WHERE s.workspace_id=$1 AND s.state IN ('TRIAL','ACTIVE','PAST_DUE') AND s.period_end+CASE WHEN s.state='TRIAL' OR s.cancel_at_end THEN interval '0' ELSE make_interval(days=>p.grace_days) END>$2`, workspace, c.Now())
	if err != nil || !ok {
		return n, err
	}
	limits := map[string]int{}
	if err = json.Unmarshal(raw, &limits); err != nil {
		return n, err
	}
	switch v, has := limits[feature]; {
	case !has:
		return n, nil
	case v == Unlimited:
		return Unlimited, nil
	default:
		return max(n, v), nil
	}
}

func month(t time.Time) string { return t.UTC().Format("2006-01") + "-01" }

// Meter counts the use of a feature once for each key, in the caller's
// transaction, and refuses it when the month's limit is reached.
func Meter(c *core.C, workspace ids.ID, feature, key string, amount int) error {
	n, err := c.Exec(`INSERT INTO usage_events(workspace_id,feature,event_key,amount,month) VALUES($1,$2,$3,$4,$5::date) ON CONFLICT DO NOTHING`, workspace, feature, key, amount, month(c.Now()))
	if err != nil || n == 0 {
		return err
	}
	var used int64
	if _, err = c.Scan([]any{&used}, `INSERT INTO usage_totals(workspace_id,feature,month,used) VALUES($1,$2,$3::date,$4) ON CONFLICT (workspace_id,feature,month) DO UPDATE SET used=usage_totals.used+EXCLUDED.used RETURNING used`, workspace, feature, month(c.Now()), amount); err != nil {
		return err
	}
	most, err := limit(c, workspace, feature)
	if err != nil || most == Unlimited || used <= int64(most) {
		return err
	}
	if most == 0 {
		return core.Refuse("PLAN_REQUIRED", "This feature needs a plan.")
	}
	return core.Refuse("QUOTA_REACHED", "This month's limit of the feature is used up.")
}

func (m *Module) standing(c *core.C) (Standing, error) {
	out := Standing{Usage: []Usage{}, Always: always}
	list, err := core.All[Subscription](c, live, c.P.Workspace)
	if err != nil {
		return out, err
	}
	if len(list) > 0 {
		out.Subscription = &list[0]
		p, err := core.One[Plan](c, "plan", `plans WHERE id=$1`, list[0].PlanID)
		if err != nil {
			return out, err
		}
		out.Plan = &p
		bills, err := core.All[Bill](c, `subscription_bills WHERE subscription_id=$1 AND state IN ('DUE','COLLECTING')`, list[0].ID)
		if err != nil {
			return out, err
		}
		if len(bills) > 0 {
			out.OpenBill = &bills[0]
		}
	}
	for _, f := range features {
		u := Usage{Feature: f}
		if u.Limit, err = limit(c, c.P.Workspace, f); err != nil {
			return out, err
		}
		u.Limited = u.Limit != Unlimited
		if _, err = c.Scan([]any{&u.Used}, `SELECT used FROM usage_totals WHERE workspace_id=$1 AND feature=$2 AND month=$3::date`, c.P.Workspace, f, month(c.Now())); err != nil {
			return out, err
		}
		out.Usage = append(out.Usage, u)
	}
	return out, nil
}

// offered limits plans to those on sale for the caller's workspace
// ($1 kind, $2 workspace, $3 now).
const offered = `state='CURRENT' AND enabled AND effective_on<=($3::timestamptz)::date AND (workspace_id IS NULL OR workspace_id=$2) AND (audience=$1 OR audience='INSTITUTION' AND $1='FIRM' AND EXISTS(SELECT FROM institutions i WHERE i.workspace_id=$2 AND i.state='APPROVED'))`

// Order starts a plan on the exact terms that were shown.
type Order struct {
	PlanID  ids.ID `json:"plan_id" schema:"required"`
	Version int64  `json:"version" schema:"required,min=1"`
}

func subscribe(c *core.C, in Order) (Standing, error) {
	p, err := core.One[Plan](c, "plan", `plans WHERE id=$4 AND `+offered, c.P.Kind, c.P.Workspace, c.Now(), in.PlanID)
	if err != nil {
		return Standing{}, err
	}
	if err = core.Expect(p.Version, in.Version); err != nil {
		return Standing{}, err
	}
	if _, err = c.Exec(`SELECT 1 FROM workspaces WHERE id=$1 FOR UPDATE`, c.P.Workspace); err != nil {
		return Standing{}, err
	}
	if has, err := c.Exists(live, c.P.Workspace); err != nil || has {
		return Standing{}, errors.Join(err, core.Refuse("ALREADY_SUBSCRIBED", "Cancel the current plan first."))
	}
	s := Subscription{Base: c.New("PENDING"), PlanID: p.ID, Code: p.Code, StartedBy: c.P.Account}
	tried, err := c.Exists(`subscriptions WHERE workspace_id=$1 AND code=$2 AND trialled`, c.P.Workspace, p.Code)
	if err != nil {
		return Standing{}, err
	}
	due := c.Now()
	if p.TrialDays > 0 && !tried {
		now := c.Now()
		end := now.AddDate(0, 0, p.TrialDays)
		s.State, s.Trialled, s.PeriodStart, s.PeriodEnd, due = "TRIAL", true, &now, &end, end
	}
	if s, err = core.Insert(c, "subscriptions", s); err != nil {
		return Standing{}, err
	}
	c.Audit("subscription.started", "subscription", s.ID, map[string]any{"plan": p.Code, "revision": p.Revision, "state": s.State})
	b, err := bill(c, s, p, due)
	return Standing{Subscription: &s, Plan: &p, OpenBill: &b, Usage: []Usage{}, Always: always}, err
}

func bill(c *core.C, s Subscription, p Plan, due time.Time) (Bill, error) {
	b := Bill{Base: core.Base{ID: ids.New(), WorkspaceID: s.WorkspaceID, State: "DUE"}, SubscriptionID: s.ID, PlanID: p.ID, AmountMinor: p.PriceMinor, Currency: p.Currency, Country: p.Country, DueAt: due}
	raw, err := json.Marshal(map[string]any{"bill": b.ID, "subscription": s.ID, "plan": p.ID, "revision": p.Revision, "amount_minor": b.AmountMinor, "currency": b.Currency, "months": p.Months, "tax_note": p.TaxNote})
	if err != nil {
		return b, err
	}
	b.Digest = security.SHA256Hex(raw)
	return core.Insert(c, "subscription_bills", b)
}

func (m *Module) terms(b Bill) professionalpay.Terms {
	return professionalpay.Terms{Charge: b.ID, Invoice: b.ID, Mandate: b.SubscriptionID, Agreement: b.Digest, Component: professionalpay.PlanComponent, Amount: b.AmountMinor, Currency: b.Currency, Country: b.Country, Digest: b.Digest, Expires: *b.ExpiresAt}
}

// Consent approves one exact bill.
type Consent struct {
	Digest string `json:"digest" schema:"required,min=64,max=64"`
}

// pay approves a bill and opens Payment's checkout for it. Repeating it
// returns the same checkout.
func (m *Module) pay(c *core.C, in Consent) (professionalpay.Checkout, error) {
	var b Bill
	err := c.InTx(func() (err error) {
		if b, err = core.Lock[Bill](c, "subscription_bills", "bill", c.ID("id")); err != nil {
			return err
		}
		if in.Digest != b.Digest {
			return core.Refuse("TERMS_CHANGED", "This is not the bill you were shown.")
		}
		if b.State == "COLLECTING" {
			return nil
		}
		if b.State != "DUE" {
			return core.Refuse("BILL_"+b.State, "The bill is not open.")
		}
		if b.ApprovedBy != nil {
			return nil
		}
		b, err = core.Update[Bill](c, "subscription_bills", b.ID, b.Version, core.Set{"approved_by": c.P.Account, "approved_at": c.Now(), "payer_email": c.P.Email, "expires_at": c.Now().AddDate(0, 0, 30).Truncate(time.Second)})
		c.Audit("subscription_bill.approved", "subscription_bill", b.ID, map[string]any{"digest": b.Digest, "amount_minor": b.AmountMinor})
		return err
	})
	if err != nil {
		return professionalpay.Checkout{}, err
	}
	by, err := m.Finance.Payer(c, *b.ApprovedBy, b.WorkspaceID, b.PayerEmail, b.Currency)
	if err != nil {
		return professionalpay.Checkout{}, err
	}
	out, err := professionalpay.Start(c, c.E.Payment, m.terms(b), by, c.Now())
	if err != nil {
		return out, err
	}
	return out, c.InTx(func() error {
		b, err := core.One[Bill](c, "bill", `subscription_bills WHERE id=$1 FOR UPDATE`, b.ID)
		if err != nil || b.State != "DUE" {
			return err
		}
		_, err = core.Transition[Bill](c, "subscription_bills", b.Base, "COLLECTING", core.Set{"intent_id": out.Intent, "checked_at": c.Now()})
		return err
	})
}

// settle reads a collection from Payment. Only Payment's confirmation makes
// a period paid, and a refund or reversal ends it.
func (m *Module) settle(c *core.C, id ids.ID) (Bill, error) {
	b, err := core.One[Bill](c, "bill", `subscription_bills WHERE id=$1`, id)
	if err != nil || b.State != "COLLECTING" && b.State != "PAID" {
		return b, err
	}
	by, err := m.Finance.Payer(c, *b.ApprovedBy, b.WorkspaceID, b.PayerEmail, b.Currency)
	if err != nil {
		return b, err
	}
	r, err := professionalpay.Sync(c, c.E.Payment, m.terms(b), by, c.Now())
	if err != nil {
		return b, err
	}
	err = c.InTx(func() error {
		s, err := core.One[Subscription](c, "subscription", `subscriptions WHERE id=$1 FOR UPDATE`, b.SubscriptionID)
		if err != nil {
			return err
		}
		if b, err = core.One[Bill](c, "bill", `subscription_bills WHERE id=$1 FOR UPDATE`, b.ID); err != nil {
			return err
		}
		p, err := core.One[Plan](c, "plan", `plans WHERE id=$1`, b.PlanID)
		if err != nil {
			return err
		}
		back := r.Refunded+r.Reversed > 0
		switch {
		case b.State == "COLLECTING" && r.Failed():
			if b, err = core.Transition[Bill](c, "subscription_bills", b.Base, "FAILED", core.Set{"checked_at": c.Now()}); err != nil {
				return err
			}
			if _, err = bill(c, s, p, b.DueAt); err != nil { // a new collection needs a new approval
				return err
			}
			return tell(c, s, "A plan payment failed", "failed:"+b.ID.String())
		case b.State == "COLLECTING" && !r.Allocation.IsZero() && !back:
			from := c.Now()
			if s.State != "PENDING" && s.PeriodEnd != nil {
				from = *s.PeriodEnd
			}
			end := from.AddDate(0, p.Months, 0)
			if b, err = core.Transition[Bill](c, "subscription_bills", b.Base, "PAID", core.Set{"allocation_id": r.Allocation, "paid_at": c.Now(), "period_start": from, "period_end": end, "checked_at": c.Now()}); err != nil {
				return err
			}
			set := core.Set{"plan_id": p.ID, "period_start": from, "period_end": end}
			if s.State == "ACTIVE" {
				_, err = core.Update[Subscription](c, "subscriptions", s.ID, s.Version, set)
			} else {
				_, err = core.Transition[Subscription](c, "subscriptions", s.Base, "ACTIVE", set)
			}
			c.Audit("subscription.paid", "subscription", s.ID, map[string]any{"bill_id": b.ID, "period_end": end})
			return err
		case b.State == "PAID" && back:
			if b, err = core.Transition[Bill](c, "subscription_bills", b.Base, "REVERSED", core.Set{"checked_at": c.Now()}); err != nil {
				return err
			}
			if s.State == "ACTIVE" && s.PeriodEnd.Equal(*b.PeriodEnd) {
				if _, err = c.Exec(`UPDATE subscription_bills SET state='VOID',version=version+1,updated_at=now() WHERE subscription_id=$1 AND state='DUE'`, s.ID); err != nil {
					return err
				}
				_, err = core.Transition[Subscription](c, "subscriptions", s.Base, "CANCELLED", core.Set{"period_end": c.Now(), "reason": "PAYMENT_RETURNED"})
			}
			return errors.Join(err, tell(c, s, "A plan payment was returned", "returned:"+b.ID.String()))
		}
		b, err = core.Update[Bill](c, "subscription_bills", b.ID, b.Version, core.Set{"checked_at": c.Now()})
		return err
	})
	return b, err
}

func tell(c *core.C, s Subscription, title, key string) error {
	return c.Notify(core.Notice{Kind: "SUBSCRIPTION", Account: s.StartedBy, Workspace: s.WorkspaceID, Title: title, Message: "Open the app for details.", LinkType: "subscription", Link: s.ID, Dedupe: "subscription:" + key})
}

// Stop ends a plan.
type Stop struct {
	Version int64  `json:"version" schema:"required,min=1"`
	Resume  bool   `json:"resume"`
	Reason  string `json:"reason" schema:"max=500"`
}

// cancel stops the next renewal. The paid period runs to its end.
func cancel(c *core.C, in Stop) (Subscription, error) {
	s, err := core.One[Subscription](c, "subscription", live+` FOR UPDATE`, c.P.Workspace)
	if err != nil {
		return s, err
	}
	if err = core.Expect(s.Version, in.Version); err != nil {
		return s, err
	}
	if in.Resume {
		if !s.CancelAtEnd {
			return s, core.Refuse("NOT_CANCELLED", "The plan is not cancelled.")
		}
		c.Audit("subscription.resumed", "subscription", s.ID, nil)
		return core.Update[Subscription](c, "subscriptions", s.ID, s.Version, core.Set{"cancel_at_end": false, "reason": ""})
	}
	if busy, err := c.Exists(`subscription_bills WHERE subscription_id=$1 AND state='COLLECTING'`, s.ID); err != nil || busy {
		return s, errors.Join(err, core.Refuse("PAYMENT_IN_PROGRESS", "Payment has not decided the open collection yet."))
	}
	if _, err = c.Exec(`UPDATE subscription_bills SET state='VOID',version=version+1,updated_at=now() WHERE subscription_id=$1 AND state='DUE'`, s.ID); err != nil {
		return s, err
	}
	c.Audit("subscription.cancelled", "subscription", s.ID, map[string]any{"reason": in.Reason})
	if s.State == "ACTIVE" || s.State == "TRIAL" {
		return core.Update[Subscription](c, "subscriptions", s.ID, s.Version, core.Set{"cancel_at_end": true, "reason": in.Reason})
	}
	return core.Transition[Subscription](c, "subscriptions", s.Base, "CANCELLED", core.Set{"reason": in.Reason})
}

type key struct {
	ID ids.ID `json:"id"`
}

// Sweep reads open collections, writes renewal bills and ends periods.
func (m *Module) Sweep(c *core.C) error {
	var failed []error
	if c.E.Payment != nil {
		open, err := core.All[key](c, `subscription_bills WHERE state='COLLECTING' AND checked_at<$1::timestamptz-interval '2 minutes' OR state='PAID' AND period_end>$1 AND checked_at<$1::timestamptz-interval '1 day' ORDER BY checked_at LIMIT 100`, c.Now())
		if err != nil {
			return err
		}
		for _, k := range open {
			if _, err = m.settle(c, k.ID); err != nil {
				_, late := c.Exec(`UPDATE subscription_bills SET checked_at=$2,version=version+1,updated_at=now() WHERE id=$1`, k.ID, c.Now())
				failed = append(failed, err, late)
			}
		}
	}
	due, err := core.All[key](c, `(SELECT s.id FROM subscriptions s WHERE s.state='ACTIVE' AND s.period_end<$1::timestamptz+interval '7 days' OR s.state IN ('TRIAL','PAST_DUE') AND s.period_end<=$1 OR s.state='PENDING' AND s.created_at<$1::timestamptz-interval '14 days' ORDER BY s.id LIMIT 500) q`, c.Now())
	if err != nil {
		return err
	}
	for _, k := range due {
		failed = append(failed, c.InTx(func() error { return advance(c, k.ID) }))
	}
	return errors.Join(failed...)
}

func advance(c *core.C, id ids.ID) error {
	list, err := core.All[Subscription](c, `subscriptions WHERE id=$1 AND state IN ('TRIAL','PENDING','ACTIVE','PAST_DUE') FOR UPDATE SKIP LOCKED`, id)
	if err != nil || len(list) == 0 {
		return err
	}
	s := list[0]
	collecting, err := c.Exists(`subscription_bills WHERE subscription_id=$1 AND state='COLLECTING'`, s.ID)
	if err != nil {
		return err
	}
	p, err := core.One[Plan](c, "plan", `plans WHERE id=$1`, s.PlanID)
	if err != nil {
		return err
	}
	over := s.PeriodEnd != nil && !s.PeriodEnd.After(c.Now())
	end := func(to, title string) error {
		if collecting { // Payment decides first
			return nil
		}
		if _, err := c.Exec(`UPDATE subscription_bills SET state='VOID',version=version+1,updated_at=now() WHERE subscription_id=$1 AND state='DUE'`, s.ID); err != nil {
			return err
		}
		if _, err := core.Transition[Subscription](c, "subscriptions", s.Base, to, nil); err != nil {
			return err
		}
		c.Audit("subscription.ended", "subscription", s.ID, map[string]any{"state": to})
		return tell(c, s, title, "ended:"+s.ID.String())
	}
	switch {
	case s.State == "PENDING":
		return end("EXPIRED", "Your plan order was not paid")
	case s.State == "TRIAL" && over && s.CancelAtEnd, s.State == "ACTIVE" && over && s.CancelAtEnd:
		return end("CANCELLED", "Your plan has ended")
	case s.State == "TRIAL" && over:
		return end("EXPIRED", "Your trial has ended")
	case s.State == "PAST_DUE" && !s.PeriodEnd.AddDate(0, 0, p.GraceDays).After(c.Now()):
		return end("EXPIRED", "Your plan has ended")
	case s.State == "PAST_DUE" || s.State == "TRIAL" || s.CancelAtEnd:
		return nil
	}
	if over {
		if s, err = core.Transition[Subscription](c, "subscriptions", s.Base, "PAST_DUE", nil); err != nil {
			return err
		}
	}
	if has, err := c.Exists(`subscription_bills WHERE subscription_id=$1 AND state IN ('DUE','COLLECTING')`, s.ID); err != nil || has {
		return err
	}
	next, err := core.All[Plan](c, `plans WHERE code=$1 AND state='CURRENT' AND moves_existing_on<=$2::timestamptz AND id<>$3`, s.Code, *s.PeriodEnd, p.ID)
	if err != nil {
		return err
	}
	if len(next) > 0 {
		p = next[0]
	}
	b, err := bill(c, s, p, *s.PeriodEnd)
	if err != nil {
		return err
	}
	return tell(c, s, "Your plan can be renewed", "renew:"+b.ID.String())
}
