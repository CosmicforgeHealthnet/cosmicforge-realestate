package enterprise

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// candidate is one professional under one agreement.
type candidate struct {
	agreement Agreement
	price     Price
	lead      ids.ID
	load      int
}

func (r Row) work(currency string) engagements.Work {
	w := engagements.Work{Service: r.Service, Jurisdiction: r.Region, PropertyLabel: r.Data.PropertyLabel, Purpose: r.Data.Purpose, Scope: r.Data.Scope, Currency: currency, PartyRole: r.Data.PartyRole, AuthorityReference: r.Data.AuthorityReference}
	if id, err := ids.Parse(r.Data.PropertyRef); err == nil {
		w.PropertyRef = &id
	}
	return w
}

// candidates lists who may take a row, best first, or says why nobody can.
// want limits the search to one person's choice.
func (m *Module) candidates(c *core.C, r Row, x Portfolio, want *Assign) ([]candidate, string, error) {
	list, err := current(c, r.WorkspaceID, x.Currency)
	if err != nil {
		return nil, "", err
	}
	why := "NO_AGREED_PRICE"
	var found []candidate
	for _, a := range list {
		p, ok := a.price(r.Service, r.Region)
		if !ok || want != nil && want.AgreementID != a.ID || want == nil && slices.Contains(r.Refused, a.ProviderID) {
			continue
		}
		if r.DueOn != nil && c.Now().AddDate(0, 0, p.Days).Truncate(24*time.Hour).After(*r.DueOn) {
			why = "DEADLINE_UNREACHABLE"
			continue
		}
		var ready bool
		var open int
		if _, err = c.Scan([]any{&ready, &open}, `SELECT EXISTS(SELECT FROM workspaces w LEFT JOIN firms f ON f.id=w.firm_id WHERE w.id=$1 AND w.state='ACTIVE' AND (w.kind='PERSONAL' OR f.state='VERIFIED' AND (f.expires_at IS NULL OR f.expires_at>$3))),(SELECT count(*)::int FROM batch_rows WHERE agreement_id=$2 AND state IN ('ASSIGNED','ACCEPTED'))`, a.ProviderID, a.ID, c.Now()); err != nil {
			return nil, "", err
		}
		if !ready {
			why = "PRACTICE_NOT_VERIFIED"
			continue
		}
		if open >= a.MaxOpen {
			why = "NO_CAPACITY"
			continue
		}
		people, err := core.All[struct {
			LeadID ids.ID `json:"lead_id"`
			Load   int    `json:"load"`
		}](c, `(SELECT s.account_id AS lead_id,(SELECT count(*)::int FROM mandates d WHERE d.lead_id=s.account_id AND d.state IN ('PENDING','ACTIVE','PAUSED')) AS load FROM workspace_memberships s WHERE s.workspace_id=$1 AND s.state='ACTIVE' AND (s.expires_at IS NULL OR s.expires_at>$4)
			AND EXISTS(SELECT FROM offerings o WHERE o.workspace_id=$1 AND o.service=$2 AND o.state='PUBLISHED' AND o.accepting AND s.account_id=ANY(o.practitioner_ids) AND EXISTS(SELECT FROM unnest(o.jurisdictions) j WHERE j=$3 OR length(j)=2 AND left($3,3)=j||'-'))
			AND NOT EXISTS(SELECT FROM leave_requests l WHERE l.workspace_id=$1 AND l.account_id=s.account_id AND l.state='APPROVED' AND ($4::timestamptz)::date BETWEEN l.starts_on AND l.ends_on)) q ORDER BY load,lead_id LIMIT 50`, a.ProviderID, r.Service, r.Region, c.Now())
		if err != nil {
			return nil, "", err
		}
		if why == "NO_AGREED_PRICE" {
			why = "NOBODY_AVAILABLE"
		}
		for _, k := range people {
			if want == nil || want.LeadID == k.LeadID {
				found = append(found, candidate{a, p, k.LeadID, k.Load})
			}
		}
	}
	slices.SortStableFunc(found, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(a.load, b.load), cmp.Compare(a.price.AmountMinor, b.price.AmountMinor), cmp.Compare(a.lead.String(), b.lead.String()))
	})
	w := r.work(x.Currency)
	for i, k := range found {
		e, err := credentials.Eligible(c, k.lead, r.Service, r.Region, false)
		if err != nil {
			return nil, "", err
		}
		if e.Err() != nil {
			why = "NOBODY_QUALIFIED"
			continue
		}
		hindered, err := engagements.Hindered(c, w, k.agreement.ProviderID, k.lead)
		if err != nil {
			return nil, "", err
		}
		if hindered {
			why = "CONFLICT_OF_INTEREST"
			continue
		}
		return found[i : i+1], "", nil
	}
	return nil, why, nil
}

// place turns a row into a mandate that waits for the professional.
func (m *Module) place(c *core.C, r Row, b Batch, x Portfolio, k candidate, by string) (Row, error) {
	// Assignments under one agreement take turns, so its limit holds.
	if _, err := core.One[Agreement](c, "agreement", `standing_agreements WHERE id=$1 AND state='ACTIVE' FOR UPDATE`, k.agreement.ID); err != nil {
		return r, err
	}
	var open int
	if _, err := c.Scan([]any{&open}, `SELECT count(*)::int FROM batch_rows WHERE agreement_id=$1 AND state IN ('ASSIGNED','ACCEPTED')`, k.agreement.ID); err != nil {
		return r, err
	}
	if open >= k.agreement.MaxOpen {
		return r, core.Refuse("NO_CAPACITY", "The practice has as much open work as was agreed.")
	}
	cost := k.price.AmountMinor + k.price.ExpensesMinor
	if err := reserve(c, x.ID, cost-r.PriceMinor); err != nil {
		return r, err
	}
	var name string
	if _, err := c.Scan([]any{&name}, `SELECT name FROM workspaces WHERE id=$1`, r.WorkspaceID); err != nil {
		return r, err
	}
	w := r.work(x.Currency)
	w.Deliverables = k.price.Deliverables
	w.Deadline = core.Date(r.DueOn.Format(time.DateOnly))
	v, err := m.Engagements.Commission(c, engagements.Order{
		Award:     engagements.Award{Work: w, Party: client(r.WorkspaceID, *b.ApprovedBy), Name: name, Workspace: k.agreement.ProviderID, Lead: k.lead, Origin: ids.New(), Amount: k.price.AmountMinor, Expenses: k.price.ExpensesMinor},
		Agreement: k.agreement.Digest, SignedBy: *k.agreement.SignedBy, ApprovedBy: b.ApprovedBy.String(), Reliance: k.agreement.Reliance, Terms: k.agreement.Terms, EndsOn: r.DueOn.AddDate(0, 0, 60)})
	if err != nil {
		return r, err
	}
	if r, err = core.Transition[Row](c, "batch_rows", r.Base, "ASSIGNED", core.Set{"agreement_id": k.agreement.ID, "provider_id": k.agreement.ProviderID, "lead_id": k.lead, "mandate_id": v.ID, "price_minor": cost, "assigned_by": by, "reason": ""}); err != nil {
		return r, err
	}
	return r, tellRow(c, r, "row.assigned")
}

func tellRow(c *core.C, r Row, kind string) error {
	return enqueue(c, r.WorkspaceID, r.PortfolioID, kind, map[string]any{"row_id": r.ID, "row_key": r.RowKey, "batch_id": r.BatchID, "external_ref": r.ExternalRef, "state": r.State})
}

// runnable are queued rows that may be worked on: the institution is live
// and the batch is running and not on hold. Each institution gets its turn.
const runnable = `(SELECT q.id,row_number() OVER (PARTITION BY b.workspace_id ORDER BY b.approved_at,q.line) AS turn FROM batches b JOIN institutions i ON i.workspace_id=b.workspace_id AND i.state='APPROVED' JOIN workspaces w ON w.id=b.workspace_id AND w.state='ACTIVE' JOIN firms f ON f.id=w.firm_id AND f.state='VERIFIED' AND (f.expires_at IS NULL OR f.expires_at>$1)
	CROSS JOIN LATERAL (SELECT r.id,r.line FROM batch_rows r WHERE r.batch_id=b.id AND r.state='QUEUED' AND r.next_attempt_at<=$1 ORDER BY r.line LIMIT 200) q WHERE b.state='RUNNING' AND NOT b.held) x ORDER BY turn,id LIMIT 200`

type key struct {
	ID ids.ID `json:"id"`
}

// Sweep assigns queued rows and follows the mandates of assigned ones. Each
// row has its own transaction, so one bad row never stops the others.
func (m *Module) Sweep(c *core.C) error {
	queue, err := core.All[key](c, runnable, c.Now())
	if err != nil {
		return err
	}
	for _, k := range queue {
		if err = c.InTx(func() error { return m.allocate(c, k.ID) }); err != nil {
			code := problem(err)
			if err = c.InTx(func() error { return delay(c, k.ID, code) }); err != nil {
				return err
			}
		}
	}
	moving, err := core.All[key](c, `(SELECT r.id FROM batch_rows r JOIN mandates v ON v.id=r.mandate_id WHERE r.state='ASSIGNED' AND v.state<>'PENDING' OR r.state='ACCEPTED' AND (v.state NOT IN ('ACTIVE','PAUSED') OR EXISTS(SELECT FROM reports p WHERE p.mandate_id=v.id AND p.delivered_at IS NOT NULL AND p.state='SIGNED')) OR r.state='DELIVERED' AND v.state NOT IN ('ACTIVE','PAUSED') LIMIT 500) q`)
	if err != nil {
		return err
	}
	for _, k := range moving {
		if err = c.InTx(func() error { return m.follow(c, k.ID) }); err != nil {
			return err
		}
	}
	return c.InTx(func() error {
		_, err := c.Exec(`DELETE FROM client_usage WHERE minute<$1::timestamptz-interval '2 days'`, c.Now())
		return err
	})
}

func (m *Module) allocate(c *core.C, id ids.ID) error {
	list, err := core.All[Row](c, `batch_rows WHERE id=$1 AND state='QUEUED' FOR UPDATE SKIP LOCKED`, id)
	if err != nil || len(list) == 0 {
		return err
	}
	r := list[0]
	// The authority to go on is read again for every row.
	b, err := core.One[Batch](c, "batch", `batches WHERE id=$1 FOR SHARE`, r.BatchID)
	if err != nil || b.State != "RUNNING" || b.Held {
		return err
	}
	if ok, err := c.Exists(standing, r.WorkspaceID, c.Now()); err != nil || !ok {
		return err
	}
	x, err := core.One[Portfolio](c, "portfolio", `portfolios WHERE id=$1`, r.PortfolioID)
	if err != nil {
		return err
	}
	found, why, err := m.candidates(c, r, x, nil)
	if err != nil {
		return err
	}
	if len(found) > 0 {
		_, err = m.place(c, r, b, x, found[0], "RULES")
		return err
	}
	if why == "NO_CAPACITY" { // work that ends makes room
		_, err = core.Update[Row](c, "batch_rows", r.ID, r.Version, core.Set{"reason": why, "next_attempt_at": c.Now().Add(time.Hour)})
		return err
	}
	return unallocated(c, r, why)
}

func unallocated(c *core.C, r Row, why string) error {
	r, err := core.Transition[Row](c, "batch_rows", r.Base, "UNALLOCATED", core.Set{"reason": why})
	if err != nil {
		return err
	}
	return tellRow(c, r, "row.unallocated")
}

// delay tries a failed row again later, five times.
func delay(c *core.C, id ids.ID, code string) error {
	r, err := core.One[Row](c, "row", `batch_rows WHERE id=$1 FOR UPDATE`, id)
	if err != nil || r.State != "QUEUED" {
		return err
	}
	if r.Attempts++; r.Attempts >= 5 {
		return unallocated(c, r, code)
	}
	_, err = core.Update[Row](c, "batch_rows", r.ID, r.Version, core.Set{"attempts": r.Attempts, "reason": code, "next_attempt_at": c.Now().Add(time.Duration(1<<r.Attempts) * time.Minute)})
	return err
}

// follow moves a row after its mandate.
func (m *Module) follow(c *core.C, id ids.ID) error {
	list, err := core.All[Row](c, `batch_rows WHERE id=$1 AND state IN ('ASSIGNED','ACCEPTED','DELIVERED') FOR UPDATE SKIP LOCKED`, id)
	if err != nil || len(list) == 0 {
		return err
	}
	r := list[0]
	v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, *r.MandateID)
	if err != nil {
		return err
	}
	signed := v.ProviderAcceptedAt != nil
	if r.State == "ASSIGNED" && !signed {
		if v.State == "PENDING" {
			return nil
		}
		// Refused or unanswered: another practice gets the row.
		r, err = core.Transition[Row](c, "batch_rows", r.Base, "QUEUED", core.Set{"refused": append(r.Refused, v.WorkspaceID), "mandate_id": nil, "provider_id": nil, "lead_id": nil, "agreement_id": nil, "next_attempt_at": c.Now(), "reason": "REFUSED"})
		return err
	}
	if r.State == "ASSIGNED" {
		if r, err = core.Transition[Row](c, "batch_rows", r.Base, "ACCEPTED", nil); err != nil {
			return err
		}
		if err = tellRow(c, r, "row.accepted"); err != nil {
			return err
		}
	}
	done, err := core.All[key](c, `reports WHERE mandate_id=$1 AND delivered_at IS NOT NULL AND state='SIGNED' ORDER BY delivered_at DESC LIMIT 1`, v.ID)
	if err != nil {
		return err
	}
	if r.State == "ACCEPTED" && len(done) > 0 {
		if r, err = core.Transition[Row](c, "batch_rows", r.Base, "DELIVERED", core.Set{"report_id": done[0].ID, "done_at": c.Now()}); err != nil {
			return err
		}
		if err = tellRow(c, r, "row.delivered"); err != nil {
			return err
		}
	}
	switch v.State {
	case "ACTIVE", "PAUSED", "PENDING":
		return nil
	}
	to, kind, set := "ENDED", "row.ended", core.Set{"reason": v.EndReason}
	if v.CompletedAt != nil {
		if to, kind, set = "COMPLETED", "row.completed", (core.Set{}); r.DoneAt == nil {
			set["done_at"] = c.Now()
		}
	} else {
		// Only what was charged stays committed.
		var charged int64
		if _, err = c.Scan([]any{&charged}, `SELECT coalesce(sum(amount_minor),0)::bigint FROM charges WHERE mandate_id=$1 AND state NOT IN ('DECLINED','CANCELLED','FAILED')`, v.ID); err != nil {
			return err
		}
		charged = min(charged, r.PriceMinor)
		if err = reserve(c, r.PortfolioID, charged-r.PriceMinor); err != nil {
			return err
		}
		set["price_minor"] = charged
	}
	if r, err = core.Transition[Row](c, "batch_rows", r.Base, to, set); err != nil {
		return err
	}
	b, err := core.One[Batch](c, "batch", `batches WHERE id=$1 FOR UPDATE`, r.BatchID)
	if err != nil {
		return err
	}
	_, err = m.finish(c, b)
	return errors.Join(err, tellRow(c, r, kind))
}
