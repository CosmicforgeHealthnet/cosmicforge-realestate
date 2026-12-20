package businesshttp

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

func (h *Handler) supplyPayer(ctx context.Context, id ids.ID, write bool) (context.Context, domainkit.SupplyRecord, error) {
	var rec domainkit.SupplyRecord
	var actor ids.ID
	e := database.WithTx(ctx, h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		cap, scope := "finance:read", "maintenance:read"
		if write {
			cap, scope = "finance:write", "maintenance:write"
		}
		t, _, e := h.authorize(ctx, tx, cap, "COMPANY", ids.Nil, write)
		if e != nil {
			return e
		}
		actor = t.Account
		rec, e = domainkit.LoadSupply(ctx, tx, t.Organisation, id, false)
		if e != nil {
			return e
		}
		if _, _, e = h.authorize(ctx, tx, scope, "PROPERTY", rec.Order.Property, write); e != nil {
			return e
		}
		if write {
			return h.supplyScope(ctx, tx, t, rec, false)
		}
		return nil
	})
	return requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(platform.DomainBusinessOperations), ID: actor}), rec, e
}
func (h *Handler) supplyCheckout(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in domainkit.SupplyCheckout
	if !decode(w, r, &in) {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 128 {
		reply(w, r, 0, nil, domainkit.SupplyConflict())
		return
	}
	ctx, rec, e := h.supplyPayer(r.Context(), id, true)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var out domainkit.SupplyCheckoutResult
	if rec.Order.Version == in.Version {
		out, e = rec.CheckoutSupply(ctx, h.SupplyPayments, platform.DomainBusinessOperations, "cosmicforge-ng", in, h.Auth.Service.Now())
		if e != nil {
			reply(w, r, 0, nil, e)
			return
		}
	}
	h.financeCommand(w, r, "supply-checkout:"+id.String(), "finance:write", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		current, e := domainkit.LoadSupply(ctx, tx, t.Organisation, id, true)
		if e != nil {
			return 0, nil, e
		}
		if _, _, e = h.authorize(ctx, tx, "maintenance:write", "PROPERTY", current.Order.Property, true); e != nil {
			return 0, nil, e
		}
		if e = current.ApplySupplyPayment(in.Version, out.SupplyPayment); e != nil {
			return 0, nil, e
		}
		return 200, out, h.saveSupply(ctx, tx, t, current, current.Order.State)
	})
}
func (h *Handler) supplyPayment(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	ctx, rec, e := h.supplyPayer(r.Context(), id, false)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	out, e := rec.ReadSupplyPayment(ctx, h.SupplyPayments, platform.DomainBusinessOperations, "cosmicforge-ng")
	w.Header().Set("Cache-Control", "private, no-store")
	reply(w, r, 200, out, e)
}
