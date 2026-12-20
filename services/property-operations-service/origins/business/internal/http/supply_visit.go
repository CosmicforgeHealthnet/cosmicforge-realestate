package businesshttp

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// Check current authority on every access. Even evidence reads expose private
// site details, so require step-up and the same scope as a supply command.
func (h *Handler) supplyVisitScope(w http.ResponseWriter, r *http.Request) (context.Context, domainkit.SupplyRecord, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return nil, domainkit.SupplyRecord{}, false
	}
	ctx, rec, e := h.supplyPayer(r.Context(), id, true)
	if e != nil {
		reply(w, r, 0, nil, e)
		return nil, rec, false
	}
	return requestcontext.WithOrganization(ctx, rec.Principal), rec, true
}
func (h *Handler) supplyVisit(w http.ResponseWriter, r *http.Request) {
	ctx, rec, ok := h.supplyVisitScope(w, r)
	if !ok {
		return
	}
	v, e := rec.Order.ReadVisit(ctx, h.Suppliers)
	reply(w, r, 200, v, e)
}
func (h *Handler) supplyVisitPhoto(w http.ResponseWriter, r *http.Request) {
	ctx, rec, ok := h.supplyVisitScope(w, r)
	if !ok {
		return
	}
	var in domainkit.SupplyVisitPhoto
	if !decode(w, r, &in) {
		return
	}
	v, e := rec.Order.ReadVisitPhoto(ctx, h.Suppliers, in, h.Auth.Service.Now)
	reply(w, r, 200, v, e)
}
func (h *Handler) supplyVisitDecision(w http.ResponseWriter, r *http.Request) {
	ctx, rec, ok := h.supplyVisitScope(w, r)
	if !ok {
		return
	}
	var in domainkit.SupplyVisitCommand
	if !decode(w, r, &in) {
		return
	}
	id := rec.Order.ID
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 8 || len(key) > 128 {
		reply(w, r, 0, nil, domainkit.SupplyConflict())
		return
	}
	review := in.Action == "ACCEPT" || in.Action == "REWORK"
	if review {
		if _, _, e := h.authorize(r.Context(), h.Auth.Service.Pool, "maintenance:approve", "PROPERTY", rec.Order.Property, true); e != nil {
			reply(w, r, 0, nil, e)
			return
		}
	}
	// No organisation lock is held during the signed supplier call. Its receipt
	// can be replayed if saving the source observation is interrupted.
	op := "supply-visit:" + id.String() + ":" + in.Action
	receipt, e := rec.Order.DecideVisit(ctx, h.Suppliers, in, security.SHA256Hex([]byte(rec.Principal.String()+"|"+op+"|"+key)))
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	h.financeCommand(w, r, op, "finance:write", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		current, e := domainkit.LoadSupply(ctx, tx, t.Organisation, id, true)
		if e != nil {
			return 0, nil, e
		}
		if _, _, e = h.authorize(ctx, tx, "maintenance:write", "PROPERTY", current.Order.Property, true); e != nil {
			return 0, nil, e
		}
		if review {
			if _, _, e = h.authorize(ctx, tx, "maintenance:approve", "PROPERTY", current.Order.Property, true); e != nil {
				return 0, nil, e
			}
		}
		if e = h.supplyScope(ctx, tx, t, current, false); e != nil {
			return 0, nil, e
		}
		if e = current.BindVisit(receipt); e != nil {
			return 0, nil, e
		}
		return 200, receipt, h.saveSupply(ctx, tx, t, current, current.Order.State)
	})
}
