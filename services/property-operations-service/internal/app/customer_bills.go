package app

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// biller is the side of a deal that a customer owes something.
type biller[B, C any] interface {
	CustomerBill(ctx context.Context, customer ids.ID, kind string, id ids.ID) (B, error)
	StartCustomerPayment(ctx context.Context, customer ids.ID, kind string, id ids.ID, in C) (B, error)
}

// mountCustomerBills lets a customer of an owner or a company read and pay
// what they agreed to pay. The amount and the parties are the agreement's.
// Nothing here says that money arrived: payment-service does.
func mountCustomerBills(r chi.Router, rt *domainkit.Runtime, personal *owner.Origin, enterprise *business.API) {
	r.Group(func(r chi.Router) {
		r.Use(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderAuthorization), serviceauth.RequireCaller(platform.MarketplaceService), httpx.MaxBody(domainkit.MaxBody))
		billsOf[owner.CustomerBill, owner.CustomerCheckout](r, rt, platform.DomainIndividualOwner, personal)
		billsOf[business.CustomerBill, business.CustomerCheckout](r, rt, platform.DomainBusinessOperations, enterprise)
	})
}

func billsOf[B, C any](r chi.Router, rt *domainkit.Runtime, domain platform.Domain, side biller[B, C]) {
	base := desk + "/bills/" + string(domain) + "/{kind}/{id}"
	r.Get(base, show(func(ctx context.Context, r *http.Request, a asked) (any, error) {
		return side.CustomerBill(ctx, a.who, chi.URLParam(r, "kind"), a.id)
	}, "id"))
	r.Post(base+"/payment", func(w http.ResponseWriter, r *http.Request) {
		a, err := customerAsks(r, "id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		kind := chi.URLParam(r, "kind")
		var in C
		var bill B
		rt.CommandWithPre(w, r, "customer.bill:"+string(domain)+":"+kind+":"+a.id.String(), &in, func(ctx context.Context) (err error) {
			bill, err = side.StartCustomerPayment(ctx, a.who, kind, a.id, in)
			return err
		}, func(ctx context.Context, _ pgx.Tx) (domainkit.Change, error) {
			out := domainkit.Change{Status: http.StatusOK, Body: bill, Audit: &audit.Event{Action: "customer.bill_opened", TargetType: kind, TargetID: a.id, Changes: map[string]any{"source_domain": string(domain)}}}
			var err error
			out.Events, err = customerChanged(ctx, rt, a.id, a.who)
			return out, err
		})
	})
}
