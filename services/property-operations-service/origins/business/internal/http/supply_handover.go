package businesshttp

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (h *Handler) supplyHandover(w http.ResponseWriter, r *http.Request) {
	id, e := pathCommercialID(r)
	if e != nil {
		reply(w, r, 0, nil, e)
		return
	}
	var in domainkit.SupplyHandoverInput
	if !decode(w, r, &in) {
		return
	}
	h.financeCommand(w, r, "supply-handover:"+id.String(), "finance:approve", true, in, func(ctx context.Context, tx pgx.Tx, t tenant, _ workforce.Target) (int, any, error) {
		rec, e := domainkit.LoadSupply(ctx, tx, t.Organisation, id, true)
		if e != nil {
			return 0, nil, e
		}
		o := rec.Order
		if _, _, e = h.authorize(ctx, tx, "maintenance:write", "PROPERTY", o.Property, true); e != nil {
			return 0, nil, e
		}
		now := h.Auth.Service.Now()
		if e = rec.Handover(in, now); e != nil {
			return 0, nil, e
		}
		if in.Action == "GRANT" {
			if e = h.supplyScope(ctx, tx, t, rec, false); e != nil {
				return 0, nil, e
			}
			old, e := opsGet[OpsRecord](ctx, tx, "manager_assignment_refs", t.Organisation, rec.Grant.Assignment)
			if e != nil {
				return 0, nil, e
			}
			if old.State != "REVOKED" && old.State != "EXPIRED" && (old.EndsAt == nil || now.Before(*old.EndsAt)) {
				return 0, nil, managedDenied()
			}
			v := in.Target
			a, e := h.liveManagerAssignment(ctx, tx, t.Organisation, v.Assignment, v.Manager, o.Property, "maintenance:write")
			if e != nil {
				return 0, nil, e
			}
			if v.PermissionVersion != a.Version || v.Expires.After(*a.EndsAt) || a.StartsAt != nil && now.Before(*a.StartsAt) {
				return 0, nil, managedDenied()
			}
		}
		return 200, rec.Order, h.saveSupply(ctx, tx, t, rec, o.State)
	})
}
func (h *Handler) managerSupplyHandovers(w http.ResponseWriter, r *http.Request, org, assignment, manager, property ids.ID) {
	var items []domainkit.SupplyHandoverStatus
	now := h.Auth.Service.Now()
	e := withServiceTx(r.Context(), h, func(ctx context.Context, tx pgx.Tx) error {
		a, e := h.liveManagerAssignment(ctx, tx, org, assignment, manager, property, "maintenance:write")
		if e != nil {
			return e
		}
		if a.StartsAt != nil && now.Before(*a.StartsAt) {
			return managedDenied()
		}
		t := tenant{Organisation: org}
		if e = tx.QueryRow(ctx, "SELECT state FROM organisations WHERE id=$1 FOR SHARE", org).Scan(&t.State); e != nil {
			return e
		}
		if e = h.commercialGate(ctx, tx, t, property); e != nil {
			return e
		}
		items, e = domainkit.SupplyHandovers(ctx, tx, org, property, assignment, manager, a.Version, now)
		return e
	})
	w.Header().Set("Cache-Control", "private, no-store")
	reply(w, r, 200, map[string]any{"items": items, "property_id": property, "delegation_id": assignment, "read_at": now}, e)
}
