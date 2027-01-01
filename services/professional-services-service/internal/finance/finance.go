// Package finance bills a professional's work. An invoice proposes charges;
// a client approves one exact charge; the client's own service collects it;
// Payment alone holds money. This package keeps no balance: every amount
// after "approved" is read back from Payment or is a confirmed record of a
// payment made elsewhere.
package finance

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/firmops"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func init() {
	core.Machine("invoices", "DRAFT>ISSUED,DRAFT>VOID,ISSUED>VOID,ISSUED>PARTIALLY_PAID,ISSUED>PAID,ISSUED>CREDITED,PARTIALLY_PAID>PAID,PARTIALLY_PAID>ISSUED,PARTIALLY_PAID>CREDITED,PAID>PARTIALLY_PAID,PAID>ISSUED,PAID>CREDITED")
	core.Machine("credit_notes", "DRAFT>ISSUED,DRAFT>CANCELLED")
	core.Machine("charges", "PROPOSED>APPROVED,PROPOSED>DECLINED,PROPOSED>CANCELLED,DECLINED>CANCELLED,DECLINED>PROPOSED,APPROVED>COLLECTING,APPROVED>CANCELLED,APPROVED>PAID_EXTERNAL,PROPOSED>PAID_EXTERNAL,COLLECTING>UNKNOWN,COLLECTING>PAID,COLLECTING>FAILED,UNKNOWN>PAID,UNKNOWN>FAILED,UNKNOWN>COLLECTING,PAID>REVERSED,REVERSED>PAID,FAILED>PAID,APPROVED>FAILED")
	core.Machine("external_payments", "RECORDED>CONFIRMED,RECORDED>REJECTED")
	core.Machine("payouts", "REQUESTED>APPROVED,REQUESTED>REJECTED,APPROVED>REJECTED,APPROVED>SUBMITTED,APPROVED>UNKNOWN,UNKNOWN>SUBMITTED,UNKNOWN>PAID,UNKNOWN>FAILED,SUBMITTED>PAID,SUBMITTED>FAILED,SUBMITTED>UNKNOWN,PAID>FAILED")
}

// Events carry references and states; amounts stay with the parties.
var (
	InvoiceChanged = core.Event("professional.invoice.changed.v1", "invoice", map[string]any{"invoice_id": core.UUID, "workspace_id": core.UUID, "mandate_id": core.UUID, "state": core.Str, "digest": core.Digest})
	ChargeChanged  = core.Event("professional.charge.changed.v1", "charge", map[string]any{"charge_id": core.UUID, "invoice_id": core.UUID, "workspace_id": core.UUID, "mandate_id": core.UUID, "state": core.Str, "party_domain": core.Str, "party_id": core.NUUID, "party_org": core.NUUID})
)

// Module bills and follows payment.
type Module struct{}

// Tax is a tax the practice must account for, from a date.
type Tax struct {
	ID                 ids.ID    `json:"id"`
	WorkspaceID        ids.ID    `json:"workspace_id"`
	Code               string    `json:"code"`
	Label              string    `json:"label"`
	RegistrationNumber string    `json:"registration_number"`
	RateBPS            int64     `json:"rate_bps"`
	EffectiveOn        time.Time `json:"effective_on"`
	CreatedBy          ids.ID    `json:"created_by"`
}

// TaxInput adds a rate version.
type TaxInput struct {
	Code               string    `json:"code" schema:"required,format=code"`
	Label              string    `json:"label" schema:"required,min=2,max=80"`
	RegistrationNumber string    `json:"registration_number" schema:"required,min=3,max=60"`
	RateBPS            int64     `json:"rate_bps" schema:"min=0,max=5000"`
	EffectiveOn        core.Date `json:"effective_on" schema:"required,format=date"`
}

func (m *Module) setTax(c *core.C, in TaxInput) (Tax, error) {
	t, err := core.Insert(c, "tax_rates", Tax{ID: ids.New(), WorkspaceID: c.P.Workspace, Code: in.Code, Label: in.Label, RegistrationNumber: in.RegistrationNumber, RateBPS: in.RateBPS, EffectiveOn: *core.Day(in.EffectiveOn), CreatedBy: c.P.Account})
	if err == nil {
		c.Audit("tax_rate.set", "tax_rate", t.ID, map[string]any{"code": t.Code, "rate_bps": t.RateBPS})
	}
	return t, err
}

// Line is one billed item. Amounts are what the client agreed to pay, with
// any tax inside them: an invoice never adds to the accepted price.
type Line struct {
	Description string  `json:"description" schema:"required,min=3,max=300"`
	Component   string  `json:"component" schema:"required,enum=RETAINER|APPOINTMENT|MILESTONE|REPORT|VISIT|EXPENSE"`
	AmountMinor int64   `json:"amount_minor" schema:"min=0,max=1000000000000000"`
	EntryID     *ids.ID `json:"entry_id"`
	TaxCode     string  `json:"tax_code,omitempty" schema:"format=code"`
	TaxBPS      int64   `json:"tax_bps" schema:"min=0,max=5000"`
	TaxMinor    int64   `json:"tax_minor" schema:"min=0"`
}

// Instalment is one amount to approve and pay.
type Instalment struct {
	Label       string    `json:"label" schema:"required,min=2,max=120"`
	AmountMinor int64     `json:"amount_minor" schema:"required,min=1"`
	DueOn       core.Date `json:"due_on" schema:"required,format=date"`
}

// Invoice bills work on one mandate.
type Invoice struct {
	core.Base
	MandateID     ids.ID       `json:"mandate_id"`
	ClientID      ids.ID       `json:"client_id"`
	Number        *string      `json:"number"`
	Currency      string       `json:"currency"`
	Lines         []Line       `json:"lines"`
	Instalments   []Instalment `json:"instalments"`
	FeeMinor      int64        `json:"fee_minor"`
	ExpenseMinor  int64        `json:"expense_minor"`
	TaxMinor      int64        `json:"tax_minor"`
	TotalMinor    int64        `json:"total_minor"`
	CreditedMinor int64        `json:"credited_minor"`
	Notes         string       `json:"notes"`
	Digest        string       `json:"digest"`
	CreatedBy     ids.ID       `json:"created_by"`
	IssuedBy      *ids.ID      `json:"issued_by"`
	IssuedAt      *time.Time   `json:"issued_at"`
	Reason        string       `json:"reason"`
}

// Charge is one approvable, payable part of an invoice.
type Charge struct {
	core.Base
	InvoiceID         ids.ID     `json:"invoice_id"`
	MandateID         ids.ID     `json:"mandate_id"`
	Sequence          int        `json:"sequence"`
	Label             string     `json:"label"`
	Component         string     `json:"component"`
	AmountMinor       int64      `json:"amount_minor"`
	Currency          string     `json:"currency"`
	DueOn             time.Time  `json:"due_on"`
	Digest            string     `json:"digest"`
	ApprovedBy        string     `json:"approved_by"`
	ApprovedAt        *time.Time `json:"approved_at"`
	Reason            string     `json:"reason"`
	PayeeID           *ids.ID    `json:"payee_id"`
	AuthorityUntil    *time.Time `json:"authority_until"`
	IntentID          *ids.ID    `json:"intent_id"`
	AllocationID      *ids.ID    `json:"allocation_id"`
	LineID            *ids.ID    `json:"line_id"`
	NetMinor          int64      `json:"net_minor"`
	ReleasedMinor     int64      `json:"released_minor"`
	ReservedMinor     int64      `json:"reserved_minor"`
	PaidOutMinor      int64      `json:"paid_out_minor"`
	RefundedMinor     int64      `json:"refunded_minor"`
	LineState         string     `json:"line_state"`
	CheckedAt         *time.Time `json:"checked_at"`
	DisputedAt        *time.Time `json:"disputed_at"`
	DisputedByManager bool       `json:"disputed_by_manager"`
	Dispute           string     `json:"dispute"`
}

// Detail is an invoice with everything that happened to it.
type Detail struct {
	Invoice
	Charges  []Charge   `json:"charges"`
	Credits  []Credit   `json:"credit_notes"`
	External []External `json:"external_payments"`
	Refunds  []Refund   `json:"refunds"`
}

// InvoiceInput drafts an invoice. Without instalments the total is one
// charge due in due_days.
type InvoiceInput struct {
	Lines       []Line       `json:"lines" schema:"items=60"`
	EntryIDs    []ids.ID     `json:"entry_ids" schema:"items=200"`
	Instalments []Instalment `json:"instalments" schema:"items=36"`
	DueDays     int          `json:"due_days" schema:"min=0,max=180"`
	TaxCode     string       `json:"tax_code" schema:"format=code"`
	Notes       string       `json:"notes" schema:"max=2000"`
	Version     int64        `json:"version" schema:"min=0"`
}

func billable(c *core.C, id ids.ID) (engagements.Mandate, error) {
	v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1 AND workspace_id=$2 FOR UPDATE`, id, c.P.Workspace)
	if err != nil {
		return v, err
	}
	if v.SourceFee {
		return v, core.Refuse("SOURCE_OWNS_FEE", "The fee of this appointment is agreed and paid in Property Operations. It is not invoiced here.")
	}
	if v.State == "PENDING" || v.State == "CLOSED" || v.ProviderAcceptedAt == nil {
		return v, core.Refuse("MANDATE_NOT_ACTIVE", "Only accepted work can be invoiced.")
	}
	return v, nil
}

// build prices an invoice from the accepted terms and approved work only.
func (m *Module) build(c *core.C, v engagements.Mandate, in InvoiceInput, own ids.ID) (Invoice, error) {
	i := Invoice{MandateID: v.ID, ClientID: v.ClientID, Currency: v.Currency, Lines: []Line{}, Notes: in.Notes}
	for _, l := range in.Lines {
		if l.EntryID != nil || l.TaxCode != "" || l.TaxBPS != 0 || l.TaxMinor != 0 || l.AmountMinor <= 0 {
			return i, core.Bad("INVALID_LINE", "A line needs an amount; list approved entries in entry_ids and the tax in tax_code.")
		}
		if l.Component == "EXPENSE" {
			return i, core.Bad("EXPENSE_NEEDS_ENTRY", "An expense is billed from its approved entry and receipt.")
		}
		i.Lines, i.FeeMinor = append(i.Lines, l), i.FeeMinor+l.AmountMinor
	}
	if len(in.EntryIDs) > 0 {
		list, err := core.All[firmops.Entry](c, `work_entries WHERE id=ANY($1) AND mandate_id=$2 AND billable AND (state='APPROVED' OR state='LOCKED' AND invoice_id=$3) ORDER BY done_on,id FOR UPDATE`, in.EntryIDs, v.ID, own)
		if err != nil {
			return i, err
		}
		if len(list) != len(in.EntryIDs) {
			return i, core.Refuse("ENTRY_NOT_BILLABLE", "Every entry must be approved, billable, on this mandate and not invoiced before.")
		}
		for _, e := range list {
			if e.Currency != v.Currency {
				return i, core.Refuse("CURRENCY_MISMATCH", "An entry is in another currency.")
			}
			l := Line{Description: e.DoneOn.Format(time.DateOnly) + " " + e.Description, Component: "EXPENSE", AmountMinor: e.AmountMinor, EntryID: &e.ID}
			if e.Kind == "TIME" {
				l.Component, i.FeeMinor = "MILESTONE", i.FeeMinor+e.AmountMinor
			} else {
				i.ExpenseMinor += e.AmountMinor
			}
			i.Lines = append(i.Lines, l)
		}
	}
	i.TotalMinor = i.FeeMinor + i.ExpenseMinor
	if i.TotalMinor <= 0 {
		return i, core.Bad("EMPTY_INVOICE", "An invoice needs at least one amount.")
	}
	var fees, expenses int64
	if _, err := c.Scan([]any{&fees, &expenses}, `SELECT coalesce(sum(fee_minor-CASE WHEN fee_minor>=credited_minor THEN credited_minor ELSE fee_minor END),0)::bigint,coalesce(sum(expense_minor),0)::bigint FROM invoices WHERE mandate_id=$1 AND state<>'VOID' AND id IS DISTINCT FROM $2`, v.ID, own); err != nil {
		return i, err
	}
	if fees+i.FeeMinor > v.FeeMinor || expenses+i.ExpenseMinor > v.ExpenseCapMinor {
		return i, core.Refuse("NOT_AGREED", fmt.Sprintf("The client agreed to %d in fees and at most %d in expenses (minor units); earlier invoices use %d and %d. Agree a change first.", v.FeeMinor, v.ExpenseCapMinor, fees, expenses))
	}
	if in.TaxCode != "" {
		var bps int64
		found, err := c.Scan([]any{&bps}, `SELECT rate_bps FROM tax_rates WHERE workspace_id=$1 AND code=$2 AND effective_on<=($3::timestamptz)::date ORDER BY effective_on DESC LIMIT 1`, c.P.Workspace, in.TaxCode, c.Now())
		if err != nil || !found {
			return i, errors.Join(err, core.Missing("tax rate"))
		}
		for n := range i.Lines {
			l := &i.Lines[n]
			if l.Component == "EXPENSE" {
				continue
			}
			l.TaxCode, l.TaxBPS = in.TaxCode, bps
			if l.TaxMinor, err = core.Round(new(big.Rat).Mul(core.Whole(l.AmountMinor), big.NewRat(bps, 10000+bps))); err != nil {
				return i, err
			}
			i.TaxMinor += l.TaxMinor
		}
	}
	i.Instalments = in.Instalments
	if len(i.Instalments) == 0 {
		i.Instalments = []Instalment{{Label: "Full amount", AmountMinor: i.TotalMinor, DueOn: core.Date(c.Now().AddDate(0, 0, in.DueDays).Format(time.DateOnly))}}
	}
	var sum int64
	for _, x := range i.Instalments {
		sum += x.AmountMinor
	}
	if sum != i.TotalMinor {
		return i, core.Bad("INSTALMENTS_MISMATCH", "The instalments add up to %d, the invoice to %d.", sum, i.TotalMinor)
	}
	return i, nil
}

func lockEntries(c *core.C, i Invoice, want []ids.ID) error {
	if _, err := c.Exec(`UPDATE work_entries SET state='APPROVED',invoice_id=NULL,version=version+1,updated_at=now() WHERE invoice_id=$1 AND NOT id=ANY($2)`, i.ID, want); err != nil {
		return err
	}
	_, err := c.Exec(`UPDATE work_entries SET state='LOCKED',invoice_id=$1,version=version+1,updated_at=now() WHERE id=ANY($2) AND state='APPROVED'`, i.ID, want)
	return err
}

func refs(v []ids.ID) []ids.ID {
	if v == nil {
		return []ids.ID{}
	}
	return v
}

func (m *Module) draft(c *core.C, in InvoiceInput) (Invoice, error) {
	v, err := billable(c, c.ID("id"))
	if err != nil {
		return Invoice{}, err
	}
	i, err := m.build(c, v, in, ids.Nil)
	if err != nil {
		return i, err
	}
	i.Base, i.CreatedBy = c.New("DRAFT"), c.P.Account
	if i, err = core.Insert(c, "invoices", i); err != nil {
		return i, err
	}
	c.Audit("invoice.drafted", "invoice", i.ID, map[string]any{"total_minor": i.TotalMinor, "currency": i.Currency})
	return i, lockEntries(c, i, refs(in.EntryIDs))
}

func own(c *core.C) (Invoice, error) { return core.Lock[Invoice](c, "invoices", "invoice", c.ID("id")) }

func (m *Module) redraft(c *core.C, in InvoiceInput) (Invoice, error) {
	old, err := own(c)
	if err != nil {
		return old, err
	}
	if old.State != "DRAFT" {
		return old, core.Refuse("INVOICE_ISSUED", "An issued invoice does not change. Issue a credit note.")
	}
	v, err := billable(c, old.MandateID)
	if err != nil {
		return old, err
	}
	i, err := m.build(c, v, in, old.ID)
	if err != nil {
		return i, err
	}
	if i, err = core.Update[Invoice](c, "invoices", old.ID, in.Version, core.Set{"lines": i.Lines, "instalments": i.Instalments, "fee_minor": i.FeeMinor, "expense_minor": i.ExpenseMinor, "tax_minor": i.TaxMinor, "total_minor": i.TotalMinor, "notes": i.Notes}); err != nil {
		return i, err
	}
	return i, lockEntries(c, i, refs(in.EntryIDs))
}

func number(c *core.C, workspace ids.ID, series string) (string, error) {
	var n int
	_, err := c.Scan([]any{&n}, `INSERT INTO document_numbers(workspace_id,series,last) VALUES($1,$2,1) ON CONFLICT (workspace_id,series) DO UPDATE SET last=document_numbers.last+1 RETURNING last`, workspace, series)
	return fmt.Sprintf("%s-%06d", series, n), err
}

func digest(v any) string {
	raw, _ := json.Marshal(v) // plain values always encode
	return security.SHA256Hex(raw)
}

func (i Invoice) changed(c *core.C) error {
	return c.Emit(InvoiceChanged, "invoice", i.ID, map[string]any{"invoice_id": i.ID, "workspace_id": i.WorkspaceID, "mandate_id": i.MandateID, "state": i.State, "digest": i.Digest})
}

func (m *Module) issue(c *core.C, _ core.None) (Detail, error) {
	i, err := own(c)
	if err != nil {
		return Detail{}, err
	}
	if i.State != "DRAFT" {
		return Detail{}, core.Refuse("INVOICE_ISSUED", "This invoice was already issued.")
	}
	v, err := billable(c, i.MandateID)
	if err != nil {
		return Detail{}, err
	}
	n, err := number(c, i.WorkspaceID, "INV")
	if err != nil {
		return Detail{}, err
	}
	now := c.Now()
	sum := digest(map[string]any{"invoice": i.ID, "number": n, "mandate": v.ID, "terms": v.TermsDigest, "lines": i.Lines, "instalments": i.Instalments, "currency": i.Currency, "total_minor": i.TotalMinor, "tax_minor": i.TaxMinor})
	if i, err = core.Transition[Invoice](c, "invoices", i.Base, "ISSUED", core.Set{"number": n, "digest": sum, "issued_by": c.P.Account, "issued_at": now}); err != nil {
		return Detail{}, err
	}
	component := i.Lines[0].Component
	for _, l := range i.Lines {
		if l.Component != component {
			component = "MILESTONE" // mixed work is one agreed stage of the mandate
		}
	}
	for k, x := range i.Instalments {
		if _, err = m.charge(c, i, k+1, x.Label, component, x.AmountMinor, *core.Day(x.DueOn)); err != nil {
			return Detail{}, err
		}
	}
	c.Audit("invoice.issued", "invoice", i.ID, map[string]any{"number": n, "digest": sum, "total_minor": i.TotalMinor, "currency": i.Currency})
	if err = errors.Join(i.changed(c), engagements.TellClient(c, i.ClientID, "You have a new invoice", "invoice", i.ID, "invoice:"+i.ID.String())); err != nil {
		return Detail{}, err
	}
	return detail(c, i)
}

func (m *Module) charge(c *core.C, i Invoice, seq int, label, component string, amount int64, due time.Time) (Charge, error) {
	x := Charge{Base: core.Base{ID: ids.New(), WorkspaceID: i.WorkspaceID, State: "PROPOSED"}, InvoiceID: i.ID, MandateID: i.MandateID, Sequence: seq, Label: label, Component: component, AmountMinor: amount, Currency: i.Currency, DueOn: due}
	x.Digest = digest(map[string]any{"charge": x.ID, "invoice": i.ID, "invoice_digest": i.Digest, "component": component, "amount_minor": amount, "currency": i.Currency, "due_on": due.Format(time.DateOnly)})
	return core.Insert(c, "charges", x)
}

func detail(c *core.C, i Invoice) (d Detail, err error) {
	d.Invoice = i
	if d.Charges, err = core.All[Charge](c, `charges WHERE invoice_id=$1 ORDER BY sequence`, i.ID); err != nil {
		return d, err
	}
	if d.Credits, err = core.All[Credit](c, `credit_notes WHERE invoice_id=$1 ORDER BY id`, i.ID); err != nil {
		return d, err
	}
	if d.External, err = core.All[External](c, `external_payments WHERE charge_id IN (SELECT id FROM charges WHERE invoice_id=$1) ORDER BY id`, i.ID); err != nil {
		return d, err
	}
	d.Refunds, err = core.All[Refund](c, `refunds WHERE charge_id IN (SELECT id FROM charges WHERE invoice_id=$1) ORDER BY id`, i.ID)
	return d, err
}

// void withdraws an invoice nobody has approved or paid.
func (m *Module) void(c *core.C, in engagements.Reason) (Invoice, error) {
	i, err := own(c)
	if err != nil {
		return i, err
	}
	if strings.TrimSpace(in.Reason) == "" {
		return i, core.Bad("REASON_REQUIRED", "Say why the invoice is withdrawn.")
	}
	if busy, err := c.Exists(`charges WHERE invoice_id=$1 AND state NOT IN ('PROPOSED','DECLINED','CANCELLED')`, i.ID); err != nil || busy {
		return i, errors.Join(err, core.Refuse("INVOICE_IN_USE", "The client already approved or paid part of it. Use a credit note."))
	}
	was := i.State
	if i, err = core.Transition[Invoice](c, "invoices", i.Base, "VOID", core.Set{"reason": in.Reason}); err != nil {
		return i, err
	}
	if _, err = c.Exec(`UPDATE charges SET state='CANCELLED',version=version+1,updated_at=now() WHERE invoice_id=$1 AND state IN ('PROPOSED','DECLINED')`, i.ID); err != nil {
		return i, err
	}
	if err = lockEntries(c, i, []ids.ID{}); err != nil || was == "DRAFT" {
		return i, err
	}
	c.Audit("invoice.voided", "invoice", i.ID, map[string]any{"reason": in.Reason})
	return i, errors.Join(i.changed(c), engagements.TellClient(c, i.ClientID, "An invoice was withdrawn", "invoice", i.ID, "void:"+i.ID.String()))
}

// settle derives the invoice state from its charges.
func settle(c *core.C, id ids.ID) error {
	i, err := core.One[Invoice](c, "invoice", `invoices WHERE id=$1 FOR UPDATE`, id)
	if err != nil {
		return err
	}
	var paid, live int64
	if _, err = c.Scan([]any{&paid, &live}, `SELECT coalesce(sum(amount_minor) FILTER (WHERE state IN ('PAID','PAID_EXTERNAL')),0)::bigint,coalesce(sum(amount_minor) FILTER (WHERE state NOT IN ('CANCELLED','FAILED')),0)::bigint FROM charges WHERE invoice_id=$1`, id); err != nil {
		return err
	}
	to := "ISSUED"
	switch {
	case i.CreditedMinor >= i.TotalMinor:
		to = "CREDITED"
	case paid > 0 && paid >= i.TotalMinor-i.CreditedMinor:
		to = "PAID"
	case paid > 0:
		to = "PARTIALLY_PAID"
	}
	if to == i.State || i.State == "CREDITED" {
		return nil
	}
	if i, err = core.Transition[Invoice](c, "invoices", i.Base, to, nil); err != nil {
		return err
	}
	return i.changed(c)
}

func moved(c *core.C, x Charge) error {
	v, err := core.One[engagements.Mandate](c, "mandate", `mandates WHERE id=$1`, x.MandateID)
	if err != nil {
		return err
	}
	c.Audit("charge."+strings.ToLower(x.State), "charge", x.ID, map[string]any{"amount_minor": x.AmountMinor, "currency": x.Currency})
	return errors.Join(settle(c, x.InvoiceID), c.Emit(ChargeChanged, "charge", x.ID, map[string]any{"charge_id": x.ID, "invoice_id": x.InvoiceID, "workspace_id": x.WorkspaceID, "mandate_id": x.MandateID, "state": x.State, "party_domain": v.PartyDomain, "party_id": v.PartyID, "party_org": v.PartyOrg}))
}

// Credit reduces an invoice, against one of its charges.
type Credit struct {
	core.Base
	InvoiceID    ids.ID     `json:"invoice_id"`
	ChargeID     ids.ID     `json:"charge_id"`
	Number       *string    `json:"number"`
	AmountMinor  int64      `json:"amount_minor"`
	Currency     string     `json:"currency"`
	Reason       string     `json:"reason"`
	RefundNeeded bool       `json:"refund_needed"`
	CreatedBy    ids.ID     `json:"created_by"`
	IssuedBy     *ids.ID    `json:"issued_by"`
	IssuedAt     *time.Time `json:"issued_at"`
}

// CreditInput drafts a credit note.
type CreditInput struct {
	ChargeID    ids.ID `json:"charge_id" schema:"required"`
	AmountMinor int64  `json:"amount_minor" schema:"required,min=1"`
	Reason      string `json:"reason" schema:"required,min=3,max=1000"`
}

func ownCharge(c *core.C, id ids.ID) (Charge, error) {
	return core.Lock[Charge](c, "charges", "charge", id)
}

func credited(c *core.C, charge ids.ID) (n int64, err error) {
	_, err = c.Scan([]any{&n}, `SELECT coalesce(sum(amount_minor),0)::bigint FROM credit_notes WHERE charge_id=$1 AND state='ISSUED'`, charge)
	return n, err
}

func (m *Module) draftCredit(c *core.C, in CreditInput) (Credit, error) {
	i, err := own(c)
	if err != nil {
		return Credit{}, err
	}
	x, err := ownCharge(c, in.ChargeID)
	if err != nil || x.InvoiceID != i.ID {
		return Credit{}, errors.Join(err, core.Missing("charge"))
	}
	k, err := core.Insert(c, "credit_notes", Credit{Base: c.New("DRAFT"), InvoiceID: i.ID, ChargeID: x.ID, AmountMinor: in.AmountMinor, Currency: i.Currency, Reason: in.Reason, CreatedBy: c.P.Account})
	if err == nil {
		c.Audit("credit_note.drafted", "credit_note", k.ID, map[string]any{"amount_minor": k.AmountMinor})
	}
	return k, err
}

func (m *Module) issueCredit(c *core.C, _ core.None) (Credit, error) {
	k, err := core.Lock[Credit](c, "credit_notes", "credit note", c.ID("id"))
	if err != nil {
		return k, err
	}
	if err = firmops.Other(c, k.CreatedBy); err != nil {
		return k, err
	}
	x, err := ownCharge(c, k.ChargeID)
	if err != nil {
		return k, err
	}
	before, err := credited(c, x.ID)
	if err != nil {
		return k, err
	}
	if before+k.AmountMinor > x.AmountMinor {
		return k, core.Refuse("CREDIT_TOO_HIGH", "The credit is more than what is left of the charge.")
	}
	paid := x.State == "PAID" || x.State == "PAID_EXTERNAL"
	if x.State == "COLLECTING" || x.State == "UNKNOWN" || x.State == "REVERSED" || x.State == "CANCELLED" || x.State == "FAILED" {
		return k, core.Refuse("CHARGE_NOT_CREDITABLE", "Wait until Payment has decided about this charge.")
	}
	n, err := number(c, k.WorkspaceID, "CN")
	if err != nil {
		return k, err
	}
	if k, err = core.Transition[Credit](c, "credit_notes", k.Base, "ISSUED", core.Set{"number": n, "issued_by": c.P.Account, "issued_at": c.Now(), "refund_needed": paid}); err != nil {
		return k, err
	}
	i, err := core.One[Invoice](c, "invoice", `invoices WHERE id=$1 FOR UPDATE`, k.InvoiceID)
	if err != nil {
		return k, err
	}
	if i, err = core.Update[Invoice](c, "invoices", i.ID, i.Version, core.Set{"credited_minor": i.CreditedMinor + k.AmountMinor}); err != nil {
		return k, err
	}
	if !paid { // an unpaid charge is replaced by one for the rest, to be approved again
		x, err = core.Transition[Charge](c, "charges", x.Base, "CANCELLED", core.Set{"reason": "Credit note " + n})
		if err == nil && x.AmountMinor > k.AmountMinor {
			var seq int
			if _, err = c.Scan([]any{&seq}, `SELECT max(sequence)+1 FROM charges WHERE invoice_id=$1`, i.ID); err == nil {
				_, err = m.charge(c, i, seq, x.Label+" (after "+n+")", x.Component, x.AmountMinor-k.AmountMinor, x.DueOn)
			}
		}
		if err != nil {
			return k, err
		}
	}
	c.Audit("credit_note.issued", "credit_note", k.ID, map[string]any{"number": n, "amount_minor": k.AmountMinor, "refund_needed": paid})
	return k, errors.Join(moved(c, x), engagements.TellClient(c, i.ClientID, "You received a credit note", "invoice", i.ID, "credit:"+k.ID.String()))
}

// Answer is a client's decision about one exact charge.
type Answer struct {
	Digest  string `json:"digest" schema:"required,min=64,max=64"`
	Approve *bool  `json:"approve" schema:"required"`
	Reason  string `json:"reason" schema:"max=1000"`
}

// party locks a charge of the client.
func party(c *core.C, p engagements.Party, id ids.ID) (Charge, engagements.Mandate, error) {
	x, err := core.One[Charge](c, "charge", `charges WHERE id=$1 FOR UPDATE`, id)
	if err != nil {
		return x, engagements.Mandate{}, err
	}
	v, err := engagements.ForParty(c, p, x.MandateID, false)
	if err != nil {
		return Charge{}, v, core.Missing("charge")
	}
	return x, v, nil
}

func (m *Module) tell(c *core.C, x Charge, title, key string) error {
	i, err := core.One[Invoice](c, "invoice", `invoices WHERE id=$1`, x.InvoiceID)
	if err != nil || i.IssuedBy == nil {
		return err
	}
	return c.Notify(core.Notice{Kind: "FINANCE", Account: *i.IssuedBy, Workspace: x.WorkspaceID, Title: title, Message: "Open the app for details.", LinkType: "invoice", Link: x.InvoiceID, Dedupe: "charge:" + x.ID.String() + ":" + key})
}

// answer records consent to one amount. It moves no money: the client still
// pays in their own service.
func (m *Module) answer(c *core.C, p engagements.Party, in Answer) (Charge, error) {
	return m.Answer(c, p, c.ID("id"), in)
}

// Answer records a client's decision about one exact charge.
func (m *Module) Answer(c *core.C, p engagements.Party, id ids.ID, in Answer) (Charge, error) {
	x, _, err := party(c, p, id)
	if err != nil {
		return x, err
	}
	if x.Digest != in.Digest {
		return x, core.Refuse("TERMS_CHANGED", "This is not the charge you were shown.")
	}
	to, set := "DECLINED", core.Set{"reason": in.Reason}
	if *in.Approve {
		to = "APPROVED"
		set["approved_by"], set["approved_at"] = p.Name(), c.Now()
	} else if strings.TrimSpace(in.Reason) == "" {
		return x, core.Bad("REASON_REQUIRED", "Say why you decline.")
	}
	if x, err = core.Transition[Charge](c, "charges", x.Base, to, set); err != nil {
		return x, err
	}
	return x, errors.Join(moved(c, x), m.tell(c, x, "A client answered a charge", "answer:"+to))
}

// reopen proposes a declined charge again, unchanged.
func (m *Module) reopen(c *core.C, _ core.None) (Charge, error) {
	x, err := ownCharge(c, c.ID("id"))
	if err != nil {
		return x, err
	}
	if x.State == "FAILED" { // Payment refused it; a new charge needs a new approval
		i, err := core.One[Invoice](c, "invoice", `invoices WHERE id=$1 FOR UPDATE`, x.InvoiceID)
		if err != nil {
			return x, err
		}
		if done, err := c.Exists(`charges WHERE invoice_id=$1 AND reason=$2`, i.ID, "Replaces "+x.ID.String()); err != nil || done {
			return x, errors.Join(err, core.Refuse("ALREADY_REPLACED", "This charge already has a replacement."))
		}
		var seq int
		if _, err = c.Scan([]any{&seq}, `SELECT max(sequence)+1 FROM charges WHERE invoice_id=$1`, i.ID); err != nil {
			return x, err
		}
		n, err := m.charge(c, i, seq, x.Label, x.Component, x.AmountMinor, x.DueOn)
		if err != nil {
			return x, err
		}
		if n, err = core.Update[Charge](c, "charges", n.ID, n.Version, core.Set{"reason": "Replaces " + x.ID.String()}); err != nil {
			return n, err
		}
		return n, errors.Join(moved(c, n), engagements.TellClient(c, i.ClientID, "A payment failed; your approval is needed again", "invoice", i.ID, "retry:"+n.ID.String()))
	}
	if x, err = core.Transition[Charge](c, "charges", x.Base, "PROPOSED", core.Set{"reason": ""}); err != nil {
		return x, err
	}
	return x, moved(c, x)
}

// Contest is a client's objection to a charge.
type Contest struct {
	Open   *bool  `json:"open" schema:"required"`
	Reason string `json:"reason" schema:"required,min=5,max=2000"`
}

// contest stops payouts of a charge while the client disputes it. The money
// itself is held or returned by Payment under its own case.
func (m *Module) contest(c *core.C, p engagements.Party, in Contest) (Charge, error) {
	x, _, err := party(c, p, c.ID("id"))
	if err != nil {
		return x, err
	}
	if x.State == "CANCELLED" || x.State == "FAILED" {
		return x, core.Refuse("CHARGE_CLOSED", "There is nothing to dispute.")
	}
	// The row is locked by party. A delegated manager cannot replace or
	// remove a hold opened by the principal, even from a stale screen.
	manager := p.Domain == platform.DomainPropertyManager
	if manager && x.DisputedAt != nil && !x.DisputedByManager {
		return x, core.Denied("PRINCIPAL_DISPUTE", "Only the principal can change this dispute.")
	}
	if manager && (*in.Open == (x.DisputedAt != nil)) {
		return x, core.Refuse("DISPUTE_CHANGED", "Read the latest charge before deciding.")
	}
	set := core.Set{"disputed_at": nil, "dispute": in.Reason, "disputed_by_manager": manager && *in.Open}
	if *in.Open {
		set["disputed_at"] = c.Now()
		if _, err = c.Exec(`UPDATE payouts SET state='REJECTED',reason='The client disputes the charge.',version=version+1,updated_at=now() WHERE charge_id=$1 AND state IN ('REQUESTED','APPROVED')`, x.ID); err != nil {
			return x, err
		}
	}
	if x, err = core.Update[Charge](c, "charges", x.ID, x.Version, set); err != nil {
		return x, err
	}
	c.Audit("charge.disputed", "charge", x.ID, map[string]any{"open": *in.Open, "by": p.Name()})
	return x, m.tell(c, x, "A client's dispute changed", fmt.Sprintf("dispute:%d", x.Version))
}

// Blockers names unsettled money before an account or firm closes.
func (m *Module) Blockers(c *core.C, spaces []ids.ID) ([]string, error) {
	var out []string
	for _, q := range []struct{ cond, text string }{
		{`charges WHERE workspace_id=ANY($1) AND state IN ('COLLECTING','UNKNOWN')`, "Wait for Payment to decide about charges that are being collected."},
		{`charges WHERE workspace_id=ANY($1) AND state IN ('PROPOSED','APPROVED','DECLINED','REVERSED')`, "Collect, credit or void open invoices."},
		{`charges WHERE workspace_id=ANY($1) AND disputed_at IS NOT NULL`, "Resolve disputed charges."},
		{`charges WHERE workspace_id=ANY($1) AND state='PAID' AND line_state<>'REVERSED' AND paid_out_minor<net_minor-refunded_minor`, "Withdraw confirmed earnings first."},
		{`payouts WHERE workspace_id=ANY($1) AND state IN ('REQUESTED','APPROVED','SUBMITTED','UNKNOWN')`, "Finish open payouts."},
	} {
		ok, err := c.Exists(q.cond, spaces)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, q.text)
		}
	}
	return out, nil
}
