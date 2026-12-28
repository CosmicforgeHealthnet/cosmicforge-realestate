package finance

import (
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Balance is one currency's money position of a workspace.
type Balance struct {
	Currency         string `json:"currency"`
	InvoicedMinor    int64  `json:"invoiced_minor"`
	TaxMinor         int64  `json:"tax_minor"`
	CreditedMinor    int64  `json:"credited_minor"`
	OutstandingMinor int64  `json:"outstanding_minor"`
	InDisputeMinor   int64  `json:"in_dispute_minor"`
	CollectedMinor   int64  `json:"collected_minor"`
	FeeMinor         int64  `json:"platform_fee_minor"`
	NetMinor         int64  `json:"net_minor"`
	ReleasedMinor    int64  `json:"released_minor"`
	PaidOutMinor     int64  `json:"paid_out_minor"`
	RefundedMinor    int64  `json:"refunded_minor"`
	ExternalMinor    int64  `json:"external_minor"`
	UnconfirmedMinor int64  `json:"unconfirmed_minor"`
}

// Statement is computed from documents and Payment readbacks.
type Statement struct {
	Items      []Balance `json:"items"`
	MinorUnits string    `json:"minor_units"`
	Source     string    `json:"source"`
}

func (m *Module) statement(c *core.C) (Statement, error) {
	list, err := core.All[Balance](c, `(WITH i AS (SELECT currency,sum(total_minor) t,sum(tax_minor) x,sum(credited_minor) k FROM invoices WHERE workspace_id=$1 AND state NOT IN ('DRAFT','VOID') GROUP BY currency),
 g AS (SELECT currency,sum(amount_minor) FILTER (WHERE state IN ('PROPOSED','APPROVED','DECLINED','REVERSED')) o,sum(amount_minor) FILTER (WHERE disputed_at IS NOT NULL) d,sum(amount_minor) FILTER (WHERE state='PAID') p,sum(net_minor) FILTER (WHERE state='PAID') n,sum(released_minor) FILTER (WHERE state='PAID') r,sum(paid_out_minor) FILTER (WHERE state='PAID') w,sum(refunded_minor) f,sum(amount_minor) FILTER (WHERE state='PAID_EXTERNAL') e,sum(amount_minor) FILTER (WHERE state IN ('COLLECTING','UNKNOWN')) u FROM charges WHERE workspace_id=$1 GROUP BY currency)
 SELECT i.currency,t::bigint invoiced_minor,x::bigint tax_minor,k::bigint credited_minor,coalesce(o,0)::bigint outstanding_minor,coalesce(d,0)::bigint in_dispute_minor,coalesce(p,0)::bigint collected_minor,coalesce(p-n,0)::bigint platform_fee_minor,coalesce(n,0)::bigint net_minor,coalesce(r,0)::bigint released_minor,coalesce(w,0)::bigint paid_out_minor,coalesce(f,0)::bigint refunded_minor,coalesce(e,0)::bigint external_minor,coalesce(u,0)::bigint unconfirmed_minor FROM i LEFT JOIN g USING(currency)) z ORDER BY currency`, c.P.Workspace)
	if list == nil {
		list = []Balance{}
	}
	return Statement{Items: list, MinorUnits: "Every amount is a whole number of the currency's minor unit.", Source: "Collected, fee, net, released, paid-out and refunded amounts were read from Payment. External amounts are confirmed records of money that never passed through the platform. Unconfirmed amounts are being decided."}, err
}

func list[T any](table string) func(*core.C) (core.Page[T], error) {
	return func(c *core.C) (core.Page[T], error) {
		return core.List[T](c, table, `workspace_id=$1 AND ($2='' OR state=$2)`, c.P.Workspace, c.Query("state"))
	}
}

// Routes declares the finance API.
func (m *Module) Routes() []core.Route {
	state := core.Q("state", "Only this state.")
	return slices.Concat(core.Tagged("Invoices and payments",
		core.Get("/finance/taxes", "finance.view", "Tax rates with their dates", func(c *core.C) (core.Page[Tax], error) {
			return core.List[Tax](c, "tax_rates", `workspace_id=$1`, c.P.Workspace)
		}, core.Paging()),
		core.Post("/finance/taxes", "finance.approve", "Set a tax rate from a date", m.setTax, core.Status(201)),
		core.Get("/finance/statement", "finance.view", "Money position by currency", m.statement),
		core.Get("/invoices", "finance.view", "Invoices", list[Invoice]("invoices"), state, core.Paging()),
		core.Get("/invoices/{id}", "finance.view", "An invoice with charges, credits, external payments and refunds", func(c *core.C) (Detail, error) {
			i, err := core.Own[Invoice](c, "invoices", "invoice", c.ID("id"))
			if err != nil {
				return Detail{}, err
			}
			return detail(c, i)
		}),
		core.Post("/mandates/{id}/invoices", "invoice.draft", "Draft an invoice from accepted terms and approved work", m.draft, core.Status(201)),
		core.Put("/invoices/{id}", "invoice.draft", "Change a draft invoice", m.redraft),
		core.Post("/invoices/{id}/issue", "invoice.issue", "Issue an invoice; every charge still needs the client's approval", m.issue),
		core.Post("/invoices/{id}/void", "invoice.issue", "Withdraw an invoice nobody has approved", m.void),
		core.Plain("POST", "/invoices/{id}/refresh", "finance.view", "Read the invoice's payments again from Payment", m.sync),
		core.Post("/invoices/{id}/credit-notes", "invoice.draft", "Draft a credit note", m.draftCredit, core.Status(201)),
		core.Post("/credit-notes/{id}/issue", "finance.approve", "Issue a credit note; a refund is decided and made by Payment", m.issueCredit),
		core.Post("/charges/{id}/propose", "invoice.issue", "Propose a declined or failed charge again", m.reopen),
		core.PostX("/charges/{id}/external-payments", "invoice.draft", "Record a payment made outside the platform, with evidence", func(c *core.C, in ExternalInput) (core.File, error) {
			return c.File(in.MediaID, platform.DomainProfessionalServices, c.P.Account)
		}, m.recordExternal, core.Status(201)),
		core.Post("/external-payments/{id}/decide", "finance.approve", "Confirm or reject an external payment another person recorded", m.checkExternal),
		core.Plain("POST", "/commissions/charges/{id}/pay", "finance.approve", "Pay a charge the firm approved, through Payment's own checkout", m.commissionPay, core.StepUp()),
		core.Plain("POST", "/commissions/charges/{id}/settle", "finance.view", "Read from Payment whether the firm's payment arrived", m.commissionSettle),
		core.Get("/finance/payees", "finance.view", "Where earnings go", func(c *core.C) (core.Page[Payee], error) {
			return core.List[Payee](c, "payees", `workspace_id=$1`, c.P.Workspace)
		}, core.Paging()),
		core.PostX("/finance/identity", "payout.manage", "Submit an identity document for personal earnings", m.openIdentity, m.saveIdentity, core.StepUp(), core.Status(201)),
		core.PostX("/finance/payees", "payout.manage", "Register or refresh the earnings wallet and payout destination", m.register, m.savePayee, core.StepUp()),
		core.Get("/payouts", "finance.view", "Payouts", list[Payout]("payouts"), state, core.Paging()),
		core.PostX("/payouts", "payout.manage", "Ask to withdraw released earnings", func(c *core.C, in PayoutInput) (line, error) { return m.available(c, in.ChargeID, in.AmountMinor) }, m.requestPayout, core.StepUp(), core.Status(201)),
		core.Post("/payouts/{id}/decide", "finance.approve", "Approve or reject a payout another person asked for", m.decidePayout, core.StepUp()),
		core.PostX("/payouts/{id}/submit", "payout.manage", "Send an approved payout to Payment with its withdrawal approval", m.send, m.sentPayout, core.StepUp()),
		core.Get("/professionals/collections", "", "Started payments that the calling service has to finish", m.openCollections, engagements.Sources),
		core.Get("/professionals/charges/{id}/collection", "", "One started payment of the caller's user", func(c *core.C) (Collection, error) {
			p, err := engagements.FromService(c)
			if err != nil {
				return Collection{}, err
			}
			return m.oneCollection(c, p)
		}, engagements.Sources),
		core.Get("/professionals/payouts", "", "Approved payouts that wait for a withdrawal approval", waiting, core.From(platform.AdminService), core.Paging()),
		core.Post("/professionals/payouts/{id}/approval", "", "Record the withdrawal approval that Payment holds, or refuse the payout", approval, core.From(platform.AdminService)),
		core.Get("/professionals/payouts/{id}", "", "The approved payout, for Payment's withdrawal approval", m.dossier, core.From(platform.AdminService)),
		core.PostX("/professionals/charges/{id}/refunds", "", "Tell a professional about a refund; its facts are read from Payment", m.checkRefund, m.saveRefund, core.From(platform.AdminService, platform.PaymentService)),
	), core.Tagged("Clients of professionals", slices.Concat(
		engagements.Reads("/mandates/{id}/invoices", "Issued invoices of a mandate", func(c *core.C, p engagements.Party) (core.Page[Invoice], error) {
			v, err := engagements.ForParty(c, p, c.ID("id"), false)
			if err != nil {
				return core.Page[Invoice]{}, err
			}
			return core.List[Invoice](c, "invoices", `mandate_id=$1 AND number IS NOT NULL`, v.ID)
		}, core.Paging()),
		engagements.Reads("/invoices/{id}", "One issued invoice with its charges", func(c *core.C, p engagements.Party) (Detail, error) {
			i, err := core.One[Invoice](c, "invoice", `invoices WHERE id=$1 AND number IS NOT NULL`, c.ID("id"))
			if err != nil {
				return Detail{}, err
			}
			if _, err = engagements.ForParty(c, p, i.MandateID, false); err != nil {
				return Detail{}, core.Missing("invoice")
			}
			d, err := detail(c, i)
			d.Credits = slices.DeleteFunc(d.Credits, func(k Credit) bool { return k.State != "ISSUED" })
			return d, err
		}),
		engagements.Reads("/charges/{id}", "One exact charge of an issued invoice", func(c *core.C, p engagements.Party) (Charge, error) {
			x, _, err := party(c, p, c.ID("id"))
			return x, err
		}),
		engagements.Both("/charges/{id}/answer", "Approve or decline one exact charge; approval pays nothing", m.answer),
		engagements.Both("/charges/{id}/dispute", "Dispute a charge, or withdraw the dispute", m.contest),
		engagements.Both("/external-payments/{id}/confirm", "Confirm or reject a payment recorded as made elsewhere", m.confirmExternal),
	)...), core.Tagged("Clients of professionals", payer(m)...))
}

// payer are the steps only the payer's own service can take.
func payer(m *Module) []core.Route {
	return slices.DeleteFunc(slices.Concat(
		engagements.BothX("/charges/{id}/payment-terms", "Exact terms to collect an approved charge", m.authority, m.terms),
		engagements.BothX("/charges/{id}/payment", "Report the collection; amounts are read from Payment", m.checkReport, m.report),
	), func(r core.Route) bool { return r.Audience != core.Internal })
}
