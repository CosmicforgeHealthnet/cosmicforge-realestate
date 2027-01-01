package engagements

import (
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

var (
	// RequestChanged tells the source of a request where it stands.
	RequestChanged = core.Event("professional.request.changed.v1", "request", map[string]any{"request_id": core.UUID, "workspace_id": core.UUID, "service": core.Str, "state": core.Str, "party_domain": core.Str, "party_id": core.NUUID, "party_org": core.NUUID, "origin_type": core.Str, "origin_id": core.UUID})
	// MandateChanged announces an agreed, paused or ended mandate.
	MandateChanged = core.Event("professional.mandate.changed.v1", "mandate", map[string]any{"mandate_id": core.UUID, "workspace_id": core.UUID, "request_id": core.NUUID, "service": core.Str, "state": core.Str, "party_domain": core.Str, "party_id": core.NUUID, "party_org": core.NUUID, "origin_type": core.Str, "origin_id": core.UUID, "property_ref": core.NUUID, "lead_id": core.UUID, "terms_digest": core.Digest})
)

func init() {
	core.Machine("clients", "ACTIVE>INACTIVE,INACTIVE>ACTIVE,ACTIVE>ARCHIVED,INACTIVE>ARCHIVED")
	core.Machine("leads", "NEW>QUALIFIED,NEW>PROPOSED,NEW>LOST,QUALIFIED>PROPOSED,QUALIFIED>LOST,PROPOSED>WON,PROPOSED>LOST,LOST>NEW")
	core.Machine("service_requests", "OPEN>QUOTED,OPEN>DECLINED,OPEN>REFERRED,OPEN>WITHDRAWN,OPEN>EXPIRED,QUOTED>OPEN,QUOTED>ACCEPTED,QUOTED>DECLINED,QUOTED>REFERRED,QUOTED>WITHDRAWN,QUOTED>EXPIRED")
	core.Machine("quotes", "DRAFT>ISSUED,DRAFT>WITHDRAWN,ISSUED>ACCEPTED,ISSUED>DECLINED,ISSUED>WITHDRAWN,ISSUED>EXPIRED,ISSUED>SUPERSEDED")
	core.Machine("mandates", "PENDING>ACTIVE,PENDING>TERMINATED,PENDING>EXPIRED,ACTIVE>PAUSED,PAUSED>ACTIVE,ACTIVE>COMPLETED,ACTIVE>TERMINATED,PAUSED>TERMINATED,ACTIVE>EXPIRED,PAUSED>EXPIRED,EXPIRED>ACTIVE,COMPLETED>CLOSED,TERMINATED>CLOSED,EXPIRED>CLOSED")
	core.Machine("mandate_changes", "PROPOSED>ACCEPTED,PROPOSED>DECLINED,PROPOSED>WITHDRAWN")
}

// Module runs engagements; the hooks let other modules react in the same
// transaction.
type Module struct {
	Ended      []func(c *core.C, v Mandate) error
	Completing []func(c *core.C, v Mandate) error
	Left       []func(c *core.C, v Mandate, account ids.ID) error
}

// WithToken adds the private access link to a body.
type WithToken[T any] struct {
	Token
	Input T `json:"input"`
}

// WithAccount leaves out the private-link variants of routes that need a
// client with an account.
func WithAccount(routes ...[]core.Route) []core.Route {
	return slices.DeleteFunc(slices.Concat(routes...), func(r core.Route) bool { return r.Audience == core.Public })
}

// Both declares one client command for the services whose users are clients,
// for off-platform clients with a private access link, and for firms that
// commission other practices. They differ only in how the client is proven.
func Both[In, Out any](path, summary string, fn func(*core.C, Party, In) (Out, error), opts ...core.Option) []core.Route {
	return BothX(path, summary, nil, func(c *core.C, p Party, in In, _ core.None) (Out, error) { return fn(c, p, in) }, opts...)
}

// BothX is Both with a step that calls other services before the
// transaction opens.
func BothX[In, X, Out any](path, summary string, pre func(*core.C, Party, In) (X, error), fn func(*core.C, Party, In, X) (Out, error), opts ...core.Option) []core.Route {
	run := func(c *core.C, p Party, in In) (x X, err error) {
		if pre != nil {
			x, err = pre(c, p, in)
		}
		return x, err
	}
	firm := core.PostX("/commissions"+path, CommissionPermission, summary+" (as a commissioning firm)", func(c *core.C, in In) (x X, err error) {
		p, err := FromFirm(c)
		if err == nil {
			x, err = run(c, p, in)
		}
		return x, err
	}, func(c *core.C, in In, x X) (out Out, err error) {
		p, err := FromFirm(c)
		if err == nil {
			out, err = fn(c, p, in, x)
		}
		return out, err
	}, opts...)
	return []core.Route{
		firm,
		core.PostX("/professionals"+path, "", summary, func(c *core.C, in In) (x X, err error) {
			p, err := FromService(c)
			if err == nil {
				x, err = run(c, p, in)
			}
			return x, err
		}, func(c *core.C, in In, x X) (out Out, err error) {
			p, err := FromService(c)
			if err == nil {
				out, err = fn(c, p, in, x)
			}
			return out, err
		}, append(slices.Clone(opts), Sources)...),
		core.Plain("POST", "/client-access"+path, "", summary+" (private link)", func(c *core.C, in WithToken[In]) (out Out, err error) {
			p, err := FromToken(c, in.Token)
			if err != nil {
				return out, err
			}
			x, err := run(c, p, in.Input)
			if err != nil {
				return out, err
			}
			err = c.InTx(func() error {
				// The link may have been withdrawn while other services answered.
				if p, err = FromToken(c, in.Token); err == nil {
					out, err = fn(c, p, in.Input, x)
				}
				return err
			})
			return out, err
		}, append(slices.Clone(opts), core.Anonymous())...),
	}
}

// Reads declares a client read; an off-platform client posts the token.
func Reads[Out any](path, summary string, fn func(*core.C, Party) (Out, error), opts ...core.Option) []core.Route {
	return []core.Route{
		core.Get("/commissions"+path, CommissionPermission, summary+" (as a commissioning firm)", func(c *core.C) (Out, error) {
			p, err := FromFirm(c)
			if err != nil {
				var zero Out
				return zero, err
			}
			return fn(c, p)
		}, opts...),
		core.Get("/professionals"+path, "", summary, func(c *core.C) (Out, error) {
			p, err := FromService(c)
			if err != nil {
				var zero Out
				return zero, err
			}
			return fn(c, p)
		}, append(slices.Clone(opts), Sources)...),
		core.Plain("POST", "/client-access"+path+"/read", "", summary+" (private link)", func(c *core.C, in Token) (Out, error) {
			p, err := FromToken(c, in)
			if err != nil {
				var zero Out
				return zero, err
			}
			return fn(c, p)
		}, append(slices.Clone(opts), core.Anonymous())...),
	}
}

func filter[T any](table, order string) func(*core.C) (core.Page[T], error) {
	return func(c *core.C) (core.Page[T], error) {
		s := c.Query("state")
		return core.List[T](c, table, "workspace_id=$1 AND ($2='' OR state=$2)"+order, c.P.Workspace, s)
	}
}

// Routes declares the engagement API.
func (m *Module) Routes() []core.Route {
	state := core.Q("state", "Only this state.")
	partyRead := func(c *core.C, p Party) (RequestDetail, error) {
		r, err := partyRequest(c, p, c.ID("id"), false)
		if err != nil {
			return RequestDetail{}, err
		}
		return m.detail(c, r, true)
	}
	out := slices.Concat(m.managedRoutes(), fileRoutes(), core.Tagged("Clients and leads",
		core.Get("/clients", "client.view", "List clients", filter[Client]("clients", ""), state, core.Paging()),
		core.Get("/clients/{id}", "client.view", "One client", func(c *core.C) (Client, error) { return core.Own[Client](c, "clients", "client", c.ID("id")) }),
		core.Post("/clients", "client.manage", "Add an off-platform client; no platform identity is created", m.createClient, core.Status(201)),
		core.Put("/clients/{id}", "client.manage", "Change a client", m.updateClient),
		core.Post("/clients/{id}/state", "client.manage", "Activate, deactivate or archive a client", m.moveClient),
		core.Plain("POST", "/clients/{id}/access", "client.manage", "Create a private access link; the previous one stops working", m.grantAccess, core.Status(201)),
		core.Delete("/clients/{id}/access", "client.manage", "Withdraw the private access link", m.revokeAccess),
		core.Get("/leads", "client.view", "List leads", filter[Lead]("leads", ""), state, core.Paging()),
		core.Post("/leads", "client.manage", "Add a lead", m.createLead, core.Status(201)),
		core.Put("/leads/{id}", "client.manage", "Change a lead", m.updateLead),
		core.Post("/leads/{id}/state", "client.manage", "Move a lead through the pipeline", m.moveLead),
	), core.Tagged("Requests and quotes",
		core.Get("/requests", "engagement.view", "List requests", filter[Request]("service_requests", ""), state, core.Paging()),
		core.Get("/requests/{id}", "engagement.view", "A request with quotes, messages and conflict outcome", func(c *core.C) (RequestDetail, error) {
			r, err := core.Own[Request](c, "service_requests", "request", c.ID("id"))
			if err != nil {
				return RequestDetail{}, err
			}
			return m.detail(c, r, false)
		}),
		core.Post("/requests", "engagement.manage", "Record an instruction from one of your clients", m.direct, core.Status(201)),
		core.Post("/requests/{id}/messages", "engagement.quote", "Ask or answer a clarification", m.providerMessage, core.Status(201)),
		core.Post("/requests/{id}/assign", "engagement.manage", "Name the professional who handles a request", m.assign),
		core.Post("/requests/{id}/answer", "engagement.quote", "Decline a request or refer it to another profession", m.answer),
		core.Post("/requests/{id}/conflicts", "conflict.declare", "Declare interests; existing work is searched as well", m.declare, core.Status(201)),
		core.Get("/requests/{id}/conflicts", "engagement.view", "Conflict checks of a request", func(c *core.C) (core.Page[Conflict], error) {
			return core.List[Conflict](c, "conflict_checks", "workspace_id=$1 AND request_id=$2", c.P.Workspace, c.ID("id"))
		}, core.Paging()),
		core.Post("/requests/{id}/quotes", "engagement.quote", "Draft a quote revision", m.draftQuote, core.Status(201)),
		core.Post("/quotes/{id}/issue", "engagement.quote", "Issue a quote; the terms are then fixed", m.issueQuote),
		core.Post("/quotes/{id}/withdraw", "engagement.quote", "Withdraw a quote", m.withdrawQuote),
	), core.Tagged("Mandates",
		core.Get("/mandates", "engagement.view", "List mandates I work on, or all with the right role", func(c *core.C) (core.Page[Mandate], error) {
			return core.List[Mandate](c, "mandates", "workspace_id=$1 AND ($2='' OR state=$2) AND ($3 OR EXISTS(SELECT 1 FROM mandate_members k WHERE k.mandate_id=mandates.id AND k.account_id=$4 AND k.active))", c.P.Workspace, c.Query("state"), c.P.Can("engagement.view_all"), c.P.Account)
		}, state, core.Paging()),
		core.Get("/mandates/{id}", "engagement.view", "One mandate with its team and changes", func(c *core.C) (MandateDetail, error) {
			v, err := Working(c, c.ID("id"), false)
			if err != nil {
				return MandateDetail{}, err
			}
			return m.view(c, v)
		}),
		core.Post("/mandates/{id}/accept", "mandate.accept", "Accept the exact terms the client agreed to", m.sign, core.StepUp()),
		core.Post("/mandates/{id}/refuse", "mandate.accept", "Refuse a mandate that nobody has signed", m.refuse),
		core.Post("/mandates/from-source", "mandate.accept", "Work on an accepted Owner or Business appointment here", m.bind, core.Status(201)),
		core.Post("/mandates/{id}/members", "engagement.manage", "Add a professional, change their part or name another lead", m.addMember),
		core.Delete("/mandates/{id}/members/{account_id}", "engagement.manage", "Remove a professional; their access ends at once", m.removeMember),
		core.Post("/mandates/{id}/changes", "engagement.quote", "Propose more scope, fee, expenses or time", m.propose, core.Status(201)),
		core.Post("/mandates/{id}/changes/{change_id}/withdraw", "engagement.quote", "Withdraw a proposal", m.withdrawChange),
		core.Post("/mandates/{id}/resume", "engagement.manage", "Resume a paused mandate once authority is current", m.resume),
		core.Post("/mandates/{id}/end", "mandate.accept", "Complete or terminate a mandate", m.end),
	), core.Tagged("Clients of professionals",
		core.Post("/professionals/requests", "", "Ask a listed professional or firm for a quote", func(c *core.C, in Invitation) (Request, error) {
			p, err := FromService(c)
			if err != nil {
				return Request{}, err
			}
			return m.invite(c, p, in)
		}, Sources, core.Status(201)),
		core.Post("/commissions/requests", CommissionPermission, "Ask a listed professional or firm for a quote (as a commissioning firm)", func(c *core.C, in Invitation) (Request, error) {
			p, err := FromFirm(c)
			if err != nil {
				return Request{}, err
			}
			return m.invite(c, p, in)
		}, core.Status(201)),
	))
	client := slices.Concat(
		Reads("/requests", "List my requests", func(c *core.C, p Party) (core.Page[Request], error) {
			cond, args := p.Match(1)
			return core.List[Request](c, "service_requests", cond, args...)
		}, core.Paging()),
		Reads("/requests/{id}", "One request with its issued quotes", partyRead),
		Reads("/requests/{id}/conflict", "The conflict disclosure of a request", func(c *core.C, p Party) (Conflict, error) {
			r, err := partyRequest(c, p, c.ID("id"), false)
			if err != nil {
				return Conflict{}, err
			}
			return core.One[Conflict](c, "conflict disclosure", `conflict_checks WHERE request_id=$1 ORDER BY id DESC LIMIT 1`, r.ID)
		}),
		Both("/requests/{id}/messages", "Ask or answer a clarification", func(c *core.C, p Party, in MessageInput) (Message, error) {
			r, err := partyRequest(c, p, c.ID("id"), true)
			if err != nil {
				return Message{}, err
			}
			return m.message(c, r, "CLIENT", "Client", in.Body)
		}, core.Status(201)),
		Both("/requests/{id}/withdraw", "Withdraw a request", func(c *core.C, p Party, in Reason) (Request, error) {
			r, err := partyRequest(c, p, c.ID("id"), true)
			if err != nil {
				return r, err
			}
			return m.closeRequest(c, r, "WITHDRAWN", in.Reason, "WITHDRAWN")
		}),
		Both("/requests/{id}/conflict/waive", "Consent to a disclosed conflict that may be waived", func(c *core.C, p Party, in Waiver) (Conflict, error) {
			r, err := partyRequest(c, p, c.ID("id"), true)
			if err != nil {
				return Conflict{}, err
			}
			return m.waive(c, r, in, p.Name())
		}),
		Both("/quotes/{id}/accept", "Accept one exact quote; this does not authorise a payment", func(c *core.C, p Party, in Accept) (Mandate, error) { return m.accept(c, p, c.ID("id"), in) }, core.Status(201)),
		Both("/quotes/{id}/decline", "Decline a quote", func(c *core.C, p Party, in Reason) (Request, error) { return m.decline(c, p, c.ID("id"), in) }),
		Reads("/mandates", "List my mandates", func(c *core.C, p Party) (core.Page[Mandate], error) {
			cond, args := p.MatchMandates(1)
			return core.List[Mandate](c, "mandates", cond, args...)
		}, core.Paging()),
		Reads("/mandates/{id}", "One mandate with its team and changes", func(c *core.C, p Party) (MandateDetail, error) {
			v, err := ForParty(c, p, c.ID("id"), false)
			if err != nil {
				return MandateDetail{}, err
			}
			return m.view(c, v)
		}),
		Both("/mandates/{id}/changes/{change_id}/answer", "Accept or decline one exact change", m.answerChange),
		Both("/mandates/{id}/terminate", "End a mandate", m.partyTerminate),
	)
	return append(out, core.Tagged("Clients of professionals", client...)...)
}
