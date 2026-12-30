package businesshttp

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func businessPassport(property ids.ID) passport.Property {
	return passport.Property{Source: platform.DomainBusinessOperations, ID: property}
}

func (h *Handler) registerPassport(r chi.Router) {
	const base = "/properties/{property_id}/passport"
	r.Get(base, h.passportRead(func(ctx context.Context, p passport.Holder, _ *http.Request) (any, error) {
		return passport.Read(ctx, h.Auth.Service.Pool, p.Property, "OWNER", h.Auth.Service.Now())
	}))
	r.Get(base+"/offers", h.passportRead(func(ctx context.Context, p passport.Holder, _ *http.Request) (any, error) {
		items, err := passport.Offers(ctx, h.Projects, p)
		return map[string]any{"items": items}, err
	}))
	r.Get(base+"/grants", h.passportRead(func(ctx context.Context, p passport.Holder, _ *http.Request) (any, error) {
		items, err := passport.Shares(ctx, h.Auth.Service.Pool, p.Property)
		return map[string]any{"items": items}, err
	}))
	r.Get(base+"/components/{component_id}/report", h.passportRead(func(ctx context.Context, p passport.Holder, r *http.Request) (any, error) {
		id, err := ids.ParseV7(chi.URLParam(r, "component_id"))
		if err != nil {
			return nil, apperrors.InvalidRequest("A component UUID is required.")
		}
		var out json.RawMessage
		out, err = passport.Report(ctx, h.Projects, p, id, "OWNER", string(p.Source)+":"+p.Org.String()+":"+p.Actor.String(), "Property passport of the company", "passport-read:"+ids.New().String())
		return out, err
	}))
	r.Post(base+"/components/{component_id}/decide", h.decidePassport)
	r.Post(base+"/grants", h.sharePassport)
	r.Post(base+"/grants/{grant_id}/revoke", h.unsharePassport)
	h.registerReviews(r)
	h.registerMarketOffers(r)
}

// passportHolder proves the staff member's authority over the property.
func (h *Handler) passportHolder(r *http.Request, capability string, stepUp bool) (passport.Holder, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "property_id"))
	if err != nil {
		return passport.Holder{}, apperrors.InvalidRequest("A property UUID is required.")
	}
	t, _, err := h.authorize(r.Context(), h.Auth.Service.Pool, capability, "PROPERTY", id, stepUp)
	return passport.Holder{Property: businessPassport(id), Actor: t.Account, Org: t.Organisation}, err
}

func (h *Handler) passportRead(fn func(context.Context, passport.Holder, *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		p, err := h.passportHolder(r, "property:read", false)
		if err != nil {
			reply(w, r, 0, nil, err)
			return
		}
		out, err := fn(r.Context(), p, r)
		reply(w, r, 200, out, err)
	}
}

func (h *Handler) decidePassport(w http.ResponseWriter, r *http.Request) {
	var in passport.Decision
	if !decode(w, r, &in) {
		return
	}
	p, err := h.passportHolder(r, "property:write", true)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	component, err := ids.ParseV7(chi.URLParam(r, "component_id"))
	key := r.Header.Get("Idempotency-Key")
	if err != nil || key == "" {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A component UUID and an Idempotency-Key are required."))
		return
	}
	// The source replays the same key, so a repeated request decides once.
	out, err := passport.Decide(r.Context(), h.Auth.Service.Pool, h.Projects, p, component, in, key)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	h.execute(w, r, "passport:decide:"+component.String(), in, "property:write", "PROPERTY", p.ID, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		return 200, out, h.passportHistory(ctx, tx, p, "PASSPORT_COMPONENT_"+in.Action, component, map[string]any{"state": out.State, "component_version": out.Version, "reason": in.Reason, "visibility": in.Visibility})
	})
}

func (h *Handler) sharePassport(w http.ResponseWriter, r *http.Request) {
	var in passport.ShareInput
	if !decode(w, r, &in) {
		return
	}
	p, err := h.passportHolder(r, "property:write", true)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	h.execute(w, r, "passport:share:"+p.ID.String(), in, "property:write", "PROPERTY", p.ID, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		g, err := passport.Share(ctx, tx, p, in, h.Auth.Service.Now())
		if err != nil {
			return 0, nil, err
		}
		return 201, g, h.passportHistory(ctx, tx, p, "PASSPORT_SHARED", g.ID, map[string]any{"expires_at": g.ExpiresAt})
	})
}

func (h *Handler) unsharePassport(w http.ResponseWriter, r *http.Request) {
	p, err := h.passportHolder(r, "property:write", false)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	id, err := ids.ParseV7(chi.URLParam(r, "grant_id"))
	if err != nil {
		reply(w, r, 0, nil, apperrors.InvalidRequest("A grant UUID is required."))
		return
	}
	h.execute(w, r, "passport:unshare:"+id.String(), nil, "property:write", "PROPERTY", p.ID, false, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		g, err := passport.Unshare(ctx, tx, p.Property, id, h.Auth.Service.Now())
		if err != nil {
			return 0, nil, err
		}
		return 200, g, h.passportHistory(ctx, tx, p, "PASSPORT_UNSHARED", id, nil)
	})
}

func (h *Handler) passportHistory(ctx context.Context, tx pgx.Tx, p passport.Holder, operation string, target ids.ID, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	return h.commercialCommit(ctx, tx, tenant{Organisation: p.Org, Account: p.Actor}, p.ID, target, "passport", operation, "", 1, detail)
}

// listingCategory is the kind of place that the listed product sells.
func (h *Handler) listingCategory(ctx context.Context, q database.Querier, l CommercialListing) (string, error) {
	var kind string
	err := q.QueryRow(ctx, `SELECT n.kind FROM sellable_products p JOIN inventory_nodes n ON n.organisation_id=p.organisation_id AND n.id=p.node_id WHERE p.organisation_id=$1 AND p.id=$2`, l.OrganisationID, l.ProductID).Scan(&kind)
	return kind, err
}

// requireProof fails a publication whose property lacks the proof that the
// policy asks for, and keeps the decision when it passes.
func (h *Handler) requireProof(ctx context.Context, tx pgx.Tx, l CommercialListing, category string) error {
	p := businessPassport(l.PropertyID)
	out, err := passport.Check(ctx, tx, p, category, false, h.Auth.Service.Now())
	if err != nil {
		return err
	}
	if len(out.Problems) > 0 {
		var details []apperrors.Detail
		for _, x := range out.Problems {
			details = append(details, apperrors.Detail{Field: "listing", Code: x.Code, Message: x.Message})
		}
		return apperrors.Conflict("PUBLICATION_PROOF_REQUIRED", out.Problems[0].Message).WithDetails(details...)
	}
	return out.Record(ctx, tx, p, l.ID, category)
}

// ProcessListingProof pauses public listings whose proof was withdrawn,
// expired or contradicted. The channels, Marketplace included, receive the
// pause through the ordinary publication queue.
func (h *Handler) ProcessListingProof(ctx context.Context, limit int) error {
	if ok, err := passport.Installed(ctx, h.Auth.Service.Pool); err != nil || !ok {
		return err
	}
	rows, err := h.Auth.Service.Pool.Query(ctx, `SELECT l.organisation_id,l.id FROM listings l JOIN sellable_products p ON p.organisation_id=l.organisation_id AND p.id=l.product_id JOIN inventory_nodes n ON n.organisation_id=p.organisation_id AND n.id=p.node_id
 CROSS JOIN LATERAL property_operations.passport_gate('business-operations',l.property_id,n.kind,true,$1) g WHERE l.state IN ('APPROVED','PUBLISHED') AND jsonb_array_length(g.problems)>0 ORDER BY l.id LIMIT $2`, h.Auth.Service.Now(), limit)
	if err != nil {
		return err
	}
	type ref struct{ Organisation, Listing ids.ID }
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ref])
	if err != nil {
		return err
	}
	if err = h.ProcessMarketOffers(ctx, limit); err != nil {
		return err
	}
	for _, x := range due {
		err = database.WithTx(ctx, h.Auth.Service.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT id FROM organisations WHERE id=$1 FOR UPDATE`, x.Organisation); err != nil {
				return err
			}
			l, err := loadListing(ctx, tx, x.Organisation, x.Listing)
			if err != nil || l.State != "APPROVED" && l.State != "PUBLISHED" {
				return err
			}
			category, err := h.listingCategory(ctx, tx, l)
			if err != nil {
				return err
			}
			p := businessPassport(l.PropertyID)
			out, err := passport.Check(ctx, tx, p, category, true, h.Auth.Service.Now())
			if err != nil || len(out.Problems) == 0 {
				return err
			}
			if err = out.Record(ctx, tx, p, l.ID, category); err != nil {
				return err
			}
			// The channel job runs for the account that published.
			sync := workerTenant(x.Organisation)
			if err = tx.QueryRow(ctx, `SELECT coalesce((SELECT j.actor_id FROM channel_sync_jobs j JOIN listing_publication b ON b.organisation_id=j.organisation_id AND b.id=j.publication_id WHERE b.organisation_id=$1 AND b.listing_id=$2 ORDER BY j.id DESC LIMIT 1),(SELECT created_by FROM listings WHERE organisation_id=$1 AND id=$2))`, x.Organisation, l.ID).Scan(&sync.Account); err != nil {
				return err
			}
			_, _, err = h.stopListingAs(ctx, tx, sync, workerTenant(x.Organisation), l, "PROOF_REQUIRED", "PAUSED")
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}
