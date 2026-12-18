package http

import (
	"encoding/json"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

func supplyRoutes() []Route {
	const base = "/supply/orders"
	const tag = "Property supply"
	return []Route{
		Get("/supply/catalogue", "supplyCatalogue", tag, "Browse published products, services, equipment or vendors", func(c *Call) (json.RawMessage, error) {
			id, e := c.QueryID("property_id")
			if e != nil {
				return nil, e
			}
			return c.S.SupplyCatalogue(c.Ctx, c.Subj, id, c.Query("kind"), c.R.URL.Query())
		}).Q(Param{Name: "property_id", Required: true}, Param{Name: "kind", Required: true}, Param{Name: "cursor"}, Param{Name: "q"}, Param{Name: "region"}),
		Get(base, "listSupply", tag, "Direct and manager orders with last checked supplier status", func(c *Call) ([]domainkit.SupplyOrder, error) {
			id, e := c.QueryID("property_id")
			if e != nil {
				return nil, e
			}
			cursor, e := c.QueryID("cursor")
			if e != nil {
				return nil, e
			}
			return c.S.ListSupply(c.Ctx, c.Subj, id, cursor)
		}).Q(Param{Name: "property_id", Required: true}, Param{Name: "cursor"}),
		Get(base+"/{id}", "readSupply", tag, "Review supply grant, current quote and delivery history", func(c *Call) (domainkit.SupplyOrder, error) { return c.S.ReadSupply(c.Ctx, c.Subj, c.ID("id")) }),
		Command("POST", base, "requestSupply", tag, "Propose a property purchase, rental or service and request principal consents", 201, func(c *Call, in *domainkit.SupplyInput) (domainkit.SupplyOrder, error) {
			return c.S.ProposeSupply(c.Ctx, c.Subj, *in)
		}).SteppedUp(),
		Command("POST", base+"/{id}/authorize", "authorizeSupply", tag, "Authorize exact terms, accept a quote or delivery, dispute or cancel", 200, func(c *Call, in *domainkit.SupplyReview) (domainkit.SupplyOrder, error) {
			return c.S.ReviewSupply(c.Ctx, c.Subj, c.ID("id"), *in)
		}).SteppedUp(),
		CommandPre("POST", base+"/{id}/reconcile", "reconcileSupply", tag, "Forward a durable approval and reconcile the signed supplier receipt", 200,
			func(c *Call, in *usecases.SupplyRefresh) (domainkit.SupplyStatus, error) {
				return c.S.FetchSupply(c.Ctx, c.Subj, c.ID("id"), *in)
			},
			func(c *Call, in *usecases.SupplyRefresh, p domainkit.SupplyStatus) (domainkit.SupplyOrder, error) {
				return c.S.ObserveSupply(c.Ctx, c.Subj, c.ID("id"), *in, p)
			}).SteppedUp(),
	}
}
