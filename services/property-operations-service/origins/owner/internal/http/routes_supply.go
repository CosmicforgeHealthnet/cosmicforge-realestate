package http

import (
	"encoding/json"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

func supplyRoutes() []Route {
	const base = "/supply/orders"
	const tag = "Property supply"
	photo := Query(base+"/{id}/visit/evidence", "supplyVisitEvidence", tag, "Review a scanned photo for the current service report with recent authentication", func(c *Call, in *domainkit.SupplyVisitPhoto) (domainkit.VisitLink, error) {
		return c.S.SupplyVisitPhoto(c.Ctx, c.Subj, c.ID("id"), *in)
	}).SteppedUp()
	handler := photo.handler
	photo.handler = func(h *Handler, rt Route) http.HandlerFunc {
		next := handler(h, rt)
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			next(w, r)
		}
	}
	return []Route{
		Get("/resident-visits/{id}/authority", "residentVisitAuthority", "_Supply authority", "Provider checks the delegated Marketplace guest or tenant and approved unit visits", func(c *Call) (domainkit.ResidentAuthority, error) {
			before, e := c.QueryID("before")
			if e != nil {
				return domainkit.ResidentAuthority{}, e
			}
			command, e := c.QueryID("command_id")
			if e != nil {
				return domainkit.ResidentAuthority{}, e
			}
			return c.S.ResidentVisitAuthority(c.Ctx, c.Subj, c.ID("id"), c.Query("relationship"), before, command)
		}).Q(Param{Name: "relationship", Required: true}, Param{Name: "before"}, Param{Name: "command_id"}).Internal(),
		Get("/procurement/requests/{id}", "readOwnerRFQGrant", "_Supply authority", "Read the approved owner tender through the signed supplier service", func(c *Call) (domainkit.SupplyRFQ, error) { return c.S.RFQGrant(c.Ctx, c.Subj, c.ID("id")) }).Internal(),
		Command("POST", "/supply/rfqs", "proposeOwnerRFQ", tag, "Propose a property tender and request consent from active co-owners", 201, func(c *Call, in *usecases.OwnerRFQInput) (usecases.OwnerRFQ, error) {
			return c.S.ProposeRFQ(c.Ctx, c.Subj, *in)
		}).SteppedUp(),
		Get("/supply/rfqs/{id}", "readOwnerRFQ", tag, "Read an authorized tender or inspect the pending terms for consent", func(c *Call) (usecases.OwnerRFQ, error) { return c.S.ReadRFQ(c.Ctx, c.Subj, c.ID("id")) }),
		Command("POST", "/supply/rfqs/{id}/authorize", "approveOwnerRFQ", tag, "Authorize the exact tender digest after current ownership and co-owner checks", 200, func(c *Call, in *usecases.RFQApproval) (usecases.OwnerRFQ, error) {
			return c.S.ApproveRFQ(c.Ctx, c.Subj, c.ID("id"), *in)
		}).SteppedUp(),
		CommandPre("POST", "/supply/rfqs/{id}/reconcile", "reconcileOwnerRFQ", tag, "Publish an approved tender and confirm the current signed offers", 200,
			func(c *Call, in *usecases.SupplyRefresh) (*domainkit.SupplyRFQStatus, error) {
				return c.S.FetchRFQ(c.Ctx, c.Subj, c.ID("id"), *in)
			},
			func(c *Call, in *usecases.SupplyRefresh, p *domainkit.SupplyRFQStatus) (usecases.OwnerRFQ, error) {
				return c.S.ObserveRFQ(c.Ctx, c.Subj, c.ID("id"), *in, p)
			}).SteppedUp(),
		Get("/managed/properties/{property_id}/supply-handovers", "managerSupplyHandovers", tagInternal, "Read redacted residual orders for the active replacement mandate", func(c *Call) ([]domainkit.SupplyHandoverStatus, error) {
			id, e := c.QueryID("assignment_id")
			if e != nil {
				return nil, e
			}
			return c.S.ManagedSupplyHandovers(c.Ctx, c.Subj, c.ID("property_id"), id)
		}).Q(Param{Name: "assignment_id", Required: true}).Internal(),
		Command("POST", base+"/{id}/handover", "handoverSupply", tag, "Grant or revoke status visibility for a replacement manager", 200, func(c *Call, in *domainkit.SupplyHandoverInput) (domainkit.SupplyOrder, error) {
			return c.S.HandoverSupply(c.Ctx, c.Subj, c.ID("id"), *in)
		}).SteppedUp(),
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
		Get(base+"/{id}", "readSupply", tag, "Review supply grant, quote, delivery and remedy history", func(c *Call) (domainkit.SupplyOrder, error) { return c.S.ReadSupply(c.Ctx, c.Subj, c.ID("id")) }),
		Command("POST", base, "requestSupply", tag, "Propose a property purchase, rental, service, return or warranty claim with principal consent", 201, func(c *Call, in *domainkit.SupplyInput) (domainkit.SupplyOrder, error) {
			return c.S.ProposeSupply(c.Ctx, c.Subj, *in)
		}).SteppedUp(),
		Command("POST", base+"/{id}/authorize", "authorizeSupply", tag, "Authorize terms, accept a quote, delivery or remedy, dispute or cancel", 200, func(c *Call, in *domainkit.SupplyReview) (domainkit.SupplyOrder, error) {
			return c.S.ReviewSupply(c.Ctx, c.Subj, c.ID("id"), *in)
		}).SteppedUp(),
		Get(base+"/{id}/visit/feedback", "readSupplyFeedback", tag, "Read your feedback, complaint decisions and appeal status for this booking", func(c *Call) (domainkit.SupplyFeedbackReceipt, error) {
			return c.S.SupplyFeedback(c.Ctx, c.Subj, c.ID("id"), nil, "")
		}).SteppedUp(),
		CommandPre("POST", base+"/{id}/visit/feedback", "submitSupplyFeedback", tag, "Submit a review, complaint or appeal for the current booked inspection", 202,
			func(c *Call, in *domainkit.SupplyFeedbackInput) (domainkit.SupplyFeedbackReceipt, error) {
				return c.S.SupplyFeedback(c.Ctx, c.Subj, c.ID("id"), in, c.DownstreamKey("property-supply-feedback"))
			},
			func(c *Call, in *domainkit.SupplyFeedbackInput, out domainkit.SupplyFeedbackReceipt) (domainkit.SupplyFeedbackReceipt, error) {
				return c.S.BindSupplyFeedback(c.Ctx, c.Subj, c.ID("id"), out)
			}).SteppedUp(),
		Get(base+"/{id}/visit", "supplyVisit", tag, "Read current booked work and report counts with recent authentication", func(c *Call) (domainkit.SupplyVisit, error) {
			return c.S.SupplyVisit(c.Ctx, c.Subj, c.ID("id"))
		}).SteppedUp(),
		photo,
		CommandPre("POST", base+"/{id}/visit", "decideSupplyVisit", tag, "Authorize or revoke entry, report no-show, accept exact work or request rework", 200,
			func(c *Call, in *domainkit.SupplyVisitCommand) (domainkit.VisitReceipt, error) {
				return c.S.DecideSupplyVisit(c.Ctx, c.Subj, c.ID("id"), *in, c.DownstreamKey("property-supply-visit"))
			},
			func(c *Call, in *domainkit.SupplyVisitCommand, out domainkit.VisitReceipt) (domainkit.VisitReceipt, error) {
				return c.S.BindSupplyVisit(c.Ctx, c.Subj, c.ID("id"), out)
			}).SteppedUp(),
		Get(base+"/{id}/payment", "supplyPayment", tag, "Read collection, funding, allocation, reversal and settlement status", func(c *Call) (domainkit.SupplyPayment, error) { return c.S.SupplyPayment(c.Ctx, c.Subj, c.ID("id")) }),
		CommandPre("POST", base+"/{id}/checkout", "checkoutSupply", tag, "Lock the authorized supplier invoice and initiate payment", 200,
			func(c *Call, in *domainkit.SupplyCheckout) (domainkit.SupplyCheckoutResult, error) {
				return c.S.SupplyCheckout(c.Ctx, c.Subj, c.ID("id"), *in)
			},
			func(c *Call, in *domainkit.SupplyCheckout, p domainkit.SupplyCheckoutResult) (domainkit.SupplyCheckoutResult, error) {
				return c.S.BindSupplyCheckout(c.Ctx, c.Subj, c.ID("id"), *in, p)
			}).SteppedUp(),
		CommandPre("POST", base+"/{id}/reconcile", "reconcileSupply", tag, "Reconcile a signed supplier receipt and request allocation after verified funding", 200,
			func(c *Call, in *usecases.SupplyRefresh) (domainkit.SupplyObservation, error) {
				return c.S.FetchSupply(c.Ctx, c.Subj, c.ID("id"), *in)
			},
			func(c *Call, in *usecases.SupplyRefresh, p domainkit.SupplyObservation) (domainkit.SupplyOrder, error) {
				return c.S.ObserveSupply(c.Ctx, c.Subj, c.ID("id"), *in, p)
			}).SteppedUp(),
	}
}
