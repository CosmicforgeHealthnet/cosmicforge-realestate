package enterprise

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Blockers lists what stops an organisation from closing.
func (m *Module) Blockers(c *core.C, spaces []ids.ID) ([]string, error) {
	var out []string
	for _, q := range [][2]string{
		{`batches WHERE workspace_id=ANY($1) AND state='RUNNING'`, "Finish or cancel running batches first."},
		{`standing_agreements WHERE (workspace_id=ANY($1) OR provider_id=ANY($1)) AND state='ACTIVE'`, "End standing agreements first."},
	} {
		busy, err := c.Exists(q[0], spaces)
		if err != nil {
			return nil, err
		}
		if busy {
			out = append(out, q[1])
		}
	}
	return out, nil
}

func inside[T any](table, order string) func(*core.C) (core.Page[T], error) {
	return func(c *core.C) (core.Page[T], error) {
		x, err := portfolio(c, c.ID("id"), "VIEWER")
		if err != nil {
			return core.Page[T]{}, err
		}
		return core.List[T](c, table, order, x.ID)
	}
}

func managed[T any](table string) func(*core.C) (core.Page[T], error) {
	return func(c *core.C) (core.Page[T], error) {
		if err := proprietor(c); err != nil {
			return core.Page[T]{}, err
		}
		return core.List[T](c, table, "workspace_id=$1", c.P.Workspace)
	}
}

// ExportSummary is an export in a list.
type ExportSummary struct {
	core.Base
	Rows      int    `json:"rows"`
	CreatedBy ids.ID `json:"created_by"`
	Reason    string `json:"reason"`
}

// Routes declares the institutional API.
func (m *Module) Routes() []core.Route {
	return core.Tagged("Institutions",
		core.Post("/institution", "institution.manage", "Ask for institutional access for a verified organisation", apply, core.Status(201), core.StepUp()),
		core.Get("/institution", "", "The organisation's institutional access", func(c *core.C) (Institution, error) {
			return core.One[Institution](c, "institution", `institutions WHERE workspace_id=$1`, c.P.Workspace)
		}),
		core.Get("/professionals/institutions", "", "Institutions for the administrator", func(c *core.C) (core.Page[Institution], error) {
			return core.List[Institution](c, "institutions", "($1='' OR state=$1)", c.Query("state"))
		}, core.From(platform.AdminService), core.Q("state", "Only this state")),
		core.Post("/professionals/institutions/{id}/decision", "", "Admit, reject or suspend an institution", admit, core.From(platform.AdminService)),

		core.Post("/portfolios", "institution.manage", "Open a portfolio with a budget", openPortfolio, core.Status(201), core.StepUp()),
		core.Get("/portfolios", "", "Portfolios the caller may see", func(c *core.C) (core.Page[Portfolio], error) {
			if _, err := admitted(c); err != nil {
				return core.Page[Portfolio]{}, err
			}
			return core.List[Portfolio](c, "portfolios", visible, c.P.Workspace, c.P.Account, chief(c))
		}),
		core.Get("/portfolios/{id}", "", "Progress, deadlines, evidence and practices of a portfolio", dashboard),
		core.Put("/portfolios/{id}", "institution.manage", "Change a portfolio's budget or service level", changePortfolio, core.StepUp()),
		core.Post("/portfolios/{id}/access", "institution.manage", "Give or remove a person's place on a portfolio", grant, core.StepUp()),
		core.Get("/portfolios/{id}/access", "", "People on a portfolio", func(c *core.C) (core.Page[Access], error) {
			x, err := portfolio(c, c.ID("id"), "APPROVER")
			if err != nil {
				return core.Page[Access]{}, err
			}
			list, err := core.All[Access](c, `portfolio_access WHERE portfolio_id=$1 ORDER BY created_at LIMIT 200`, x.ID)
			return core.Page[Access]{Items: list}, err
		}),
		core.Post("/portfolios/{id}/close", "institution.manage", "Close a portfolio without open work", closePortfolio),

		core.Post("/standing-agreements", "institution.manage", "Propose prices and terms to a practice", propose, core.Status(201), core.StepUp()),
		core.Get("/standing-agreements", "", "Agreements of the workspace, on either side", func(c *core.C) (core.Page[Agreement], error) {
			return core.List[Agreement](c, "standing_agreements", "$1 IN (workspace_id,provider_id)", c.P.Workspace)
		}),
		core.Get("/standing-agreements/{id}", "", "One agreement", func(c *core.C) (Agreement, error) {
			return core.One[Agreement](c, "agreement", `standing_agreements WHERE id=$1 AND $2 IN (workspace_id,provider_id)`, c.ID("id"), c.P.Workspace)
		}),
		core.Post("/standing-agreements/{id}/answer", "mandate.accept", "Sign or decline the exact terms for the practice", signAgreement, core.StepUp()),
		core.Post("/standing-agreements/{id}/end", "mandate.accept", "End an agreement; signed mandates go on", endAgreement),

		core.Post("/portfolios/{id}/batches", "", "Check and import up to 1,000 assignments; dry_run stores nothing", func(c *core.C, in Import) (Preview, error) {
			x, err := portfolio(c, c.ID("id"), "REQUESTER")
			if err != nil {
				return Preview{}, err
			}
			inst, err := admitted(c)
			if err != nil {
				return Preview{}, err
			}
			return m.importRows(c, x, inst, in)
		}, core.Import()),
		core.Get("/portfolios/{id}/batches", "", "Batches of a portfolio", inside[Batch]("batches", "portfolio_id=$1")),
		core.Get("/portfolios/{id}/rows", "", "Assignments of a portfolio", listRows, core.Q("state", "Only this state"), core.Q("batch_id", "Only this batch")),
		core.Post("/batches/{id}/approve", "", "Start one exact batch; a second person does this", m.approve, core.StepUp()),
		core.Post("/batches/{id}/adopt", "", "Answer for a batch whose credential was revoked", adopt),
		core.Post("/batches/{id}/cancel", "", "Stop what has not been assigned", m.cancel),
		core.Post("/batch-rows/{id}/assign", "", "Choose the professional within the same rules", m.assign),
		core.Post("/batch-rows/{id}/retry", "", "Queue an assignment again", m.retry),

		core.Post("/portfolios/{id}/statements", "", "Gather the new charges of a portfolio", openStatement, core.Status(201)),
		core.Get("/portfolios/{id}/statements", "", "Statements of a portfolio", inside[Statement]("portfolio_statements", "portfolio_id=$1")),
		core.Get("/portfolio-statements/{id}", "", "One statement with a reference for each assignment", readStatement),
		core.Post("/portfolio-statements/{id}/approve", "finance.approve", "Approve every charge of one exact statement; each is paid on its own", m.approveStatement, core.StepUp()),
		core.Post("/portfolios/{id}/exports", "export.create", "Sign a list of delivered reports", m.export, core.Status(201)),
		core.Get("/portfolios/{id}/exports", "", "Exports of a portfolio", inside[ExportSummary]("portfolio_exports", "portfolio_id=$1")),
		core.Get("/portfolio-exports/{id}", "", "One signed export", readExport),
		core.Post("/portfolio-exports/{id}/revoke", "", "Stop an export from being read", revokeExport),

		core.Plain("POST", "/institution/api-clients", "institution.manage", "Create an API credential; its secret is shown once", createClient, core.StepUp(), core.Status(201)),
		core.Get("/institution/api-clients", "institution.manage", "API credentials without their secrets", managed[APIClient]("institution_clients")),
		core.Plain("POST", "/institution/api-clients/{id}/rotate", "institution.manage", "Replace a secret; the old one works for one more day", rotateClient, core.StepUp()),
		core.Post("/institution/api-clients/{id}/revoke", "institution.manage", "End a credential now and hold its batches", revokeClient),
		core.Plain("POST", "/institution/webhooks", "institution.manage", "Add a callback address; its signing secret is shown once", m.createHook, core.StepUp(), core.Status(201)),
		core.Get("/institution/webhooks", "institution.manage", "Callback addresses", managed[Webhook]("webhooks")),
		core.Plain("POST", "/institution/webhooks/{id}/verify", "institution.manage", "Ask the address to return a challenge", m.verifyHook),
		core.Plain("POST", "/institution/webhooks/{id}/rotate", "institution.manage", "Replace the signing secret; both sign for one more day", m.rotateHook, core.StepUp()),
		core.Post("/institution/webhooks/{id}/revoke", "institution.manage", "Stop a callback address", revokeHook),
		core.Get("/institution/webhooks/{id}/deliveries", "institution.manage", "Callbacks and their attempts", listDeliveries),
		core.Post("/institution/webhook-deliveries/{id}/replay", "institution.manage", "Send a finished callback again", replay),

		core.Post("/partner/v1/portfolios/{id}/batches", scopeSubmit, "Send a batch; people of the institution approve it", m.apiImport, core.ClientAPI(), core.Import()),
		core.Get("/partner/v1/batches/{id}", scopeRead, "One batch and its invalid rows", apiBatch, core.ClientAPI()),
		core.Get("/partner/v1/portfolios/{id}/rows", scopeRead, "Progress of assignments, without people or prices", apiRows, core.ClientAPI(), core.Q("state", "Only this state"), core.Q("batch_id", "Only this batch")),
		core.Get("/partner/v1/exports/{id}", scopeExport, "One signed export", apiExport, core.ClientAPI()),
	)
}
