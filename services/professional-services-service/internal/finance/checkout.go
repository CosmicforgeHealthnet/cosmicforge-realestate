package finance

import (
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalpay"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A firm that commissions work, a learner and a subscriber are users of this
// service, so this service is also the payer's side of their payments. It
// takes the same steps as any other payer's service and holds no money.

// paying names who pays for a party of this service: the professional or, for
// a firm, the company.
func paying(c *core.C, p engagements.Party) (professionalpay.Payer, owner, error) {
	h := holder("PERSONAL", p.ID, nil)
	if !p.Org.IsZero() {
		var firm ids.ID
		if ok, err := c.Scan([]any{&firm}, `SELECT firm_id FROM workspaces WHERE id=$1 AND firm_id IS NOT NULL`, p.Org); err != nil || !ok {
			return professionalpay.Payer{}, h, errors.Join(err, core.Missing("workspace"))
		}
		h = holder("FIRM", ids.Nil, &firm)
	}
	return professionalpay.Payer{Domain: platform.DomainProfessionalServices, Account: h.holder, Type: h.role, Email: c.P.Email}, h, nil
}

// Pay starts the collection of one charge the caller's side approved.
func (m *Module) Pay(c *core.C, p engagements.Party, id ids.ID) (professionalpay.Checkout, error) {
	if _, err := m.entitle(c, p, id); err != nil {
		return professionalpay.Checkout{}, err
	}
	var t professionalpay.Terms
	if err := c.InTx(func() (err error) { t, err = m.collect(c, p, id); return err }); err != nil {
		return professionalpay.Checkout{}, err
	}
	by, h, err := paying(c, p)
	if err != nil {
		return professionalpay.Checkout{}, err
	}
	w, err := m.wallet(c, h, t.Currency)
	if err != nil {
		return professionalpay.Checkout{}, err
	}
	by.Wallet = w.Wallet
	out, err := professionalpay.Start(c, c.E.Payment, t, by, c.Now())
	if err != nil {
		return out, err
	}
	return out, c.InTx(func() error {
		_, err := m.record(c, p, id, Report{IntentID: out.Intent, Outcome: "PENDING"}, confirmed{})
		return err
	})
}

// Settle reads the collection of a charge and, once Payment confirms the
// money, allocates the professional's share.
func (m *Module) Settle(c *core.C, p engagements.Party, id ids.ID) (Charge, error) {
	x, v, err := party(c, p, id)
	if err != nil || x.State != "COLLECTING" && x.State != "UNKNOWN" {
		return x, err
	}
	t, err := m.exact(c, x, v)
	if err != nil {
		return x, err
	}
	by, _, err := paying(c, p)
	if err != nil {
		return x, err
	}
	r, err := professionalpay.Sync(c, c.E.Payment, t, by, c.Now())
	if err != nil {
		return x, err
	}
	in, k := Report{IntentID: r.Intent, Outcome: "PENDING"}, confirmed{}
	switch {
	case !r.Allocation.IsZero():
		in.AllocationID, in.Outcome = &r.Allocation, "ALLOCATED"
		if k, err = m.confirm(c, p, id, in); err != nil {
			return x, err
		}
	case r.Failed():
		in.Outcome = "FAILED"
	}
	err = c.InTx(func() (err error) { x, err = m.record(c, p, id, in, k); return err })
	return x, err
}

// settleOwn finishes collections whose payer closed the app after paying.
func (m *Module) settleOwn(c *core.C) error {
	if c.E.Payment == nil {
		return nil
	}
	list, err := core.All[Charge](c, `charges WHERE state IN ('COLLECTING','UNKNOWN') AND intent_id IS NOT NULL AND checked_at<$1::timestamptz-interval '2 minutes' AND mandate_id IN (SELECT id FROM mandates WHERE party_domain='professional-services') ORDER BY checked_at LIMIT 50`, c.Now())
	if err != nil {
		return err
	}
	var failed []error
	for _, x := range list {
		v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, x.MandateID)
		if err != nil {
			return err
		}
		p := engagements.Party{Domain: platform.DomainProfessionalServices, ID: *v.PartyID}
		if v.PartyOrg != nil {
			p.Org = *v.PartyOrg
		}
		if _, err = m.Settle(c, p, x.ID); err != nil {
			_, late := c.Exec(`UPDATE charges SET checked_at=$2,version=version+1,updated_at=now() WHERE id=$1`, x.ID, c.Now())
			failed = append(failed, err, late)
		}
	}
	return errors.Join(failed...)
}

func (m *Module) commissionPay(c *core.C, _ core.None) (professionalpay.Checkout, error) {
	p, err := engagements.FromFirm(c)
	if err != nil {
		return professionalpay.Checkout{}, err
	}
	return m.Pay(c, p, c.ID("id"))
}

func (m *Module) commissionSettle(c *core.C, _ core.None) (Charge, error) {
	p, err := engagements.FromFirm(c)
	if err != nil {
		return Charge{}, err
	}
	return m.Settle(c, p, c.ID("id"))
}

// Fee is a price somebody accepted in this service, such as a training place.
type Fee struct {
	Label     string
	Component string
	Due       time.Time
	IssuedBy  ids.ID
	Approved  string // who accepted the price
}

// Bill issues the invoice of a price that was accepted as published. The
// acceptance is the approval of the one charge; collecting it is a new step.
func (m *Module) Bill(c *core.C, v engagements.Mandate, f Fee) (Charge, error) {
	n, err := number(c, v.WorkspaceID, "INV")
	if err != nil {
		return Charge{}, err
	}
	now := c.Now()
	i := Invoice{Base: core.Base{ID: ids.New(), WorkspaceID: v.WorkspaceID, State: "DRAFT"}, MandateID: v.ID, ClientID: v.ClientID, Currency: v.Currency, FeeMinor: v.FeeMinor, TotalMinor: v.FeeMinor, CreatedBy: f.IssuedBy,
		Lines: []Line{{Description: f.Label, Component: f.Component, AmountMinor: v.FeeMinor}}, Instalments: []Instalment{{Label: "Full amount", AmountMinor: v.FeeMinor, DueOn: core.Date(f.Due.Format(time.DateOnly))}}}
	if i, err = core.Insert(c, "invoices", i); err != nil {
		return Charge{}, err
	}
	sum := digest(map[string]any{"invoice": i.ID, "number": n, "mandate": v.ID, "terms": v.TermsDigest, "lines": i.Lines, "instalments": i.Instalments, "currency": i.Currency, "total_minor": i.TotalMinor, "tax_minor": i.TaxMinor})
	if i, err = core.Transition[Invoice](c, "invoices", i.Base, "ISSUED", core.Set{"number": n, "digest": sum, "issued_by": f.IssuedBy, "issued_at": now}); err != nil {
		return Charge{}, err
	}
	x, err := m.charge(c, i, 1, f.Label, f.Component, i.TotalMinor, f.Due)
	if err != nil {
		return x, err
	}
	if x, err = core.Transition[Charge](c, "charges", x.Base, "APPROVED", core.Set{"approved_by": f.Approved, "approved_at": now}); err != nil {
		return x, err
	}
	c.Audit("invoice.issued", "invoice", i.ID, map[string]any{"number": n, "digest": sum, "total_minor": i.TotalMinor, "currency": i.Currency})
	return x, errors.Join(i.changed(c), moved(c, x))
}

// Drop ends a charge of a party that no longer wants the work. An unpaid
// charge is cancelled. Money that was or may be collected is disputed, so it
// cannot be paid out while Payment decides the refund.
func (m *Module) Drop(c *core.C, id ids.ID, reason string) (x Charge, refund bool, err error) {
	if x, err = core.One[Charge](c, "charge", `charges WHERE id=$1 FOR UPDATE`, id); err != nil {
		return x, false, err
	}
	switch x.State {
	case "CANCELLED", "FAILED":
		return x, false, nil
	case "PROPOSED", "APPROVED", "DECLINED":
		if x, err = core.Transition[Charge](c, "charges", x.Base, "CANCELLED", core.Set{"reason": reason}); err != nil {
			return x, false, err
		}
		if err = moved(c, x); err != nil {
			return x, false, err
		}
		i, err := core.One[Invoice](c, "invoice", `invoices i WHERE id=$1 AND state='ISSUED' AND NOT EXISTS(SELECT 1 FROM charges x WHERE x.invoice_id=i.id AND x.state<>'CANCELLED') FOR UPDATE`, x.InvoiceID)
		if core.Code(err) == "INVOICE_NOT_FOUND" {
			return x, false, nil
		}
		if err == nil {
			if i, err = core.Transition[Invoice](c, "invoices", i.Base, "VOID", core.Set{"reason": reason}); err == nil {
				err = i.changed(c)
			}
		}
		return x, false, err
	}
	if x.DisputedAt == nil {
		if _, err = c.Exec(`UPDATE payouts SET state='REJECTED',reason='The client disputes the charge.',version=version+1,updated_at=now() WHERE charge_id=$1 AND state IN ('REQUESTED','APPROVED')`, x.ID); err != nil {
			return x, true, err
		}
		if x, err = core.Update[Charge](c, "charges", x.ID, x.Version, core.Set{"disputed_at": c.Now(), "dispute": reason}); err != nil {
			return x, true, err
		}
		c.Audit("charge.disputed", "charge", x.ID, map[string]any{"open": true, "by": "cancellation"})
	}
	return x, true, m.tell(c, x, "A cancelled booking may need a refund", "cancelled")
}

// Payer names the acting workspace as a payer with its own wallet.
func (m *Module) Payer(c *core.C, account, workspace ids.ID, email, currency string) (professionalpay.Payer, error) {
	var kind string
	var firm *ids.ID
	if ok, err := c.Scan([]any{&kind, &firm}, `SELECT kind,firm_id FROM workspaces WHERE id=$1`, workspace); err != nil || !ok {
		return professionalpay.Payer{}, errors.Join(err, core.Missing("workspace"))
	}
	p := engagements.Party{Domain: platform.DomainProfessionalServices, ID: account}
	if kind == "FIRM" {
		p.Org = workspace
	}
	by, h, err := paying(c, p)
	if err != nil {
		return by, err
	}
	w, err := m.wallet(c, h, currency)
	by.Wallet, by.Email = w.Wallet, email
	return by, err
}

// Collection is a started payment as its payer's service must finish it.
type Collection struct {
	professionalpay.Terms
	State       string     `json:"state"`
	Party       ids.ID     `json:"party_id"`
	PartyOrg    *ids.ID    `json:"party_org"`
	PartyDomain string     `json:"party_domain"`
	Intent      *ids.ID    `json:"intent_id"`
	Allocation  *ids.ID    `json:"allocation_id"`
	Checked     *time.Time `json:"checked_at"`
}

func (m *Module) collection(c *core.C, x Charge, v engagements.Mandate) (Collection, error) {
	if x.AuthorityUntil == nil || v.PartyID == nil {
		return Collection{}, core.Refuse("CHARGE_NOT_COLLECTING", "No payment was started for this charge.")
	}
	t, err := m.exact(c, x, v)
	return Collection{Terms: t, State: x.State, Party: *v.PartyID, PartyOrg: v.PartyOrg, PartyDomain: v.PartyDomain, Intent: x.IntentID, Allocation: x.AllocationID, Checked: x.CheckedAt}, err
}

func (m *Module) oneCollection(c *core.C, p engagements.Party) (Collection, error) {
	x, v, err := party(c, p, c.ID("id"))
	if err != nil {
		return Collection{}, err
	}
	return m.collection(c, x, v)
}

// openCollections tells a payer's service which payments of its own users
// it still has to finish, least recently checked first.
func (m *Module) openCollections(c *core.C) (core.Page[Collection], error) {
	out := core.Page[Collection]{Items: []Collection{}}
	list, err := core.All[Charge](c, `charges x WHERE state IN ('COLLECTING','UNKNOWN') AND intent_id IS NOT NULL AND EXISTS(SELECT 1 FROM mandates v WHERE v.id=x.mandate_id AND v.party_domain=ANY($1)) ORDER BY checked_at LIMIT 50`, engagements.Domains(c.P.Service))
	for _, x := range list {
		if err != nil {
			break
		}
		var v engagements.Mandate
		if v, err = core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, x.MandateID); err == nil {
			var k Collection
			if k, err = m.collection(c, x, v); err == nil {
				out.Items = append(out.Items, k)
			}
		}
	}
	return out, err
}
